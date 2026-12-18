package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// RecentView is one line in the Today view.
type RecentView struct {
	At     string `json:"at"`
	Who    string `json:"who"`
	Action string `json:"action"`
	Item   string `json:"item,omitempty"`
	Note   string `json:"note,omitempty"`
	Pack   string `json:"pack,omitempty"`
}

// PackView is one pack as the Packs table shows it.
type PackView struct {
	ID       string `json:"id"`
	At       string `json:"at"`
	Project  string `json:"project,omitempty"`
	Need     string `json:"need,omitempty"`
	Detail   int    `json:"detail"`
	Tokens   int    `json:"tokens"`
	CapHit   bool   `json:"capHit"`
	Layers   string `json:"layers,omitempty"`
	Feedback string `json:"feedback,omitempty"`
}

// PackStats is the summary above the table.
type PackStats struct {
	Count     int `json:"count"`
	Median    int `json:"median"`
	CapHits   int `json:"capHits"`
	NotEnough int `json:"notEnough"`
}

// HealthRow is one line of the data health check.
type HealthRow struct {
	Name   string `json:"name"`
	State  string `json:"state"` // ok, warn, bad
	Detail string `json:"detail"`
}

// SearchHit is one result from the Ctrl+K search.
type SearchHit struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Why     string `json:"why"`
	Snippet string `json:"snippet,omitempty"`
	Score   int    `json:"score"`
}

// logTailBytes is the most of the log the page reads. The log is append-only
// and grows for the life of the folder; the page asks for state every 2 s, so
// reading the whole file again and again would waste time and memory.
const logTailBytes = 256 << 10

// readLog reads the newest entries from the end of the log. A bad line is
// skipped, never fatal.
func (s *Store) readLog(limit int) []logEntry {
	f, err := os.Open(s.logPath)
	if err != nil {
		return nil
	}
	defer f.Close()
	partial := false
	if info, err := f.Stat(); err == nil && info.Size() > logTailBytes {
		if _, err := f.Seek(-logTailBytes, io.SeekEnd); err != nil {
			return nil
		}
		partial = true
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	if partial {
		// The first line may be cut in half. Drop it.
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return nil
		}
		b = b[i+1:]
	}
	return parseLogLines(b, limit)
}

func parseLogLines(b []byte, limit int) []logEntry {
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if limit > 0 && len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	out := make([]logEntry, 0, len(lines))
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var e logEntry
		if json.Unmarshal([]byte(ln), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// readLogAll reads the whole log from the start, up to 32 MB. Use it where an
// old entry matters: reverting or diffing a long run, and finding a passing
// check. The page's 2 s poll keeps using the cheap readLog tail.
func (s *Store) readLogAll(limit int) []logEntry {
	f, err := os.Open(s.logPath)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 32<<20))
	if err != nil {
		return nil
	}
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		b = b[:i+1]
	}
	return parseLogLines(b, limit)
}

// packViews builds the table and its summary from the log. A pack gets its
// verdict from a later pack-feedback line with the same id.
func packViews(entries []logEntry) ([]PackView, PackStats) {
	byID := map[string]*PackView{}
	order := []string{}
	for _, e := range entries {
		switch e.Action {
		case "pack":
			if e.Pack == "" {
				continue
			}
			if byID[e.Pack] == nil {
				order = append(order, e.Pack)
			}
			byID[e.Pack] = &PackView{
				ID:      e.Pack,
				At:      e.At,
				Project: e.Project,
				Need:    e.Need,
				Detail:  e.Detail,
				Tokens:  e.Tokens,
				CapHit:  e.CapHit,
				Layers:  e.Layers,
			}
		case "pack-feedback":
			if e.Pack == "" {
				continue
			}
			if v := byID[e.Pack]; v != nil {
				v.Feedback = e.Feedback
			}
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i] > order[j] })
	packs := make([]PackView, 0, len(order))
	tokens := make([]int, 0, len(order))
	stats := PackStats{}
	for _, id := range order {
		v := *byID[id]
		packs = append(packs, v)
		tokens = append(tokens, v.Tokens)
		stats.Count++
		if v.CapHit {
			stats.CapHits++
		}
		if v.Feedback == "not enough" {
			stats.NotEnough++
		}
	}
	if len(tokens) > 0 {
		sort.Ints(tokens)
		n := len(tokens)
		if n%2 == 1 {
			stats.Median = tokens[n/2]
		} else {
			stats.Median = (tokens[n/2-1] + tokens[n/2]) / 2
		}
	}
	if len(packs) > 20 {
		packs = packs[:20]
	}
	return packs, stats
}

