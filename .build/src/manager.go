package main

import (
	"archive/zip"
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

// Folder is one brain folder. Each folder is a full data folder: items, app,
// index, plans, versions and log. Nothing is moved when a folder is added.
type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type foldersDoc struct {
	Version int      `json:"version"`
	Active  string   `json:"active"`
	Folders []Folder `json:"folders"`
}

// FolderView is one row of the folder switcher.
type FolderView struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Items   int    `json:"items"`
	Active  bool   `json:"active"`
	Missing bool   `json:"missing,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Manager sits above the per-folder stores. It owns the folder list, the
// active folder, one global undo stack and one event hub.
type Manager struct {
	mu sync.Mutex

	base     string
	doc      foldersDoc
	docPath  string
	undoPath string
	undo     []undoStep
	stores   map[string]*Store
	broken   map[string]string
	hub      *Hub
}

func folderKey(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	return strings.ToLower(filepath.Clean(abs))
}

func folderBaseName(p string) string {
	b := filepath.Base(filepath.Clean(p))
	if b == "" || b == "." || b == string(filepath.Separator) {
		if v := filepath.VolumeName(p); v != "" {
			return v
		}
		return "Brain"
	}
	return b
}

func NewManager(base, override string) (*Manager, error) {
	absBase, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	m := &Manager{
		base:     absBase,
		docPath:  filepath.Join(absBase, "app", "folders.json"),
		undoPath: filepath.Join(absBase, "app", "undo-all.json"),
		stores:   map[string]*Store{},
		broken:   map[string]string{},
		hub:      NewHub(),
	}
	if err := os.MkdirAll(filepath.Join(absBase, "app"), 0o755); err != nil {
		return nil, err
	}

	doc, err := m.loadFolders()
	if err != nil {
		// v2 had one folder in app/config.json. Keep that folder as folder 1.
		cfg, _ := loadConfig(filepath.Join(absBase, "app", "config.json"))
		root := strings.TrimSpace(cfg.Folder)
		if root == "" {
			root = absBase
		}
		if abs, err := filepath.Abs(root); err == nil {
			root = abs
		}
		doc = foldersDoc{Version: 1, Active: root, Folders: []Folder{{Name: folderBaseName(root), Path: root}}}
	}
	m.doc = doc
	if len(m.doc.Folders) == 0 {
		m.doc.Folders = []Folder{{Name: folderBaseName(absBase), Path: absBase}}
		m.doc.Active = absBase
	}
	if override != "" {
		abs, err := filepath.Abs(strings.TrimSpace(override))
		if err == nil {
			found := false
			for _, f := range m.doc.Folders {
				if folderKey(f.Path) == folderKey(abs) {
					found = true
					break
				}
			}
			if !found {
				m.doc.Folders = append(m.doc.Folders, Folder{Name: folderBaseName(abs), Path: abs})
			}
			m.doc.Active = abs
		}
	}
	if err := m.saveFolders(); err != nil {
		return nil, err
	}

	for _, f := range m.doc.Folders {
		st, err := m.openFolder(f)
		if err != nil {
			m.broken[folderKey(f.Path)] = err.Error()
			continue
		}
		m.stores[folderKey(f.Path)] = st
	}
	if len(m.stores) == 0 {
		return nil, fmt.Errorf("no folder could be opened. %s", m.folderErrors())
	}
	if m.stores[folderKey(m.doc.Active)] == nil {
		for _, f := range m.doc.Folders {
			if m.stores[folderKey(f.Path)] != nil {
				m.doc.Active = f.Path
				break
			}
		}
	}
	if m.doc.Active == "" {
		for _, f := range m.doc.Folders {
			if m.stores[folderKey(f.Path)] != nil {
				m.doc.Active = f.Path
				break
			}
		}
	}
	_ = m.saveFolders()

	// One undo stack for all folders. A v2 folder keeps its old undo file as a
	// backup; its steps move into the global stack once.
	if _, err := os.Stat(m.undoPath); os.IsNotExist(err) {
		if err := m.migrateUndo(); err != nil {
			return nil, err
		}
	}
	m.undo = m.loadUndo()
	return m, nil
}

func (m *Manager) folderErrors() string {
	var parts []string
	for k, e := range m.broken {
		parts = append(parts, k+": "+e)
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

func (m *Manager) loadFolders() (foldersDoc, error) {
	var d foldersDoc
	b, err := os.ReadFile(m.docPath)
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(b, &d); err != nil {
		_ = os.Rename(m.docPath, filepath.Join(m.base, "app", "folders.bad-"+time.Now().Format("20060102-150405")+".json"))
		return d, err
	}
	if d.Version == 0 {
		d.Version = 1
	}
	return d, nil
}

func (m *Manager) saveFolders() error {
	m.doc.Version = 1
	b, err := json.MarshalIndent(m.doc, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.docPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.docPath)
}

func (m *Manager) openFolder(f Folder) (*Store, error) {
	abs, err := filepath.Abs(strings.TrimSpace(f.Path))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(abs, "app"), 0o755); err != nil {
		return nil, err
	}
	if err := lockFolder(abs); err != nil {
		return nil, err
	}
	st, err := Open(abs, "")
	if err != nil {
		unlockFolder(abs)
		return nil, err
	}
	st.mgr = m
	st.hub = m.hub
	st.folderName = f.Name
	// Back up now writes one zip for every folder under the install folder.
	// Health must look there, not in each folder's own backups\ folder.
	st.backupDir = filepath.Join(m.base, "backups")
	return st, nil
}

func lockPath(root string) string {
	return filepath.Join(root, "app", ".owner")
}

func lockFolder(root string) error {
	p := lockPath(root)
	var old struct {
		PID int    `json:"pid"`
		At  string `json:"at"`
	}
	if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &old) == nil {
		if old.PID != 0 && old.PID != os.Getpid() && pidAlive(old.PID) {
			return fmt.Errorf("this folder is open in another copy (pid %d). Close that copy, or remove %s if it is gone", old.PID, p)
		}
	}
	b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "at": now()})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return err
	}
	return nil
}

func unlockFolder(root string) {
	p := lockPath(root)
	var old struct {
		PID int `json:"pid"`
	}
	if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &old) == nil && old.PID != os.Getpid() {
		return
	}
	_ = os.Remove(p)
}

func (m *Manager) Active() *Store {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.stores[folderKey(m.doc.Active)]; st != nil {
		return st
	}
	for _, f := range m.doc.Folders {
		if st := m.stores[folderKey(f.Path)]; st != nil {
			return st
		}
	}
	return nil
}

func (m *Manager) storeByPath(p string) *Store {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stores[folderKey(p)]
}

func (m *Manager) ActivePath() string {
	st := m.Active()
	if st == nil {
		return ""
	}
	return st.root
}

func (m *Manager) FolderPath() string {
	return m.ActivePath()
}

func (m *Manager) Hub() *Hub {
	return m.hub
}

func (m *Manager) folderDisplayName(path string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, f := range m.doc.Folders {
		if folderKey(f.Path) == folderKey(path) {
			return f.Name
		}
	}
	return folderBaseName(path)
}

func (m *Manager) findFolderLocked(ref string) *Folder {
	ref = strings.TrimSpace(strings.Trim(ref, `"`))
	if ref == "" {
		return nil
	}
	key := folderKey(ref)
	for i := range m.doc.Folders {
		if folderKey(m.doc.Folders[i].Path) == key {
			return &m.doc.Folders[i]
		}
	}
	low := strings.ToLower(ref)
	for i := range m.doc.Folders {
		f := &m.doc.Folders[i]
		if strings.ToLower(f.Name) == low || strings.ToLower(folderBaseName(f.Path)) == low {
			return f
		}
	}
	return nil
}

