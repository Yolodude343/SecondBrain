package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

// An agent run is the work of one MCP session. The log carries the session id
// on every call, so the page can show what changed, show a diff, revert the
// run as one step, or mark it reviewed.

type RunChange struct {
	N         int     `json:"n"`
	At        string  `json:"at"`
	Action    string  `json:"action"`
	Item      string  `json:"item,omitempty"`
	Note      string  `json:"note,omitempty"`
	Version   string  `json:"version,omitempty"`
	AfterHash string  `json:"afterHash,omitempty"`
	Rev       int     `json:"rev,omitempty"`
	Check     string  `json:"check,omitempty"`
	Exit      *int    `json:"exit,omitempty"`
	Before    *Labels `json:"before,omitempty"`
	After     *Labels `json:"after,omitempty"`
}

type RunView struct {
	ID       string      `json:"id"`
	Scope    string      `json:"scope,omitempty"`
	Start    string      `json:"start"`
	End      string      `json:"end"`
	Actions  int         `json:"actions"`
	Changes  []RunChange `json:"changes"`
	Checks   int         `json:"checks,omitempty"`
	Open     bool        `json:"open"`
	Reviewed bool        `json:"reviewed,omitempty"`
	Reverted bool        `json:"reverted,omitempty"`
	Note     string      `json:"note,omitempty"`
}

func runChangeAction(a string) bool {
	switch a {
	case "edit", "label", "file":
		return true
	}
	return false
}

// runViewsLocked groups the log by session. It is cheap enough for State.
func (s *Store) runViewsLocked(limit int) []RunView {
	return runViewsFromEntries(s.readLog(4000), limit)
}

