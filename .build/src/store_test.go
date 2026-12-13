package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	base := t.TempDir()
	s, err := Open(base, "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.AddList("project", "p"); err != nil {
		t.Fatalf("add project: %v", err)
	}
	return s, base
}

func writeItem(t *testing.T, base, name string, body []byte) string {
	t.Helper()
	p := filepath.Join(base, "items", name)
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return p
}

func readItem(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return b
}

// The trap: the body must come back byte for byte, and undo must restore it exactly.
func TestLabelAndUndoKeepBodyExactly(t *testing.T) {
	s, base := newStore(t)
	original := []byte("# Title\r\n\r\nline two\r\n")
	p := writeItem(t, base, "a.md", original)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	it := s.idx.Items["a.md"]
	if it == nil {
		t.Fatal("item not found")
	}
	if it.Line != "Title" {
		t.Fatalf("one line = %q, want Title", it.Line)
	}

	err := s.SaveLabels("a.md", Labels{Project: "p", Kind: "note", Area: "ui", Stage: "draft"})
	if err != nil {
		t.Fatalf("SaveLabels: %v", err)
	}
	got := readItem(t, p)
	want := "---\r\nproject: p\r\nkind: note\r\narea: ui\r\nstage: draft\r\nfrom: me\r\n---\r\n"
	if !bytes.HasPrefix(got, []byte(want)) {
		t.Fatalf("header is wrong.\n got: %q\nwant prefix: %q", got, want)
	}
	if !bytes.HasSuffix(got, original) {
		t.Fatalf("body changed.\n got: %q", got)
	}

	// A version must exist before the write.
	entries, err := os.ReadDir(filepath.Join(base, "app", ".versions", "a.md"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("want 1 version, got %v (%v)", len(entries), err)
	}

	if _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	back := readItem(t, p)
	if !bytes.Equal(back, original) {
		t.Fatalf("undo did not restore the original.\n got: %q\nwant: %q", back, original)
	}
}

func TestUnknownFieldsAndOrderAreKept(t *testing.T) {
	s, base := newStore(t)
	original := []byte("---\ntags: [x, y]\nproject: old\ncustom: keep me\n---\ntext\n")
	p := writeItem(t, base, "b.md", original)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("b.md", Labels{Project: "p"}); err != nil {
		t.Fatal(err)
	}
	got := string(readItem(t, p))
	for _, want := range []string{"tags: [x, y]", "project: p", "custom: keep me", "from: me", "\ntext\n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "project: old") {
		t.Fatalf("old project value stayed:\n%s", got)
	}
}

// A horizontal rule later in a document is not a header.
func TestRuleInBodyIsNotAHeader(t *testing.T) {
	s, base := newStore(t)
	original := []byte("# Doc\n\n---\n\nmore\n")
	p := writeItem(t, base, "c.md", original)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if s.idx.Items["c.md"].Header {
		t.Fatal("the app thought a rule in the body was a header")
	}
	if err := s.SaveLabels("c.md", Labels{Project: "p", Kind: "doc"}); err != nil {
		t.Fatal(err)
	}
	got := readItem(t, p)
	if !strings.HasPrefix(string(got), "---\nproject: p\n") {
		t.Fatalf("no header added:\n%s", got)
	}
	if !bytes.HasSuffix(got, original) {
		t.Fatalf("body changed:\n%q", got)
	}
}

func TestLabelMustBeOnTheList(t *testing.T) {
	s, base := newStore(t)
	writeItem(t, base, "d.md", []byte("x\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("d.md", Labels{Project: "typo"}); err == nil {
		t.Fatal("accepted a project that is not on the list")
	}
	if err := s.AddList("project", "second-brain"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("d.md", Labels{Project: "second-brain"}); err != nil {
		t.Fatalf("after adding the value: %v", err)
	}
}

func TestChangeOnDiskIsNotOverwritten(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "e.md", []byte("first\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	// Someone edits the file in Obsidian after the scan.
	if err := os.WriteFile(p, []byte("second\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("e.md", Labels{Kind: "note"}); err == nil {
		t.Fatal("the app wrote over a file that changed on disk")
	}
	if got := string(readItem(t, p)); got != "second\n" {
		t.Fatalf("the file was damaged: %q", got)
	}
}

func TestBinaryFileIsCountedAndNotRead(t *testing.T) {
	s, base := newStore(t)
	writeItem(t, base, "img.png", []byte{0x89, 'P', 'N', 'G', 0, 0, 1, 2})
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	it := s.idx.Items["img.png"]
	if it == nil {
		t.Fatal("binary file was not counted")
	}
	if it.Text || it.Writable {
		t.Fatal("binary file should not be read or written")
	}
	if it.Note == "" {
		t.Fatal("no reason given for an unread file")
	}
	if err := s.SaveLabels("img.png", Labels{Kind: "asset"}); err != nil {
		t.Fatalf("labels for a binary file must stay in the index: %v", err)
	}
	if got := s.idx.Items["img.png"].Labels.Kind; got != "asset" {
		t.Fatalf("kind = %q", got)
	}
}

func TestBlockListLinksRoundTrip(t *testing.T) {
	s, base := newStore(t)
	original := []byte("---\nproject: p\nlink:\n  - a.md\n  - b.md\n---\ntext\n")
	p := writeItem(t, base, "h.md", original)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if got := s.idx.Items["h.md"].Labels.Links; len(got) != 2 {
		t.Fatalf("read links = %v", got)
	}

	if err := s.SaveLabels("h.md", Labels{Project: "p", Kind: "note", Links: []string{"a.md", "b.md"}}); err != nil {
		t.Fatal(err)
	}
	got := string(readItem(t, p))
	if !strings.Contains(got, "link:\n  - a.md\n  - b.md\n") {
		t.Fatalf("block list was not kept:\n%s", got)
	}
	if n := strings.Count(got, "  - "); n != 2 {
		t.Fatalf("want 2 list items, got %d:\n%s", n, got)
	}

	// A comma inside a name must stay one value.
	if err := s.SaveLabels("h.md", Labels{Project: "p", Links: []string{"a, b.md"}}); err != nil {
		t.Fatal(err)
	}
	got = string(readItem(t, p))
	if !strings.Contains(got, "  - \"a, b.md\"") {
		t.Fatalf("a name with a comma was not quoted:\n%s", got)
	}
	if n := strings.Count(got, "  - "); n != 1 {
		t.Fatalf("want 1 list item, got %d:\n%s", n, got)
	}

	// Clearing the links must remove the key and every list item under it.
	if err := s.SaveLabels("h.md", Labels{Project: "p"}); err != nil {
		t.Fatal(err)
	}
	got = string(readItem(t, p))
	if strings.Contains(got, "link:") || strings.Contains(got, "  - ") {
		t.Fatalf("orphan link lines were left behind:\n%s", got)
	}
}

func TestUndoAfterForget(t *testing.T) {
	s, base := newStore(t)
	pa := writeItem(t, base, "a1.md", []byte("a\n"))
	pb := writeItem(t, base, "b1.md", []byte("b\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("a1.md", Labels{Kind: "note"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("b1.md", Labels{Kind: "note"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pb); err != nil {
		t.Fatal(err)
	}
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget("b1.md"); err != nil {
		t.Fatal(err)
	}
	if len(s.undo) != 1 {
		t.Fatalf("undo steps = %d, want 1", len(s.undo))
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if got := string(readItem(t, pa)); got != "a\n" {
		t.Fatalf("a1.md = %q", got)
	}
}

func TestDeleteKeepsCopyAndUndoRestores(t *testing.T) {
	s, base := newStore(t)
	original := []byte("---\nproject: p\n---\nkeep me\n")
	p := writeItem(t, base, "del.md", original)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("del.md"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("the file is still on disk")
	}
	if s.idx.Items["del.md"] != nil {
		t.Fatal("the index still has the item")
	}
	entries, err := os.ReadDir(filepath.Join(base, "app", ".versions", "del.md"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("no copy kept before the delete: %v", err)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("undo did not restore the file: %v", err)
	}
	if got := readItem(t, p); !bytes.Equal(got, original) {
		t.Fatalf("restored bytes = %q", got)
	}
	if s.idx.Items["del.md"] == nil {
		t.Fatal("the item did not come back into the index")
	}
}

func TestUndoDropsBlockedDeleteStep(t *testing.T) {
	s, base := newStore(t)
	pa := writeItem(t, base, "u1.md", []byte("a\n"))
	pb := writeItem(t, base, "u2.md", []byte("b\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("u1.md", Labels{Kind: "note"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("u2.md"); err != nil {
		t.Fatal(err)
	}
	// A new file takes the old name, so the delete can no longer be undone.
	if err := os.WriteFile(pb, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if len(s.undo) != 2 {
		t.Fatalf("steps = %d, want 2", len(s.undo))
	}
	// One press must undo one change. A blocked step stops the press, and the
	// older label change stays where it is.
	if _, err := s.Undo(); err == nil {
		t.Fatal("a blocked step must not undo an older change on the same press")
	}
	if got := string(readItem(t, pa)); !strings.Contains(got, "kind: note") {
		t.Fatalf("the older label change was undone: %q", got)
	}
	if len(s.undo) != 1 {
		t.Fatalf("steps left = %d, want 1", len(s.undo))
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("the next press must undo the label: %v", err)
	}
	if got := string(readItem(t, pa)); got != "a\n" {
		t.Fatalf("u1.md = %q", got)
	}
	if _, err := s.Undo(); err == nil {
		t.Fatal("undo should be empty now")
	}
}

func TestDeleteRefusesMissing(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "gone.md", []byte("x\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("gone.md"); err == nil {
		t.Fatal("Delete accepted a file that is already gone")
	}
}

func TestPlanKindIsAddedToAnOlderIndex(t *testing.T) {
	s, _ := newStore(t)
	s.idx.Lists.Kind = []string{"note", "spec", "design"}
	if !s.ensureLists() {
		t.Fatal("no change reported")
	}
	at := -1
	for i, k := range s.idx.Lists.Kind {
		if k == "plan" {
			at = i
		}
	}
	if at != 2 {
		t.Fatalf("plan at %d, want 2 in %v", at, s.idx.Lists.Kind)
	}
	if s.ensureLists() {
		t.Fatal("plan was added twice")
	}
}

func TestForgetOnlyWhenMissing(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "g.md", []byte("x\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget("g.md"); err == nil {
		t.Fatal("forgot a file that is still on disk")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if !s.idx.Items["g.md"].Missing {
		t.Fatal("a deleted file was not marked missing")
	}
	if err := s.Forget("g.md"); err != nil {
		t.Fatalf("Forget: %v", err)
	}
	if s.idx.Items["g.md"] != nil {
		t.Fatal("the item is still in the index")
	}
}

// F8: every saved copy can be listed and put back, and the copy it replaces is
// kept first.
func TestVersionsAndRestore(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "r.md", []byte("---\nproject: p\n---\nfirst\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if out, isErr := tc(t, s, "update_item", map[string]any{"item": "r.md", "text": "second\n"}); isErr {
		t.Fatalf("update_item: %s", out)
	}
	vs, err := s.Versions("r.md")
	if err != nil || len(vs) == 0 {
		t.Fatalf("versions: %v (%d)", err, len(vs))
	}
	if vs[0].Kind != "edit" || vs[0].At == "" || vs[0].File == "" {
		t.Fatalf("newest copy = %+v", vs[0])
	}
	before := len(vs)
	if _, err := s.Restore("r.md", vs[0].File); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := string(readItem(t, p)); !strings.Contains(got, "first") {
		t.Fatalf("the old text did not come back:\n%s", got)
	}
	vs2, _ := s.Versions("r.md")
	if len(vs2) != before+1 {
		t.Fatalf("%d copies after restore, want %d: the replaced text must be saved", len(vs2), before+1)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo of a restore: %v", err)
	}
	if got := string(readItem(t, p)); !strings.Contains(got, "second") {
		t.Fatalf("undo did not put the replaced text back:\n%s", got)
	}
	if _, err := s.Restore("r.md", "../index.json"); err == nil {
		t.Fatal("a path must be refused")
	}
}

// A restore of a file that went missing must itself be undoable: the way back
// is to remove the file again.
func TestRestoreAMissingItemCanBeUndone(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "m.md", []byte("---\nproject: p\n---\nbody\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("m.md", Labels{Project: "p", Kind: "note"}); err != nil {
		t.Fatalf("SaveLabels: %v", err)
	}
	vs, err := s.Versions("m.md")
	if err != nil || len(vs) == 0 {
		t.Fatalf("versions: %v (%d)", err, len(vs))
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if !s.idx.Items["m.md"].Missing {
		t.Fatal("the item is not marked missing")
	}
	if _, err := s.Restore("m.md", vs[0].File); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if it := s.idx.Items["m.md"]; it == nil || it.Missing {
		t.Fatalf("restore did not bring the item back: %+v", it)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo of a restore of a missing file: %v", err)
	}
	if s.idx.Items["m.md"] != nil {
		t.Fatal("undo did not remove the restored file again")
	}
}

func TestRestoreBringsLabelsBack(t *testing.T) {
	s, base := newStore(t)
	p := writeItem(t, base, "l.md", []byte("---\nproject: p\nkind: note\n---\ntext\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("l.md", Labels{Project: "p", Kind: "note", Stage: "built"}); err != nil {
		t.Fatalf("SaveLabels: %v", err)
	}
	vs, err := s.Versions("l.md")
	if err != nil || len(vs) != 1 {
		t.Fatalf("versions = %v (%v), want 1", vs, err)
	}
	if _, err := s.Restore("l.md", vs[0].File); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := s.idx.Items["l.md"].Labels.Stage; got != "" {
		t.Fatalf("stage = %q, want the old copy's empty stage", got)
	}
	if raw := string(readItem(t, p)); strings.Contains(raw, "stage: built") {
		t.Fatalf("the header still has the newer stage:\n%s", raw)
	}
}

func TestUndoSurvivesRestart(t *testing.T) {
	s, base := newStore(t)
	original := []byte("hello\n")
	p := writeItem(t, base, "f.md", original)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("f.md", Labels{Kind: "note"}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(base, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.undo) != 1 {
		t.Fatalf("undo stack after restart = %d, want 1", len(s2.undo))
	}
	if _, err := s2.Undo(); err != nil {
		t.Fatalf("undo after restart: %v", err)
	}
	if got := readItem(t, p); !bytes.Equal(got, original) {
		t.Fatalf("file after undo = %q", got)
	}
}
