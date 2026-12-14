//go:build windows

package main

import "os/exec"

// revealPath opens Explorer with the item selected. It never changes a file.
func revealPath(path string) error {
	return exec.Command("explorer", "/select,", path).Start()
}
