package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Task is one step of a plan. The order in the slice is the order on the
// screen, and a task never moves.
type Task struct {
	ID    string   `json:"id"`
	Text  string   `json:"text"`
	State string   `json:"state"` // todo, doing, done
	Items []string `json:"items,omitempty"`
	Note  string   `json:"note,omitempty"`
	At    string   `json:"at,omitempty"`
	Done  string   `json:"done,omitempty"`
	Check string   `json:"check,omitempty"`
}

// Plan is the record behind a kind=plan note. Tasks live here, not in the
// file: the note is the human text, the record drives the progress bars.
type Plan struct {
	Name      string `json:"name"`
	Title     string `json:"title"`
	Note      string `json:"note,omitempty"`
	At        string `json:"at"`
	Tasks     []Task `json:"tasks"`
	Dismissed bool   `json:"dismissed,omitempty"`
}

type taskView struct {
	N     int      `json:"n"`
	ID    string   `json:"id"`
	Text  string   `json:"text"`
	State string   `json:"state"`
	Items []string `json:"items,omitempty"`
	Note  string   `json:"note,omitempty"`
	At    string   `json:"at,omitempty"`
	Done  string   `json:"done,omitempty"`
	Check string   `json:"check,omitempty"`
}

type planView struct {
	Plan    string     `json:"plan"`
	Title   string     `json:"title"`
	Project string     `json:"project,omitempty"`
	Total   int        `json:"total"`
	Done    int        `json:"done"`
	Doing   string     `json:"doing,omitempty"`
	Note    string     `json:"note,omitempty"`
	Tasks   []taskView `json:"tasks"`
}

// clonePlan copies a plan deep enough that undoing a step cannot change the
// record it was taken from.
func clonePlan(p *Plan) *Plan {
	if p == nil {
		return nil
	}
	q := *p
	q.Tasks = append([]Task(nil), p.Tasks...)
	for i := range q.Tasks {
		q.Tasks[i].Items = append([]string(nil), p.Tasks[i].Items...)
	}
	return &q
}

// planCol is one plan as the screen needs it: the tasks, the progress, and the
// project that the note carries.
type planCol struct {
	Plan      string     `json:"plan"`
	Title     string     `json:"title"`
	Project   string     `json:"project,omitempty"`
	Total     int        `json:"total"`
	Done      int        `json:"done"`
	Doing     string     `json:"doing,omitempty"`
	Dismissed bool       `json:"dismissed,omitempty"`
	Tasks     []taskView `json:"tasks"`
}

func (s *Store) planColsLocked() []planCol {
	out := make([]planCol, 0, len(s.idx.Plans))
	for _, p := range s.allPlansLocked() {
		c := planCol{Plan: p.Name, Title: p.Title, Total: len(p.Tasks), Dismissed: p.Dismissed, Tasks: []taskView{}}
		if it := s.idx.Items[p.Name]; it != nil {
			c.Project = it.Labels.Project
		}
		for i, t := range p.Tasks {
			c.Tasks = append(c.Tasks, taskView{N: i + 1, ID: t.ID, Text: t.Text, State: t.State, Items: t.Items, Note: t.Note, Check: t.Check})
			if t.State == "done" {
				c.Done++
			}
			if t.State == "doing" {
				c.Doing = t.Text
			}
		}
		out = append(out, c)
	}
	return out
}

type planSummary struct {
	Plan    string `json:"plan"`
	Title   string `json:"title"`
	Project string `json:"project,omitempty"`
	Total   int    `json:"total"`
	Done    int    `json:"done"`
	Doing   string `json:"doing,omitempty"`
}

// planVisible keeps a plan out of sight when its note is gone. A deleted note
// must not leave a plan that still answers with old tasks.
func (s *Store) planVisible(name string) bool {
	it := s.idx.Items[name]
	return it != nil && !it.Missing
}

