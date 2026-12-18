package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

var errRunning = errors.New("already running")

// appVersion is the one version string. The agent door refuses to send calls
// to a copy that reports another version, so a stale copy cannot answer for
// this build.
const appVersion = "4.0.1"

func main() {
	noOpen := flag.Bool("no-open", false, "do not open a window or the browser")
	folder := flag.String("folder", "", "add this data folder to the list and make it active")
	port := flag.Int("port", 0, "port to use (default: 7777)")
	mcp := flag.Bool("mcp", false, "answer MCP on stdin and stdout")
	scope := flag.String("scope", "", "with --mcp: limit the agent to one project name plus the read-only global rules")
	browser := flag.Bool("browser", false, "open the page in the browser instead of the app window")
	flag.Parse()

	guiMode = !*noOpen && !*browser
	pauseOnError = !*noOpen && !guiMode

	base, err := exeDir()
	if err != nil {
		fatal(err)
	}
	cfgPath := filepath.Join(base, "app", "config.json")

	pref := *port
	if pref == 0 {
		if cfg, err := loadConfig(cfgPath); err == nil && cfg.Port != 0 {
			pref = cfg.Port
		} else {
			pref = 7777
		}
	}

	// --mcp: the agent door. It starts the page too, so one process owns the
	// folder. When a copy already runs, tool calls go to that copy.
	if *mcp {
		runMCP(base, *folder, pref, appVersion, *scope)
		return
	}

	// Look for a copy that already runs, before anything touches the index.
	if running := findRunning(); running != 0 {
		u := fmt.Sprintf("http://127.0.0.1:%d/", running)
		fmt.Println("Second Brain is already running at", u)
		if !*noOpen {
			if *browser {
				openBrowser(u)
			} else if err := openAppWindow(u, nil); err != nil {
				openBrowser(u)
			}
		}
		return
	}

	// Bind before Open: a second copy must never write the index.
	l, p, err := listen(pref)
	if err != nil {
		if errors.Is(err, errRunning) {
			u := fmt.Sprintf("http://127.0.0.1:%d/", p)
			fmt.Println("Second Brain is already running at", u)
			if !*noOpen {
				if *browser {
					openBrowser(u)
				} else if err := openAppWindow(u, nil); err != nil {
					openBrowser(u)
				}
			}
			return
		}
		fatal(fmt.Errorf("port %d is used by another program. Close that program, then start again, or set \"port\" to 7788 in %s", p, cfgPath))
	}

	mgr, err := NewManager(base, *folder)
	if err != nil {
		_ = l.Close()
		fatal(err)
	}
	defer mgr.Close()
	url := fmt.Sprintf("http://127.0.0.1:%d/", p)

	go func() {
		t := time.NewTicker(time.Second)
		for range t.C {
			if err := mgr.ScanAll(); err != nil {
				fmt.Println("scan:", err)
			}
		}
	}()

	a := &app{mgr: mgr}
	srv := &http.Server{Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second}

	fmt.Println("Second Brain " + appVersion + " — version 4")
	fmt.Println("  data folder:", mgr.FolderPath())
	fmt.Println("  address:    ", url)
	fmt.Println("  stop:        close this window")

	if *noOpen {
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal(err)
		}
		return
	}
	if *browser {
		openBrowser(url)
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal(err)
		}
		return
	}

	// The page needs the server, so serve in the background and let the app
	// window own the main thread. A closed window stops the process.
	go func() {
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			appLog(mgr.Active(), "server: "+err.Error())
			fmt.Fprintln(os.Stderr, "server:", err)
		}
	}()
	if err := openAppWindow(url, mgr.Active()); err != nil {
		appLog(mgr.Active(), "window failed: "+err.Error())
		fmt.Fprintln(os.Stderr, "window:", err)
		openBrowser(url)
		select {}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

var (
	pauseOnError = true
	guiMode      = false
)

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Second Brain could not start:", err)
	if guiMode {
		dialogError("Second Brain could not start:\n\n" + err.Error())
	}
	if pauseOnError {
		// Keep the window open when the app was started by a double-click.
		fmt.Fprintln(os.Stderr, "Press Enter to close this window.")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	os.Exit(1)
}

// appLog is the one place a window build can say what happened when the
// console is hidden.
func appLog(st *Store, msg string) {
	if st == nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(st.app, "window.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), msg)
}

func exeDir() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	p, err = filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Dir(p), nil
}

// listen binds one port and never falls back to another. A second copy on a
// second port would write the same folder, and two writers can lose labels.
func listen(pref int) (net.Listener, int, error) {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", pref))
	if err == nil {
		return l, pref, nil
	}
	if pingOurs(pref) {
		return nil, pref, errRunning
	}
	return nil, pref, err
}

// findRunning looks for one of our own copies on the ports we use, so a second
// start never opens the store and overwrites a label the first copy just wrote.
func findRunning() int {
	for p := 7777; p <= 7790; p++ {
		if pingOurs(p) {
			return p
		}
	}
	return 0
}

func pingOurs(port int) bool {
	c := http.Client{Timeout: 300 * time.Millisecond}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var m map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return false
	}
	return m["app"] == "secondbrain"
}

func openBrowser(u string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	case "darwin":
		_ = exec.Command("open", u).Start()
	default:
		_ = exec.Command("xdg-open", u).Start()
	}
}
