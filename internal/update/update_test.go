package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

const (
	running = "2026.919.40352"
	latest  = "2026.1015.175513"
)

func script(version string) string { return "#!/bin/sh\necho " + version + "\n" }

// world has a script for the installed qits and another one in the registry.
type world struct {
	t         *testing.T
	registry  *testkit.Registry
	env       platform.Env
	bin       string
	installed string
	version   string
}

func newWorld(t *testing.T) *world {
	home := testkit.SignIn(t, "https://idp.qits.example.org/idp", time.Hour, time.Hour)
	w := &world{t: t, registry: testkit.NewRegistry(t, latest, []byte(script(latest))), version: running, bin: filepath.Join(home, "bin")}
	w.env = platform.Env{"XDG_CONFIG_HOME": home, "XDG_CACHE_HOME": filepath.Join(home, "cache"), "QITS_ARTIFACTS_URL": w.registry.URL + "/"}
	w.installed = filepath.Join(w.bin, "qits")
	if err := os.Mkdir(w.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	w.write(w.installed, script(running), 0o755)
	t.Cleanup(func() { os.Chmod(w.bin, 0o755) })
	return w
}

func (w *world) write(path, content string, mode os.FileMode) {
	w.t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		w.t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) config() string { return filepath.Join(w.env["XDG_CONFIG_HOME"], "qits") }

func (w *world) run(options ...string) (string, error) {
	w.t.Helper()
	var out strings.Builder
	line := &command.Line{Values: map[string]any{}}
	for _, option := range options {
		line.Values[option] = true
	}
	err := run(context.Background(), &handwritten.Call{Line: line, Out: &out, Err: &out,
		Platform: &platform.Platform{Env: w.env, Err: &out}, Version: w.version}, w.installed)
	if strings.Contains(out.String()+fmt.Sprint(err), "access-0") {
		w.t.Error("a token is printed")
	}
	return out.String(), err
}

// is checks what is installed, and that nothing else is in the folder.
func (w *world) is(version string) {
	w.t.Helper()
	if got, _ := os.ReadFile(w.installed); string(got) != script(version) {
		w.t.Errorf("installed is %q", got)
	}
	if files, _ := os.ReadDir(w.bin); len(files) != 1 {
		w.t.Errorf("left behind: %v", files)
	}
}

// refused runs an update that must fail and leave the old file.
func (w *world) refused(exit int, message string, options ...string) {
	w.t.Helper()
	out, err := w.run(options...)
	var failed *failure.Error
	if !errors.As(err, &failed) || failed.Exit != exit || !strings.Contains(failed.Message, message) || out != "" {
		w.t.Errorf("%q %v\nwant %s", out, err, message)
	}
	w.is(running)
}

func TestItReplacesTheInstalledFile(t *testing.T) {
	w := newWorld(t)
	os.Chmod(w.installed, 0o550)
	out, err := w.run()
	if err != nil || out != "Updated qits from "+running+" to "+latest+".\n" {
		t.Error(out, err)
	}
	w.is(latest)
	if info, _ := os.Stat(w.installed); info.Mode() != 0o550 {
		t.Error(info.Mode())
	}
	if calls := fmt.Sprint(w.registry.Calls()); calls != "[GET HEAD GET]" {
		t.Error(calls)
	}
}

func TestOnlyANewerReleaseIsInstalled(t *testing.T) {
	w := newWorld(t)
	for _, version := range []string{running, "2026.918.235959"} {
		w.registry.Latest = version
		if out, err := w.run(); err != nil || out != "qits is up to date ("+running+").\n" {
			t.Error(out, err)
		}
	}
	w.registry.Latest = latest
	if out, err := w.run("check"); err != nil || out != "qits "+latest+" is released; this is "+running+". Run `qits update` to install it.\n" {
		t.Error(out, err)
	}
	if calls := fmt.Sprint(w.registry.Calls()); calls != "[GET GET GET]" {
		t.Error(calls)
	}
	w.is(running)
}

func TestABadDownloadReplacesNothing(t *testing.T) {
	w := newWorld(t)
	r := w.registry
	r.Digest = "sha256:" + strings.Repeat("a", 64)
	w.refused(1, "The download of qits "+latest+" does not have the sha256 digest the store announced. Nothing was replaced.")
	r.Digest = "md5:1"
	w.refused(1, "did not say the file's length and sha256 digest")
	r.Digest = ""
	r.Size = 99
	w.refused(1, "The download of qits "+latest+" is 32 bytes, not the 99 the store announced. Nothing was replaced.")
	r.Size = 0
	r.Cut = true
	w.refused(1, "Cannot download "+r.URL+"/artifacts/daemons/qits-platform-access-cli/"+latest+": unexpected EOF")
	r.Cut = false
	r.Get = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }
	w.refused(1, "Your roles do not allow this (HTTP 403): GET "+r.URL)
	r.Get = nil
	for content, message := range map[string]string{
		script("2026.1015.1; echo x"): "says its version is '2026.1015.1 x', not " + latest + ". Nothing was replaced.",
		"#!/bin/sh\nexit 3\n":         "does not run (-V: exit status 3). Nothing was replaced.",
		"no program":                  "does not run (exec format error). Nothing was replaced.",
	} {
		r.File = []byte(content)
		w.refused(1, message)
	}
}

