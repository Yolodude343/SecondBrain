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

// openAppWindow shows the page in its own window and blocks until the window
// closes. The server must already be running. A nil WebView2 means the
// runtime is missing; the caller falls back to the browser.
func openAppWindow(u string, st *Store) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	w, h := 1440, 900
	data := filepath.Join(os.TempDir(), "secondbrain-webview2")
	if st != nil {
		w, h = st.WindowSize()
		data = filepath.Join(st.app, "webview2")
	}
	_ = os.MkdirAll(data, 0o755)

	appLog(st, fmt.Sprintf("window start %dx%d", w, h))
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

	wv.Navigate(u)

	// A small ticker remembers the size while the window is open. After Run
	// returns the native window is already gone.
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
						var r winRect
						if err := getWindowRect(uintptr(p), &r); err == nil && r.Right > r.Left && r.Bottom > r.Top {
							_ = st.SetWindowSize(int(r.Right-r.Left), int(r.Bottom-r.Top))
						}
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

func getWindowRect(hwnd uintptr, r *winRect) error {
	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("GetWindowRect")
	ret, _, err := proc.Call(hwnd, uintptr(unsafe.Pointer(r)))
	if ret == 0 {
		return err
	}
	return nil
}
