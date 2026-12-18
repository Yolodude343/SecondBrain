package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func v4args(v any) json.RawMessage {
	if v == nil {
		return json.RawMessage("{}")
	}
	b, _ := json.Marshal(v)
	return b
}

func v4call(t *testing.T, s *Store, ctx AgentCtx, name string, args any) (string, bool) {
	t.Helper()
	if ctx.Who == "" {
		ctx.Who = "agent"
	}
	return s.CallToolCtx(name, v4args(args), ctx)
}

func v4write(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// v4workspace builds a workspace with two projects, one shared rule and one
// file in each project.
func v4workspace(t *testing.T) (s *Store, base, alphaDir, betaDir string) {
	t.Helper()
	s, base = newStore(t)
	alphaDir = filepath.Join(base, "projects", "alpha")
	betaDir = filepath.Join(base, "projects", "beta")
	v4write(t, filepath.Join(alphaDir, "a.txt"), "ALPHA SECRET one\nALPHA SECOND line\n")
	v4write(t, filepath.Join(betaDir, "b.txt"), "BETA SECRET two\n")
	if _, err := s.AddProject(alphaDir, "alpha"); err != nil {
		t.Fatalf("add alpha: %v", err)
	}
	if _, err := s.AddProject(betaDir, "beta"); err != nil {
		t.Fatalf("add beta: %v", err)
	}
	if _, err := s.CreateRule("Always test", "Write a test before you say a task is done."); err != nil {
		t.Fatalf("rule: %v", err)
	}
	return
}

func TestWorkspaceProjectsScanInPlace(t *testing.T) {
	s, base, alphaDir, betaDir := v4workspace(t)
	v4write(t, filepath.Join(alphaDir, "src", "main.go"), "package main\nfunc main() {}\n")
	v4write(t, filepath.Join(alphaDir, ".git", "HEAD"), "ref: refs/heads/main\n")
	v4write(t, filepath.Join(alphaDir, "node_modules", "x.js"), "hidden dependency\n")
	v4write(t, filepath.Join(alphaDir, "big.bin"), "\x00\x01\x02binary")
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	st := s.State()
	byName := map[string]Item{}
	for _, it := range st.Items {
		byName[it.Name] = it
	}
	main, ok := byName["alpha/src/main.go"]
	if !ok {
		t.Fatalf("project file alpha/src/main.go is not indexed; have %v", byName)
	}
	if main.Labels.Project != "alpha" || !main.Writable || !main.Text || main.Header {
		t.Errorf("project file labels/flags wrong: %+v", main)
	}
	if _, ok := byName["alpha/.git/HEAD"]; ok {
		t.Errorf(".git must be ignored")
	}
	if _, ok := byName["alpha/node_modules/x.js"]; ok {
		t.Errorf("node_modules must be ignored")
	}
	// Files stay in place; no copy in items\.
	if _, err := os.Stat(filepath.Join(alphaDir, "src", "main.go")); err != nil {
		t.Errorf("project file left its folder: %v", err)
	}
	if ents, _ := os.ReadDir(filepath.Join(base, "items")); len(ents) != 0 {
		t.Errorf("items\\ must stay empty for project files, got %d entries", len(ents))
	}
	// Labels for project files live in the index, not in the file.
	raw, _ := os.ReadFile(filepath.Join(alphaDir, "src", "main.go"))
	if strings.HasPrefix(string(raw), "---") {
		t.Errorf("project file got a label header written into it:\n%s", raw)
	}
	// Ignore patterns can be set in projects.json; the binary file is counted
	// but not writable.
	if bin, ok := byName["alpha/big.bin"]; !ok || bin.Writable {
		t.Errorf("binary project file should be indexed and not writable: %+v", bin)
	}
	// The rule is indexed under rules\ and listed.
	if _, ok := byName["rules/always-test.md"]; !ok {
		t.Errorf("rule file is not indexed: %v", st.Rules)
	}
	if len(st.Rules) != 1 || st.Rules[0] != "rules/always-test.md" {
		t.Errorf("rules list = %v", st.Rules)
	}
	// Removing a project forgets its index entries but never deletes files.
	if err := s.RemoveProject("beta"); err != nil {
		t.Fatal(err)
	}
	for _, it := range s.State().Items {
		if strings.HasPrefix(it.Name, "beta/") {
			t.Errorf("removed project file still indexed: %s", it.Name)
		}
	}
	if _, err := os.Stat(filepath.Join(betaDir, "b.txt")); err != nil {
		t.Errorf("removing a project deleted a file: %v", err)
	}
}

func TestScopedPackReadGateAndRefusals(t *testing.T) {
	s, _, alphaDir, betaDir := v4workspace(t)
	ctx := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-scope-1"}

	// A scoped pack has the rule and alpha only. Beta must not leak.
	out, isErr := v4call(t, s, ctx, "ask_for_pack", map[string]any{"need": "read a", "cap": 1000})
	if isErr {
		t.Fatalf("pack: %s", out)
	}
	if !strings.Contains(out, "ALPHA SECRET") {
		t.Errorf("pack has no alpha text:\n%s", out)
	}
	if !strings.Contains(out, "Write a test") {
		t.Errorf("pack has no global rule text:\n%s", out)
	}
	for _, leak := range []string{"BETA SECRET", "beta/b.txt"} {
		if strings.Contains(out, leak) {
			t.Errorf("scoped alpha pack leaked beta (%q):\n%s", leak, out)
		}
	}
	if !strings.Contains(out, "scope: alpha") || !strings.Contains(out, "top-up: 2000 tokens") {
		t.Errorf("pack head lacks scope or top-up line:\n%s", out)
	}
	if strings.Contains(out, "BETA SECRET") {
		t.Fatal("leak")
	}

	// read_items refuses another project and never returns its text.
	out, isErr = v4call(t, s, ctx, "read_items", map[string]any{"items": []string{"beta/b.txt"}})
	if !isErr && strings.Contains(out, "BETA SECRET") {
		t.Errorf("read_items leaked beta:\n%s", out)
	}
	if !strings.Contains(out, "refused") || strings.Contains(out, "BETA SECRET") {
		t.Errorf("out-of-scope read must be refused, got: %s", out)
	}

	// read_items allows a named pack item.
	out, isErr = v4call(t, s, ctx, "read_items", map[string]any{"items": []string{"alpha/a.txt"}})
	if isErr || !strings.Contains(out, "ALPHA SECOND") {
		t.Errorf("in-scope read failed: %s", out)
	}

	// search_scope returns only in-scope hits with short snippets, no beta.
	out, _ = v4call(t, s, ctx, "search_scope", map[string]any{"query": "secret"})
	if strings.Contains(out, "BETA SECRET") || strings.Contains(out, "beta/b.txt") {
		t.Errorf("search_scope leaked beta:\n%s", out)
	}
	if !strings.Contains(out, "alpha/a.txt") {
		t.Errorf("search_scope missed alpha:\n%s", out)
	}

	// Writes and labels outside scope are refused, and the file is unchanged.
	betaFile := filepath.Join(betaDir, "b.txt")
	before, _ := os.ReadFile(betaFile)
	out, isErr = v4call(t, s, ctx, "update_item", map[string]any{"item": "beta/b.txt", "text": "hacked"})
	if !isErr || !strings.Contains(out, "outside your scope") {
		t.Errorf("out-of-scope edit was not refused: %s", out)
	}
	if now, _ := os.ReadFile(betaFile); string(now) != string(before) {
		t.Errorf("out-of-scope edit changed beta/b.txt")
	}
	out, isErr = v4call(t, s, ctx, "label_item", map[string]any{"item": "beta/b.txt", "labels": map[string]any{"stage": "built"}})
	if !isErr {
		t.Errorf("out-of-scope label was not refused: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "update_item", map[string]any{"item": "rules/always-test.md", "text": "changed"})
	if !isErr || !strings.Contains(out, "read-only") {
		t.Errorf("global rule edit by an agent was not refused: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "create_file", map[string]any{"project": "beta", "path": "x.txt", "text": "x"})
	if !isErr {
		t.Errorf("out-of-scope create_file was not refused: %s", out)
	}
	out, _ = v4call(t, s, ctx, "list_projects", nil)
	if strings.Contains(out, "\"beta\"") || !strings.Contains(out, "\"alpha\"") {
		t.Errorf("list_projects for alpha must show only alpha:\n%s", out)
	}
	out, _ = v4call(t, s, ctx, "get_scope", nil)
	if strings.Contains(out, "\"beta\"") || !strings.Contains(out, "always-test.md") {
		t.Errorf("get_scope should show alpha and the rule only:\n%s", out)
	}

	// Scoped agents can edit and label their own project files.
	out, isErr = v4call(t, s, ctx, "update_item", map[string]any{"item": "alpha/a.txt", "text": "ALPHA SECRET one\nALPHA SECOND line\nthird\n", "reason": "add a line"})
	if isErr {
		t.Fatalf("in-scope edit failed: %s", out)
	}
	raw, _ := os.ReadFile(filepath.Join(alphaDir, "a.txt"))
	if !strings.Contains(string(raw), "third") {
		t.Errorf("in-scope edit did not reach disk: %s", raw)
	}
	out, isErr = v4call(t, s, ctx, "label_item", map[string]any{"item": "alpha/a.txt", "labels": map[string]any{"kind": "code", "stage": "draft"}})
	if isErr {
		t.Fatalf("in-scope label failed: %s", out)
	}
	raw, _ = os.ReadFile(filepath.Join(alphaDir, "a.txt"))
	if strings.HasPrefix(string(raw), "---") {
		t.Errorf("label_item wrote a header into a project file:\n%s", raw)
	}
	if strings.Contains(out, "beta") {
		t.Errorf("label message mentions beta: %s", out)
	}

	// Top-up budget: 2x the pack's detail cap, then a new pack is needed.
	big := strings.Repeat("token words for the budget test ", 300)
	v4write(t, filepath.Join(alphaDir, "big.txt"), big)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	ctx2 := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-budget-1"}
	out, isErr = v4call(t, s, ctx2, "ask_for_pack", map[string]any{"need": "budget", "cap": 300})
	if isErr {
		t.Fatalf("budget pack: %s", out)
	}
	// First read spends tokens; repeat until the gate stops us.
	refused := false
	for i := 0; i < 12; i++ {
		out, isErr = v4call(t, s, ctx2, "read_items", map[string]any{"items": []string{"alpha/big.txt"}})
		if isErr && strings.Contains(out, "top-up budget") {
			refused = true
			break
		}
	}
	if !refused {
		t.Errorf("top-up budget never ran out after repeated reads")
	}
	// A new pack opens a new budget.
	out, isErr = v4call(t, s, ctx2, "ask_for_pack", map[string]any{"need": "budget again", "cap": 300})
	if isErr {
		t.Fatalf("second pack: %s", out)
	}
	out, _ = v4call(t, s, ctx2, "read_items", map[string]any{"items": []string{"alpha/a.txt"}})
	if strings.Contains(out, "top-up budget for pack") && strings.Contains(out, "is spent") {
		t.Errorf("a new pack must reset the top-up budget: %s", out)
	}

	// Missing scope is refused at the door.
	out, isErr = v4call(t, s, AgentCtx{Who: "agent", Scope: "ghost", Session: "s"}, "get_scope", nil)
	if !isErr || !strings.Contains(out, "not in this workspace") {
		t.Errorf("unknown scope must be refused: %s", out)
	}
}

func TestScopeFromHTTPToolDoor(t *testing.T) {
	s, _, _, betaDir := v4workspace(t)
	mgr, err := NewManager(s.base, "")
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	defer mgr.Close()
	srv := httptest.NewServer((&app{mgr: mgr}).routes())
	defer srv.Close()
	post := func(body map[string]any) (string, bool) {
		b, _ := json.Marshal(body)
		resp, err := http.Post(srv.URL+"/api/tool", "application/json", strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var r struct {
			Result  string `json:"result"`
			IsError bool   `json:"isError"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
			t.Fatal(err)
		}
		return r.Result, r.IsError
	}
	// Even if the caller says who=me, a scope makes it an agent call.
	out, isErr := post(map[string]any{"name": "update_item", "who": "me", "scope": "alpha", "session": "run-http-1", "args": map[string]any{"item": "beta/b.txt", "text": "hacked"}})
	if !isErr || !strings.Contains(out, "outside your scope") {
		t.Errorf("scoped HTTP door did not refuse beta: %s", out)
	}
	raw, _ := os.ReadFile(filepath.Join(betaDir, "b.txt"))
	if strings.Contains(string(raw), "hacked") {
		t.Errorf("HTTP door changed beta")
	}
	out, isErr = post(map[string]any{"name": "update_item", "who": "me", "scope": "alpha", "session": "run-http-1", "args": map[string]any{"item": "alpha/a.txt", "text": "ALPHA SECRET one\nALPHA SECOND line\nhttp\n"}})
	if isErr {
		t.Errorf("scoped HTTP edit failed: %s", out)
	}
	// The log names agent, not me, because scope forces the agent door.
	entries := s.readLog(50)
	found := false
	for _, e := range entries {
		if e.Action == "edit" && e.Item == "alpha/a.txt" && e.Session == "run-http-1" {
			found = true
			if e.Who != "agent" || e.Scope != "alpha" {
				t.Errorf("scoped edit log = who %q scope %q, want agent/alpha", e.Who, e.Scope)
			}
			if e.AfterHash == "" || e.Rev == 0 {
				t.Errorf("edit log missing hash/rev: %+v", e)
			}
		}
	}
	if !found {
		t.Errorf("scoped HTTP edit session not found in log")
	}
	// One-click Connect APIs answer with scope and onboarding.
	resp, err := http.Get(srv.URL + "/api/connect?project=alpha")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var cv ConnectView
	if err := json.NewDecoder(resp.Body).Decode(&cv); err != nil {
		t.Fatal(err)
	}
	if cv.Project != "alpha" || !strings.Contains(cv.Onboarding, "ask_for_pack") || len(cv.Clients) < 3 {
		t.Errorf("connect view incomplete: %+v", cv)
	}
	if !strings.Contains(cv.Config, "--scope") || !strings.Contains(cv.Config, "second-brain-alpha") {
		t.Errorf("MCP config lacks the scoped profile:\n%s", cv.Config)
	}
	// Connection test uses the real scoped door.
	b, _ := json.Marshal(map[string]any{"project": "alpha"})
	resp2, err := http.Post(srv.URL+"/api/connect/test", "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != 200 {
		t.Errorf("connect test status %d", resp2.StatusCode)
	}
}

func TestApplyPatchCreateFileAndLargeEdits(t *testing.T) {
	s, _, alphaDir, _ := v4workspace(t)
	ctx := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-edit-1"}
	target := filepath.Join(alphaDir, "a.txt")

	out, isErr := v4call(t, s, ctx, "apply_patch", map[string]any{
		"item": "alpha/a.txt", "reason": "rename word",
		"edits": []map[string]string{{"old": "ALPHA SECRET", "new": "ALPHA PUBLIC"}},
	})
	if isErr {
		t.Fatalf("apply_patch: %s", out)
	}
	raw, _ := os.ReadFile(target)
	if !strings.Contains(string(raw), "ALPHA PUBLIC") || strings.Contains(string(raw), "ALPHA SECRET") {
		t.Errorf("apply_patch did not change the file: %s", raw)
	}
	// Non-unique old text and missing old text are refused.
	out, isErr = v4call(t, s, ctx, "apply_patch", map[string]any{"item": "alpha/a.txt", "edits": []map[string]string{{"old": "A", "new": "B"}}})
	if !isErr || !strings.Contains(out, "appears") {
		t.Errorf("non-unique patch must be refused: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "apply_patch", map[string]any{"item": "alpha/a.txt", "edits": []map[string]string{{"old": "not there at all", "new": "B"}}})
	if !isErr || !strings.Contains(out, "not found") {
		t.Errorf("missing old text must be refused: %s", out)
	}

	// create_file makes a new project file and refuses bad paths.
	out, isErr = v4call(t, s, ctx, "create_file", map[string]any{"path": "src/new.txt", "text": "brand new\n"})
	if isErr {
		t.Fatalf("create_file: %s", out)
	}
	if _, err := os.Stat(filepath.Join(alphaDir, "src", "new.txt")); err != nil {
		t.Errorf("created file missing: %v", err)
	}
	for _, bad := range []struct {
		path string
		proj string
	}{
		{"../escape.txt", ""},
		{".hidden.txt", ""},
		{"node_modules/dep.js", ""},
		{"src/new.txt", ""},
		{"x.txt", "beta"},
	} {
		out, isErr = v4call(t, s, ctx, "create_file", map[string]any{"path": bad.path, "project": bad.proj, "text": "x"})
		if !isErr {
			t.Errorf("create_file %q should fail, got: %s", bad.path, out)
		}
	}

	// A 100 KB text file edits and reads in full; the old 64 KB cutoff is gone.
	big := strings.Repeat("A long line of text for the editor. 0123456789\n", 2200)
	out, isErr = v4call(t, s, ctx, "update_item", map[string]any{"item": "alpha/a.txt", "text": big, "reason": "make it large"})
	if isErr {
		t.Fatalf("100KB edit refused: %s", out)
	}
	v, err := s.ItemView("alpha/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Body) != len(big) {
		t.Errorf("ItemView body is %d bytes, want %d (no 64 KB cut)", len(v.Body), len(big))
	}
	if v.Truncated {
		t.Errorf("ItemView still reports truncated")
	}
	// Over 8 MB is refused and leaves the file unchanged.
	huge := strings.Repeat("x", maxEditBytes+10)
	out, isErr = v4call(t, s, ctx, "update_item", map[string]any{"item": "alpha/a.txt", "text": huge})
	if !isErr || !strings.Contains(out, "8 MB") {
		t.Errorf("over-8MB edit must be refused with a size message: %s", out)
	}
	if cur, _ := os.ReadFile(target); len(cur) != len(big) {
		t.Errorf("over-8MB edit changed the file to %d bytes", len(cur))
	}

	// A large item that does not fit the cap arrives as a marked excerpt, and
	// read_items can fetch the full text inside the top-up budget.
	s2, _, alpha2, _ := v4workspace(t)
	med := strings.Repeat("excerpt test words here ", 110)
	v4write(t, filepath.Join(alpha2, "medium.txt"), med)
	if err := s2.Scan(); err != nil {
		t.Fatal(err)
	}
	ctx2 := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-excerpt-1"}
	out, isErr = v4call(t, s2, ctx2, "ask_for_pack", map[string]any{"need": "excerpt test words", "cap": 300})
	if isErr {
		t.Fatalf("excerpt pack: %s", out)
	}
	if !strings.Contains(out, "excerpt:") || !strings.Contains(out, "excerpt ends here") {
		t.Errorf("large item was not sent as a marked excerpt:\n%s", out[:minInt(len(out), 800)])
	}
	if strings.Contains(out, med) {
		t.Errorf("the pack sent the whole medium file over its cap")
	}
	out, isErr = v4call(t, s2, ctx2, "read_items", map[string]any{"items": []string{"alpha/medium.txt"}, "reason": "need the whole text"})
	if isErr || !strings.Contains(out, med) {
		t.Errorf("read_items did not return the full text within budget: %s", truncateForTest(out, 300))
	}

	// Cap up to 200,000 is accepted; above that is clamped, not an error.
	out, isErr = v4call(t, s2, ctx2, "ask_for_pack", map[string]any{"need": "cap test", "cap": 200001})
	if isErr || !strings.Contains(out, "cap: 200000 tokens") {
		t.Errorf("pack cap was not clamped to 200000: %s", truncateForTest(out, 300))
	}
	if err := s2.SetConfig(200000, nil, ""); err != nil {
		t.Errorf("SetConfig 200000: %v", err)
	}
	if err := s2.SetConfig(200001, nil, ""); err == nil {
		t.Errorf("SetConfig above 200000 must fail")
	}
}

func truncateForTest(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestChecksVerifiedTaskAndOverride(t *testing.T) {
	s, _, alphaDir, _ := v4workspace(t)
	okCmd, failCmd := "echo check-ok", "exit 1"
	if runtime.GOOS != "windows" {
		okCmd, failCmd = "echo check-ok", "exit 1"
	}
	if err := s.AddProjectCheck("alpha", CheckDef{Name: "ok", Command: okCmd, TimeoutSec: 10}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddProjectCheck("alpha", CheckDef{Name: "fail", Command: failCmd, TimeoutSec: 10}); err != nil {
		t.Fatal(err)
	}
	ctx := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-check-1"}

	out, isErr := v4call(t, s, ctx, "create_plan", map[string]any{"plan": "work", "title": "Work", "project": "alpha"})
	if isErr {
		t.Fatalf("create_plan: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "add_task", map[string]any{"plan": "work", "text": "Fix the bug", "items": []string{"alpha/a.txt"}, "check": "nope"})
	if !isErr || !strings.Contains(out, "no check called") {
		t.Errorf("unknown check on a task must be refused: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "add_task", map[string]any{"plan": "work", "text": "Fix the bug", "items": []string{"alpha/a.txt"}, "check": "ok"})
	if isErr {
		t.Fatalf("add_task: %s", out)
	}

	// Verified done: closing without a passing run is refused.
	out, isErr = v4call(t, s, ctx, "check_task", map[string]any{"plan": "work", "task": "t1"})
	if !isErr || !strings.Contains(out, "requires the check") {
		t.Errorf("task closed without a passing check: %s", out)
	}
	// A failing run records exit 1 and its log; it does not unlock the task.
	out, isErr = v4call(t, s, ctx, "run_check", map[string]any{"check": "fail"})
	if isErr || !strings.Contains(out, "status: failed") || !strings.Contains(out, "exit: 1") {
		t.Fatalf("fail check: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "check_task", map[string]any{"plan": "work", "task": "t1"})
	if !isErr {
		t.Errorf("a failing check must not close the task: %s", out)
	}
	// Another project's check is refused (and a different scope cannot call it).
	out, isErr = v4call(t, s, AgentCtx{Who: "agent", Scope: "beta", Session: "run-check-b"}, "run_check", map[string]any{"check": "ok"})
	if !isErr {
		t.Errorf("beta has no checks; run_check must fail: %s", out)
	}
	// The registered check passes and records its revision and log.
	out, isErr = v4call(t, s, ctx, "run_check", map[string]any{"check": "ok"})
	if isErr || !strings.Contains(out, "status: passed") || !strings.Contains(out, "exit: 0") {
		t.Fatalf("ok check: %s", out)
	}
	var logRel string
	for _, ln := range strings.Split(out, "\n") {
		if strings.HasPrefix(ln, "log: ") {
			logRel = strings.TrimSpace(strings.TrimPrefix(ln, "log: "))
		}
	}
	if logRel == "" {
		t.Errorf("check result has no log path:\n%s", out)
	} else if _, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(logRel))); err != nil {
		t.Errorf("check log missing: %v", err)
	}
	out, isErr = v4call(t, s, ctx, "check_task", map[string]any{"plan": "work", "task": "t1"})
	if isErr {
		t.Fatalf("check_task after a pass: %s", out)
	}
	// Any edit bumps the revision and invalidates the old pass.
	out, isErr = v4call(t, s, ctx, "update_item", map[string]any{"item": "alpha/a.txt", "text": "ALPHA SECRET one\nchanged after check\n"})
	if isErr {
		t.Fatalf("edit: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "check_task", map[string]any{"plan": "work", "task": "t1", "done": false})
	if isErr {
		t.Fatalf("reopen: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "check_task", map[string]any{"plan": "work", "task": "t1"})
	if !isErr || !strings.Contains(out, "older than the latest edit") {
		t.Errorf("stale pass must not close the task: %s", out)
	}
	// Override closes with a note and logs the override.
	out, isErr = v4call(t, s, ctx, "check_task", map[string]any{"plan": "work", "task": "t1", "override": true, "note": "doc-only change, check not needed"})
	if isErr || !strings.Contains(out, "Override recorded") {
		t.Fatalf("override: %s", out)
	}
	foundOverride := false
	for _, e := range s.readLog(200) {
		if e.Action == "task-done" && strings.Contains(e.Note, "override: doc-only change") && e.Check == "ok" {
			foundOverride = true
		}
		if e.Action == "check" && e.Exit != nil && *e.Exit == 0 && e.Project == "alpha" && e.Rev > 0 {
			// recorded
		}
	}
	if !foundOverride {
		t.Errorf("override was not logged with its note")
	}
	// Checks are allowlisted per project; plans from another project are out of scope.
	out, isErr = v4call(t, s, AgentCtx{Who: "agent", Scope: "beta", Session: "run-b"}, "get_plan", map[string]any{"plan": "work"})
	if !isErr || !strings.Contains(out, "refused") {
		t.Errorf("beta saw alpha plan: %s", out)
	}
	if strings.Contains(out, "Fix the bug") {
		t.Errorf("refused get_plan leaked the task text: %s", out)
	}
	// The page can still run a check as me.
	out, isErr = v4call(t, s, AgentCtx{Who: "me"}, "run_check", map[string]any{"project": "alpha", "check": "ok"})
	if isErr {
		t.Errorf("page run_check: %s", out)
	}
	_ = alphaDir
}

func TestStaleReviewWorkflow(t *testing.T) {
	s, _, alphaDir, _ := v4workspace(t)
	v4write(t, filepath.Join(alphaDir, "linked.txt"), "linked body v1\n")
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	ctx := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-stale-1"}
	// Make a note in alpha that links to linked.txt.
	out, isErr := v4call(t, s, ctx, "file_item", map[string]any{"title": "Summary", "text": "summary body\n", "labels": map[string]any{"kind": "doc", "link": []string{"alpha/linked.txt"}}})
	if isErr {
		t.Fatalf("file_item: %s", out)
	}
	// Touch the linked file after a short wait so its mod time is newer.
	raw, _ := os.ReadFile(filepath.Join(alphaDir, "linked.txt"))
	_ = raw
	v4write(t, filepath.Join(alphaDir, "linked.txt"), "linked body v2 changed\n")
	// Set the summary's Reviewed/Mod behind the linked file explicitly.
	s.mu.Lock()
	it := s.idx.Items["summary.md"]
	if it == nil {
		s.mu.Unlock()
		t.Fatalf("summary.md missing; items=%v", s.itemNamesForTest())
	}
	it.Mod = 1000
	it.Reviewed = 1000
	s.idx.Items["alpha/linked.txt"].Mod = 2000
	s.saveIndex()
	s.mu.Unlock()

	out, isErr = v4call(t, s, ctx, "list_stale", nil)
	if isErr || !strings.Contains(out, "summary.md") || !strings.Contains(out, "alpha/linked.txt changed") {
		t.Errorf("list_stale missed the outdated link: %s", out)
	}
	if strings.Contains(out, "beta/") {
		t.Errorf("list_stale leaked beta: %s", out)
	}
	// The page state counts it too.
	foundInState := false
	for _, item := range s.State().Items {
		if item.Name == "summary.md" && item.Stale {
			foundInState = true
		}
	}
	if !foundInState {
		t.Errorf("State does not mark summary.md stale")
	}
	// mark_reviewed clears it and logs.
	out, isErr = v4call(t, s, ctx, "mark_reviewed", map[string]any{"item": "summary.md"})
	if isErr {
		t.Fatalf("mark_reviewed: %s", out)
	}
	out, _ = v4call(t, s, ctx, "list_stale", nil)
	if strings.Contains(out, "summary.md") {
		t.Errorf("mark_reviewed did not clear stale: %s", out)
	}
	// Flag by hand, with a reason; the page and list_stale show it.
	out, isErr = v4call(t, s, ctx, "flag_needs_review", map[string]any{"item": "summary.md", "reason": "facts may be old"})
	if isErr {
		t.Fatalf("flag: %s", out)
	}
	out, _ = v4call(t, s, ctx, "list_stale", nil)
	if !strings.Contains(out, "facts may be old") {
		t.Errorf("flag reason missing from list_stale: %s", out)
	}
	// Editing clears the flag.
	out, isErr = v4call(t, s, ctx, "update_item", map[string]any{"item": "summary.md", "text": "summary body v2\n"})
	if isErr {
		t.Fatalf("edit: %s", out)
	}
	out, _ = v4call(t, s, ctx, "list_stale", nil)
	if strings.Contains(out, "summary.md") {
		t.Errorf("edit did not clear needs-review: %s", out)
	}
	// Scoped handoff carries the rules and stale section headings.
	out, isErr = v4call(t, s, ctx, "handoff", map[string]any{"project": "alpha"})
	if isErr {
		t.Fatalf("handoff: %s", out)
	}
	if !strings.Contains(out, "scope: alpha") || !strings.Contains(out, "rules/always-test.md") || strings.Contains(out, "BETA") {
		t.Errorf("scoped handoff wrong:\n%s", out)
	}
	// Page review endpoint path: Store.MarkReviewed works.
	if err := s.MarkReviewed("alpha/linked.txt"); err != nil {
		t.Errorf("MarkReviewed: %v", err)
	}
}

func (s *Store) itemNamesForTest() []string {
	out := []string{}
	for n := range s.idx.Items {
		out = append(out, n)
	}
	return out
}

func TestAgentRunsDiffRevertAndReview(t *testing.T) {
	s, _, alphaDir, _ := v4workspace(t)
	target := filepath.Join(alphaDir, "a.txt")
	orig, _ := os.ReadFile(target)
	ctxA := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-alpha-1"}
	out, isErr := v4call(t, s, ctxA, "update_item", map[string]any{"item": "alpha/a.txt", "text": "ALPHA v2 after agent edit\n", "reason": "rewrite"})
	if isErr {
		t.Fatalf("edit A: %s", out)
	}
	out, isErr = v4call(t, s, ctxA, "create_file", map[string]any{"path": "created.txt", "text": "new by agent\n"})
	if isErr {
		t.Fatalf("create: %s", out)
	}
	out, isErr = v4call(t, s, ctxA, "label_item", map[string]any{"item": "alpha/a.txt", "labels": map[string]any{"kind": "doc"}})
	if isErr {
		t.Fatalf("label: %s", out)
	}
	if n := s.State().RunsOpen; n != 1 {
		t.Errorf("RunsOpen = %d, want 1", n)
	}
	runs := s.AgentRuns(10)
	if len(runs) != 1 || runs[0].ID != "run-alpha-1" || !runs[0].Open || runs[0].Scope != "alpha" {
		t.Fatalf("runs wrong: %+v", runs)
	}
	diff, err := s.RunDiff("run-alpha-1")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	names := []string{}
	for _, f := range diff {
		names = append(names, f.Item)
		if f.Item == "alpha/a.txt" {
			joined := ""
			for _, l := range f.Diff {
				joined += l.Op + l.Text + "\n"
			}
			if !strings.Contains(joined, "-ALPHA SECRET") || !strings.Contains(joined, "+ALPHA v2") {
				t.Errorf("diff lacks old/new lines:\n%s", joined)
			}
		}
	}
	if !strings.Contains(strings.Join(names, ","), "alpha/a.txt") || !strings.Contains(strings.Join(names, ","), "alpha/created.txt") {
		t.Errorf("diff items = %v", names)
	}

	// Revert the whole run: the edit is undone and the created file is removed.
	msg, err := s.RevertRun("run-alpha-1")
	if err != nil {
		t.Fatalf("revert: %v", err)
	}
	if !strings.Contains(msg, "Reverted 2") {
		t.Errorf("revert message: %s", msg)
	}
	cur, _ := os.ReadFile(target)
	if string(cur) != string(orig) {
		t.Errorf("revert did not restore the original bytes:\n%s", cur)
	}
	if _, err := os.Stat(filepath.Join(alphaDir, "created.txt")); !os.IsNotExist(err) {
		t.Errorf("revert did not remove the created file: %v", err)
	}
	if _, ok := s.idx.Items["alpha/created.txt"]; ok {
		t.Errorf("created file still in the index after revert")
	}
	if s.State().RunsOpen != 0 {
		t.Errorf("RunsOpen after revert = %d, want 0", s.State().RunsOpen)
	}
	if _, err := s.RevertRun("run-alpha-1"); err == nil {
		t.Errorf("a second revert of the same run must fail")
	}
	runAgain := s.AgentRuns(10)
	if len(runAgain) == 0 || !runAgain[0].Reverted {
		t.Errorf("run not marked reverted: %+v", runAgain)
	}
	// Undo puts the edit back (the revert is itself undoable).
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo revert: %v", err)
	}
	cur, _ = os.ReadFile(target)
	if !strings.Contains(string(cur), "ALPHA v2 after agent edit") {
		t.Errorf("Undo did not put the pre-revert file back:\n%s", cur)
	}

	// Review flow on a new run.
	ctxB := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-beta-1"}
	out, isErr = v4call(t, s, ctxB, "update_item", map[string]any{"item": "alpha/a.txt", "text": "ALPHA v3 from run B\n"})
	if isErr {
		t.Fatalf("edit B: %s", out)
	}
	if _, err := s.ReviewRun("run-beta-1", "needs-work", "please add a test"); err != nil {
		t.Fatalf("review needs-work: %v", err)
	}
	if s.State().RunsOpen == 0 {
		t.Errorf("needs-work must leave the run open")
	}
	if _, err := s.ReviewRun("run-beta-1", "ok", ""); err != nil {
		t.Fatalf("review ok: %v", err)
	}
	if s.State().RunsOpen != 0 {
		t.Errorf("reviewed run should not be open")
	}

	// A later run changing the same file blocks reverting the older run.
	ctxC := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-gamma-1"}
	out, isErr = v4call(t, s, ctxC, "update_item", map[string]any{"item": "alpha/a.txt", "text": "ALPHA v4 from run C\n"})
	if isErr {
		t.Fatalf("edit C: %s", out)
	}
	if _, err := s.RevertRun("run-beta-1"); err == nil || !strings.Contains(err.Error(), "changed after this run") {
		t.Errorf("old run revert must stop when a later run changed the file: %v", err)
	}
	cur, _ = os.ReadFile(target)
	if !strings.Contains(string(cur), "ALPHA v4 from run C") {
		t.Errorf("blocked revert changed the file:\n%s", cur)
	}

	// A label-only run is reverted by putting the old labels back.
	ctxD := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-label-1"}
	out, isErr = v4call(t, s, ctxD, "label_item", map[string]any{"item": "alpha/a.txt", "labels": map[string]any{"stage": "built"}})
	if isErr {
		t.Fatalf("label D: %s", out)
	}
	if _, err := s.RevertRun("run-label-1"); err != nil {
		t.Fatalf("revert label run: %v", err)
	}
	if it := s.idx.Items["alpha/a.txt"]; it == nil || it.Labels.Stage == "built" {
		t.Errorf("label revert did not restore the old stage: %+v", it.Labels)
	}
}

func TestUnscopedAgentSessionIsAlsoGated(t *testing.T) {
	s, _, _, _ := v4workspace(t)
	ctx := AgentCtx{Who: "agent", Session: "run-unscoped-1"}
	out, isErr := v4call(t, s, ctx, "read_items", map[string]any{"items": []string{"alpha/a.txt"}})
	if !isErr || !strings.Contains(out, "call ask_for_pack first") {
		t.Errorf("an agent session without a pack must be refused: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "ask_for_pack", map[string]any{"need": "ALPHA SECRET", "cap": 250})
	if isErr {
		t.Fatalf("unscoped pack: %s", out)
	}
	out, isErr = v4call(t, s, ctx, "read_items", map[string]any{"items": []string{"alpha/a.txt"}})
	if isErr || !strings.Contains(out, "ALPHA SECRET") {
		t.Errorf("unscoped session read after a pack failed: %s", out)
	}
	// The page itself (who=me) is not gated by the agent read door.
	out, isErr = v4call(t, s, AgentCtx{Who: "me"}, "read_items", map[string]any{"items": []string{"alpha/a.txt"}})
	if isErr || !strings.Contains(out, "ALPHA SECRET") {
		t.Errorf("page read_items failed: %s", out)
	}
}

func TestConnectOnboardingAndMCPConfigMerge(t *testing.T) {
	s, base, _, _ := v4workspace(t)
	v := s.ConnectInfo("alpha")
	if v.ServerName != "second-brain-alpha" {
		t.Errorf("server name = %q", v.ServerName)
	}
	for _, want := range []string{"get_scope", "ask_for_pack", "read_items", "top-up budget", "run_check", "override", "alpha", "rules"} {
		if !strings.Contains(v.Onboarding, want) {
			t.Errorf("onboarding text lacks %q", want)
		}
	}
	args := strings.Join(v.Args, " ")
	if !strings.Contains(args, "--mcp") || !strings.Contains(args, "--scope alpha") || !strings.Contains(args, "--folder") {
		t.Errorf("MCP args = %v", v.Args)
	}
	var cfg map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(v.Config), &cfg); err != nil {
		t.Fatalf("config JSON bad: %v", err)
	}
	entry := cfg["mcpServers"]["second-brain-alpha"]
	if entry == nil {
		t.Fatalf("config lacks the scoped server: %s", v.Config)
	}
	if got, _ := entry["command"].(string); got == "" {
		t.Errorf("config command empty")
	}
	if len(v.Clients) < 5 {
		t.Errorf("expected detected/manual clients, got %d", len(v.Clients))
	}
	for _, c := range v.Clients {
		if c.Name == "" || c.Snippet == "" {
			t.Errorf("client missing fields: %+v", c)
		}
	}
	// Manual formats are refused by WriteMCPConfig.
	if _, err := WriteMCPConfig("claude-code", "alpha", base, "exe"); err == nil {
		t.Errorf("manual client must not write a config")
	}
	// Merging into a JSON config keeps other servers and makes one .bak.
	cfgPath := filepath.Join(t.TempDir(), "mcp.json")
	orig := "{\n  \"mcpServers\": {\n    \"other\": {\"command\": \"other.exe\", \"args\": []}\n  },\n  \"theme\": \"dark\"\n}\n"
	v4write(t, cfgPath, orig)
	if err := mergeMCPConfigFile(cfgPath, "mcpServers", "second-brain-alpha", "SecondBrain.exe", []string{"--mcp", "--scope", "alpha"}, true); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if err := mergeMCPConfigFile(cfgPath, "mcpServers", "second-brain-alpha", "SecondBrain.exe", []string{"--mcp", "--scope", "alpha"}, true); err != nil {
		t.Fatalf("merge 2: %v", err)
	}
	after, _ := os.ReadFile(cfgPath)
	var doc struct {
		Theme      string                    `json:"theme"`
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(after, &doc); err != nil {
		t.Fatalf("merged JSON bad: %v", err)
	}
	if doc.Theme != "dark" || doc.MCPServers["other"] == nil || doc.MCPServers["second-brain-alpha"] == nil {
		t.Errorf("merge lost data: %s", after)
	}
	if _, err := os.Stat(cfgPath + ".bak"); err != nil {
		t.Errorf("missing .bak backup: %v", err)
	}
	bak, _ := os.ReadFile(cfgPath + ".bak")
	if string(bak) != orig {
		t.Errorf(".bak does not hold the original config")
	}
	// Invalid JSON is refused, never overwritten.
	bad := filepath.Join(t.TempDir(), "bad.json")
	v4write(t, bad, "{not json")
	if err := mergeMCPConfigFile(bad, "mcpServers", "x", "e", nil, true); err == nil {
		t.Errorf("invalid JSON config must be refused")
	}
	if cur, _ := os.ReadFile(bad); string(cur) != "{not json" {
		t.Errorf("invalid config was overwritten")
	}
}

func TestClaudeDesktopDetectionAndConfigFolder(t *testing.T) {
	root := t.TempDir()
	emptyLocal := filepath.Join(root, "local-empty")
	emptyPF := filepath.Join(root, "pf-empty")
	if err := os.MkdirAll(emptyLocal, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(emptyPF, 0o755); err != nil {
		t.Fatal(err)
	}
	// Fresh PC: no config, no install files.
	if claudeDesktopInstalled(emptyLocal, emptyPF) {
		t.Errorf("Claude Desktop must not be detected on an empty machine")
	}
	if claudeDesktopDetected(filepath.Join(root, "nope", "Claude", "claude_desktop_config.json"), emptyLocal, emptyPF) {
		t.Errorf("missing config and install must not be detected")
	}
	// Existing config folder counts as detected.
	cfgDir := filepath.Join(root, "appdata", "Claude")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !claudeDesktopDetected(filepath.Join(cfgDir, "claude_desktop_config.json"), emptyLocal, emptyPF) {
		t.Errorf("existing config folder must be detected")
	}
	// Store (MSIX) package layout and data folders.
	storeLocal := filepath.Join(root, "local-store")
	if err := os.MkdirAll(filepath.Join(storeLocal, "Packages", "Claude_pzs8sxrjxfjjc", "LocalCache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !claudeDesktopInstalled(storeLocal, emptyPF) {
		t.Errorf("Claude Desktop Store package was not detected")
	}
	dataLocal := filepath.Join(root, "local-data")
	if err := os.MkdirAll(filepath.Join(dataLocal, "Claude-Data", "claude_pzs8sxrjxfjjc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !claudeDesktopInstalled(dataLocal, emptyPF) {
		t.Errorf("Claude Desktop data folder was not detected")
	}
	aliasLocal := filepath.Join(root, "local-alias")
	v4write(t, filepath.Join(aliasLocal, "Microsoft", "WindowsApps", "Claude_pzs8sxrjxfjjc", "claude-desktop.exe"), "alias")
	if !claudeDesktopInstalled(aliasLocal, emptyPF) {
		t.Errorf("Claude Desktop Store alias was not detected")
	}
	// Per-user installer layouts.
	userLocal := filepath.Join(root, "local-user")
	v4write(t, filepath.Join(userLocal, "AnthropicClaude", "claude.exe"), "exe")
	if !claudeDesktopInstalled(userLocal, emptyPF) {
		t.Errorf("Claude Desktop per-user install was not detected")
	}
	programsLocal := filepath.Join(root, "local-programs")
	v4write(t, filepath.Join(programsLocal, "Programs", "Claude", "Claude.exe"), "exe")
	if !claudeDesktopInstalled(programsLocal, emptyPF) {
		t.Errorf("Claude Desktop Programs install was not detected")
	}
	// Program Files WindowsApps package.
	pf := filepath.Join(root, "pf")
	v4write(t, filepath.Join(pf, "WindowsApps", "Claude_19.9903.1.0_x64__pzs8sxrjxfjjc", "app", "Claude.exe"), "exe")
	if !claudeDesktopInstalled(emptyLocal, pf) {
		t.Errorf("Claude Desktop WindowsApps package was not detected")
	}
	if runtime.GOOS != "windows" {
		return
	}
	base := filepath.Join(root, "workspace")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	// Connect creates the missing config folder when Claude Desktop is installed.
	appData := filepath.Join(root, "appdata-write")
	localW := filepath.Join(root, "local-write")
	if err := os.MkdirAll(filepath.Join(localW, "Packages", "Claude_test"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDATA", appData)
	t.Setenv("LOCALAPPDATA", localW)
	path, err := WriteMCPConfig("claude-desktop", "alpha", base, "SecondBrain.exe")
	if err != nil {
		t.Fatalf("write config for installed Claude Desktop: %v", err)
	}
	wantPath := filepath.Join(appData, "Claude", "claude_desktop_config.json")
	if path != wantPath {
		t.Errorf("config path = %q, want %q", path, wantPath)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("config was not written: %v", err)
	}
	var doc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("written config is not JSON: %v", err)
	}
	if doc.MCPServers["second-brain-alpha"] == nil {
		t.Errorf("written config lacks the server entry: %s", raw)
	}
	// A second connect merges with existing servers and keeps a .bak.
	v4write(t, path, "{\n  \"mcpServers\": {\n    \"other\": {\"command\": \"other.exe\", \"args\": []}\n  },\n  \"theme\": \"dark\"\n}\n")
	if _, err := WriteMCPConfig("claude-desktop", "alpha", base, "SecondBrain.exe"); err != nil {
		t.Fatalf("merge into existing config: %v", err)
	}
	merged, _ := os.ReadFile(path)
	var after struct {
		Theme      string                    `json:"theme"`
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(merged, &after); err != nil {
		t.Fatalf("merged config is not JSON: %v", err)
	}
	if after.Theme != "dark" || after.MCPServers["other"] == nil || after.MCPServers["second-brain-alpha"] == nil {
		t.Errorf("merge lost data: %s", merged)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Errorf("missing .bak backup: %v", err)
	}
	// Without an install, Connect refuses and creates no folder.
	appDataNone := filepath.Join(root, "appdata-none")
	localNone := filepath.Join(root, "local-none")
	if err := os.MkdirAll(localNone, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDATA", appDataNone)
	t.Setenv("LOCALAPPDATA", localNone)
	if _, err := WriteMCPConfig("claude-desktop", "alpha", base, "SecondBrain.exe"); err == nil {
		t.Errorf("must refuse when Claude Desktop is not installed")
	}
	if _, err := os.Stat(filepath.Join(appDataNone, "Claude")); !os.IsNotExist(err) {
		t.Errorf("must not create the config folder without an install")
	}
}

func TestPageHasV4ControlsAndHighDPI(t *testing.T) {
	page, err := files.ReadFile("page.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"v4.0.1", "reviewBtn", "projectList", "ruleList", "connectProj", "connectCopy", "connectTest", "max=\"200000\""} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page.html lacks %q", want)
		}
	}
	css, err := files.ReadFile("web/page.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), "min-width:1900px") || !strings.Contains(string(css), "min-width:2600px") {
		t.Errorf("page.css lacks 1440p/4K breakpoints")
	}
	win, err := os.ReadFile("window_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(win), "SetProcessDpiAwarenessContext") {
		t.Errorf("window_windows.go does not set DPI awareness")
	}
	if !strings.Contains(string(page), "/ui/workspace.js") || !strings.Contains(string(page), "/ui/runs.js") {
		t.Errorf("page.html does not load workspace.js and runs.js")
	}
}

func TestAuditPreviewPackFrontmatterAndScope(t *testing.T) {
	s, _, alphaDir, betaDir := v4workspace(t)
	ctxA := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-audit-1"}

	// preview_pack is page-only for scoped or session agents.
	out, isErr := v4call(t, s, ctxA, "preview_pack", map[string]any{"need": "ALPHA SECRET"})
	if !isErr || !strings.Contains(out, "page only") || strings.Contains(out, "ALPHA SECRET") {
		t.Errorf("scoped agent preview_pack must be refused: %s", out)
	}
	out, isErr = v4call(t, s, AgentCtx{Who: "agent", Session: "run-audit-unscoped"}, "preview_pack", map[string]any{"need": "ALPHA SECRET"})
	if !isErr {
		t.Errorf("unscoped session preview_pack must be refused: %s", out)
	}
	out, isErr = v4call(t, s, AgentCtx{Who: "me"}, "preview_pack", map[string]any{"need": "ALPHA SECRET"})
	if isErr || !strings.Contains(out, "ALPHA SECRET") {
		t.Errorf("page preview_pack failed: %s", out)
	}
	for _, tl := range toolList() {
		if tl["name"] == "preview_pack" {
			t.Errorf("preview_pack must not be in the agent tool list")
		}
	}
	if n := len(toolList()); n != 29 {
		t.Errorf("agent tool count = %d, want 29", n)
	}

	// Project Markdown frontmatter is file text, not an app label header.
	guidePath := filepath.Join(alphaDir, "guide.md")
	fmOrig := "---\ntitle: Guide\ntags: [a]\n---\n# Guide\n\nfrontmatter body token\n"
	v4write(t, guidePath, fmOrig)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	out, isErr = v4call(t, s, ctxA, "ask_for_pack", map[string]any{"need": "frontmatter body token", "cap": 1200})
	if isErr || !strings.Contains(out, "title: Guide") || !strings.Contains(out, "frontmatter body token") {
		t.Errorf("pack hid project frontmatter or body: %s", truncateForTest(out, 500))
	}
	out, isErr = v4call(t, s, ctxA, "read_items", map[string]any{"items": []string{"alpha/guide.md"}})
	if isErr || !strings.Contains(out, "title: Guide") || !strings.Contains(out, "frontmatter body token") {
		t.Errorf("read_items hid project frontmatter: %s", out)
	}
	out, isErr = v4call(t, s, ctxA, "apply_patch", map[string]any{"item": "alpha/guide.md", "edits": []map[string]string{{"old": "title: Guide", "new": "title: Guide Two"}}})
	if isErr {
		t.Fatalf("apply_patch frontmatter: %s", out)
	}
	raw, _ := os.ReadFile(guidePath)
	if !strings.HasPrefix(string(raw), "---\ntitle: Guide Two\n") || strings.Count(string(raw), "---") != 2 {
		t.Errorf("apply_patch broke frontmatter:\n%s", raw)
	}
	v, err := s.ItemView("alpha/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v.Body, "---\ntitle: Guide Two\n") {
		t.Errorf("ItemView body hid frontmatter: %q", v.Body[:minInt(len(v.Body), 40)])
	}
	if err := s.UpdateText("alpha/guide.md", v.Body+"saved line\n", v.Hash); err != nil {
		t.Fatalf("page save of project md: %v", err)
	}
	raw, _ = os.ReadFile(guidePath)
	if strings.Count(string(raw), "---") != 2 || !strings.Contains(string(raw), "saved line") {
		t.Errorf("page save duplicated frontmatter:\n%s", raw)
	}

	// Relabeling a beta project file as alpha must not move it into alpha scope.
	out, isErr = v4call(t, s, AgentCtx{Who: "me"}, "label_item", map[string]any{"item": "beta/b.txt", "labels": map[string]any{"project": "alpha"}})
	if isErr {
		t.Fatalf("page relabel beta: %s", out)
	}
	out, isErr = v4call(t, s, ctxA, "update_item", map[string]any{"item": "beta/b.txt", "text": "hacked"})
	if !isErr || !strings.Contains(out, "outside your scope") {
		t.Errorf("relabeled beta file must stay outside alpha scope: %s", out)
	}
	if raw, _ := os.ReadFile(filepath.Join(betaDir, "b.txt")); !strings.Contains(string(raw), "BETA SECRET") {
		t.Errorf("relabeled beta file was changed: %s", raw)
	}
	out, isErr = v4call(t, s, ctxA, "ask_for_pack", map[string]any{"need": "find beta notes", "cap": 1000})
	if isErr || strings.Contains(out, "BETA SECRET") || strings.Contains(out, "beta/b.txt") {
		t.Errorf("alpha pack leaked relabeled beta: %s", out)
	}
	// Handoff and get_plan do not name out-of-scope task items.
	out, isErr = v4call(t, s, AgentCtx{Who: "me"}, "create_plan", map[string]any{"plan": "leak", "title": "Leak", "project": "alpha"})
	if isErr {
		t.Fatalf("plan: %s", out)
	}
	out, isErr = v4call(t, s, AgentCtx{Who: "me"}, "add_task", map[string]any{"plan": "leak", "text": "Mixed task", "items": []string{"alpha/a.txt", "beta/b.txt"}})
	if isErr {
		t.Fatalf("task: %s", out)
	}
	out, _ = v4call(t, s, ctxA, "get_plan", map[string]any{"plan": "leak"})
	if strings.Contains(out, "beta/b.txt") {
		t.Errorf("scoped get_plan leaked beta item name: %s", out)
	}
	out, isErr = v4call(t, s, ctxA, "handoff", map[string]any{"plan": "leak"})
	if isErr || strings.Contains(out, "beta/b.txt") {
		t.Errorf("scoped handoff leaked beta item name: %s", out)
	}
	// staleInfo for alpha never names a beta link.
	out, isErr = v4call(t, s, AgentCtx{Who: "me"}, "label_item", map[string]any{"item": "alpha/a.txt", "labels": map[string]any{"link": []string{"beta/b.txt"}}})
	if isErr {
		t.Fatalf("link: %s", out)
	}
	time.Sleep(30 * time.Millisecond)
	v4write(t, filepath.Join(betaDir, "b.txt"), "BETA SECRET changed later\n")
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	out, _ = v4call(t, s, ctxA, "list_stale", nil)
	if strings.Contains(out, "beta") {
		t.Errorf("scoped list_stale leaked beta: %s", out)
	}
}

func TestAuditMixedRunRevert(t *testing.T) {
	s, _, alphaDir, _ := v4workspace(t)
	target := filepath.Join(alphaDir, "a.txt")
	orig, _ := os.ReadFile(target)

	// Label then edit.
	ctx := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-mix-le"}
	if out, isErr := v4call(t, s, ctx, "label_item", map[string]any{"item": "alpha/a.txt", "labels": map[string]any{"stage": "built"}}); isErr {
		t.Fatalf("label: %s", out)
	}
	if out, isErr := v4call(t, s, ctx, "update_item", map[string]any{"item": "alpha/a.txt", "text": "MIXED new text\n"}); isErr {
		t.Fatalf("edit: %s", out)
	}
	diff, err := s.RunDiff("run-mix-le")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range diff {
		if f.Item != "alpha/a.txt" {
			continue
		}
		found = true
		joined := ""
		for _, l := range f.Diff {
			joined += l.Op + l.Text + "\n"
		}
		if !strings.Contains(joined, "+MIXED new text") || !strings.Contains(joined, "stage=built") {
			t.Errorf("mixed diff must show text and labels:\n%s", joined)
		}
	}
	if !found {
		t.Errorf("diff missing alpha/a.txt: %+v", diff)
	}
	if _, err := s.RevertRun("run-mix-le"); err != nil {
		t.Fatalf("revert mix: %v", err)
	}
	if cur, _ := os.ReadFile(target); string(cur) != string(orig) {
		t.Errorf("mixed revert left new text on disk:\n%s", cur)
	}
	if it := s.idx.Items["alpha/a.txt"]; it == nil || it.Labels.Stage == "built" {
		t.Errorf("mixed revert left the label behind: %+v", it)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatalf("undo mixed revert: %v", err)
	}
	if cur, _ := os.ReadFile(target); !strings.Contains(string(cur), "MIXED new text") {
		t.Errorf("undo did not restore mixed text:\n%s", cur)
	}
	if it := s.idx.Items["alpha/a.txt"]; it == nil || it.Labels.Stage != "built" {
		t.Errorf("undo did not restore mixed label: %+v", it)
	}

	// Edit then label.
	ctx2 := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-mix-el"}
	if out, isErr := v4call(t, s, ctx2, "update_item", map[string]any{"item": "alpha/a.txt", "text": "EDIT THEN LABEL text\n"}); isErr {
		t.Fatalf("edit2: %s", out)
	}
	if out, isErr := v4call(t, s, ctx2, "label_item", map[string]any{"item": "alpha/a.txt", "labels": map[string]any{"stage": "draft"}}); isErr {
		t.Fatalf("label2: %s", out)
	}
	if _, err := s.RevertRun("run-mix-el"); err != nil {
		t.Fatalf("revert edit-label: %v", err)
	}
	if cur, _ := os.ReadFile(target); !strings.Contains(string(cur), "MIXED new text") || strings.Contains(string(cur), "EDIT THEN LABEL") {
		t.Errorf("edit-label revert did not restore previous text:\n%s", cur)
	}
	if it := s.idx.Items["alpha/a.txt"]; it == nil || it.Labels.Stage != "built" {
		t.Errorf("edit-label revert did not restore labels: %+v", it)
	}
}

func TestAuditExternalChangeAndOverride(t *testing.T) {
	s, _, alphaDir, _ := v4workspace(t)
	if err := s.AddProjectCheck("alpha", CheckDef{Name: "ok", Command: "echo check-ok", TimeoutSec: 10}); err != nil {
		t.Fatal(err)
	}
	ctx := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-ext-1"}
	if out, isErr := v4call(t, s, ctx, "create_plan", map[string]any{"plan": "work", "title": "Work", "project": "alpha"}); isErr {
		t.Fatalf("plan: %s", out)
	}
	if out, isErr := v4call(t, s, ctx, "add_task", map[string]any{"plan": "work", "text": "Ship it", "items": []string{"alpha/a.txt"}, "check": "ok"}); isErr {
		t.Fatalf("task: %s", out)
	}
	if out, isErr := v4call(t, s, ctx, "run_check", map[string]any{"check": "ok"}); isErr {
		t.Fatalf("check: %s", out)
	}
	// An override with an empty note is refused.
	out, isErr := v4call(t, s, ctx, "check_task", map[string]any{"plan": "work", "task": "t1", "override": true, "note": "   "})
	if !isErr || !strings.Contains(out, "needs a short note") {
		t.Errorf("override with an empty note must be refused: %s", out)
	}
	// A change made outside the app (an editor or git) makes the pass stale.
	time.Sleep(30 * time.Millisecond)
	v4write(t, filepath.Join(alphaDir, "a.txt"), "external edit after check\n")
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	out, isErr = v4call(t, s, ctx, "check_task", map[string]any{"plan": "work", "task": "t1"})
	if !isErr || !strings.Contains(out, "older than the latest edit") {
		t.Errorf("external file change must invalidate the passing check: %s", out)
	}
}

func TestAuditRulesNamedUnderTinyCap(t *testing.T) {
	s, _, _, _ := v4workspace(t)
	long := strings.Repeat("rule word ", 800)
	for _, title := range []string{"Big One", "Big Two", "Big Three"} {
		if _, err := s.CreateRule(title, long); err != nil {
			t.Fatal(err)
		}
	}
	ctx := AgentCtx{Who: "agent", Scope: "alpha", Session: "run-rules-1"}
	out, isErr := v4call(t, s, ctx, "ask_for_pack", map[string]any{"need": "anything", "cap": 6000})
	if isErr {
		t.Fatalf("pack: %s", out)
	}
	idx := strings.Index(out, "no room for text here")
	if idx < 0 {
		t.Fatalf("pack must name rules that had no text room:\n%s", truncateForTest(out, 900))
	}
	line := strings.SplitN(out[idx:], "\n", 2)[0]
	omitted := strings.Split(strings.TrimPrefix(line, "no room for text here (call read_items by name): "), ", ")
	rn := strings.TrimSpace(omitted[0])
	out, isErr = v4call(t, s, ctx, "read_items", map[string]any{"items": []string{rn}, "reason": "read the rule named in the pack"})
	if isErr || !strings.Contains(out, "rule word") {
		t.Errorf("rule %q named without text must be readable by name: %s", rn, truncateForTest(out, 300))
	}
}
