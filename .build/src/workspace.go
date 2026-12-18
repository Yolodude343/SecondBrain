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
)

// A workspace is one Store whose root holds rules\, projects\, items\ and app\.
// A project is a folder watched in place (inside projects\ or anywhere else on
// disk). Files never move. Each project is an access scope for agents.

const (
	defaultCheckTimeout = 120
	maxCheckTimeout     = 600
	maxProjectFiles     = 5000
	maxCheckOutput      = 64 << 10
)

type CheckDef struct {
	Name       string `json:"name"`
	Command    string `json:"command"`
	TimeoutSec int    `json:"timeoutSec,omitempty"`
}

type Project struct {
	Name   string     `json:"name"`
	Path   string     `json:"path"`
	Ignore []string   `json:"ignore,omitempty"`
	Checks []CheckDef `json:"checks,omitempty"`
}

type projectsDoc struct {
	Version  int       `json:"version"`
	Projects []Project `json:"projects"`
}

type ProjectView struct {
	Name   string     `json:"name"`
	Path   string     `json:"path"`
	Files  int        `json:"files"`
	Checks []CheckDef `json:"checks,omitempty"`
	Inside bool       `json:"inside"`
}

// AgentCtx is the caller behind one tool call. Scope is a project name; empty
// means the full workspace (the page and the old full-access agent tests).
type AgentCtx struct {
	Who     string
	Scope   string
	Session string
}

type packGrant struct {
	PackID      string
	Scope       string
	Names       map[string]bool
	TopUpBudget int
	TopUpUsed   int
	At          time.Time
}

type agentState struct {
	Scope    string
	LastPack string
	Packs    map[string]*packGrant
}

var reservedNames = map[string]bool{
	"rules": true, "items": true, "projects": true, "app": true,
	"backups": true, "global": true, "dist": true, "archive": true,
}

func nowMs() int64 { return time.Now().UnixMilli() }

func safeJoin(root, rel string) string {
	r, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	p := filepath.Clean(filepath.Join(r, rel))
	rr, err := filepath.Rel(r, p)
	if err != nil || rr == ".." || strings.HasPrefix(rr, ".."+string(filepath.Separator)) {
		return ""
	}
	return p
}

