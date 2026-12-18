package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func packFixture(t *testing.T) (*Store, string) {
	t.Helper()
	s, base := newStore(t)
	writeItem(t, base, "alpha.md", []byte("---\nproject: p\nkind: spec\n---\n# Alpha\nAlpha line.\n\n"+strings.Repeat("alpha detail ", 40)))
	writeItem(t, base, "beta.md", []byte("---\nproject: p\nkind: note\n---\n# Beta\nBeta line.\n\nbeta body"))
	writeItem(t, base, "gamma.md", []byte("---\nkind: spec\narea: ui\n---\n# Gamma\nGamma line.\n\n"+strings.Repeat("gamma detail ", 40)))
	writeItem(t, base, "park.md", []byte("---\nproject: p\nstage: parked\n---\nSECRET FIRST LINE\nmore"))
	writeItem(t, base, "other.md", []byte("---\nkind: doc\n---\n# Other\nother body"))
	if err := s.Scan(); err != nil {
		t.Fatalf("scan: %v", err)
	}
	return s, base
}

func TestPackPutsProjectFirstAndParksText(t *testing.T) {
	s, _ := packFixture(t)
	p, err := s.buildPackLocked(PackRequest{
		Project: "p",
		Need:    "improve the plan",
		Labels:  Labels{Kind: "spec", Area: "ui"},
	}, "agent")
	if err != nil {
		t.Fatalf("pack: %v", err)
	}
	if p.Layer1 != 2 {
		t.Errorf("layer 1 = %d, want 2 (alpha and beta share the project)", p.Layer1)
	}
	if p.Layer2 != 1 {
		t.Errorf("layer 2 = %d, want 1 (gamma shares kind and area)", p.Layer2)
	}
	if p.Parked != 1 {
		t.Errorf("parked = %d, want 1", p.Parked)
	}
	if p.NotRelated != 1 {
		t.Errorf("not related = %d, want 1 (other.md)", p.NotRelated)
	}
	if !strings.Contains(p.Text, "alpha detail") || !strings.Contains(p.Text, "beta body") {
		t.Errorf("layer 1 text is missing")
	}
	if strings.Contains(p.Text, "SECRET FIRST LINE") {
		t.Errorf("a parked item sent text: its first line is text too")
	}
	if strings.Contains(p.Text, "gamma detail") {
		t.Errorf("a layer 2 item sent its text")
	}
	if !strings.Contains(p.Text, "line: Gamma\n") {
		t.Errorf("layer 2 has no first line:\n%s", p.Text)
	}
	if p.DetailTokens > p.TotalTokens {
		t.Errorf("detail %d is larger than the whole pack %d", p.DetailTokens, p.TotalTokens)
	}
	tok, err := loadTokenizer()
	if err != nil {
		t.Fatal(err)
	}
	if n := tok.Count(p.Text); n != p.TotalTokens {
		t.Errorf("the pack reports %d tokens but its text is %d", p.TotalTokens, n)
	}
}

