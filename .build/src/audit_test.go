package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The request boundary: a page on another site, or a rebinding name, must not
// reach the write doors. A local tool with no Origin still works.
func TestLocalOnlyGuard(t *testing.T) {
	ok := localOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	cases := []struct {
		name   string
		method string
		host   string
		origin string
		fetch  string
		want   int
	}{
		{"local name", "GET", "127.0.0.1:7777", "", "", http.StatusOK},
		{"localhost name", "GET", "localhost:7777", "", "", http.StatusOK},
		{"ipv6 name", "GET", "[::1]:7777", "", "", http.StatusOK},
		{"other host", "GET", "rebind.evil.example:7777", "", "", http.StatusForbidden},
		{"cross-site fetch", "GET", "127.0.0.1:7777", "", "cross-site", http.StatusForbidden},
		{"same origin write", "POST", "127.0.0.1:7777", "http://127.0.0.1:7777", "", http.StatusOK},
		{"other origin write", "POST", "127.0.0.1:7777", "http://evil.example", "", http.StatusForbidden},
		{"no origin write", "POST", "127.0.0.1:7777", "", "", http.StatusOK},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, "http://127.0.0.1:7777/", nil)
		req.Host = c.host
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if c.fetch != "" {
			req.Header.Set("Sec-Fetch-Site", c.fetch)
		}
		rec := httptest.NewRecorder()
		ok.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: status %d, want %d", c.name, rec.Code, c.want)
		}
	}
}

