// Package session reads and refreshes the session of `qits login`. The Java
// CLI and its session daemon use the same file and the same lock.
package session

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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
// ~/.config/qits. The environment has an absolute HOME or none
// (platform.ProcessEnv).
type Store struct{ Dir string }

func StoreOf(env map[string]string) Store {
	base := env["XDG_CONFIG_HOME"]
	if !filepath.IsAbs(base) {
		home := env["HOME"]
		if !filepath.IsAbs(home) {
			home = private.Nowhere
		}
		base = filepath.Join(home, ".config")
	}
	return Store{filepath.Join(base, "qits")}
}

func (s Store) path() string { return filepath.Join(s.Dir, "t.json") }

// Read is the session, or nil when there is none.
func (s Store) Read() (*Session, error) {
	raw, err := os.ReadFile(s.path())
	if missing(err) {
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

// Save replaces the session, under the lock: a daemon that refreshes now must
// not write its answer over it.
func (s Store) Save(next Session) error { return s.locked(func() error { return s.write(next) }) }

// Delete ends the session on this machine.
func (s Store) Delete() error { return s.locked(func() error { return remove(s.path()) }) }

func (s Store) locked(do func() error) error {
	lock, err := s.lock()
	if err != nil {
		return err
	}
	defer lock.Release()
	return do()
}

func remove(path string) error {
	if err := os.Remove(path); err != nil && !missing(err) {
		return err
	}
	return nil
}

// missing: below private.Nowhere the reason is that a file is no folder.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// Writable says why no sign-in can be kept here, before anybody signs in.
func (s Store) Writable() error { return private.Folder(s.Dir) }

// Path is the session file.
func (s Store) Path() string { return s.path() }

// DaemonLock is the lock a session daemon holds for its whole life, so that a
// second one cannot run. nil when a daemon has it.
func (s Store) DaemonLock() (*private.Lock, error) {
	if err := private.Folder(s.Dir); err != nil {
		return nil, err
	}
	return private.TryAcquire(s.DaemonLockPath())
}

func (s Store) DaemonLockPath() string { return filepath.Join(s.Dir, "session-daemon.lock") }

// DaemonRuns says whether a session daemon runs. A daemon that starts in the
// instant of the look finds the lock taken and ends; systemd starts it again.
func (s Store) DaemonRuns() bool {
	if _, err := os.Stat(s.Dir); err != nil {
		return false
	}
	lock, err := private.TryAcquire(s.DaemonLockPath())
	if err != nil {
		return false
	}
	if lock != nil {
		lock.Release()
	}
	return lock == nil
}

// Print is what a file looks like, to see that it changed.
type Print struct {
	time   time.Time
	digest [sha256.Size]byte
}

// Print of the session file; the zero Print is no file.
func (s Store) Print() Print {
	raw, err := os.ReadFile(s.path())
	info, failed := os.Stat(s.path())
	if err != nil || failed != nil {
		return Print{}
	}
	return Print{info.ModTime(), sha256.Sum256(raw)}
}

// Still runs do while no refresh of the session or a Git sign-in is on its way,
// in this process or another one, and none can start: whatever ends a process
// that refreshes loses the answer, and only that has the new token. do must not
// lock. Nothing else holds both locks, so the two cannot block each other.
func (s Store) Still(do func() error) error {
	for _, path := range []string{s.path(), s.GitPath()} {
		// Without the file there is nothing to refresh. No lock file is made then:
		// in a workspace this folder can be .config/qits of the repository.
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if lock, err := private.Acquire(path + ".lock"); err == nil { // else nobody can refresh
			defer lock.Release()
		}
	}
	return do()
}

// lock is the write lock, held around every read, refresh and write.
func (s Store) lock() (*private.Lock, error) {
	if err := private.Folder(s.Dir); err != nil {
		return nil, err
	}
	return private.Acquire(s.path() + ".lock")
}