func (m *Manager) Folders() []FolderView {
	m.mu.Lock()
	list := append([]Folder{}, m.doc.Folders...)
	active := m.doc.Active
	broken := map[string]string{}
	for k, v := range m.broken {
		broken[k] = v
	}
	m.mu.Unlock()

	out := make([]FolderView, 0, len(list))
	for _, f := range list {
		v := FolderView{Name: f.Name, Path: f.Path, Active: folderKey(f.Path) == folderKey(active)}
		st := m.storeByPath(f.Path)
		if st == nil {
			v.Missing = true
			v.Error = broken[folderKey(f.Path)]
		} else {
			st.mu.Lock()
			v.Items = len(st.idx.Items)
			st.mu.Unlock()
		}
		out = append(out, v)
	}
	return out
}

func (m *Manager) SetActive(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.findFolderLocked(p)
	if f == nil {
		return fmt.Errorf("no folder called %q", p)
	}
	if m.stores[folderKey(f.Path)] == nil {
		return fmt.Errorf("folder %s is not open: %s", f.Path, m.broken[folderKey(f.Path)])
	}
	m.doc.Active = f.Path
	if err := m.saveFolders(); err != nil {
		return err
	}
	m.hub.Publish("state")
	return nil
}

func (m *Manager) AddFolder(p, name string) (string, error) {
	p = strings.TrimSpace(strings.Trim(p, `"`))
	if p == "" {
		return "", errors.New("the folder is empty")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if name = strings.TrimSpace(name); name == "" {
		name = folderBaseName(abs)
	}
	if len([]rune(name)) > 60 {
		return "", errors.New("the folder name is too long: 60 characters at most")
	}

	m.mu.Lock()
	if f := m.findFolderLocked(abs); f != nil {
		m.doc.Active = f.Path
		_ = m.saveFolders()
		m.mu.Unlock()
		return f.Path, nil
	}
	m.mu.Unlock()

	st, err := m.openFolder(Folder{Name: name, Path: abs})
	if err != nil {
		return "", fmt.Errorf("cannot add that folder: %w", err)
	}
	m.mu.Lock()
	m.stores[folderKey(abs)] = st
	m.doc.Folders = append(m.doc.Folders, Folder{Name: name, Path: abs})
	m.doc.Active = abs
	if err := m.saveFolders(); err != nil {
		m.mu.Unlock()
		return "", err
	}
	m.mu.Unlock()
	m.hub.Publish("state")
	return abs, nil
}

func (m *Manager) RenameFolder(p, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("the folder name is empty")
	}
	if len([]rune(name)) > 60 {
		return errors.New("the folder name is too long: 60 characters at most")
	}
	m.mu.Lock()
	f := m.findFolderLocked(p)
	if f == nil {
		m.mu.Unlock()
		return fmt.Errorf("no folder called %q", p)
	}
	f.Name = name
	err := m.saveFolders()
	m.mu.Unlock()
	if err != nil {
		return err
	}
	// A pack reads folderName under the store lock. Set it there, after the
	// manager lock is released, or the two locks can run into each other.
	if st := m.storeByPath(f.Path); st != nil {
		st.mu.Lock()
		st.folderName = name
		st.mu.Unlock()
	}
	m.hub.Publish("state")
	return nil
}

