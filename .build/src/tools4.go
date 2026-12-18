package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// toolGetScopeLocked tells an agent what it may work on, without any text.
func (s *Store) toolGetScopeLocked(scope string) string {
	type scopeView struct {
		Scope      string        `json:"scope"`
		Workspace  string        `json:"workspace,omitempty"`
		Projects   []ProjectView `json:"projects,omitempty"`
		Rules      []string      `json:"rules,omitempty"`
		Items      int           `json:"items_in_scope,omitempty"`
		Stale      int           `json:"stale,omitempty"`
		ReadFirst  string        `json:"read_first"`
		ReadGate   string        `json:"read_gate"`
		WriteRules string        `json:"write_rules"`
	}
	v := scopeView{
		Scope:      scope,
		Workspace:  folderBaseName(s.root),
		Rules:      s.ruleNamesLocked(),
		ReadFirst:  "Call ask_for_pack with your need (and plan/task when you have one). Then read_items only for items named in that pack or declared by the task.",
		ReadGate:   "read_items has a top-up budget of 2x the pack's detail cap per pack. When it is spent, call ask_for_pack again with a new need. search_scope returns titles and one-line snippets only.",
		WriteRules: "Edit files with update_item or apply_patch; create notes with file_item; label with label_item/add_label_value. Every edit is versioned and undoable, and from=agent. Global rules are read-only for agents. Files outside your scope are refused.",
	}
	if scope == "" {
		v.Projects = s.projectViewsLocked()
	} else {
		for _, p := range s.projectViewsLocked() {
			if strings.EqualFold(p.Name, scope) {
				v.Projects = append(v.Projects, p)
			}
		}
	}
	for n, it := range s.idx.Items {
		if it != nil && !it.Missing && s.inScopeLocked(n, scope) {
			v.Items++
		}
	}
	v.Stale = len(s.listStaleLocked(scope))
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func (s *Store) toolSearchScopeLocked(args json.RawMessage, scope string) (string, bool) {
	var a struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "bad arguments: " + err.Error(), true
	}
	if strings.TrimSpace(a.Query) == "" {
		return "give a query", true
	}
	hits := s.searchScopedLocked(a.Query, scope, a.Limit)
	s.log(logEntry{Action: "search", Note: trimRunes(a.Query, 120)})
	b, _ := json.MarshalIndent(hits, "", "  ")
	return string(b), false
}

func (s *Store) toolListStaleLocked(scope string) string {
	b, _ := json.MarshalIndent(s.listStaleLocked(scope), "", "  ")
	return string(b)
}

func (s *Store) markReviewedLocked(name, who string) error {
	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	it.Reviewed = nowMs()
	it.NeedsReview = false
	it.NeedsWhy = ""
	s.saveIndex()
	if who != "me" {
		who = "agent"
	}
	s.log(logEntry{Who: who, Action: "review", Item: name})
	return nil
}

func (s *Store) toolMarkReviewedLocked(args json.RawMessage, ctx AgentCtx) (string, bool) {
	var a struct {
		Item string `json:"item"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "bad arguments: " + err.Error(), true
	}
	if a.Item == "" {
		return "name one item", true
	}
	if !s.inScopeStrictLocked(a.Item, ctx.Scope) {
		return "refused: " + a.Item + " is outside your scope or is a read-only rule.", true
	}
	if err := s.markReviewedLocked(a.Item, ctx.Who); err != nil {
		return err.Error(), true
	}
	return "Marked " + a.Item + " as reviewed.", false
}

func (s *Store) toolFlagNeedsReviewLocked(args json.RawMessage, ctx AgentCtx) (string, bool) {
	var a struct {
		Item   string `json:"item"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "bad arguments: " + err.Error(), true
	}
	if a.Item == "" {
		return "name one item", true
	}
	if !s.inScopeStrictLocked(a.Item, ctx.Scope) {
		return "refused: " + a.Item + " is outside your scope or is a read-only rule.", true
	}
	it := s.idx.Items[a.Item]
	if it == nil {
		return "no item called " + a.Item, true
	}
	reason := strings.TrimSpace(a.Reason)
	if reason == "" {
		reason = "marked for review"
	}
	if hasControlChars(reason) {
		return "the reason must be one line", true
	}
	it.NeedsReview = true
	it.NeedsWhy = trimRunes(reason, 300)
	s.saveIndex()
	s.log(logEntry{Who: ctx.Who, Action: "needs-review", Item: a.Item, Note: it.NeedsWhy})
	return "Marked " + a.Item + " as needing an update: " + it.NeedsWhy, false
}

