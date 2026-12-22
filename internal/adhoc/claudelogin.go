package adhoc

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// The container has a copy of the person's Claude login. Claude renews a login
// with a token that works once, on this machine or in a container, and writes
// a new file. So each copy that was renewed has to reach the others: this
// machine's file is the middle, and each workspace is kept equal with it.
//
// Only the login itself is copied. The same file holds the person's logins for
// MCP servers, which are not the agent's.

const loginKey = "claudeAiOauth"

// login is Claude's file. An error or a message never holds any of it.
type login struct {
	whole map[string]json.RawMessage
	own   json.RawMessage // under loginKey

	access, refresh, account string
	expires                  int64 // in ms
}

// loginOf reads a file's content; nil when it holds no login.
func loginOf(raw []byte) *login {
	l := &login{}
	if json.Unmarshal(raw, &l.whole) != nil {
		return nil
	}
	l.own = l.whole[loginKey]
	var own struct {
		AccessToken, RefreshToken, AccountUUID string
		ExpiresAt                              int64
	}
	if json.Unmarshal(l.own, &own) != nil || own.AccessToken == "" {
		return nil
	}
	l.access, l.refresh, l.account, l.expires = own.AccessToken, own.RefreshToken, own.AccountUUID, own.ExpiresAt
	return l
}

// mark tells one login from another and does not give it away.
func (l *login) mark() string {
	if l == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(l.access+"\x00"+l.refresh)))
}

// with is the content of a file whose login is the other's.
func (l *login) with(other *login) []byte {
	whole := map[string]json.RawMessage{}
	if l != nil {
		for key, value := range l.whole {
			whole[key] = value
		}
	}
	whole[loginKey] = other.own
	raw, _ := json.Marshal(whole)
	return raw
}

type direction int

const (
	stay direction = iota
	inward
	outward
)

// compare says which copy has to go to the other side. shared is the mark of
// the login that both had last.
func compare(machine, container *login, shared string) direction {
	switch {
	case machine == nil: // the person signed out: leave it so
		return stay
	case container == nil:
		return inward
	case machine.mark() == container.mark():
		return stay
	case machine.account != container.account:
		return inward // what this person signed in with here is what counts
	case shared != "" && machine.mark() != shared:
		return inward
	case container.expires > machine.expires && container.refresh != "":
		return outward
	case shared == "":
		return inward
	}
	return stay // a copy in the container that is no better
}

// loginFile is Claude's file on this machine.
func loginFile(env platform.Env) string {
	return filepath.Join(cmp.Or(env["CLAUDE_CONFIG_DIR"], filepath.Join(env["HOME"], ".claude")), ".credentials.json")
}

func machineLogin(env platform.Env) *login {
	raw, err := os.ReadFile(loginFile(env))
	if err != nil {
		return nil
	}
	return loginOf(raw)
}

// renewing says whether Claude on this machine renews its login right now.
func renewing(env platform.Env) bool {
	info, err := os.Lstat(filepath.Join(filepath.Dir(loginFile(env)), ".oauth_refresh.lock"))
	return err == nil && time.Since(info.ModTime()) < time.Minute
}

const (
	claudeHome   = "/claude-home"
	claudeFolder = claudeHome + "/.claude"
	loginName    = ".credentials.json"
)

// errBusy: Claude on this machine is at its login. Look again later.
var errBusy = errors.New("Claude renews its login")

// syncLogin makes this machine's login and the container's equal. shared is
// the mark of the one that both had, and becomes that of the one they have.
func (w *workspace) syncLogin(ctx context.Context, shared *string, running bool) error {
	env := w.env
	lock, err := private.Acquire(filepath.Join(w.folder, "login.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	raw, err := w.engine.get(ctx, w.name, claudeFolder+"/"+loginName)
	if err != nil {
		return err
	}
	machine, container := machineLogin(env), loginOf(raw)
	switch compare(machine, container, *shared) {
	case inward:
		if err := w.putLogin(ctx, container.with(machine), running); err != nil {
			return err
		}
		*shared = machine.mark()
	case outward:
		if renewing(env) {
			return errBusy
		}
		path := loginFile(env)
		now, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		latest := loginOf(now)
		if latest.mark() != machine.mark() {
			return errBusy
		}
		if err := private.Replace(path, latest.with(container), 0o600); err != nil {
			return fmt.Errorf("cannot write %s: %w", path, err)
		}
		*shared = container.mark()
	default:
		if machine != nil && machine.mark() == container.mark() {
			*shared = machine.mark()
		}
	}
	return nil
}

// putLogin writes the container's file in one step where Claude may read it.
func (w *workspace) putLogin(ctx context.Context, content []byte, running bool) error {
	if !running {
		return w.engine.put(ctx, w.name, claudeFolder, w.uid, w.gid, file{loginName, content})
	}
	const next = loginName + ".qits"
	if err := w.engine.put(ctx, w.name, claudeFolder, w.uid, w.gid, file{next, content}); err != nil {
		return err
	}
	return w.engine.exec(ctx, w.name, fmt.Sprintf("%d:%d", w.uid, w.gid), "mv", "-f", claudeFolder+"/"+next, claudeFolder+"/"+loginName)
}

// firstRun are the answers to what Claude asks a new user, as a node gives
// them to its workspaces (ClaudeFirstRun in qits-system-runner-daemon).
func firstRun() []file {
	return []file{
		{".claude.json", []byte(`{"hasCompletedOnboarding":true,"lastOnboardingVersion":"2.1.283","remoteDialogSeen":true,"fullscreenUpsellSeenCount":3,"passesUpsellSeenCount":3,"hasSeenAutoModeEntryWarning":true,"hasSeenTasksHint":true,"projects":{"/workspace":{"hasTrustDialogAccepted":true}}}` + "\n")},
		{"settings.json", []byte(`{"skipDangerousModePermissionPrompt":true,"tui":"fullscreen","theme":"dark"}` + "\n")},
	}
}
