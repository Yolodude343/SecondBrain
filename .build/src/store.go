package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxReadBytes = 8 << 20
	maxEditBytes = 8 << 20
	maxLineRunes = 120
	undoLimit    = 50
)

var headerKeys = []string{"project", "kind", "area", "stage", "from", "link"}

var (
	errNoItem  = errors.New("no item with that name")
	errChanged = errors.New("this file changed on disk since the app last read it. Press Rescan, then try again")
	errSkip    = errors.New("the file is still being written")
	// errStaleStep marks an undo step that can never work again. Undo drops it,
	// stops the press, and touches nothing older.
	errStaleStep = errors.New("this step can no longer be undone")
)

// Labels is one value from each list, plus optional links.
type Labels struct {
	Project string   `json:"project"`
	Kind    string   `json:"kind"`
	Area    string   `json:"area"`
	Stage   string   `json:"stage"`
	From    string   `json:"from"`
	Links   []string `json:"link,omitempty"`
}

func (l Labels) IsEmpty() bool {
	return l.Project == "" && l.Kind == "" && l.Area == "" && l.Stage == "" && l.From == "" && len(l.Links) == 0
}

func (l Labels) Equal(o Labels) bool {
	if l.Project != o.Project || l.Kind != o.Kind || l.Area != o.Area || l.Stage != o.Stage || l.From != o.From || len(l.Links) != len(o.Links) {
		return false
	}
	for i := range l.Links {
		if l.Links[i] != o.Links[i] {
			return false
		}
	}
	return true
}

// Item is one file in items\. Names are the identity; a name never changes.
type Item struct {
	Name        string   `json:"name"`
	Path        string   `json:"-"`
	Size        int64    `json:"size"`
	Mod         int64    `json:"mod"`
	Hash        string   `json:"hash"`
	Labels      Labels   `json:"labels"`
	Header      bool     `json:"header"`
	Writable    bool     `json:"writable"`
	Text        bool     `json:"text"`
	Note        string   `json:"note,omitempty"`
	Missing     bool     `json:"missing,omitempty"`
	Line        string   `json:"line"`
	Reviewed    int64    `json:"reviewed,omitempty"`
	NeedsReview bool     `json:"needsReview,omitempty"`
	NeedsWhy    string   `json:"needsWhy,omitempty"`
	Stale       bool     `json:"stale,omitempty"`
	StaleWhy    []string `json:"staleWhy,omitempty"`
}

type Lists struct {
	Project []string `json:"project"`
	Kind    []string `json:"kind"`
	Area    []string `json:"area"`
	Stage   []string `json:"stage"`
	From    []string `json:"from"`
}

type indexDoc struct {
	Version int              `json:"version"`
	Root    string           `json:"root"`
	Items   map[string]*Item `json:"items"`
	Lists   Lists            `json:"lists"`
	Plans   map[string]*Plan `json:"plans,omitempty"`
	Rev     int              `json:"rev,omitempty"`
	Updated string           `json:"updated"`
}

type undoStep struct {
	At     string `json:"at"`
	Kind   string `json:"kind"`
	Item   string `json:"item"`
	Folder string `json:"folder,omitempty"`
	Before Labels `json:"before"`
	Ver    string `json:"ver,omitempty"`
	Label  string `json:"label,omitempty"`
	// Plan holds the plan record before the change, so Undo of a task action
	// puts back the exact task list, the order and the states.
	Plan *Plan `json:"plan,omitempty"`
}

type undoDoc struct {
	Steps []undoStep `json:"steps"`
}

type logEntry struct {
	N       int     `json:"n"`
	At      string  `json:"at"`
	Who     string  `json:"who"`
	Action  string  `json:"action"`
	Item    string  `json:"item,omitempty"`
	Before  *Labels `json:"before,omitempty"`
	After   *Labels `json:"after,omitempty"`
	Version string  `json:"version,omitempty"`
	Note    string  `json:"note,omitempty"`
	// v2 pack evidence and page edits.
	Pack     string   `json:"pack,omitempty"`
	Project  string   `json:"project,omitempty"`
	Need     string   `json:"need,omitempty"`
	Detail   int      `json:"detail,omitempty"`
	Tokens   int      `json:"tokens,omitempty"`
	CapHit   bool     `json:"capHit,omitempty"`
	Layers   string   `json:"layers,omitempty"`
	Names    []string `json:"names,omitempty"`
	Feedback string   `json:"feedback,omitempty"`
	// v4: agent sessions, scope, checks, revisions and reversions.
	Session    string `json:"session,omitempty"`
	Scope      string `json:"scope,omitempty"`
	AfterHash  string `json:"afterHash,omitempty"`
	Check      string `json:"check,omitempty"`
	Exit       *int   `json:"exit,omitempty"`
	Rev        int    `json:"rev,omitempty"`
	DurationMs int    `json:"durationMs,omitempty"`
}

