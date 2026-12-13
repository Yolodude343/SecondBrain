package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Undo must walk plan actions one at a time, newest first.
func TestUndoPlanActions(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "u1", "title": "U1", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "u1", "text": "one"}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	if out, isErr := tc(t, s, "start_task", map[string]any{"plan": "u1", "task": "1"}); isErr {
		t.Fatalf("start_task: %s", out)
	}
	if out, isErr := tc(t, s, "check_task", map[string]any{"plan": "u1", "task": "1"}); isErr {
		t.Fatalf("check_task: %s", out)
	}

	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo check: %v", err)
	}
	v, _ := s.getPlanLocked("u1")
	if v.Done != 0 || v.Tasks[0].State != "doing" {
		t.Fatalf("undo of check left state %q done=%d, want doing", v.Tasks[0].State, v.Done)
	}

	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo start: %v", err)
	}
	v, _ = s.getPlanLocked("u1")
	if v.Tasks[0].State != "todo" {
		t.Fatalf("undo of start left state %q", v.Tasks[0].State)
	}

	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo add: %v", err)
	}
	v, _ = s.getPlanLocked("u1")
	if v.Total != 0 {
		t.Fatalf("undo of add left %d tasks", v.Total)
	}

	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo create: %v", err)
	}
	if len(s.listPlansLocked()) != 0 {
		t.Fatalf("the plan is still there after undoing its creation")
	}
	ents, err := os.ReadDir(filepath.Join(s.app, ".versions", "u1.md"))
	if err != nil || len(ents) == 0 {
		t.Fatalf("no copy of the plan note before it was removed: %v", err)
	}
}

func TestUndoPlanCreateRemovesTheNote(t *testing.T) {
	s, base := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "made", "title": "Made", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	if _, err := os.Stat(filepath.Join(base, "items", "made.md")); err != nil {
		t.Fatalf("the note was not written: %v", err)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "items", "made.md")); !os.IsNotExist(err) {
		t.Errorf("the note is still there after undo")
	}
	if s.idx.Items["made.md"] != nil {
		t.Errorf("the item is still in the index")
	}
	if len(s.listPlansLocked()) != 0 {
		t.Errorf("the plan record is still there")
	}
	ents, err := os.ReadDir(filepath.Join(base, "app", ".versions", "made.md"))
	if err != nil || len(ents) == 0 {
		t.Errorf("undo removed the note without keeping a copy: %v", err)
	}
}

func TestUndoRemoveTaskPutsItBack(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "order", "title": "Order", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	for _, txt := range []string{"one", "two", "three"} {
		if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "order", "text": txt}); isErr {
			t.Fatalf("add_task: %s", out)
		}
	}
	if out, isErr := tc(t, s, "remove_task", map[string]any{"plan": "order", "task": "2"}); isErr {
		t.Fatalf("remove_task: %s", out)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	v, err := s.getPlanLocked("order")
	if err != nil {
		t.Fatal(err)
	}
	if v.Total != 3 || v.Tasks[0].ID != "t1" || v.Tasks[1].ID != "t2" || v.Tasks[2].ID != "t3" {
		t.Fatalf("tasks after undo: %+v", v.Tasks)
	}
	if v.Tasks[1].Text != "two" || v.Tasks[1].State != "todo" {
		t.Fatalf("the task came back wrong: %+v", v.Tasks[1])
	}
}

