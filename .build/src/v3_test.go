package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newManager(t *testing.T) (*Manager, string) {
	t.Helper()
	base := t.TempDir()
	m, err := NewManager(base, "")
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(m.Close)
	return m, base
}

func TestManagerMigratesV2Folder(t *testing.T) {
	base := t.TempDir()
	s, err := Open(base, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddList("project", "legacy"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem("old.md", []byte("# Old\nbody\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("old.md", Labels{Project: "legacy", Kind: "note"}); err != nil {
		t.Fatal(err)
	}

	m, err := NewManager(base, "")
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer m.Close()
	if len(m.Folders()) != 1 {
		t.Fatalf("want 1 folder, got %+v", m.Folders())
	}
	if !strings.EqualFold(m.ActivePath(), base) {
		t.Fatalf("active = %s, want %s", m.ActivePath(), base)
	}
	if got := m.State().Counts.Items; got != 1 {
		t.Fatalf("items = %d, want 1", got)
	}
	if _, err := os.Stat(filepath.Join(base, "app", "folders.json")); err != nil {
		t.Fatalf("folders.json: %v", err)
	}
	if len(m.undo) == 0 {
		t.Fatal("old undo steps were not moved to the global stack")
	}
	if _, err := m.Undo(); err != nil {
		t.Fatalf("global undo after migration: %v", err)
	}
}

func TestTwoFoldersStaySeparateAndUndo(t *testing.T) {
	m, base := newManager(t)
	other := filepath.Join(t.TempDir(), "Work")
	if _, err := m.AddFolder(other, "Work"); err != nil {
		t.Fatalf("add folder: %v", err)
	}
	if m.ActivePath() == "" || !strings.EqualFold(m.ActivePath(), other) {
		t.Fatalf("active = %s, want %s", m.ActivePath(), other)
	}
	if err := m.Active().AddList("project", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Active().CreateItem("same.md", []byte("# Work\nwork body\n")); err != nil {
		t.Fatal(err)
	}
	if err := m.Active().SaveLabels("same.md", Labels{Project: "work", Kind: "note"}); err != nil {
		t.Fatal(err)
	}

	if err := m.SetActive(base); err != nil {
		t.Fatal(err)
	}
	if err := m.Active().AddList("project", "home"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Active().CreateItem("same.md", []byte("# Home\nhome body\n")); err != nil {
		t.Fatal(err)
	}
	if err := m.Active().SaveLabels("same.md", Labels{Project: "home", Kind: "note"}); err != nil {
		t.Fatal(err)
	}
	if got := m.State().Counts.Items; got != 1 {
		t.Fatalf("active folder has %d item(s), want 1", got)
	}
	views := m.Folders()
	if len(views) != 2 {
		t.Fatalf("folders = %+v", views)
	}
	for _, v := range views {
		if v.Items != 1 {
			t.Fatalf("folder %s has %d items, want 1", v.Name, v.Items)
		}
	}

	out, isErr := m.CallTool("list_folders", json.RawMessage(`{}`))
	if isErr || !strings.Contains(out, "Work") || !strings.Contains(out, "SecondBrain") && !strings.Contains(out, filepath.Base(base)) {
		t.Fatalf("list_folders: %v %s", isErr, out)
	}
	pack, isErr := m.CallTool("ask_for_pack", json.RawMessage(`{"folder":"Work","project":"work","need":"same work"}`))
	if isErr {
		t.Fatalf("pack: %s", pack)
	}
	if !strings.Contains(pack, "folder: Work") || !strings.Contains(pack, "work body") {
		t.Fatalf("pack did not use the Work folder:\n%s", pack)
	}
	if strings.Contains(pack, "home body") {
		t.Fatalf("pack mixed the home folder into Work:\n%s", pack)
	}

	// A change in Work is undone while Home is active.
	if err := m.SetActive(other); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Active().CreateItem("later.md", []byte("later\n")); err != nil {
		t.Fatal(err)
	}
	if err := m.SetActive(base); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Undo(); err != nil {
		t.Fatalf("global undo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(other, "items", "later.md")); !os.IsNotExist(err) {
		t.Fatalf("undo did not remove the file in the other folder")
	}
}

func TestForgetFolderKeepsFiles(t *testing.T) {
	m, base := newManager(t)
	other := filepath.Join(t.TempDir(), "Later")
	if _, err := m.AddFolder(other, "Later"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Active().CreateItem("keep.md", []byte("keep me\n")); err != nil {
		t.Fatal(err)
	}
	if err := m.ForgetFolder(other); err != nil {
		t.Fatalf("forget: %v", err)
	}
	if len(m.Folders()) != 1 {
		t.Fatalf("folders after forget: %+v", m.Folders())
	}
	if _, err := os.Stat(filepath.Join(other, "items", "keep.md")); err != nil {
		t.Fatalf("forget deleted a file: %v", err)
	}
	if !strings.EqualFold(m.ActivePath(), base) {
		t.Fatalf("active after forget = %s", m.ActivePath())
	}
	if _, err := m.AddFolder(other, "Later"); err != nil {
		t.Fatalf("re-add: %v", err)
	}
	if got := m.State().Counts.Items; got != 1 {
		t.Fatalf("re-added folder has %d items, want 1", got)
	}
}

func TestBackupHasEveryFolder(t *testing.T) {
	m, _ := newManager(t)
	other := filepath.Join(t.TempDir(), "BackupWork")
	if _, err := m.AddFolder(other, "BackupWork"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Active().CreateItem("work.md", []byte("w\n")); err != nil {
		t.Fatal(err)
	}
	if err := m.SetActive(m.base); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Active().CreateItem("home.md", []byte("h\n")); err != nil {
		t.Fatal(err)
	}
	dest, err := m.BackupAll()
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	zr, err := zip.OpenReader(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	want := []string{
		"global/folders.json",
		"BackupWork/items/work.md",
		filepath.ToSlash(filepath.Base(m.base)) + "/items/home.md",
	}
	for _, w := range want {
		if !names[w] {
			t.Fatalf("zip has no %q. Names: %v", w, names)
		}
	}
}

func TestFoldersSurviveRestart(t *testing.T) {
	base := t.TempDir()
	m, err := NewManager(base, "")
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "Restart")
	if _, err := m.AddFolder(other, "Restart"); err != nil {
		t.Fatal(err)
	}
	m.Close()

	m2, err := NewManager(base, "")
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	defer m2.Close()
	if len(m2.Folders()) != 2 {
		t.Fatalf("folders after restart: %+v", m2.Folders())
	}
	if !strings.EqualFold(m2.ActivePath(), other) {
		t.Fatalf("active after restart = %s, want %s", m2.ActivePath(), other)
	}
}

func TestHandoffHasPlanNextAndChanges(t *testing.T) {
	s, _ := newStore(t)
	if err := s.AddList("project", "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePlan("Handoff test", "p"); err != nil {
		t.Fatal(err)
	}
	if _, isErr := s.CallTool("add_task", json.RawMessage(`{"plan":"handoff-test","text":"first step"}`)); isErr {
		t.Fatal("add first task")
	}
	if _, isErr := s.CallTool("start_task", json.RawMessage(`{"plan":"handoff-test","task":"t1"}`)); isErr {
		t.Fatal("start task")
	}
	if _, isErr := s.CallTool("check_task", json.RawMessage(`{"plan":"handoff-test","task":"t1"}`)); isErr {
		t.Fatal("check task")
	}
	if _, isErr := s.CallTool("add_task", json.RawMessage(`{"plan":"handoff-test","text":"second step"}`)); isErr {
		t.Fatal("add second task")
	}
	if _, err := s.CreateItem("decision.md", []byte("# Use JSON\nthe format decision\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("decision.md", Labels{Project: "p", Kind: "decision"}); err != nil {
		t.Fatal(err)
	}
	out, isErr := s.CallTool("handoff", json.RawMessage(`{"plan":"handoff-test"}`))
	if isErr {
		t.Fatalf("handoff: %s", out)
	}
	for _, want := range []string{"plan:", "next: t2 second step", "decisions:", "decision.md", "changes:", "tokens:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("handoff has no %q:\n%s", want, out)
		}
	}
}

func TestPackUsesNameAndLabels(t *testing.T) {
	s, _ := newStore(t)
	if err := s.AddList("project", "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem("banana-notes.md", []byte("# Banana notes\nbody\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("banana-notes.md", Labels{Project: "p", Kind: "note", Area: "testing"}); err != nil {
		t.Fatal(err)
	}
	out, isErr := s.CallTool("ask_for_pack", json.RawMessage(`{"project":"p","need":"banana testing","cap":800}`))
	if isErr {
		t.Fatalf("pack: %s", out)
	}
	if !strings.Contains(out, "name: banana") || !strings.Contains(out, "labels: testing") {
		t.Fatalf("pack did not say why it picked the item:\n%s", out)
	}
}

func TestPreviewPackDoesNotLog(t *testing.T) {
	s, _ := newStore(t)
	if err := s.AddList("project", "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem("p.md", []byte("# P\ntext\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("p.md", Labels{Project: "p", Kind: "note"}); err != nil {
		t.Fatal(err)
	}
	before := len(s.readLog(1000))
	out, isErr := s.CallTool("preview_pack", json.RawMessage(`{"project":"p","need":"text","cap":800}`))
	if isErr {
		t.Fatalf("preview: %s", out)
	}
	after := len(s.readLog(1000))
	if after != before {
		t.Fatalf("preview wrote a log line: %d -> %d", before, after)
	}
	if !strings.Contains(out, "Second Brain pack") {
		t.Fatalf("preview is not a pack:\n%s", out)
	}
}

func TestStaleFolderLockIsTakenOver(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	lock := `{"pid": 999999, "at": "2020-01-01T00:00:00Z"}`
	if err := os.WriteFile(filepath.Join(base, "app", ".owner"), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(base, "")
	if err != nil {
		t.Fatalf("stale lock must not stop the app: %v", err)
	}
	m.Close()
	if _, err := os.Stat(filepath.Join(base, "app", ".owner")); !os.IsNotExist(err) {
		t.Fatal("Close did not remove the lock")
	}
}