// cleanItemName keeps the name a person gave a dropped file, but makes it safe
// for the folder. It never returns a path.
func cleanItemName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 32:
			b.WriteByte('-')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.Trim(b.String(), " .-")
	if name == "" {
		return ""
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if r := []rune(base); len(r) > 90 {
		base = string(r[:90])
	}
	switch strings.ToLower(base) {
	case "con", "prn", "aux", "nul", "com1", "com2", "com3", "com4",
		"lpt1", "lpt2", "lpt3", "clock$":
		base += "-item"
	}
	if ext == "." {
		ext = ""
	}
	return strings.Trim(base, " .") + ext
}

// createItemLocked writes one new file and never overwrites an old one. A name
// that is taken gets -2, -3, and so on, so a drop can never lose a file.
func (s *Store) createItemLocked(name string, data []byte, action string) (string, error) {
	if len(data) > maxReadBytes {
		return "", errors.New("the file is larger than 8 MB")
	}
	n := cleanItemName(name)
	if n == "" {
		n = "dropped"
	}
	ext := filepath.Ext(n)
	base := strings.TrimSuffix(n, ext)
	final := n
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(filepath.Join(s.items, final)); os.IsNotExist(err) {
			break
		}
		final = fmt.Sprintf("%s-%d%s", base, i, ext)
	}
	p := filepath.Join(s.items, final)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return "", err
	}
	_ = f.Close()
	if err := s.scanLocked(); err != nil {
		return final, err
	}
	if it := s.idx.Items[final]; it != nil {
		it.Reviewed = nowMs()
		s.idx.Rev++
		s.saveIndex()
		s.log(logEntry{Who: "me", Action: action, Item: final, Note: fmt.Sprintf("%d bytes", len(data)), AfterHash: it.Hash, Rev: s.idx.Rev})
	} else {
		s.log(logEntry{Who: "me", Action: action, Item: final, Note: fmt.Sprintf("%d bytes", len(data))})
	}
	s.pushUndo(undoStep{Kind: "create", Item: final, Label: "new item " + final})
	return final, nil
}

func (s *Store) CreateItem(name string, data []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createItemLocked(name, data, "drop")
}

// CreateNote makes a new note from the palette. An existing name is an error:
// the person typed it, so a silent -2 would be a surprise.
func (s *Store) CreateNote(title, text string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("the title is empty")
	}
	n := slugName(title)
	if n == "" {
		return "", errors.New("the title has no letters or digits")
	}
	n += ".md"
	for existing := range s.idx.Items {
		if strings.EqualFold(existing, n) {
			return "", fmt.Errorf("an item called %s already exists", existing)
		}
	}
	body := "# " + title + "\n"
	if t := strings.TrimSpace(text); t != "" {
		body += "\n" + t + "\n"
	}
	return s.createItemLocked(n, []byte(body), "note-create")
}

// UpdateText is the page's edit door. It checks the hash the page read, so a
// file changed outside the app is not overwritten by an old editor window.
func (s *Store) UpdateText(name, text, hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	if hash != "" && it.Hash != "" && hash != it.Hash {
		return errChanged
	}
	_, err := s.updateItemLocked(name, text, "replace", "", "me")
	return err
}

func snippetAround(body, q string) string {
	low := strings.ToLower(body)
	i := strings.Index(low, q)
	if i < 0 {
		return ""
	}
	start := i - 50
	if start < 0 {
		start = 0
	}
	end := i + len(q) + 70
	if end > len(body) {
		end = len(body)
	}
	s := body[start:end]
	s = strings.Join(strings.Fields(s), " ")
	if start > 0 {
		s = "…" + s
	}
	if end < len(body) {
		s += "…"
	}
	return s
}

// Search looks in names, titles, labels and body text. There is no index: the
// folder is small and a plain scan is always current.
func (s *Store) Search(q string, limit int) []SearchHit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.searchLocked(q, limit, "")
}