func TestAListThatNamesNoRelease(t *testing.T) {
	w := newWorld(t)
	for body, message := range map[string]string{
		`{"daemons":[]}`: "names no released version of qits-platform-access-cli.",
		`{"daemons":[{"name":"qits-platform-access-cli","latestVersion":"1-SNAPSHOT"}]}`: "is not a release version.",
		`<html>`: "cannot be read",
	} {
		w.registry.List = func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }
		w.refused(1, message)
	}
}

func TestWhereItRefuses(t *testing.T) {
	w := newWorld(t)
	w.version = "unknown"
	w.refused(1, "This build of qits does not know its version")
	w.version = running
	for name, message := range map[string]string{
		"QITS_PLATFORM":    "qits does not update itself inside the platform",
		"QITS_TOKEN":       "qits does not update itself in a workspace with QITS_TOKEN",
		"QITS_TOKEN_FILE":  "qits does not update itself in a workspace with QITS_TOKEN",
		"QITS_MCP_SERVICE": "qits does not update itself in the MCP service.",
	} {
		w.env[name] = "true"
		w.refused(2, message)
		if out, err := w.run("background"); out != "" || err != nil {
			t.Error(out, err)
		}
		delete(w.env, name)
	}
	if calls := w.registry.Calls(); len(calls) > 0 {
		t.Error(calls)
	}
	os.Remove(filepath.Join(w.config(), "t.json"))
	w.refused(2, "qits login")
	if _, err := os.Stat(stateFile(w.config())); err == nil {
		t.Error("a state was written")
	}
}

func TestAFileThatIsNoInstallationStays(t *testing.T) {
	w := newWorld(t)
	installed := w.installed
	w.installed = ""
	if _, err := w.run(); err == nil || !strings.Contains(err.Error(), "does not run from an installed qits") {
		t.Error(err)
	}
	w.installed = installed
	w.is(running)
	for name, want := range map[string]bool{"qits": true, "qits-publish": true, "java": false, "update.test": false, "qits.test": false} {
		if isInstallation("/x/qits/"+name) != want {
			t.Error(name)
		}
	}
	if got := Installed(); got != "" {
		t.Error("this test is no installation:", got)
	}
}

func TestAReadOnlyFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Fatal("root may write everywhere: run the tests as another user")
	}
	w := newWorld(t)
	os.Chmod(w.bin, 0o555)
	w.run("background")
	if said := readState(w.config()).failure; said != "qits "+latest+" is released, but "+w.bin+" is not writable, so qits "+running+
		" cannot replace itself. Run `qits update` to see how to install it." {
		t.Error(said)
	}
	if calls := fmt.Sprint(w.registry.Calls()); calls != "[GET]" {
		t.Error(calls)
	}
	cache := filepath.Join(w.env["XDG_CACHE_HOME"], "qits")
	kept := filepath.Join(cache, "qits-"+latest)
	w.refused(1, "qits "+latest+" is released, but "+w.bin+" is not writable, so qits "+running+" cannot replace itself.\n"+
		"The new version is downloaded and checked. Install it with:\n  sudo install -m 755 "+kept+" "+w.installed)
	if got, _ := os.ReadFile(kept); string(got) != script(latest) {
		t.Error(string(got))
	}
	if files, _ := os.ReadDir(cache); len(files) != 1 {
		t.Error(files)
	}
	// The cache cannot be written either, or is not known.
	os.Remove(kept)
	os.Mkdir(kept, 0o755)
	w.write(filepath.Join(kept, "x"), "", 0o644)
	w.refused(1, "Cannot keep the download in "+cache)
	os.Chmod(cache, 0o555)
	w.refused(1, "Cannot write in "+cache+": permission denied.")
	os.Chmod(cache, 0o755)
	w.env["XDG_CACHE_HOME"] = filepath.Join(w.installed, "x")
	w.refused(1, "Cannot write in "+w.env["XDG_CACHE_HOME"])
	delete(w.env, "XDG_CACHE_HOME")
	w.refused(1, "HOME is not set")
}

