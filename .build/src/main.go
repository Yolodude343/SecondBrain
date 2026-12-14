package main

import (
	"bufio"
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
const appVersion = "2.1.0"

func main() {
	noOpen := flag.Bool("no-open", false, "do not open the browser")
	folder := flag.String("folder", "", "use this data folder for this run")
	port := flag.Int("port", 0, "port to use (default: 7777)")
	mcp := flag.Bool("mcp", false, "answer MCP on stdin and stdout")
	flag.Parse()

	pauseOnError = !*noOpen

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
		runMCP(base, *folder, pref, appVersion)
		return
	}

	// Look for a copy that already runs, before anything touches the index.
	if running := findRunning(); running != 0 {
		u := fmt.Sprintf("http://127.0.0.1:%d/", running)
		fmt.Println("Second Brain is already running at", u)
		if !*noOpen {
			openBrowser(u)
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
				openBrowser(u)
			}
			return
		}
		fatal(fmt.Errorf("port %d is used by another program. Close that program, then start again, or set \"port\" to 7788 in %s", p, cfgPath))
	}

	st, err := Open(base, *folder)
	if err != nil {
		_ = l.Close()
		fatal(err)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", p)

	go func() {
		t := time.NewTicker(time.Second)
		for range t.C {
			if err := st.Scan(); err != nil {
				fmt.Println("scan:", err)
			}
		}
	}()

	a := &app{store: st}
	srv := &http.Server{Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second}

	fmt.Println("Second Brain " + appVersion + " — version 2")
	fmt.Println("  data folder:", st.FolderPath())
	fmt.Println("  address:    ", url)
	fmt.Println("  stop:        close this window")
	if !*noOpen {
		openBrowser(url)
	}
	if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fatal(err)
	}
}

var pauseOnError = true

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Second Brain could not start:", err)
	if pauseOnError {
		// Keep the window open when the app was started by a double-click.
		fmt.Fprintln(os.Stderr, "Press Enter to close this window.")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	os.Exit(1)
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