func (s *Store) searchLocked(q string, limit int, scope string) []SearchHit {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return []SearchHit{}
	}
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	out := make([]SearchHit, 0, 16)
	for name, it := range s.idx.Items {
		if it == nil || it.Missing || !s.inScopeLocked(name, scope) {
			continue
		}
		score := 0
		why := ""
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
		lb := labelsLine(it.Labels)
		if strings.Contains(strings.ToLower(lb), q) {
			score += 40
			if why == "" {
				why = "labels"
			}
		}
		snip := ""
		if it.Text {
			if body, err := s.readBodyLocked(name); err == nil {
				if strings.Contains(strings.ToLower(body), q) {
					score += 10
					if why == "" {
						why = "text"
					}
					snip = snippetAround(body, q)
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

// SetConfig saves the settings panel. A zero cap and an empty theme mean "leave
// it alone"; hideDone is a pointer so false is a real choice.
func (s *Store) SetConfig(cap int, hideDone *bool, theme string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cap != 0 {
		if cap < 100 || cap > packMaxCap {
			return fmt.Errorf("the cap must be between 100 and %d tokens", packMaxCap)
		}
		s.cfg.Cap = cap
	}
	if hideDone != nil {
		s.cfg.HideDone = *hideDone
	}
	if theme != "" {
		theme = strings.ToLower(strings.TrimSpace(theme))
		if theme != "light" && theme != "dark" {
			return errors.New(`the theme must be "light" or "dark"`)
		}
		s.cfg.Theme = theme
	}
	if err := s.saveConfig(); err != nil {
		return err
	}
	s.log(logEntry{Who: "me", Action: "settings", Note: fmt.Sprintf("cap=%d hideDone=%v theme=%s", s.cfg.Cap, s.cfg.HideDone, s.cfg.Theme)})
	s.hub.Publish("state")
	return nil
}

// DismissPlan hides a finished plan from the screen. It never removes the note
// or the tasks, and Undo puts the plan back.
func (s *Store) DismissPlan(name string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.planLocked(name)
	if p == nil {
		return fmt.Errorf("no plan called %q", name)
	}
	if p.Dismissed == on {
		return nil
	}
	before := clonePlan(p)
	p.Dismissed = on
	s.saveIndex()
	label := "hide of " + p.Name
	if !on {
		label = "show of " + p.Name
	}
	s.log(logEntry{Who: "me", Action: "plan-dismiss", Item: p.Name, Note: fmt.Sprintf("dismissed=%v", on)})
	s.pushUndo(undoStep{Kind: "plan", Item: p.Name, Plan: before, Label: label})
	return nil
}

// packFeedbackLocked records whether one pack was enough. The caller holds the
// lock. An unknown id is refused, so a typo cannot make false evidence.
func (s *Store) packFeedbackLocked(pack string, enough bool, missing []string, note string) (string, error) {
	pack = strings.TrimSpace(pack)
	if pack == "" {
		return "", errors.New("give the pack id from the pack head")
	}
	found := false
	for _, e := range s.readLog(1000) {
		if e.Action == "pack" && e.Pack == pack {
			found = true
			break
		}
	}
	if !found {
		return "", fmt.Errorf("no pack called %q. Use the id in the pack head", pack)
	}
	verdict := "not enough"
	if enough {
		verdict = "enough"
	}
	missing = cleanNames(missing)
	s.log(logEntry{
		Who: "agent", Action: "pack-feedback", Pack: pack, Feedback: verdict,
		Names: missing, Note: clipText(strings.TrimSpace(note), 500),
	})
	msg := "Feedback saved for " + pack + ": " + verdict + "."
	if !enough {
		msg += " The missing names are in the log, so the next pack can include them."
	}
	return msg, nil
}

func cleanNames(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, n := range in {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// Health is a read-only check of the folder. The settings panel shows it.
func (s *Store) Health() []HealthRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := []HealthRow{}
	add := func(name, state, detail string) {
		rows = append(rows, HealthRow{Name: name, State: state, Detail: detail})
	}
	if info, err := os.Stat(s.idxPath); err == nil {
		add("index.json", "ok", fmt.Sprintf("%.1f KB, saved %s", float64(info.Size())/1024, info.ModTime().Format("02 Jan 15:04")))
	} else {
		add("index.json", "bad", "missing. The app will rebuild items from their headers; plan tasks are lost.")
	}
	if info, err := os.Stat(filepath.Join(s.app, "index.prev.json")); err == nil {
		add("index.prev.json", "ok", fmt.Sprintf("%.1f KB", float64(info.Size())/1024))
	} else {
		add("index.prev.json", "warn", "no backup of the last save yet")
	}
	if _, err := os.Stat(s.cfgPath); err == nil {
		add("config.json", "ok", fmt.Sprintf("cap %d, %s", s.cfg.Cap, s.cfg.Theme))
	} else {
		add("config.json", "warn", "missing")
	}
	missing, noHeader := 0, 0
	for _, it := range s.idx.Items {
		if it.Missing {
			missing++
		}
		if it.Text && !it.Header && !it.Missing {
			noHeader++
		}
	}
	add("Items", "ok", fmt.Sprintf("%d in the index", len(s.idx.Items)))
	if missing > 0 {
		add("Missing files", "warn", fmt.Sprintf("%d item(s) are indexed but not on disk", missing))
	}
	if noHeader > 0 {
		add("Labels in files", "warn", fmt.Sprintf("%d text file(s) have no label header yet", noHeader))
	}
	orphans := 0
	for n, p := range s.idx.Plans {
		if p == nil {
			continue
		}
		if it := s.idx.Items[n]; it == nil || it.Missing {
			orphans++
		}
	}
	if orphans > 0 {
		add("Plans", "warn", fmt.Sprintf("%d plan record(s) have no note", orphans))
	} else {
		add("Plans", "ok", fmt.Sprintf("%d record(s), every one has a note", len(s.idx.Plans)))
	}
	for _, pv := range s.projectViewsLocked() {
		state := "ok"
		detail := fmt.Sprintf("%s · %d file(s)", pv.Path, pv.Files)
		if !s.insideWorkspace(pv.Path) {
			detail += " · linked in place"
		}
		if len(pv.Checks) > 0 {
			detail += fmt.Sprintf(" · %d check(s)", len(pv.Checks))
		}
		if _, err := os.Stat(pv.Path); err != nil {
			state = "warn"
			detail += " · folder not found"
		}
		rows = append(rows, HealthRow{Name: "Project " + pv.Name, State: state, Detail: detail})
	}
	if rules := s.ruleNamesLocked(); len(rules) > 0 {
		add("Global rules", "ok", fmt.Sprintf("%d rule file(s) shared with every project", len(rules)))
	}
	files, size := 0, int64(0)
	_ = filepath.WalkDir(s.vers, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files++
			size += info.Size()
		}
		return nil
	})
	add("Saved copies", "ok", fmt.Sprintf("%d copies, %.1f MB. This is the undo history.", files, float64(size)/(1<<20)))
	add("Undo", "ok", fmt.Sprintf("%d of %d steps", len(s.undo), undoLimit))
	backups := s.latestBackups(1)
	if len(backups) > 0 {
		add("Backup", "ok", backups[0])
	} else {
		add("Backup", "warn", "no zip in backups yet. Use Back up now.")
	}
	return rows
}

func (s *Store) latestBackups(n int) []string {
	dir := s.backupDir
	if dir == "" {
		dir = filepath.Join(s.root, "backups")
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := []string{}
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) > n {
		names = names[:n]
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, name))
		if err == nil {
			out = append(out, fmt.Sprintf("%s, %.1f MB", name, float64(info.Size())/(1<<20)))
		}
	}
	return out
}

// zipTree adds one folder to a zip. relBase sets the name inside the zip;
// prefix, when set, goes before the relative name. It copies bytes only.
func zipTree(zw *zip.Writer, walkRoot, relBase, prefix string, skip func(string) bool) error {
	return filepath.WalkDir(walkRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skip != nil && skip(p) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(relBase, p)
		if err != nil {
			return nil
		}
		name := filepath.ToSlash(rel)
		if prefix != "" {
			name = prefix + "/" + name
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, src)
		return err
	})
}