// ForgetFolder removes a folder from the list. It never deletes a file.
func (m *Manager) ForgetFolder(p string) error {
	m.mu.Lock()
	f := m.findFolderLocked(p)
	if f == nil {
		m.mu.Unlock()
		return fmt.Errorf("no folder called %q", p)
	}
	if len(m.doc.Folders) <= 1 {
		m.mu.Unlock()
		return errors.New("keep at least one folder")
	}
	key := folderKey(f.Path)
	kept := m.doc.Folders[:0]
	for _, x := range m.doc.Folders {
		if folderKey(x.Path) != key {
			kept = append(kept, x)
		}
	}
	m.doc.Folders = kept
	st := m.stores[key]
	delete(m.stores, key)
	if folderKey(m.doc.Active) == key {
		m.doc.Active = m.doc.Folders[0].Path
	}
	err := m.saveFolders()
	m.mu.Unlock()
	if st != nil {
		unlockFolder(st.root)
	}
	if err == nil {
		m.hub.Publish("state")
	}
	return err
}

func (m *Manager) State() StateView {
	st := m.Active()
	var v StateView
	if st != nil {
		v = st.State()
	}
	v.Folders = m.Folders()
	if st != nil {
		v.Active = st.root
		v.FolderName = m.folderDisplayName(st.root)
	}
	m.mu.Lock()
	if n := len(m.undo); n > 0 {
		u := m.undo[n-1]
		v.Undo = &UndoView{At: u.At, Kind: u.Kind, Item: u.Item, Label: undoText(u), Folder: folderBaseName(u.Folder)}
	}
	m.mu.Unlock()
	return v
}

