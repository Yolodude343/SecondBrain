package main

import (
	"encoding/json"
	"errors"
	"net/http"
)

var errMethod = errors.New("use POST")

type app struct {
	store *Store
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ping", a.ping)
	mux.HandleFunc("/api/state", a.state)
	mux.HandleFunc("/api/item", a.item)
	mux.HandleFunc("/api/label", a.label)
	mux.HandleFunc("/api/undo", a.undo)
	mux.HandleFunc("/api/rescan", a.rescan)
	mux.HandleFunc("/api/list/add", a.addList)
	mux.HandleFunc("/api/forget", a.forget)
	mux.HandleFunc("/api/delete", a.delete)
	mux.HandleFunc("/api/folder", a.folder)
	mux.HandleFunc("/api/archive", a.archive)
	mux.HandleFunc("/api/versions", a.versions)
	mux.HandleFunc("/api/restore", a.restore)
	mux.HandleFunc("/api/theme", a.theme)
	mux.HandleFunc("/api/tool", a.tool)
	mux.HandleFunc("/", a.handlePage)
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		writeErr(w, err)
		return false
	}
	return true
}

func (a *app) ping(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"app": "secondbrain", "version": appVersion})
}

// tool is the agent door for a second process: the stdio MCP copy sends each
// call here, so only one process ever writes the folder.
func (a *app) tool(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	}
	if !decode(w, r, &req) {
		return
	}
	text, isErr := a.store.CallTool(req.Name, req.Args)
	writeJSON(w, http.StatusOK, map[string]any{"result": text, "isError": isErr})
}

func (a *app) state(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.store.State())
}

func (a *app) item(w http.ResponseWriter, r *http.Request) {
	v, err := a.store.ItemView(r.URL.Query().Get("name"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *app) label(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Name   string `json:"name"`
		Labels Labels `json:"labels"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := a.store.SaveLabels(req.Name, req.Labels); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) undo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	item, err := a.store.Undo()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item, "text": a.store.LastUndoText()})
}

func (a *app) rescan(w http.ResponseWriter, r *http.Request) {
	if err := a.store.Scan(); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) addList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		List  string `json:"list"`
		Value string `json:"value"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := a.store.AddList(req.List, req.Value); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) forget(w http.ResponseWriter, r *http.Request) {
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
	if err := a.store.Forget(req.Name); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) delete(w http.ResponseWriter, r *http.Request) {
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
	ver, err := a.store.Delete(req.Name)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": ver})
}

func (a *app) versions(w http.ResponseWriter, r *http.Request) {
	v, err := a.store.Versions(r.URL.Query().Get("name"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": v})
}

func (a *app) restore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Name string `json:"name"`
		File string `json:"file"`
	}
	if !decode(w, r, &req) {
		return
	}
	if _, err := a.store.Restore(req.Name, req.File); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) archive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := a.store.Archive(req.Name, req.On); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) theme(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Theme string `json:"theme"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := a.store.SetTheme(req.Theme); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) folder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if !decode(w, r, &req) {
		return
	}
	root, err := a.store.SetFolder(req.Path)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "folder": root})
}