func zipSkipApp(app string) func(string) bool {
	return func(p string) bool {
		return p == filepath.Join(app, "tmp") || p == filepath.Join(app, "shadow") || p == filepath.Join(app, "webview2")
	}
}

// zipSkipWorkspaceDirs skips the same heavy folders the watcher ignores.
func zipSkipWorkspaceDirs(base string) func(string) bool {
	tmp := &Project{}
	for _, n := range defaultIgnore() {
		tmp.Ignore = append(tmp.Ignore, n)
	}
	return func(p string) bool {
		if p == base {
			return false
		}
		return entryIgnored(filepath.Base(p), true, tmp)
	}
}

// zipWorkspaceExtras adds rules\ and projects inside the workspace to a zip.
func (s *Store) zipWorkspaceExtrasLocked(zw *zip.Writer, prefix string) error {
	if ents, err := os.ReadDir(s.rules); err == nil && len(ents) > 0 {
		if err := zipTree(zw, s.rules, s.root, prefix, nil); err != nil {
			return err
		}
	}
	if ents, err := os.ReadDir(s.projects); err == nil && len(ents) > 0 {
		if err := zipTree(zw, s.projects, s.root, prefix, zipSkipWorkspaceDirs(s.projects)); err != nil {
			return err
		}
	}
	return nil
}

// Backup writes one zip of items\ and app\ (without the temp and shadow
// folders). It is a plain copy, not a move, so the running app is not disturbed.
func (s *Store) Backup() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.root, "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := "secondbrain-" + time.Now().Format("20060102-150405") + ".zip"
	dest := filepath.Join(dir, name)
	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(f)
	fail := func(err error) (string, error) {
		_ = zw.Close()
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := zipTree(zw, s.items, s.root, "", nil); err != nil {
		return fail(err)
	}
	if err := s.zipWorkspaceExtrasLocked(zw, ""); err != nil {
		return fail(err)
	}
	if err := zipTree(zw, s.app, s.root, "", zipSkipApp(s.app)); err != nil {
		return fail(err)
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	// Rename only after the whole zip is on disk, so a stopped app cannot
	// leave a half zip that health calls the newest backup.
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	s.log(logEntry{Who: "me", Action: "backup", Note: name})
	return dest, nil
}
