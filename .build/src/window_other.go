//go:build !windows

package main

import "errors"

// The app window is a Windows-only feature. Other systems use the browser.
func openAppWindow(u string, st *Store) error {
	return errors.New("the app window is available on Windows only. Use --browser")
}