// pushStep is the one writer for the global undo stack. The caller holds the
// folder store lock, so this must not lock a store.
func (m *Manager) pushStep(st *Store, step undoStep) {
	step.Folder = st.root
	step.At = now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.undo = append(m.undo, step)
	if len(m.undo) > undoLimit {
		m.undo = m.undo[len(m.undo)-undoLimit:]
	}
	m.saveUndoLocked()
}

func (m *Manager) loadUndo() []undoStep {
	var d undoDoc
	b, err := os.ReadFile(m.undoPath)
	if err != nil || json.Unmarshal(b, &d) != nil {
		return nil
	}
	if len(d.Steps) > undoLimit {
		d.Steps = d.Steps[len(d.Steps)-undoLimit:]
	}
	return d.Steps
}

func (m *Manager) saveUndoLocked() {
	b, err := json.MarshalIndent(undoDoc{Steps: m.undo}, "", "  ")
	if err != nil {
		return
	}
	tmp := m.undoPath + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, m.undoPath)
	}
}

func (m *Manager) migrateUndo() error {
	var steps []undoStep
	for _, st := range m.stores {
		st.mu.Lock()
		for _, s := range st.undo {
			s.Folder = st.root
			steps = append(steps, s)
		}
		if len(st.undo) > 0 {
			_ = os.Rename(st.undoPath, filepath.Join(st.app, "undo.v2.json"))
		}
		st.undo = nil
		st.mu.Unlock()
	}
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].At < steps[j].At })
	if len(steps) > undoLimit {
		steps = steps[len(steps)-undoLimit:]
	}
	m.undo = steps
	m.saveUndoLocked()
	return nil
}

// Undo pops one global step. It runs with the store lock and never falls
// through to an older step.
func (m *Manager) Undo() (string, error) {
	for {
		m.mu.Lock()
		if len(m.undo) == 0 {
			m.mu.Unlock()
			return "", errors.New("nothing to undo")
		}
		st := m.undo[len(m.undo)-1]
		m.undo = m.undo[:len(m.undo)-1]
		m.saveUndoLocked()
		m.mu.Unlock()

		store := m.storeByPath(st.Folder)
		if store == nil {
			return "", fmt.Errorf("%s can no longer be undone. Its folder is not open", undoText(st))
		}
		store.mu.Lock()
		err := store.runUndoStep(st)
		store.mu.Unlock()
		if err == nil {
			m.hub.Publish("state")
			return st.Item, nil
		}
		if errors.Is(err, errNoItem) || errors.Is(err, errStaleStep) {
			m.hub.Publish("state")
			return "", fmt.Errorf("%s can no longer be undone. Nothing else was touched", undoText(st))
		}
		m.mu.Lock()
		m.undo = append(m.undo, st)
		m.saveUndoLocked()
		m.mu.Unlock()
		return "", err
	}
}

func (m *Manager) ScanAll() error {
	stores := m.storeList()
	var first error
	for _, st := range stores {
		if err := st.Scan(); err != nil && first == nil {
			first = fmt.Errorf("%s: %w", st.root, err)
		}
	}
	return first
}

func (m *Manager) storeList() []*Store {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Store, 0, len(m.stores))
	for _, st := range m.stores {
		out = append(out, st)
	}
	return out
}

