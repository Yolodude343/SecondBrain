package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	packDefaultCap = 1500
	packMaxCap     = 200000
	packScoreBytes = 256 << 10
	readMaxTotal   = 2 << 20
	readMaxOne     = maxReadBytes
	packMinExcerpt = 60
)

// PackRequest is what an agent asks for. Need is free text; Project and the
// labels are hints that decide the order.
type PackRequest struct {
	Project string `json:"project"`
	Need    string `json:"need"`
	Labels  Labels `json:"labels"`
	Cap     int    `json:"cap"`
	Plan    string `json:"plan"`
	Task    string `json:"task"`
	Since   string `json:"since,omitempty"`
	Preview bool   `json:"preview,omitempty"`
	Scope   string `json:"-"`
}

type packBuild struct {
	ID           string
	Text         string
	DetailTokens int
	TotalTokens  int
	CapTokens    int
	Layer1       int
	Layer2       int
	Layer3       int
	Parked       int
	NotRelated   int
	Excerpts     int
	Names        []string
}

func labelsLine(lb Labels) string {
	var p []string
	if lb.Project != "" {
		p = append(p, "project="+lb.Project)
	}
	if lb.Kind != "" {
		p = append(p, "kind="+lb.Kind)
	}
	if lb.Area != "" {
		p = append(p, "area="+lb.Area)
	}
	if lb.Stage != "" {
		p = append(p, "stage="+lb.Stage)
	}
	if lb.From != "" {
		p = append(p, "from="+lb.From)
	}
	if len(lb.Links) > 0 {
		p = append(p, "link="+strings.Join(lb.Links, " "))
	}
	return strings.Join(p, ", ")
}

// buildPackLocked picks the items, fills the layers up to the cap, and renders
// one text for the agent. The caller holds the lock.
func (s *Store) buildPackLocked(req PackRequest, who string) (packBuild, error) {
	return s.buildPackLockedScope(req, who, "")
}

