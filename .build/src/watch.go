package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Scan reads the folder, the rules and every project. It only reads files
// whose size or time changed.
func (s *Store) Scan() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanLocked()
}

func (s *Store) scanLocked() error {
	seen := make(map[string]bool, len(s.idx.Items))
	changed := false

	// Flat notes in items\.
	ents, err := os.ReadDir(s.items)
	if err != nil {
		return err
	}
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
		it, err := s.readItemAt(name, filepath.Join(s.items, name), info, old, nil, false)
		if err != nil {
			continue
		}
		s.idx.Items[name] = it
		changed = true
	}

	// Global rules in rules\, with relative names.
	_ = filepath.WalkDir(s.rules, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if p != s.rules && (strings.HasPrefix(d.Name(), ".") || d.Name() == "tmp") {
				return filepath.SkipDir
			}
			return nil
		}
		if ignoreName(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(s.rules, p)
		if err != nil {
			return nil
		}
		name := "rules/" + filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return nil
		}
		seen[name] = true
		old := s.idx.Items[name]
		if old != nil && !old.Missing && old.Size == info.Size() && old.Mod == info.ModTime().UnixMilli() {
			return nil
		}
		it, err := s.readItemAt(name, p, info, old, nil, true)
		if err != nil {
			return nil
		}
		s.idx.Items[name] = it
		changed = true
		return nil
	})

	// Project folders, read in place. Names are <project>/<relative path>.
	for pi := range s.proj {
		p := &s.proj[pi]
		st, err := os.Stat(p.Path)
		if err != nil || !st.IsDir() {
			continue
		}
		count := 0
		_ = filepath.WalkDir(p.Path, func(path string, d os.DirEntry, err error) error {
			if err != nil || d == nil {
				return nil
			}
			if d.IsDir() {
				if path != p.Path && entryIgnored(d.Name(), true, p) {
					return filepath.SkipDir
				}
				return nil
			}
			if entryIgnored(d.Name(), false, p) {
				return nil
			}
			if count >= maxProjectFiles {
				return filepath.SkipAll
			}
			rel, err := filepath.Rel(p.Path, path)
			if err != nil || strings.HasPrefix(rel, "..") {
				return nil
			}
			name := p.Name + "/" + filepath.ToSlash(rel)
			info, err := d.Info()
			if err != nil {
				return nil
			}
			count++
			seen[name] = true
			old := s.idx.Items[name]
			if old != nil && !old.Missing && old.Size == info.Size() && old.Mod == info.ModTime().UnixMilli() {
				return nil
			}
			it, err := s.readItemAt(name, path, info, old, p, false)
			if err != nil {
				return nil
			}
			s.idx.Items[name] = it
			changed = true
			return nil
		})
	}

	for name, it := range s.idx.Items {
		if !seen[name] && !it.Missing {
			it.Missing = true
			changed = true
			s.log(logEntry{Action: "missing", Item: name})
		}
	}

	if changed {
		// Any change found on disk, including outside the app, makes an older
		// passing check stale.
		s.idx.Rev++
		s.saveIndex()
	}
	return nil
}

func ignoreName(n string) bool {
	if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "~$") {
		return true
	}
	if n == "" {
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

// readItem reads a flat item in items\. Kept for tests and small helpers.
func (s *Store) readItem(name string, info os.FileInfo, old *Item) (*Item, error) {
	return s.readItemAt(name, filepath.Join(s.items, name), info, old, nil, false)
}

func (s *Store) readItemAt(name, p string, info os.FileInfo, old *Item, proj *Project, isRule bool) (*Item, error) {
	it := &Item{Name: name, Path: p, Size: info.Size(), Mod: info.ModTime().UnixMilli()}
	flat := proj == nil && !isRule

	if info.Size() > maxReadBytes {
		it.Note = "larger than 8 MB. Counted, not read."
		if old != nil {
			it.Labels = old.Labels
		} else if proj != nil {
			it.Labels = Labels{Project: proj.Name, Kind: guessKind(name)}
		}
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
	// Project files change outside the app all the time (an editor or git), so
	// they are indexed quietly; only notes in items\ get an Undo step for it.
	if flat && old != nil && old.Hash != "" && old.Hash != it.Hash {
		if sh, err := os.ReadFile(filepath.Join(s.shadow, name)); err == nil && hashBytes(sh) == old.Hash {
			if ver, err := s.writeVersion(name, sh, "external"); err == nil {
				s.log(logEntry{Action: "external-edit", Item: name, Version: ver})
				s.pushUndo(undoStep{Kind: "external", Item: name, Ver: ver, Label: "outside edit of " + name})
			}
		}
	}
	if flat {
		s.writeShadow(name, raw)
	}

	body, note := decodeText(raw)
	it.Writable = note == ""
	if proj != nil {
		// Project files keep their labels in the index only. A new file gets
		// the project name and a kind from its extension.
		it.Header = false
		it.Text = note == ""
		if old != nil && (old.Labels.Project != "" || old.Labels.Kind != "") {
			it.Labels = old.Labels
			if it.Labels.Project == "" {
				it.Labels.Project = proj.Name
			}
		} else {
			it.Labels = Labels{Project: proj.Name, Kind: guessKind(name)}
		}
		if old != nil {
			it.Reviewed = old.Reviewed
			it.NeedsReview = old.NeedsReview
			it.NeedsWhy = old.NeedsWhy
		}
		if note != "" {
			it.Note = note
			it.Writable = false
			return it, nil
		}
		it.Line = firstLine(body)
		return it, nil
	}
	if isRule {
		it.Header = false
		it.Text = note == ""
		if old != nil {
			it.Labels = old.Labels
			it.Reviewed = old.Reviewed
			it.NeedsReview = old.NeedsReview
			it.NeedsWhy = old.NeedsWhy
		} else {
			it.Labels = Labels{Kind: "doc", Stage: "agreed"}
		}
		if note != "" {
			it.Note = note
			return it, nil
		}
		it.Line = firstLine(body)
		return it, nil
	}

	// Flat notes in items\.
	it.Text = note == ""
	if note != "" {
		it.Note = note
		it.Writable = false
		if old != nil {
			it.Labels = old.Labels
		}
		return it, nil
	}

	h := parseHeader(body)
	it.Header = h.has
	if h.has {
		it.Labels = h.labels
	} else if old != nil && !old.Labels.IsEmpty() {
		// The header was removed outside the app. Do not lose the labels.
		it.Labels = old.Labels
		it.Note = "header missing. Labels kept from the app index."
	}
	if old != nil {
		it.Reviewed = old.Reviewed
		it.NeedsReview = old.NeedsReview
		it.NeedsWhy = old.NeedsWhy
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