func TestPackStopsAtTheCap(t *testing.T) {
	s, base := newStore(t)
	// A document in the project is a layer 1 candidate. Its body is too big
	// for the cap, so it must come as a marked first-part excerpt, not as full
	// text, and the head must say that the full text needs read_items.
	writeItem(t, base, "big.md", []byte("---\nproject: p\nkind: doc\n---\n# Big\n"+strings.Repeat("word ", 3000)))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	p, err := s.buildPackLocked(PackRequest{Project: "p", Need: "read it all", Cap: 200}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if p.DetailTokens > 200 {
		t.Errorf("detail is %d tokens, cap was 200", p.DetailTokens)
	}
	if p.Layer1 != 1 || p.Excerpts != 1 {
		t.Errorf("layer 1 = %d excerpts = %d, want a marked excerpt under layer 1", p.Layer1, p.Excerpts)
	}
	if p.Layer2 != 0 {
		t.Errorf("layer 2 = %d, want 0: the excerpt already carries the head", p.Layer2)
	}
	if !strings.Contains(p.Text, "excerpt: first part only") || !strings.Contains(p.Text, "excerpt ends here") {
		t.Errorf("the pack does not mark the partial text:\n%s", p.Text)
	}
	if strings.Contains(p.Text, strings.Repeat("word ", 600)) {
		t.Errorf("the excerpt sent most of the 3000-word body")
	}
	if !strings.Contains(p.Text, "1 item(s) are excerpts only") {
		t.Errorf("the head does not say an excerpt needs read_items:\n%s", p.Text[:400])
	}
}

func TestThePrintedCountIsTheRealCount(t *testing.T) {
	s, base := newStore(t)
	big := strings.Repeat("A sentence about the plan and its tasks. ", 400)
	writeItem(t, base, "big.md", []byte("---\nproject: p\n---\n"+big))
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	p, err := s.buildPackLocked(PackRequest{Project: "p", Need: "read it", Cap: 5000}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := loadTokenizer()
	if err != nil {
		t.Fatal(err)
	}
	true := tok.Count(p.Text)
	if true != p.TotalTokens {
		t.Fatalf("the pack says %d tokens, its text is %d", p.TotalTokens, true)
	}
	if !strings.Contains(p.Text, fmt.Sprintf("whole pack: %d tokens", true)) {
		t.Fatalf("the head does not print the true count %d:\n%s", true, p.Text[:300])
	}
}

func TestPackLeavesNothingOut(t *testing.T) {
	s, _ := packFixture(t)
	p, err := s.buildPackLocked(PackRequest{Need: "anything"}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if p.Layer1+p.Layer2+p.Layer3+p.Parked+p.NotRelated != 5 {
		t.Errorf("the pack accounts for %d of 5 items", p.Layer1+p.Layer2+p.Layer3+p.Parked+p.NotRelated)
	}
}

// writeXMageSet rebuilds the 25-file XMage set used by the 20-file pack test.
// The bodies are short stand-ins; the names and labels match the real set.
func writeXMageSet(t *testing.T, base string) {
	t.Helper()
	docs := []struct {
		name string
		kind string
		body string
	}{
		{"AGENTS.md", "doc", "AGENTS FULL\nCurrent status and next step for the XMage bot.\n"},
		{"HANDOVER.md", "doc", "HANDOVER FULL\nCurrent status: Stage B2 is done. Next step: test the new player types.\n"},
		{"CHANGELOG.md", "doc", "CHANGELOG FULL\nCurrent status and next step for each release.\n"},
		{"BOT_AUDIT.md", "doc", "BOT AUDIT FULL\nCurrent status: the bot audits clean. Next step: deck tests.\n"},
		{"PLAN.md", "plan", "PLAN FULL\nCurrent status and next step. Stage B2 is done; test the decks.\n"},
		{"planB.md", "plan", "PLAN B FULL\nAfter Stage B2 the next step is the deck test.\n"},
	}
	for _, d := range docs {
		body := "---\nproject: xmage-bot\nkind: " + d.kind + "\nstage: draft\n---\n" + d.body
		writeItem(t, base, d.name, []byte(body))
	}
	writeItem(t, base, "PlayerType.java", []byte("public enum PlayerType { AI, HUMAN }\n"))
	for _, name := range []string{"aesi_meta.dck", "Atraxa_meta.dck", "breya_meta.dck", "Cascade.dck", "Coinflip.dck", "derevi_meta.dck", "Edgar_meta.dck", "fiddlesticks.dck", "gimme_that.dck", "kracked.dck"} {
		writeItem(t, base, name, []byte("Deck file.\nDECK BODY: "+name+"\n4 Lightning Bolt\n"))
	}
	for _, name := range []string{"build-harness.log", "build.log", "build3.log", "clone.log", "game1.log", "game2.log", "skill1-10.log", "soak2.log"} {
		writeItem(t, base, name, []byte("Log start.\nLOG BODY: "+name+"\nturn 1: land\nturn 2: spell\n"))
	}
}

func TestXMageGeneralNeedUsesDocs(t *testing.T) {
	s, base := newStore(t)
	writeXMageSet(t, base)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if len(s.idx.Items) != 25 {
		t.Fatalf("the set has %d items, want 25", len(s.idx.Items))
	}
	for name, it := range s.idx.Items {
		it.Labels.Project = "xmage-bot"
		switch {
		case strings.HasSuffix(name, ".md") && (name == "PLAN.md" || name == "planB.md"):
			it.Labels.Kind = "plan"
		case strings.HasSuffix(name, ".md"):
			it.Labels.Kind = "doc"
		case strings.HasSuffix(name, ".java"):
			it.Labels.Kind = "code"
		case strings.HasSuffix(name, ".dck"):
			it.Labels.Kind = "deck"
		case strings.HasSuffix(name, ".log"):
			it.Labels.Kind = "log"
		}
	}

	p, err := s.buildPackLocked(PackRequest{
		Project: "xmage-bot",
		Need:    "current status and next step",
		Cap:     1500,
	}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"AGENTS.md", "HANDOVER.md", "CHANGELOG.md", "BOT_AUDIT.md", "PLAN.md", "planB.md"} {
		marker := ""
		if name == "AGENTS.md" {
			marker = "AGENTS FULL"
		} else if name == "HANDOVER.md" {
			marker = "HANDOVER FULL"
		} else if name == "CHANGELOG.md" {
			marker = "CHANGELOG FULL"
		} else if name == "BOT_AUDIT.md" {
			marker = "BOT AUDIT FULL"
		} else if name == "PLAN.md" {
			marker = "PLAN FULL"
		} else {
			marker = "PLAN B FULL"
		}
		if !strings.Contains(p.Text, marker) {
			t.Errorf("%s did not send its full text", name)
		}
	}
	for _, name := range []string{"build-harness.log", "build.log", "build3.log", "clone.log", "game1.log", "game2.log", "skill1-10.log", "soak2.log"} {
		if strings.Contains(p.Text, "LOG BODY: "+name) {
			t.Errorf("%s sent its full log text", name)
		}
	}
	if !strings.Contains(p.Text, "text: status") {
		t.Errorf("the docs did not match the need in their text:\n%s", p.Text[:600])
	}
}

func TestFileItemWritesAHeaderAndNeverOverwrites(t *testing.T) {
	s, base := newStore(t)
	body, _ := json.Marshal(map[string]any{
		"title":  "New Idea",
		"text":   "# New Idea\nsome text\n",
		"labels": map[string]string{"project": "p", "kind": "note"},
	})
	out, isErr := s.CallTool("file_item", body)
	if isErr {
		t.Fatalf("file_item: %s", out)
	}
	p := filepath.Join(base, "items", "new-idea.md")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("the file was not written: %v", err)
	}
	if !strings.Contains(string(raw), "project: p") || !strings.Contains(string(raw), "from: agent") {
		t.Errorf("the header is missing:\n%s", raw)
	}
	if !strings.Contains(string(raw), "some text") {
		t.Errorf("the body is missing:\n%s", raw)
	}

	out, isErr = s.CallTool("file_item", body)
	if !isErr || !strings.Contains(out, "already exists") {
		t.Errorf("a second file with the same title must fail, got: %s", out)
	}

	lb, _ := json.Marshal(map[string]any{
		"item":   "new-idea.md",
		"mode":   "add",
		"labels": map[string]string{"kind": "doc"},
	})
	out, isErr = s.CallTool("label_item", lb)
	if isErr {
		t.Fatalf("label_item: %s", out)
	}
	raw, _ = os.ReadFile(p)
	if !strings.Contains(string(raw), "kind: doc") {
		t.Errorf("kind was not changed:\n%s", raw)
	}

	read, _ := json.Marshal(map[string]any{"items": []string{"new-idea.md"}})
	out, isErr = s.CallTool("read_items", read)
	if isErr || !strings.Contains(out, "some text") {
		t.Errorf("read_items: %s", out)
	}
}

func TestPackIsInTheLog(t *testing.T) {
	s, base := packFixture(t)
	if _, err := s.buildPackLocked(PackRequest{Project: "p", Need: "log this"}, "agent"); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(base, "app", "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), `"action":"pack"`) || !strings.Contains(string(log), `"who":"agent"`) {
		t.Errorf("the pack is not in the log:\n%s", log)
	}
}