func (s *Store) buildPackLockedScope(req PackRequest, who, scope string) (packBuild, error) {
	tok, err := loadTokenizer()
	if err != nil {
		return packBuild{}, err
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	req.Scope = scope
	req.Project = strings.TrimSpace(req.Project)
	req.Need = strings.TrimSpace(req.Need)
	if scope != "" {
		if req.Project != "" && !strings.EqualFold(req.Project, scope) {
			return packBuild{}, fmt.Errorf("project %q is outside your scope (%s). A pack can only cover your own project and the global rules", req.Project, scope)
		}
		req.Project = scope
	}
	if req.Project == "" {
		req.Project = strings.TrimSpace(req.Labels.Project)
	}
	capTokens := req.Cap
	if capTokens <= 0 {
		capTokens = s.cfg.Cap
	}
	if capTokens <= 0 {
		capTokens = packDefaultCap
	}
	if capTokens < 100 {
		capTokens = 100
	}
	if capTokens > packMaxCap {
		capTokens = packMaxCap
	}
	id := "p-" + time.Now().Format("20060102-150405.000")

	// A task may name the items it needs. They go first, whatever their labels.
	declared := map[string]string{}
	taskLine := ""
	if req.Plan != "" {
		p := s.planLocked(req.Plan)
		if p == nil {
			return packBuild{}, fmt.Errorf("no plan called %q. Call list_plans, or create_plan first", req.Plan)
		}
		ref := strings.TrimSpace(req.Task)
		if ref == "" {
			for i := range p.Tasks {
				if p.Tasks[i].State == "doing" {
					ref = p.Tasks[i].ID
					break
				}
			}
		}
		if ref == "" {
			return packBuild{}, fmt.Errorf("%s has no task being worked on. Give a task, or call start_task first", p.Name)
		}
		pp, ti, err := s.taskLocked(req.Plan, ref)
		if err != nil {
			return packBuild{}, err
		}
		t := pp.Tasks[ti]
		taskLine = t.ID + " " + t.Text
		for _, n := range t.Items {
			if scope != "" && !s.inScopeLocked(n, scope) {
				continue
			}
			declared[n] = t.ID
		}
	}

	type cand struct {
		it       *Item
		score    int
		rank     int
		why      []string
		project  bool
		declared bool
	}
	var all []cand
	notRelated := 0
	for _, it := range s.idx.Items {
		if it.Missing || s.isRuleName(it.Name) {
			continue
		}
		if scope != "" && !s.inScopeLocked(it.Name, scope) {
			continue
		}
		// A body sample is only useful when there is a need to match.
		sample := ""
		if req.Need != "" {
			sample = s.readBodySampleLocked(it.Name)
		}
		sc, why := scoreItem(it, req, sample)
		c := cand{it: it, score: sc, rank: kindRank(it), why: why, project: req.Project != "" && it.Labels.Project == req.Project}
		if id, ok := declared[it.Name]; ok {
			c.declared = true
			c.score += 100
			c.why = append(c.why, "declared by "+id)
		}
		if it.Labels.Stage == "parked" {
			all = append(all, c)
			continue
		}
		if c.score == 0 {
			notRelated++
			continue
		}
		all = append(all, c)
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].declared != all[j].declared {
			return all[i].declared
		}
		if all[i].project != all[j].project {
			return all[i].project
		}
		if all[i].rank != all[j].rank {
			return all[i].rank > all[j].rank
		}
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return strings.ToLower(all[i].it.Name) < strings.ToLower(all[j].it.Name)
	})

	var body strings.Builder
	used := 0
	l1, l2, l3, parked, demoted, excerpts := 0, 0, 0, 0, 0, 0
	ruleCount := 0
	capHit := false
	titles := make([]string, 0, 16)
	names := make([]string, 0, 16)
	rawNames := make([]string, 0, 16)
	if taskLine != "" {
		body.WriteString("TASK " + taskLine + "\n")
		dn := make([]string, 0, len(declared))
		for n := range declared {
			dn = append(dn, n)
		}
		sort.Strings(dn)
		for _, n := range dn {
			line := "- " + n
			if it := s.idx.Items[n]; it == nil || it.Missing {
				line += " (not in the folder)"
			} else if it.Labels.Stage == "parked" {
				line += " (parked, no text)"
			}
			body.WriteString(line + "\n")
		}
		body.WriteString("\n")
	}
	// Global rules go in every pack. They are shared and read-only for agents.
	// Every rule is always named, even when the cap has no room for its text,
	// so read_items can still fetch it inside the top-up budget.
	if rules := s.ruleNamesLocked(); len(rules) > 0 {
		ruleBudget := capTokens / 3
		if ruleBudget < 40 {
			ruleBudget = 40
		}
		rulesUsed := 0
		var rb strings.Builder
		omitted := []string{}
		for _, rn := range rules {
			rawNames = append(rawNames, rn)
			if rulesUsed >= ruleBudget {
				omitted = append(omitted, rn)
				continue
			}
			text, err := s.readBodyLocked(rn)
			if err != nil {
				omitted = append(omitted, rn)
				continue
			}
			left := ruleBudget - rulesUsed
			n := 0
			if len(text) <= left*4 {
				n = tok.Count(text)
			}
			if n == 0 || n > left {
				var ex string
				ex, n = excerptFit(text, left, tok)
				if n == 0 {
					omitted = append(omitted, rn)
					continue
				}
				text = "[excerpt: first part only. Call read_items for the whole rule]\n" + ex
				n = tok.Count(text)
				if n > left {
					omitted = append(omitted, rn)
					continue
				}
			}
			rb.WriteString("### " + rn + "\n" + bodyBlock(text, n))
			rulesUsed += n
			used += n
			ruleCount++
			names = append(names, "R "+rn)
		}
		body.WriteString("GLOBAL RULES · shared, read-only for agents\n")
		body.WriteString(rb.String())
		if len(omitted) > 0 {
			body.WriteString("no room for text here (call read_items by name): " + strings.Join(omitted, ", ") + "\n")
			for _, rn := range omitted {
				names = append(names, "R0 "+rn)
			}
		}
		ruleCount = len(rules)
	}

	for _, c := range all {
		if c.it.Labels.Stage == "parked" {
			parked++
			continue
		}
		meta := "### " + c.it.Name + "\n" +
			"labels: " + labelsLine(c.it.Labels) + "\n" +
			"why: " + strings.Join(c.why, ", ") + "\n" +
			"path: " + c.it.Path + "\n"
		// Spec §6: layer 1 holds the task's declared items, the project's docs
		// and plans, and high-score items. A deck or a code file in the project
		// is not a source document; it needs a strong match of its own.
		full := c.declared || (c.project && c.rank >= 4) || c.score >= 3
		// A log that matches only one word of a general need is not a source
		// document. It needs two body matches (score 4) before it gets full text.
		if c.rank < 0 && !c.declared {
			full = c.score >= 4
		}
		if full {
			text, err := s.readBodyLocked(c.it.Name)
			if err == nil {
				// A huge body that clearly cannot fit is not tokenized whole.
				fullTok := -1
				est := (len(text) + 3) / 4
				if est <= (capTokens-used)*2+64 {
					fullTok = tok.Count(text)
				}
				if fullTok >= 0 && used+fullTok+40 <= capTokens {
					item := meta + bodyBlock(text, fullTok)
					itemTok := tok.Count(item)
					if used+itemTok <= capTokens {
						body.WriteString(item)
						used += itemTok
						l1++
						names = append(names, "L1 "+c.it.Name)
						rawNames = append(rawNames, c.it.Name)
						continue
					}
				}
				// The full text does not fit. Send a marked excerpt instead of
				// hiding the item completely; the full text is one read_items
				// call away inside the pack's top-up budget. Keep room for the
				// item head, the note and the body fence.
				makeItem := func(left int) (string, int, string, int) {
					ex, exTok := excerptFit(text, left, tok)
					if exTok <= 0 {
						return "", 0, "", 0
					}
					totalTok := fullTok
					if totalTok < 0 {
						totalTok = (len(text) + 3) / 4
					}
					note := fmt.Sprintf("excerpt: first part only, about %d of about %d tokens. Call read_items for the full text (top-up budget), or ask again.\n", exTok, totalTok)
					item := meta + note + bodyBlock(ex, exTok)
					return item, tok.Count(item), note, exTok
				}
				left := capTokens - used - 90
				item, itemTok, note, exTok := makeItem(left)
				if note != "" && used+itemTok > capTokens {
					// Shrink the excerpt to fit the real remaining cap.
					over := used + itemTok - capTokens
					left -= over + 10
					if left >= packMinExcerpt {
						item, itemTok, note, exTok = makeItem(left)
					} else {
						item, itemTok, note = "", 0, ""
					}
				}
				if note != "" && exTok > 0 && used+itemTok <= capTokens {
					body.WriteString(item)
					used += itemTok
					l1++
					excerpts++
					capHit = true
					names = append(names, "L1e "+c.it.Name)
					rawNames = append(rawNames, c.it.Name)
					continue
				}
				demoted++
				capHit = true
			}
		}
		if c.score >= 2 || c.project {
			short := meta
			if c.it.Line != "" {
				short += "line: " + c.it.Line + "\n"
			}
			// Count the block with its own tokens line in it, twice, so the
			// number is true and not one line short.
			base := short
			n := tok.Count(base + "tokens: 99999\n\n")
			for i := 0; i < 3; i++ {
				short = base + "tokens: " + fmt.Sprint(n) + "\n\n"
				if m := tok.Count(short); m == n {
					break
				} else {
					n = m
				}
			}
			shortTok := tok.Count(short)
			if used+shortTok <= capTokens {
				body.WriteString(short)
				used += shortTok
				l2++
				names = append(names, "L2 "+c.it.Name)
				rawNames = append(rawNames, c.it.Name)
				continue
			}
			// The cap kept this item's title and line out too.
			capHit = true
		}
		l3++
		titles = append(titles, "- "+c.it.Name)
		names = append(names, "L3 "+c.it.Name)
		rawNames = append(rawNames, c.it.Name)
	}

	if len(titles) > 0 {
		body.WriteString("LAYER 3 · titles only (ask for one by name)\n")
		body.WriteString(strings.Join(titles, "\n"))
		body.WriteString("\n\n")
	}

	parkedNames := make([]string, 0, 8)
	for _, c := range all {
		if c.it.Labels.Stage == "parked" {
			// The name only: a parked item must not send its text, and its
			// first line is text.
			parkedNames = append(parkedNames, "- "+c.it.Name)
			names = append(names, "P "+c.it.Name)
			rawNames = append(rawNames, c.it.Name)
		}
	}
	if len(parkedNames) > 0 {
		body.WriteString("PARKED · no text sent\n")
		body.WriteString(strings.Join(parkedNames, "\n"))
		body.WriteString("\n\n")
	}

	body.WriteString("NOT IN THIS PACK\n")
	fmt.Fprintf(&body, "%d item(s) in scope · %d with text or excerpt · %d title and line · %d title only · %d parked · %d not related", l1+l2+l3+parked+notRelated, l1, l2, l3, parked, notRelated)
	if ruleCount > 0 {
		fmt.Fprintf(&body, " · %d rule(s)", ruleCount)
	}
	if excerpts > 0 {
		fmt.Fprintf(&body, " · %d excerpt(s)", excerpts)
	}
	body.WriteString("\n")

	bodyText := body.String()
	// The head prints the token count of the whole pack, so the number is part
	// of what it counts. Render it until the number equals the real count.
	head, total := "", 0
	for i := 0; i < 8; i++ {
		head = s.packHead(req, id, capTokens, used, total, l1, l2, parked, demoted, excerpts)
		if m := tok.Count(head + bodyText); m == total {
			break
		}
		total = tok.Count(head + bodyText)
	}
	out := head + bodyText
	note := fmt.Sprintf("project=%q need=%q", req.Project, req.Need)
	if taskLine != "" {
		note += fmt.Sprintf(" plan=%q task=%q", req.Plan, taskLine)
	}
	note += fmt.Sprintf(" detail=%d total=%d layer1=%d layer2=%d layer3=%d parked=%d excerpts=%d scope=%q", used, total, l1, l2, l3, parked, excerpts, scope)
	if !req.Preview {
		s.log(logEntry{
			Who: who, Action: "pack", Pack: id, Project: req.Project, Need: req.Need,
			Detail: used, Tokens: total, CapHit: capHit,
			Layers: fmt.Sprintf("%d/%d/%d/%d", l1, l2, l3, parked), Names: names, Note: note, Scope: scope,
		})
	}
	return packBuild{
		ID:           id,
		Text:         out,
		DetailTokens: used,
		TotalTokens:  total,
		CapTokens:    capTokens,
		Layer1:       l1,
		Layer2:       l2,
		Layer3:       l3,
		Parked:       parked,
		NotRelated:   notRelated,
		Excerpts:     excerpts,
		Names:        rawNames,
	}, nil
}

