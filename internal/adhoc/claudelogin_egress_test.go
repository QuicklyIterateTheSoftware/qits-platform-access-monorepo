package adhoc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func parseClaudeCreds(t *testing.T, raw string) (map[string]json.RawMessage, claudeEgressOAuth) {
	t.Helper()
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &top); err != nil {
		t.Fatalf("parse credentials JSON %q: %v", raw, err)
	}
	var oauth claudeEgressOAuth
	if err := json.Unmarshal(top[loginKey], &oauth); err != nil {
		t.Fatalf("parse claudeAiOauth %q: %v", string(top[loginKey]), err)
	}
	return top, oauth
}

func TestClaudeLoginUsesEgressPlaceholderWhenHeld(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() {
		b.cloud.claudeEgressHeld = true
		b.cloud.claudeEgressScopes = []string{"user:inference", "user:profile", "user:voice"}
		b.cloud.claudeEgressSub = "max"
		b.cloud.claudeEgressTier = "default_claude_max_20x"
	})
	// Install a fake host `claude` script to verify renewLogin is not called when
	// qits-egress serves Claude, even when the workstation login is near expiry.
	calls := filepath.Join(b.home, "claude-calls")
	script := "#!/bin/sh\necho \"$@\" >> " + calls + "\n"
	if err := os.WriteFile(filepath.Join(b.call.Platform.Env["PATH"], "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	b.signIn(t, "workstation-near-expiry", time.Minute)

	w, _ := b.up(t)
	path := claudeFolder + "/" + loginName
	got := b.docker.file(w.homeVolume(), path)
	_, oauth := parseClaudeCreds(t, got)
	if oauth.AccessToken != claudeEgressPlaceholder || oauth.RefreshToken != claudeEgressPlaceholder {
		t.Fatalf("expected placeholder tokens, got %+v", oauth)
	}
	if oauth.ExpiresAt != claudePlaceholderExpiresAt || oauth.RefreshTokenExpiresAt != claudePlaceholderExpiresAt {
		t.Fatalf("expected placeholder expiry %d, got %+v", claudePlaceholderExpiresAt, oauth)
	}
	if !slices.Equal(oauth.Scopes, []string{"user:inference", "user:profile", "user:voice"}) {
		t.Fatalf("unexpected scopes: %v", oauth.Scopes)
	}
	if oauth.SubscriptionType != "max" || oauth.RateLimitTier != "default_claude_max_20x" {
		t.Fatalf("unexpected subscription/tier: %+v", oauth)
	}
	if strings.Contains(got, "workstation-near-expiry") {
		t.Fatalf("workstation token leaked into container: %q", got)
	}
	if !isClaudeEgressMark(w.about().Login) {
		t.Fatalf("expected egress mark, got %q", w.about().Login)
	}
	if _, err := os.Stat(calls); err == nil {
		t.Fatalf("host claude should not be invoked when qits-egress serves Claude")
	}

	// Renewing the workstation login while running must not overwrite the placeholder.
	b.signIn(t, "workstation-renewed", time.Hour)
	time.Sleep(80 * time.Millisecond)
	after := b.docker.file(w.homeVolume(), path)
	if strings.Contains(after, "workstation-renewed") || !hasClaudePlaceholder([]byte(after)) {
		t.Fatalf("workstation renewal overwrote placeholder: %q", after)
	}
	if _, err := os.Stat(calls); err == nil {
		t.Fatalf("watch should not invoke host claude while qits-egress serves Claude")
	}
}

func TestClaudeEgressEmptyScopesAndNoWorkstationLoginWarning(t *testing.T) {
	b := newBench(t, nobody)
	// Remove workstation Claude login so there is neither a Claude nor AGY login on this machine.
	_ = os.Remove(loginFile(b.call.Platform.Env))
	b.cloud.do(func() {
		b.cloud.claudeEgressHeld = true
		b.cloud.claudeEgressScopes = []string{}
	})
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	got := b.docker.file(w.homeVolume(), claudeFolder+"/"+loginName)
	if !strings.Contains(got, `"scopes":[]`) {
		t.Fatalf("expected explicit empty JSON array for scopes, got %q", got)
	}
	if strings.Contains(got, `"subscriptionType"`) || strings.Contains(got, `"rateLimitTier"`) {
		t.Fatalf("expected empty subscriptionType and rateLimitTier to be omitted, got %q", got)
	}
	if strings.Contains(b.errs.String(), "There is no Claude login on this machine") {
		t.Fatalf("unexpected missing-login launch warning when qits-egress serves Claude: %q", b.errs.String())
	}
}

func TestClaudeEgressScopeChangeUpdatesAtomicallyAndKeepsMCP(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() {
		b.cloud.claudeEgressHeld = true
		b.cloud.claudeEgressScopes = []string{"user:inference", "user:profile"}
	})
	w := b.workspace(t, "ws-7", "l1")
	path := claudeFolder + "/" + loginName
	// Seed existing MCP logins and sibling keys on the volume before first launch.
	b.docker.do(func() {
		b.docker.volumes[w.homeVolume()] = map[string][]byte{
			path: []byte(`{"mcpOAuth":{"srv":"mcp-tok"},"sibling":{"keep":true}}`),
		}
	})
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	gone := holds(t, t.Context(), w)
	defer func() { _ = gone }()
	eventually(t, "lease running", func() bool { return b.cloud.state("l1") == stateRunning })

	initial := b.docker.file(w.homeVolume(), path)
	if !strings.Contains(initial, `"mcp-tok"`) || !strings.Contains(initial, `"sibling"`) {
		t.Fatalf("launch dropped sibling keys: %q", initial)
	}
	markBefore := w.about().Login

	// Reordering identical scopes must keep the same mark and not rewrite.
	execsBefore := 0
	b.docker.do(func() { execsBefore = len(b.docker.execs) })
	b.cloud.do(func() { b.cloud.claudeEgressScopes = []string{"user:profile", "user:inference"} })
	time.Sleep(60 * time.Millisecond)
	b.docker.do(func() {
		if len(b.docker.execs) != execsBefore {
			t.Errorf("unexpected rewrite without scope change: %v", b.docker.execs[execsBefore:])
		}
	})

	// Adding user:voice propagates atomically while preserving mcpOAuth and sibling keys.
	b.cloud.do(func() { b.cloud.claudeEgressScopes = []string{"user:inference", "user:profile", "user:voice"} })
	eventually(t, "updated scopes and egress mark", func() bool {
		return strings.Contains(b.docker.file(w.homeVolume(), path), `"user:voice"`) &&
			w.about().Login != markBefore
	})
	updated := b.docker.file(w.homeVolume(), path)
	if !strings.Contains(updated, `"mcp-tok"`) || !strings.Contains(updated, `"sibling"`) {
		t.Fatalf("running refresh dropped sibling keys: %q", updated)
	}
	if w.about().Login == markBefore || !isClaudeEgressMark(w.about().Login) {
		t.Fatalf("expected updated egress mark, before=%q after=%q", markBefore, w.about().Login)
	}
	b.docker.do(func() {
		if len(b.docker.execs) == 0 {
			t.Fatal("expected atomic mv exec")
		}
		last := b.docker.execs[len(b.docker.execs)-1]
		if len(last) < 4 || last[0] != "mv" || last[3] != path {
			t.Errorf("expected atomic mv to %s, got %v", path, last)
		}
	})
}

