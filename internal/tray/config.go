package tray

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultNode is the target node managed by the tray when none is configured.
	DefaultNode = "workstation"
	// ConfigFileName is the tray's configuration file name on Windows.
	ConfigFileName = "tray.json"
)

// NodeAgentMode controls how the tray inspects and toggles the node agent inside WSL.
type NodeAgentMode string

const (
	NodeAgentAuto    NodeAgentMode = "auto"
	NodeAgentDocker  NodeAgentMode = "docker"
	NodeAgentSystemd NodeAgentMode = "systemd"
)

// Config is stored in %LOCALAPPDATA%\qits\tray.json. It intentionally contains
// zero QITS tokens or credentials; every QITS call runs through wsl.exe.
type Config struct {
	Distro             string         `json:"distro"`
	Node               string         `json:"node"`
	UsableMemoryMB     *int           `json:"usableMemoryMb,omitempty"`
	Allotments         map[string]int `json:"allotments,omitempty"`
	NodeAgentMode      NodeAgentMode  `json:"nodeAgentMode,omitempty"`
	NodeAgentContainer string         `json:"nodeAgentContainer,omitempty"`
}

// DefaultConfig returns a Config with default node and auto node-agent detection.
func DefaultConfig() Config {
	return Config{
		Node:          DefaultNode,
		Allotments:    map[string]int{},
		NodeAgentMode: NodeAgentAuto,
	}
}

// Normalize fills missing defaults and returns a sanitized copy of Config.
func (c Config) Normalize() Config {
	out := c
	out.Distro = strings.TrimSpace(out.Distro)
	out.Node = strings.TrimSpace(out.Node)
	if out.Node == "" {
		out.Node = DefaultNode
	}
	switch strings.ToLower(strings.TrimSpace(string(out.NodeAgentMode))) {
	case string(NodeAgentDocker):
		out.NodeAgentMode = NodeAgentDocker
	case string(NodeAgentSystemd):
		out.NodeAgentMode = NodeAgentSystemd
	default:
		out.NodeAgentMode = NodeAgentAuto
	}
	out.NodeAgentContainer = strings.TrimSpace(out.NodeAgentContainer)
	if out.UsableMemoryMB != nil {
		v := *out.UsableMemoryMB
		out.UsableMemoryMB = &v
	}
	allotments := make(map[string]int, len(out.Allotments))
	for svc, pct := range out.Allotments {
		svc = strings.TrimSpace(svc)
		if svc == "" {
			continue
		}
		allotments[svc] = pct
	}
	out.Allotments = allotments
	return out
}

// Validate checks that user-editable settings are well-formed.
func (c Config) Validate() error {
	n := c.Normalize()
	if n.Node == "" {
		return errors.New("node must not be empty")
	}
	if n.UsableMemoryMB != nil && *n.UsableMemoryMB <= 0 {
		return fmt.Errorf("usable memory must be positive (got %d)", *n.UsableMemoryMB)
	}
	for svc, pct := range n.Allotments {
		if pct < 0 || pct > 100 {
			return fmt.Errorf("allotment for %s must be between 0 and 100 (got %d)", svc, pct)
		}
	}
	return nil
}

// Clone returns a deep copy of Config.
func (c Config) Clone() Config {
	out := c.Normalize()
	out.Allotments = maps.Clone(out.Allotments)
	return out
}

// DefaultConfigPath returns %LOCALAPPDATA%\qits\tray.json (or filepath.Join).
func DefaultConfigPath(localAppData string) string {
	return filepath.Join(localAppData, "qits", ConfigFileName)
}

// LoadConfig reads path and returns a normalized Config. If path does not exist,
// DefaultConfig() is returned with a nil error.
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("cannot parse %s: %w", path, err)
	}
	return cfg.Normalize(), nil
}

// SaveConfig atomically writes cfg to path as formatted JSON.
func SaveConfig(path string, cfg Config) error {
	n := cfg.Normalize()
	if err := n.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(n, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, ".tray-*.json.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