// A link or label with a line break could write a second header into the file.
func TestLabelControlCharactersRefused(t *testing.T) {
	s, base := newStore(t)
	writeItem(t, base, "note.md", []byte("---\nproject: p\nkind: note\n---\nbody\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{
		"item": "note.md", "mode": "add",
		"labels": map[string]any{"link": []string{"x\n---\nproject: evil"}},
	})
	if out, isErr := s.CallTool("label_item", args); !isErr {
		t.Fatalf("a link with a line break must be refused, got: %s", out)
	}
	args, _ = json.Marshal(map[string]any{
		"item": "note.md", "mode": "add",
		"labels": map[string]any{"kind": "note\n---\nproject: evil"},
	})
	if out, isErr := s.CallTool("label_item", args); !isErr {
		t.Fatalf("a value with a line break must be refused, got: %s", out)
	}
	if out, isErr := s.CallTool("add_label_value", json.RawMessage(`{"list":"project","value":"a\u000bb"}`)); !isErr {
		t.Fatalf("a list value with a control character must be refused, got: %s", out)
	}
	raw, err := os.ReadFile(filepath.Join(base, "items", "note.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "project: evil") {
		t.Fatalf("a second header was written:\n%s", raw)
	}
	if !strings.Contains(string(raw), "project: p") {
		t.Fatalf("the original header was lost:\n%s", raw)
	}
}

// Labels for a binary file, or a file over 8 MB, live only in index.json. A
// later scan with a changed byte must not wipe them.
func TestRescanKeepsLabelsOnUnreadFiles(t *testing.T) {
	s, base := newStore(t)
	bin := writeItem(t, base, "blob.bin", []byte{0, 1, 2, 3})
	if err := os.WriteFile(bin, []byte{0, 1, 2, 4}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("blob.bin", Labels{Project: "p", Kind: "asset"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte{0, 1, 2, 5}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if got := s.idx.Items["blob.bin"].Labels.Project; got != "p" {
		t.Fatalf("binary labels after a rescan = %q, want p", got)
	}

	big := filepath.Join(base, "items", "big.bin")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxReadBytes + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLabels("big.bin", Labels{Project: "p", Kind: "asset"}); err != nil {
		t.Fatal(err)
	}
	f, err = os.OpenFile(big, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxReadBytes + 2); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if got := s.idx.Items["big.bin"].Labels.Project; got != "p" {
		t.Fatalf("large-file labels after a rescan = %q, want p", got)
	}
}

func TestReadItemVersionsRefusesAnUnknownItem(t *testing.T) {
	s, _ := newStore(t)
	out, isErr := s.CallTool("read_item_versions", json.RawMessage(`{"item":"../../.."}`))
	if !isErr {
		t.Fatalf("a path outside the folder must be refused, got: %s", out)
	}
}

func TestAgentCannotClaimToBeThePerson(t *testing.T) {
	s, base := newStore(t)
	args := json.RawMessage(`{"title":"From Test","text":"body\n","labels":{"project":"p","from":"me"}}`)
	if out, isErr := s.CallTool("file_item", args); isErr {
		t.Fatalf("file_item: %s", out)
	}
	raw, err := os.ReadFile(filepath.Join(base, "items", "from-test.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "from: agent") {
		t.Fatalf("agent filed a note as me:\n%s", raw)
	}
	args = json.RawMessage(`{"item":"from-test.md","mode":"replace","labels":{"project":"p","from":"me"}}`)
	if out, isErr := s.CallTool("label_item", args); isErr {
		t.Fatalf("label_item: %s", out)
	}
	raw, _ = os.ReadFile(filepath.Join(base, "items", "from-test.md"))
	if strings.Contains(string(raw), "from: me") {
		t.Fatalf("agent relabelled a note as me:\n%s", raw)
	}
}

func TestBackupHealthSeesTheGlobalZip(t *testing.T) {
	m, base := newManager(t)
	if _, err := m.Active().CreateItem("note.md", []byte("body\n")); err != nil {
		t.Fatal(err)
	}
	dest, err := m.BackupAll()
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("the zip is missing: %v", err)
	}
	if ents, err := os.ReadDir(filepath.Join(base, "backups")); err == nil {
		for _, e := range ents {
			if strings.HasSuffix(e.Name(), ".tmp") {
				t.Fatalf("a temporary backup was left behind: %s", e.Name())
			}
		}
	}
	found := false
	for _, r := range m.Health() {
		if r.Name == "Backup" && r.State == "ok" && strings.Contains(r.Detail, filepath.Base(dest)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("health does not see the new zip. Rows: %+v", m.Health())
	}
}

func TestTokenizerIsSafeForTwoFolders(t *testing.T) {
	tok, err := loadTokenizer()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = tok.Count(fmt.Sprintf("folder%d word%d the same sentence", g, i))
			}
		}(g)
	}
	wg.Wait()
}

func TestProjectDeckIsNotSourceText(t *testing.T) {
	s, base := newStore(t)
	writeItem(t, base, "deck.dck", []byte("---\nproject: p\nkind: deck\n---\ndecklist\nDECK BODY\n"))
	writeItem(t, base, "doc.md", []byte("---\nproject: p\nkind: doc\n---\n# Doc\nDOC BODY plan\n"))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	p, err := s.buildPackLocked(PackRequest{Project: "p", Need: "plan", Cap: 1500}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Text, "DOC BODY") {
		t.Fatalf("the project doc did not get its text:\n%s", p.Text)
	}
	if strings.Contains(p.Text, "DECK BODY") {
		t.Fatalf("a deck got full text just for sharing the project:\n%s", p.Text)
	}
	if !strings.Contains(p.Text, "### deck.dck") {
		t.Fatalf("the deck is not even named:\n%s", p.Text)
	}
}

func TestHandoffLogsItsTokenCount(t *testing.T) {
	s, _ := newStore(t)
	out, isErr := s.CallTool("handoff", json.RawMessage(`{}`))
	if isErr {
		t.Fatalf("handoff: %s", out)
	}
	line := strings.TrimSpace(out)
	line = line[strings.LastIndex(line, "\n")+1:]
	var printed int
	if _, err := fmt.Sscanf(line, "tokens: %d", &printed); err != nil {
		t.Fatalf("no tokens line in the handoff: %q", line)
	}
	for _, e := range s.readLog(50) {
		if e.Action == "handoff" {
			if e.Tokens != printed {
				t.Fatalf("the log says %d tokens, the handoff says %d", e.Tokens, printed)
			}
			return
		}
	}
	t.Fatal("the handoff is not in the log")
}

func TestReadLogReadsTheNewestLines(t *testing.T) {
	s, _ := newStore(t)
	var b strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&b, `{"n":%d,"at":"2026-01-01T00:00:00Z","who":"me","action":"test","note":"%s"}`+"\n", i, strings.Repeat("x", 800))
	}
	if err := os.WriteFile(s.logPath, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(s.logPath); err != nil || info.Size() <= logTailBytes {
		t.Fatalf("the test log is too small: %v", err)
	}
	entries := s.readLog(3)
	if len(entries) != 3 || entries[2].N != 399 {
		t.Fatalf("readLog did not return the newest lines: %+v", entries)
	}
}