func TestClaudeEgressTransientErrorKeepsPlaceholderWhileRunning(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() { b.cloud.claudeEgressHeld = true })
	w, _ := b.up(t)
	path := claudeFolder + "/" + loginName
	markBefore := w.about().Login

	// Simulate brief qits-egress 503 while workstation has a valid login.
	b.cloud.do(func() { b.cloud.claudeEgressStatus = 503 })
	b.signIn(t, "workstation-must-not-clobber", time.Hour)
	time.Sleep(80 * time.Millisecond)

	got := b.docker.file(w.homeVolume(), path)
	if strings.Contains(got, "workstation-must-not-clobber") || !hasClaudePlaceholder([]byte(got)) {
		t.Fatalf("transient egress error clobbered placeholder: %q", got)
	}
	if w.about().Login != markBefore {
		t.Fatalf("transient egress error changed mark: before=%q after=%q", markBefore, w.about().Login)
	}
}

func TestClaudeLoginFallsBackWhenEgressUnavailable(t *testing.T) {
	for name, setup := range map[string]func(b *bench, w *workspace){
		"not held": func(b *bench, _ *workspace) {
			b.cloud.do(func() { b.cloud.claudeEgressHeld = false })
		},
		"held but unusable": func(b *bench, _ *workspace) {
			b.cloud.do(func() {
				b.cloud.claudeEgressHeld = true
				b.cloud.claudeEgressUnusable = true
			})
		},
		"unreachable on launch": func(b *bench, _ *workspace) {
			b.cloud.do(func() { b.cloud.claudeEgressStatus = 503 })
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w := b.workspace(t, "ws-7", "l1")
			setup(b, w)
			if err := w.up(t.Context(), b.call, 0); err != nil {
				t.Fatal(err)
			}
			got := b.docker.file(w.homeVolume(), claudeFolder+"/"+loginName)
			if !strings.Contains(got, "access-one") || strings.Contains(got, claudeEgressPlaceholder) {
				t.Fatalf("expected workstation fallback, got %q", got)
			}
			if isClaudeEgressMark(w.about().Login) {
				t.Fatalf("unexpected egress mark on fallback: %q", w.about().Login)
			}
		})
	}

	t.Run("companion mode skips egress", func(t *testing.T) {
		b := newBench(t, nobody)
		b.cloud.do(func() { b.cloud.claudeEgressHeld = true })
		w := b.workspace(t, "ws-7", "l1")
		if err := w.up(t.Context(), b.call, 0); err != nil {
			t.Fatal(err)
		}
		a := w.about()
		a.Companion = "http://127.0.0.1:9999"
		a.Login = ""
		if err := w.keep(a); err != nil {
			t.Fatal(err)
		}
		w.syncIfRunning(t.Context())
		got := b.docker.file(w.homeVolume(), claudeFolder+"/"+loginName)
		if !strings.Contains(got, "access-one") || strings.Contains(got, claudeEgressPlaceholder) {
			t.Fatalf("expected companion mode to fall back to workstation login, got %q", got)
		}
	})
}

