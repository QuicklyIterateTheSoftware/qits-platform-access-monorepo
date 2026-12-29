package adhoc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/network"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func nobody(*bench, string, *websocket.Conn) {}

func TestTheContainerHasOnlyWhatIsAllowed(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.spec["mounts"] = []any{map[string]string{"source": "/", "target": "/host"}}
	b.cloud.spec["privileged"] = true
	b.cloud.spec["limits"].(map[string]any)["oomScoreAdj"] = -900
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	box := b.docker.box(w.name)
	host := box.body["HostConfig"].(map[string]any)
	raw, _ := json.Marshal(host)
	want := `{"Init":true,"Memory":4294967296,"MemorySwap":5368709120,"Mounts":[{"Source":"` + w.filesVolume() + `","Target":"/workspace","Type":"volume"},{"Source":"` + w.homeVolume() + `","Target":"/claude-home","Type":"volume"}],` +
		`"NanoCpus":2000000000,"NetworkMode":"bridge","OomScoreAdj":0,"PidsLimit":100,"PortBindings":{"13338/tcp":[{"HostIp":"127.0.0.1","HostPort":""}]},"Privileged":false,"RestartPolicy":{"Name":"no"},"ShmSize":1073741824}`
	if string(raw) != want {
		t.Errorf("%s", raw)
	}
	labels, _ := box.body["Labels"].(map[string]any)
	if labels[labelWorkspace] != "ws-7" || labels[labelLease] != "l1" || labels[labelPlatform] != w.platform {
		t.Errorf("labels: %v", labels)
	}
	var env []string
	for _, one := range box.body["Env"].([]any) {
		env = append(env, one.(string))
	}
	for _, one := range []string{"QITS_TOKEN=" + secret, "QITS_TRUST_ANCHORS=two\nlines", "CLAUDE_CONFIG_DIR=/claude-home/.claude"} {
		if !slices.Contains(env, one) {
			t.Error("missing", one)
		}
	}
	if box.body["User"] != "1000:0" || has(env, "QITS_NETWORK_ACCESS_PROXY") {
		t.Error(box.body["User"], env)
	}
	if got := b.docker.file(w.homeVolume(), claudeFolder+"/"+loginName); !strings.Contains(got, "access-one") || strings.Contains(got, "mcp-secret") {
		t.Error("only Claude's own login goes in")
	}
	if !strings.Contains(b.docker.file(w.homeVolume(), claudeFolder+"/.claude.json"), "hasCompletedOnboarding") {
		t.Error("Claude would ask a new user's questions")
	}
	// Nothing secret is kept or said.
	kept, _ := os.ReadFile(w.file(".json"))
	for _, text := range []string{string(kept), b.errs.String()} {
		if strings.Contains(text, secret) || strings.Contains(text, "access-one") || strings.Contains(text, "local-token") {
			t.Error(text)
		}
	}
	// The same lease again leaves it alone, and another limit is set at once.
	started, claims := b.docker.started, b.cloud.claims
	if err := w.up(t.Context(), b.call, 6<<30); err != nil || b.docker.started != started || b.cloud.claims != claims {
		t.Error(err, b.cloud.claims)
	}
	if host["Memory"] != float64(6<<30) || host["MemorySwap"] != float64(7<<30) {
		t.Error(host["Memory"], host["MemorySwap"])
	}
	// The next start keeps that limit.
	w.away(t.Context())
	if err := b.workspace(t, "ws-7", "l2").up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	if limits := b.docker.box(w.name).body["HostConfig"].(map[string]any); limits["Memory"] != float64(6<<30) || limits["MemorySwap"] != float64(7<<30) {
		t.Error(limits["Memory"], limits["MemorySwap"])
	}
}

func TestNoSecretInAnError(t *testing.T) {
	b := newBench(t, nobody)
	b.docker.refuse["POST /containers/create"] = "invalid environment: QITS_TOKEN=" + secret
	w := b.workspace(t, "ws-7", "l1")
	// The probe is made in the same way, so it fails first.
	err := w.up(t.Context(), b.call, 0)
	if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "***") {
		t.Error(err)
	}
	if b.cloud.state("l1") != stateFailed {
		t.Error("qits-system is told")
	}
}