func TestUndoDeleteRestoresPlanTasks(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "del", "title": "Del", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "del", "text": "first"}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "del", "text": "second"}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	if _, err := s.Delete("del.md"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(s.listPlansLocked()) != 0 {
		t.Fatalf("the plan record stayed after the note was deleted")
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	v, err := s.getPlanLocked("del")
	if err != nil {
		t.Fatalf("the plan did not come back: %v", err)
	}
	if v.Total != 2 || v.Tasks[1].Text != "second" {
		t.Fatalf("tasks after undo: %+v", v.Tasks)
	}
}

// An edit made outside the app must be the first thing Undo can put back.
func TestExternalEditCanBeUndone(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "ext.md", []byte("---\nproject: p\n---\nolder text\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("---\nproject: p\n---\nnew text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if len(s.undo) != 1 || s.undo[0].Kind != "external" {
		t.Fatalf("undo steps = %+v, want one external step", s.undo)
	}
	u := s.State().Undo
	if u == nil || !strings.Contains(u.Label, "outside edit") {
		t.Fatalf("the undo button does not name the outside edit: %+v", u)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := string(readItem(t, p)); !strings.Contains(got, "older text") {
		t.Fatalf("the text did not come back:\n%s", got)
	}
}

func TestArchiveKeepsTheTextOut(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "file_item", map[string]any{
		"title": "Archived note", "text": "secret body\n",
		"labels": map[string]any{"project": "p", "kind": "note", "stage": "draft"},
	}); isErr {
		t.Fatalf("file_item: %s", out)
	}
	if err := s.Archive("archived-note.md", true); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if got := s.idx.Items["archived-note.md"].Labels.Stage; got != "parked" {
		t.Fatalf("stage = %q, want parked", got)
	}
	p, err := s.buildPackLocked(PackRequest{Project: "p", Need: "read it", Cap: 4000}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.Text, "secret body") {
		t.Errorf("a parked item sent its text:\n%s", p.Text)
	}
	if !strings.Contains(p.Text, "archived-note.md") {
		t.Errorf("a parked item must still be named")
	}
	if err := s.Archive("archived-note.md", false); err != nil {
		t.Fatalf("unpark: %v", err)
	}
	if got := s.idx.Items["archived-note.md"].Labels.Stage; got != "draft" {
		t.Fatalf("stage after unpark = %q, want draft", got)
	}
}

// Stage 5: a new folder must get app\config.json at once, with the defaults
// a person can then change by hand.
func TestFirstRunWritesConfig(t *testing.T) {
	base := t.TempDir()
	if _, err := Open(base, ""); err != nil {
		t.Fatalf("Open: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(base, "app", "config.json"))
	if err != nil {
		t.Fatalf("no config file on the first run: %v", err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("config is not JSON: %v", err)
	}
	if c.Folder != base {
		t.Errorf("folder = %q, want %q", c.Folder, base)
	}
	if c.Cap != 1500 || c.Theme != "light" || c.Port != 7777 {
		t.Errorf("config defaults = %+v", c)
	}
}

func TestThemeIsSaved(t *testing.T) {
	s, base := newStore(t)
	if got := s.State().Theme; got != "light" {
		t.Fatalf("first theme = %q, want light", got)
	}
	if err := s.SetTheme("dark"); err != nil {
		t.Fatalf("set theme: %v", err)
	}
	s2, err := Open(base, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.State().Theme; got != "dark" {
		t.Fatalf("theme after restart = %q, want dark", got)
	}
	if err := s.SetTheme("blue"); err == nil {
		t.Fatal("an unknown theme must be refused")
	}
}

// Trap: Undo of an edit must save the bytes on disk first when they are newer
// than the last scan. A change typed a second ago must never be lost.
func TestUndoOfEditKeepsTheUnseenChange(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "v.md", []byte("---\nproject: p\n---\nfirst\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if out, isErr := tc(t, s, "update_item", map[string]any{"item": "v.md", "text": "second\n"}); isErr {
		t.Fatalf("update_item: %s", out)
	}
	// A person types in Obsidian and presses Undo before the next scan.
	if err := os.WriteFile(p, []byte("---\nproject: p\n---\nthird\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := string(readItem(t, p)); !strings.Contains(got, "first") {
		t.Fatalf("the file did not go back to the first text:\n%s", got)
	}
	ents, err := os.ReadDir(filepath.Join(base, "app", ".versions", "v.md"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range ents {
		b, _ := os.ReadFile(filepath.Join(base, "app", ".versions", "v.md", e.Name()))
		if strings.Contains(string(b), "third") {
			found = true
		}
	}
	if !found {
		t.Fatal("the text typed before Undo was overwritten without a copy")
	}
}

func TestStateCarriesPlansAndUndoText(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "shown", "title": "Shown", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "shown", "text": "do it", "items": []string{"a.md"}}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	v := s.State()
	if len(v.Plans) != 1 || v.Plans[0].Plan != "shown.md" {
		t.Fatalf("plans in state: %+v", v.Plans)
	}
	if len(v.Plans[0].Tasks) != 1 || v.Plans[0].Tasks[0].Items[0] != "a.md" {
		t.Fatalf("tasks in state: %+v", v.Plans[0].Tasks)
	}
	if v.Undo == nil || v.Undo.Label != "new task t1 in shown.md" {
		t.Fatalf("undo label = %+v", v.Undo)
	}
}
