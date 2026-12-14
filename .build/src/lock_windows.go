//go:build windows

package main

import "syscall"

// pidAlive says whether another process still owns a folder lock. A stale
// lock from a crash is allowed to be taken over.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	kernel := syscall.NewLazyDLL("kernel32.dll")
	open := kernel.NewProc("OpenProcess")
	closeHandle := kernel.NewProc("CloseHandle")
	h, _, _ := open.Call(0x1000, 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if h == 0 {
		return false
	}
	_, _, _ = closeHandle.Call(h)
	return true
}
