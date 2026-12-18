//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

var (
	user32DLL                = syscall.NewLazyDLL("user32.dll")
	procGetWindowRect        = user32DLL.NewProc("GetWindowRect")
	procSetWindowPos         = user32DLL.NewProc("SetWindowPos")
	procIsZoomed             = user32DLL.NewProc("IsZoomed")
	procShowWindow           = user32DLL.NewProc("ShowWindow")
	procSystemParametersInfo = user32DLL.NewProc("SystemParametersInfoW")
	procSetDpiCtx            = user32DLL.NewProc("SetProcessDpiAwarenessContext")
)

// setDPIAwareness tells Windows this process draws at the real pixel size of
// the monitor. Without it, a 4K screen shows a stretched 1080p-like window.
func setDPIAwareness() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is -4.
	if procSetDpiCtx.Find() == nil {
		if r, _, _ := procSetDpiCtx.Call(^uintptr(3)); r != 0 {
			return
		}
	}
	shcore := syscall.NewLazyDLL("shcore.dll")
	if shcore.Load() == nil {
		if proc := shcore.NewProc("SetProcessDpiAwareness"); proc.Find() == nil {
			// PROCESS_PER_MONITOR_DPI_AWARE = 2
			_, _, _ = proc.Call(2)
			return
		}
	}
	_ = user32DLL.NewProc("SetProcessDPIAware").Find()
}

func primaryWorkArea() (x, y, w, h int) {
	var r winRect
	if ret, _, _ := procSystemParametersInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&r)), 0); ret != 0 && r.Right > r.Left && r.Bottom > r.Top {
		return int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top)
	}
	return 0, 0, 1920, 1080
}

func screenForWindow() (int, int, int, int) {
	return primaryWorkArea()
}

func getWindowRect(hwnd uintptr, r *winRect) error {
	ret, _, err := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(r)))
	if ret == 0 {
		return err
	}
	return nil
}

func windowMaximized(hwnd uintptr) bool {
	ret, _, _ := procIsZoomed.Call(hwnd)
	return ret != 0
}

func moveWindow(hwnd uintptr, x, y, w, h int) {
	const swpNoZOrder = 0x0004
	const swpNoActivate = 0x0010
	_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
}

func maximizeWindow(hwnd uintptr) {
	const swShowMaximized = 3
	_, _, _ = procShowWindow.Call(hwnd, swShowMaximized)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// openAppWindow shows the page in its own window and blocks until the window
// closes. The server must already be running. A nil WebView2 means the
// runtime is missing; the caller falls back to the browser.
func openAppWindow(u string, st *Store) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	setDPIAwareness()

	workX, workY, workW, workH := screenForWindow()
	// Default: a comfortable window on small screens, bigger on large ones,
	// never larger than the screen's work area (up to 4K and beyond).
	w, h := 1440, 900
	if workW > 2560 {
		w = 2200
	}
	if workH > 1440 {
		h = 1360
	}
	w = clampInt(w, 900, workW)
	h = clampInt(h, 600, workH)
	x, y := 0, 0
	hasPos, wantMax := false, false
	data := filepath.Join(os.TempDir(), "secondbrain-webview2")
	if st != nil {
		sx, sy, sw, sh, smax := st.WindowState()
		if sw >= minWindowW && sh >= minWindowH {
			w = clampInt(sw, 900, workW)
			h = clampInt(sh, 600, workH)
		}
		if sx != 0 || sy != 0 {
			// Keep the window on screen even if the monitor layout changed.
			if sx < workX+workW-120 && sy < workY+workH-80 && sx+w > workX+120 && sy+h > workY+80 {
				x, y, hasPos = sx, sy, true
			}
		}
		wantMax = smax
		data = filepath.Join(st.app, "webview2")
	}
	_ = os.MkdirAll(data, 0o755)

	appLog(st, fmt.Sprintf("window start %dx%d at %d,%d screen %dx%d", w, h, x, y, workW, workH))
	wv := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  data,
		WindowOptions: webview2.WindowOptions{
			Title:  "Second Brain",
			Width:  uint(w),
			Height: uint(h),
			Center: true,
		},
	})
	if wv == nil {
		return errors.New("WebView2 is not installed. Install the Microsoft Edge WebView2 runtime, or start with --browser")
	}
	defer wv.Destroy()

	if p := wv.Window(); p != nil {
		hwnd := uintptr(p)
		if hasPos {
			moveWindow(hwnd, x, y, w, h)
		}
		if wantMax {
			maximizeWindow(hwnd)
		}
	}

	wv.Navigate(u)

	// A small ticker remembers the size, position and maximized state while the
	// window is open. After Run returns the native window is already gone.
	done := make(chan struct{})
	if st != nil {
		go func() {
			t := time.NewTicker(2 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					wv.Dispatch(func() {
						p := wv.Window()
						if p == nil {
							return
						}
						hwnd := uintptr(p)
						var r winRect
						if err := getWindowRect(hwnd, &r); err != nil || r.Right <= r.Left || r.Bottom <= r.Top {
							return
						}
						max := windowMaximized(hwnd)
						if max {
							// Keep the last normal size while maximized; only the
							// flag changes.
							_, _, sw, sh, _ := st.WindowState()
							if sw < minWindowW {
								sw = w
							}
							if sh < minWindowH {
								sh = h
							}
							_ = st.SetWindowState(int(r.Left), int(r.Top), sw, sh, true)
							return
						}
						_ = st.SetWindowState(int(r.Left), int(r.Top), int(r.Right-r.Left), int(r.Bottom-r.Top), false)
					})
				}
			}
		}()
	}

	wv.Run()
	close(done)
	appLog(st, "window closed")
	return nil
}