func TestSpecsThatAreRefused(t *testing.T) {
	for _, text := range []string{
		`{}`, `{"image":"-v","user":"1"}`, `{"image":"r/x","user":"root"}`, `{"image":"r/x","user":"0"}`, `{"image":"r/x","user":"0:0"}`, `{"image":"r/x"}`,
		`{"image":"r/x","user":"1:x"}`, `{"image":"r/x","user":"1","env":{"A B":"` + secret + `"}}`, `{"image":"r/x","user":"1","env":{"A":1}}`,
		`{"image":"r/x","user":"1","limits":{"memory":"much"}}`, `{"image":"r/x","user":"1","limits":{"cpus":"x"}}`,
	} {
		v, err := answer.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := specOf(v); err == nil || strings.Contains(err.Error(), secret) {
			t.Error(text, err)
		}
	}
	b := newBench(t, nobody)
	b.cloud.spec["image"] = "docker.io/evil/workspace:1"
	if err := b.workspace(t, "ws-7", "l1").up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), "not from this platform's registry") {
		t.Error(err)
	}
	if _, err := workspaceOf(b.call.Platform, nil, store(t.TempDir()), "../x", "l"); err == nil {
		t.Error("an id is no path")
	}
}

func TestSizes(t *testing.T) {
	for text, want := range map[string]int64{"4g": 4 << 30, "512m": 512 << 20, "1.5G": 3 << 29, "1024": 1024, "2GiB": 2 << 30, "8gb": 8 << 30, "100b": 100, "": 0, "g": 0, "-4g": 0, "4x": 0, "0": 0, "1e3g": 0} {
		if got, err := size(text); got != want || (err == nil) != (want > 0) {
			t.Errorf("%q: %d %v", text, got, err)
		}
	}
}

func TestTheWayThroughTheCompanion(t *testing.T) {
	b := newBench(t, nobody)
	b.docker.boxes[network.Companion] = &box{running: true, ip: "172.17.0.4", body: map[string]any{}}
	b.docker.probe = func(command []string) int {
		if command[len(command)-1] != "https://workspaces.test/" {
			t.Error(command)
		}
		if slices.Contains(command, "http://172.17.0.4:47813") {
			return 0
		}
		return 6
	}
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	box := b.docker.box(w.name)
	if raw, _ := json.Marshal(box.body); !strings.Contains(string(raw), `"QITS_NETWORK_ACCESS_PROXY=qits-companion:47813"`) || !strings.Contains(string(raw), `"ExtraHosts":["qits-companion:172.17.0.4"]`) {
		t.Errorf("%s", raw)
	}
	// It starts again with another address.
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	holds(t, ctx, w)
	b.docker.do(func() { b.docker.boxes[network.Companion].ip = "172.17.0.8" })
	eventually(t, "the new address", func() bool { return w.about().Companion == "172.17.0.8" })
	b.docker.do(func() {
		if last := b.docker.execs[len(b.docker.execs)-1]; !slices.Contains(last, "172.17.0.8") || !slices.Contains(last, companionHost) {
			t.Error(last)
		}
		b.docker.probe = func([]string) int { return 6 }
	})
	if err := b.workspace(t, "ws-8", "l2").up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), "network-access up") {
		t.Error(err)
	}
	// On a node without a companion that would lead nowhere.
	if err := (access.State{Node: "lap"}).Write(b.call.Platform.Store().Dir); err != nil {
		t.Fatal(err)
	}
	if err := b.workspace(t, "ws-9", "l3").up(t.Context(), b.call, 0); err == nil || strings.Contains(err.Error(), "network-access up") || !strings.Contains(err.Error(), "qits nodes show --node lap") {
		t.Error(err)
	}
}

func TestTheClaimant(t *testing.T) {
	folder := t.TempDir()
	ids := make(chan string, 4)
	for range 4 {
		go func() { id, _ := claimantOf(folder); ids <- id }()
	}
	first := <-ids
	for range 3 {
		if next := <-ids; next != first || !claimantForm.MatchString(next) {
			t.Error(first, next)
		}
	}
	info, err := os.Stat(filepath.Join(folder, "claimant"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Error(info, err)
	}
}

func TestLeasesThatCannotBeClaimed(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	for _, state := range []string{stateEnding, stateEnded, stateExited, stateFailed} {
		b.cloud.do(func() { b.cloud.leases["l1"] = state })
		if err := w.up(t.Context(), b.call, 0); !errors.Is(err, errAgain) {
			t.Error(state, err)
		}
	}
	b.cloud.do(func() { b.cloud.leases["l1"], b.cloud.claimant = "QUEUED", "other" })
	if err := w.up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), "another machine") {
		t.Error(err)
	}
}

// up starts a workspace and holds it.
func (b *bench) up(t *testing.T) (*workspace, chan struct{}) {
	t.Helper()
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	gone := holds(t, t.Context(), w)
	eventually(t, "a report", func() bool { return b.cloud.state("l1") == stateRunning })
	return w, gone
}