func (s *Store) loadProjects() []Project {
	var d projectsDoc
	b, err := os.ReadFile(s.projPath)
	if err != nil || json.Unmarshal(b, &d) != nil {
		return nil
	}
	out := make([]Project, 0, len(d.Projects))
	seen := map[string]bool{}
	for _, p := range d.Projects {
		p.Name = strings.ToLower(strings.TrimSpace(p.Name))
		if p.Name == "" || reservedNames[p.Name] || seen[p.Name] {
			continue
		}
		abs, err := filepath.Abs(strings.TrimSpace(p.Path))
		if err != nil {
			continue
		}
		p.Path = abs
		p.Checks = cleanChecks(p.Checks)
		if len(p.Ignore) == 0 {
			p.Ignore = defaultIgnore()
		}
		seen[p.Name] = true
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func defaultIgnore() []string {
	return []string{".git", "node_modules", "vendor", "dist", "build", "out", "target", ".next", "__pycache__", "venv", ".venv", "bin", "obj", "coverage"}
}

func cleanChecks(in []CheckDef) []CheckDef {
	out := make([]CheckDef, 0, len(in))
	seen := map[string]bool{}
	for _, c := range in {
		c.Name = strings.TrimSpace(c.Name)
		c.Command = strings.TrimSpace(c.Command)
		if c.Name == "" || c.Command == "" || seen[strings.ToLower(c.Name)] {
			continue
		}
		if len(c.Name) > 60 {
			c.Name = c.Name[:60]
		}
		if len(c.Command) > 500 {
			c.Command = c.Command[:500]
		}
		if c.TimeoutSec <= 0 {
			c.TimeoutSec = defaultCheckTimeout
		}
		if c.TimeoutSec > maxCheckTimeout {
			c.TimeoutSec = maxCheckTimeout
		}
		seen[strings.ToLower(c.Name)] = true
		out = append(out, c)
	}
	return out
}

func (s *Store) saveProjectsLocked() error {
	b, err := json.MarshalIndent(projectsDoc{Version: 1, Projects: s.proj}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.projPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.projPath)
}

func (s *Store) projectByNameLocked(name string) *Project {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return nil
	}
	for i := range s.proj {
		if s.proj[i].Name == name {
			return &s.proj[i]
		}
	}
	return nil
}

// itemProjectLocked returns the project key for a project file name
// ("my-app/src/main.go" -> "my-app"). Rules and flat notes return "".
func (s *Store) itemProjectLocked(name string) string {
	i := strings.IndexByte(name, '/')
	if i <= 0 {
		return ""
	}
	p := s.projectByNameLocked(name[:i])
	if p == nil {
		return ""
	}
	return p.Name
}

func (s *Store) isRuleName(name string) bool {
	return strings.HasPrefix(name, "rules/")
}

// pathLocked is the one place that turns an item name into a full path.
func (s *Store) pathLocked(name string) string {
	if s.isRuleName(name) {
		return safeJoin(s.rules, filepath.FromSlash(strings.TrimPrefix(name, "rules/")))
	}
	if i := strings.IndexByte(name, '/'); i > 0 {
		if p := s.projectByNameLocked(name[:i]); p != nil {
			return safeJoin(p.Path, filepath.FromSlash(name[i+1:]))
		}
		return ""
	}
	if strings.ContainsAny(name, `/\`) || name == "" || name == "." || name == ".." {
		return ""
	}
	return filepath.Join(s.items, name)
}

// headerFileLocked reports whether labels may live in the file header. Notes in
// items\ keep headers; project files and rules keep labels in the index only,
// so a code repo stays clean in git.
func (s *Store) headerFileLocked(name string) bool {
	if strings.ContainsAny(name, `/\`) {
		return false
	}
	return headerSafeExt(strings.ToLower(filepath.Ext(name)))
}

func (s *Store) insideWorkspace(p string) bool {
	abs, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	rr, err := filepath.Rel(s.root, abs)
	return err == nil && rr != ".." && !strings.HasPrefix(rr, ".."+string(filepath.Separator))
}

func (s *Store) projectViewsLocked() []ProjectView {
	out := make([]ProjectView, 0, len(s.proj))
	for _, p := range s.proj {
		count := 0
		for n, it := range s.idx.Items {
			if it != nil && !it.Missing && s.itemProjectLocked(n) == p.Name {
				count++
			}
		}
		out = append(out, ProjectView{Name: p.Name, Path: p.Path, Files: count, Checks: p.Checks, Inside: s.insideWorkspace(p.Path)})
	}
	return out
}

// AddProject registers a folder as a project. The files stay where they are.
func (s *Store) AddProject(p, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p = strings.TrimSpace(strings.Trim(p, `"`))
	if p == "" {
		return "", errors.New("the project folder is empty")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return "", errors.New("that folder does not exist")
	}
	vol := filepath.VolumeName(abs)
	if filepath.Clean(abs) == filepath.Clean(vol+string(filepath.Separator)) || filepath.Dir(abs) == abs {
		return "", errors.New("choose a project folder, not a drive root")
	}
	lowAbs := strings.ToLower(abs)
	for _, bad := range []string{`\windows`, `\program files`, `\program files (x86)`, `\users\` + strings.ToLower(filepath.Base(os.Getenv("USERPROFILE")))} {
		if strings.HasSuffix(lowAbs, bad) {
			return "", errors.New("choose a project folder, not a system or profile folder")
		}
	}
	if samePath(abs, s.root) || samePath(abs, s.items) || samePath(abs, s.rules) || samePath(abs, s.projects) || samePath(abs, s.app) || samePath(abs, s.base) {
		return "", errors.New("choose a project folder inside the workspace or another folder, not the app folder")
	}
	for _, x := range s.proj {
		if samePath(x.Path, abs) {
			return "", fmt.Errorf("that folder is already the project %q", x.Name)
		}
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		name = slugName(filepath.Base(abs))
	}
	name = slugName(name)
	if name == "" {
		return "", errors.New("give the project a name with letters or digits")
	}
	if reservedNames[name] {
		return "", fmt.Errorf("%q is a reserved name. Choose another project name", name)
	}
	if len(name) > 60 {
		name = strings.Trim(name[:60], "-")
	}
	if s.projectByNameLocked(name) != nil {
		return "", fmt.Errorf("there is already a project called %q", name)
	}
	// Do not allow a project inside another project root: two scopes would
	// overlap and a file would belong to both.
	for _, x := range s.proj {
		if pathInside(abs, x.Path) || pathInside(x.Path, abs) {
			return "", fmt.Errorf("that folder overlaps the project %q. Projects must not sit inside one another", x.Name)
		}
	}
	if err := os.MkdirAll(s.projects, 0o755); err != nil {
		return "", err
	}
	s.proj = append(s.proj, Project{Name: name, Path: abs, Ignore: defaultIgnore()})
	sort.Slice(s.proj, func(i, j int) bool { return s.proj[i].Name < s.proj[j].Name })
	if err := s.saveProjectsLocked(); err != nil {
		return "", err
	}
	s.addListValueLocked("project", name)
	s.saveIndex()
	if err := s.scanLocked(); err != nil {
		return "", err
	}
	s.log(logEntry{Who: "me", Action: "project-add", Item: name, Note: abs})
	return name, nil
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}

func pathInside(child, parent string) bool {
	c, err1 := filepath.Abs(child)
	p, err2 := filepath.Abs(parent)
	if err1 != nil || err2 != nil {
		return false
	}
	rr, err := filepath.Rel(filepath.Clean(p), filepath.Clean(c))
	if err != nil || rr == "." {
		return false
	}
	return rr != ".." && !strings.HasPrefix(rr, ".."+string(filepath.Separator))
}

// addListValueLocked adds a value if missing, without a log line or save.
func (s *Store) addListValueLocked(list, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	var l *[]string
	switch list {
	case "project":
		l = &s.idx.Lists.Project
	case "kind":
		l = &s.idx.Lists.Kind
	case "area":
		l = &s.idx.Lists.Area
	case "stage":
		l = &s.idx.Lists.Stage
	default:
		return
	}
	for _, x := range *l {
		if x == value {
			return
		}
	}
	*l = append(*l, value)
	if list == "project" {
		sort.Strings(*l)
	}
}

// RemoveProject forgets a project. The files stay on disk.
func (s *Store) RemoveProject(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.projectByNameLocked(name)
	if p == nil {
		return fmt.Errorf("no project called %q", name)
	}
	key := p.Name
	s.proj = append(s.proj[:0:0], func() []Project {
		out := make([]Project, 0, len(s.proj))
		for _, x := range s.proj {
			if x.Name != key {
				out = append(out, x)
			}
		}
		return out
	}()...)
	if err := s.saveProjectsLocked(); err != nil {
		return err
	}
	prefix := key + "/"
	for n := range s.idx.Items {
		if strings.HasPrefix(n, prefix) {
			delete(s.idx.Items, n)
		}
	}
	for n := range s.idx.Plans {
		if strings.HasPrefix(n, prefix) {
			delete(s.idx.Plans, n)
		}
	}
	kept := s.idx.Lists.Project[:0]
	for _, v := range s.idx.Lists.Project {
		if !strings.EqualFold(v, key) {
			kept = append(kept, v)
		}
	}
	s.idx.Lists.Project = kept
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "project-remove", Item: key, Note: p.Path + " (files stay)"})
	return nil
}

// SetProjectChecks replaces the allowlisted check commands for one project.
func (s *Store) SetProjectChecks(name string, checks []CheckDef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.projectByNameLocked(name)
	if p == nil {
		return fmt.Errorf("no project called %q", name)
	}
	for _, c := range checks {
		if hasControlChars(c.Name) || hasControlChars(c.Command) {
			return errors.New("a check name and command must be one line")
		}
		if strings.TrimSpace(c.Command) == "" {
			return errors.New("a check needs a command")
		}
	}
	p.Checks = cleanChecks(checks)
	if err := s.saveProjectsLocked(); err != nil {
		return err
	}
	s.log(logEntry{Who: "me", Action: "project-checks", Item: p.Name, Note: fmt.Sprintf("%d check(s)", len(p.Checks))})
	return nil
}

func (s *Store) AddProjectCheck(name string, c CheckDef) error {
	s.mu.Lock()
	p := s.projectByNameLocked(name)
	if p == nil {
		s.mu.Unlock()
		return fmt.Errorf("no project called %q", name)
	}
	checks := append(append([]CheckDef{}, p.Checks...), c)
	s.mu.Unlock()
	return s.SetProjectChecks(name, checks)
}

func (s *Store) RemoveProjectCheck(name, check string) error {
	s.mu.Lock()
	p := s.projectByNameLocked(name)
	if p == nil {
		s.mu.Unlock()
		return fmt.Errorf("no project called %q", name)
	}
	checks := make([]CheckDef, 0, len(p.Checks))
	for _, c := range p.Checks {
		if !strings.EqualFold(c.Name, check) {
			checks = append(checks, c)
		}
	}
	s.mu.Unlock()
	return s.SetProjectChecks(name, checks)
}

// ruleNamesLocked lists the global rule files.
func (s *Store) ruleNamesLocked() []string {
	out := []string{}
	for n, it := range s.idx.Items {
		if it != nil && !it.Missing && s.isRuleName(n) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// CreateRule adds a global rule file under rules\. Rules are readable by every
// scoped agent and editable by the user.
func (s *Store) CreateRule(title, text string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("the rule needs a title")
	}
	n := slugName(title)
	if n == "" {
		return "", errors.New("the title has no letters or digits")
	}
	name := "rules/" + n + ".md"
	if _, err := os.Stat(s.pathLocked(name)); err == nil {
		return "", fmt.Errorf("a rule called %s already exists", name)
	}
	body := "# " + title + "\n"
	if t := strings.TrimSpace(text); t != "" {
		body += "\n" + t + "\n"
	}
	if err := os.MkdirAll(s.rules, 0o755); err != nil {
		return "", err
	}
	p := s.pathLocked(name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := f.Write([]byte(body)); err != nil {
		_ = f.Close()
		return "", err
	}
	_ = f.Close()
	if err := s.scanLocked(); err != nil {
		return "", err
	}
	if it := s.idx.Items[name]; it != nil {
		it.Labels = Labels{Kind: "doc", Stage: "agreed", From: "me"}
		it.Reviewed = nowMs()
		s.idx.Rev++
		s.saveIndex()
	}
	s.log(logEntry{Who: "me", Action: "rule-new", Item: name, Note: title})
	s.pushUndo(undoStep{Kind: "file", Item: name, Label: "new rule " + name})
	return name, nil
}

// Scope helpers.

func (s *Store) scopeValidLocked(scope string) bool {
	return s.projectByNameLocked(scope) != nil
}

func (s *Store) inScopeLocked(name, scope string) bool {
	if scope == "" {
		return true
	}
	if s.isRuleName(name) {
		return true
	}
	// A project file belongs to the project whose folder holds it. Labels
	// never move a file into another scope.
	if p := s.itemProjectLocked(name); p != "" {
		return strings.EqualFold(p, scope)
	}
	if it := s.idx.Items[name]; it != nil && it.Labels.Project != "" {
		return strings.EqualFold(it.Labels.Project, scope)
	}
	return false
}

func (s *Store) inScopeStrictLocked(name, scope string) bool {
	// Rules are readable, never editable by a scoped agent.
	if s.isRuleName(name) {
		return false
	}
	return s.inScopeLocked(name, scope)
}

func (s *Store) planInScopeLocked(plan *Plan, scope string) bool {
	if plan == nil {
		return false
	}
	if scope == "" {
		return true
	}
	if s.isRuleName(plan.Name) {
		return false
	}
	if p := s.itemProjectLocked(plan.Name); p != "" {
		return strings.EqualFold(p, scope)
	}
	if it := s.idx.Items[plan.Name]; it != nil && strings.EqualFold(it.Labels.Project, scope) {
		return true
	}
	return false
}

func (s *Store) agentLocked(session, scope string) *agentState {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if session == "" {
		session = "scope-" + scope
	}
	if s.agents == nil {
		s.agents = map[string]*agentState{}
	}
	key := session + "|" + scope
	a := s.agents[key]
	if a == nil {
		a = &agentState{Scope: scope, Packs: map[string]*packGrant{}}
		s.agents[key] = a
	}
	return a
}

// pruneAgentPacks keeps the newest packs of one session so a long-lived page
// process does not hold old grants forever.
func pruneAgentPacks(st *agentState) {
	if st == nil || len(st.Packs) <= 16 {
		return
	}
	ids := make([]string, 0, len(st.Packs))
	for id := range st.Packs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return st.Packs[ids[i]].At.Before(st.Packs[ids[j]].At)
	})
	for _, id := range ids[:len(ids)-16] {
		delete(st.Packs, id)
	}
}

// Stale review.

func (s *Store) lookupItemLocked(ref string) *Item {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	if it := s.idx.Items[ref]; it != nil {
		return it
	}
	low := strings.ToLower(ref)
	for n, it := range s.idx.Items {
		if strings.ToLower(n) == low {
			return it
		}
	}
	if !strings.HasSuffix(low, ".md") {
		if it := s.idx.Items[ref+".md"]; it != nil {
			return it
		}
		for n, it := range s.idx.Items {
			if strings.ToLower(n) == low+".md" {
				return it
			}
		}
	}
	return nil
}

// staleInfoLocked says whether an item needs a new look: a linked item changed
// after it was last edited or reviewed, or someone marked it by hand.
func (s *Store) staleInfoLocked(name string) (bool, []string) {
	return s.staleInfoScopedLocked(name, "")
}

// staleInfoScopedLocked is staleInfoLocked for one scope. Linked files outside
// the scope are never named.
func (s *Store) staleInfoScopedLocked(name, scope string) (bool, []string) {
	it := s.idx.Items[name]
	if it == nil || it.Missing {
		return false, nil
	}
	var why []string
	seen := map[string]bool{}
	if it.NeedsReview {
		w := it.NeedsWhy
		if w == "" {
			w = "marked for review"
		}
		why = append(why, w)
		seen[strings.ToLower(w)] = true
	}
	base := it.Mod
	if it.Reviewed > base {
		base = it.Reviewed
	}
	for _, l := range it.Labels.Links {
		t := s.lookupItemLocked(l)
		if t == nil || t.Missing || t.Name == name {
			continue
		}
		if scope != "" && !s.inScopeLocked(t.Name, scope) {
			continue
		}
		if t.Mod > base {
			w := t.Name + " changed"
			if !seen[strings.ToLower(w)] {
				seen[strings.ToLower(w)] = true
				why = append(why, w)
			}
		}
	}
	sort.Strings(why)
	return len(why) > 0, why
}

func (s *Store) MarkReviewed(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	it.Reviewed = nowMs()
	it.NeedsReview = false
	it.NeedsWhy = ""
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "review", Item: name})
	return nil
}

func (s *Store) FlagNeedsReview(name, reason, who string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "marked for review"
	}
	it.NeedsReview = true
	it.NeedsWhy = trimRunes(reason, 300)
	s.saveIndex()
	if who != "me" {
		who = "agent"
	}
	s.log(logEntry{Who: who, Action: "needs-review", Item: name, Note: it.NeedsWhy})
	return nil
}

// listStaleLocked returns stale items in scope, changed ones first.
func (s *Store) listStaleLocked(scope string) []ItemView {
	out := []ItemView{}
	names := make([]string, 0, len(s.idx.Items))
	for n := range s.idx.Items {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !s.inScopeLocked(n, scope) {
			continue
		}
		it := s.idx.Items[n]
		if it == nil || it.Missing {
			continue
		}
		stale, why := s.staleInfoScopedLocked(n, scope)
		if !stale {
			continue
		}
		out = append(out, ItemView{Name: n, Size: it.Size, Mod: it.Mod, Labels: it.Labels, Stale: true, StaleWhy: why, NeedsReview: it.NeedsReview, NeedsWhy: it.NeedsWhy})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Labels.Project != out[j].Labels.Project {
			return out[i].Labels.Project < out[j].Labels.Project
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// searchScopedLocked is the agent search. It returns titles and short snippets
// only, never a full body, and only items in scope.
func (s *Store) searchScopedLocked(q, scope string, limit int) []SearchHit {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return []SearchHit{}
	}
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	out := make([]SearchHit, 0, 8)
	for name, it := range s.idx.Items {
		if it == nil || it.Missing || it.Labels.Stage == "parked" || !s.inScopeLocked(name, scope) {
			continue
		}
		score, why := 0, ""
		low := strings.ToLower(name)
		if strings.Contains(low, q) {
			score += 100
			why = "name"
		}
		if it.Line != "" && strings.Contains(strings.ToLower(it.Line), q) {
			score += 60
			if why == "" {
				why = "title"
			}
		}
		if strings.Contains(strings.ToLower(labelsLine(it.Labels)), q) {
			score += 40
			if why == "" {
				why = "labels"
			}
		}
		snip := ""
		if it.Text {
			if body, err := s.readBodyLocked(name); err == nil {
				lowBody := strings.ToLower(body)
				if i := strings.Index(lowBody, q); i >= 0 {
					score += 10
					if why == "" {
						why = "text"
					}
					start := i - 36
					if start < 0 {
						start = 0
					}
					end := i + len(q) + 50
					if end > len(body) {
						end = len(body)
					}
					if start > 0 && !utf8Start(body, start) {
						for start < len(body) && !utf8Start(body, start) {
							start++
						}
					}
					snip = strings.Join(strings.Fields(body[start:end]), " ")
					if end < len(body) {
						snip += "…"
					}
				}
			}
		}
		if score == 0 {
			continue
		}
		out = append(out, SearchHit{Name: name, Title: it.Line, Why: why, Snippet: snip, Score: score})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func utf8Start(s string, i int) bool {
	return i <= 0 || i >= len(s) || s[i]&0xc0 != 0x80
}

// entryIgnored decides whether a project walk skips an entry.
func entryIgnored(name string, isDir bool, p *Project) bool {
	if name == "" || name == "." || name == ".." {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	if !isDir && ignoreName(name) {
		return true
	}
	for _, pat := range p.Ignore {
		pat = strings.ToLower(strings.TrimSpace(pat))
		if pat == "" {
			continue
		}
		if strings.EqualFold(name, pat) {
			return true
		}
		if ok, _ := filepath.Match(pat, strings.ToLower(name)); ok {
			return true
		}
	}
	return false
}

// guessKind names new project files for packs and the map.
func guessKind(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".md", ".markdown", ".txt", ".text", ".rst", ".adoc":
		return "doc"
	case ".go", ".js", ".ts", ".tsx", ".jsx", ".py", ".java", ".c", ".h", ".cpp", ".hpp", ".cs", ".rb", ".rs", ".php", ".swift", ".kt", ".sh", ".ps1", ".sql", ".css", ".html", ".json", ".yaml", ".yml", ".toml", ".xml":
		return "code"
	default:
		return "note"
	}
}
