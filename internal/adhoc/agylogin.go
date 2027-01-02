package adhoc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

// Antigravity (`agy`) uses the same one-way access-token model as Claude:
// the container receives only the short-lived access token and metadata, never
// the refresh token. Nothing written inside the container comes back to this
// machine. When expiry nears, `agy usage` on this machine renews the token and
// the refreshed access token is atomically copied into the container.

type agyLogin struct {
	name    string // antigravity-oauth-token-unified or antigravity-oauth-token
	access  string
	expires time.Time
	renews  bool
	inside  []byte // JSON without refresh_token
}

const (
	agyGeminiFolder      = claudeHome + "/.gemini"
	agySubfolder         = "antigravity-cli"
	agyFolder            = agyGeminiFolder + "/" + agySubfolder
	agyTokenUnified      = "antigravity-oauth-token-unified"
	agyTokenLegacy       = "antigravity-oauth-token"
	agySettings          = "settings.json"
	agyScreenMode        = "altScreenMode"
	agyRenewBefore       = 5 * time.Minute
	agyEgressPlaceholder = "qits-egress-placeholder"
	agyEgressExpiry      = "2100-01-01T00:00:00Z"
	agyEgressMark        = "egress:placeholder:v2"
	agyEgressCheckLimit  = 5 * time.Second
)

var (
	agyTokenNames   = []string{agyTokenUnified, agyTokenLegacy}
	agyTopCopied    = []string{"auth_method", "id_token_email", "email"}
	agyNestedCopied = []string{"access_token", "token_type", "expires_in", "expiry", "scope"}
)

func parseAgyExpiry(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	return time.Time{}
}

// agyLoginOf reads an Antigravity OAuth token file; nil when it holds no login.
// Handles both nested {"token":{...}} and flat {"access_token":...} layouts,
// stripping refresh_token and any unknown fields before copying into a container.
func agyLoginOf(name string, raw []byte) *agyLogin {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil {
		return nil
	}
	if tokRaw, ok := top["token"]; ok {
		var tokMap map[string]json.RawMessage
		var tok struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			Expiry       string `json:"expiry"`
		}
		if json.Unmarshal(tokRaw, &tokMap) != nil || json.Unmarshal(tokRaw, &tok) != nil || tok.AccessToken == "" {
			return nil
		}
		cleanTok := map[string]json.RawMessage{}
		for _, k := range agyNestedCopied {
			if v, ok := tokMap[k]; ok {
				cleanTok[k] = v
			}
		}
		inside := map[string]any{"token": cleanTok}
		for _, k := range agyTopCopied {
			if v, ok := top[k]; ok {
				inside[k] = v
			}
		}
		encoded, err := json.Marshal(inside)
		if err != nil {
			return nil
		}
		return &agyLogin{
			name:    name,
			access:  tok.AccessToken,
			expires: parseAgyExpiry(tok.Expiry),
			renews:  tok.RefreshToken != "",
			inside:  encoded,
		}
	}
	var flat struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Expiry       string `json:"expiry"`
	}
	if json.Unmarshal(raw, &flat) != nil || flat.AccessToken == "" {
		return nil
	}
	inside := map[string]json.RawMessage{}
	for _, k := range append(append([]string(nil), agyTopCopied...), agyNestedCopied...) {
		if v, ok := top[k]; ok {
			inside[k] = v
		}
	}
	encoded, err := json.Marshal(inside)
	if err != nil {
		return nil
	}
	return &agyLogin{
		name:    name,
		access:  flat.AccessToken,
		expires: parseAgyExpiry(flat.Expiry),
		renews:  flat.RefreshToken != "",
		inside:  encoded,
	}
}

func (l *agyLogin) mark() string {
	if l == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(l.name+"\x00"+l.access)))
}

func agyLoginDir(env platform.Env) string {
	return filepath.Join(env["HOME"], ".gemini", agySubfolder)
}

func machineAgyLogin(env platform.Env) *agyLogin {
	dir := agyLoginDir(env)
	for _, name := range agyTokenNames {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if l := agyLoginOf(name, raw); l != nil {
			return l
		}
	}
	return nil
}

// renewAgyLogin lets agy on this machine refresh its OAuth token when expiry is near.
func (w *workspace) renewAgyLogin(ctx context.Context) {
	near := func() bool {
		l := machineAgyLogin(w.env)
		return l != nil && l.renews && !l.expires.IsZero() && time.Until(l.expires) < agyRenewBefore
	}
	agy := program.Find(w.env, "agy")
	if agy == "" || !near() {
		return
	}
	lock, err := private.TryAcquire(filepath.Join(w.folder, "agy-login.lock"))
	if err != nil || lock == nil {
		return
	}
	defer lock.Release()
	if near() {
		env := maps.Clone(ownEnv(w.env))
		env["AGY_CLI_DISABLE_AUTO_UPDATE"] = "true"
		_, _ = program.Run(ctx, program.Command{Args: []string{agy, "usage"}, Env: env, Dir: "/", Limit: renewLimit})
	}
}

func agyLoginNote(env platform.Env) string {
	switch l := machineAgyLogin(env); {
	case l == nil:
		return "no Antigravity login: run `agy login` on this machine"
	case !l.expires.IsZero() && time.Until(l.expires) < agyRenewBefore-2*time.Minute:
		return "Antigravity's login is not renewed: run `agy login` on this machine"
	}
	return ""
}

func harnessLoginNote(env platform.Env, harness, claudeMark, agyMark string) string {
	if strings.EqualFold(harness, "AGY") {
		if agyMark == agyEgressMark {
			return ""
		}
		return agyLoginNote(env)
	}
	return claudeLoginNote(env, claudeMark)
}

