package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tc(t *testing.T, s *Store, name string, args any) (string, bool) {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return s.CallTool(name, b)
}

func TestPlanCreateAndTasks(t *testing.T) {
	s, base := newStore(t)
	out, isErr := tc(t, s, "create_plan", map[string]any{
		"plan": "stage-3", "title": "Stage 3", "project": "p", "text": "The tests.",
	})
	if isErr {
		t.Fatalf("create_plan: %s", out)
	}
	raw, err := os.ReadFile(filepath.Join(base, "items", "stage-3.md"))
	if err != nil {
		t.Fatalf("the plan note was not written: %v", err)
	}
	if !strings.Contains(string(raw), "kind: plan") {
		t.Errorf("the plan note has no kind=plan header:\n%s", raw)
	}
	for _, txt := range []string{"First step", "Second step", "Third step"} {
		if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "stage-3", "text": txt}); isErr {
			t.Fatalf("add_task: %s", out)
		}
	}
	v, err := s.getPlanLocked("stage-3")
	if err != nil {
		t.Fatal(err)
	}
	if v.Total != 3 || v.Done != 0 {
		t.Fatalf("plan is %d tasks, %d done, want 3 and 0", v.Total, v.Done)
	}
	if out, isErr := tc(t, s, "start_task", map[string]any{"plan": "stage-3", "task": "1"}); isErr {
		t.Fatalf("start_task: %s", out)
	}
	v, _ = s.getPlanLocked("stage-3")
	if v.Tasks[0].State != "doing" {
		t.Errorf("task 1 is %q, want doing", v.Tasks[0].State)
	}
	if out, isErr := tc(t, s, "check_task", map[string]any{"plan": "stage-3", "task": "1"}); isErr {
		t.Fatalf("check_task: %s", out)
	}
	v, _ = s.getPlanLocked("stage-3")
	if v.Done != 1 || v.Tasks[0].State != "done" {
		t.Errorf("after check: %d done, task 1 is %q", v.Done, v.Tasks[0].State)
	}
	if out, isErr := tc(t, s, "check_task", map[string]any{"plan": "stage-3", "task": "1", "done": false}); isErr {
		t.Fatalf("check_task false: %s", out)
	}
	v, _ = s.getPlanLocked("stage-3")
	if v.Done != 0 || v.Tasks[0].State != "todo" {
		t.Errorf("opening a task again did not work: %d done, %q", v.Done, v.Tasks[0].State)
	}
}

