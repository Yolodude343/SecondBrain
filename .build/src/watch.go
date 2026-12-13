package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Scan reads the folder. It only reads files whose size or time changed.
func (s *Store) Scan() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanLocked()
}

func (s *Store) scanLocked() error {
	ents, err := os.ReadDir(s.items)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(ents))
	changed := false

	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || ignoreName(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		seen[name] = true
		old := s.idx.Items[name]
		if old != nil && !old.Missing && old.Size == info.Size() && old.Mod == info.ModTime().UnixMilli() {
			continue
		}
		it, err := s.readItem(name, info, old)
		if err != nil {
			continue
		}
		s.idx.Items[name] = it
		changed = true
	}

	for name, it := range s.idx.Items {
		if !seen[name] && !it.Missing {
			it.Missing = true
			changed = true
			s.log(logEntry{Action: "missing", Item: name})
		}
	}

	if changed {
		s.saveIndex()
	}
	return nil
}

func ignoreName(n string) bool {
	if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "~$") {
		return true
	}
	switch strings.ToLower(n) {
	case "desktop.ini", "thumbs.db", "ehthumbs.db":
		return true
	}
	return false
}

func headerSafeExt(ext string) bool {
	switch ext {
	case ".md", ".markdown", ".txt", ".text", "":
		return true
	}
	return false
}

func (s *Store) readItem(name string, info os.FileInfo, old *Item) (*Item, error) {
	p := filepath.Join(s.items, name)
	it := &Item{Name: name, Path: p, Size: info.Size(), Mod: info.ModTime().UnixMilli()}

	if info.Size() > maxReadBytes {
		it.Note = "larger than 8 MB. Counted, not read."
		return it, nil
	}

	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	// If the file grew or changed while it was read, a copy is still running.
	// Do not store a half file; read it again on the next pass.
	if again, err := os.Stat(p); err == nil {
		if again.Size() != info.Size() || !again.ModTime().Equal(info.ModTime()) {
			return nil, errSkip
		}
	}
	it.Hash = hashBytes(raw)

	// A change we did not make: keep the copy we last saw, before it is lost.
	if old != nil && old.Hash != "" && old.Hash != it.Hash {
		if sh, err := os.ReadFile(filepath.Join(s.shadow, name)); err == nil && hashBytes(sh) == old.Hash {
			if ver, err := s.writeVersion(name, sh, "external"); err == nil {
				s.log(logEntry{Action: "external-edit", Item: name, Version: ver})
				// An edit made outside the app is a change like any other.
				// It must be the first thing Undo can put back.
				s.pushUndo(undoStep{Kind: "external", Item: name, Ver: ver, Label: "outside edit of " + name})
			}
		}
	}
	s.writeShadow(name, raw)

	it.Writable = headerSafeExt(strings.ToLower(filepath.Ext(name)))
	body, note := decodeText(raw)
	if note != "" {
		it.Note = note
		it.Writable = false
		return it, nil
	}

	it.Text = true
	h := parseHeader(body)
	it.Header = h.has
	if h.has {
		it.Labels = h.labels
	} else if old != nil && !old.Labels.IsEmpty() {
		// The header was removed outside the app. Do not lose the labels.
		it.Labels = old.Labels
		it.Note = "header missing. Labels kept from the app index."
	}
	it.Line = firstLine(body[h.end:])
	return it, nil
}

func (s *Store) writeShadow(name string, raw []byte) {
	_ = os.WriteFile(filepath.Join(s.shadow, name), raw, 0o644)
}

// decodeText returns the body without a UTF-8 BOM, or a reason it is not read.
func decodeText(raw []byte) ([]byte, string) {
	b := raw
	if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		b = b[3:]
	}
	if len(b) >= 2 {
		if (b[0] == 0xFF && b[1] == 0xFE) || (b[0] == 0xFE && b[1] == 0xFF) {
			return nil, "UTF-16 file. Counted, not read."
		}
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, "binary file. Counted, not read."
	}
	if !utf8.Valid(b) {
		return nil, "not UTF-8. Counted, not read."
	}
	return b, ""
}
