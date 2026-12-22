// Package session reads and refreshes the session of `qits login`. The Java
// CLI and its session daemon use the same file and the same lock.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// Session is the content of t.json.
type Session struct {
	IdpURL           string    `json:"idpUrl"`
	ClientID         string    `json:"clientId"`
	AccessToken      string    `json:"accessToken"`
	AccessExpiresAt  time.Time `json:"accessExpiresAt"`
	RefreshToken     string    `json:"refreshToken"`
	RefreshExpiresAt time.Time `json:"refreshExpiresAt"`
}

// Format leaves the tokens out of every log line and test failure.
func (s Session) Format(f fmt.State, _ rune) {
	fmt.Fprintf(f, "Session[idpUrl=%s, accessExpiresAt=%s, refreshExpiresAt=%s]", s.IdpURL, s.AccessExpiresAt, s.RefreshExpiresAt)
}

// Store is the folder that holds the session: $XDG_CONFIG_HOME/qits, else
// ~/.config/qits.
type Store struct{ Dir string }

func StoreOf(env map[string]string) Store {
	base := env["XDG_CONFIG_HOME"]
	if !filepath.IsAbs(base) {
		home := env["HOME"]
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		base = filepath.Join(home, ".config")
	}
	return Store{filepath.Join(base, "qits")}
}

func (s Store) path() string { return filepath.Join(s.Dir, "t.json") }

// Read is the session, or nil when there is none.
func (s Store) Read() (*Session, error) {
	raw, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var read Session
	if json.Unmarshal(raw, &read) != nil {
		// The parser's message may quote the content, which holds tokens.
		return nil, fmt.Errorf("%s is not a valid session file", s.path())
	}
	blank := func(text string) bool { return strings.TrimSpace(text) == "" }
	if blank(read.IdpURL) || blank(read.AccessToken) || blank(read.RefreshToken) ||
		read.AccessExpiresAt.IsZero() || read.RefreshExpiresAt.IsZero() {
		return nil, fmt.Errorf("%s is missing a field", s.path())
	}
	return &read, nil
}

// write replaces the file. The caller holds the lock.
func (s Store) write(next Session) error {
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	return private.Write(s.path(), raw)
}

// lock is the write lock, held around every read, refresh and write.
func (s Store) lock() (*private.Lock, error) {
	if err := private.Folder(s.Dir); err != nil {
		return nil, err
	}
	return private.Acquire(s.path() + ".lock")
}
