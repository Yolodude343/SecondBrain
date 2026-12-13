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
	"unicode/utf8"
)

const (
	maxReadBytes = 8 << 20
	maxLineRunes = 120
	undoLimit    = 50
	previewBytes = 64 << 10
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
	Name     string `json:"name"`
	Path     string `json:"-"`
	Size     int64  `json:"size"`
	Mod      int64  `json:"mod"`
	Hash     string `json:"hash"`
	Labels   Labels `json:"labels"`
	Header   bool   `json:"header"`
	Writable bool   `json:"writable"`
	Text     bool   `json:"text"`
	Note     string `json:"note,omitempty"`
	Missing  bool   `json:"missing,omitempty"`
	Line     string `json:"line"`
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
	Updated string           `json:"updated"`
}

type undoStep struct {
	At     string `json:"at"`
	Kind   string `json:"kind"`
	Item   string `json:"item"`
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
}

type Config struct {
	Folder   string `json:"folder"`
	Port     int    `json:"port"`
	Cap      int    `json:"cap"`
	Theme    string `json:"theme"`
	HideDone bool   `json:"hideDone"`
}

type Store struct {
	mu sync.Mutex

	base    string
	cfg     Config
	cfgPath string

	root   string
	items  string
	app    string
	vers   string
	shadow string

	logPath  string
	undoPath string
	idxPath  string

	idx      indexDoc
	undo     []undoStep
	lastUndo string
	logN     int
	hub      *Hub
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
	s.app = filepath.Join(abs, "app")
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
	for _, d := range []string{s.items, s.app, s.vers, s.shadow, filepath.Join(s.app, "tmp")} {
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
	for n, it := range s.idx.Items {
		if it == nil {
			continue
		}
		it.Name = n
		it.Path = filepath.Join(s.items, n)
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

func (s *Store) loadUndo() []undoStep {
	var d undoDoc
	b, err := os.ReadFile(s.undoPath)
	if err != nil || json.Unmarshal(b, &d) != nil {
		return nil
	}
	if len(d.Steps) > undoLimit {
		d.Steps = d.Steps[len(d.Steps)-undoLimit:]
	}
	return d.Steps
}

func (s *Store) saveUndo() {
	b, err := json.MarshalIndent(undoDoc{Steps: s.undo}, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.undoPath, b, 0o644)
}

func (s *Store) pushUndo(st undoStep) {
	st.At = now()
	s.undo = append(s.undo, st)
	if len(s.undo) > undoLimit {
		s.undo = s.undo[len(s.undo)-undoLimit:]
	}
	s.saveUndo()
}

func (s *Store) countLog() int {
	b, err := os.ReadFile(s.logPath)
	if err != nil {
		return 0
	}
	return bytes.Count(b, []byte("\n"))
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

// Scan reads the folder. It only reads files whose size or time changed.
func (s *Store) Scan() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanLocked()
}

func (s *Store) scanLocked() error {
	ents, err := os.ReadDir(s.items)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(ents))
	changed := false

	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || ignoreName(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		seen[name] = true
		old := s.idx.Items[name]
		if old != nil && !old.Missing && old.Size == info.Size() && old.Mod == info.ModTime().UnixMilli() {
			continue
		}
		it, err := s.readItem(name, info, old)
		if err != nil {
			continue
		}
		s.idx.Items[name] = it
		changed = true
	}

	for name, it := range s.idx.Items {
		if !seen[name] && !it.Missing {
			it.Missing = true
			changed = true
			s.log(logEntry{Action: "missing", Item: name})
		}
	}

	if changed {
		s.saveIndex()
	}
	return nil
}

func ignoreName(n string) bool {
	if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "~$") {
		return true
	}
	switch strings.ToLower(n) {
	case "desktop.ini", "thumbs.db", "ehthumbs.db":
		return true
	}
	return false
}

func headerSafeExt(ext string) bool {
	switch ext {
	case ".md", ".markdown", ".txt", ".text", "":
		return true
	}
	return false
}

func (s *Store) readItem(name string, info os.FileInfo, old *Item) (*Item, error) {
	p := filepath.Join(s.items, name)
	it := &Item{Name: name, Path: p, Size: info.Size(), Mod: info.ModTime().UnixMilli()}

	if info.Size() > maxReadBytes {
		it.Note = "larger than 8 MB. Counted, not read."
		return it, nil
	}

	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	// If the file grew or changed while it was read, a copy is still running.
	// Do not store a half file; read it again on the next pass.
	if again, err := os.Stat(p); err == nil {
		if again.Size() != info.Size() || !again.ModTime().Equal(info.ModTime()) {
			return nil, errSkip
		}
	}
	it.Hash = hashBytes(raw)

	// A change we did not make: keep the copy we last saw, before it is lost.
	if old != nil && old.Hash != "" && old.Hash != it.Hash {
		if sh, err := os.ReadFile(filepath.Join(s.shadow, name)); err == nil && hashBytes(sh) == old.Hash {
			if ver, err := s.writeVersion(name, sh, "external"); err == nil {
				s.log(logEntry{Action: "external-edit", Item: name, Version: ver})
				// An edit made outside the app is a change like any other.
				// It must be the first thing Undo can put back.
				s.pushUndo(undoStep{Kind: "external", Item: name, Ver: ver, Label: "outside edit of " + name})
			}
		}
	}
	s.writeShadow(name, raw)

	it.Writable = headerSafeExt(strings.ToLower(filepath.Ext(name)))
	body, note := decodeText(raw)
	if note != "" {
		it.Note = note
		it.Writable = false
		return it, nil
	}

	it.Text = true
	h := parseHeader(body)
	it.Header = h.has
	if h.has {
		it.Labels = h.labels
	} else if old != nil && !old.Labels.IsEmpty() {
		// The header was removed outside the app. Do not lose the labels.
		it.Labels = old.Labels
		it.Note = "header missing. Labels kept from the app index."
	}
	it.Line = firstLine(body[h.end:])
	return it, nil
}

func (s *Store) writeShadow(name string, raw []byte) {
	_ = os.WriteFile(filepath.Join(s.shadow, name), raw, 0o644)
}

// decodeText returns the body without a UTF-8 BOM, or a reason it is not read.
func decodeText(raw []byte) ([]byte, string) {
	b := raw
	if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		b = b[3:]
	}
	if len(b) >= 2 {
		if (b[0] == 0xFF && b[1] == 0xFE) || (b[0] == 0xFE && b[1] == 0xFF) {
			return nil, "UTF-16 file. Counted, not read."
		}
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, "binary file. Counted, not read."
	}
	if !utf8.Valid(b) {
		return nil, "not UTF-8. Counted, not read."
	}
	return b, ""
}

