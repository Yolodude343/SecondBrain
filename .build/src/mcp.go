package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// rpcMsg is one line of the MCP protocol: JSON-RPC 2.0 without a length header.
type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// toolRunner is a store or the folder manager. The manager routes a call to
// the folder named in its arguments, or to the active folder.
type toolRunner interface {
	CallTool(name string, args json.RawMessage) (string, bool)
}

// mcpServe reads requests from stdin and writes answers to stdout. It never
// writes anything else to stdout: the agent owns that pipe.
func mcpServe(st toolRunner, proxyPort int, version string) {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 1<<16), 32<<20)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()

	for in.Scan() {
		line := bytes.TrimSpace(in.Bytes())
		if len(line) == 0 {
			continue
		}
		var req rpcMsg
		if err := json.Unmarshal(line, &req); err != nil {
			writeRPC(out, nil, nil, &rpcError{-32700, "bad JSON"})
			continue
		}
		hasID := len(req.ID) > 0 && string(req.ID) != "null"

		switch req.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(req.Params, &p)
			v := p.ProtocolVersion
			if v == "" {
				v = "2024-11-05"
			}
			if hasID {
				writeRPC(out, req.ID, map[string]any{
					"protocolVersion": v,
					"capabilities":    map[string]any{"tools": map[string]any{}},
					"serverInfo":      map[string]any{"name": "second-brain", "version": version},
				}, nil)
			}
		case "notifications/initialized", "initialized":
			// No reply for a notification.
		case "ping":
			if hasID {
				writeRPC(out, req.ID, map[string]any{}, nil)
			}
		case "tools/list":
			if hasID {
				writeRPC(out, req.ID, map[string]any{"tools": toolList()}, nil)
			}
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				writeRPC(out, req.ID, nil, &rpcError{-32602, "bad tool call: " + err.Error()})
				continue
			}
			text, isErr, err := mcpCall(st, proxyPort, p.Name, p.Arguments)
			if err != nil {
				writeRPC(out, req.ID, nil, &rpcError{-32603, err.Error()})
				continue
			}
			if hasID {
				writeRPC(out, req.ID, map[string]any{
					"content": []map[string]any{{"type": "text", "text": text}},
					"isError": isErr,
				}, nil)
			}
		default:
			if hasID {
				writeRPC(out, req.ID, nil, &rpcError{-32601, "no method " + req.Method})
			}
		}
	}
	if err := in.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "Second Brain MCP: stdin:", err)
	}
}

func writeRPC(w *bufio.Writer, id json.RawMessage, result any, e *rpcError) {
	m := map[string]any{"jsonrpc": "2.0"}
	if len(id) > 0 {
		m["id"] = id
	}
	if e != nil {
		m["error"] = e
	} else {
		m["result"] = result
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	_, _ = w.Write(b)
	_ = w.WriteByte('\n')
	_ = w.Flush()
}

// mcpCall runs in this process, or asks the copy that already owns the folder.
func mcpCall(st toolRunner, port int, name string, args json.RawMessage) (string, bool, error) {
	if st != nil {
		t, e := st.CallTool(name, args)
		return t, e, nil
	}
	return callRemote(port, name, args)
}

// checkRunning stops the agent door when the open copy is an older build, or
// serves a different folder. Answering from the wrong folder would give the
// agent notes from another project with no error at all.
func checkRunning(port int, folder, version string) error {
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
	if err != nil {
		return fmt.Errorf("the copy on port %d did not answer: %w", port, err)
	}
	var ping map[string]string
	err = json.NewDecoder(resp.Body).Decode(&ping)
	_ = resp.Body.Close()
	if err != nil || ping["app"] != "secondbrain" {
		return fmt.Errorf("the copy on port %d is not this app", port)
	}
	if ping["version"] != version {
		return fmt.Errorf("the copy that is open is version %s, this build is %s. Close that copy (quit and reopen the app), then try again", ping["version"], version)
	}
	if folder == "" {
		return nil
	}
	resp2, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/state", port))
	if err != nil {
		return nil
	}
	defer resp2.Body.Close()
	var st struct {
		Folder  string `json:"folder"`
		Folders []struct {
			Path string `json:"path"`
		} `json:"folders"`
	}
	if json.NewDecoder(resp2.Body).Decode(&st) != nil || st.Folder == "" {
		return nil
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return nil
	}
	if strings.EqualFold(filepath.Clean(abs), filepath.Clean(st.Folder)) {
		return nil
	}
	for _, f := range st.Folders {
		if strings.EqualFold(filepath.Clean(abs), filepath.Clean(f.Path)) {
			return nil
		}
	}
	return fmt.Errorf("the open copy lists neither %s nor that folder. Add the folder in Settings, or start the app with --folder %s", abs, abs)
}

func callRemote(port int, name string, args json.RawMessage) (string, bool, error) {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	body, err := json.Marshal(map[string]any{"name": name, "args": args})
	if err != nil {
		return "", true, err
	}
	c := &http.Client{Timeout: 120 * time.Second}
	resp, err := c.Post(fmt.Sprintf("http://127.0.0.1:%d/api/tool", port), "application/json", bytes.NewReader(body))
	if err != nil {
		return "", true, fmt.Errorf("the app on port %d did not answer: %w", port, err)
	}
	defer resp.Body.Close()
	var r struct {
		Result  string `json:"result"`
		IsError bool   `json:"isError"`
		Error   string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", true, err
	}
	if r.Error != "" {
		return r.Error, true, nil
	}
	return r.Result, r.IsError, nil
}

// runMCP starts the agent door. Only one process may write the folder, so when
// a copy already runs, tool calls are sent to it instead of opening the store.
func runMCP(base, folder string, pref int, version string) {
	pauseOnError = false
	if port := findRunning(); port != 0 {
		if err := checkRunning(port, folder, version); err != nil {
			fatal(err)
		}
		fmt.Fprintln(os.Stderr, "Second Brain: a copy already runs. Tool calls go to port", port)
		mcpServe(nil, port, version)
		return
	}
	l, p, err := listen(pref)
	if err != nil {
		if errors.Is(err, errRunning) {
			if err := checkRunning(p, folder, version); err != nil {
				fatal(err)
			}
			mcpServe(nil, p, version)
			return
		}
		fatal(err)
	}
	mgr, err := NewManager(base, folder)
	if err != nil {
		_ = l.Close()
		fatal(err)
	}
	defer mgr.Close()
	go func() {
		t := time.NewTicker(time.Second)
		for range t.C {
			if err := mgr.ScanAll(); err != nil {
				fmt.Fprintln(os.Stderr, "scan:", err)
			}
		}
	}()
	srv := &http.Server{Handler: (&app{mgr: mgr}).routes(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "server:", err)
		}
	}()
	fmt.Fprintf(os.Stderr, "Second Brain MCP on stdio. Page: http://127.0.0.1:%d/\n", p)
	mcpServe(mgr, 0, version)
	_ = srv.Close()
}