// handoffLocked builds a small resume brief for an agent that comes back after
// a long gap. It uses the plan, the changes since a time or pack, the open
// decisions and questions, and the next task. It never copies a full file.
func (s *Store) handoffLocked(plan, since, project string) (string, error) {
	return s.handoffLockedScope(plan, since, project, "")
}

func (s *Store) handoffLockedScope(plan, since, project, scope string) (string, error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	project = strings.TrimSpace(project)
	if scope != "" {
		if project != "" && !strings.EqualFold(project, scope) {
			return "", fmt.Errorf("project %q is outside your scope (%s)", project, scope)
		}
		project = scope
	}
	var p *Plan
	if strings.TrimSpace(plan) != "" {
		p = s.planLocked(plan)
		if p == nil {
			return "", fmt.Errorf("no plan called %q. Call list_plans first", plan)
		}
		if !s.planInScopeLocked(p, scope) {
			return "", fmt.Errorf("plan %q is outside your scope (%s)", plan, scope)
		}
	}
	if project == "" && p != nil {
		if it := s.idx.Items[p.Name]; it != nil {
			project = it.Labels.Project
		}
	}

	cutoff := time.Time{}
	sinceText := "the last 10 changes"
	if strings.TrimSpace(since) != "" {
		if t, err := time.Parse(time.RFC3339, since); err == nil {
			cutoff = t
		} else {
			for _, e := range s.readLog(1000) {
				if e.Pack == since && e.At != "" {
					if t, err := time.Parse(time.RFC3339, e.At); err == nil {
						cutoff = t
					}
					break
				}
			}
		}
		if !cutoff.IsZero() {
			sinceText = cutoff.Format("02 Jan 15:04")
		}
	}

	entries := s.readLog(400)
	var changes []string
	for i := len(entries) - 1; i >= 0 && len(changes) < 10; i-- {
		e := entries[i]
		if cutoff.IsZero() {
			// no cutoff: the last 10 useful changes
		} else if e.At != "" {
			t, err := time.Parse(time.RFC3339, e.At)
			if err != nil || !t.After(cutoff) {
				continue
			}
		}
		switch e.Action {
		case "pack", "pack-feedback", "read_items", "handoff", "theme", "settings", "backup", "backup-all", "search":
			continue
		}
		if scope != "" {
			ok := false
			if e.Item != "" && s.inScopeLocked(e.Item, scope) {
				ok = true
			}
			if !ok || (e.Scope != "" && !strings.EqualFold(e.Scope, scope)) {
				continue
			}
		}
		where := e.Item
		if where == "" {
			where = e.Action
		}
		note := e.Note
		if note == "" {
			note = e.Action
		}
		line := fmt.Sprintf("- %s %s %s: %s", e.At, e.Who, where, trimRunes(note, 90))
		changes = append(changes, line)
	}

	var decisions, questions []string
	for name, it := range s.idx.Items {
		if it == nil || it.Missing || it.Labels.Stage == "parked" {
			continue
		}
		if project != "" && it.Labels.Project != project {
			continue
		}
		if scope != "" && !s.inScopeLocked(name, scope) {
			continue
		}
		switch it.Labels.Kind {
		case "decision":
			decisions = append(decisions, name+" — "+trimRunes(it.Line, 80))
		case "question":
			questions = append(questions, name+" — "+trimRunes(it.Line, 80))
		}
	}
	sort.Strings(decisions)
	sort.Strings(questions)
	if len(decisions) > 6 {
		decisions = decisions[:6]
	}
	if len(questions) > 6 {
		questions = questions[:6]
	}

	render := func(n int) string {
		var b strings.Builder
		b.WriteString("Second Brain handoff\n")
		folder := s.folderName
		if folder == "" {
			folder = folderBaseName(s.root)
		}
		b.WriteString("folder: " + folder + "\n")
		if scope != "" {
			b.WriteString("scope: " + scope + " (this project and the global rules only)\n")
		}
		if project != "" {
			b.WriteString("project: " + project + "\n")
		}
		if p != nil {
			b.WriteString("plan: " + p.Title + " (" + p.Name + ")\n")
			b.WriteString("progress: " + planProgress(p) + "\n")
			var doing, next *Task
			for i := range p.Tasks {
				t := &p.Tasks[i]
				if t.State == "doing" {
					doing = t
				} else if t.State == "todo" && next == nil {
					next = t
				}
			}
			if doing != nil {
				b.WriteString("now: " + doing.ID + " " + doing.Text + "\n")
			}
			if next != nil {
				b.WriteString("next: " + next.ID + " " + next.Text + "\n")
			}
			use := doing
			if use == nil {
				use = next
			}
			if use != nil && len(use.Items) > 0 {
				declaredNames := make([]string, 0, len(use.Items))
				for _, n := range use.Items {
					if scope == "" || s.inScopeLocked(n, scope) {
						declaredNames = append(declaredNames, n)
					}
				}
				if len(declaredNames) > 0 {
					b.WriteString("declared items: " + strings.Join(declaredNames, ", ") + "\n")
				}
			}
		}
		b.WriteString("\nsince: " + sinceText + "\n")
		if len(changes) == 0 {
			b.WriteString("changes: none\n")
		} else {
			b.WriteString("changes:\n")
			for i, line := range changes {
				if i >= n {
					break
				}
				b.WriteString(line + "\n")
			}
		}
		b.WriteString("\ndecisions:\n")
		if len(decisions) == 0 {
			b.WriteString("none open\n")
		} else {
			for _, d := range decisions {
				b.WriteString("- " + d + "\n")
			}
		}
		b.WriteString("\nquestions:\n")
		if len(questions) == 0 {
			b.WriteString("none open\n")
		} else {
			for _, q := range questions {
				b.WriteString("- " + q + "\n")
			}
		}
		if rules := s.ruleNamesLocked(); len(rules) > 0 {
			b.WriteString("\nglobal rules (read-only; named in every pack, call read_items by name after a pack):\n")
			for _, rn := range rules {
				b.WriteString("- " + rn + "\n")
			}
		}
		if stale := s.listStaleLocked(scope); len(stale) > 0 {
			b.WriteString("\nneeds update (outdated files):\n")
			for i, it := range stale {
				if i >= 8 {
					break
				}
				b.WriteString("- " + it.Name + ": " + strings.Join(it.StaleWhy, "; ") + "\n")
			}
			b.WriteString("Use list_stale to see all, and mark_reviewed after you revise one.\n")
		}
		b.WriteString("\nStart with the pack. Call ask_for_pack first; call read_items only for items named in the pack or declared by the task, inside its top-up budget.\n")
		return b.String()
	}

	out := render(10)
	tokens := 0
	tok, err := loadTokenizer()
	if err == nil {
		capTokens := s.cfg.Cap
		if capTokens <= 0 {
			capTokens = packDefaultCap
		}
		for n := 10; n > 3 && tok.Count(out) > capTokens; n -= 2 {
			out = render(n)
		}
		tokens = tok.Count(out)
		out = fmt.Sprintf("%s\ntokens: %d\n", out, tokens)
	}
	s.log(logEntry{Who: "agent", Action: "handoff", Item: plan, Note: sinceText, Tokens: tokens, Scope: scope})
	return out, nil
}

