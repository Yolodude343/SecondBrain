package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"
)

type headerInfo struct {
	has    bool
	end    int
	lines  []string
	labels Labels
}

// splitLines returns each line without its ending, and the offset just after it.
func splitLines(b []byte) ([]string, []int) {
	lines := make([]string, 0, 16)
	next := make([]int, 0, 16)
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			lines = append(lines, strings.TrimSuffix(string(b[start:i]), "\r"))
			next = append(next, i+1)
			start = i + 1
		}
	}
	if start < len(b) {
		lines = append(lines, string(b[start:]))
		next = append(next, len(b))
	}
	return lines, next
}

func validKey(k string) bool {
	if k == "" {
		return false
	}
	for _, r := range k {
		ok := r == '_' || r == '-' || r == '.' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

func splitKV(s string) (string, string, bool) {
	i := strings.IndexByte(s, ':')
	if i <= 0 {
		return "", "", false
	}
	k := strings.TrimSpace(s[:i])
	if !validKey(k) {
		return "", "", false
	}
	return k, strings.TrimSpace(s[i+1:]), true
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var b strings.Builder
		esc := false
		for _, r := range s[1 : len(s)-1] {
			if esc {
				b.WriteRune(r)
				esc = false
				continue
			}
			if r == '\\' {
				esc = true
				continue
			}
			b.WriteRune(r)
		}
		return b.String()
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func parseInlineList(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		v = v[1 : len(v)-1]
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		p := unquote(strings.TrimSpace(part))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func isOurKey(k string) bool {
	switch strings.ToLower(k) {
	case "project", "kind", "area", "stage", "from", "link":
		return true
	}
	return false
}

// parseHeader accepts a block only when the very first line is ---, the block
// closes, and every line inside is a key: value pair or a list item.
func parseHeader(body []byte) headerInfo {
	var h headerInfo
	lines, next := splitLines(body)
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return h
	}
	limit := len(lines)
	closeAt := -1
	for i := 1; i < limit; i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			closeAt = i
			break
		}
	}
	if closeAt < 0 {
		return h
	}

	kept := make([]string, 0, closeAt)
	var lb Labels
	cur := ""
	for i := 1; i < closeAt; i++ {
		ln := lines[i]
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			kept = append(kept, ln)
			continue
		}
		if strings.HasPrefix(t, "- ") || t == "-" {
			if cur != "link" {
				return headerInfo{}
			}
			if t != "-" {
				lb.Links = append(lb.Links, unquote(strings.TrimSpace(strings.TrimPrefix(t, "-"))))
			}
			kept = append(kept, ln)
			continue
		}
		k, v, ok := splitKV(ln)
		if !ok {
			return headerInfo{}
		}
		cur = strings.ToLower(k)
		switch cur {
		case "project":
			lb.Project = unquote(v)
		case "kind":
			lb.Kind = unquote(v)
		case "area":
			lb.Area = unquote(v)
		case "stage":
			lb.Stage = unquote(v)
		case "from":
			lb.From = unquote(v)
		case "link":
			lb.Links = parseInlineList(v)
		}
		kept = append(kept, ln)
	}

	h.has = true
	h.end = next[closeAt]
	h.lines = kept
	h.labels = lb
	return h
}