type headerInfo struct {
	has    bool
	end    int
	lines  []string
	labels Labels
}

// splitLines returns each line without its ending, and the offset just after it.
func splitLines(b []byte) ([]string, []int) {
	lines := make([]string, 0, 16)
	next := make([]int, 0, 16)
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			lines = append(lines, strings.TrimSuffix(string(b[start:i]), "\r"))
			next = append(next, i+1)
			start = i + 1
		}
	}
	if start < len(b) {
		lines = append(lines, string(b[start:]))
		next = append(next, len(b))
	}
	return lines, next
}

func validKey(k string) bool {
	if k == "" {
		return false
	}
	for _, r := range k {
		ok := r == '_' || r == '-' || r == '.' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

func splitKV(s string) (string, string, bool) {
	i := strings.IndexByte(s, ':')
	if i <= 0 {
		return "", "", false
	}
	k := strings.TrimSpace(s[:i])
	if !validKey(k) {
		return "", "", false
	}
	return k, strings.TrimSpace(s[i+1:]), true
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var b strings.Builder
		esc := false
		for _, r := range s[1 : len(s)-1] {
			if esc {
				b.WriteRune(r)
				esc = false
				continue
			}
			if r == '\\' {
				esc = true
				continue
			}
			b.WriteRune(r)
		}
		return b.String()
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func parseInlineList(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		v = v[1 : len(v)-1]
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		p := unquote(strings.TrimSpace(part))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func isOurKey(k string) bool {
	switch strings.ToLower(k) {
	case "project", "kind", "area", "stage", "from", "link":
		return true
	}
	return false
}

// parseHeader accepts a block only when the very first line is ---, the block
// closes, and every line inside is a key: value pair or a list item.
func parseHeader(body []byte) headerInfo {
	var h headerInfo
	lines, next := splitLines(body)
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return h
	}
	limit := len(lines)
	closeAt := -1
	for i := 1; i < limit; i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			closeAt = i
			break
		}
	}
	if closeAt < 0 {
		return h
	}

	kept := make([]string, 0, closeAt)
	var lb Labels
	cur := ""
	for i := 1; i < closeAt; i++ {
		ln := lines[i]
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			kept = append(kept, ln)
			continue
		}
		if strings.HasPrefix(t, "- ") || t == "-" {
			if cur != "link" {
				return headerInfo{}
			}
			if t != "-" {
				lb.Links = append(lb.Links, unquote(strings.TrimSpace(strings.TrimPrefix(t, "-"))))
			}
			kept = append(kept, ln)
			continue
		}
		k, v, ok := splitKV(ln)
		if !ok {
			return headerInfo{}
		}
		cur = strings.ToLower(k)
		switch cur {
		case "project":
			lb.Project = unquote(v)
		case "kind":
			lb.Kind = unquote(v)
		case "area":
			lb.Area = unquote(v)
		case "stage":
			lb.Stage = unquote(v)
		case "from":
			lb.From = unquote(v)
		case "link":
			lb.Links = parseInlineList(v)
		}
		kept = append(kept, ln)
	}

	h.has = true
	h.end = next[closeAt]
	h.lines = kept
	h.labels = lb
	return h
}

