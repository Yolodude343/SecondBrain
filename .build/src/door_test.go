package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCheckRunningRefusesAnotherFolder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			_, _ = w.Write([]byte(`{"app":"secondbrain","version":"0.2.0"}`))
		case "/api/state":
			_, _ = w.Write([]byte(`{"folder":"C:\\alpha"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	if err := checkRunning(port, `C:\beta`, "0.2.0"); err == nil {
		t.Fatal("a copy on another folder must be refused")
	}
	if err := checkRunning(port, `C:\alpha`, "0.2.0"); err != nil {
		t.Fatalf("the same folder must be accepted: %v", err)
	}
	if err := checkRunning(port, "", "0.3.0"); err == nil {
		t.Fatal("an older copy must be refused")
	}
}

func TestPathSurvivesARestart(t *testing.T) {
	base := t.TempDir()
	s, err := Open(base, "")
	if err != nil {
		t.Fatal(err)
	}
	writeItem(t, base, "p.md", []byte("---\nproject: p\n---\nbody text\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	// A second Open is a restart: the index is loaded from disk and the file
	// below did not change, so the scan skips it.
	s2, err := Open(base, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s2.buildPackLocked(PackRequest{Project: "p", Need: "start"}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	want := "path: " + filepath.Join(base, "items", "p.md")
	if !strings.Contains(p.Text, want) {
		t.Errorf("the pack has no path after a restart:\n%s", p.Text)
	}
}

func TestUndoRemovesAFiledNote(t *testing.T) {
	s, base := newStore(t)
	args := json.RawMessage(`{"title":"Temp Note","text":"temporary text\n","labels":{"project":"p"}}`)
	if out, isErr := s.CallTool("file_item", args); isErr {
		t.Fatalf("file_item: %s", out)
	}
	if _, err := os.Stat(filepath.Join(base, "items", "temp-note.md")); err != nil {
		t.Fatalf("the note was not filed: %v", err)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "items", "temp-note.md")); !os.IsNotExist(err) {
		t.Errorf("the note is still there after undo")
	}
	if n := s.State().Counts.Items; n != 0 {
		t.Errorf("%d items left after undo, want 0", n)
	}
	ents, err := os.ReadDir(filepath.Join(base, "app", ".versions", "temp-note.md"))
	if err != nil || len(ents) == 0 {
		t.Errorf("undo removed the note without keeping a copy: %v", err)
	}
}

func TestAnOffListValueDoesNotBlockOtherLabels(t *testing.T) {
	s, base := newStore(t)
	writeItem(t, base, "old.md", []byte("---\nproject: offlist\nkind: note\n---\nold body\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	args := json.RawMessage(`{"item":"old.md","mode":"add","labels":{"kind":"doc"}}`)
	out, isErr := s.CallTool("label_item", args)
	if isErr {
		t.Fatalf("a value that is already on the item must not block a change: %s", out)
	}
	raw, _ := os.ReadFile(filepath.Join(base, "items", "old.md"))
	if !strings.Contains(string(raw), "kind: doc") {
		t.Errorf("kind was not changed:\n%s", raw)
	}
	if !strings.Contains(string(raw), "project: offlist") {
		t.Errorf("the old project was lost:\n%s", raw)
	}
}
