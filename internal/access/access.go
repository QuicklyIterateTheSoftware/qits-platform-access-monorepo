// Package access is access.json: what `qits network-access up` set up on this
// workstation. While it names a proxy, every call to the platform goes through
// the companion there. It holds no secret.
package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// DefaultProxy is where `up` publishes the companion: this machine only.
const DefaultProxy = "http://127.0.0.1:47813"

// State is the content. Java writes the same file.
type State struct {
	PeerID  string `json:"peerId,omitempty"` // of the companion's key
	Proxy   string `json:"proxy,omitempty"`  // "" after `down`
	Image   string `json:"image,omitempty"`
	Version string `json:"version,omitempty"`
	CLI     string `json:"cli,omitempty"`    // the qits that set it up
	Domain  string `json:"domain,omitempty"` // of the platform; how a call finds its hosts before a sign-in
	Node    string `json:"node,omitempty"`   // whose agent serves the proxy; "" while it is the companion
}

// Path is the file in the folder of the session.
func Path(dir string) string { return filepath.Join(dir, "access.json") }

// Read is the state, or nil without one.
func Read(dir string) (*State, error) {
	raw, err := os.ReadFile(Path(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var state State
	if err != nil || json.Unmarshal(raw, &state) != nil {
		return nil, fmt.Errorf("%s is not valid; run `qits network-access up`", Path(dir))
	}
	state.Proxy = strings.TrimSpace(state.Proxy)
	return &state, nil
}

// Quietly is Read, and the empty State when there is none.
func Quietly(dir string) State {
	if state, err := Read(dir); err == nil && state != nil {
		return *state
	}
	return State{}
}

func (s State) Write(dir string) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return private.Write(Path(dir), raw)
}

func Delete(dir string) error {
	if err := os.Remove(Path(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// ForAll is the proxy for programs that send every host through one: npm, Maven
// and Docker. That of a node takes only hosts of the platform, so there they go
// direct, by the node's routes.
func (s State) ForAll() string {
	if s.Node != "" {
		return ""
	}
	return s.Proxy
}

// Host is the host and port of a proxy's address, or "". Without a port it is
// the companion's.
func Host(proxy string) (host, port string) {
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return "", ""
	}
	if !strings.Contains(proxy, "://") {
		proxy = "http://" + proxy
	}
	at, err := url.Parse(proxy)
	if err != nil || at.Hostname() == "" {
		return "", ""
	}
	if port = at.Port(); port == "" {
		port = "47813"
	}
	return at.Hostname(), port
}