func plainSafe(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == ' ' || r == '.' || r == '_' || r == '/' || r == '(' || r == ')' || r == '+' || r == '-':
			if i == 0 && (r == ' ' || r == '-' || r == '.') {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func yamlValue(s string) string {
	if s == "" {
		return ""
	}
	if plainSafe(s) {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '\\' || r == '"' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

func labelValue(lb Labels, key string) string {
	switch key {
	case "project":
		return yamlValue(lb.Project)
	case "kind":
		return yamlValue(lb.Kind)
	case "area":
		return yamlValue(lb.Area)
	case "stage":
		return yamlValue(lb.Stage)
	case "from":
		return yamlValue(lb.From)
	}
	return ""
}

// emitKey writes one key. A link list uses the block form, because that is how
// Obsidian stores a list property and how a name with a comma stays one value.
func emitKey(out []string, key string, lb Labels) ([]string, bool) {
	if key == "link" {
		if len(lb.Links) == 0 {
			return out, false
		}
		out = append(out, "link:")
		for _, l := range lb.Links {
			out = append(out, "  - "+yamlValue(l))
		}
		return out, true
	}
	v := labelValue(lb, key)
	if v == "" {
		return out, false
	}
	return append(out, key+": "+v), true
}

// buildFile rewrites only our six keys. Every other line, and every byte below
// the header, is kept exactly as it was. An empty label set removes the header.
func buildFile(raw []byte, h headerInfo, lb Labels) []byte {
	b := raw
	var bom []byte
	if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		bom = b[:3]
		b = b[3:]
	}
	nl := "\n"
	if bytes.Contains(b, []byte("\r\n")) {
		nl = "\r\n"
	}
	var body []byte
	if h.has {
		body = b[h.end:]
	} else {
		body = b
	}

	out := make([]string, 0, len(h.lines)+8)
	written := map[string]bool{}
	for i := 0; i < len(h.lines); i++ {
		ln := h.lines[i]
		k, _, ok := splitKV(ln)
		if !ok || !isOurKey(k) {
			out = append(out, ln)
			continue
		}
		key := strings.ToLower(k)
		// Drop this key's own list items too, or they are left behind as orphans.
		for i+1 < len(h.lines) {
			t := strings.TrimSpace(h.lines[i+1])
			if strings.HasPrefix(t, "- ") || t == "-" {
				i++
				continue
			}
			break
		}
		if next, ok := emitKey(out, key, lb); ok {
			out = next
			written[key] = true
		}
	}
	for _, key := range headerKeys {
		if written[key] {
			continue
		}
		if next, ok := emitKey(out, key, lb); ok {
			out = next
		}
	}

	if len(out) == 0 {
		if !h.has {
			return raw
		}
		// Remove the block: the file goes back to plain text.
		rest := append([]byte{}, bom...)
		return append(rest, body...)
	}

	var buf bytes.Buffer
	buf.Write(bom)
	buf.WriteString("---")
	buf.WriteString(nl)
	for _, ln := range out {
		buf.WriteString(ln)
		buf.WriteString(nl)
	}
	buf.WriteString("---")
	buf.WriteString(nl)
	buf.Write(body)
	return buf.Bytes()
}

func firstLine(b []byte) string {
	if len(b) > 8192 {
		b = b[:8192]
	}
	for _, ln := range strings.Split(string(b), "\n") {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		s = strings.TrimSpace(strings.TrimLeft(s, "#>*-+"))
		if s == "" {
			continue
		}
		r := []rune(s)
		if len(r) > maxLineRunes {
			return string(r[:maxLineRunes]) + "…"
		}
		return s
	}
	return ""
}

func lineOf(raw []byte) string {
	body, note := decodeText(raw)
	if note != "" {
		return ""
	}
	h := parseHeader(body)
	return firstLine(body[h.end:])
}

func trimLabels(l *Labels) {
	l.Project = strings.TrimSpace(l.Project)
	l.Kind = strings.TrimSpace(l.Kind)
	l.Area = strings.TrimSpace(l.Area)
	l.Stage = strings.TrimSpace(l.Stage)
	l.From = strings.TrimSpace(l.From)
	links := make([]string, 0, len(l.Links))
	for _, k := range l.Links {
		k = strings.TrimSpace(k)
		if k != "" {
			links = append(links, k)
		}
	}
	l.Links = links
}

// hasControlChars reports a line break or another control character. A value
// with one would break the header, or hide part of the value on screen.
func hasControlChars(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func (s *Store) validateLabels(l Labels) error {
	for _, f := range []struct{ name, v string }{
		{"project", l.Project}, {"kind", l.Kind}, {"area", l.Area}, {"stage", l.Stage}, {"from", l.From},
	} {
		if hasControlChars(f.v) {
			return fmt.Errorf("%s %q has a control character. Use plain text on one line", f.name, f.v)
		}
	}
	check := func(name, v string, list []string) error {
		if v == "" {
			return nil
		}
		for _, x := range list {
			if x == v {
				return nil
			}
		}
		return fmt.Errorf("%s %q is not on the list. Add it first, then try again", name, v)
	}
	if err := check("project", l.Project, s.idx.Lists.Project); err != nil {
		return err
	}
	if err := check("kind", l.Kind, s.idx.Lists.Kind); err != nil {
		return err
	}
	if err := check("area", l.Area, s.idx.Lists.Area); err != nil {
		return err
	}
	if err := check("stage", l.Stage, s.idx.Lists.Stage); err != nil {
		return err
	}
	if err := check("from", l.From, s.idx.Lists.From); err != nil {
		return err
	}
	if len(l.Links) > 100 {
		return errors.New("too many links: 100 at most")
	}
	for _, k := range l.Links {
		// Links are item names: flat notes (idea.md), project files
		// (myapp/src/main.go) and rules (rules/style.md). They never name a
		// path outside the workspace.
		if strings.ContainsAny(k, "\\\x00\r\n") {
			return fmt.Errorf("link %q must be an item name with forward slashes, not a path", k)
		}
		if strings.HasPrefix(k, "/") || strings.HasPrefix(k, "..") {
			return fmt.Errorf("link %q must be an item name inside the workspace", k)
		}
		for _, seg := range strings.Split(k, "/") {
			if seg == "" || seg == "." || seg == ".." {
				return fmt.Errorf("link %q must be an item name inside the workspace", k)
			}
		}
		if hasControlChars(k) {
			return fmt.Errorf("link %q has a control character. Use an item name on one line", k)
		}
		if len(k) > 200 {
			return fmt.Errorf("link %q is too long", k)
		}
	}
	return nil
}

// validateLabelsChange checks only the values this change sets. A value that is
// already on the item may stay, even when the list no longer has it: a file
// labelled before a list change must not block every later edit.
func (s *Store) validateLabelsChange(old, lb Labels) error {
	chk := lb
	if chk.Project == old.Project {
		chk.Project = ""
	}
	if chk.Kind == old.Kind {
		chk.Kind = ""
	}
	if chk.Area == old.Area {
		chk.Area = ""
	}
	if chk.Stage == old.Stage {
		chk.Stage = ""
	}
	if chk.From == old.From {
		chk.From = ""
	}
	return s.validateLabels(chk)
}

// applyLabels is the only writer of a file header. It saves the old file first.
func (s *Store) applyLabels(name string, lb Labels, action, who string) (string, error) {
	if who == "" {
		who = "me"
	}
	it := s.idx.Items[name]
	if it == nil {
		return "", errNoItem
	}
	if err := s.validateLabelsChange(it.Labels, lb); err != nil {
		return "", err
	}
	beforeLabels := it.Labels
	// Labels for binary files, project files and rules live in the index only.
	// Only flat notes keep labels in a header at the top of the file.
	if !it.Writable || !s.headerFileLocked(name) {
		it.Labels = lb
		s.idx.Rev++
		s.saveIndex()
		s.log(logEntry{Who: who, Action: action, Item: name, Before: &beforeLabels, After: &lb, AfterHash: it.Hash, Rev: s.idx.Rev})
		return "", nil
	}

	p := s.pathLocked(name)
	if p == "" {
		return "", errNoItem
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if it.Hash != "" && hashBytes(raw) != it.Hash {
		return "", errChanged
	}
	body, note := decodeText(raw)
	if note != "" {
		return "", errors.New(note)
	}
	h := parseHeader(body)
	nb := buildFile(raw, h, lb)
	if bytes.Equal(nb, raw) {
		it.Labels = lb
		s.saveIndex()
		return "", nil
	}

	ver, err := s.writeVersion(name, raw, action)
	if err != nil {
		return "", err
	}
	if err := s.writeAtomic(p, nb); err != nil {
		return "", err
	}
	info, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	it.Size = info.Size()
	it.Mod = info.ModTime().UnixMilli()
	it.Hash = hashBytes(nb)
	it.Labels = lb
	it.Header = true
	it.Missing = false
	it.Note = ""
	it.Line = lineOf(nb)
	it.Reviewed = info.ModTime().UnixMilli()
	it.NeedsReview = false
	it.NeedsWhy = ""
	s.writeShadow(name, nb)
	s.idx.Rev++
	s.saveIndex()
	s.log(logEntry{Who: who, Action: action, Item: name, Before: &beforeLabels, After: &lb, Version: ver, AfterHash: it.Hash, Rev: s.idx.Rev})
	return ver, nil
}

func (s *Store) SaveLabels(name string, lb Labels) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLabelsLocked(name, lb)
}

func (s *Store) saveLabelsLocked(name string, lb Labels) error {
	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	lb.From = "me"
	trimLabels(&lb)
	before := it.Labels
	if before.Equal(lb) {
		return nil
	}
	ver, err := s.applyLabels(name, lb, "label", "me")
	if err != nil {
		return err
	}
	s.pushUndo(undoStep{Kind: "label", Item: name, Before: before, Ver: ver, Label: "labels of " + name})
	return nil
}
