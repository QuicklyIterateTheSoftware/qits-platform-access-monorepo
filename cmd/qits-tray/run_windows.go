//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/tray"
)

func run(opts runOptions) int {
	if opts.quit {
		tray.SignalQuit(5 * time.Second)
		return 0
	}

	cfgPath := opts.configPath
	if cfgPath == "" {
		if exe, err := os.Executable(); err == nil {
			sidecar := filepath.Join(filepath.Dir(exe), tray.ConfigFileName)
			if _, statErr := os.Stat(sidecar); statErr == nil {
				cfgPath = sidecar
			}
		}
		if cfgPath == "" {
			localAppData := os.Getenv("LOCALAPPDATA")
			if localAppData != "" {
				cfgPath = tray.DefaultConfigPath(localAppData)
			} else if exe, err := os.Executable(); err == nil {
				cfgPath = filepath.Join(filepath.Dir(exe), tray.ConfigFileName)
			}
		}
	}

	cfg, err := tray.LoadConfig(cfgPath)
	if err != nil {
		cfg = tray.DefaultConfig()
	}
	if opts.distro != "" {
		cfg.Distro = opts.distro
	}
	if opts.node != "" {
		cfg.Node = opts.node
	}

	ctrl := tray.NewController(cfg, cfgPath, tray.ExecRunner{})
	if err := tray.Run(ctrl); err != nil {
		if errors.Is(err, tray.ErrAlreadyRunning) {
			return 0
		}
		return 1
	}
	return 0
}