func (m *Manager) SetConfig(cap int, hideDone *bool, theme string) error {
	var first error
	for _, st := range m.storeList() {
		if err := st.SetConfig(cap, hideDone, theme); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (m *Manager) SetTheme(theme string) error {
	var first error
	for _, st := range m.storeList() {
		if err := st.SetTheme(theme); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (m *Manager) AddList(list, value string) error {
	st := m.Active()
	if st == nil {
		return errors.New("no folder is open")
	}
	return st.AddList(list, value)
}

// CallTool is the agent door. The page's own calls go through CallToolAs.
func (m *Manager) CallTool(name string, args json.RawMessage) (string, bool) {
	return m.CallToolCtx(name, args, AgentCtx{Who: "agent"})
}

// CallToolAs picks the folder named in the arguments, or the active folder.
// who is "me" for the page and "agent" for an agent; any other value is an
// agent, so a page cannot pretend to be one and an agent cannot claim to be you.
func (m *Manager) CallToolAs(name string, args json.RawMessage, who string) (string, bool) {
	return m.CallToolCtx(name, args, AgentCtx{Who: who})
}

// CallToolCtx is the scoped agent door. A scoped call always goes to the open
// workspace; the folder argument is ignored so a profile cannot reach another
// folder by naming it. The store refuses any file outside the scope.
func (m *Manager) CallToolCtx(name string, args json.RawMessage, ctx AgentCtx) (string, bool) {
	if ctx.Who != "me" {
		ctx.Who = "agent"
	}
	ctx.Scope = strings.ToLower(strings.TrimSpace(ctx.Scope))
	ctx.Session = strings.TrimSpace(ctx.Session)
	if ctx.Scope != "" {
		if name == "list_folders" {
			name = "get_scope"
			args = json.RawMessage("{}")
		}
		st := m.Active()
		if st == nil {
			return "no workspace is open", true
		}
		return st.CallToolCtx(name, args, ctx)
	}
	if name == "list_folders" {
		b, _ := json.MarshalIndent(m.Folders(), "", "  ")
		return string(b), false
	}
	var a struct {
		Folder string `json:"folder"`
	}
	_ = json.Unmarshal(args, &a)
	st := m.Active()
	if strings.TrimSpace(a.Folder) != "" {
		m.mu.Lock()
		f := m.findFolderLocked(a.Folder)
		m.mu.Unlock()
		if f == nil {
			return "no folder called \"" + a.Folder + "\". Call list_folders for the names and paths.", true
		}
		st = m.storeByPath(f.Path)
		if st == nil {
			return "folder " + f.Path + " is not open. " + m.broken[folderKey(f.Path)], true
		}
	}
	if st == nil {
		return "no folder is open", true
	}
	return st.CallToolCtx(name, args, ctx)
}

func (m *Manager) SetWindowSize(w, h int) error {
	st := m.Active()
	if st == nil {
		return nil
	}
	return st.SetWindowSize(w, h)
}

func (m *Manager) SetWindowState(x, y, w, h int, max bool) error {
	st := m.Active()
	if st == nil {
		return nil
	}
	return st.SetWindowState(x, y, w, h, max)
}

// Health adds one row per folder to the active folder's health rows.
func (m *Manager) Health() []HealthRow {
	rows := []HealthRow{}
	views := m.Folders()
	for _, f := range views {
		state := "ok"
		detail := f.Path
		if f.Missing {
			state = "warn"
			detail += " · not open: " + f.Error
		} else {
			detail += fmt.Sprintf(" · %d item(s)", f.Items)
		}
		if f.Active {
			detail += " · active"
		}
		rows = append(rows, HealthRow{Name: "Folder " + f.Name, State: state, Detail: detail})
	}
	if st := m.Active(); st != nil {
		rows = append(rows, st.Health()...)
	}
	return rows
}

// BackupAll writes one zip with every open folder under its own name. It
// copies files; it never moves one.
func (m *Manager) BackupAll() (string, error) {
	stores := m.storeList()
	dir := filepath.Join(m.base, "backups")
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
	used := map[string]bool{}
	for _, st := range stores {
		label := folderBaseName(st.root)
		labelName := label
		for i := 2; used[labelName]; i++ {
			labelName = fmt.Sprintf("%s-%d", label, i)
		}
		used[labelName] = true
		if err := zipTree(zw, st.items, st.items, labelName+"/items", nil); err != nil {
			return fail(err)
		}
		if err := st.zipWorkspaceExtrasLocked(zw, labelName); err != nil {
			return fail(err)
		}
		if err := zipTree(zw, st.app, st.app, labelName+"/app", zipSkipApp(st.app)); err != nil {
			return fail(err)
		}
	}
	if b, err := os.ReadFile(m.docPath); err == nil {
		w, _ := zw.Create("global/folders.json")
		_, _ = w.Write(b)
	}
	if b, err := os.ReadFile(m.undoPath); err == nil {
		w, _ := zw.Create("global/undo-all.json")
		_, _ = w.Write(b)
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
	// Rename only after the whole zip is on disk. A stopped app must not leave
	// a half zip that health then calls the newest backup.
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if st := m.Active(); st != nil {
		st.mu.Lock()
		st.log(logEntry{Who: "me", Action: "backup-all", Note: name})
		st.mu.Unlock()
	}
	return dest, nil
}

func (m *Manager) Close() {
	for _, st := range m.storeList() {
		unlockFolder(st.root)
	}
}
