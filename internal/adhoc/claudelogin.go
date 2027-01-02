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
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

// When qits-egress holds a usable Claude login, the container gets only the
// qits-egress-placeholder credential and qits-egress supplies the real token
// on outbound calls. Otherwise the container gets the access token of the
// person's Claude login, which ends after some hours, and never the token
// that renews it. Nothing comes back: what stands in the container's file is
// never written to this machine.

// login is Claude's file. An error or a message never holds any of it.
type login struct {
	access  string
	expires time.Time
	renews  bool            // it can be renewed
	inside  json.RawMessage // what the container gets
}

const (
	loginKey = "claudeAiOauth"

	// Matched field for field with qits-workspace-godaemon/internal/workspacemode/egress_placeholders.go
	// so the container daemon sees a whole placeholder with zero churn.
	claudeEgressPlaceholder    = "qits-egress-placeholder"
	claudePlaceholderExpiresAt = int64(4102444800000) // 2100-01-01T00:00:00Z
	claudeEgressMarkPrefix     = "egress:placeholder:"
	claudeContainerLoginMark   = "container:login"
	claudeContainerLoginNote   = "container uses its own Claude login; next restart restores qits-egress"
	claudeEgressCheckLimit     = 5 * time.Second
)

func isClaudeEgressMark(mark string) bool {
	return strings.HasPrefix(mark, claudeEgressMarkPrefix)
}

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

// mergeClaudeLogin puts inside into the container's credentials file under
// claudeAiOauth, keeping MCP server logins and any other top-level members.
func mergeClaudeLogin(before []byte, inside json.RawMessage) []byte {
	whole := map[string]json.RawMessage{}
	_ = json.Unmarshal(before, &whole)
	if whole == nil {
		whole = map[string]json.RawMessage{}
	}
	whole[loginKey] = inside
	raw, _ := json.Marshal(whole)
	return raw
}

