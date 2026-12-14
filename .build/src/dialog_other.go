//go:build !windows

package main

import "fmt"

func dialogError(msg string) {
	fmt.Println(msg)
}