func (s *Store) toolApplyPatchLocked(args json.RawMessage, ctx AgentCtx) (string, bool) {
	var a struct {
		Item   string `json:"item"`
		Reason string `json:"reason"`
		Edits  []struct {
			Old string `json:"old"`
			New string `json:"new"`
		} `json:"edits"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "bad arguments: " + err.Error(), true
	}
	if strings.TrimSpace(a.Item) == "" {
		return "name one item", true
	}
	if !s.inScopeStrictLocked(a.Item, ctx.Scope) {
		return "refused: " + a.Item + " is outside your scope or is a read-only rule.", true
	}
	it := s.idx.Items[a.Item]
	if it == nil {
		return "no item called " + a.Item, true
	}
	if len(a.Edits) == 0 {
		return "give one or more edits: old text and new text", true
	}
	if len(a.Edits) > 200 {
		return "too many edits in one call: 200 at most", true
	}
	body, err := s.readBodyLocked(a.Item)
	if err != nil {
		return err.Error(), true
	}
	for i, e := range a.Edits {
		if e.Old == "" {
			return fmt.Sprintf("edit %d: the old text is empty", i+1), true
		}
		n := strings.Count(body, e.Old)
		if n == 0 {
			return fmt.Sprintf("edit %d: the old text was not found in %s. Read it again and copy the exact text", i+1, a.Item), true
		}
		if n > 1 {
			return fmt.Sprintf("edit %d: the old text appears %d times in %s. Add more surrounding text so it is unique", i+1, n, a.Item), true
		}
		body = strings.Replace(body, e.Old, e.New, 1)
	}
	if strings.TrimSpace(body) == "" {
		return "the edit would leave the file empty. Use update_item with at least one line", true
	}
	ver, err := s.updateItemLocked(a.Item, body, "replace", strings.TrimSpace(a.Reason), ctx.Who)
	if err != nil {
		return err.Error(), true
	}
	msg := "Patched " + a.Item + " (" + fmt.Sprint(len(a.Edits)) + " edit(s))."
	if ver != "" {
		msg += " The old copy is " + ver + "."
	}
	return msg, false
}

func (s *Store) toolCreateFileLocked(args json.RawMessage, ctx AgentCtx) (string, bool) {
	var a struct {
		Project string `json:"project"`
		Path    string `json:"path"`
		Text    string `json:"text"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "bad arguments: " + err.Error(), true
	}
	projName := strings.ToLower(strings.TrimSpace(a.Project))
	if ctx.Scope != "" {
		if projName != "" && projName != ctx.Scope {
			return "refused: " + a.Project + " is outside your scope (" + ctx.Scope + ").", true
		}
		projName = ctx.Scope
	}
	p := s.projectByNameLocked(projName)
	if p == nil {
		return "no project called \"" + a.Project + "\". Add it in Settings first.", true
	}
	rel := strings.TrimSpace(a.Path)
	if rel == "" {
		return "give a relative path, like src/notes.txt", true
	}
	rel = strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(rel, "/") || strings.Contains(rel, ":") || filepath.IsAbs(rel) {
		return "the path must be relative to the project folder", true
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "the path must stay inside the project folder", true
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") || entryIgnored(seg, true, p) {
			return "that path is ignored or hidden in this project: " + seg, true
		}
	}
	text := a.Text
	if strings.TrimSpace(text) == "" {
		return "the file text is empty", true
	}
	if len(text) > maxEditBytes {
		return "the file is larger than 8 MB", true
	}
	if hasNUL(text) {
		return "the text has a NUL byte; only text files can be created here", true
	}
	name := p.Name + "/" + clean
	if s.idx.Items[name] != nil {
		return "an item called " + name + " already exists. Edit it with update_item or apply_patch.", true
	}
	target := safeJoin(p.Path, filepath.FromSlash(clean))
	if target == "" {
		return "the path must stay inside the project folder", true
	}
	if _, err := os.Stat(target); err == nil {
		return "a file already exists at " + name + ". Use update_item or apply_patch.", true
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err.Error(), true
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err.Error(), true
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return err.Error(), true
	}
	_ = f.Close()
	if err := s.scanLocked(); err != nil {
		return "created " + name + ", but the scan failed: " + err.Error(), true
	}
	if it := s.idx.Items[name]; it != nil {
		it.Reviewed = nowMs()
		s.idx.Rev++
		s.saveIndex()
		s.log(logEntry{Who: ctx.Who, Action: "file", Item: name, AfterHash: it.Hash, Rev: s.idx.Rev, Note: "new file"})
	}
	s.pushUndo(undoStep{Kind: "file", Item: name, Label: "new file " + name})
	return "Created " + name + " in project " + p.Name + ".", false
}