func runViewsFromEntries(entries []logEntry, limit int) []RunView {
	byID := map[string]*RunView{}
	order := []string{}
	for i, e := range entries {
		sid := strings.TrimSpace(e.Session)
		if sid == "" {
			continue
		}
		switch e.Action {
		case "run-review", "run-revert":
			rv := byID[sid]
			if rv == nil {
				rv = &RunView{ID: sid}
				byID[sid] = rv
				order = append(order, sid)
			}
			if e.Action == "run-review" {
				// Only a "looked good" verdict closes a run; "needs work"
				// leaves it open so it can be fixed or reverted.
				if strings.HasPrefix(e.Note, "looked good") {
					rv.Reviewed = true
				}
				rv.Note = e.Note
			}
			if e.Action == "run-revert" {
				rv.Reverted = true
				rv.Open = false
			}
			continue
		}
		if e.Who != "agent" && e.Who != "me" {
			continue
		}
		if e.Who == "me" {
			continue
		}
		rv := byID[sid]
		if rv == nil {
			rv = &RunView{ID: sid}
			byID[sid] = rv
			order = append(order, sid)
		}
		if rv.Start == "" {
			rv.Start = e.At
		}
		rv.End = e.At
		rv.Actions++
		if rv.Scope == "" && e.Scope != "" {
			rv.Scope = e.Scope
		}
		if e.Action == "check" {
			rv.Checks++
		}
		if e.Item != "" && (runChangeAction(e.Action) || e.Action == "check" || e.Action == "needs-review") {
			rv.Changes = append(rv.Changes, RunChange{
				N: i + 1, At: e.At, Action: e.Action, Item: e.Item, Note: e.Note,
				Version: e.Version, AfterHash: e.AfterHash, Rev: e.Rev,
				Check: e.Check, Exit: e.Exit, Before: e.Before, After: e.After,
			})
		}
	}
	out := make([]RunView, 0, len(order))
	for _, id := range order {
		rv := byID[id]
		hasChange := false
		for _, c := range rv.Changes {
			if runChangeAction(c.Action) {
				hasChange = true
				break
			}
		}
		if !hasChange && rv.Actions == 0 {
			continue
		}
		rv.Open = hasChange && !rv.Reviewed && !rv.Reverted
		out = append(out, *rv)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].End != out[j].End {
			return out[i].End > out[j].End
		}
		return out[i].Start > out[j].Start
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// openRunsLocked counts runs that changed files and have not been reviewed or
// reverted yet.
func openRunsFromEntries(entries []logEntry) int {
	n := 0
	for _, rv := range runViewsFromEntries(entries, 0) {
		if rv.Open {
			n++
		}
	}
	return n
}

func (s *Store) openRunsLocked() int {
	return openRunsFromEntries(s.readLog(4000))
}

func (s *Store) AgentRuns(limit int) []RunView {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	return s.runViewsLocked(limit)
}

// runItemState is what one agent run did to one item: its first content
// change and its first label change. A run can do both, in either order.
type runItemState struct {
	firstContent *logEntry
	firstLabel   *logEntry
}

// runItemStatesLocked walks a session and records both kinds of change per
// item, in the order the items were first touched.
func runItemStatesLocked(entries []logEntry, session string) (map[string]*runItemState, []string) {
	states := map[string]*runItemState{}
	order := []string{}
	for i := range entries {
		e := &entries[i]
		if e.Session != session || e.Who != "agent" || !runChangeAction(e.Action) || e.Item == "" {
			continue
		}
		st := states[e.Item]
		if st == nil {
			st = &runItemState{}
			states[e.Item] = st
			order = append(order, e.Item)
		}
		if (e.Action == "edit" || e.Action == "file") && st.firstContent == nil {
			st.firstContent = e
		}
		if e.Action == "label" && st.firstLabel == nil {
			st.firstLabel = e
		}
	}
	return states, order
}

// bodyFromRawLocked turns a saved copy into the text a diff shows: the same
// shape readBodyLocked returns now.
func (s *Store) bodyFromRawLocked(name string, raw []byte) string {
	body, note := decodeText(raw)
	if note != "" {
		return strings.ToValidUTF8(string(raw), "")
	}
	if s.headerFileLocked(name) {
		if h := parseHeader(body); h.has {
			body = body[h.end:]
		}
	}
	return strings.ToValidUTF8(string(body), "")
}

func runAlreadyDone(entries []logEntry, session, action string) bool {
	for _, e := range entries {
		if e.Session == session && e.Action == action {
			return true
		}
	}
	return false
}

// DiffLine is one line of a small line diff.
type DiffLine struct {
	Op   string `json:"op"` // " ", "-", "+"
	Text string `json:"text"`
	N    int    `json:"n,omitempty"`
}

type RunDiffView struct {
	Item   string     `json:"item"`
	Action string     `json:"action"`
	Old    string     `json:"old,omitempty"`
	New    string     `json:"new,omitempty"`
	Diff   []DiffLine `json:"diff"`
	Note   string     `json:"note,omitempty"`
}

func diffLines(a, b string) []DiffLine {
	al := strings.Split(strings.ReplaceAll(a, "\r\n", "\n"), "\n")
	bl := strings.Split(strings.ReplaceAll(b, "\r\n", "\n"), "\n")
	if len(al) > 0 && al[len(al)-1] == "" {
		al = al[:len(al)-1]
	}
	if len(bl) > 0 && bl[len(bl)-1] == "" {
		bl = bl[:len(bl)-1]
	}
	pre := 0
	for pre < len(al) && pre < len(bl) && al[pre] == bl[pre] {
		pre++
	}
	suf := 0
	for suf < len(al)-pre && suf < len(bl)-pre && al[len(al)-1-suf] == bl[len(bl)-1-suf] {
		suf++
	}
	am := al[pre : len(al)-suf]
	bm := bl[pre : len(bl)-suf]
	out := make([]DiffLine, 0, len(al)+len(bl))
	ctx := 2
	from := pre - ctx
	if from < 0 {
		from = 0
	}
	for i := from; i < pre; i++ {
		out = append(out, DiffLine{Op: " ", Text: al[i], N: i + 1})
	}
	if len(am)*len(bm) <= 4_000_000 {
		// Simple LCS table for the changed middle.
		n, m := len(am), len(bm)
		t := make([][]int32, n+1)
		for i := range t {
			t[i] = make([]int32, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if am[i] == bm[j] {
					t[i][j] = t[i+1][j+1] + 1
				} else if t[i+1][j] >= t[i][j+1] {
					t[i][j] = t[i+1][j]
				} else {
					t[i][j] = t[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			if am[i] == bm[j] {
				out = append(out, DiffLine{Op: " ", Text: am[i], N: pre + i + 1})
				i++
				j++
			} else if t[i+1][j] >= t[i][j+1] {
				out = append(out, DiffLine{Op: "-", Text: am[i], N: pre + i + 1})
				i++
			} else {
				out = append(out, DiffLine{Op: "+", Text: bm[j], N: pre + j + 1})
				j++
			}
		}
		for ; i < n; i++ {
			out = append(out, DiffLine{Op: "-", Text: am[i], N: pre + i + 1})
		}
		for ; j < m; j++ {
			out = append(out, DiffLine{Op: "+", Text: bm[j], N: pre + j + 1})
		}
	} else {
		for i, ln := range am {
			out = append(out, DiffLine{Op: "-", Text: ln, N: pre + i + 1})
		}
		for j, ln := range bm {
			out = append(out, DiffLine{Op: "+", Text: ln, N: pre + j + 1})
		}
	}
	to := len(al) - suf
	lim := to + ctx
	if lim > len(al) {
		lim = len(al)
	}
	for i := to; i < lim; i++ {
		out = append(out, DiffLine{Op: " ", Text: al[i], N: i + 1})
	}
	if len(out) > 4000 {
		out = out[:4000]
		out = append(out, DiffLine{Op: " ", Text: "… diff cut at 4000 lines"})
	}
	return out
}

func (s *Store) RunDiff(session string) ([]RunDiffView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session = strings.TrimSpace(session)
	if session == "" {
		return nil, errors.New("give a run id")
	}
	entries := s.readLogAll(0)
	states, order := runItemStatesLocked(entries, session)
	if len(order) == 0 {
		return nil, errors.New("this run changed no files")
	}
	out := make([]RunDiffView, 0, len(order))
	for _, name := range order {
		st := states[name]
		v := RunDiffView{Item: name, Action: "edit"}
		if st.firstContent != nil {
			f := st.firstContent
			v.Note = f.Note
			v.Action = f.Action
			if f.Action == "edit" && f.Version != "" {
				if raw, err := os.ReadFile(s.versionPath(f.Version)); err == nil {
					v.Old = s.bodyFromRawLocked(name, raw)
				}
			}
			if cur, err := s.readBodyLocked(name); err == nil {
				v.New = cur
			}
			v.Diff = diffLines(v.Old, v.New)
		}
		if st.firstLabel != nil && st.firstLabel.Before != nil {
			var curLabels Labels
			if it := s.idx.Items[name]; it != nil {
				curLabels = it.Labels
			}
			if !curLabels.Equal(*st.firstLabel.Before) {
				lblOld := "labels: " + labelsLine(*st.firstLabel.Before)
				lblNew := "labels: " + labelsLine(curLabels)
				lblDiff := diffLines(lblOld, lblNew)
				if st.firstContent == nil {
					v.Action = "label"
					v.Note = st.firstLabel.Note
					v.Old = lblOld
					v.New = lblNew
					v.Diff = lblDiff
				} else {
					v.Diff = append(lblDiff, v.Diff...)
					if v.Note == "" {
						v.Note = st.firstLabel.Note
					}
				}
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Store) versionPath(rel string) string {
	return joinRoot(s.root, rel)
}

// RevertRun puts back the state before one agent session. Each item gets the
// copy saved by its first edit in the run; files the run created are removed.
// The caller can use Undo to put the revert back.
func (s *Store) RevertRun(session string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session = strings.TrimSpace(session)
	if session == "" {
		return "", errors.New("give a run id")
	}
	entries := s.readLogAll(0)
	states, order := runItemStatesLocked(entries, session)
	if len(order) == 0 {
		return "", errors.New("this run changed no files")
	}
	if runAlreadyDone(entries, session, "run-revert") {
		return "", errors.New("this run was already reverted")
	}
	// Do not overwrite work that came after this run.
	lastIndex := map[string]int{}
	runLast := -1
	for i, e := range entries {
		if e.Item == "" || !runChangeAction(e.Action) {
			continue
		}
		lastIndex[e.Item] = i
		if e.Session == session {
			runLast = i
		}
	}
	for _, name := range order {
		if i, ok := lastIndex[name]; ok && i > runLast && entries[i].Session != session {
			return "", fmt.Errorf("%s changed after this run. Revert stopped; nothing was changed", name)
		}
	}
	reverted := 0
	var firstErr error
	for i := len(order) - 1; i >= 0; i-- {
		name := order[i]
		if err := s.restoreRunItemLocked(name, states[name]); err != nil {
			firstErr = err
			break
		}
		reverted++
	}
	if firstErr != nil {
		// Not logged as run-revert: a partial revert must not block a retry or
		// show the run as fully reverted.
		s.log(logEntry{Who: "me", Action: "run-revert-failed", Session: session, Note: fmt.Sprintf("partial: %d item(s), stopped: %v", reverted, firstErr)})
		return "", fmt.Errorf("reverted %d item(s), then stopped: %v", reverted, firstErr)
	}
	s.idx.Rev++
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "run-revert", Session: session, Note: fmt.Sprintf("reverted %d file(s)", reverted)})
	return fmt.Sprintf("Reverted %d file(s) from this run. Undo puts the revert back.", reverted), nil
}

// restoreRunItemLocked puts one item back to its state before the run. A run
// can change text and labels in either order; both are restored. A mixed
// change pushes one snapshot undo step, so a single Undo puts back both.
func (s *Store) restoreRunItemLocked(name string, st *runItemState) error {
	hasContent := st.firstContent != nil
	hasLabel := st.firstLabel != nil && st.firstLabel.Before != nil
	if hasContent && st.firstContent.Action == "file" {
		return s.revertFileLocked(name)
	}
	if hasContent && hasLabel {
		it := s.idx.Items[name]
		if it == nil {
			return errors.New("no item named " + name)
		}
		p := s.pathLocked(name)
		if p == "" {
			return errors.New("no path for " + name)
		}
		cur, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		preVer, err := s.writeVersion(name, cur, "before-revert")
		if err != nil {
			return err
		}
		preLabels := it.Labels
		if err := s.restoreVersion(name, st.firstContent.Version); err != nil {
			return err
		}
		if it := s.idx.Items[name]; it != nil && !it.Labels.Equal(*st.firstLabel.Before) {
			if _, err := s.applyLabels(name, *st.firstLabel.Before, "revert-label", "me"); err != nil {
				return err
			}
		}
		s.pushUndo(undoStep{Kind: "snapshot", Item: name, Ver: preVer, Before: preLabels, Label: "revert of text and labels of " + name})
		return nil
	}
	if hasContent {
		return s.revertEditLocked(name, st.firstContent.Version)
	}
	if hasLabel {
		return s.revertLabelsLocked(name, st.firstLabel.Before)
	}
	return nil
}

func (s *Store) revertEditLocked(name, ver string) error {
	if ver == "" {
		return errors.New("no saved copy before the first edit of " + name)
	}
	p := s.pathLocked(name)
	if p == "" {
		return errors.New("no path for " + name)
	}
	beforeVer := ""
	if cur, err := os.ReadFile(p); err == nil {
		if beforeVer, err = s.writeVersion(name, cur, "before-revert"); err != nil {
			return err
		}
	}
	if err := s.restoreVersion(name, ver); err != nil {
		return err
	}
	if beforeVer != "" {
		s.pushUndo(undoStep{Kind: "edit", Item: name, Ver: beforeVer, Label: "revert of " + name})
	} else {
		s.pushUndo(undoStep{Kind: "file", Item: name, Label: "revert of " + name})
	}
	return nil
}

func (s *Store) revertFileLocked(name string) error {
	it := s.idx.Items[name]
	if it == nil {
		return nil
	}
	p := s.pathLocked(name)
	if p == "" {
		return errors.New("no path for " + name)
	}
	ver := ""
	if raw, err := os.ReadFile(p); err == nil {
		ver, err = s.writeVersion(name, raw, "revert-file")
		if err != nil {
			return err
		}
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	delete(s.idx.Items, name)
	delete(s.idx.Plans, name)
	_ = os.Remove(joinRoot(s.shadow, name))
	s.idx.Rev++
	s.saveIndex()
	if ver != "" {
		s.pushUndo(undoStep{Kind: "delete", Item: name, Ver: ver, Label: "revert of new file " + name})
	}
	s.log(logEntry{Who: "me", Action: "revert-file", Item: name, Version: ver})
	_ = s.scanLocked()
	return nil
}

func (s *Store) revertLabelsLocked(name string, before *Labels) error {
	if before == nil {
		return nil
	}
	it := s.idx.Items[name]
	if it == nil {
		return nil
	}
	cur := it.Labels
	if cur.Equal(*before) {
		return nil
	}
	if _, err := s.applyLabels(name, *before, "revert-label", "me"); err != nil {
		return err
	}
	s.pushUndo(undoStep{Kind: "label", Item: name, Before: cur, Label: "revert of labels of " + name})
	return nil
}

// ReviewRun records a person's verdict on a run: looked good, or needs work.
func (s *Store) ReviewRun(session, verdict, note string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session = strings.TrimSpace(session)
	verdict = strings.ToLower(strings.TrimSpace(verdict))
	if session == "" {
		return "", errors.New("give a run id")
	}
	if verdict != "ok" && verdict != "needs-work" {
		return "", errors.New("verdict must be ok or needs-work")
	}
	note = strings.TrimSpace(note)
	if hasControlChars(note) {
		return "", errors.New("the note must be one line")
	}
	if verdict == "ok" {
		if err := s.markRunReviewedLocked(session, note); err != nil {
			return "", err
		}
		return "Marked the run reviewed.", nil
	}
	// Needs work: log the verdict; the files stay as they are so the run can
	// be reverted or fixed.
	s.log(logEntry{Who: "me", Action: "run-review", Session: session, Note: "needs work" + joinNote(note)})
	return "Recorded: needs work.", nil
}

func joinNote(n string) string {
	if n == "" {
		return ""
	}
	return ": " + n
}

func (s *Store) markRunReviewedLocked(session, note string) error {
	entries := s.readLogAll(0)
	found := false
	for _, e := range entries {
		if e.Session == session && e.Who == "agent" {
			found = true
			break
		}
	}
	if !found {
		return errors.New("no agent run with that id")
	}
	if runAlreadyDone(entries, session, "run-revert") {
		return errors.New("this run was reverted")
	}
	s.log(logEntry{Who: "me", Action: "run-review", Session: session, Note: "looked good" + joinNote(note)})
	return nil
}

func joinRoot(root, rel string) string {
	return safeJoin(root, rel)
}
