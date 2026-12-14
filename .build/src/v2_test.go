package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDropCopiesAndUndoRemoves(t *testing.T) {
	s, base := newStore(t)
	one, err := s.CreateItem("a.txt", []byte("one\n"))
	if err != nil || one != "a.txt" {
		t.Fatalf("first drop: %q %v", one, err)
	}
	two, err := s.CreateItem("a.txt", []byte("two\n"))
	if err != nil || two != "a-2.txt" {
		t.Fatalf("second drop must not overwrite: %q %v", two, err)
	}
	if b, err := os.ReadFile(filepath.Join(base, "items", "a.txt")); err != nil || string(b) != "one\n" {
		t.Fatalf("the first file changed: %q %v", b, err)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo the drop: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "items", "a-2.txt")); !os.IsNotExist(err) {
		t.Fatalf("undo must remove the dropped copy")
	}
	if _, err := os.Stat(filepath.Join(base, "items", "a.txt")); err != nil {
		t.Fatalf("undo removed the wrong file: %v", err)
	}
}

func TestPageEditKeepsHeaderAndUndo(t *testing.T) {
	s, base := newStore(t)
	if _, err := s.CreateItem("x.md", []byte("old body\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("x.md", Labels{Kind: "note"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateText("x.md", "new body", ""); err != nil {
		t.Fatalf("page edit: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(base, "items", "x.md"))
	if !strings.Contains(string(raw), "kind: note") || !strings.Contains(string(raw), "new body") {
		t.Fatalf("the header or the new body is missing:\n%s", raw)
	}
	if strings.Contains(string(raw), "old body") {
		t.Fatalf("the old body is still there:\n%s", raw)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo the edit: %v", err)
	}
	raw, _ = os.ReadFile(filepath.Join(base, "items", "x.md"))
	if !strings.Contains(string(raw), "old body") {
		t.Fatalf("undo did not put the old body back:\n%s", raw)
	}
}

func TestSearchFindsNameLabelAndBody(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.CreateItem("banana-notes.md", []byte("the body is quiet\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("banana-notes.md", Labels{Kind: "note", Area: "ui"}); err != nil {
		t.Fatal(err)
	}
	hits := s.Search("banana", 50)
	if len(hits) != 1 || hits[0].Name != "banana-notes.md" {
		t.Fatalf("name search: %+v", hits)
	}
	hits = s.Search("ui", 50)
	if len(hits) != 1 {
		t.Fatalf("label search: %+v", hits)
	}
	hits = s.Search("quiet", 50)
	if len(hits) != 1 || hits[0].Snippet == "" {
		t.Fatalf("body search: %+v", hits)
	}
	if len(s.Search("nothing-here", 50)) != 0 {
		t.Fatal("a missing word must not match")
	}
}

func TestDismissPlanAndUndo(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "p", "title": "P"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "p", "text": "step"}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	if out, isErr := tc(t, s, "check_task", map[string]any{"plan": "p", "task": "1"}); isErr {
		t.Fatalf("check_task: %s", out)
	}
	if err := s.DismissPlan("p", true); err != nil {
		t.Fatalf("dismiss: %v", err)
	}
	st := s.State()
	if len(st.Plans) != 1 || !st.Plans[0].Dismissed {
		t.Fatalf("the plan is not hidden: %+v", st.Plans)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo the dismiss: %v", err)
	}
	st = s.State()
	if len(st.Plans) != 1 || st.Plans[0].Dismissed {
		t.Fatalf("undo did not show the plan again: %+v", st.Plans)
	}
	if _, err := os.Stat(filepath.Join(s.root, "items", "p.md")); err != nil {
		t.Fatalf("hiding must not remove the note: %v", err)
	}
}

func TestDropRefusesOver8MB(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.CreateItem("big.txt", make([]byte, maxReadBytes+1)); err == nil {
		t.Fatal("a file over 8 MB must be refused")
	}
	if _, err := s.CreateItem("exact.txt", make([]byte, maxReadBytes)); err != nil {
		t.Fatalf("a file at the 8 MB limit must be accepted: %v", err)
	}
}

func TestPackHasIDAndFeedback(t *testing.T) {
	s, _ := newStore(t)
	if err := s.AddList("project", "kitchen"); err != nil {
		t.Fatal(err)
	}
	if out, isErr := tc(t, s, "file_item", map[string]any{
		"title": "Banana", "text": "the fruit\n", "labels": map[string]any{"project": "kitchen", "kind": "note", "stage": "draft"},
	}); isErr {
		t.Fatalf("file_item: %s", out)
	}
	out, isErr := tc(t, s, "ask_for_pack", map[string]any{"project": "kitchen", "need": "banana"})
	if isErr {
		t.Fatalf("ask_for_pack: %s", out)
	}
	id := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "pack: p-") {
			id = strings.TrimSpace(strings.TrimPrefix(line, "pack:"))
			break
		}
	}
	if id == "" {
		t.Fatalf("the pack has no id:\n%s", out)
	}
	if out, isErr := tc(t, s, "pack_feedback", map[string]any{"pack": id, "enough": false, "missing": []string{"banana.md"}, "note": "one short line"}); isErr {
		t.Fatalf("pack_feedback: %s", out)
	}
	st := s.State()
	if len(st.Packs) == 0 || st.Packs[0].ID != id || st.Packs[0].Feedback != "not enough" {
		t.Fatalf("the feedback is not in the pack view: %+v", st.Packs)
	}
	if st.PackStats.NotEnough != 1 {
		t.Fatalf("the summary is wrong: %+v", st.PackStats)
	}
	if out, isErr := tc(t, s, "pack_feedback", map[string]any{"pack": "p-nope", "enough": true}); !isErr {
		t.Fatalf("an unknown pack must be refused: %s", out)
	}
}

func TestSettingsSavedAndHealth(t *testing.T) {
	s, base := newStore(t)
	b := true
	if err := s.SetConfig(2000, &b, "dark"); err != nil {
		t.Fatalf("set config: %v", err)
	}
	cfg, err := loadConfig(filepath.Join(base, "app", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Cap != 2000 || !cfg.HideDone || cfg.Theme != "dark" {
		t.Fatalf("config did not save: %+v", cfg)
	}
	if err := s.SetConfig(5, nil, ""); err == nil {
		t.Fatal("a cap below 100 must be refused")
	}
	rows := s.Health()
	if len(rows) == 0 {
		t.Fatal("health is empty")
	}
	found := false
	for _, r := range rows {
		if r.Name == "index.json" && r.State == "ok" {
			found = true
		}
	}
	if !found {
		t.Fatalf("health has no index row: %+v", rows)
	}
}

func TestBackupZipHasItemsAndApp(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.CreateItem("note.md", []byte("body\n")); err != nil {
		t.Fatal(err)
	}
	path, err := s.Backup()
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("the zip does not open: %v", err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"items/note.md", "app/index.json", "app/config.json"} {
		if !names[want] {
			t.Fatalf("the zip has no %s: %v", want, names)
		}
	}
}

func TestUserPlanCreateAndRemoveKeepsNote(t *testing.T) {
	s, base := newStore(t)
	name, err := s.CreatePlan("User Plan", "")
	if err != nil || name != "user-plan.md" {
		t.Fatalf("create plan: %q %v", name, err)
	}
	st := s.State()
	if len(st.Plans) != 1 || st.Plans[0].Plan != name {
		t.Fatalf("the plan is not in state: %+v", st.Plans)
	}
	p := filepath.Join(base, "items", name)
	raw := readItem(t, p)
	if !strings.Contains(string(raw), "kind: plan") {
		t.Fatalf("the new plan note is not kind=plan:\n%s", raw)
	}
	if err := s.RemovePlan(name); err != nil {
		t.Fatalf("remove plan: %v", err)
	}
	raw = readItem(t, p)
	if !strings.Contains(string(raw), "kind: note") || strings.Contains(string(raw), "kind: plan") {
		t.Fatalf("remove must turn the note into a note:\n%s", raw)
	}
	if len(s.State().Plans) != 0 {
		t.Fatalf("the plan record is still there: %+v", s.State().Plans)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo the removal: %v", err)
	}
	raw = readItem(t, p)
	if !strings.Contains(string(raw), "kind: plan") {
		t.Fatalf("undo did not restore the plan label:\n%s", raw)
	}
	if len(s.State().Plans) != 1 {
		t.Fatalf("undo did not restore the plan: %+v", s.State().Plans)
	}
}

func TestAgentPlanRemoveAndLabelValue(t *testing.T) {
	s, base := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "agent-plan", "title": "Agent plan"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	if out, isErr := tc(t, s, "add_label_value", map[string]any{"list": "kind", "value": "bug"}); isErr {
		t.Fatalf("add_label_value: %s", out)
	}
	if _, err := s.CreateItem("x.md", []byte("body\n")); err != nil {
		t.Fatal(err)
	}
	if out, isErr := tc(t, s, "label_item", map[string]any{"item": "x.md", "labels": map[string]any{"kind": "bug"}}); isErr {
		t.Fatalf("label_item with the new value: %s", out)
	}
	if it := s.idx.Items["x.md"]; it == nil || it.Labels.Kind != "bug" {
		t.Fatalf("the new kind was not applied: %+v", it)
	}
	if out, isErr := tc(t, s, "remove_plan", map[string]any{"plan": "agent-plan"}); isErr {
		t.Fatalf("remove_plan: %s", out)
	}
	raw := readItem(t, filepath.Join(base, "items", "agent-plan.md"))
	if !strings.Contains(string(raw), "kind: note") {
		t.Fatalf("the note was not relabelled:\n%s", raw)
	}
	if len(s.State().Plans) != 0 {
		t.Fatalf("the plan is still in state: %+v", s.State().Plans)
	}
}

func TestCreateNoteAndStateAgentAge(t *testing.T) {
	s, _ := newStore(t)
	name, err := s.CreateNote("A New Note", "first line")
	if err != nil || name != "a-new-note.md" {
		t.Fatalf("create note: %q %v", name, err)
	}
	st := s.State()
	if len(st.Recent) == 0 {
		t.Fatal("the state has no recent changes")
	}
	if st.Packs == nil {
		t.Fatal("the state must carry an empty packs list, not null")
	}
}