// egressAgyPlaceholder asks qits-egress whether it holds a usable Antigravity login
// and, if so, returns the placeholder JSON to place in the container (qits-5265).
// Returns nil when the container uses qits-companion (no qits-egress in path) or
// qits-egress does not hold a usable AGY login.
func (w *workspace) egressAgyPlaceholder(ctx context.Context) []byte {
	if w == nil || w.lease.p == nil || w.about().Companion != "" {
		return nil
	}
	qctx, cancel := context.WithTimeout(ctx, agyEgressCheckLimit)
	defer cancel()
	said, err := answer.Get(qctx, w.lease.p, "egress", "/egress/api/agy-credential")
	if err != nil || !said.True("held") || !said.True("usable") {
		return nil
	}
	// Never what qits-egress says of the real login: agy 1.6.4 starts signed out with any other
	// method in a file that holds only the token (qits-5626).
	doc := map[string]any{
		"auth_method": "consumer",
		"token": map[string]any{
			"access_token":  agyEgressPlaceholder,
			"refresh_token": agyEgressPlaceholder,
			"token_type":    "Bearer",
			"expires_in":    3599,
			"expiry":        agyEgressExpiry,
		},
	}
	if email := strings.TrimSpace(said.Text("idTokenEmail")); email != "" {
		doc["id_token_email"] = email
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil
	}
	return raw
}

// giveAgyLogin ensures the container holds an Antigravity credential:
//   - when qits-egress holds a usable AGY login (and the container reaches it
//     directly rather than through qits-companion), writes only the
//     qits-egress-placeholder token file so qits-egress performs token exchange
//     and synthetic OAuth refreshes with zero real tokens in the container;
//   - otherwise falls back to copying this machine's short-lived access token.
func (w *workspace) giveAgyLogin(ctx context.Context, given *string, running bool) error {
	if placeholder := w.egressAgyPlaceholder(ctx); placeholder != nil {
		if *given == agyEgressMark {
			return nil
		}
		// agy --no-server reads antigravity-oauth-token (not antigravity-oauth-token-unified).
		if err := w.writeAgyTokenFile(ctx, agyTokenLegacy, placeholder, running); err != nil {
			return err
		}
		if running {
			_ = w.engine.exec(ctx, w.name, fmt.Sprintf("%d:%d", w.uid, w.gid), "rm", "-f", agyFolder+"/"+agyTokenUnified)
		}
		*given = agyEgressMark
		return nil
	}
	machine := machineAgyLogin(w.env)
	if machine == nil || machine.mark() == *given {
		return nil
	}
	if err := w.writeAgyTokenFile(ctx, machine.name, machine.inside, running); err != nil {
		return err
	}
	*given = machine.mark()
	return nil
}

// giveAgySettings lets Antigravity draw full screen, as firstRun does for Claude (qits-5316).
// This terminal keeps no lines and takes the mouse for its heading, so the person's terminal
// selects nothing by itself: the harness must scroll, select and copy. Antigravity does so only
// full screen. A mode that the settings name already stays, and so does a file that is no JSON
// object. The container does not run yet.
func (w *workspace) giveAgySettings(ctx context.Context) error {
	raw, err := w.engine.get(ctx, w.name, agyFolder+"/"+agySettings)
	if err != nil {
		return err
	}
	settings := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 && json.Unmarshal(raw, &settings) != nil || settings == nil {
		return nil
	}
	if _, chosen := settings[agyScreenMode]; chosen {
		return nil
	}
	settings[agyScreenMode] = json.RawMessage(`"always"`)
	content, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return w.engine.put(ctx, w.name, agyGeminiFolder, w.uid, w.gid, file{agySubfolder + "/" + agySettings, append(content, '\n')})
}

func (w *workspace) writeAgyTokenFile(ctx context.Context, name string, content []byte, running bool) error {
	rel := agySubfolder + "/" + name
	if !running {
		return w.engine.put(ctx, w.name, agyGeminiFolder, w.uid, w.gid, file{rel, content})
	}
	nextRel := rel + ".qits"
	if err := w.engine.put(ctx, w.name, agyGeminiFolder, w.uid, w.gid, file{nextRel, content}); err != nil {
		return err
	}
	return w.engine.exec(ctx, w.name, fmt.Sprintf("%d:%d", w.uid, w.gid), "mv", "-f", agyGeminiFolder+"/"+nextRel, agyFolder+"/"+name)
}

// syncIfRunning pushes the machine's current harness logins into a container
// that already runs locally (for example one started by an older qits before
// an update), so a restored or newly created agent sees them at once.
func (w *workspace) syncIfRunning(ctx context.Context) {
	if w == nil || w.engine == nil {
		return
	}
	found, err := w.engine.inspect(ctx, w.name)
	if err != nil || found == nil || !found.State.Running || w.otherContainer(found) {
		return
	}
	a := w.about()
	if a.Lease == "" || a.Ended != "" || found.Config.Labels[labelLease] != a.Lease {
		return
	}
	w.uid, w.gid = a.Uid, a.Gid
	changed := false
	if !isClaudeEgressMark(a.Login) && a.Login != claudeContainerLoginMark {
		w.renewLogin(ctx)
	}
	before := a.Login
	if _, err := w.giveLogin(ctx, &a.Login, true, a.Login); err == nil && a.Login != before {
		changed = true
	}
	if a.AgyLogin != agyEgressMark {
		w.renewAgyLogin(ctx)
	}
	if before := a.AgyLogin; w.giveAgyLogin(ctx, &a.AgyLogin, true) == nil && a.AgyLogin != before {
		changed = true
	}
	if changed {
		_ = w.keep(a)
	}
}