func (s *Store) packHead(req PackRequest, id string, capTokens, detail, total, l1, l2, parked, demoted, excerpts int) string {
	var b strings.Builder
	b.WriteString("Second Brain pack\n")
	b.WriteString("pack: " + id + "\n")
	name := s.folderName
	if name == "" {
		name = folderBaseName(s.root)
	}
	b.WriteString("folder: " + name + "\n")
	if req.Scope != "" {
		b.WriteString("scope: " + req.Scope + " (this project and the global rules only)\n")
	}
	if req.Project != "" {
		b.WriteString("project: " + req.Project + "\n")
	}
	if req.Need != "" {
		b.WriteString("need: " + trimRunes(req.Need, 200) + "\n")
	}
	fmt.Fprintf(&b, "cap: %d tokens · detail: %d tokens · whole pack: %d tokens\n", capTokens, detail, total)
	if req.Scope != "" {
		fmt.Fprintf(&b, "top-up: %d tokens for read_items in this pack (items named below or the task). More needs a new pack.\n", 2*capTokens)
	}
	b.WriteString("\n")
	if excerpts > 0 {
		fmt.Fprintf(&b, "%d item(s) are excerpts only. Call read_items for the full text within the top-up budget.\n\n", excerpts)
	}
	if demoted > 0 {
		fmt.Fprintf(&b, "The cap kept the text of %d item(s) out. Ask again with a higher cap to read it.\n\n", demoted)
	}
	b.WriteString("When you know, send this id to pack_feedback: enough, and any item that was missing.\n\n")
	if l1 == 0 && l2 == 0 && parked > 0 {
		b.WriteString("No text was sent: every item that matches is parked. Set a stage other than parked to use one.\n\n")
	} else if l1 == 0 && l2 == 0 {
		b.WriteString("No item has its text in this pack. Change a label or ask with a wider need.\n\n")
	}
	return b.String()
}

func bodyBlock(text string, tokens int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "tokens: %d\n--- text ---\n", tokens)
	b.WriteString(text)
	if !strings.HasSuffix(text, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("--- end ---\n\n")
	return b.String()
}

func trimRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

var needStop = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "this": true,
	"that": true, "what": true, "when": true, "how": true, "does": true,
	"from": true, "into": true, "about": true, "need": true, "want": true,
	"please": true, "give": true, "pack": true, "item": true, "items": true,
}

