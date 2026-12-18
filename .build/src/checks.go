package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type checkRunResult struct {
	Project    string `json:"project"`
	Check      string `json:"check"`
	Command    string `json:"command"`
	Exit       int    `json:"exit"`
	TimedOut   bool   `json:"timedOut,omitempty"`
	DurationMs int    `json:"durationMs"`
	Rev        int    `json:"revision"`
	Log        string `json:"log,omitempty"`
	Output     string `json:"output"`
	Error      string `json:"error,omitempty"`
}

// runCheck runs one allowlisted command for a project. It never holds the
// store lock while the command runs, so the page stays live.
func (s *Store) runCheck(ctx AgentCtx, args json.RawMessage) (string, bool) {
	var a struct {
		Project string `json:"project"`
		Check   string `json:"check"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "bad arguments: " + err.Error(), true
	}
	who := ctx.Who
	if who != "me" {
		who = "agent"
	}
	a.Project = strings.TrimSpace(a.Project)
	a.Check = strings.TrimSpace(a.Check)
	if ctx.Scope != "" {
		if a.Project != "" && !strings.EqualFold(a.Project, ctx.Scope) {
			return "refused: " + a.Project + " is outside your project scope (" + ctx.Scope + ").", true
		}
		a.Project = ctx.Scope
	}

	s.mu.Lock()
	if a.Project == "" {
		s.mu.Unlock()
		return "give the project name. get_scope or list_projects show it.", true
	}
	p := s.projectByNameLocked(a.Project)
	if p == nil {
		s.mu.Unlock()
		return "no project called \"" + a.Project + "\". Add it in Settings first.", true
	}
	projName, projPath := p.Name, p.Path
	var check *CheckDef
	for i := range p.Checks {
		if strings.EqualFold(p.Checks[i].Name, a.Check) {
			check = &p.Checks[i]
			break
		}
	}
	if check == nil {
		names := make([]string, 0, len(p.Checks))
		for _, c := range p.Checks {
			names = append(names, c.Name)
		}
		s.mu.Unlock()
		if len(names) == 0 {
			return "project " + p.Name + " has no checks yet. Add an allowlisted check in Settings.", true
		}
		return "no check called \"" + a.Check + "\" in project " + p.Name + ". Allowed: " + strings.Join(names, ", "), true
	}
	def := *check
	rev := s.idx.Rev
	s.mu.Unlock()

	if st, err := os.Stat(projPath); err != nil || !st.IsDir() {
		return "the project folder is not on disk: " + projPath, true
	}
	timeout := def.TimeoutSec
	if timeout <= 0 {
		timeout = defaultCheckTimeout
	}
	if timeout > maxCheckTimeout {
		timeout = maxCheckTimeout
	}
	start := time.Now()
	cctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(cctx, "cmd.exe", "/C", def.Command)
	} else {
		cmd = exec.CommandContext(cctx, "/bin/sh", "-c", def.Command)
	}
	cmd.Dir = projPath

	dir := filepath.Join(s.app, "checks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "could not make the check folder: " + err.Error(), true
	}
	logName := time.Now().Format("20060102-150405.000") + "-" + slugName(def.Name) + ".log"
	logRel := "app/checks/" + logName
	logFull := filepath.Join(dir, logName)
	lf, err := os.Create(logFull)
	if err != nil {
		return "could not make the check log: " + err.Error(), true
	}
	cmd.Stdout = lf
	cmd.Stderr = lf
	cmd.Stdin = nil
	runErr := cmd.Run()
	timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded)
	_ = lf.Close()

	exit := 0
	errText := ""
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exit = ee.ExitCode()
		} else if timedOut {
			exit = -1
		} else {
			exit = -1
			errText = runErr.Error()
		}
	}
	if timedOut {
		exit = -1
		errText = fmt.Sprintf("timed out after %d s", timeout)
	}
	dur := int(time.Since(start).Milliseconds())

	// Read the tail of the output for the result.
	tail := ""
	if info, err := os.Stat(logFull); err == nil && info.Size() > 0 {
		f, err := os.Open(logFull)
		if err == nil {
			startAt := info.Size() - maxCheckOutput
			if startAt < 0 {
				startAt = 0
			}
			_, _ = f.Seek(startAt, io.SeekStart)
			b, _ := io.ReadAll(io.LimitReader(f, maxCheckOutput))
			_ = f.Close()
			tail = strings.ToValidUTF8(string(b), "")
			if startAt > 0 {
				tail = "…" + tail
			}
		}
	}

	s.mu.Lock()
	s.log(logEntry{
		Who: who, Action: "check", Project: projName, Check: def.Name, Exit: &exit, Rev: rev,
		DurationMs: dur, Session: ctx.Session, Scope: ctx.Scope, Note: def.Command,
	})
	s.mu.Unlock()

	status := "passed"
	if exit != 0 {
		status = "failed"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "check: %s\nproject: %s\nstatus: %s\nexit: %d\nrevision: %d\nduration: %d ms\n", def.Name, projName, status, exit, rev, dur)
	if errText != "" {
		b.WriteString("error: " + errText + "\n")
	}
	b.WriteString("log: " + logRel + "\n")
	if tail != "" {
		b.WriteString("--- output (tail) ---\n")
		b.WriteString(tail)
		if !strings.HasSuffix(tail, "\n") {
			b.WriteString("\n")
		}
	} else {
		b.WriteString("--- no output ---\n")
	}
	return b.String(), false
}

// listChecksForScope returns the checks for one project, or all projects.
func (s *Store) listChecksForScope(scope string) []ProjectView {
	views := s.projectViewsLocked()
	if scope == "" {
		return views
	}
	out := make([]ProjectView, 0, 1)
	for _, v := range views {
		if strings.EqualFold(v.Name, scope) {
			out = append(out, v)
		}
	}
	return out
}