func TestClaudeHeadingLoginNote(t *testing.T) {
	b := newBench(t, nobody)
	env := b.call.Platform.Env
	// Remove workstation Claude login to prove egress suppresses missing-login warnings.
	_ = os.Remove(loginFile(env))
	if note := harnessLoginNote(env, "CLAUDE", "", ""); !strings.Contains(note, "no Claude login") {
		t.Fatalf("expected missing-login note without egress, got %q", note)
	}
	if note := harnessLoginNote(env, "CLAUDE", claudeEgressMarkPrefix+"abc", ""); note != "" {
		t.Fatalf("expected empty note with egress mark, got %q", note)
	}
	if note := harnessLoginNote(env, "CLAUDE", claudeContainerLoginMark, ""); note != claudeContainerLoginNote {
		t.Fatalf("expected container-login note, got %q", note)
	}
	// Expired workstation login is also hidden while qits-egress serves Claude.
	b.signIn(t, "expired", time.Minute)
	if note := harnessLoginNote(env, "CLAUDE", claudeEgressMarkPrefix+"abc", ""); note != "" {
		t.Fatalf("expected empty note with egress mark even when host login expires, got %q", note)
	}
	if note := harnessLoginNote(env, "CLAUDE", "host-sha", ""); !strings.Contains(note, "not renewed") {
		t.Fatalf("expected host expiry note when not via egress, got %q", note)
	}
}