func TestTaskMatchByNumberIDAndText(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "match", "title": "Match", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	for _, txt := range []string{"Write the spec", "Check the pack log"} {
		if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "match", "text": txt}); isErr {
			t.Fatalf("add_task: %s", out)
		}
	}
	if out, isErr := tc(t, s, "start_task", map[string]any{"plan": "match", "task": "1"}); isErr {
		t.Fatalf("by number: %s", out)
	}
	if out, isErr := tc(t, s, "start_task", map[string]any{"plan": "match", "task": "t2"}); isErr {
		t.Fatalf("by id: %s", out)
	}
	if out, isErr := tc(t, s, "start_task", map[string]any{"plan": "match", "task": "pack"}); isErr {
		t.Fatalf("by words: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "match", "text": "Check the pack size"}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	out, isErr := tc(t, s, "start_task", map[string]any{"plan": "match", "task": "check"})
	if !isErr {
		t.Fatalf("two tasks match 'check' and the call must say so, got: %s", out)
	}
	if !strings.Contains(out, "matches") {
		t.Errorf("the error does not list the matches: %s", out)
	}
}

func TestUpdateItemKeepsHeaderAndUndoIsExact(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "note.md", []byte("---\nproject: p\nkind: note\n---\nold body\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(p)
	out, isErr := tc(t, s, "update_item", map[string]any{
		"item": "note.md", "text": "new body", "mode": "replace", "reason": "test",
	})
	if isErr {
		t.Fatalf("update_item: %s", out)
	}
	after, _ := os.ReadFile(p)
	if !strings.Contains(string(after), "project: p") || !strings.Contains(string(after), "kind: note") {
		t.Errorf("the header changed:\n%s", after)
	}
	if !strings.Contains(string(after), "new body") || strings.Contains(string(after), "old body") {
		t.Errorf("the body was not replaced:\n%s", after)
	}
	ents, err := os.ReadDir(filepath.Join(base, "app", ".versions", "note.md"))
	if err != nil || len(ents) == 0 {
		t.Fatalf("no copy of the old file: %v", err)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	restored, _ := os.ReadFile(p)
	if !bytes.Equal(restored, before) {
		t.Errorf("undo did not restore the file byte for byte:\n got %q\nwant %q", restored, before)
	}
}

func TestUpdateItemAppend(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "add.md", []byte("---\nproject: p\n---\nfirst line\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if out, isErr := tc(t, s, "update_item", map[string]any{
		"item": "add.md", "text": "second line", "mode": "append",
	}); isErr {
		t.Fatalf("append: %s", out)
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "first line\n\nsecond line") {
		t.Errorf("append lost the old text or glued the new one:\n%s", raw)
	}
}

func TestUpdateItemRefusesBinary(t *testing.T) {
	s, base := newStore(t)
	writeItem(t, base, "img.png", []byte{0x89, 'P', 'N', 'G', 0x00, 0x01})
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	out, isErr := tc(t, s, "update_item", map[string]any{"item": "img.png", "text": "text"})
	if !isErr || !strings.Contains(out, "cannot be edited") {
		t.Fatalf("a binary file must be refused, got: %s", out)
	}
}

func TestAgentSession(t *testing.T) {
	s, base := newStore(t)
	steps := []struct {
		tool string
		args map[string]any
	}{
		{"create_plan", map[string]any{"plan": "session", "title": "Session", "project": "p", "text": "One run."}},
		{"add_task", map[string]any{"plan": "session", "text": "Write the note"}},
		{"add_task", map[string]any{"plan": "session", "text": "Edit it"}},
		{"start_task", map[string]any{"plan": "session", "task": "1"}},
		{"file_item", map[string]any{"title": "Session note", "text": "start", "labels": map[string]string{"project": "p", "kind": "note"}}},
		{"label_item", map[string]any{"item": "session-note.md", "mode": "add", "labels": map[string]string{"area": "ui"}}},
		{"update_item", map[string]any{"item": "session-note.md", "text": "changed", "mode": "replace", "reason": "the test"}},
		{"check_task", map[string]any{"plan": "session", "task": "1"}},
	}
	for _, st := range steps {
		if out, isErr := tc(t, s, st.tool, st.args); isErr {
			t.Fatalf("%s: %s", st.tool, out)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(base, "items", "session-note.md"))
	if !strings.Contains(string(raw), "area: ui") || !strings.Contains(string(raw), "changed") {
		t.Errorf("the note is not in its last state:\n%s", raw)
	}
	log, _ := os.ReadFile(filepath.Join(base, "app", "log.jsonl"))
	for _, want := range []string{"plan-create", "task-add", "task-start", "file", "label", "edit", "task-done"} {
		if !strings.Contains(string(log), `"action":"`+want+`"`) {
			t.Errorf("the log has no %s entry", want)
		}
	}
	// The check is the newest change, so the first Undo reopens the task.
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo the check: %v", err)
	}
	if v, err := s.getPlanLocked("session"); err != nil || v.Tasks[0].State != "doing" {
		t.Fatalf("the check did not come back: %v %+v", err, v.Tasks)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo the edit: %v", err)
	}
	raw, _ = os.ReadFile(filepath.Join(base, "items", "session-note.md"))
	if !strings.Contains(string(raw), "start") || strings.Contains(string(raw), "changed") {
		t.Errorf("undo did not put the first body back:\n%s", raw)
	}
}

func TestPackTakesTheTaskItems(t *testing.T) {
	s, base := newStore(t)
	writeItem(t, base, "alpha.md", []byte("---\nproject: p\n---\nAlpha text\n"))
	writeItem(t, base, "beta.md", []byte("---\nkind: doc\n---\nBeta text\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "p1", "title": "P1", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{
		"plan": "p1", "text": "Read alpha", "items": []string{"alpha.md", "gone.md"},
	}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	if out, isErr := tc(t, s, "start_task", map[string]any{"plan": "p1", "task": "1"}); isErr {
		t.Fatalf("start_task: %s", out)
	}
	p, err := s.buildPackLocked(PackRequest{Plan: "p1", Task: "1", Need: "do it", Cap: 4000}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if p.Layer1 != 1 {
		t.Errorf("layer 1 = %d, want 1: alpha is declared by the task", p.Layer1)
	}
	if !strings.Contains(p.Text, "TASK t1 Read alpha") || !strings.Contains(p.Text, "declared by t1") {
		t.Errorf("the pack does not say the task asked for alpha:\n%s", p.Text)
	}
	if !strings.Contains(p.Text, "gone.md (not in the folder)") {
		t.Errorf("a declared item that is gone must be named:\n%s", p.Text)
	}
	if strings.Contains(p.Text, "Beta text") {
		t.Errorf("an unrelated item sent its text")
	}
	// The task being worked on is used when the call names no task.
	p2, err := s.buildPackLocked(PackRequest{Plan: "p1", Need: "do it"}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p2.Text, "TASK t1 Read alpha") {
		t.Errorf("the pack did not use the task that is doing")
	}
}

func TestRemoveTaskAndNewIDs(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "r1", "title": "R1", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	for _, txt := range []string{"one", "two", "three"} {
		if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "r1", "text": txt}); isErr {
			t.Fatalf("add_task: %s", out)
		}
	}
	if out, isErr := tc(t, s, "remove_task", map[string]any{"plan": "r1", "task": "2"}); isErr {
		t.Fatalf("remove_task: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "r1", "text": "four"}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	v, err := s.getPlanLocked("r1")
	if err != nil {
		t.Fatal(err)
	}
	if v.Total != 3 {
		t.Fatalf("plan has %d tasks after remove and add, want 3", v.Total)
	}
	ids := []string{v.Tasks[0].ID, v.Tasks[1].ID, v.Tasks[2].ID}
	if ids[0] != "t1" || ids[1] != "t3" || ids[2] != "t4" {
		t.Errorf("ids are %v, want t1 t3 t4: an id must never repeat", ids)
	}
}

func TestUpdateItemRefusesEmptyText(t *testing.T) {
	s, base := newStore(t)
	writeItem(t, base, "keep.md", []byte("---\nproject: p\n---\ntext\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	out, isErr := tc(t, s, "update_item", map[string]any{"item": "keep.md", "text": "  "})
	if !isErr || !strings.Contains(out, "empty") {
		t.Fatalf("an empty body must be refused, got: %s", out)
	}
	raw, _ := os.ReadFile(filepath.Join(base, "items", "keep.md"))
	if !strings.Contains(string(raw), "text") {
		t.Errorf("the note was emptied:\n%s", raw)
	}
}

func TestDeleteDropsThePlan(t *testing.T) {
	s, _ := newStore(t)
	if out, isErr := tc(t, s, "create_plan", map[string]any{"plan": "gone", "title": "Gone", "project": "p"}); isErr {
		t.Fatalf("create_plan: %s", out)
	}
	if out, isErr := tc(t, s, "add_task", map[string]any{"plan": "gone", "text": "a task"}); isErr {
		t.Fatalf("add_task: %s", out)
	}
	if _, err := s.Delete("gone.md"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n := len(s.listPlansLocked()); n != 0 {
		t.Errorf("%d plans left after the note was deleted, want 0", n)
	}
	if _, err := s.getPlanLocked("gone"); err == nil {
		t.Errorf("a deleted plan still answers get_plan")
	}
}

func TestPlanSurvivesRestart(t *testing.T) {
	s, base := newStore(t)
	for _, call := range []struct {
		tool string
		args map[string]any
	}{
		{"create_plan", map[string]any{"plan": "keep", "title": "Keep", "project": "p"}},
		{"add_task", map[string]any{"plan": "keep", "text": "one"}},
		{"add_task", map[string]any{"plan": "keep", "text": "two"}},
		{"check_task", map[string]any{"plan": "keep", "task": "1"}},
	} {
		if out, isErr := tc(t, s, call.tool, call.args); isErr {
			t.Fatalf("%s: %s", call.tool, out)
		}
	}
	s2, err := Open(base, "")
	if err != nil {
		t.Fatal(err)
	}
	v, err := s2.getPlanLocked("keep")
	if err != nil {
		t.Fatal(err)
	}
	if v.Total != 2 || v.Done != 1 {
		t.Fatalf("after a restart the plan is %d tasks, %d done, want 2 and 1", v.Total, v.Done)
	}
}