func plainSafe(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == ' ' || r == '.' || r == '_' || r == '/' || r == '(' || r == ')' || r == '+' || r == '-':
			if i == 0 && (r == ' ' || r == '-' || r == '.') {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func yamlValue(s string) string {
	if s == "" {
		return ""
	}
	if plainSafe(s) {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '\\' || r == '"' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

func labelValue(lb Labels, key string) string {
	switch key {
	case "project":
		return yamlValue(lb.Project)
	case "kind":
		return yamlValue(lb.Kind)
	case "area":
		return yamlValue(lb.Area)
	case "stage":
		return yamlValue(lb.Stage)
	case "from":
		return yamlValue(lb.From)
	}
	return ""
}

// emitKey writes one key. A link list uses the block form, because that is how
// Obsidian stores a list property and how a name with a comma stays one value.
func emitKey(out []string, key string, lb Labels) ([]string, bool) {
	if key == "link" {
		if len(lb.Links) == 0 {
			return out, false
		}
		out = append(out, "link:")
		for _, l := range lb.Links {
			out = append(out, "  - "+yamlValue(l))
		}
		return out, true
	}
	v := labelValue(lb, key)
	if v == "" {
		return out, false
	}
	return append(out, key+": "+v), true
}

// buildFile rewrites only our six keys. Every other line, and every byte below
// the header, is kept exactly as it was. An empty label set removes the header.
func buildFile(raw []byte, h headerInfo, lb Labels) []byte {
	b := raw
	var bom []byte
	if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		bom = b[:3]
		b = b[3:]
	}
	nl := "\n"
	if bytes.Contains(b, []byte("\r\n")) {
		nl = "\r\n"
	}
	var body []byte
	if h.has {
		body = b[h.end:]
	} else {
		body = b
	}

	out := make([]string, 0, len(h.lines)+8)
	written := map[string]bool{}
	for i := 0; i < len(h.lines); i++ {
		ln := h.lines[i]
		k, _, ok := splitKV(ln)
		if !ok || !isOurKey(k) {
			out = append(out, ln)
			continue
		}
		key := strings.ToLower(k)
		// Drop this key's own list items too, or they are left behind as orphans.
		for i+1 < len(h.lines) {
			t := strings.TrimSpace(h.lines[i+1])
			if strings.HasPrefix(t, "- ") || t == "-" {
				i++
				continue
			}
			break
		}
		if next, ok := emitKey(out, key, lb); ok {
			out = next
			written[key] = true
		}
	}
	for _, key := range headerKeys {
		if written[key] {
			continue
		}
		if next, ok := emitKey(out, key, lb); ok {
			out = next
		}
	}

	if len(out) == 0 {
		if !h.has {
			return raw
		}
		// Remove the block: the file goes back to plain text.
		rest := append([]byte{}, bom...)
		return append(rest, body...)
	}

	var buf bytes.Buffer
	buf.Write(bom)
	buf.WriteString("---")
	buf.WriteString(nl)
	for _, ln := range out {
		buf.WriteString(ln)
		buf.WriteString(nl)
	}
	buf.WriteString("---")
	buf.WriteString(nl)
	buf.Write(body)
	return buf.Bytes()
}

func firstLine(b []byte) string {
	if len(b) > 8192 {
		b = b[:8192]
	}
	for _, ln := range strings.Split(string(b), "\n") {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		s = strings.TrimSpace(strings.TrimLeft(s, "#>*-+"))
		if s == "" {
			continue
		}
		r := []rune(s)
		if len(r) > maxLineRunes {
			return string(r[:maxLineRunes]) + "…"
		}
		return s
	}
	return ""
}

func lineOf(raw []byte) string {
	body, note := decodeText(raw)
	if note != "" {
		return ""
	}
	h := parseHeader(body)
	return firstLine(body[h.end:])
}

func (s *Store) writeVersion(name string, raw []byte, kind string) (string, error) {
	dir := filepath.Join(s.vers, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	stamp := time.Now().Format("20060102-150405.000")
	ext := filepath.Ext(name)
	full := filepath.Join(dir, stamp+"-"+kind+ext)
	for i := 1; i < 100; i++ {
		if _, err := os.Stat(full); os.IsNotExist(err) {
			break
		}
		full = filepath.Join(dir, fmt.Sprintf("%s-%s-%d%s", stamp, kind, i, ext))
	}
	if err := os.WriteFile(full, raw, 0o644); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(s.root, full)
	if err != nil {
		rel = full
	}
	return filepath.ToSlash(rel), nil
}

func (s *Store) writeAtomic(dest string, data []byte) error {
	tmp := filepath.Join(s.app, "tmp", fmt.Sprintf("w-%d.tmp", time.Now().UnixNano()))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	var err error
	for i := 0; i < 5; i++ {
		if err = os.Rename(tmp, dest); err == nil {
			return nil
		}
		time.Sleep(40 * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return err
}

func trimLabels(l *Labels) {
	l.Project = strings.TrimSpace(l.Project)
	l.Kind = strings.TrimSpace(l.Kind)
	l.Area = strings.TrimSpace(l.Area)
	l.Stage = strings.TrimSpace(l.Stage)
	l.From = strings.TrimSpace(l.From)
	links := make([]string, 0, len(l.Links))
	for _, k := range l.Links {
		k = strings.TrimSpace(k)
		if k != "" {
			links = append(links, k)
		}
	}
	l.Links = links
}

func (s *Store) validateLabels(l Labels) error {
	check := func(name, v string, list []string) error {
		if v == "" {
			return nil
		}
		for _, x := range list {
			if x == v {
				return nil
			}
		}
		return fmt.Errorf("%s %q is not on the list. Add it first, then try again", name, v)
	}
	if err := check("project", l.Project, s.idx.Lists.Project); err != nil {
		return err
	}
	if err := check("kind", l.Kind, s.idx.Lists.Kind); err != nil {
		return err
	}
	if err := check("area", l.Area, s.idx.Lists.Area); err != nil {
		return err
	}
	if err := check("stage", l.Stage, s.idx.Lists.Stage); err != nil {
		return err
	}
	if err := check("from", l.From, s.idx.Lists.From); err != nil {
		return err
	}
	if len(l.Links) > 100 {
		return errors.New("too many links: 100 at most")
	}
	for _, k := range l.Links {
		if strings.ContainsAny(k, `/\`) {
			return fmt.Errorf("link %q must be an item name, not a path", k)
		}
		if len(k) > 200 {
			return fmt.Errorf("link %q is too long", k)
		}
	}
	return nil
}

// validateLabelsChange checks only the values this change sets. A value that is
// already on the item may stay, even when the list no longer has it: a file
// labelled before a list change must not block every later edit.
func (s *Store) validateLabelsChange(old, lb Labels) error {
	chk := lb
	if chk.Project == old.Project {
		chk.Project = ""
	}
	if chk.Kind == old.Kind {
		chk.Kind = ""
	}
	if chk.Area == old.Area {
		chk.Area = ""
	}
	if chk.Stage == old.Stage {
		chk.Stage = ""
	}
	if chk.From == old.From {
		chk.From = ""
	}
	return s.validateLabels(chk)
}

// applyLabels is the only writer of a file header. It saves the old file first.
func (s *Store) applyLabels(name string, lb Labels, action, who string) (string, error) {
	if who == "" {
		who = "me"
	}
	it := s.idx.Items[name]
	if it == nil {
		return "", errNoItem
	}
	if err := s.validateLabelsChange(it.Labels, lb); err != nil {
		return "", err
	}
	if !it.Writable {
		it.Labels = lb
		s.saveIndex()
		s.log(logEntry{Who: who, Action: action, Item: name, After: &lb})
		return "", nil
	}

	p := filepath.Join(s.items, name)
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
	h := parseHeader(body)
	nb := buildFile(raw, h, lb)
	if bytes.Equal(nb, raw) {
		it.Labels = lb
		s.saveIndex()
		return "", nil
	}

	ver, err := s.writeVersion(name, raw, action)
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
	it.Labels = lb
	it.Header = true
	it.Missing = false
	it.Note = ""
	it.Line = lineOf(nb)
	s.writeShadow(name, nb)
	s.saveIndex()
	s.log(logEntry{Who: who, Action: action, Item: name, After: &lb, Version: ver})
	return ver, nil
}

func (s *Store) SaveLabels(name string, lb Labels) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLabelsLocked(name, lb)
}

func (s *Store) saveLabelsLocked(name string, lb Labels) error {
	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	lb.From = "me"
	trimLabels(&lb)
	before := it.Labels
	if before.Equal(lb) {
		return nil
	}
	ver, err := s.applyLabels(name, lb, "label", "me")
	if err != nil {
		return err
	}
	s.pushUndo(undoStep{Kind: "label", Item: name, Before: before, Ver: ver, Label: "labels of " + name})
	return nil
}

func (s *Store) Undo() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for len(s.undo) > 0 {
		st := s.undo[len(s.undo)-1]
		// Take the step off first. Running it can scan the folder, and a scan
		// can push a new outside-edit step; that step must stay on the list.
		s.undo = s.undo[:len(s.undo)-1]
		err := s.runUndoStep(st)
		if err == nil {
			s.saveUndo()
			s.lastUndo = undoText(st)
			return st.Item, nil
		}
		if errors.Is(err, errNoItem) || errors.Is(err, errStaleStep) {
			// Drop the stale step, but touch nothing else: one press must undo
			// one change, never an older one the button did not name.
			s.saveUndo()
			return "", fmt.Errorf("%s can no longer be undone. Nothing else was touched", undoText(st))
		}
		// A real error: keep the step, so the change is not lost from the list.
		s.undo = append(s.undo, st)
		s.saveUndo()
		return "", err
	}
	s.saveUndo()
	return "", errors.New("nothing to undo")
}

func (s *Store) runUndoStep(st undoStep) error {
	switch st.Kind {
	case "label":
		_, err := s.applyLabels(st.Item, st.Before, "undo", "me")
		return err
	case "delete":
		return s.restoreDeleted(st.Item, st.Ver, st.Plan)
	case "file", "create":
		return s.undoFile(st.Item)
	case "edit", "external":
		return s.restoreVersion(st.Item, st.Ver)
	case "plan":
		return s.undoPlanStep(st)
	case "plan-create":
		return s.undoPlanCreate(st.Item)
	}
	return errStaleStep
}

// LastUndoText names the change the last Undo put back. The page shows it, so
// a click never reports the wrong change.
func (s *Store) LastUndoText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastUndo
}

// Forget removes an item whose file is already gone. It never removes a file.
func (s *Store) Forget(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	if !it.Missing {
		return errors.New("this file is still on disk. The app never removes a file")
	}
	delete(s.idx.Items, name)
	delete(s.idx.Plans, name)
	s.dropUndoFor(name)
	s.saveIndex()
	_ = os.Remove(filepath.Join(s.shadow, name))
	s.log(logEntry{Who: "me", Action: "forget", Item: name})
	return nil
}

func (s *Store) dropUndoFor(name string) {
	kept := s.undo[:0]
	for _, st := range s.undo {
		if st.Item != name {
			kept = append(kept, st)
		}
	}
	s.undo = kept
	s.saveUndo()
}

// Delete removes the file from items\ after keeping a full copy in versions\.
// The text is never lost, and Undo can put the file back.
func (s *Store) Delete(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	it := s.idx.Items[name]
	if it == nil {
		return "", errNoItem
	}
	if it.Missing {
		return "", errors.New("this file is already gone. Use Forget to clear it")
	}

	p := filepath.Join(s.items, name)
	raw, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	ver := ""
	if err == nil {
		ver, err = s.writeVersion(name, raw, "delete")
		if err != nil {
			return "", err
		}
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		s.log(logEntry{Who: "me", Action: "delete-failed", Item: name, Version: ver, Note: err.Error()})
		return "", err
	}

	pb := clonePlan(s.idx.Plans[name])
	delete(s.idx.Items, name)
	delete(s.idx.Plans, name)
	_ = os.Remove(filepath.Join(s.shadow, name))
	s.dropUndoFor(name)
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "delete", Item: name, Version: ver})
	if ver != "" {
		s.pushUndo(undoStep{Kind: "delete", Item: name, Ver: ver, Plan: pb, Label: "delete of " + name})
	}
	return ver, nil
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
	p := filepath.Join(s.items, name)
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
	h := parseHeader(body)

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
	s.writeShadow(name, nb)
	s.saveIndex()
	if who == "" {
		who = "agent"
	}
	s.log(logEntry{Who: who, Action: "edit", Item: name, Version: ver, Note: reason})
	s.pushUndo(undoStep{Kind: "edit", Item: name, Ver: ver})
	return ver, nil
}

// restoreVersion puts a saved copy back. Undo of an edit goes through here.
func (s *Store) restoreVersion(name, ver string) error {
	if ver == "" {
		return errStaleStep
	}
	raw, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(ver)))
	if err != nil {
		return errStaleStep
	}
	dest := filepath.Join(s.items, name)
	// Trap: never overwrite without a version first. If the file changed since
	// the last scan, keep those bytes too, or an edit typed a second ago is
	// gone. The old copy alone is not enough.
	if cur, err := os.ReadFile(dest); err == nil {
		if it := s.idx.Items[name]; it != nil && it.Hash != "" && hashBytes(cur) != it.Hash {
			if v, err := s.writeVersion(name, cur, "external"); err == nil {
				s.log(logEntry{Who: "me", Action: "before-undo", Item: name, Version: v})
			}
		}
	}
	return s.applyRestored(name, raw, "undo-edit", ver)
}

// applyRestored writes one old copy over the item, tells the index exactly
// what the file is now, and scans. Nothing is saved here: the caller does that.
func (s *Store) applyRestored(name string, raw []byte, action, ver string) error {
	dest := filepath.Join(s.items, name)
	if err := s.writeAtomic(dest, raw); err != nil {
		return err
	}
	if it := s.idx.Items[name]; it != nil {
		if info, err := os.Stat(dest); err == nil {
			it.Size = info.Size()
			it.Mod = info.ModTime().UnixMilli()
		}
		it.Hash = hashBytes(raw)
		it.Line = lineOf(raw)
		it.Missing = false
		// Make the index match the bytes that are on disk now, or the next
		// scan sees a change and pushes a fake outside-edit step.
		if body, note := decodeText(raw); note == "" {
			it.Text = true
			if h := parseHeader(body); h.has {
				it.Header = true
				it.Labels = h.labels
				it.Note = ""
			} else {
				it.Note = "header missing. Labels kept from the app index."
			}
		} else {
			it.Note = note
			it.Text = false
		}
		s.writeShadow(name, raw)
		s.saveIndex()
	}
	s.log(logEntry{Who: "me", Action: action, Item: name, Version: ver})
	return s.scanLocked()
}

// VersionView is one saved copy of an item.
type VersionView struct {
	File string `json:"file"`
	At   string `json:"at"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
}

// Versions lists the saved copies of one item, newest first.
func (s *Store) Versions(name string) ([]VersionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.idx.Items[name] == nil {
		return nil, errNoItem
	}
	ents, err := os.ReadDir(filepath.Join(s.vers, name))
	if err != nil {
		return []VersionView{}, nil
	}
	out := make([]VersionView, 0, len(ents))
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, versionView(e.Name(), info.Size()))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File > out[j].File })
	if len(out) > 60 {
		out = out[:60]
	}
	return out, nil
}

func versionView(file string, size int64) VersionView {
	v := VersionView{File: file, Size: size}
	base := strings.TrimSuffix(file, filepath.Ext(file))
	parts := strings.SplitN(base, "-", 3)
	if len(parts) == 3 {
		// The stamp is local time, as the folder shows it.
		if t, err := time.ParseInLocation("20060102-150405.000", parts[0]+"-"+parts[1], time.Local); err == nil {
			v.At = t.Format(time.RFC3339)
		}
		v.Kind = parts[2]
	}
	return v
}

// Restore puts a saved copy back. The file it replaces is saved first, so the
// text that was there is never lost, and Undo puts it back.
func (s *Store) Restore(name, file string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.idx.Items[name] == nil {
		return "", errNoItem
	}
	if file == "" || file != filepath.Base(file) || strings.ContainsAny(file, `\/`) {
		return "", errors.New("that is not a saved copy of this item")
	}
	raw, err := os.ReadFile(filepath.Join(s.vers, name, file))
	if err != nil {
		return "", errors.New("there is no saved copy with that name")
	}
	p := filepath.Join(s.items, name)
	before := ""
	if cur, err := os.ReadFile(p); err == nil {
		if before, err = s.writeVersion(name, cur, "before-restore"); err != nil {
			return "", err
		}
	}
	rel := "app/.versions/" + name + "/" + file
	if err := s.applyRestored(name, raw, "restore-version", rel); err != nil {
		return "", err
	}
	if before != "" {
		s.pushUndo(undoStep{Kind: "edit", Item: name, Ver: before, Label: "restore of " + name})
	} else {
		// The file was gone, so the way back is to remove it again.
		s.pushUndo(undoStep{Kind: "file", Item: name, Label: "restore of " + name})
	}
	return file, nil
}

// undoFile removes a note that was filed, after keeping a full copy.
func (s *Store) undoFile(name string) error {
	if s.idx.Items[name] == nil {
		return errStaleStep
	}
	p := filepath.Join(s.items, name)
	raw, err := os.ReadFile(p)
	if err != nil {
		return errStaleStep
	}
	ver, err := s.writeVersion(name, raw, "undo-file")
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	delete(s.idx.Items, name)
	_ = os.Remove(filepath.Join(s.shadow, name))
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "undo-file", Item: name, Version: ver})
	return nil
}

func (s *Store) restoreDeleted(name, ver string, pb *Plan) error {
	if ver == "" {
		return errStaleStep
	}
	raw, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(ver)))
	if err != nil {
		return errStaleStep
	}
	dest := filepath.Join(s.items, name)
	if _, err := os.Stat(dest); err == nil {
		return errStaleStep
	}
	if err := s.writeAtomic(dest, raw); err != nil {
		return err
	}
	s.log(logEntry{Who: "me", Action: "restore", Item: name, Version: ver})
	if err := s.scanLocked(); err != nil {
		return err
	}
	// A plan note carries its tasks in the index. Undo of a delete must put
	// the tasks back too, or they are lost with the file.
	if pb != nil {
		s.idx.Plans[name] = clonePlan(pb)
		s.saveIndex()
	}
	return nil
}

// undoPlanStep puts the whole plan record back to the copy in the step. The
// step is popped in order, so no later change is overwritten.
func (s *Store) undoPlanStep(st undoStep) error {
	if st.Plan == nil {
		return errStaleStep
	}
	if s.idx.Items[st.Item] == nil {
		return errNoItem
	}
	s.idx.Plans[st.Item] = clonePlan(st.Plan)
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "undo-plan", Item: st.Item, Note: st.Label})
	return nil
}