func TestClaudeInContainerLoginLifecycle(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() {
		b.cloud.claudeEgressHeld = true
		b.cloud.claudeEgressScopes = []string{"user:inference", "user:voice"}
	})
	w, _ := b.up(t)
	path := claudeFolder + "/" + loginName
	there := func() string { return b.docker.file(w.homeVolume(), path) }

	// 1. User runs /login inside the running container (keeping an MCP server login).
	b.docker.do(func() {
		b.docker.volumes[w.homeVolume()][path] = []byte(`{"claudeAiOauth":{"accessToken":"container-access-one","refreshToken":"container-refresh-one","expiresAt":9999999999999,"scopes":["user:voice"]},"mcpOAuth":{"srv":"kept-mcp"}}`)
	})
	eventually(t, "container login mark", func() bool {
		return w.about().Login == claudeContainerLoginMark
	})
	if note := harnessLoginNote(b.call.Platform.Env, "CLAUDE", w.about().Login, ""); note != claudeContainerLoginNote {
		t.Fatalf("expected container-login heading note, got %q", note)
	}

	// Egress scope change and workstation renewal must leave the in-container login untouched.
	b.cloud.do(func() { b.cloud.claudeEgressScopes = []string{"user:inference", "user:voice", "user:profile"} })
	b.signIn(t, "workstation-new", time.Hour)
	time.Sleep(80 * time.Millisecond)
	if !strings.Contains(there(), "container-access-one") || !strings.Contains(there(), "container-refresh-one") {
		t.Fatalf("watch overwrote in-container /login: %q", there())
	}
	if w.about().Login != claudeContainerLoginMark {
		t.Fatalf("expected container login mark to stay, got %q", w.about().Login)
	}

	// 2. User runs /logout inside the running container -> next tick heals placeholder back and keeps mcpOAuth.
	b.docker.do(func() {
		b.docker.volumes[w.homeVolume()][path] = []byte(`{"mcpOAuth":{"srv":"kept-mcp"}}`)
	})
	eventually(t, "placeholder healed after logout", func() bool {
		return isClaudeEgressMark(w.about().Login) && hasClaudePlaceholder([]byte(there()))
	})
	if !strings.Contains(there(), `"kept-mcp"`) {
		t.Fatalf("logout heal dropped mcpOAuth: %q", there())
	}

	// 3. User runs /login again and restarts the container -> launch restores placeholder,
	// preserves mcpOAuth, and emits an explicit warning.
	b.docker.do(func() {
		b.docker.volumes[w.homeVolume()][path] = []byte(`{"claudeAiOauth":{"accessToken":"container-access-two","refreshToken":"container-refresh-two","expiresAt":9999999999999},"mcpOAuth":{"srv":"kept-mcp-2"}}`)
	})
	eventually(t, "container login mark before restart", func() bool {
		return w.about().Login == claudeContainerLoginMark
	})

	b.errs.Reset()
	w.away(t.Context())
	w2 := b.workspace(t, "ws-7", "l2")
	if err := w2.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	afterRestart := b.docker.file(w2.homeVolume(), path)
	if !hasClaudePlaceholder([]byte(afterRestart)) || strings.Contains(afterRestart, "container-access-two") {
		t.Fatalf("restart did not restore egress placeholder: %q", afterRestart)
	}
	if !strings.Contains(afterRestart, `"kept-mcp-2"`) {
		t.Fatalf("restart dropped mcpOAuth: %q", afterRestart)
	}
	if !isClaudeEgressMark(w2.about().Login) {
		t.Fatalf("expected egress mark after restart, got %q", w2.about().Login)
	}
	wantWarn := "Workspace ws-7 had a Claude login made in the container; restored qits-egress's login."
	if !strings.Contains(b.errs.String(), wantWarn) {
		t.Fatalf("expected restart warning %q, got %q", wantWarn, b.errs.String())
	}

	// 4. Even if the container restarts immediately after /login (before watch ticks,
	// so prevLogin is still an egress mark and even without refreshToken), launch
	// still detects the real login via prevLogin and warns.
	b.docker.do(func() {
		b.docker.volumes[w2.homeVolume()][path] = []byte(`{"claudeAiOauth":{"accessToken":"container-access-three","expiresAt":9999999999999}}`)
	})
	b.errs.Reset()
	w2.away(t.Context())
	w3 := b.workspace(t, "ws-7", "l3")
	if err := w3.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	if !hasClaudePlaceholder([]byte(b.docker.file(w3.homeVolume(), path))) {
		t.Fatalf("second restart did not restore placeholder")
	}
	if !strings.Contains(b.errs.String(), wantWarn) {
		t.Fatalf("expected restart warning from egress prevLogin %q, got %q", wantWarn, b.errs.String())
	}
}

func TestClaudeHostCopiedLoginUpgradesToEgressWithoutContainerWarning(t *testing.T) {
	b := newBench(t, nobody)
	// Start with egress unavailable so launch writes a host-copied login (no refreshToken).
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	path := claudeFolder + "/" + loginName
	if !strings.Contains(b.docker.file(w.homeVolume(), path), "access-one") {
		t.Fatalf("expected host login initially")
	}

	// Now qits-egress becomes usable: syncIfRunning upgrades the running container to placeholder.
	b.cloud.do(func() { b.cloud.claudeEgressHeld = true })
	w.syncIfRunning(t.Context())
	if !hasClaudePlaceholder([]byte(b.docker.file(w.homeVolume(), path))) || !isClaudeEgressMark(w.about().Login) {
		t.Fatalf("syncIfRunning did not upgrade host-copied login to egress placeholder: file=%q mark=%q",
			b.docker.file(w.homeVolume(), path), w.about().Login)
	}

	// Also verify restart from a host-copied login upgrades without emitting the container-login warning.
	b.cloud.do(func() { b.cloud.claudeEgressHeld = false })
	w.away(t.Context())
	w2 := b.workspace(t, "ws-7", "l2")
	if err := w2.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	b.errs.Reset()
	b.cloud.do(func() { b.cloud.claudeEgressHeld = true })
	w2.away(t.Context())
	w3 := b.workspace(t, "ws-7", "l3")
	if err := w3.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	if !hasClaudePlaceholder([]byte(b.docker.file(w3.homeVolume(), path))) {
		t.Fatalf("restart did not write egress placeholder")
	}
	if strings.Contains(b.errs.String(), "had a Claude login made in the container") {
		t.Fatalf("host-copied login should not trigger in-container login warning: %q", b.errs.String())
	}
}