func needWords(s string) []string {
	seen := map[string]bool{}
	var out []string
	f := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, w := range f {
		w = strings.ToLower(w)
		if len(w) < 3 || needStop[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// kindRank puts documents and plans above code, decks and logs when two items
// match a need equally. A log is last: a general need should not fill the cap
// with game or build logs before the handover is read.
func kindRank(it *Item) int {
	switch strings.ToLower(it.Labels.Kind) {
	case "doc", "plan", "spec", "note", "decision", "question":
		return 4
	case "code":
		return 2
	case "deck":
		return 1
	case "log":
		return -1
	default:
		return 0
	}
}

// scoreItem counts matches: same project 2, a label match 1, a need word in
// the name 2, in the title 1, in the labels 1, in a link 1, or in the body text
// 1. The body sample is lowercased. The why line is printed in the pack, so the
// user can see why an item was sent.
func scoreItem(it *Item, req PackRequest, body string) (int, []string) {
	score := 0
	var why []string
	if req.Project != "" && it.Labels.Project == req.Project {
		score += 2
		why = append(why, "same project")
	}
	for _, m := range []struct{ key, want, have string }{
		{"kind", req.Labels.Kind, it.Labels.Kind},
		{"area", req.Labels.Area, it.Labels.Area},
		{"stage", req.Labels.Stage, it.Labels.Stage},
	} {
		if m.want != "" && m.want == m.have {
			score++
			why = append(why, m.key+" match")
		}
	}
	if req.Need != "" {
		name := strings.ToLower(it.Name)
		line := strings.ToLower(it.Line)
		labels := strings.ToLower(labelsLine(it.Labels))
		links := strings.ToLower(strings.Join(it.Labels.Links, " "))
		hits := 0
		for _, w := range needWords(req.Need) {
			if hits >= 2 {
				break
			}
			switch {
			case strings.Contains(name, w):
				score += 2
				why = append(why, "name: "+w)
				hits++
			case line != "" && strings.Contains(line, w):
				score++
				why = append(why, "title: "+w)
				hits++
			case labels != "" && strings.Contains(labels, w):
				score++
				why = append(why, "labels: "+w)
				hits++
			case links != "" && strings.Contains(links, w):
				score++
				why = append(why, "link: "+w)
				hits++
			case body != "" && strings.Contains(body, w):
				score++
				why = append(why, "text: "+w)
				hits++
			}
		}
	}
	return score, why
}

// excerptFit returns a marked first part of text that fits maxTokens. It keeps
// whole words and never cuts a UTF-8 rune in half.
func excerptFit(text string, maxTokens int, tok *tokenizer) (string, int) {
	if maxTokens <= 0 || text == "" {
		return "", 0
	}
	try := func(limit int) (string, int) {
		if limit <= 0 {
			return "", 0
		}
		if limit >= len(text) {
			return text, tok.Count(text)
		}
		cut := limit
		for cut > 0 && cut < len(text) && text[cut] != ' ' && text[cut] != '\n' {
			cut--
		}
		if cut <= limit/2 {
			cut = limit
		}
		for cut > 0 && cut < len(text) && !utf8.RuneStart(text[cut]) {
			cut--
		}
		s := strings.ToValidUTF8(text[:cut], "")
		s = strings.TrimRight(s, " \t\r\n")
		return s + "\n[… excerpt ends here …]", tok.Count(s + "\n[… excerpt ends here …]")
	}
	limit := maxTokens * 4
	s, n := try(limit)
	for i := 0; i < 5 && n > maxTokens && limit > 16; i++ {
		limit = limit * maxTokens / n
		if limit < 16 {
			limit = 16
		}
		s, n = try(limit)
	}
	if n > maxTokens {
		return "", 0
	}
	return s, n
}

// readBodySampleLocked reads enough of the body to score a need. It does not
// read a large file twice: the chosen item still gets a full read for its pack
// section.
func (s *Store) readBodySampleLocked(name string) string {
	p := s.pathLocked(name)
	if p == "" {
		return ""
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, packScoreBytes))
	if err != nil {
		return ""
	}
	body, note := decodeText(raw)
	if note != "" {
		return ""
	}
	if s.headerFileLocked(name) {
		if h := parseHeader(body); h.has {
			body = body[h.end:]
		}
	}
	return strings.ToLower(strings.ToValidUTF8(string(body), ""))
}

// readBodyLocked returns the text below the header. The header is not sent:
// the labels are already in the pack.
func (s *Store) readBodyLocked(name string) (string, error) {
	p := s.pathLocked(name)
	if p == "" {
		return "", errNoItem
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	body, note := decodeText(raw)
	if note != "" {
		return "", errors.New(note)
	}
	if !s.headerFileLocked(name) {
		return strings.ToValidUTF8(string(body), ""), nil
	}
	h := parseHeader(body)
	if !h.has {
		return strings.ToValidUTF8(string(body), ""), nil
	}
	return strings.ToValidUTF8(string(body[h.end:]), ""), nil
}

// CallTool runs one MCP tool. The text it returns goes to the agent as it is.
func (s *Store) CallTool(name string, args json.RawMessage) (string, bool) {
	return s.CallToolAs(name, args, "agent")
}

// CallToolAs names the caller in the log and in the from label.
func (s *Store) CallToolAs(name string, args json.RawMessage, who string) (string, bool) {
	return s.CallToolCtx(name, args, AgentCtx{Who: who})
}

// CallToolCtx is the one agent door. Unscoped calls (who=me, and the older
// full-access agent tests) see the whole workspace. A scope limits every read,
// edit and label to one project plus the read-only global rules.
func (s *Store) CallToolCtx(name string, args json.RawMessage, ctx AgentCtx) (string, bool) {
	if ctx.Who != "me" {
		ctx.Who = "agent"
	}
	ctx.Scope = strings.ToLower(strings.TrimSpace(ctx.Scope))
	ctx.Session = strings.TrimSpace(ctx.Session)
	if name == "run_check" {
		if ctx.Scope != "" {
			s.mu.Lock()
			ok := s.scopeValidLocked(ctx.Scope)
			s.mu.Unlock()
			if !ok {
				return "refused: the project scope \"" + ctx.Scope + "\" is not in this workspace any more.", true
			}
		}
		return s.runCheck(ctx, args)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Scope != "" && !s.scopeValidLocked(ctx.Scope) {
		return "refused: the project scope \"" + ctx.Scope + "\" is not in this workspace. Add the project in Settings or use another profile.", true
	}
	s.curCtx = ctx
	defer func() { s.curCtx = AgentCtx{} }()
	return s.callToolLocked(name, args, ctx)
}

func (s *Store) callToolLocked(name string, args json.RawMessage, ctx AgentCtx) (string, bool) {
	who := ctx.Who
	scope := ctx.Scope
	switch name {
	case "get_scope":
		return s.toolGetScopeLocked(scope), false

	case "search_scope":
		return s.toolSearchScopeLocked(args, scope)

	case "list_stale":
		return s.toolListStaleLocked(scope), false

	case "mark_reviewed":
		return s.toolMarkReviewedLocked(args, ctx)

	case "flag_needs_review":
		return s.toolFlagNeedsReviewLocked(args, ctx)

	case "apply_patch":
		return s.toolApplyPatchLocked(args, ctx)

	case "create_file":
		return s.toolCreateFileLocked(args, ctx)

	case "list_labels":
		lists := s.idx.Lists
		if scope != "" {
			lists.Project = []string{scope}
		}
		b, _ := json.MarshalIndent(lists, "", "  ")
		return string(b), false

	case "add_label_value":
		var a struct {
			List  string `json:"list"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" && strings.EqualFold(strings.TrimSpace(a.List), "project") && !strings.EqualFold(strings.TrimSpace(a.Value), scope) {
			return "refused: a scoped agent cannot add another project. Use label values for kind, area or stage.", true
		}
		if err := s.addListLocked(a.List, a.Value, who); err != nil {
			return err.Error(), true
		}
		return "Added \"" + strings.TrimSpace(a.Value) + "\" to the " + strings.ToLower(strings.TrimSpace(a.List)) + " list. The page's + does the same.", false

	case "list_projects":
		type row struct {
			Project string `json:"project"`
			Items   int    `json:"items"`
			Parked  int    `json:"parked"`
		}
		m := map[string]*row{}
		for n, it := range s.idx.Items {
			if it.Missing || s.isRuleName(n) {
				continue
			}
			if scope != "" && !s.inScopeLocked(n, scope) {
				continue
			}
			p := it.Labels.Project
			if p == "" {
				p = "(none)"
			}
			r := m[p]
			if r == nil {
				r = &row{Project: p}
				m[p] = r
			}
			r.Items++
			if it.Labels.Stage == "parked" {
				r.Parked++
			}
		}
		out := make([]row, 0, len(m))
		for _, r := range m {
			out = append(out, *r)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Project < out[j].Project })
		b, _ := json.MarshalIndent(out, "", "  ")
		return string(b), false

	case "list_plans":
		plans := s.listPlansLocked()
		if scope != "" {
			kept := plans[:0]
			for _, v := range plans {
				if s.planInScopeLocked(s.planLocked(v.Plan), scope) {
					kept = append(kept, v)
				}
			}
			plans = kept
		}
		b, _ := json.MarshalIndent(plans, "", "  ")
		return string(b), false

	case "get_plan":
		var a struct {
			Plan string `json:"plan"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" {
			if _, ok := s.planRefInScopeLocked(a.Plan, scope); !ok {
				return "refused: no plan called \"" + a.Plan + "\" in your project scope (" + scope + "). Call list_plans.", true
			}
		}
		v, err := s.getPlanLocked(a.Plan)
		if err != nil {
			return err.Error(), true
		}
		if scope != "" {
			for i := range v.Tasks {
				kept := make([]string, 0, len(v.Tasks[i].Items))
				for _, n := range v.Tasks[i].Items {
					if s.inScopeLocked(n, scope) {
						kept = append(kept, n)
					}
				}
				v.Tasks[i].Items = kept
			}
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		return string(b), false

	case "create_plan":
		var a struct {
			Plan    string `json:"plan"`
			Title   string `json:"title"`
			Text    string `json:"text"`
			Project string `json:"project"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" {
			if strings.TrimSpace(a.Project) != "" && !strings.EqualFold(strings.TrimSpace(a.Project), scope) {
				return "refused: " + a.Project + " is outside your scope (" + scope + ").", true
			}
			a.Project = scope
		}
		nm, err := s.createPlanLocked(a.Plan, a.Title, a.Text, a.Project, who)
		if err != nil {
			return err.Error(), true
		}
		return "Created " + nm + ". Add the steps with add_task, in the order they will be done.", false

	case "remove_plan":
		var a struct {
			Plan string `json:"plan"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" {
			if _, ok := s.planRefInScopeLocked(a.Plan, scope); !ok {
				return "refused: no plan called \"" + a.Plan + "\" in your project scope (" + scope + ").", true
			}
		}
		out, err := s.removePlanLocked(a.Plan, who)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "add_task":
		var a struct {
			Plan  string   `json:"plan"`
			Text  string   `json:"text"`
			Items []string `json:"items"`
			Check string   `json:"check"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" {
			if _, ok := s.planRefInScopeLocked(a.Plan, scope); !ok {
				return "refused: no plan called \"" + a.Plan + "\" in your project scope (" + scope + ").", true
			}
			for _, n := range a.Items {
				if !s.inScopeLocked(n, scope) {
					return "refused: " + n + " is outside your project scope. A task can only declare items from " + scope + " and the global rules.", true
				}
			}
		}
		out, err := s.addTaskLocked(a.Plan, a.Text, a.Items, a.Check, who)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "start_task":
		var a struct {
			Plan string `json:"plan"`
			Task string `json:"task"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" {
			if _, ok := s.planRefInScopeLocked(a.Plan, scope); !ok {
				return "refused: no plan called \"" + a.Plan + "\" in your project scope (" + scope + ").", true
			}
		}
		out, err := s.startTaskLocked(a.Plan, a.Task, who)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "check_task":
		var a struct {
			Plan     string `json:"plan"`
			Task     string `json:"task"`
			Done     *bool  `json:"done"`
			Override bool   `json:"override"`
			Note     string `json:"note"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" {
			if _, ok := s.planRefInScopeLocked(a.Plan, scope); !ok {
				return "refused: no plan called \"" + a.Plan + "\" in your project scope (" + scope + ").", true
			}
		}
		done := true
		if a.Done != nil {
			done = *a.Done
		}
		out, err := s.checkTaskLocked(a.Plan, a.Task, done, a.Override, a.Note, who)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "remove_task":
		var a struct {
			Plan string `json:"plan"`
			Task string `json:"task"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" {
			if _, ok := s.planRefInScopeLocked(a.Plan, scope); !ok {
				return "refused: no plan called \"" + a.Plan + "\" in your project scope (" + scope + ").", true
			}
		}
		out, err := s.removeTaskLocked(a.Plan, a.Task, who)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "report_progress":
		var a struct {
			Plan string `json:"plan"`
			Task string `json:"task"`
			Note string `json:"note"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" {
			if _, ok := s.planRefInScopeLocked(a.Plan, scope); !ok {
				return "refused: no plan called \"" + a.Plan + "\" in your project scope (" + scope + ").", true
			}
		}
		out, err := s.reportProgressLocked(a.Plan, a.Task, a.Note, who)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "update_item":
		var a struct {
			Item   string `json:"item"`
			Text   string `json:"text"`
			Mode   string `json:"mode"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if !s.inScopeStrictLocked(a.Item, scope) {
			return "refused: " + a.Item + " is outside your scope or is a read-only rule.", true
		}
		ver, err := s.updateItemLocked(a.Item, a.Text, a.Mode, a.Reason, who)
		if err != nil {
			return err.Error(), true
		}
		msg := "Edited " + a.Item + ". The labels at the top are unchanged."
		if ver != "" {
			msg += " The old copy is " + ver + "."
		}
		return msg, false

	case "ask_for_pack":
		var req PackRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if strings.TrimSpace(req.Need) == "" && strings.TrimSpace(req.Plan) == "" {
			return "give a need, or a plan and a task", true
		}
		if scope != "" && strings.TrimSpace(req.Plan) != "" {
			if _, ok := s.planRefInScopeLocked(req.Plan, scope); !ok {
				return "refused: plan \"" + req.Plan + "\" is outside your project scope (" + scope + ").", true
			}
		}
		p, err := s.buildPackLockedScope(req, who, scope)
		if err != nil {
			return err.Error(), true
		}
		if scope != "" || (ctx.Who == "agent" && ctx.Session != "") {
			st := s.agentLocked(ctx.Session, scope)
			g := &packGrant{PackID: p.ID, Scope: scope, Names: map[string]bool{}, TopUpBudget: 2 * p.CapTokens, At: time.Now()}
			for _, n := range p.Names {
				g.Names[n] = true
			}
			st.Packs[p.ID] = g
			st.LastPack = p.ID
			pruneAgentPacks(st)
		}
		return p.Text, false

	case "handoff":
		var a struct {
			Plan    string `json:"plan"`
			Since   string `json:"since"`
			Project string `json:"project"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if scope != "" && strings.TrimSpace(a.Plan) != "" {
			if _, ok := s.planRefInScopeLocked(a.Plan, scope); !ok {
				return "refused: plan \"" + a.Plan + "\" is outside your project scope (" + scope + ").", true
			}
		}
		out, err := s.handoffLockedScope(a.Plan, a.Since, a.Project, scope)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "preview_pack":
		if ctx.Who != "me" && (scope != "" || ctx.Session != "") {
			return "refused: preview_pack is for the page only. Call ask_for_pack, which is logged and opens the top-up budget.", true
		}
		var req PackRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if strings.TrimSpace(req.Need) == "" && strings.TrimSpace(req.Plan) == "" {
			return "give a need, or a plan and a task", true
		}
		req.Preview = true
		p, err := s.buildPackLockedScope(req, "preview", scope)
		if err != nil {
			return err.Error(), true
		}
		return p.Text, false

	case "pack_feedback":
		var a struct {
			Pack    string   `json:"pack"`
			Enough  *bool    `json:"enough"`
			Missing []string `json:"missing"`
			Note    string   `json:"note"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if a.Enough == nil {
			return "say enough: true if the pack had what you needed, false if not", true
		}
		if scope != "" {
			ok := false
			for _, e := range s.readLog(4000) {
				if e.Action == "pack" && e.Pack == a.Pack && (strings.EqualFold(e.Scope, scope) || strings.EqualFold(e.Project, scope)) {
					ok = true
					break
				}
			}
			if !ok {
				return "refused: pack " + a.Pack + " is not one of yours in scope " + scope + ".", true
			}
		}
		out, err := s.packFeedbackLocked(a.Pack, *a.Enough, a.Missing, a.Note)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "read_items":
		if scope != "" || (ctx.Who == "agent" && ctx.Session != "") {
			return s.toolReadItemsScopedLocked(args, ctx)
		}
		var a struct {
			Items []string `json:"items"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if len(a.Items) == 0 {
			return "give one or more item names", true
		}
		var b strings.Builder
		total := 0
		for _, n := range a.Items {
			it := s.idx.Items[n]
			if it == nil {
				fmt.Fprintf(&b, "--- %s ---\nno item with that name. Use ask_for_pack to see the names.\n\n", n)
				continue
			}
			if it.Missing {
				fmt.Fprintf(&b, "--- %s ---\nthe file is gone from the folder.\n\n", n)
				continue
			}
			text, err := s.readBodyLocked(n)
			if err != nil {
				fmt.Fprintf(&b, "--- %s ---\n%s\n\n", n, err)
				continue
			}
			if len(text) > readMaxOne {
				cut := readMaxOne
				for cut > 0 && !utf8.RuneStart(text[cut]) {
					cut--
				}
				text = text[:cut] + "\n[cut at 8 MB]"
			}
			if total+len(text) > readMaxTotal {
				b.WriteString("--- the rest was not sent: 200 KB is the most one call may return ---\n")
				break
			}
			total += len(text)
			fmt.Fprintf(&b, "--- %s · labels: %s ---\n", n, labelsLine(it.Labels))
			if it.Labels.Stage == "parked" {
				b.WriteString("note: this item is parked. It is outdated and was kept out of the pack.\n")
			}
			b.WriteString(text)
			if !strings.HasSuffix(text, "\n") {
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
		s.log(logEntry{Who: who, Action: "read_items", Names: cleanNames(a.Items)})
		return b.String(), false

	case "read_item_versions":
		var a struct {
			Item string `json:"item"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if a.Item == "" {
			return "name one item", true
		}
		if !s.inScopeLocked(a.Item, scope) {
			return "refused: " + a.Item + " is outside your project scope (" + scope + ").", true
		}
		if s.idx.Items[a.Item] == nil {
			return "no item called " + a.Item + ". Use ask_for_pack to see the names.", true
		}
		ents, err := os.ReadDir(filepath.Join(s.vers, a.Item))
		if err != nil || len(ents) == 0 {
			return "no saved copies for " + a.Item + ". A copy is made before every change.", false
		}
		names := make([]string, 0, len(ents))
		for _, e := range ents {
			if !e.IsDir() {
				names = append(names, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		if len(names) > 10 {
			names = names[:10]
		}
		return "Saved copies of " + a.Item + ", newest first:\n" + strings.Join(names, "\n"), false

	case "file_item":
		var a struct {
			Title  string `json:"title"`
			Text   string `json:"text"`
			Labels Labels `json:"labels"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		nm := slugName(a.Title)
		if nm == "" {
			return "the title has no letters or digits. Give a title with words in it.", true
		}
		nm += ".md"
		for existing := range s.idx.Items {
			if strings.EqualFold(existing, nm) {
				return "an item called " + existing + " already exists. Choose another title, or call label_item to change it.", true
			}
		}
		lb := a.Labels
		if scope != "" {
			if strings.TrimSpace(lb.Project) != "" && !strings.EqualFold(strings.TrimSpace(lb.Project), scope) {
				return "refused: " + lb.Project + " is outside your scope (" + scope + "). A new note stays in your project.", true
			}
			lb.Project = scope
		}
		// from is provenance, not a free label: an agent cannot claim to be you.
		lb.From = who
		trimLabels(&lb)
		if err := s.validateLabels(lb); err != nil {
			return err.Error(), true
		}
		text := strings.TrimLeft(a.Text, "\r\n")
		var buf []byte
		if !lb.IsEmpty() {
			buf = append(buf, buildFile(nil, headerInfo{}, lb)...)
		}
		buf = append(buf, []byte(text)...)
		if len(buf) == 0 || buf[len(buf)-1] != '\n' {
			buf = append(buf, '\n')
		}
		p := filepath.Join(s.items, nm)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return "could not write " + nm + ": " + err.Error(), true
		}
		if _, err := f.Write(buf); err != nil {
			_ = f.Close()
			return "could not write " + nm + ": " + err.Error(), true
		}
		_ = f.Close()
		if err := s.scanLocked(); err != nil {
			return "filed " + nm + ", but the scan failed: " + err.Error(), true
		}
		if it := s.idx.Items[nm]; it != nil {
			it.Reviewed = nowMs()
			s.idx.Rev++
			s.saveIndex()
			s.log(logEntry{Who: who, Action: "file", Item: nm, After: &lb, AfterHash: it.Hash, Rev: s.idx.Rev})
		} else {
			s.log(logEntry{Who: who, Action: "file", Item: nm, After: &lb})
		}
		s.pushUndo(undoStep{Kind: "file", Item: nm})
		return "Filed items/" + nm + " with labels: " + labelsLine(lb), false

	case "label_item":
		var a struct {
			Item   string `json:"item"`
			Mode   string `json:"mode"`
			Labels Labels `json:"labels"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if !s.inScopeStrictLocked(a.Item, scope) {
			return "refused: " + a.Item + " is outside your scope or is a read-only rule.", true
		}
		it := s.idx.Items[a.Item]
		if it == nil {
			return "no item called " + a.Item + ". Use ask_for_pack to see the names.", true
		}
		lb := it.Labels
		if strings.EqualFold(a.Mode, "replace") {
			lb = a.Labels
			lb.From = who
		} else {
			if a.Labels.Project != "" {
				lb.Project = a.Labels.Project
			}
			if a.Labels.Kind != "" {
				lb.Kind = a.Labels.Kind
			}
			if a.Labels.Area != "" {
				lb.Area = a.Labels.Area
			}
			if a.Labels.Stage != "" {
				lb.Stage = a.Labels.Stage
			}
			lb.From = who
			for _, l := range a.Labels.Links {
				found := false
				for _, x := range lb.Links {
					if x == l {
						found = true
						break
					}
				}
				if !found {
					lb.Links = append(lb.Links, l)
				}
			}
		}
		if scope != "" {
			if lb.Project != "" && !strings.EqualFold(lb.Project, scope) {
				return "refused: an item in scope " + scope + " cannot be moved to project " + lb.Project + ".", true
			}
			lb.Project = scope
		}
		trimLabels(&lb)
		before := it.Labels
		if before.Equal(lb) {
			return a.Item + " already has these labels.", false
		}
		ver, err := s.applyLabels(a.Item, lb, "label", who)
		if err != nil {
			return err.Error(), true
		}
		s.pushUndo(undoStep{Kind: "label", Item: a.Item, Before: before, Ver: ver, Label: "labels of " + a.Item})
		return "Labelled " + a.Item + ": " + labelsLine(lb), false
	}
	return "no tool called " + name, true
}

func slugName(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case unicode.IsLetter(r):
			b.WriteRune(r)
			dash = false
		default:
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if r := []rune(s); len(r) > 80 {
		s = strings.Trim(string(r[:80]), "-")
	}
	switch s {
	case "con", "prn", "aux", "nul", "com1", "com2", "com3", "com4",
		"lpt1", "lpt2", "lpt3", "clock$":
		s += "-item"
	}
	return s
}

// toolList is the MCP tool list. Both the page process and the stdio process
// use this one list.
func toolList() []map[string]any {
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	schema := func(props map[string]any, required ...string) map[string]any {
		props["folder"] = str("optional folder name or path. Default: the active folder. Call list_folders.")
		m := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			m["required"] = required
		}
		return m
	}
	num := func(d string) map[string]any { return map[string]any{"type": "integer", "description": d} }
	arr := func(d string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": d}
	}
	labels := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"project": str("one value from list_labels.project"),
			"kind":    str("one value from list_labels.kind"),
			"area":    str("one value from list_labels.area"),
			"stage":   str("one value from list_labels.stage"),
			"from":    str("me or agent"),
			"link":    arr("item names this item points to"),
		},
	}
	return []map[string]any{
		{"name": "get_scope",
			"description": "Start here. Shows what you may work on: your project (or all projects), the global rules, open checks, stale files, and the read gate. Use it before your first pack.",
			"inputSchema": schema(map[string]any{})},
		{"name": "list_folders",
			"description": "Every brain folder, with its name, path, item count and which one is active. Folder tools take an optional folder argument. A scoped agent sees only its own workspace scope.",
			"inputSchema": schema(map[string]any{})},
		{"name": "search_scope",
			"description": "Find items in your scope by words in the title or text. Returns names, labels and one short line per hit, not full text. Use read_items (inside a pack's top-up budget) for the full text.",
			"inputSchema": schema(map[string]any{
				"query": str("words to find"),
				"limit": num("hits to return. Default 10, most 20."),
			}, "query")},
		{"name": "list_stale",
			"description": "Files in your scope that may be outdated: a linked file changed after them, or a reviewer flagged them. Revise them and call mark_reviewed.",
			"inputSchema": schema(map[string]any{})},
		{"name": "mark_reviewed",
			"description": "Clear the needs-update mark on an item in your scope after you checked or revised it. The edit itself also clears it.",
			"inputSchema": schema(map[string]any{"item": str("the item name")}, "item")},
		{"name": "flag_needs_review",
			"description": "Ask for a file in your scope to be revised later, with a short reason. It shows in the needs-update list on the page and in list_stale.",
			"inputSchema": schema(map[string]any{
				"item":   str("the item name"),
				"reason": str("one short line: what is out of date"),
			}, "item", "reason")},
		{"name": "list_labels",
			"description": "Every value the app accepts for project, kind, area, stage and from. Call this before you file or label an item.",
			"inputSchema": schema(map[string]any{})},
		{"name": "add_label_value",
			"description": "Add a new value to the project, kind, area or stage list. Use it when the value you need is not in list_labels. The page's + does the same.",
			"inputSchema": schema(map[string]any{
				"list":  str("project, kind, area or stage"),
				"value": str("the new value, one line, 80 characters at most"),
			}, "list", "value")},
		{"name": "list_projects",
			"description": "Each project with how many items and parked files it has. A scoped agent sees only its own project. Use get_scope for paths and allowed checks.",
			"inputSchema": schema(map[string]any{})},
		{"name": "list_plans",
			"description": "Every plan with how many tasks are done and which one is being worked on now.",
			"inputSchema": schema(map[string]any{})},
		{"name": "get_plan",
			"description": "One plan with its tasks in order, each with a state and the items it needs.",
			"inputSchema": schema(map[string]any{"plan": str("the plan name")}, "plan")},
		{"name": "create_plan",
			"description": "Make a plan: a kind=plan note plus a record of tasks. Use it when the work is more than one step. Then add the steps with add_task, in the order they will be done.",
			"inputSchema": schema(map[string]any{
				"plan":    str("the plan name. It becomes the file name, like stage-3."),
				"title":   str("one line for the top of the note"),
				"text":    str("the plan in your own words, in Markdown"),
				"project": str("one value from list_labels.project"),
			}, "plan", "title")},
		{"name": "remove_plan",
			"description": "Remove a plan record. The plan note stays in items\\ and becomes a note; its text is not deleted. Undo brings the plan back.",
			"inputSchema": schema(map[string]any{"plan": str("the plan name")}, "plan")},
		{"name": "add_task",
			"description": "Add one task to a plan. Tasks keep the order you add them, and a task never moves. Set check to a registered check name (run_check) to make check_task verify a passing run before the task can close.",
			"inputSchema": schema(map[string]any{
				"plan":  str("the plan name"),
				"text":  str("what to do, one line"),
				"items": arr("item names this task needs"),
				"check": str("optional registered check name in this project. check_task then needs a passing run at the current revision."),
			}, "plan", "text")},
		{"name": "start_task",
			"description": "Mark one task as the one being worked on now. Name it by number (2), id (t2) or a few words of its text.",
			"inputSchema": schema(map[string]any{
				"plan": str("the plan name"),
				"task": str("the task"),
			}, "plan", "task")},
		{"name": "check_task",
			"description": "Mark a task done. If the task has a check, close it only after run_check passed with exit 0 at the current workspace revision. Send done=false to open it again. override=true with a short note closes a task without a pass; the override is logged. An override with no note is refused.",
			"inputSchema": schema(map[string]any{
				"plan":     str("the plan name"),
				"task":     str("the task"),
				"done":     map[string]any{"type": "boolean", "description": "false opens the task again. Default true."},
				"override": map[string]any{"type": "boolean", "description": "close without a passing check. Give a note."},
				"note":     str("why the override is needed"),
			}, "plan", "task")},
		{"name": "remove_task",
			"description": "Remove one task from a plan. Use it when a task was added by mistake.",
			"inputSchema": schema(map[string]any{
				"plan": str("the plan name"),
				"task": str("the task"),
			}, "plan", "task")},
		{"name": "report_progress",
			"description": "Add a short note to a task or to the plan. It goes into the plan record and the log.",
			"inputSchema": schema(map[string]any{
				"plan": str("the plan name"),
				"task": str("the task. Leave it out to note on the plan itself."),
				"note": str("one or two lines"),
			}, "plan", "note")},
		{"name": "ask_for_pack",
			"description": "The mandatory read door. Ask for one task-sized pack: the global rules, full text or a marked excerpt of matching items in your scope, their labels and paths, and titles for weak matches. Nothing is hidden: the pack says what it left out. Parked items never send text. The pack id starts a top-up budget for read_items. Call this before reading or editing.",
			"inputSchema": schema(map[string]any{
				"project": str("the project to work in, as list_labels shows it. A scoped agent can only use its own project."),
				"need":    str("what you are about to do, in your own words"),
				"labels":  labels,
				"cap":     num("token cap for full text. Default 1500, most 200000. Large items come as marked excerpts; raise the cap for more full text."),
				"plan":    str("a plan name. With task, the task's declared items go first."),
				"task":    str("the task. Leave it out to use the task you started."),
			})},
		{"name": "handoff",
			"description": "A small resume brief for a long conversation: the plan and its next task, changes since a time or pack, open decisions and questions, and the declared items. Use it when you come back to a project after a gap.",
			"inputSchema": schema(map[string]any{
				"plan":    str("the plan name. Leave it out for a project-only brief."),
				"since":   str("an RFC3339 time, or a pack id. Leave it out for the last 10 changes."),
				"project": str("one project, as list_labels shows it"),
			})},
		{"name": "read_items",
			"description": "Top-up read after a pack. Only items named in the current pack or declared by its task can be read, and only inside the top-up budget (2x the pack's detail cap). Spend it, then call ask_for_pack again with a new need. Every read is logged. A scoped agent can never read outside its project scope.",
			"inputSchema": schema(map[string]any{
				"items":  arr("item names, as the pack shows them"),
				"pack":   str("optional pack id. Default: your latest pack."),
				"reason": str("optional one line: why you need the full text"),
			}, "items")},
		{"name": "read_item_versions",
			"description": "The saved copies of one item, newest first. A copy is made before every change.",
			"inputSchema": schema(map[string]any{"item": str("the item name")}, "item")},
		{"name": "apply_patch",
			"description": "Safe small edits to one text file: give old text and new text for each edit. Each old text must occur exactly once. Saves a full copy first; Undo restores it. Works for code files up to 8 MB.",
			"inputSchema": schema(map[string]any{
				"item":   str("the item name, like myapp\\src\\main.go"),
				"reason": str("one short line: why the edit"),
				"edits": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"old": str("exact text to find; it must occur once"),
							"new": str("replacement text"),
						},
						"required": []string{"old", "new"},
					},
					"description": "edits in order, at most 200",
				},
			}, "item", "edits")},
		{"name": "create_file",
			"description": "Make a new text file inside your project folder (or inside the project you name when unscoped). The path is relative, like src\\notes.txt. Hidden and ignored folders are refused. Saves an undo step.",
			"inputSchema": schema(map[string]any{
				"project": str("the project name. A scoped agent can only use its own project."),
				"path":    str("relative path inside the project"),
				"text":    str("the file text, up to 8 MB"),
			}, "path", "text")},
		{"name": "run_check",
			"description": "Run a check that the user registered for your project. The user sets the commands in Settings; you can only name them. The run has a timeout, records its exit code and the workspace revision, and saves its log. Use it before check_task when a task has a check.",
			"inputSchema": schema(map[string]any{
				"project": str("the project name"),
				"check":   str("the registered check name"),
			}, "check")},
		{"name": "file_item",
			"description": "File a new note. The title becomes the file name, in lower case with dashes. It never overwrites: if the name exists you get an error.",
			"inputSchema": schema(map[string]any{
				"title":  str("the title. The app uses it as the file name."),
				"text":   str("the body, in Markdown"),
				"labels": labels,
			}, "title", "text")},
		{"name": "update_item",
			"description": "Change the text of one item in your scope (notes, project files, but not read-only rules). The labels at the top stay exactly as they are. Text up to 8 MB. A full copy of the old file is saved first, and Undo restores it byte for byte.",
			"inputSchema": schema(map[string]any{
				"item":   str("the item name"),
				"text":   str("the new body, in Markdown"),
				"mode":   str("replace (default) or append"),
				"reason": str("one short line: why the edit"),
			}, "item", "text")},
		{"name": "label_item",
			"description": "Change the labels of one item. mode add keeps the labels it has and sets the ones you give. mode replace sets all of them. The app saves a copy of the file first.",
			"inputSchema": schema(map[string]any{
				"item":   str("the item name"),
				"mode":   str("add or replace. Default add."),
				"labels": labels,
			}, "item")},
		{"name": "pack_feedback",
			"description": "Say whether one pack was enough. Use the id in the pack head. The app logs the verdict and the names you missed, so the labels and the cap can be tuned from evidence. This is a read of your own session, not a change to a file.",
			"inputSchema": schema(map[string]any{
				"pack":    str("the pack id, like p-20261213-101500.123"),
				"enough":  map[string]any{"type": "boolean", "description": "true if the pack had what you needed, false if not"},
				"missing": arr("item names that were missing, when enough is false"),
				"note":    str("one short line: what was wrong or what worked"),
			}, "pack", "enough")},
	}
}
