// Package winsetup installs, inspects, and removes the Windows system tray
// binary from WSL (`qits setup windows-integration`) and shares state helpers
// with `qits update`.
package winsetup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/tray"
)

const (
	// ArtifactName is the daemon artifact published to qits-artifacts.
	ArtifactName = "qits-tray-windows-amd64"
	// BinaryName is the installed Windows executable name.
	BinaryName = "qits-tray.exe"
	// StateFileName is stored beside t.json under $XDG_CONFIG_HOME/qits/.
	StateFileName = "windows-integration.json"
	// RunKeyName is the HKCU Run value registered for Windows login auto-start.
	RunKeyName = "QitsTray"
)

// State records a configured Windows tray installation in WSL.
type State struct {
	Version            string `json:"version"`
	WindowsDir         string `json:"windowsDir"`
	WSLDir             string `json:"wslDir"`
	BinaryWindowsPath  string `json:"binaryWindowsPath"`
	BinaryWSLPath      string `json:"binaryWslPath"`
	Distro             string `json:"distro"`
	Node               string `json:"node"`
	NodeAgentContainer string `json:"nodeAgentContainer,omitempty"`
	AutoStart          bool   `json:"autoStart"`
	AddedToPath        bool   `json:"addedToPath"`
}

// StateFile returns the path to windows-integration.json inside configDir.
func StateFile(configDir string) string {
	return filepath.Join(configDir, StateFileName)
}

// ReadState reads windows-integration.json from configDir. If the file does not
// exist, it returns (nil, nil) so callers like `qits update` can skip extra work.
func ReadState(configDir string) (*State, error) {
	if configDir == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(StateFile(configDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var s State
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", StateFile(configDir), err)
	}
	return &s, nil
}

// WriteState atomically persists s with 0600 permissions via internal/private.
func WriteState(configDir string, s State) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return private.Write(StateFile(configDir), append(raw, '\n'))
}

// RemoveState deletes windows-integration.json if present.
func RemoveState(configDir string) error {
	err := os.Remove(StateFile(configDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// InstallBinary validates that data is a PE32+ Windows GUI executable and
// atomically writes qits-tray.exe into wslDir. Any failure leaves any existing
// qits-tray.exe untouched.
func InstallBinary(wslDir string, data []byte) error {
	if err := tray.ValidatePE32PlusGUI(data); err != nil {
		return fmt.Errorf("downloaded %s is not a valid Windows GUI executable: %w", ArtifactName, err)
	}
	if err := os.MkdirAll(wslDir, 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %w", wslDir, err)
	}
	tmp, err := os.CreateTemp(wslDir, ".qits-tray-*.exe.tmp")
	if err != nil {
		return fmt.Errorf("cannot write in %s: %w", wslDir, err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("cannot write %s: %w", tmpPath, err)
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		return fmt.Errorf("cannot chmod %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("cannot sync %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cannot close %s: %w", tmpPath, err)
	}
	target := filepath.Join(wslDir, BinaryName)
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("cannot replace %s: %w", target, err)
	}
	return nil
}
