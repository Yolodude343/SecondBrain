//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// dialogError shows a startup error even when the console is hidden.
func dialogError(msg string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	box := user32.NewProc("MessageBoxW")
	title, _ := syscall.UTF16PtrFromString("Second Brain")
	text, _ := syscall.UTF16PtrFromString(msg)
	_, _, _ = box.Call(0,
		uintptr(unsafe.Pointer(text)),
		uintptr(unsafe.Pointer(title)),
		0x00000010) // MB_ICONERROR
}
