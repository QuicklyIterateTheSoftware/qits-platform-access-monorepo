package adhoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func agyTokenJSON(name string, left time.Duration) []byte {
	return fmt.Appendf(nil,
		`{"auth_method":"consumer","id_token_email":"me@example.com","unknownTop":"secret-top","token":{"access_token":"agy-access-%s","refresh_token":"agy-refresh-%s","token_type":"Bearer","expires_in":3599,"expiry":%q,"unknownTok":"secret-tok"}}`,
		name, name, time.Now().Add(left).UTC().Format(time.RFC3339Nano),
	)
}

func (b *bench) signInAgy(t *testing.T, filename, name string, left time.Duration) {
	t.Helper()
	folder := filepath.Join(b.home, ".gemini", agySubfolder)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, filename), agyTokenJSON(name, left), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAgyLoginGoesIntoTheContainerWithoutRefreshToken(t *testing.T) {
	for _, filename := range []string{agyTokenLegacy, agyTokenUnified} {
		t.Run(filename, func(t *testing.T) {
			b := newBench(t, nobody)
			b.signInAgy(t, filename, "one", time.Hour)
			w, _ := b.up(t)
			path := agyFolder + "/" + filename
			here := func() string {
				raw, _ := os.ReadFile(filepath.Join(b.home, ".gemini", agySubfolder, filename))
				return string(raw)
			}
			there := func() string { return b.docker.file(w.homeVolume(), path) }
			clean := func() {
				t.Helper()
				for _, never := range []string{"refresh", "secret-top", "secret-tok"} {
					if strings.Contains(there(), never) {
						t.Error("secret leaked into container:", never)
					}
				}
			}
			if !strings.Contains(there(), "agy-access-one") || !strings.Contains(there(), "auth_method") || !strings.Contains(there(), "expiry") {
				t.Fatalf("expected AGY login in container at %s, got %q", path, there())
			}
			clean()
			// Tampering inside the container never changes this machine's file.
			mine := here()
			b.docker.do(func() {
				b.docker.volumes[w.homeVolume()][path] = []byte(`{"token":{"access_token":"evil","refresh_token":"evil"}}`)
			})
			time.Sleep(100 * time.Millisecond)
			if here() != mine {
				t.Fatal("a container changed this machine's AGY login")
			}
			// Renewing on this machine atomically replaces the file in the running container.
			b.signInAgy(t, filename, "two", time.Hour)
			eventually(t, "the new AGY login", func() bool { return strings.Contains(there(), "agy-access-two") })
			clean()
			b.docker.do(func() {
				last := b.docker.execs[len(b.docker.execs)-1]
				if len(last) < 4 || last[0] != "mv" || last[3] != path {
					t.Errorf("expected atomic mv to %s, got %v", path, last)
				}
			})
		})
	}
}

func TestAgyLoginSyncsIntoAlreadyRunningContainer(t *testing.T) {
	b := newBench(t, nobody)
	// Start the container BEFORE the user signed in to AGY (e.g., an older workspace).
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	path := agyFolder + "/" + agyTokenLegacy
	if got := b.docker.file(w.homeVolume(), path); got != "" {
		t.Fatalf("expected no AGY token before sign-in, got %q", got)
	}
	// User signs in on this machine; syncIfRunning copies it immediately into the running container.
	b.signInAgy(t, agyTokenLegacy, "fresh", time.Hour)
	w.syncIfRunning(t.Context())
	got := b.docker.file(w.homeVolume(), path)
	if !strings.Contains(got, "agy-access-fresh") || strings.Contains(got, "refresh") {
		t.Fatalf("unexpected synced AGY token: %q", got)
	}
}

