package adhoc

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

// The container gets the access token of the person's Claude login, which ends
// after some hours, and never the token that renews it. Nothing comes back:
// what stands in the container's file is not believed. Claude on this machine
// renews the login, and each new one is copied in. A Claude that runs in the
// container takes the new file at its next request.

// login is Claude's file. An error or a message never holds any of it.
type login struct {
	access  string
	expires time.Time
	renews  bool            // it can be renewed
	inside  json.RawMessage // what the container gets
}

const loginKey = "claudeAiOauth"

// copied are the fields for the container. A new one of Claude's stays here
// until somebody has looked at it.
var copied = []string{"accessToken", "expiresAt", "scopes", "subscriptionType", "subscriptionTypeSource", "rateLimitTier", "accountUuid", "organizationUuid"}

// loginOf reads a file's content; nil when it holds no login.
func loginOf(raw []byte) *login {
	var whole struct {
		Own map[string]json.RawMessage `json:"claudeAiOauth"`
	}
	var own struct {
		Own struct {
			AccessToken, RefreshToken string
			ExpiresAt                 int64
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(raw, &whole) != nil || json.Unmarshal(raw, &own) != nil || own.Own.AccessToken == "" {
		return nil
	}
	inside := map[string]json.RawMessage{}
	for _, name := range copied {
		if value, ok := whole.Own[name]; ok {
			inside[name] = value
		}
	}
	l := &login{access: own.Own.AccessToken, expires: time.UnixMilli(own.Own.ExpiresAt), renews: own.Own.RefreshToken != ""}
	l.inside, _ = json.Marshal(inside)
	return l
}

// mark tells one login from another and does not give it away.
func (l *login) mark() string {
	if l == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(l.access)))
}

// into is the container's file with this login. Its logins for MCP servers
// stay.
func (l *login) into(before []byte) []byte {
	whole := map[string]json.RawMessage{}
	_ = json.Unmarshal(before, &whole)
	if whole == nil {
		whole = map[string]json.RawMessage{}
	}
	whole[loginKey] = l.inside
	raw, _ := json.Marshal(whole)
	return raw
}

// loginFile is Claude's file on this machine. qits only reads it.
func loginFile(env platform.Env) string {
	return filepath.Join(cmp.Or(env["CLAUDE_CONFIG_DIR"], filepath.Join(env["HOME"], ".claude")), loginName)
}

func machineLogin(env platform.Env) *login {
	raw, err := os.ReadFile(loginFile(env))
	if err != nil {
		return nil
	}
	return loginOf(raw)
}

const (
	claudeHome   = "/claude-home"
	claudeFolder = claudeHome + "/.claude"
	loginName    = ".credentials.json"

	// renewBefore the end: Claude itself renews in the last five minutes, and
	// does nothing earlier.
	renewBefore = 4*time.Minute + 30*time.Second
	renewLimit  = 45 * time.Second
)

// renewLogin lets Claude on this machine renew its login when the end is near
// and no Claude runs that does it anyway. `claude auth status --text` does
// that and asks no model. Another workspace may be at it.
func (w *workspace) renewLogin(ctx context.Context) {
	near := func() bool {
		l := machineLogin(w.env)
		return l != nil && l.renews && time.Until(l.expires) < renewBefore
	}
	claude := program.Find(w.env, "claude")
	if claude == "" || !near() {
		return
	}
	lock, err := private.TryAcquire(filepath.Join(w.folder, "login.lock"))
	if err != nil || lock == nil {
		return
	}
	defer lock.Release()
	if near() {
		// What it says names the person's account, so it goes nowhere. It runs
		// in no project: the settings of one could run programs.
		_, _ = program.Run(ctx, program.Command{Args: []string{claude, "auth", "status", "--text"}, Env: ownEnv(w.env), Dir: "/", Limit: renewLimit})
	}
}

// loginNote is what the heading says when Claude in the container has no
// login that lasts.
func loginNote(env platform.Env) string {
	switch l := machineLogin(env); {
	case l == nil:
		return "no Claude login: run `claude` on this machine, then /login"
	case time.Until(l.expires) < renewBefore-2*time.Minute: // renewLogin had its tries
		return "Claude's login is not renewed: run `claude` on this machine, then /login"
	}
	return ""
}

// giveLogin copies this machine's login in, unless the container has it. given
// is the mark of the last one that went in.
func (w *workspace) giveLogin(ctx context.Context, given *string, running bool) error {
	machine := machineLogin(w.env)
	if machine == nil || machine.mark() == *given {
		return nil
	}
	const path = claudeFolder + "/" + loginName
	before, err := w.engine.get(ctx, w.name, path)
	if err != nil {
		return err
	}
	content := machine.into(before)
	if !running {
		err = w.engine.put(ctx, w.name, claudeFolder, w.uid, w.gid, file{loginName, content})
	} else { // in one step, for Claude may read it now
		const next = loginName + ".qits"
		if err = w.engine.put(ctx, w.name, claudeFolder, w.uid, w.gid, file{next, content}); err == nil {
			err = w.engine.exec(ctx, w.name, fmt.Sprintf("%d:%d", w.uid, w.gid), "mv", "-f", claudeFolder+"/"+next, path)
		}
	}
	if err == nil {
		*given = machine.mark()
	}
	return err
}

const voiceRequestsWhileLockedKey = "voiceRequestsWhileLocked"

// firstRun are the answers to what Claude asks a new user, as a node gives
// them to its workspaces (ClaudeFirstRun in qits-system-runner-daemon).
func firstRun() []file {
	return []file{
		{".claude.json", []byte(`{"hasCompletedOnboarding":true,"lastOnboardingVersion":"2.1.283","remoteDialogSeen":true,"fullscreenUpsellSeenCount":3,"passesUpsellSeenCount":3,"hasSeenAutoModeEntryWarning":true,"hasSeenTasksHint":true,"voiceRequestsWhileLocked":true,"projects":{"/workspace":{"hasTrustDialogAccepted":true}}}` + "\n")},
		{"settings.json", []byte(`{"skipDangerousModePermissionPrompt":true,"tui":"fullscreen","theme":"dark"}` + "\n")},
	}
}

// giveClaudeFirstRun writes Claude Code's first-run files for a new ad-hoc workspace,
// or backfills voiceRequestsWhileLocked into an existing .claude.json without
// overwriting an explicit value or touching settings.json. A file that is not a
// JSON object is left untouched.
func (w *workspace) giveClaudeFirstRun(ctx context.Context, uid, gid int) error {
	raw, err := w.engine.get(ctx, w.name, claudeFolder+"/.claude.json")
	if err != nil {
		return err
	}
	if raw == nil {
		return w.engine.put(ctx, w.name, claudeFolder, uid, gid, firstRun()...)
	}
	cfg := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 && json.Unmarshal(raw, &cfg) != nil || cfg == nil {
		return nil
	}
	if val, ok := cfg[voiceRequestsWhileLockedKey]; ok && string(bytes.TrimSpace(val)) != "null" {
		return nil
	}
	cfg[voiceRequestsWhileLockedKey] = json.RawMessage("true")
	content, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return w.engine.put(ctx, w.name, claudeFolder, uid, gid, file{".claude.json", append(content, '\n')})
}