// undoPlanCreate takes back a plan the app made: the note goes (a full copy is
// kept first) and the record with it.
func (s *Store) undoPlanCreate(name string) error {
	if s.idx.Items[name] == nil {
		return errNoItem
	}
	p := filepath.Join(s.items, name)
	raw, err := os.ReadFile(p)
	if err != nil {
		return errStaleStep
	}
	ver, err := s.writeVersion(name, raw, "undo-plan-create")
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	delete(s.idx.Items, name)
	delete(s.idx.Plans, name)
	_ = os.Remove(filepath.Join(s.shadow, name))
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "undo-plan-create", Item: name, Version: ver})
	return s.scanLocked()
}

func (s *Store) Hub() *Hub { return s.hub }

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
	list = strings.ToLower(strings.TrimSpace(list))
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("the new value is empty")
	}
	if strings.ContainsAny(value, "\r\n") {
		return errors.New("one line only")
	}
	if len(value) > 80 {
		return errors.New("the new value is too long: 80 characters at most")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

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
	s.log(logEntry{Who: "me", Action: "list-add", Note: list + ": " + value})
	return nil
}

func (s *Store) SetFolder(p string) (string, error) {
	p = strings.TrimSpace(strings.Trim(p, `"`))
	if p == "" {
		return "", errors.New("the folder is empty")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", fmt.Errorf("cannot use that folder: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.setRoot(abs, false); err != nil {
		return "", err
	}
	s.cfg.Folder = s.root
	if err := s.saveConfig(); err != nil {
		return "", err
	}
	s.log(logEntry{Action: "folder", Note: s.root})
	return s.root, nil
}

// Views.

type Counts struct {
	Items    int `json:"items"`
	Unsorted int `json:"unsorted"`
	NotRead  int `json:"notRead"`
	Missing  int `json:"missing"`
}

type UndoView struct {
	At    string `json:"at"`
	Kind  string `json:"kind"`
	Item  string `json:"item"`
	Label string `json:"label"`
}

// undoText says in words what one press of Undo will put back.
func undoText(st undoStep) string {
	if st.Label != "" {
		return st.Label
	}
	switch st.Kind {
	case "label":
		return "labels of " + st.Item
	case "edit", "external":
		return "text of " + st.Item
	case "delete":
		return "delete of " + st.Item
	case "file":
		return "new item " + st.Item
	case "plan-create":
		return "new plan " + st.Item
	}
	return st.Item
}

type StateView struct {
	Folder    string       `json:"folder"`
	ItemsDir  string       `json:"itemsDir"`
	Items     []Item       `json:"items"`
	Lists     Lists        `json:"lists"`
	Counts    Counts       `json:"counts"`
	Undo      *UndoView    `json:"undo"`
	Cap       int          `json:"cap"`
	Theme     string       `json:"theme"`
	Plans     []planCol    `json:"plans"`
	Recent    []RecentView `json:"recent"`
	Packs     []PackView   `json:"packs"`
	PackStats PackStats    `json:"packStats"`
	LastAgent string       `json:"lastAgent,omitempty"`
	HideDone  bool         `json:"hideDone"`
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
	}
	names := make([]string, 0, len(s.idx.Items))
	for n := range s.idx.Items {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		it := *s.idx.Items[n]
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

	entries := s.readLog(400)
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
	Name      string `json:"name"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Hash      string `json:"hash"`
	Labels    Labels `json:"labels"`
	Writable  bool   `json:"writable"`
	Header    bool   `json:"header"`
	Note      string `json:"note,omitempty"`
	Missing   bool   `json:"missing,omitempty"`
	Text      string `json:"text"`
	Body      string `json:"body"`
	Truncated bool   `json:"truncated"`
}

func (s *Store) ItemView(name string) (ItemView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	it := s.idx.Items[name]
	if it == nil {
		return ItemView{}, errNoItem
	}
	v := ItemView{
		Name:     it.Name,
		Path:     it.Path,
		Size:     it.Size,
		Hash:     it.Hash,
		Labels:   it.Labels,
		Writable: it.Writable,
		Header:   it.Header,
		Note:     it.Note,
		Missing:  it.Missing,
	}
	raw, err := os.ReadFile(filepath.Join(s.items, name))
	if err != nil {
		return v, nil
	}
	body, note := decodeText(raw)
	if note != "" {
		v.Note = note
		return v, nil
	}
	if len(body) > previewBytes {
		body = body[:previewBytes]
		v.Truncated = true
	}
	v.Text = strings.ToValidUTF8(string(body), "")
	h := parseHeader(body)
	if h.has {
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
