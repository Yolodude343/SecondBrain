package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errMethod = errors.New("use POST")

type app struct {
	mgr *Manager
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
	mux.HandleFunc("/api/folders", a.folders)
	mux.HandleFunc("/api/folder/add", a.folderAdd)
	mux.HandleFunc("/api/folder/forget", a.folderForget)
	mux.HandleFunc("/api/folder/rename", a.folderRename)
	mux.HandleFunc("/api/folder/active", a.folderActive)
	mux.HandleFunc("/api/reveal", a.reveal)
	mux.HandleFunc("/api/archive", a.archive)
	mux.HandleFunc("/api/versions", a.versions)
	mux.HandleFunc("/api/restore", a.restore)
	mux.HandleFunc("/api/theme", a.theme)
	mux.HandleFunc("/api/drop", a.drop)
	mux.HandleFunc("/api/update", a.update)
	mux.HandleFunc("/api/new", a.newNote)
	mux.HandleFunc("/api/search", a.search)
	mux.HandleFunc("/api/config", a.config)
	mux.HandleFunc("/api/plan/dismiss", a.planDismiss)
	mux.HandleFunc("/api/plan/new", a.planNew)
	mux.HandleFunc("/api/plan/remove", a.planRemove)
	mux.HandleFunc("/api/backup", a.backup)
	mux.HandleFunc("/api/health", a.health)
	mux.HandleFunc("/api/events", a.events)
	mux.HandleFunc("/api/tool", a.tool)
	mux.HandleFunc("/api/project/add", a.projectAdd)
	mux.HandleFunc("/api/project/remove", a.projectRemove)
	mux.HandleFunc("/api/project/check/add", a.projectCheckAdd)
	mux.HandleFunc("/api/project/check/remove", a.projectCheckRemove)
	mux.HandleFunc("/api/rule/new", a.ruleNew)
	mux.HandleFunc("/api/review", a.review)
	mux.HandleFunc("/api/runs", a.runs)
	mux.HandleFunc("/api/runs/diff", a.runsDiff)
	mux.HandleFunc("/api/runs/revert", a.runsRevert)
	mux.HandleFunc("/api/runs/review", a.runsReview)
	mux.HandleFunc("/api/connect", a.connect)
	mux.HandleFunc("/api/connect/write", a.connectWrite)
	mux.HandleFunc("/api/connect/test", a.connectTest)
	mux.Handle("/ui/", uiHandler())
	mux.HandleFunc("/", a.handlePage)
	return localOnly(mux)
}

// localOnly is the request boundary. The app must answer only a page that
// runs on this computer: a Host allowlist stops DNS rebinding, and the Origin
// and Sec-Fetch-Site checks stop another website from writing to the brain.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		switch strings.ToLower(host) {
		case "127.0.0.1", "localhost", "::1":
		default:
			http.Error(w, "this app answers on localhost only", http.StatusForbidden)
			return
		}
		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "cross-site request refused", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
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
	return decodeLimit(w, r, v, 1<<20)
}

func decodeLimit(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, max)).Decode(v); err != nil {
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
		Name    string          `json:"name"`
		Args    json.RawMessage `json:"args"`
		Who     string          `json:"who"`
		Scope   string          `json:"scope"`
		Session string          `json:"session"`
	}
	if !decodeLimit(w, r, &req, 32<<20) {
		return
	}
	if strings.TrimSpace(req.Scope) != "" {
		// A scoped door is always an agent, never the page.
		req.Who = "agent"
	}
	text, isErr := a.mgr.CallToolCtx(req.Name, req.Args, AgentCtx{Who: req.Who, Scope: req.Scope, Session: req.Session})
	writeJSON(w, http.StatusOK, map[string]any{"result": text, "isError": isErr})
}

func (a *app) state(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.mgr.State())
}