type Config struct {
	Folder    string `json:"folder"`
	Port      int    `json:"port"`
	Cap       int    `json:"cap"`
	Theme     string `json:"theme"`
	HideDone  bool   `json:"hideDone"`
	WindowW   int    `json:"windowW,omitempty"`
	WindowH   int    `json:"windowH,omitempty"`
	WindowX   int    `json:"windowX,omitempty"`
	WindowY   int    `json:"windowY,omitempty"`
	Maximized bool   `json:"maximized,omitempty"`
}

type Store struct {
	mu sync.Mutex

	base    string
	cfg     Config
	cfgPath string

	root     string
	items    string
	rules    string
	projects string
	app      string
	vers     string
	shadow   string

	logPath   string
	undoPath  string
	idxPath   string
	backupDir string
	projPath  string

	idx    indexDoc
	undo   []undoStep
	logN   int
	hub    *Hub
	proj   []Project
	agents map[string]*agentState
	curCtx AgentCtx

	// mgr, when set, owns one undo stack and one event hub for every folder.
	mgr        *Manager
	folderName string
}

func defaultLists() Lists {
	return Lists{
		Project: []string{},
		Kind:    []string{"note", "spec", "plan", "design", "code", "doc", "link", "meeting", "decision", "question", "asset"},
		Area:    []string{"ui", "logic", "data", "copy", "testing", "setup"},
		Stage:   []string{"idea", "draft", "agreed", "built", "parked"},
		From:    []string{"me", "agent"},
	}
}

