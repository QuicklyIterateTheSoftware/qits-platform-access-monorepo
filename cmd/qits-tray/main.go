// Command qits-tray is the Windows system tray companion for qits.
package main

import (
	"flag"
	"fmt"
	"os"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	var (
		showVersion bool
		quit        bool
		configPath  string
		distro      string
		node        string
	)
	flag.BoolVar(&showVersion, "V", false, "Print version and exit")
	flag.BoolVar(&showVersion, "version", false, "Print version and exit")
	flag.BoolVar(&quit, "quit", false, "Signal any running qits-tray instance to exit cleanly")
	flag.StringVar(&configPath, "config", "", "Path to tray.json (default %LOCALAPPDATA%\\qits\\tray.json)")
	flag.StringVar(&distro, "distro", "", "Override WSL distribution name")
	flag.StringVar(&node, "node", "", "Override target node name")
	flag.Parse()

	if showVersion {
		fmt.Println(version)
		return
	}
	os.Exit(run(runOptions{
		quit:       quit,
		configPath: configPath,
		distro:     distro,
		node:       node,
	}))
}

type runOptions struct {
	quit       bool
	configPath string
	distro     string
	node       string
}
