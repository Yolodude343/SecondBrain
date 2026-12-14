package main

import (
	"encoding/json"
	"errors"
	"fmt"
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
	packMaxCap     = 50000
	readMaxTotal   = 200 << 10
	readMaxOne     = 100 << 10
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
}

type packBuild struct {
	ID           string
	Text         string
	DetailTokens int
	TotalTokens  int
	Layer1       int
	Layer2       int
	Layer3       int
	Parked       int
	NotRelated   int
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
	tok, err := loadTokenizer()
	if err != nil {
		return packBuild{}, err
	}
	req.Project = strings.TrimSpace(req.Project)
	req.Need = strings.TrimSpace(req.Need)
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
			declared[n] = t.ID
		}
	}

	type cand struct {
		it       *Item
		score    int
		why      []string
		project  bool
		declared bool
	}
	var all []cand
	notRelated := 0
	for _, it := range s.idx.Items {
		if it.Missing {
			continue
		}
		sc, why := scoreItem(it, req)
		c := cand{it: it, score: sc, why: why, project: req.Project != "" && it.Labels.Project == req.Project}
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
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return strings.ToLower(all[i].it.Name) < strings.ToLower(all[j].it.Name)
	})

	var body strings.Builder
	if taskLine != "" {
		body.WriteString("TASK " + taskLine + "\n")
		names := make([]string, 0, len(declared))
		for n := range declared {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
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
	used := 0
	l1, l2, l3, parked, demoted := 0, 0, 0, 0, 0
	titles := make([]string, 0, 16)
	names := make([]string, 0, 16)

	for _, c := range all {
		if c.it.Labels.Stage == "parked" {
			parked++
			continue
		}
		meta := "### " + c.it.Name + "\n" +
			"labels: " + labelsLine(c.it.Labels) + "\n" +
			"why: " + strings.Join(c.why, ", ") + "\n" +
			"path: " + c.it.Path + "\n"
		if c.declared || c.project || c.score >= 3 {
			text, err := s.readBodyLocked(c.it.Name)
			item := meta + bodyBlock(text, tok.Count(text))
			itemTok := tok.Count(item)
			if err == nil && used+itemTok <= capTokens {
				body.WriteString(item)
				used += itemTok
				l1++
				names = append(names, "L1 "+c.it.Name)
				continue
			}
			if err == nil {
				demoted++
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
				continue
			}
		}
		l3++
		titles = append(titles, "- "+c.it.Name)
		names = append(names, "L3 "+c.it.Name)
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
		}
	}
	if len(parkedNames) > 0 {
		body.WriteString("PARKED · no text sent\n")
		body.WriteString(strings.Join(parkedNames, "\n"))
		body.WriteString("\n\n")
	}

	body.WriteString("NOT IN THIS PACK\n")
	fmt.Fprintf(&body, "%d item(s) in the folder · %d with full text · %d title and line · %d title only · %d parked · %d not related\n", l1+l2+l3+parked+notRelated, l1, l2, l3, parked, notRelated)

	bodyText := body.String()
	// The head prints the token count of the whole pack, so the number is part
	// of what it counts. Render it until the number equals the real count.
	head, total := "", 0
	for i := 0; i < 8; i++ {
		head = s.packHead(req, id, capTokens, used, total, l1, l2, parked, demoted)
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
	note += fmt.Sprintf(" detail=%d total=%d layer1=%d layer2=%d layer3=%d parked=%d", used, total, l1, l2, l3, parked)
	if !req.Preview {
		s.log(logEntry{
			Who: who, Action: "pack", Pack: id, Project: req.Project, Need: req.Need,
			Detail: used, Tokens: total, CapHit: demoted > 0,
			Layers: fmt.Sprintf("%d/%d/%d/%d", l1, l2, l3, parked), Names: names, Note: note,
		})
	}
	return packBuild{
		ID:           id,
		Text:         out,
		DetailTokens: used,
		TotalTokens:  total,
		Layer1:       l1,
		Layer2:       l2,
		Layer3:       l3,
		Parked:       parked,
		NotRelated:   notRelated,
	}, nil
}

// handoffLocked builds a small resume brief for an agent that comes back after
// a long gap. It uses the plan, the changes since a time or pack, the open
// decisions and questions, and the next task. It never copies a full file.
func (s *Store) handoffLocked(plan, since, project string) (string, error) {
	var p *Plan
	if strings.TrimSpace(plan) != "" {
		p = s.planLocked(plan)
		if p == nil {
			return "", fmt.Errorf("no plan called %q. Call list_plans first", plan)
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
		case "pack", "pack-feedback", "read_items", "handoff", "theme", "settings", "backup", "backup-all":
			continue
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
				b.WriteString("declared items: " + strings.Join(use.Items, ", ") + "\n")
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
		b.WriteString("\nStart with the declared items. Call read_items for one by name.\n")
		return b.String()
	}

	out := render(10)
	tok, err := loadTokenizer()
	if err == nil {
		capTokens := s.cfg.Cap
		if capTokens <= 0 {
			capTokens = packDefaultCap
		}
		for n := 10; n > 3 && tok.Count(out) > capTokens; n -= 2 {
			out = render(n)
		}
		out = fmt.Sprintf("%s\ntokens: %d\n", out, tok.Count(out))
	}
	s.log(logEntry{Who: "agent", Action: "handoff", Item: plan, Note: sinceText, Tokens: len(out)})
	return out, nil
}

func (s *Store) packHead(req PackRequest, id string, capTokens, detail, total, l1, l2, parked, demoted int) string {
	var b strings.Builder
	b.WriteString("Second Brain pack\n")
	b.WriteString("pack: " + id + "\n")
	name := s.folderName
	if name == "" {
		name = folderBaseName(s.root)
	}
	b.WriteString("folder: " + name + "\n")
	if req.Project != "" {
		b.WriteString("project: " + req.Project + "\n")
	}
	if req.Need != "" {
		b.WriteString("need: " + trimRunes(req.Need, 200) + "\n")
	}
	fmt.Fprintf(&b, "cap: %d tokens · detail: %d tokens · whole pack: %d tokens\n\n", capTokens, detail, total)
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

// scoreItem counts matches: same project 2, a label match 1, a need word in
// the name 2, in the title 1, in the labels 1, or in a link 1. The why line is
// printed in the pack, so the user can see why an item was sent.
func scoreItem(it *Item, req PackRequest) (int, []string) {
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
			}
		}
	}
	return score, why
}