func (a *app) item(w http.ResponseWriter, r *http.Request) {
	v, err := a.mgr.Active().ItemView(r.URL.Query().Get("name"))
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
	if err := a.mgr.Active().SaveLabels(req.Name, req.Labels); err != nil {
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
	item, err := a.mgr.Undo()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
}

func (a *app) rescan(w http.ResponseWriter, r *http.Request) {
	if err := a.mgr.ScanAll(); err != nil {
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
	if err := a.mgr.AddList(req.List, req.Value); err != nil {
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
	if err := a.mgr.Active().Forget(req.Name); err != nil {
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
	ver, err := a.mgr.Active().Delete(req.Name)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": ver})
}

func (a *app) versions(w http.ResponseWriter, r *http.Request) {
	v, err := a.mgr.Active().Versions(r.URL.Query().Get("name"))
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
	if _, err := a.mgr.Active().Restore(req.Name, req.File); err != nil {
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
	if err := a.mgr.Active().Archive(req.Name, req.On); err != nil {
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
	if err := a.mgr.SetTheme(req.Theme); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) reveal(w http.ResponseWriter, r *http.Request) {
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
	v, err := a.mgr.Active().ItemView(req.Name)
	if err != nil {
		writeErr(w, err)
		return
	}
	if v.Missing {
		writeErr(w, errors.New("the file is gone from the folder"))
		return
	}
	if err := revealPath(v.Path); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) folders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"folders": a.mgr.Folders(), "active": a.mgr.ActivePath()})
}

func (a *app) folderAdd(w http.ResponseWriter, r *http.Request) {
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
	path, err := a.mgr.AddFolder(req.Path, req.Name)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "folder": path})
}

func (a *app) folderForget(w http.ResponseWriter, r *http.Request) {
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
	if err := a.mgr.ForgetFolder(req.Path); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) folderRename(w http.ResponseWriter, r *http.Request) {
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
	if err := a.mgr.RenameFolder(req.Path, req.Name); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) folderActive(w http.ResponseWriter, r *http.Request) {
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
	if err := a.mgr.SetActive(req.Path); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// drop takes files from the page and writes each one as a new item. It copies
// the bytes; it never moves or removes the file the person dragged.
func (a *app) drop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	// 20 files at 8 MB each, plus multipart overhead.
	r.Body = http.MaxBytesReader(w, r.Body, 20*maxReadBytes+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, fmt.Errorf("could not read the drop: %w", err))
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		writeErr(w, errors.New("no files in the drop"))
		return
	}
	if len(files) > 20 {
		writeErr(w, errors.New("drop 20 files at a time at most"))
		return
	}
	for _, fh := range files {
		if fh.Size > maxReadBytes {
			writeErr(w, fmt.Errorf("%s is %.1f MB. The limit is 8 MB", fh.Filename, float64(fh.Size)/(1<<20)))
			return
		}
	}
	out := make([]string, 0, len(files))
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			writeErr(w, err)
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, maxReadBytes+1))
		_ = f.Close()
		if err != nil {
			writeErr(w, err)
			return
		}
		if len(data) > maxReadBytes {
			writeErr(w, fmt.Errorf("%s is larger than 8 MB", fh.Filename))
			return
		}
		name, err := a.mgr.Active().CreateItem(fh.Filename, data)
		if err != nil {
			writeErr(w, err)
			return
		}
		out = append(out, name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": out})
}

func (a *app) update(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Name string `json:"name"`
		Text string `json:"text"`
		Hash string `json:"hash"`
	}
	if !decodeLimit(w, r, &req, 32<<20) {
		return
	}
	if err := a.mgr.Active().UpdateText(req.Name, req.Text, req.Hash); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) newNote(w http.ResponseWriter, r *http.Request) {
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
	name, err := a.mgr.Active().CreateNote(req.Title, req.Text)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": name})
}

func (a *app) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	writeJSON(w, http.StatusOK, map[string]any{"hits": a.mgr.Active().Search(q, 50)})
}

func (a *app) config(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Cap      int    `json:"cap"`
		HideDone *bool  `json:"hideDone"`
		Theme    string `json:"theme"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := a.mgr.SetConfig(req.Cap, req.HideDone, req.Theme); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) planDismiss(w http.ResponseWriter, r *http.Request) {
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
	if err := a.mgr.Active().DismissPlan(req.Name, req.On); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) planNew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	var req struct {
		Title   string `json:"title"`
		Project string `json:"project"`
	}
	if !decode(w, r, &req) {
		return
	}
	name, err := a.mgr.Active().CreatePlan(req.Title, req.Project)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": name})
}

func (a *app) planRemove(w http.ResponseWriter, r *http.Request) {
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
	if err := a.mgr.Active().RemovePlan(req.Name); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) backup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errMethod)
		return
	}
	path, err := a.mgr.BackupAll()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path})
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"rows": a.mgr.Health()})
}

// events keeps the page current without a poll. A write sends one line; the
// page then reads /api/state once. The 2 s poll is the fallback.
func (a *app) events(w http.ResponseWriter, r *http.Request) {
	f, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, errors.New("streaming is not available"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch := a.mgr.Hub().Subscribe()
	defer a.mgr.Hub().Unsubscribe(ch)
	fmt.Fprint(w, "retry: 3000\n\n")
	f.Flush()
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			fmt.Fprint(w, ": ping\n\n")
			f.Flush()
		case ev := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", ev)
			f.Flush()
		}
	}
}
