//go:build !windows

package main

import (
	"fmt"
	"os"
)

func run(opts runOptions) int {
	if opts.quit {
		return 0
	}
	fmt.Fprintln(os.Stderr, "qits-tray is a Windows system tray binary; build it with GOOS=windows GOARCH=amd64.")
	return 1
}