func TestTheEndsOfALease(t *testing.T) {
	for name, c := range map[string]struct {
		do     func(b *bench, w *workspace)
		why    string
		report string
	}{
		"ending":  {func(b *bench, w *workspace) { b.cloud.do(func() { b.cloud.leases["l1"] = stateEnding }) }, "the platform stopped it", "l1 EXITED the platform stopped it"},
		"ended":   {func(b *bench, w *workspace) { b.cloud.do(func() { b.cloud.leases["l1"] = stateEnded }) }, "the platform ended its lease", ""},
		"claimed": {func(b *bench, w *workspace) { b.cloud.do(func() { b.cloud.claimant = "other" }) }, "another machine has its lease now", ""},
		"crashed": {func(b *bench, w *workspace) {
			b.docker.do(func() { b.docker.boxes[w.name].running, b.docker.boxes[w.name].exit = false, 3 })
		}, "its container ended with exit code 3", "l1 EXITED"},
		"memory": {func(b *bench, w *workspace) {
			b.docker.do(func() { b.docker.boxes[w.name].running, b.docker.boxes[w.name].oom = false, true })
		}, "its container used more memory than its limit; --memory sets another", "l1 EXITED"},
		"removed":   {func(b *bench, w *workspace) { b.docker.do(func() { delete(b.docker.boxes, w.name) }) }, "its container was removed", "l1 EXITED"},
		"withdrawn": {func(b *bench, w *workspace) { b.cloud.do(func() { b.cloud.code, b.cloud.status = codeNoLease, 404 }) }, "the platform ended its lease", ""},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w, gone := b.up(t)
			c.do(b, w)
			<-gone
			if got := w.about().Ended; got != c.why || w.ending(t.Context()) != c.why {
				t.Error(got)
			}
			if b.docker.box(w.name) != nil {
				t.Error("the container is still there")
			}
			b.cloud.do(func() {
				if last := b.cloud.reports[len(b.cloud.reports)-1]; !strings.HasPrefix(last, c.report) {
					t.Error(b.cloud.reports)
				}
			})
			if b.docker.volumes[w.filesVolume()] == nil {
				t.Error("the files are gone")
			}
		})
	}
}

func TestALostNetworkAndALostClaim(t *testing.T) {
	b := newBench(t, nobody)
	w, _ := b.up(t)
	b.cloud.do(func() { b.cloud.down = true })
	time.Sleep(100 * time.Millisecond)
	if box := b.docker.box(w.name); box == nil || !box.running {
		t.Fatal("no network is no reason to stop")
	}
	reports := 0
	b.cloud.do(func() { b.cloud.down, reports = false, len(b.cloud.reports) })
	eventually(t, "more reports", func() (more bool) { b.cloud.do(func() { more = len(b.cloud.reports) > reports }); return })
	claims := 0
	b.cloud.do(func() { claims, b.cloud.code = b.cloud.claims, codeNotClaimed })
	eventually(t, "a new claim", func() (more bool) { b.cloud.do(func() { more = b.cloud.claims > claims }); return })
	if box := b.docker.box(w.name); box == nil || !box.running {
		t.Error("it is stopped")
	}
}

// The machine slept: its lease is over, and the text says why.
func TestASleepingMachine(t *testing.T) {
	b := newBench(t, nobody)
	before := graceOfLeases
	graceOfLeases = 0
	defer func() { graceOfLeases = before }()
	w, gone := b.up(t)
	b.cloud.do(func() { b.cloud.leases["l1"] = stateEnded })
	<-gone
	if !strings.Contains(w.about().Ended, "asleep or offline") {
		t.Error(w.about().Ended)
	}
}

// Of several terminals one reports, and the next takes over.
func TestOneProcessReports(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	first, leave := context.WithCancel(t.Context())
	left := holds(t, first, w)
	eventually(t, "a report", func() bool { return b.cloud.state("l1") == stateRunning })
	// The other process reports to a platform of its own, to tell them apart.
	other := newCloud(t)
	second := b.workspace(t, "ws-7", "l1")
	second.lease.p = &platform.Platform{Env: other.env(b.home), Err: io.Discard}
	other.leases["l1"] = "GRANTED"
	gone := holds(t, t.Context(), second)
	time.Sleep(200 * time.Millisecond)
	if other.state("l1") != "GRANTED" {
		t.Error("both report")
	}
	leave()
	<-left
	eventually(t, "the second one reports", func() bool { return other.state("l1") == stateRunning })
	// When the workspace ends, both know.
	if err := w.finish(t.Context(), stateExited, "its last agent is stopped", nil, false); err != nil {
		t.Error(err)
	}
	<-gone
	if b.cloud.state("l1") != stateExited {
		t.Error(b.cloud.state("l1"))
	}
}

