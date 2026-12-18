package main

import (
	"errors"
	"net/http"
)

func (a *app) activeStore(w http.ResponseWriter) *Store {
	st := a.mgr.Active()
	if st == nil {
		writeErr(w, errors.New("no workspace is open"))
		return nil
	}
	return st
}

func (a *app) projectAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	name, err := st.AddProject(req.Path, req.Name)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": name})
}

func (a *app) projectRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	if err := st.RemoveProject(req.Name); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) projectCheckAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Project    string `json:"project"`
		Name       string `json:"name"`
		Command    string `json:"command"`
		TimeoutSec int    `json:"timeoutSec"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	if err := st.AddProjectCheck(req.Project, CheckDef{Name: req.Name, Command: req.Command, TimeoutSec: req.TimeoutSec}); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) projectCheckRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Project string `json:"project"`
		Check   string `json:"check"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	if err := st.RemoveProjectCheck(req.Project, req.Check); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) ruleNew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Title string `json:"title"`
		Text  string `json:"text"`
	}
	if !decodeLimit(w, r, &req, 32<<20) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	name, err := st.CreateRule(req.Title, req.Text)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": name})
}

func (a *app) review(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Name   string `json:"name"`
		On     bool   `json:"on"`
		Reason string `json:"reason"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	var err error
	if req.On {
		err = st.FlagNeedsReview(req.Name, req.Reason, "me")
	} else {
		err = st.MarkReviewed(req.Name)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) runs(w http.ResponseWriter, r *http.Request) {
	st := a.activeStore(w)
	if st == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": st.AgentRuns(30)})
}

func (a *app) runsDiff(w http.ResponseWriter, r *http.Request) {
	st := a.activeStore(w)
	if st == nil {
		return
	}
	v, err := st.RunDiff(r.URL.Query().Get("session"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": v})
}

func (a *app) runsRevert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Session string `json:"session"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	msg, err := st.RevertRun(req.Session)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (a *app) runsReview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Session string `json:"session"`
		Verdict string `json:"verdict"`
		Note    string `json:"note"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	msg, err := st.ReviewRun(req.Session, req.Verdict, req.Note)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (a *app) connect(w http.ResponseWriter, r *http.Request) {
	st := a.activeStore(w)
	if st == nil {
		return
	}
	writeJSON(w, http.StatusOK, st.ConnectInfo(r.URL.Query().Get("project")))
}

func (a *app) connectWrite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Client  string `json:"client"`
		Project string `json:"project"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := a.activeStore(w)
	if st == nil {
		return
	}
	info := st.ConnectInfo(req.Project)
	path, err := WriteMCPConfig(req.Client, req.Project, st.root, info.Exe)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path})
}

func (a *app) connectTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Project string `json:"project"`
	}
	if !decode(w, r, &req) {
		return
	}
	text, err := a.mgr.TestConnect(req.Project)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": text})
}
