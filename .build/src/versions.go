package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func (s *Store) writeVersion(name string, raw []byte, kind string) (string, error) {
	dir := filepath.Join(s.vers, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	stamp := time.Now().Format("20060102-150405.000")
	ext := filepath.Ext(name)
	full := filepath.Join(dir, stamp+"-"+kind+ext)
	for i := 1; i < 100; i++ {
		if _, err := os.Stat(full); os.IsNotExist(err) {
			break
		}
		full = filepath.Join(dir, fmt.Sprintf("%s-%s-%d%s", stamp, kind, i, ext))
	}
	if err := os.WriteFile(full, raw, 0o644); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(s.root, full)
	if err != nil {
		rel = full
	}
	return filepath.ToSlash(rel), nil
}

func (s *Store) writeAtomic(dest string, data []byte) error {
	tmp := filepath.Join(s.app, "tmp", fmt.Sprintf("w-%d.tmp", time.Now().UnixNano()))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	var err error
	for i := 0; i < 5; i++ {
		if err = os.Rename(tmp, dest); err == nil {
			return nil
		}
		time.Sleep(40 * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return err
}

// Delete removes the file from items\ after keeping a full copy in versions\.
// The text is never lost, and Undo can put the file back.
func (s *Store) Delete(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	it := s.idx.Items[name]
	if it == nil {
		return "", errNoItem
	}
	if it.Missing {
		return "", errors.New("this file is already gone. Use Forget to clear it")
	}

	p := s.pathLocked(name)
	if p == "" {
		return "", errNoItem
	}
	raw, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	ver := ""
	if err == nil {
		ver, err = s.writeVersion(name, raw, "delete")
		if err != nil {
			return "", err
		}
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		s.log(logEntry{Who: "me", Action: "delete-failed", Item: name, Version: ver, Note: err.Error()})
		return "", err
	}

	pb := clonePlan(s.idx.Plans[name])
	delete(s.idx.Items, name)
	delete(s.idx.Plans, name)
	_ = os.Remove(filepath.Join(s.shadow, name))
	s.dropUndoFor(name)
	s.idx.Rev++
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "delete", Item: name, Version: ver})
	if ver != "" {
		s.pushUndo(undoStep{Kind: "delete", Item: name, Ver: ver, Plan: pb, Label: "delete of " + name})
	}
	return ver, nil
}

// restoreVersion puts a saved copy back. Undo of an edit goes through here.
func (s *Store) restoreVersion(name, ver string) error {
	if ver == "" {
		return errStaleStep
	}
	raw, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(ver)))
	if err != nil {
		return errStaleStep
	}
	dest := s.pathLocked(name)
	if dest == "" {
		return errStaleStep
	}
	// Trap: never overwrite without a version first. If the file changed since
	// the last scan, keep those bytes too, or an edit typed a second ago is
	// gone. The old copy alone is not enough.
	if cur, err := os.ReadFile(dest); err == nil {
		if it := s.idx.Items[name]; it != nil && it.Hash != "" && hashBytes(cur) != it.Hash {
			if v, err := s.writeVersion(name, cur, "external"); err == nil {
				s.log(logEntry{Who: "me", Action: "before-undo", Item: name, Version: v})
			}
		}
	}
	return s.applyRestored(name, raw, "undo-edit", ver)
}

// applyRestored writes one old copy over the item, tells the index exactly
// what the file is now, and scans. Nothing is saved here: the caller does that.
func (s *Store) applyRestored(name string, raw []byte, action, ver string) error {
	dest := s.pathLocked(name)
	if dest == "" {
		return errStaleStep
	}
	if err := s.writeAtomic(dest, raw); err != nil {
		return err
	}
	if it := s.idx.Items[name]; it != nil {
		if info, err := os.Stat(dest); err == nil {
			it.Size = info.Size()
			it.Mod = info.ModTime().UnixMilli()
			it.Reviewed = info.ModTime().UnixMilli()
		}
		it.Hash = hashBytes(raw)
		it.Line = lineOf(raw)
		it.Missing = false
		it.NeedsReview = false
		it.NeedsWhy = ""
		// Make the index match the bytes that are on disk now, or the next
		// scan sees a change and pushes a fake outside-edit step.
		if body, note := decodeText(raw); note == "" {
			it.Text = true
			it.Writable = true
			if s.headerFileLocked(name) {
				if h := parseHeader(body); h.has {
					it.Header = true
					it.Labels = h.labels
					it.Note = ""
				} else {
					it.Note = "header missing. Labels kept from the app index."
				}
			} else {
				it.Header = false
				it.Note = ""
			}
		} else {
			it.Note = note
			it.Text = false
			it.Writable = false
		}
		s.idx.Rev++
		s.writeShadow(name, raw)
		s.saveIndex()
	}
	s.log(logEntry{Who: "me", Action: action, Item: name, Version: ver, AfterHash: hashBytes(raw)})
	return s.scanLocked()
}