func (s *Store) planLocked(name string) *Plan {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	if p := s.idx.Plans[name]; p != nil && s.planVisible(p.Name) {
		return p
	}
	plain := strings.TrimSuffix(name, ".md")
	for k, p := range s.idx.Plans {
		if strings.EqualFold(strings.TrimSuffix(k, ".md"), plain) && s.planVisible(p.Name) {
			return p
		}
	}
	// A note labelled kind=plan, made by hand, has no record yet. Adopt it.
	for k, it := range s.idx.Items {
		if it.Labels.Kind != "plan" {
			continue
		}
		if strings.EqualFold(strings.TrimSuffix(k, ".md"), plain) {
			p := &Plan{Name: k, Title: it.Line, At: now()}
			s.idx.Plans[k] = p
			return p
		}
	}
	return nil
}

func (s *Store) allPlansLocked() []*Plan {
	seen := map[string]bool{}
	out := make([]*Plan, 0, len(s.idx.Plans)+1)
	for n, p := range s.idx.Plans {
		if p == nil || !s.planVisible(n) {
			continue
		}
		out = append(out, p)
		seen[n] = true
	}
	for n, it := range s.idx.Items {
		if it.Labels.Kind == "plan" && !seen[n] && !it.Missing {
			out = append(out, &Plan{Name: n, Title: it.Line})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (s *Store) listPlansLocked() []planSummary {
	out := make([]planSummary, 0, 4)
	for _, p := range s.allPlansLocked() {
		v := planSummary{Plan: p.Name, Title: p.Title, Total: len(p.Tasks)}
		if it := s.idx.Items[p.Name]; it != nil {
			v.Project = it.Labels.Project
		}
		for i := range p.Tasks {
			switch p.Tasks[i].State {
			case "done":
				v.Done++
			case "doing":
				v.Doing = p.Tasks[i].Text
			}
		}
		out = append(out, v)
	}
	return out
}

func (s *Store) getPlanLocked(name string) (planView, error) {
	p := s.planLocked(name)
	if p == nil {
		return planView{}, fmt.Errorf("no plan called %q. Call list_plans, or create_plan first", name)
	}
	v := planView{Plan: p.Name, Title: p.Title, Note: p.Note, Total: len(p.Tasks)}
	if it := s.idx.Items[p.Name]; it != nil {
		v.Project = it.Labels.Project
	}
	for i, t := range p.Tasks {
		v.Tasks = append(v.Tasks, taskView{N: i + 1, ID: t.ID, Text: t.Text, State: t.State, Items: t.Items, Note: t.Note, At: t.At, Done: t.Done, Check: t.Check})
		if t.State == "done" {
			v.Done++
		}
		if t.State == "doing" {
			v.Doing = t.Text
		}
	}
	return v, nil
}

// createPlanLocked makes the note first, then the record. The note is a normal
// item: it can be read, labelled and linked like any other.
func (s *Store) createPlanLocked(plan, title, text, project, who string) (string, error) {
	plan = strings.TrimSpace(plan)
	if plan == "" {
		return "", errors.New("give the plan a name")
	}
	nm := slugName(plan)
	if nm == "" {
		return "", errors.New("the plan name has no letters or digits")
	}
	if !strings.HasSuffix(strings.ToLower(nm), ".md") {
		nm += ".md"
	}
	for existing := range s.idx.Items {
		if strings.EqualFold(existing, nm) {
			return "", fmt.Errorf("an item called %s already exists. Choose another name, or add tasks to it", existing)
		}
	}
	if title = strings.TrimSpace(title); title == "" {
		title = strings.TrimSuffix(nm, ".md")
	}
	if who == "" {
		who = "me"
	}
	lb := Labels{Project: strings.TrimSpace(project), Kind: "plan", Stage: "draft", From: who}
	trimLabels(&lb)
	if err := s.validateLabels(lb); err != nil {
		return "", err
	}
	body := "# " + title + "\n"
	if t := strings.TrimSpace(text); t != "" {
		body += "\n" + t + "\n"
	}
	var buf []byte
	if !lb.IsEmpty() {
		buf = append(buf, buildFile(nil, headerInfo{}, lb)...)
	}
	buf = append(buf, []byte(body)...)
	if err := os.MkdirAll(s.items, 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(filepath.Join(s.items, nm), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", fmt.Errorf("could not write %s: %w", nm, err)
	}
	if _, err := f.Write(buf); err != nil {
		_ = f.Close()
		return "", err
	}
	_ = f.Close()
	if err := s.scanLocked(); err != nil {
		return "", err
	}
	s.idx.Plans[nm] = &Plan{Name: nm, Title: title, At: now()}
	s.saveIndex()
	s.log(logEntry{Who: who, Action: "plan-create", Item: nm, Note: title})
	s.pushUndo(undoStep{Kind: "plan-create", Item: nm, Label: "new plan " + nm})
	return nm, nil
}

// CreatePlan is the page's door. The title becomes the plan name and the note.
func (s *Store) CreatePlan(title, project string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("give the plan a title")
	}
	return s.createPlanLocked(title, title, "", project, "me")
}

// removePlanLocked drops the plan record and turns the plan note into a note.
// The file and its text stay. One Undo restores the record and the label.
func (s *Store) removePlanLocked(name, who string) (string, error) {
	if who == "" {
		who = "me"
	}
	p := s.planLocked(name)
	if p == nil {
		return "", fmt.Errorf("no plan called %q. Call list_plans first", name)
	}
	name = p.Name
	it := s.idx.Items[name]
	if it == nil {
		return "", errNoItem
	}
	beforePlan := clonePlan(p)
	beforeLabels := it.Labels
	changed := false
	if it.Labels.Kind == "plan" {
		lb := it.Labels
		lb.Kind = "note"
		if _, err := s.applyLabels(name, lb, "plan-remove", who); err != nil {
			return "", err
		}
		changed = true
	}
	delete(s.idx.Plans, name)
	s.saveIndex()
	s.log(logEntry{Who: who, Action: "plan-remove", Item: name, Note: p.Title})
	s.pushUndo(undoStep{Kind: "plan-remove", Item: name, Plan: beforePlan, Before: beforeLabels, Label: "plan removal of " + name})
	msg := "Removed the plan " + p.Title + " (" + name + "). The note stays"
	if changed {
		msg += ", labelled note"
	}
	return msg + ". Undo brings the plan back.", nil
}

// RemovePlan is the page's door for a plan removal.
func (s *Store) RemovePlan(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.removePlanLocked(name, "me")
	return err
}

func (s *Store) planProjectLocked(p *Plan) string {
	if p == nil {
		return ""
	}
	if it := s.idx.Items[p.Name]; it != nil && it.Labels.Project != "" {
		return it.Labels.Project
	}
	return s.itemProjectLocked(p.Name)
}

func (s *Store) addTaskLocked(plan, text string, items []string, check, who string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("the task text is empty")
	}
	if len([]rune(text)) > 300 {
		return "", errors.New("the task text is too long: 300 characters at most")
	}
	p := s.planLocked(plan)
	if p == nil {
		return "", fmt.Errorf("no plan called %q. Call list_plans, or create_plan first", plan)
	}
	check = strings.TrimSpace(check)
	if check != "" {
		if hasControlChars(check) || len(check) > 60 {
			return "", errors.New("the check name must be one line, 60 characters at most")
		}
		proj := s.planProjectLocked(p)
		pr := s.projectByNameLocked(proj)
		if pr == nil {
			return "", fmt.Errorf("a task check needs a project with registered checks. Plan %s has project %q; add the project and its checks in Settings first", p.Name, proj)
		}
		found := false
		for _, c := range pr.Checks {
			if strings.EqualFold(c.Name, check) {
				found = true
				check = c.Name
				break
			}
		}
		if !found {
			return "", fmt.Errorf("project %s has no check called %q. Add it in Settings, or use a check from get_scope", pr.Name, check)
		}
	}
	next := 1
	for _, t := range p.Tasks {
		if n, err := strconv.Atoi(strings.TrimPrefix(t.ID, "t")); err == nil && n >= next {
			next = n + 1
		}
	}
	before := clonePlan(p)
	id := fmt.Sprintf("t%d", next)
	p.Tasks = append(p.Tasks, Task{
		ID:    id,
		Text:  text,
		State: "todo",
		Items: items,
		Check: check,
	})
	s.saveIndex()
	s.log(logEntry{Who: who, Action: "task-add", Item: p.Name, Note: text})
	s.pushUndo(undoStep{Kind: "plan", Item: p.Name, Plan: before, Label: "new task " + id + " in " + p.Name})
	return fmt.Sprintf("Task %s added to %s: %s (%d task(s))", id, p.Name, text, len(p.Tasks)), nil
}

// taskLocked finds a task by number (1), id (t2) or a unique piece of its text.
func (s *Store) taskLocked(plan, ref string) (*Plan, int, error) {
	p := s.planLocked(plan)
	if p == nil {
		return nil, 0, fmt.Errorf("no plan called %q. Call list_plans, or create_plan first", plan)
	}
	if len(p.Tasks) == 0 {
		return nil, 0, fmt.Errorf("%s has no tasks yet. Add one with add_task", p.Name)
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, 0, errors.New("name the task: a number like 2, an id like t2, or a few words of it")
	}
	if n, err := strconv.Atoi(ref); err == nil {
		if n < 1 || n > len(p.Tasks) {
			return nil, 0, fmt.Errorf("%s has %d task(s), so %d is not one of them", p.Name, len(p.Tasks), n)
		}
		return p, n - 1, nil
	}
	if low := strings.ToLower(ref); strings.HasPrefix(low, "t") {
		for i := range p.Tasks {
			if strings.EqualFold(p.Tasks[i].ID, ref) {
				return p, i, nil
			}
		}
	}
	var hits []int
	for i := range p.Tasks {
		if strings.EqualFold(p.Tasks[i].Text, ref) {
			return p, i, nil
		}
		if strings.Contains(strings.ToLower(p.Tasks[i].Text), strings.ToLower(ref)) {
			hits = append(hits, i)
		}
	}
	if len(hits) == 1 {
		return p, hits[0], nil
	}
	if len(hits) > 1 {
		var names []string
		for _, i := range hits {
			names = append(names, p.Tasks[i].ID+" "+p.Tasks[i].Text)
		}
		return nil, 0, fmt.Errorf("%q matches %d tasks: %s. Use the number or the id", ref, len(hits), strings.Join(names, "; "))
	}
	return nil, 0, fmt.Errorf("no task in %s matches %q. Use get_plan to see the list", p.Name, ref)
}

func planProgress(p *Plan) string {
	done, doing := 0, ""
	for _, t := range p.Tasks {
		if t.State == "done" {
			done++
		}
		if t.State == "doing" {
			doing = t.ID + " " + t.Text
		}
	}
	out := fmt.Sprintf("%d of %d done", done, len(p.Tasks))
	if doing != "" {
		out += ". Now: " + doing
	}
	for _, t := range p.Tasks {
		if t.State == "todo" {
			out += ". Next: " + t.ID + " " + t.Text
			break
		}
	}
	return out
}

func (s *Store) startTaskLocked(plan, ref, who string) (string, error) {
	p, i, err := s.taskLocked(plan, ref)
	if err != nil {
		return "", err
	}
	t := &p.Tasks[i]
	if t.State == "done" {
		return "", fmt.Errorf("%s is already done. Use check_task with done=false to open it again", t.ID)
	}
	if t.State == "doing" {
		return t.ID + " is already the task being worked on. " + planProgress(p), nil
	}
	before := clonePlan(p)
	t.State = "doing"
	t.At = now()
	s.saveIndex()
	s.log(logEntry{Who: who, Action: "task-start", Item: p.Name, Note: t.ID + " " + t.Text})
	s.pushUndo(undoStep{Kind: "plan", Item: p.Name, Plan: before, Label: "start of " + t.ID + " in " + p.Name})
	msg := "Started " + t.ID + ": " + t.Text
	if len(t.Items) > 0 {
		msg += ". Needs: " + strings.Join(t.Items, ", ")
	}
	return msg + ". " + planProgress(p), nil
}

func (s *Store) removeTaskLocked(plan, ref, who string) (string, error) {
	p, i, err := s.taskLocked(plan, ref)
	if err != nil {
		return "", err
	}
	t := p.Tasks[i]
	before := clonePlan(p)
	p.Tasks = append(p.Tasks[:i], p.Tasks[i+1:]...)
	s.saveIndex()
	s.log(logEntry{Who: who, Action: "task-remove", Item: p.Name, Note: t.ID + " " + t.Text})
	s.pushUndo(undoStep{Kind: "plan", Item: p.Name, Plan: before, Label: "remove of " + t.ID + " in " + p.Name})
	return "Removed " + t.ID + ": " + t.Text + ". " + planProgress(p), nil
}

// checkPassedLocked reports whether a passing check exists for the plan's
// project at the current revision. Any edit after the run makes it stale.
func (s *Store) checkPassedLocked(p *Plan, check string) (bool, string) {
	proj := s.planProjectLocked(p)
	entries := s.readLogAll(0)
	stalePass := false
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Action != "check" || !strings.EqualFold(e.Check, check) || e.Exit == nil {
			continue
		}
		if proj != "" && e.Project != "" && !strings.EqualFold(e.Project, proj) {
			continue
		}
		if *e.Exit != 0 {
			continue
		}
		if e.Rev == s.idx.Rev {
			return true, ""
		}
		stalePass = true
	}
	if stalePass {
		return false, "the last passing run is older than the latest edit"
	}
	return false, "no passing run is recorded"
}

func (s *Store) checkTaskLocked(plan, ref string, done, override bool, note, who string) (string, error) {
	p, i, err := s.taskLocked(plan, ref)
	if err != nil {
		return "", err
	}
	t := &p.Tasks[i]
	want := "todo"
	if done {
		want = "done"
	}
	if t.State == want {
		return t.ID + " is already " + want + ". " + planProgress(p), nil
	}
	overrideNote := ""
	if done && t.Check != "" {
		if override {
			overrideNote = strings.TrimSpace(note)
			if overrideNote == "" {
				return "", errors.New("an override needs a short note: say why the task closes without a passing check")
			}
		} else {
			if ok, why := s.checkPassedLocked(p, t.Check); !ok {
				return "", fmt.Errorf("task %s requires the check %q to pass first (%s). Run it with run_check, or call check_task with override=true and a short note", t.ID, t.Check, why)
			}
		}
	}
	before := clonePlan(p)
	t.State = "todo"
	t.Done = ""
	if done {
		t.State = "done"
		t.Done = now()
	}
	s.saveIndex()
	action := "task-open"
	if done {
		action = "task-done"
	}
	logNote := t.ID + " " + t.Text
	if overrideNote != "" {
		logNote += " · override: " + trimRunes(overrideNote, 160)
	}
	s.log(logEntry{Who: who, Action: action, Item: p.Name, Note: logNote, Check: t.Check})
	if done {
		s.pushUndo(undoStep{Kind: "plan", Item: p.Name, Plan: before, Label: "check of " + t.ID + " in " + p.Name})
		msg := "Checked " + t.ID + ": " + t.Text + ". " + planProgress(p)
		if t.Check != "" && overrideNote != "" {
			msg += " Override recorded: " + overrideNote
		}
		return msg, nil
	}
	s.pushUndo(undoStep{Kind: "plan", Item: p.Name, Plan: before, Label: "reopen of " + t.ID + " in " + p.Name})
	return "Opened " + t.ID + " again. " + planProgress(p), nil
}

func (s *Store) reportProgressLocked(plan, ref, note, who string) (string, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return "", errors.New("the note is empty")
	}
	p := s.planLocked(plan)
	if p == nil {
		return "", fmt.Errorf("no plan called %q. Call list_plans, or create_plan first", plan)
	}
	before := clonePlan(p)
	line := now() + " " + note
	where := p.Name
	if strings.TrimSpace(ref) != "" {
		_, i, err := s.taskLocked(plan, ref)
		if err != nil {
			return "", err
		}
		p.Tasks[i].Note = clipText(p.Tasks[i].Note+"\n"+line, 4000)
		where = p.Tasks[i].ID
	} else {
		p.Note = clipText(p.Note+"\n"+line, 4000)
	}
	s.saveIndex()
	s.log(logEntry{Who: who, Action: "task-note", Item: p.Name, Note: where + ": " + note})
	s.pushUndo(undoStep{Kind: "plan", Item: p.Name, Plan: before, Label: "note on " + where + " in " + p.Name})
	return "Noted on " + where + ". " + planProgress(p), nil
}

func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