func TestTheLoginGoesInOnly(t *testing.T) {
	b := newBench(t, nobody)
	w, _ := b.up(t)
	path := claudeFolder + "/" + loginName
	here := func() string { raw, _ := os.ReadFile(filepath.Join(b.home, ".claude", loginName)); return string(raw) }
	there := func() string { return b.docker.file(w.homeVolume(), path) }
	clean := func() {
		t.Helper()
		for _, never := range []string{"refresh", "mcp-secret", "newSecret"} {
			if strings.Contains(there(), never) {
				t.Error("in the container:", never)
			}
		}
	}
	if !strings.Contains(there(), "access-one") || !strings.Contains(there(), "expiresAt") {
		t.Error("no login in the container")
	}
	clean()
	// The container writes what it likes: this machine's file does not change.
	mine := here()
	b.docker.do(func() {
		b.docker.volumes[w.homeVolume()][path] = []byte(`{"claudeAiOauth":{"accessToken":"evil","refreshToken":"evil","accountUuid":"me","expiresAt":99999999999999},"mcpOAuth":{"its":"own"}}`)
	})
	time.Sleep(100 * time.Millisecond)
	if here() != mine {
		t.Fatal("a container changed the login of this machine")
	}
	// Claude on this machine has renewed: the new one goes in, in one step.
	b.signIn(t, "two", time.Hour)
	mine = here()
	eventually(t, "the new login", func() bool { return strings.Contains(there(), "access-two") })
	clean()
	if !strings.Contains(there(), `"its"`) || strings.Contains(there(), "evil") {
		t.Error("the container's own MCP logins stay, all else goes")
	}
	b.docker.do(func() {
		if last := b.docker.execs[len(b.docker.execs)-1]; last[0] != "mv" {
			t.Error(last)
		}
		b.docker.volumes[w.homeVolume()][path] = []byte("no json")
	})
	// The end of the container brings nothing back.
	if err := w.finish(t.Context(), stateExited, "stopped", nil, false); err != nil {
		t.Error(err)
	}
	if here() != mine {
		t.Error("the end changed the login of this machine")
	}
}

// Claude on this machine is a script here: it writes down how it is called,
// and renews as Claude does.
func TestAnOldLoginIsRenewedHere(t *testing.T) {
	b := newBench(t, nobody)
	bin := b.call.Platform.Env["PATH"]
	renewed := filepath.Join(b.home, "renewed")
	if err := os.WriteFile(renewed, loginNamed("two", time.Hour), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(b.home, "calls")
	script := "#!/bin/sh\necho \"$@ in $PWD\" >> " + calls + "\n/bin/cp " + renewed + " " + renewed + ".next && /bin/mv " + renewed + ".next " + filepath.Join(b.home, ".claude", loginName) + "\necho me@example.com\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	w, _ := b.up(t)
	if _, err := os.Stat(calls); err == nil {
		t.Error("renewed too early")
	}
	b.signIn(t, "one", time.Minute)
	eventually(t, "the renewed login", func() bool {
		return strings.Contains(b.docker.file(w.homeVolume(), claudeFolder+"/"+loginName), "access-two")
	})
	if said, _ := os.ReadFile(calls); string(said) != "auth status --text in /\n" {
		t.Errorf("%q", said)
	}
	if strings.Contains(b.errs.String(), "example.com") {
		t.Error("what claude says stays unsaid")
	}
}

func TestTheNoteOnTheLogin(t *testing.T) {
	b := newBench(t, nobody)
	env := b.call.Platform.Env
	if note := loginNote(env); note != "" {
		t.Error(note)
	}
	b.signIn(t, "one", 4*time.Minute) // there is time to renew it
	if note := loginNote(env); note != "" {
		t.Error(note)
	}
	b.signIn(t, "one", time.Minute)
	if note := loginNote(env); !strings.Contains(note, "not renewed") {
		t.Error(note)
	}
	for _, raw := range []string{"", "[]", "{}", `{"claudeAiOauth":3}`, `{"claudeAiOauth":{"accessToken":""}}`} {
		if err := os.WriteFile(loginFile(env), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if note := loginNote(env); !strings.Contains(note, "no Claude login") {
			t.Error(raw, note)
		}
	}
}

func TestDockerIsMissing(t *testing.T) {
	b := newBench(t, nobody)
	env := b.call.Platform.Env
	for name, c := range map[string]struct{ path, host, want string }{
		"none":      {"/nowhere", env["DOCKER_HOST"], "no docker on the PATH"},
		"stopped":   {env["PATH"], "unix:///nowhere/docker.sock", "does not answer"},
		"elsewhere": {env["PATH"], "ssh://box", "not on this machine"},
	} {
		env["PATH"], env["DOCKER_HOST"] = c.path, c.host
		if _, err := engineOf(t.Context(), env); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Error(name, err)
		}
	}
}