func now() string { return time.Now().Format(time.RFC3339) }

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Open starts the store. base is the folder that holds the .exe. override, when
// set, replaces the saved data folder for this run only.
func Open(base, override string) (*Store, error) {
	s := &Store{base: base, hub: NewHub()}
	s.cfgPath = filepath.Join(base, "app", "config.json")
	if err := os.MkdirAll(filepath.Dir(s.cfgPath), 0o755); err != nil {
		return nil, err
	}
	cfg, err := loadConfig(s.cfgPath)
	fresh := err != nil
	if err != nil {
		// Keep a broken config, as the index does, so nothing is thrown away.
		if _, statErr := os.Stat(s.cfgPath); statErr == nil {
			_ = os.Rename(s.cfgPath, filepath.Join(base, "app", "config.bad-"+time.Now().Format("20060102-150405")+".json"))
		}
		cfg = Config{}
	}
	if override != "" {
		cfg.Folder = override
	}
	if cfg.Folder == "" {
		cfg.Folder = base
	}
	if cfg.Port == 0 {
		cfg.Port = 7777
	}
	if cfg.Cap == 0 {
		cfg.Cap = 1500
	}
	if cfg.Theme != "dark" {
		cfg.Theme = "light"
	}
	if cfg.WindowW < minWindowW {
		cfg.WindowW = 1440
	}
	if cfg.WindowH < minWindowH {
		cfg.WindowH = 900
	}
	s.cfg = cfg
	root := cfg.Folder
	if override != "" {
		root = override
	}
	if root == "" {
		root = base
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		// The drive may be gone for now. Use the exe's folder, but keep the
		// saved choice so the app tries it again next time.
		root = base
	}
	if err := s.setRoot(root, true); err != nil {
		return nil, err
	}
	// A new folder gets a config file at once, so the cap, the port and the
	// theme are there to change by hand. A run-only folder override must not
	// change the saved choice.
	if fresh && override == "" {
		s.cfg.Folder = s.root
		if err := s.saveConfig(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func loadConfig(p string) (Config, error) {
	var c Config
	b, err := os.ReadFile(p)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	return c, nil
}

func (s *Store) saveConfig() error {
	b, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.cfgPath, b, 0o644)
}

func (s *Store) setRoot(root string, create bool) error {
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	if create {
		if err := os.MkdirAll(abs, 0o755); err != nil {
			return err
		}
	}
	s.root = abs
	s.items = filepath.Join(abs, "items")
	s.rules = filepath.Join(abs, "rules")
	s.projects = filepath.Join(abs, "projects")
	s.app = filepath.Join(abs, "app")
	s.projPath = filepath.Join(s.app, "projects.json")
	s.vers = filepath.Join(s.app, ".versions")
	s.shadow = filepath.Join(s.app, "shadow")
	s.logPath = filepath.Join(s.app, "log.jsonl")
	s.undoPath = filepath.Join(s.app, "undo.json")
	s.idxPath = filepath.Join(s.app, "index.json")

	// Older builds kept the copies in app\versions. The leading dot hides the
	// folder in Obsidian, which shows every folder that does not start with one.
	old := filepath.Join(s.app, "versions")
	if _, err := os.Stat(old); err == nil {
		if _, err := os.Stat(s.vers); os.IsNotExist(err) {
			_ = os.Rename(old, s.vers)
		}
	}
	for _, d := range []string{s.items, s.rules, s.projects, s.app, s.vers, s.shadow, filepath.Join(s.app, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	s.idx = s.loadIndex()
	if s.idx.Items == nil {
		s.idx.Items = map[string]*Item{}
	}
	if s.idx.Plans == nil {
		s.idx.Plans = map[string]*Plan{}
	}
	// Path is not saved in the index (it follows the folder). Fill it after
	// every load, or a pack sends an empty path for a file that did not
	// change since the last run.
	s.proj = s.loadProjects()
	if s.agents == nil {
		s.agents = map[string]*agentState{}
	}
	for n, it := range s.idx.Items {
		if it == nil {
			continue
		}
		it.Name = n
		it.Path = s.pathLocked(n)
	}
	if len(s.idx.Lists.Kind) == 0 {
		s.idx.Lists = defaultLists()
	}
	if s.ensureLists() {
		s.saveIndex()
	}
	s.undo = s.loadUndo()
	s.logN = s.countLog()
	return s.scanLocked()
}

// ensureLists adds values that newer builds need to an index made by an older
// one. It reports whether it changed anything.
func (s *Store) ensureLists() bool {
	for _, k := range s.idx.Lists.Kind {
		if k == "plan" {
			return false
		}
	}
	at := len(s.idx.Lists.Kind)
	for i, k := range s.idx.Lists.Kind {
		if k == "spec" {
			at = i + 1
			break
		}
	}
	out := make([]string, 0, len(s.idx.Lists.Kind)+1)
	out = append(out, s.idx.Lists.Kind[:at]...)
	out = append(out, "plan")
	out = append(out, s.idx.Lists.Kind[at:]...)
	s.idx.Lists.Kind = out
	return true
}

func (s *Store) loadIndex() indexDoc {
	var d indexDoc
	b, err := os.ReadFile(s.idxPath)
	if err == nil && json.Unmarshal(b, &d) == nil {
		d.Version = 1
		return d
	}
	if err == nil {
		// A corrupt index is kept, never thrown away.
		_ = os.Rename(s.idxPath, filepath.Join(s.app, "index.bad-"+time.Now().Format("20060102-150405")+".json"))
	}
	d.Version = 1
	d.Root = s.root
	d.Lists = defaultLists()
	d.Items = map[string]*Item{}
	return d
}

func (s *Store) saveIndex() {
	s.idx.Version = 1
	s.idx.Root = s.root
	s.idx.Updated = now()
	b, err := json.MarshalIndent(s.idx, "", "  ")
	if err != nil {
		return
	}
	tmp := s.idxPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return
	}
	if prev, err := os.ReadFile(s.idxPath); err == nil {
		_ = os.WriteFile(filepath.Join(s.app, "index.prev.json"), prev, 0o644)
	}
	_ = os.Rename(tmp, s.idxPath)
	s.hub.Publish("state")
}

func (s *Store) countLog() int {
	f, err := os.Open(s.logPath)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	buf := make([]byte, 64<<10)
	for {
		k, err := f.Read(buf)
		n += bytes.Count(buf[:k], []byte("\n"))
		if err != nil {
			return n
		}
	}
}

func (s *Store) log(e logEntry) {
	s.logN++
	e.N = s.logN
	if e.At == "" {
		e.At = now()
	}
	if e.Who == "" {
		e.Who = "app"
	}
	if e.Session == "" && s.curCtx.Session != "" {
		e.Session = s.curCtx.Session
	}
	if e.Scope == "" && s.curCtx.Scope != "" {
		e.Scope = s.curCtx.Scope
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	f, err := os.OpenFile(s.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

// updateItemLocked replaces or appends the body. The header is kept byte for
// byte, and the whole old file is saved before the new one is written.
func (s *Store) updateItemLocked(name, text, mode, reason, who string) (string, error) {
	it := s.idx.Items[name]
	if it == nil {
		return "", errNoItem
	}
	if it.Missing {
		return "", errors.New("the file is gone from the folder")
	}
	if !it.Writable {
		return "", errors.New("this file cannot be edited. Only plain text and Markdown files can")
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("the new text is empty. To clear a note, write at least one line")
	}
	if len(text) > maxEditBytes {
		return "", fmt.Errorf("the text is larger than %d MB. The limit for one edit is %d MB", maxEditBytes>>20, maxEditBytes>>20)
	}
	p := s.pathLocked(name)
	if p == "" {
		return "", errNoItem
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if it.Hash != "" && hashBytes(raw) != it.Hash {
		return "", errChanged
	}
	body, note := decodeText(raw)
	if note != "" {
		return "", errors.New(note)
	}
	h := headerInfo{}
	if s.headerFileLocked(name) {
		h = parseHeader(body)
	}

	var prefix []byte
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		prefix = append(prefix, raw[:3]...)
	}
	if h.has {
		prefix = append(prefix, body[:h.end]...)
	}
	newBody := text
	if strings.EqualFold(strings.TrimSpace(mode), "append") {
		old := strings.TrimRight(string(body[h.end:]), "\r\n")
		add := strings.TrimLeft(text, "\r\n")
		switch {
		case old == "":
			newBody = add
		case add == "":
			newBody = old + "\n"
		default:
			newBody = old + "\n\n" + add
		}
	}
	nb := append(append([]byte{}, prefix...), []byte(newBody)...)
	if len(nb) == 0 || nb[len(nb)-1] != '\n' {
		nb = append(nb, '\n')
	}
	if bytes.Equal(nb, raw) {
		return "", nil
	}

	ver, err := s.writeVersion(name, raw, "edit")
	if err != nil {
		return "", err
	}
	if err := s.writeAtomic(p, nb); err != nil {
		return "", err
	}
	info, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	it.Size = info.Size()
	it.Mod = info.ModTime().UnixMilli()
	it.Hash = hashBytes(nb)
	it.Line = lineOf(nb)
	it.Missing = false
	it.Reviewed = info.ModTime().UnixMilli()
	it.NeedsReview = false
	it.NeedsWhy = ""
	s.idx.Rev++
	s.writeShadow(name, nb)
	s.saveIndex()
	if who == "" {
		who = "agent"
	}
	s.log(logEntry{Who: who, Action: "edit", Item: name, Version: ver, Note: reason, AfterHash: it.Hash, Rev: s.idx.Rev})
	s.pushUndo(undoStep{Kind: "edit", Item: name, Ver: ver})
	return ver, nil
}

func (s *Store) Hub() *Hub { return s.hub }

// WindowSize is the last size of the app window. It is only a hint: a small
// screen is allowed to open the window smaller.
const (
	minWindowW = 900
	minWindowH = 600
)

func (s *Store) WindowSize() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, h := s.cfg.WindowW, s.cfg.WindowH
	if w < minWindowW {
		w = 1440
	}
	if h < minWindowH {
		h = 900
	}
	return w, h
}

func (s *Store) SetWindowSize(w, h int) error {
	if w < minWindowW || h < minWindowH {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.WindowW == w && s.cfg.WindowH == h {
		return nil
	}
	s.cfg.WindowW, s.cfg.WindowH = w, h
	return s.saveConfig()
}

// WindowState returns the last window position, size and maximized flag. A
// zero position means the window was never moved by the user.
func (s *Store) WindowState() (x, y, w, h int, max bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.WindowX, s.cfg.WindowY, s.cfg.WindowW, s.cfg.WindowH, s.cfg.Maximized
}

func (s *Store) SetWindowState(x, y, w, h int, max bool) error {
	if w < minWindowW || h < minWindowH || w > 16384 || h > 16384 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.WindowX == x && s.cfg.WindowY == y && s.cfg.WindowW == w && s.cfg.WindowH == h && s.cfg.Maximized == max {
		return nil
	}
	s.cfg.WindowX, s.cfg.WindowY, s.cfg.WindowW, s.cfg.WindowH, s.cfg.Maximized = x, y, w, h, max
	return s.saveConfig()
}

func (s *Store) SetTheme(theme string) error {
	theme = strings.ToLower(strings.TrimSpace(theme))
	if theme != "light" && theme != "dark" {
		return errors.New(`the theme must be "light" or "dark"`)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Theme = theme
	if err := s.saveConfig(); err != nil {
		return err
	}
	s.log(logEntry{Who: "me", Action: "theme", Note: theme})
	s.hub.Publish("state")
	return nil
}

// Archive sets stage: parked. A parked item stays everywhere except that a
// pack sends its title only, never its text.
func (s *Store) Archive(name string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	lb := it.Labels
	if on {
		if lb.Stage == "parked" {
			return nil
		}
		lb.Stage = "parked"
	} else {
		if lb.Stage != "parked" {
			return nil
		}
		lb.Stage = "draft"
	}
	return s.saveLabelsLocked(name, lb)
}

func (s *Store) AddList(list, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addListLocked(list, value, "me")
}

// addListLocked is the one writer. The caller holds the lock. The page and an
// agent can add a value; the log names which one did it.
func (s *Store) addListLocked(list, value, who string) error {
	list = strings.ToLower(strings.TrimSpace(list))
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("the new value is empty")
	}
	if hasControlChars(value) {
		return errors.New("one line only, with no control characters")
	}
	if len(value) > 80 {
		return errors.New("the new value is too long: 80 characters at most")
	}
	if who == "" {
		who = "me"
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
		return errors.New("there is no list called " + list)
	}
	for _, x := range *l {
		if x == value {
			return nil
		}
	}
	*l = append(*l, value)
	if list == "project" {
		sort.Strings(*l)
	}
	s.saveIndex()
	s.log(logEntry{Who: who, Action: "list-add", Note: list + ": " + value})
	return nil
}

// Views.

type Counts struct {
	Items    int `json:"items"`
	Unsorted int `json:"unsorted"`
	NotRead  int `json:"notRead"`
	Missing  int `json:"missing"`
}

type UndoView struct {
	At     string `json:"at"`
	Kind   string `json:"kind"`
	Item   string `json:"item"`
	Label  string `json:"label"`
	Folder string `json:"folder,omitempty"`
}

type StateView struct {
	Folder     string        `json:"folder"`
	FolderName string        `json:"folderName,omitempty"`
	Folders    []FolderView  `json:"folders,omitempty"`
	Active     string        `json:"active,omitempty"`
	ItemsDir   string        `json:"itemsDir"`
	Items      []Item        `json:"items"`
	Lists      Lists         `json:"lists"`
	Counts     Counts        `json:"counts"`
	Undo       *UndoView     `json:"undo"`
	Cap        int           `json:"cap"`
	Theme      string        `json:"theme"`
	Plans      []planCol     `json:"plans"`
	Recent     []RecentView  `json:"recent"`
	Packs      []PackView    `json:"packs"`
	PackStats  PackStats     `json:"packStats"`
	LastAgent  string        `json:"lastAgent,omitempty"`
	HideDone   bool          `json:"hideDone"`
	Projects   []ProjectView `json:"projects"`
	Rules      []string      `json:"rules"`
	StaleCount int           `json:"staleCount"`
	RunsOpen   int           `json:"runsOpen"`
}

func (s *Store) State() StateView {
	s.mu.Lock()
	defer s.mu.Unlock()

	v := StateView{
		Folder:   s.root,
		ItemsDir: s.items,
		Items:    []Item{},
		Lists:    s.idx.Lists,
		Cap:      s.cfg.Cap,
		Theme:    s.cfg.Theme,
		Plans:    s.planColsLocked(),
		HideDone: s.cfg.HideDone,
		Projects: s.projectViewsLocked(),
		Rules:    s.ruleNamesLocked(),
	}
	names := make([]string, 0, len(s.idx.Items))
	for n := range s.idx.Items {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		it := *s.idx.Items[n]
		it.Stale, it.StaleWhy = s.staleInfoLocked(n)
		if it.Stale {
			v.StaleCount++
		}
		v.Items = append(v.Items, it)
		if it.Labels.Project == "" {
			v.Counts.Unsorted++
		}
		if it.Note != "" {
			v.Counts.NotRead++
		}
		if it.Missing {
			v.Counts.Missing++
		}
	}
	v.Counts.Items = len(v.Items)

	if n := len(s.undo); n > 0 {
		st := s.undo[n-1]
		v.Undo = &UndoView{At: st.At, Kind: st.Kind, Item: st.Item, Label: undoText(st)}
	}

	entries := s.readLog(4000)
	v.RunsOpen = openRunsFromEntries(entries)
	for i := len(entries) - 1; i >= 0 && len(v.Recent) < 12; i-- {
		e := entries[i]
		note := e.Note
		if e.Action == "pack" && e.Need != "" {
			note = e.Need
		}
		if e.Action == "pack-feedback" {
			note = e.Feedback
		}
		v.Recent = append(v.Recent, RecentView{At: e.At, Who: e.Who, Action: e.Action, Item: e.Item, Note: trimRunes(note, 140), Pack: e.Pack})
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Who == "agent" {
			v.LastAgent = entries[i].At
			break
		}
	}
	v.Packs, v.PackStats = packViews(entries)
	return v
}

type ItemView struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Size        int64    `json:"size"`
	Mod         int64    `json:"mod"`
	Hash        string   `json:"hash"`
	Labels      Labels   `json:"labels"`
	Writable    bool     `json:"writable"`
	Header      bool     `json:"header"`
	Note        string   `json:"note,omitempty"`
	Missing     bool     `json:"missing,omitempty"`
	Text        string   `json:"text"`
	Body        string   `json:"body"`
	Truncated   bool     `json:"truncated"`
	Reviewed    int64    `json:"reviewed,omitempty"`
	NeedsReview bool     `json:"needsReview,omitempty"`
	NeedsWhy    string   `json:"needsWhy,omitempty"`
	Stale       bool     `json:"stale,omitempty"`
	StaleWhy    []string `json:"staleWhy,omitempty"`
	Scope       string   `json:"scope,omitempty"`
}

func (s *Store) ItemView(name string) (ItemView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	it := s.idx.Items[name]
	if it == nil {
		return ItemView{}, errNoItem
	}
	v := ItemView{
		Name:        it.Name,
		Path:        it.Path,
		Size:        it.Size,
		Hash:        it.Hash,
		Labels:      it.Labels,
		Writable:    it.Writable,
		Header:      it.Header,
		Note:        it.Note,
		Missing:     it.Missing,
		Reviewed:    it.Reviewed,
		NeedsReview: it.NeedsReview,
		NeedsWhy:    it.NeedsWhy,
		Scope:       s.itemProjectLocked(name),
	}
	v.Stale, v.StaleWhy = s.staleInfoLocked(name)
	if it.Missing {
		return v, nil
	}
	if it.Size > maxReadBytes {
		v.Writable = false
		if v.Note == "" {
			v.Note = "larger than 8 MB. Counted, not read in the page."
		}
		return v, nil
	}
	raw, err := os.ReadFile(s.pathLocked(name))
	if err != nil {
		return v, nil
	}
	body, note := decodeText(raw)
	if note != "" {
		v.Note = note
		return v, nil
	}
	v.Text = strings.ToValidUTF8(string(body), "")
	h := parseHeader(body)
	if h.has && s.headerFileLocked(name) {
		v.Body = strings.ToValidUTF8(string(body[h.end:]), "")
	} else {
		v.Body = v.Text
	}
	return v, nil
}

func (s *Store) FolderPath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.root
}