// readBodyLocked returns the text below the header. The header is not sent:
// the labels are already in the pack.
func (s *Store) readBodyLocked(name string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(s.items, name))
	if err != nil {
		return "", err
	}
	body, note := decodeText(raw)
	if note != "" {
		return "", errors.New(note)
	}
	h := parseHeader(body)
	if !h.has {
		return strings.ToValidUTF8(string(body), ""), nil
	}
	return strings.ToValidUTF8(string(body[h.end:]), ""), nil
}

// CallTool runs one MCP tool. The text it returns goes to the agent as it is.
func (s *Store) CallTool(name string, args json.RawMessage) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.callToolLocked(name, args)
}

func (s *Store) callToolLocked(name string, args json.RawMessage) (string, bool) {
	switch name {
	case "list_labels":
		b, _ := json.MarshalIndent(s.idx.Lists, "", "  ")
		return string(b), false

	case "add_label_value":
		var a struct {
			List  string `json:"list"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if err := s.addListLocked(a.List, a.Value, "agent"); err != nil {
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
		for _, it := range s.idx.Items {
			if it.Missing {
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
		b, _ := json.MarshalIndent(s.listPlansLocked(), "", "  ")
		return string(b), false

	case "get_plan":
		var a struct {
			Plan string `json:"plan"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		v, err := s.getPlanLocked(a.Plan)
		if err != nil {
			return err.Error(), true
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
		nm, err := s.createPlanLocked(a.Plan, a.Title, a.Text, a.Project, "agent")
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
		out, err := s.removePlanLocked(a.Plan, "agent")
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "add_task":
		var a struct {
			Plan  string   `json:"plan"`
			Text  string   `json:"text"`
			Items []string `json:"items"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		out, err := s.addTaskLocked(a.Plan, a.Text, a.Items)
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
		out, err := s.startTaskLocked(a.Plan, a.Task)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "check_task":
		var a struct {
			Plan string `json:"plan"`
			Task string `json:"task"`
			Done *bool  `json:"done"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		done := true
		if a.Done != nil {
			done = *a.Done
		}
		out, err := s.checkTaskLocked(a.Plan, a.Task, done)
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
		out, err := s.removeTaskLocked(a.Plan, a.Task)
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
		out, err := s.reportProgressLocked(a.Plan, a.Task, a.Note)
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
		ver, err := s.updateItemLocked(a.Item, a.Text, a.Mode, a.Reason, "agent")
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
		p, err := s.buildPackLocked(req, "agent")
		if err != nil {
			return err.Error(), true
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
		out, err := s.handoffLocked(a.Plan, a.Since, a.Project)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "preview_pack":
		var req PackRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "bad arguments: " + err.Error(), true
		}
		if strings.TrimSpace(req.Need) == "" && strings.TrimSpace(req.Plan) == "" {
			return "give a need, or a plan and a task", true
		}
		req.Preview = true
		p, err := s.buildPackLocked(req, "preview")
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
		out, err := s.packFeedbackLocked(a.Pack, *a.Enough, a.Missing, a.Note)
		if err != nil {
			return err.Error(), true
		}
		return out, false

	case "read_items":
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
				text = text[:cut] + "\n[cut at 100 KB]"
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
		s.log(logEntry{Who: "agent", Action: "read_items", Names: cleanNames(a.Items)})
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
		if lb.From == "" {
			lb.From = "agent"
		}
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
		s.log(logEntry{Who: "agent", Action: "file", Item: nm, After: &lb})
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
		it := s.idx.Items[a.Item]
		if it == nil {
			return "no item called " + a.Item + ". Use ask_for_pack to see the names.", true
		}
		lb := it.Labels
		if strings.EqualFold(a.Mode, "replace") {
			lb = a.Labels
			if lb.From == "" {
				lb.From = "agent"
			}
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
			if a.Labels.From != "" {
				lb.From = a.Labels.From
			} else {
				lb.From = "agent"
			}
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
		trimLabels(&lb)
		before := it.Labels
		if before.Equal(lb) {
			return a.Item + " already has these labels.", false
		}
		ver, err := s.applyLabels(a.Item, lb, "label", "agent")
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
		{"name": "list_folders",
			"description": "Every brain folder, with its name, path, item count and which one is active. Folder tools take an optional folder argument.",
			"inputSchema": schema(map[string]any{})},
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
			"description": "Each project with how many items and how many parked items it has.",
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
			"description": "Add one task to a plan. Tasks keep the order you add them, and a task never moves.",
			"inputSchema": schema(map[string]any{
				"plan":  str("the plan name"),
				"text":  str("what to do, one line"),
				"items": arr("item names this task needs"),
			}, "plan", "text")},
		{"name": "start_task",
			"description": "Mark one task as the one being worked on now. Name it by number (2), id (t2) or a few words of its text.",
			"inputSchema": schema(map[string]any{
				"plan": str("the plan name"),
				"task": str("the task"),
			}, "plan", "task")},
		{"name": "check_task",
			"description": "Mark a task done. The answer says how many are done and which one is next. Send done=false to open it again.",
			"inputSchema": schema(map[string]any{
				"plan": str("the plan name"),
				"task": str("the task"),
				"done": map[string]any{"type": "boolean", "description": "false opens the task again. Default true."},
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
			"description": "Ask for one task-sized pack. You get full text of the items that match the project, their labels, a one-line reason, and the path. Items that only match a little are titles only, and nothing is hidden: the pack says how many items it left out. Parked items never send text. Start here.",
			"inputSchema": schema(map[string]any{
				"project": str("the project to work in, as list_labels shows it"),
				"need":    str("what you are about to do, in your own words"),
				"labels":  labels,
				"cap":     num("token cap for full text. Default 1500, most 50000."),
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
		{"name": "preview_pack",
			"description": "Build a pack without sending it and without a log line. Use it to see what an agent would get for a need and how many tokens it costs.",
			"inputSchema": schema(map[string]any{
				"project": str("the project to work in"),
				"need":    str("what you are about to do"),
				"labels":  labels,
				"cap":     num("token cap for full text. Default 1500, most 50000."),
				"plan":    str("a plan name"),
				"task":    str("the task"),
			})},
		{"name": "read_items",
			"description": "Full text of one or more items by name. Use it when a pack gives you a title only. Parked items come with a warning.",
			"inputSchema": schema(map[string]any{"items": arr("item names, as the pack shows them")}, "items")},
		{"name": "read_item_versions",
			"description": "The saved copies of one item, newest first. A copy is made before every change.",
			"inputSchema": schema(map[string]any{"item": str("the item name")}, "item")},
		{"name": "file_item",
			"description": "File a new note. The title becomes the file name, in lower case with dashes. It never overwrites: if the name exists you get an error.",
			"inputSchema": schema(map[string]any{
				"title":  str("the title. The app uses it as the file name."),
				"text":   str("the body, in Markdown"),
				"labels": labels,
			}, "title", "text")},
		{"name": "update_item",
			"description": "Change the text of one item. The labels at the top stay exactly as they are. A full copy of the old file is saved first, and Undo restores it byte for byte.",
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