// VersionView is one saved copy of an item.
type VersionView struct {
	File string `json:"file"`
	At   string `json:"at"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
}

// Versions lists the saved copies of one item, newest first.
func (s *Store) Versions(name string) ([]VersionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.idx.Items[name] == nil {
		return nil, errNoItem
	}
	ents, err := os.ReadDir(filepath.Join(s.vers, name))
	if err != nil {
		return []VersionView{}, nil
	}
	out := make([]VersionView, 0, len(ents))
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, versionView(e.Name(), info.Size()))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File > out[j].File })
	if len(out) > 60 {
		out = out[:60]
	}
	return out, nil
}

func versionView(file string, size int64) VersionView {
	v := VersionView{File: file, Size: size}
	base := strings.TrimSuffix(file, filepath.Ext(file))
	parts := strings.SplitN(base, "-", 3)
	if len(parts) == 3 {
		// The stamp is local time, as the folder shows it.
		if t, err := time.ParseInLocation("20060102-150405.000", parts[0]+"-"+parts[1], time.Local); err == nil {
			v.At = t.Format(time.RFC3339)
		}
		v.Kind = parts[2]
	}
	return v
}

// Restore puts a saved copy back. The file it replaces is saved first, so the
// text that was there is never lost, and Undo puts it back.
func (s *Store) Restore(name, file string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.idx.Items[name] == nil {
		return "", errNoItem
	}
	if file == "" || file != filepath.Base(file) || strings.ContainsAny(file, `\/`) {
		return "", errors.New("that is not a saved copy of this item")
	}
	raw, err := os.ReadFile(filepath.Join(s.vers, name, file))
	if err != nil {
		return "", errors.New("there is no saved copy with that name")
	}
	p := s.pathLocked(name)
	if p == "" {
		return "", errNoItem
	}
	before := ""
	if cur, err := os.ReadFile(p); err == nil {
		if before, err = s.writeVersion(name, cur, "before-restore"); err != nil {
			return "", err
		}
	}
	rel := "app/.versions/" + name + "/" + file
	if err := s.applyRestored(name, raw, "restore-version", rel); err != nil {
		return "", err
	}
	if before != "" {
		s.pushUndo(undoStep{Kind: "edit", Item: name, Ver: before, Label: "restore of " + name})
	} else {
		// The file was gone, so the way back is to remove it again.
		s.pushUndo(undoStep{Kind: "file", Item: name, Label: "restore of " + name})
	}
	return file, nil
}

func (s *Store) restoreDeleted(name, ver string, pb *Plan) error {
	if ver == "" {
		return errStaleStep
	}
	raw, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(ver)))
	if err != nil {
		return errStaleStep
	}
	dest := s.pathLocked(name)
	if dest == "" {
		return errStaleStep
	}
	if _, err := os.Stat(dest); err == nil {
		return errStaleStep
	}
	if err := s.writeAtomic(dest, raw); err != nil {
		return err
	}
	s.idx.Rev++
	s.log(logEntry{Who: "me", Action: "restore", Item: name, Version: ver})
	if err := s.scanLocked(); err != nil {
		return err
	}
	// A plan note carries its tasks in the index. Undo of a delete must put
	// the tasks back too, or they are lost with the file.
	if pb != nil {
		s.idx.Plans[name] = clonePlan(pb)
		s.saveIndex()
	}
	return nil
}
