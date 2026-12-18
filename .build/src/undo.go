package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func (s *Store) loadUndo() []undoStep {
	var d undoDoc
	b, err := os.ReadFile(s.undoPath)
	if err != nil || json.Unmarshal(b, &d) != nil {
		return nil
	}
	if len(d.Steps) > undoLimit {
		d.Steps = d.Steps[len(d.Steps)-undoLimit:]
	}
	return d.Steps
}

func (s *Store) saveUndo() {
	b, err := json.MarshalIndent(undoDoc{Steps: s.undo}, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.undoPath, b, 0o644)
}

func (s *Store) pushUndo(st undoStep) {
	if s.mgr != nil {
		s.mgr.pushStep(s, st)
		return
	}
	st.At = now()
	s.undo = append(s.undo, st)
	if len(s.undo) > undoLimit {
		s.undo = s.undo[len(s.undo)-undoLimit:]
	}
	s.saveUndo()
}

func (s *Store) Undo() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for len(s.undo) > 0 {
		st := s.undo[len(s.undo)-1]
		// Take the step off first. Running it can scan the folder, and a scan
		// can push a new outside-edit step; that step must stay on the list.
		s.undo = s.undo[:len(s.undo)-1]
		err := s.runUndoStep(st)
		if err == nil {
			s.saveUndo()
			return st.Item, nil
		}
		if errors.Is(err, errNoItem) || errors.Is(err, errStaleStep) {
			// Drop the stale step, but touch nothing else: one press must undo
			// one change, never an older one the button did not name.
			s.saveUndo()
			return "", fmt.Errorf("%s can no longer be undone. Nothing else was touched", undoText(st))
		}
		// A real error: keep the step, so the change is not lost from the list.
		s.undo = append(s.undo, st)
		s.saveUndo()
		return "", err
	}
	s.saveUndo()
	return "", errors.New("nothing to undo")
}

func (s *Store) runUndoStep(st undoStep) error {
	switch st.Kind {
	case "label":
		_, err := s.applyLabels(st.Item, st.Before, "undo", "me")
		return err
	case "delete":
		return s.restoreDeleted(st.Item, st.Ver, st.Plan)
	case "file", "create":
		return s.undoFile(st.Item)
	case "edit", "external":
		return s.restoreVersion(st.Item, st.Ver)
	case "snapshot":
		// Put back both the text and the labels saved before a run revert.
		if st.Ver == "" {
			return errStaleStep
		}
		if err := s.restoreVersion(st.Item, st.Ver); err != nil {
			return err
		}
		_, err := s.applyLabels(st.Item, st.Before, "undo", "me")
		return err
	case "plan":
		return s.undoPlanStep(st)
	case "plan-create":
		return s.undoPlanCreate(st.Item)
	case "plan-remove":
		return s.undoPlanRemove(st)
	}
	return errStaleStep
}

// Forget removes an item whose file is already gone. It never removes a file.
func (s *Store) Forget(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	it := s.idx.Items[name]
	if it == nil {
		return errNoItem
	}
	if !it.Missing {
		return errors.New("this file is still on disk. The app never removes a file")
	}
	delete(s.idx.Items, name)
	delete(s.idx.Plans, name)
	s.dropUndoFor(name)
	s.saveIndex()
	_ = os.Remove(filepath.Join(s.shadow, name))
	s.log(logEntry{Who: "me", Action: "forget", Item: name})
	return nil
}

func (s *Store) dropUndoFor(name string) {
	kept := s.undo[:0]
	for _, st := range s.undo {
		if st.Item != name {
			kept = append(kept, st)
		}
	}
	s.undo = kept
	s.saveUndo()
}

// undoFile removes a note that was filed, after keeping a full copy.
func (s *Store) undoFile(name string) error {
	if s.idx.Items[name] == nil {
		return errStaleStep
	}
	p := s.pathLocked(name)
	if p == "" {
		return errStaleStep
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return errStaleStep
	}
	ver, err := s.writeVersion(name, raw, "undo-file")
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	delete(s.idx.Items, name)
	_ = os.Remove(filepath.Join(s.shadow, name))
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "undo-file", Item: name, Version: ver})
	return nil
}

// undoPlanStep puts the whole plan record back to the copy in the step. The
// step is popped in order, so no later change is overwritten.
func (s *Store) undoPlanStep(st undoStep) error {
	if st.Plan == nil {
		return errStaleStep
	}
	if s.idx.Items[st.Item] == nil {
		return errNoItem
	}
	s.idx.Plans[st.Item] = clonePlan(st.Plan)
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "undo-plan", Item: st.Item, Note: st.Label})
	return nil
}

// undoPlanCreate takes back a plan the app made: the note goes (a full copy is
// kept first) and the record with it.
func (s *Store) undoPlanCreate(name string) error {
	if s.idx.Items[name] == nil {
		return errNoItem
	}
	p := s.pathLocked(name)
	if p == "" {
		return errStaleStep
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return errStaleStep
	}
	ver, err := s.writeVersion(name, raw, "undo-plan-create")
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	delete(s.idx.Items, name)
	delete(s.idx.Plans, name)
	_ = os.Remove(filepath.Join(s.shadow, name))
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "undo-plan-create", Item: name, Version: ver})
	return s.scanLocked()
}

// undoPlanRemove puts the plan record and the plan label back. The note never
// left the folder, so its text is not touched.
func (s *Store) undoPlanRemove(st undoStep) error {
	if st.Plan == nil {
		return errStaleStep
	}
	if s.idx.Items[st.Item] == nil {
		return errNoItem
	}
	if _, err := s.applyLabels(st.Item, st.Before, "undo", "me"); err != nil {
		return err
	}
	s.idx.Plans[st.Item] = clonePlan(st.Plan)
	s.saveIndex()
	s.log(logEntry{Who: "me", Action: "undo-plan-remove", Item: st.Item, Note: st.Label})
	return nil
}

// undoText says in words what one press of Undo will put back.
func undoText(st undoStep) string {
	if st.Label != "" {
		return st.Label
	}
	switch st.Kind {
	case "label":
		return "labels of " + st.Item
	case "edit", "external":
		return "text of " + st.Item
	case "snapshot":
		return "text and labels of " + st.Item
	case "delete":
		return "delete of " + st.Item
	case "file":
		return "new item " + st.Item
	case "plan-create":
		return "new plan " + st.Item
	}
	return st.Item
}