func hasNUL(s string) bool {
	return strings.IndexByte(s, 0) >= 0
}

// planRefInScopeLocked checks a plan by name or id without exposing it.
func (s *Store) planRefInScopeLocked(ref, scope string) (*Plan, bool) {
	p := s.planLocked(ref)
	if p == nil {
		return nil, false
	}
	return p, s.planInScopeLocked(p, scope)
}

func (s *Store) toolReadItemsScopedLocked(args json.RawMessage, ctx AgentCtx) (string, bool) {
	var a struct {
		Items  []string `json:"items"`
		Pack   string   `json:"pack"`
		Reason string   `json:"reason"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "bad arguments: " + err.Error(), true
	}
	if len(a.Items) == 0 {
		return "give one or more item names from the pack", true
	}
	if len(a.Items) > 10 {
		return "read 10 items at most in one call", true
	}
	st := s.agentLocked(ctx.Session, ctx.Scope)
	grant := (*packGrant)(nil)
	if strings.TrimSpace(a.Pack) != "" {
		grant = st.Packs[strings.TrimSpace(a.Pack)]
	} else if st.LastPack != "" {
		grant = st.Packs[st.LastPack]
	}
	if grant == nil {
		return "call ask_for_pack first. read_items only tops up items named in a pack, inside that pack's top-up budget.", true
	}
	reason := strings.TrimSpace(a.Reason)
	if reason == "" {
		reason = "read within pack budget"
	}
	remaining := grant.TopUpBudget - grant.TopUpUsed
	if remaining <= 0 {
		return fmt.Sprintf("the top-up budget for pack %s is spent (%d tokens used). Call ask_for_pack again with a new need to see more.", grant.PackID, grant.TopUpUsed), true
	}
	tok, err := loadTokenizer()
	if err != nil {
		return err.Error(), true
	}
	var b strings.Builder
	names := []string{}
	used := 0
	stopped := false
	for _, n := range a.Items {
		if stopped {
			break
		}
		if !grant.Names[n] {
			b.WriteString("--- " + n + " ---\nrefused: not named in pack " + grant.PackID + " or declared by the task. Ask with ask_for_pack or check the exact name.\n\n")
			continue
		}
		if !s.inScopeLocked(n, ctx.Scope) {
			b.WriteString("--- " + n + " ---\nrefused: outside your project scope.\n\n")
			continue
		}
		it := s.idx.Items[n]
		if it == nil {
			b.WriteString("--- " + n + " ---\nno item with that name.\n\n")
			continue
		}
		if it.Missing {
			b.WriteString("--- " + n + " ---\nthe file is gone from the folder.\n\n")
			continue
		}
		text, err := s.readBodyLocked(n)
		if err != nil {
			b.WriteString("--- " + n + " ---\n" + err.Error() + "\n\n")
			continue
		}
		if len(text) > readMaxOne {
			cut := readMaxOne
			for cut > 0 && !utf8Start(text, cut) {
				cut--
			}
			text = text[:cut] + "\n[cut at 8 MB]"
		}
		nt := tok.Count(text) + 12
		if nt > remaining {
			fmt.Fprintf(&b, "--- %s ---\nnot sent: the top-up budget (%d tokens left) is smaller than this item (%d tokens). Ask_for_pack with a new need or a higher cap.\n\n", n, remaining, nt)
			grant.TopUpUsed = grant.TopUpBudget
			stopped = true
			break
		}
		remaining -= nt
		used += nt
		grant.TopUpUsed += nt
		names = append(names, n)
		fmt.Fprintf(&b, "--- %s · labels: %s ---\n", n, labelsLine(it.Labels))
		if s.isRuleName(n) {
			b.WriteString("note: global rule, read-only for agents.\n")
		}
		if it.Labels.Stage == "parked" {
			b.WriteString("note: this item is parked and was kept out of the pack text.\n")
		}
		b.WriteString(text)
		if !strings.HasSuffix(text, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "[top-up for pack %s: %d tokens used this call, %d left]\n", grant.PackID, used, grant.TopUpBudget-grant.TopUpUsed)
	s.log(logEntry{Who: ctx.Who, Action: "read_items", Pack: grant.PackID, Names: cleanNames(names), Detail: used, Note: trimRunes(reason, 200)})
	return b.String(), false
}