func TestADownloadOfAKilledProcessIsCleared(t *testing.T) {
	w := newWorld(t)
	old, fresh := filepath.Join(w.bin, ".qits-update-1.tmp"), filepath.Join(w.bin, ".qits-update-2.tmp")
	w.write(old, "", 0o600)
	w.write(fresh, "", 0o600)
	before := time.Now().Add(-2 * time.Hour)
	os.Chtimes(old, before, before)
	if _, err := w.run(); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the old one stayed")
	}
	if os.Remove(fresh) != nil {
		t.Error("the fresh one went")
	}
	w.is(latest)
}

// Somebody else replaces the file while this update downloads.
func TestAnotherUpdateWasFirst(t *testing.T) {
	for theirs, want := range map[string]string{
		latest:         "Another run has already updated qits to " + latest + ".\n",
		"2026.1016.1":  "Another run has already updated qits to 2026.1016.1.\n",
		"2026.1.1":     "",
		"not-a-number": "",
	} {
		w := newWorld(t)
		w.registry.Get = func(rw http.ResponseWriter, _ *http.Request) {
			w.write(w.installed+".new", script(theirs), 0o755)
			os.Rename(w.installed+".new", w.installed)
			fmt.Fprint(rw, script(latest))
		}
		out, err := w.run()
		if out != want || (err == nil) != (want != "") || err != nil && !strings.Contains(err.Error(), "was changed during the update") {
			t.Errorf("%s: %q %v", theirs, out, err)
		}
		w.is(theirs)
	}
}

func TestTheBackgroundRun(t *testing.T) {
	w := newWorld(t)
	quiet := func() {
		t.Helper()
		if out, err := w.run("background"); out != "" || err != nil {
			t.Error(out, err)
		}
	}
	w.registry.List = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(503)
		fmt.Fprint(w, `{"message":"down"}`)
	}
	quiet()
	got := readState(w.config())
	if got.failure != "qits could not update itself: GET "+w.registry.URL+"/artifacts/api/repositories/daemons/daemons answered HTTP 503: down. Run `qits update` to try again." ||
		time.Since(got.checkedAt) > time.Minute {
		t.Error(got)
	}
	w.is(running)
	w.registry.List = nil
	quiet()
	if got := readState(w.config()); got.failure != "" || got.checkedAt.IsZero() {
		t.Error(got)
	}
	w.is(latest)
	w.version = latest
	quiet()
	if got := readState(w.config()); got.failure != "" {
		t.Error(got)
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"2026.1015.1", "2026.919.40352", true}, {"2026.919.40352", "2026.1015.1", false},
		{"2026.1.1", "2026.1.1", false}, {"2026.1", "2026.1.0", false}, {"2026.1.0.1", "2026.1", true},
		{"2026.01.1", "2026.1.1", false}, {"99999999999999999999", "9999999999999999999", true},
		{"2026.1-x", "2025.1", false}, {"2026.1", "unknown", false}, {"2026..1", "2025.1", false},
		{strings.Repeat("9", 65), "1", false},
	} {
		if newer(c.a, c.b) != c.want {
			t.Error(c)
		}
	}
}

func TestADownloadMayPause(t *testing.T) {
	w := newWorld(t)
	w.registry.Get = testkit.Pauses(200*time.Millisecond, binary, "one", "two")
	var got strings.Builder
	from := store{&platform.Platform{Env: w.env, Silence: 20 * time.Millisecond}}
	if err := from.download(t.Context(), latest, &got); err != nil || got.String() != "onetwo" {
		t.Errorf("%q %v", got.String(), err)
	}
}