// into is the container's file with this login. Its logins for MCP servers
// stay.
func (l *login) into(before []byte) []byte {
	return mergeClaudeLogin(before, l.inside)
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

// claudeLoginNote is what the heading says about Claude's login.
// When qits-egress serves the login, workstation login problems do not apply.
func claudeLoginNote(env platform.Env, mark string) string {
	switch {
	case isClaudeEgressMark(mark):
		return ""
	case mark == claudeContainerLoginMark:
		return claudeContainerLoginNote
	default:
		return loginNote(env)
	}
}

type claudeEgressStatus int

const (
	claudeEgressUnavailable claudeEgressStatus = iota // companion mode, not held, or not usable
	claudeEgressUsable                                // held and usable; payload and mark are set
	claudeEgressTransient                             // network error or non-2xx answer
)

type claudeEgressResult struct {
	status  claudeEgressStatus
	payload json.RawMessage
	mark    string
}

type claudeEgressOAuth struct {
	AccessToken           string   `json:"accessToken"`
	RefreshToken          string   `json:"refreshToken"`
	ExpiresAt             int64    `json:"expiresAt"`
	RefreshTokenExpiresAt int64    `json:"refreshTokenExpiresAt"`
	Scopes                []string `json:"scopes"`
	SubscriptionType      string   `json:"subscriptionType,omitempty"`
	RateLimitTier         string   `json:"rateLimitTier,omitempty"`
}

// egressClaude asks qits-egress whether it holds a usable Claude login and, if
// so, builds the placeholder payload and a deterministic mark over its fields.
func (w *workspace) egressClaude(ctx context.Context) claudeEgressResult {
	if w == nil || w.lease.p == nil || w.about().Companion != "" {
		return claudeEgressResult{status: claudeEgressUnavailable}
	}
	qctx, cancel := context.WithTimeout(ctx, claudeEgressCheckLimit)
	defer cancel()
	said, err := answer.Get(qctx, w.lease.p, "egress", "/egress/api/claude-credential")
	if err != nil {
		return claudeEgressResult{status: claudeEgressTransient}
	}
	if said == nil || !said.True("held") || !said.True("usable") {
		return claudeEgressResult{status: claudeEgressUnavailable}
	}
	scopes := make([]string, 0, len(said.Items("scopes")))
	for _, item := range said.Items("scopes") {
		if item.IsText() {
			scopes = append(scopes, item.String())
		}
	}
	doc := claudeEgressOAuth{
		AccessToken:           claudeEgressPlaceholder,
		RefreshToken:          claudeEgressPlaceholder,
		ExpiresAt:             claudePlaceholderExpiresAt,
		RefreshTokenExpiresAt: claudePlaceholderExpiresAt,
		Scopes:                scopes,
	}
	if f := said.At("subscriptionType"); f != nil && f.IsText() {
		doc.SubscriptionType = strings.TrimSpace(f.String())
	}
	if f := said.At("rateLimitTier"); f != nil && f.IsText() {
		doc.RateLimitTier = strings.TrimSpace(f.String())
	}
	payload, err := json.Marshal(doc)
	if err != nil {
		return claudeEgressResult{status: claudeEgressTransient}
	}
	canonical := doc
	canonical.Scopes = slices.Clone(scopes)
	slices.Sort(canonical.Scopes)
	canonRaw, err := json.Marshal(canonical)
	if err != nil {
		return claudeEgressResult{status: claudeEgressTransient}
	}
	return claudeEgressResult{
		status:  claudeEgressUsable,
		payload: payload,
		mark:    fmt.Sprintf("%s%x", claudeEgressMarkPrefix, sha256.Sum256(canonRaw)),
	}
}

type claudeTokens struct {
	access  string
	refresh string
}

func claudeTokensOf(raw []byte) claudeTokens {
	var doc struct {
		Own struct {
			AccessToken  string `json:"accessToken"`
			RefreshToken string `json:"refreshToken"`
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return claudeTokens{}
	}
	return claudeTokens{
		access:  strings.TrimSpace(doc.Own.AccessToken),
		refresh: strings.TrimSpace(doc.Own.RefreshToken),
	}
}

// hasRealContainerLogin reports whether the container's credentials file holds
// a real Claude login made inside the container rather than the placeholder or
// a login copied from this machine (which strips refreshToken).
func hasRealContainerLogin(raw []byte, prevMark string) bool {
	tok := claudeTokensOf(raw)
	if tok.access == "" || tok.access == claudeEgressPlaceholder {
		return false
	}
	if tok.refresh != "" && tok.refresh != claudeEgressPlaceholder {
		return true
	}
	return isClaudeEgressMark(prevMark) || prevMark == claudeContainerLoginMark
}

func hasClaudePlaceholder(raw []byte) bool {
	tok := claudeTokensOf(raw)
	return tok.access == claudeEgressPlaceholder && tok.refresh == claudeEgressPlaceholder
}

func (w *workspace) writeClaudeLogin(ctx context.Context, content []byte, running bool) error {
	const path = claudeFolder + "/" + loginName
	if !running {
		return w.engine.put(ctx, w.name, claudeFolder, w.uid, w.gid, file{loginName, content})
	}
	// In one step, for Claude may read it now.
	const next = loginName + ".qits"
	if err := w.engine.put(ctx, w.name, claudeFolder, w.uid, w.gid, file{next, content}); err != nil {
		return err
	}
	return w.engine.exec(ctx, w.name, fmt.Sprintf("%d:%d", w.uid, w.gid), "mv", "-f", claudeFolder+"/"+next, path)
}

// giveLogin ensures the container holds a Claude credential:
//   - when qits-egress holds a usable Claude login, writes the placeholder
//     (preserving MCP logins) unless the person ran /login in a running
//     container; on restart (!running), restores the placeholder and reports
//     replacedContainer so the caller can warn the person;
//   - on a transient egress error while running in egress or container-login
//     mode, keeps the current state rather than replacing it with this
//     machine's token;
//   - otherwise falls back to copying this machine's access token.
func (w *workspace) giveLogin(ctx context.Context, given *string, running bool, prevMark string) (replacedContainer bool, err error) {
	const path = claudeFolder + "/" + loginName
	egress := w.egressClaude(ctx)
	switch egress.status {
	case claudeEgressUsable:
		before, err := w.engine.get(ctx, w.name, path)
		if err != nil {
			return false, err
		}
		if !running {
			replacedContainer = hasRealContainerLogin(before, prevMark)
			if err := w.writeClaudeLogin(ctx, mergeClaudeLogin(before, egress.payload), false); err != nil {
				return false, err
			}
			*given = egress.mark
			return replacedContainer, nil
		}
		if hasRealContainerLogin(before, *given) {
			*given = claudeContainerLoginMark
			return false, nil
		}
		if *given == egress.mark && hasClaudePlaceholder(before) {
			return false, nil
		}
		if err := w.writeClaudeLogin(ctx, mergeClaudeLogin(before, egress.payload), true); err != nil {
			return false, err
		}
		*given = egress.mark
		return false, nil

	case claudeEgressTransient:
		if running && (isClaudeEgressMark(*given) || *given == claudeContainerLoginMark) {
			return false, nil
		}
	}

	if !running {
		w.renewLogin(ctx)
	}
	machine := machineLogin(w.env)
	if machine == nil {
		if egress.status == claudeEgressUnavailable && (isClaudeEgressMark(*given) || *given == claudeContainerLoginMark) {
			*given = ""
		}
		return false, nil
	}
	if machine.mark() == *given {
		return false, nil
	}
	before, err := w.engine.get(ctx, w.name, path)
	if err != nil {
		return false, err
	}
	if err := w.writeClaudeLogin(ctx, machine.into(before), running); err != nil {
		return false, err
	}
	*given = machine.mark()
	return false, nil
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