func TestAnOldAgyLoginIsRenewedHere(t *testing.T) {
	b := newBench(t, nobody)
	bin := b.call.Platform.Env["PATH"]
	renewed := filepath.Join(b.home, "agy-renewed")
	if err := os.WriteFile(renewed, agyTokenJSON("two", time.Hour), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(b.home, "agy-calls")
	target := filepath.Join(b.home, ".gemini", agySubfolder, agyTokenLegacy)
	script := "#!/bin/sh\necho \"$@ in $PWD auto=$AGY_CLI_DISABLE_AUTO_UPDATE\" >> " + calls + "\n/bin/cp " + renewed + " " + renewed + ".next && /bin/mv " + renewed + ".next " + target + "\n"
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	b.signInAgy(t, agyTokenLegacy, "one", time.Hour)
	w, _ := b.up(t)
	if _, err := os.Stat(calls); err == nil {
		t.Error("renewed AGY too early")
	}
	b.signInAgy(t, agyTokenLegacy, "one", time.Minute)
	eventually(t, "the renewed AGY login", func() bool {
		return strings.Contains(b.docker.file(w.homeVolume(), agyFolder+"/"+agyTokenLegacy), "agy-access-two")
	})
	if said, _ := os.ReadFile(calls); string(said) != "usage in / auto=true\n" {
		t.Errorf("unexpected agy renewal call: %q", said)
	}
}

func TestTheNoteOnTheAgyLogin(t *testing.T) {
	b := newBench(t, nobody)
	env := b.call.Platform.Env
	if note := harnessLoginNote(env, "AGY", "", ""); !strings.Contains(note, "no Antigravity login") {
		t.Errorf("missing login: %q", note)
	}
	if note := harnessLoginNote(env, "AGY", "", agyEgressMark); note != "" {
		t.Errorf("via egress wants no workstation warning, got: %q", note)
	}
	b.signInAgy(t, agyTokenUnified, "one", time.Hour)
	if note := harnessLoginNote(env, "AGY", "", ""); note != "" {
		t.Errorf("valid login: %q", note)
	}
	b.signInAgy(t, agyTokenUnified, "one", 4*time.Minute)
	if note := harnessLoginNote(env, "AGY", "", ""); note != "" {
		t.Errorf("still time to renew: %q", note)
	}
	b.signInAgy(t, agyTokenUnified, "one", time.Minute)
	if note := harnessLoginNote(env, "AGY", "", ""); !strings.Contains(note, "not renewed") {
		t.Errorf("near expiry: %q", note)
	}
	if note := harnessLoginNote(env, "CLAUDE", "", ""); note != "" {
		t.Errorf("CLAUDE harness still uses Claude login note: %q", note)
	}
}

func TestAgyLoginUsesEgressPlaceholderWhenHeld(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() { b.cloud.agyEgressHeld = true })
	// Even with a real workstation AGY token present (or none at all), when qits-egress
	// holds a usable AGY login only the placeholder is written into the container.
	b.signInAgy(t, agyTokenLegacy, "workstation-real", time.Hour)
	w, _ := b.up(t)
	path := agyFolder + "/" + agyTokenLegacy
	got := b.docker.file(w.homeVolume(), path)
	if !strings.Contains(got, agyEgressPlaceholder) || !strings.Contains(got, agyEgressExpiry) || !strings.Contains(got, "egress@example.test") {
		t.Fatalf("expected egress placeholder at %s, got %q", path, got)
	}
	if !strings.Contains(got, `"auth_method":"consumer"`) { // qits-egress says another one (qits-5626)
		t.Fatalf("agy starts signed out with it: %q", got)
	}
	if strings.Contains(got, "workstation-real") || strings.Contains(got, "agy-refresh") {
		t.Fatalf("workstation token leaked when egress holds AGY: %q", got)
	}
	if w.about().AgyLogin != agyEgressMark {
		t.Fatalf("expected kept.AgyLogin = %q, got %q", agyEgressMark, w.about().AgyLogin)
	}
}

// Antigravity selects and copies by itself only full screen (qits-5316).
func TestAntigravityDrawsFullScreenUnlessItsSettingsSayOtherwise(t *testing.T) {
	const path = agyFolder + "/" + agySettings
	for name, c := range map[string]struct{ held, want string }{
		"no settings":     {"", `{"altScreenMode":"always"}`},
		"empty":           {"\n", `{"altScreenMode":"always"}`},
		"others stay":     {`{"colorScheme":"dark","trustedWorkspaces":["/a"]}`, `{"altScreenMode":"always","colorScheme":"dark","trustedWorkspaces":["/a"]}`},
		"a chosen mode":   {`{"altScreenMode":"never"}`, `{"altScreenMode":"never"}`},
		"no JSON":         {`{"colorScheme"`, `{"colorScheme"`},
		"no JSON object":  {`["a"]`, `["a"]`},
		"null is no file": {`null`, `null`},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w, _ := b.up(t)
			b.docker.do(func() {
				if c.held == "" {
					delete(b.docker.volumes[w.homeVolume()], path)
				} else {
					b.docker.volumes[w.homeVolume()][path] = []byte(c.held)
				}
			})
			if err := w.giveAgySettings(t.Context()); err != nil {
				t.Fatal(err)
			}
			got := b.docker.file(w.homeVolume(), path)
			var flat bytes.Buffer
			if json.Compact(&flat, []byte(got)) == nil {
				got = flat.String()
			}
			if got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

func TestANewWorkspaceGetsAntigravitysSettings(t *testing.T) {
	b := newBench(t, nobody)
	w, _ := b.up(t)
	if got := b.docker.file(w.homeVolume(), agyFolder+"/"+agySettings); !strings.Contains(got, `"altScreenMode": "always"`) {
		t.Errorf("%q", got)
	}
}
