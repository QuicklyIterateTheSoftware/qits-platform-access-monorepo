package adhoc

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// F12 and the update that does not wait for idle agents (qits-5151).

func plainText(lines []string) string {
	return safetext.Line(styles.ReplaceAllString(strings.Join(lines, " "), ""))
}

func TestTheSystemList(t *testing.T) {
	b := newBench(t, nobody)
	here := b.workspace(t, "ws-7", "l1")
	one := placed{ID: "a", Name: "adhoc-a", Workspace: "ws-7", Host: "laptop", Running: true, Daemon: "1.5", Image: "2.5", Outdated: true}
	current, silent, platforms := one, one, one
	current.Daemon, current.Outdated = "2.5", false
	silent.Daemon, silent.Outdated = "", false
	platforms.Platform, platforms.Daemon, platforms.Outdated = true, "", false
	for name, c := range map[string]struct {
		at   placed
		w    *workspace
		off  bool
		says []string
	}{
		"outdated":        {one, here, false, []string{"workspace ws-7", "1.5", "the current version is 2.5", "Update the workspace"}},
		"current":         {current, here, true, []string{"2.5", "is the current version", "it is current"}},
		"no daemon":       {silent, here, true, []string{"its daemon is not connected"}},
		"another machine": {one, nil, true, []string{"1.5", "only on laptop"}},
		"the platform's":  {platforms, nil, true, []string{"the platform updates its own workspaces"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 8)}
			a.crew.looking = true
			a.crew.w, a.crew.at = c.w, placed{ID: "a", Workspace: "ws-7"}
			a.gather([]placed{c.at}, true)
			a.press(t.Context(), []token{{key: "f12"}})
			got := plainText(a.head.render(140, 30))
			for _, want := range c.says {
				if !strings.Contains(got, want) {
					t.Errorf("no %q in %s", want, got)
				}
			}
			if !strings.Contains(got, "▸ Update the workspace") {
				t.Error("the entry is not marked:", got)
			}
			spot := a.head.links[1]
			for _, choose := range []func(){
				func() { a.press(t.Context(), []token{{raw: []byte("\r"), key: "enter"}}) },
				func() { a.mouse(t.Context(), mouse{column: spot.from, row: spot.row}) },
			} {
				a.head.open = systemTile
				a.head.render(140, 30)
				if choose(); (a.crew.asks == nil) != c.off {
					t.Error("asks:", a.crew.asks)
				}
				a.press(t.Context(), []token{{raw: []byte("x")}, {raw: []byte("\x1b"), key: "escape"}})
				if a.crew.asks != nil || a.head.sub1 != nil || len(a.input) != 0 {
					t.Error("Esc does not end the submenu, or a key got past it")
				}
			}
			a.head.open = systemTile
			if a.act(0); a.crew.asks != nil {
				t.Error("the workspace itself is no choice")
			}
		})
	}
}

func TestTheSystemTile(t *testing.T) {
	h := head{name: "adhoc-a", number: 1, loaded: true, heard: true}
	if got := plainText(h.render(120, 30)); !strings.Contains(got, "F5 0 waits   F6 message   F7 image   F8 voice   F12 system") {
		t.Error(got)
	}
	if got := plainText(h.render(105, 30)); strings.Contains(got, "F12") || !strings.Contains(got, "F5 0 waits   F6 message   F7 image   F8 voice") {
		t.Error("F12 drops before idle F8:", got)
	}
	if got := plainText(h.render(95, 30)); strings.Contains(got, "F12") || strings.Contains(got, "F8") || !strings.Contains(got, "F5 0 waits   F6 message   F7 image") {
		t.Error("idle F8 drops before F7:", got)
	}
	if got := plainText(h.render(80, 30)); strings.Contains(got, "F12") || strings.Contains(got, "F8") || strings.Contains(got, "F7") || !strings.Contains(got, "F5 0 waits   F6 message") {
		t.Error("F7 drops before F6:", got)
	}
	if got := plainText(h.render(75, 30)); strings.Contains(got, "F12") || strings.Contains(got, "F8") || strings.Contains(got, "F7") || strings.Contains(got, "F6") || !strings.Contains(got, "F5 0 waits") {
		t.Error("F6 drops at narrowest width:", got)
	}
	// Active F8 voice renders green highlight, clips long labels at 18 cells,
	// drops F12 before shrinking to "F8 voice ●", and stays visible on pending and noAgent screens.
	active := head{name: "adhoc-a", number: 1, loaded: true, heard: true, voiceAgent: "adhoc-very-long-agent-name-here"}
	activeLines := active.render(140, 30)
	wantClipped := "F8 voice: " + clipped(active.voiceAgent, 18)
	if !strings.Contains(activeLines[1], "\x1b[48;5;28;38;5;231m "+wantClipped+" ") {
		t.Errorf("active F8 missing green highlight or clipped label: %q", activeLines[1])
	}
	if got := plainText(active.render(120, 30)); strings.Contains(got, "F12") || !strings.Contains(got, wantClipped) {
		t.Errorf("F12 should drop before active F8 shrinks: %q", got)
	}
	if got := plainText(active.render(102, 30)); !strings.Contains(got, "F7 image   F8 voice ●") || strings.Contains(got, "F12") {
		t.Errorf("narrow active F8 should fall back to F8 voice ●: %q", got)
	}
	if got := plainText(active.render(80, 30)); !strings.Contains(got, "F8 voice ●") {
		t.Errorf("active F8 should remain visible at narrow width: %q", got)
	}
	// Active F8 stays visible and clickable on pending and noAgent screens.
	for name, ph := range map[string]head{
		"pending": {name: "adhoc-b", number: 1, pending: true, voiceAgent: "adhoc-a"},
		"noAgent": {name: noAgent, voiceAgent: "adhoc-a"},
	} {
		lines := ph.render(100, 30)
		if !strings.Contains(plainText(lines), "F8 voice: adhoc-a") {
			t.Errorf("%s: missing active F8 tile: %q", name, plainText(lines))
		}
		found := false
		for _, s := range ph.spots {
			if s.menu && s.tile == voiceTile {
				found = true
				if got, ok := ph.at(mouse{column: s.from, row: s.row}); !ok || !got.menu || got.tile != voiceTile {
					t.Errorf("%s: hit-test on F8 spot failed: %+v %v", name, got, ok)
				}
			}
		}
		if !found {
			t.Errorf("%s: F8 spot not registered in %+v", name, ph.spots)
		}
	}
	// Web mode omits F8 tile entirely (even if voiceAgent were set) and refuses F8 key cleanly.
	webHead := head{name: "adhoc-a", number: 1, loaded: true, heard: true, web: true, voiceAgent: "adhoc-a"}
	if got := plainText(webHead.render(140, 30)); strings.Contains(got, "F8") || !strings.Contains(got, "F7 image   F12 system") {
		t.Errorf("web mode should omit F8 tile: %q", got)
	}
	webAgent := &agent{head: head{name: "adhoc-a", number: 1, web: true}, web: true, crew: newCrew(t.Context(), &local{web: true}), input: make(chan []byte, 4)}
	webAgent.press(t.Context(), []token{{raw: []byte("\x1b[19~"), key: "f8"}, {raw: []byte("\x1b[19;5~"), key: "ctrl-f8"}})
	if !strings.Contains(webAgent.head.news, "voice is handled by the browser in web mode") || len(webAgent.input) != 0 {
		t.Errorf("web mode F8 refusal: news=%q leaked=%d", webAgent.head.news, len(webAgent.input))
	}
	// Without a workspace the key is the harness's.
	a := &agent{head: head{name: "adhoc-a"}, input: make(chan []byte, 1)}
	if got := plainText(a.head.render(200, 30)); strings.Contains(got, "F12") || strings.Contains(got, "F8") || strings.Contains(got, "F7") || strings.Contains(got, "F6") {
		t.Error(got)
	}
	if a.press(t.Context(), []token{{raw: []byte("\x1b[24~"), key: "f12"}}); a.head.open != noTile || len(a.input) != 1 {
		t.Error("open:", a.head.open)
	}
	for raw, want := range map[string]string{
		"\x1b[24~": "f12", "\x1b[24;1~": "f12", "\x1b[24;1:1~": "f12", "\x1b[24;1:3~": "released", "\x1b[24;65~": "f12", "\x1b[24;2~": "shift-f12", "\x1b[24;3~": "", "\x1b[24;6~": "",
		"\x1b[19~": "f8", "\x1b[19;1~": "f8", "\x1b[19;1:1~": "f8", "\x1b[19;1:3~": "released", "\x1b[19;5~": "ctrl-f8", "\x1b[19;2~": "shift-f8", "\x1b[19;3~": "", "\x1b[19;6~": "",
		"\x1b[18~": "f7", "\x1b[18;1~": "f7", "\x1b[18;1:1~": "f7", "\x1b[18;1:3~": "released", "\x1b[18;5~": "ctrl-f7", "\x1b[18;2~": "shift-f7", "\x1b[18;3~": "", "\x1b[18;6~": "",
	} {
		if got := keyOf([]byte(raw)); got != want {
			t.Errorf("%q is %q", raw, got)
		}
	}
}

func TestTheQuestionBeforeAnUpdate(t *testing.T) {
	b := newBench(t, nobody)
	a := &agent{crew: newCrew(t.Context(), nil)}
	c := a.crew
	c.w, c.at = b.workspace(t, "ws-7", "l1"), placed{ID: "a", Workspace: "ws-7"}
	one := placed{ID: "a", Name: "adhoc-a", Workspace: "ws-7", Running: true, Daemon: "1.5", Image: "2.5", Outdated: true, Activity: "IDLE"}
	other := one
	other.ID, other.Name = "b", "adhoc-b"
	a.gather([]placed{one, other}, true)
	a.openUpdateMenu()
	if a.head.sub1 == nil {
		t.Fatal("expected F12 update submenu to open")
	}
	q := a.head.sub1.items[0].label
	if !strings.Contains(q, "Update workspace ws-7 from 1.5 to 2.5?") || !strings.Contains(q, "Files and conversations stay") ||
		strings.Contains(q, "lost") || strings.Contains(q, "Working") || strings.Contains(q, "Lost") {
		t.Error(q)
	}
	if rendered := plainText(a.head.render(160, 30)); !strings.Contains(rendered, "▸ Update workspace") || !strings.Contains(rendered, "Cancel") {
		t.Error(rendered)
	}
	other.Activity, c.asks = "BUSY", nil
	c.drafts["a"] = c.w
	a.gather([]placed{one, other}, true)
	a.openUpdateMenu()
	if q := a.head.sub1.items[0].label; !strings.Contains(q, "Working now: adhoc-b. The current step is lost, and what runs in the background") ||
		!strings.Contains(q, "did not send to adhoc-a.") {
		t.Error(q)
	}
}

// updating shows two agents in one outdated workspace, both at work; the
// second one is shown.
func updatingBench(t *testing.T, prepare ...func(*bench)) (*bench, *person, chan error) {
	quick(t)
	b, p, done := parting(t, prepare...)
	b.cloud.do(func() {
		b.cloud.daemon, b.cloud.image = "1", "2"
		for _, one := range b.cloud.agents {
			one.Activity = "BUSY"
		}
	})
	return b, p, done
}

func (b *bench) asked() (n int) {
	b.cloud.do(func() { n = b.cloud.forced })
	return n
}

// confirm opens the list and says yes.
func (b *bench) confirm(t *testing.T, p *person) {
	t.Helper()
	p.types("\x1b[24~")
	eventually(t, "the list", func() bool { return p.sees("also while its agents work") })
	p.types("\r")
	eventually(t, "the update submenu", func() bool { return p.sees("▸ Update workspace") })
	p.types("\r")
}

// stopsOnceSeen has a container stop only when the person has seen the pending
// screen of the update.
func (b *bench) stopsOnceSeen(p *person) {
	b.docker.do(func() {
		ended := b.docker.ended
		b.docker.ended = func() {
			for until := time.Now().Add(failsAfter); !p.sees("Updating workspace ws-7 to 2") && time.Now().Before(until); {
				time.Sleep(5 * time.Millisecond)
			}
			ended()
		}
	})
}

func (b *bench) runsAnew(t *testing.T) {
	t.Helper()
	box := b.docker.box(b.boxName("ws-7"))
	if box == nil || !box.running || box.body["Labels"].(map[string]any)[labelLease] != "lease-2" {
		t.Errorf("the container: %+v", box)
	}
	w := b.workspace(t, "ws-7", "lease-2")
	if a := w.about(); a.Lease != "lease-2" || a.Ended != "" || a.Replacing || w.updating() {
		t.Errorf("%+v, updating %v", a, w.updating())
	}
	// One container of the old lease, one of the new: nobody ended or doubled it.
	n := 0
	b.docker.do(func() {
		for _, call := range b.docker.asked {
			if call == "POST /containers/"+b.boxName("ws-7")+"/start" {
				n++
			}
		}
	})
	if n != 2 || b.cloud.state("lease-2") != stateRunning {
		t.Error(n, "starts, the lease is", b.cloud.state("lease-2"))
	}
}

func TestAnUpdateWhileTheAgentsWork(t *testing.T) {
	b, p, done := updatingBench(t)
	p.types("\x1b[24~")
	eventually(t, "the list", func() bool { return p.sees("also while its agents work") })
	p.types("\r")
	eventually(t, "the update submenu", func() bool { return p.reads("Working now:") && p.sees("adhoc-one") && p.sees("▸ Update workspace") })
	p.shuts(t, "▸ Update workspace")
	p.shuts(t, "also while its agents work")
	if n := b.asked(); n != 0 || b.docker.box(b.boxName("ws-7")) == nil {
		t.Fatal("Esc updates")
	}
	b.stopsOnceSeen(p)
	p.forget()
	b.confirm(t, p)
	eventually(t, "the pending screen", func() bool { return p.sees("Updating workspace ws-7 to 2") })
	eventually(t, "the same agent", func() bool { return p.sees("ready-resumed-agent-made-up") })
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
	b.some(t, 5)
	b.runsAnew(t)
	if got := b.pulls(); !slices.Contains(got, "registry.test/qits/workspace:2") {
		t.Error("the image came with the start:", got)
	}
	b.cloud.do(func() {
		if b.cloud.forced == 0 || b.cloud.replaced != 1 || b.cloud.commands["agent-adhoc-one"] != "resumed-agent-adhoc-one" {
			t.Error(b.cloud.forced, b.cloud.replaced, b.cloud.commands)
		}
	})
	p.types("more")
	eventually(t, "its keys", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "more") })
	p.types("\x1d")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// The agents go on in the old container when nothing came of it.
func TestAnUpdateThatDoesNotBegin(t *testing.T) {
	for name, c := range map[string]struct {
		change func(b *bench)
		says   string
	}{
		"a service without force": {func(b *bench) { b.cloud.unforced = true }, "this platform cannot do it yet while an agent works"},
		"a service without it":    {func(b *bench) { b.cloud.refusal = http.StatusNotFound }, "this platform cannot do it yet. Stop every agent"},
		"current":                 {func(b *bench) { b.cloud.refusal, b.cloud.why = http.StatusConflict, codeDaemonCurrent }, "the workspace is current already"},
		"unknown":                 {func(b *bench) { b.cloud.refusal = http.StatusServiceUnavailable }, "It is not known whether the update began"},
		"no image":                {func(b *bench) { b.docker.do(func() { b.docker.pull = io.ErrUnexpectedEOF }) }, "version 2 cannot be fetched"},
	} {
		t.Run(name, func(t *testing.T) {
			b, p, done := updatingBench(t)
			b.cloud.do(func() { c.change(b) })
			before := b.dials()
			b.confirm(t, p)
			eventually(t, "the reason", func() bool { return p.sees(c.says) })
			eventually(t, "the agent again", func() bool { return b.dials() > before })
			w := b.workspace(t, "ws-7", "lease-1")
			eventually(t, "the mark goes", func() bool { return !w.updating() })
			b.some(t, 5)
			if box := b.docker.box(b.boxName("ws-7")); box == nil || !box.running || b.cloud.state("lease-1") != stateRunning || w.about().Ended != "" {
				t.Errorf("%+v %s %+v", box, b.cloud.state("lease-1"), w.about())
			}
			p.types("\x1d")
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
}

func TestAnUpdateWhoseContainerDoesNotStart(t *testing.T) {
	b, p, done := updatingBench(t)
	b.docker.do(func() { b.docker.refuse["POST /containers/create"] = "no space" })
	b.confirm(t, p)
	eventually(t, "the reason", func() bool { return p.sees("It did not work") && p.sees("no space") && p.sees("restore") })
	w := b.workspace(t, "ws-7", "lease-2")
	eventually(t, "the end", func() bool { return w.about().Ended != "" })
	if w.updating() {
		t.Error("still updating")
	}
	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// The person closes qits after the old container went: the background process
// goes on.
func TestAnUpdateWhoseTerminalCloses(t *testing.T) {
	closed := make(chan struct{})
	var asks atomic.Int32
	b, p, done := updatingBench(t, func(b *bench) {
		b.cloud.first = func(_ http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/replace") || asks.Add(1) == 1 {
				return false
			}
			select {
			case <-closed:
				return false
			case <-r.Context().Done():
				return true
			}
		}
	})
	w := b.workspace(t, "ws-7", "lease-1")
	w.replaces(b.call, service{b.call.Platform})
	ctx, stop := context.WithCancel(t.Context())
	gone := make(chan struct{})
	go func() { w.holdOn(ctx); close(gone) }()
	defer func() { stop(); <-gone }()
	b.cloud.do(func() { b.cloud.refusal, b.cloud.why = http.StatusConflict, codeStillStopping })
	b.confirm(t, p)
	eventually(t, "the old one goes", func() bool { return b.docker.box(w.name) == nil })
	p.types("\x1b[24~\x1bOS") // nothing about an agent that is not there; F4 is open
	eventually(t, "the workspaces", func() bool { return p.sees("q closes qits") })
	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
	}
	b.cloud.do(func() { b.cloud.refusal = 0 })
	close(closed)
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
	eventually(t, "all is written down", func() bool { return !w.updating() })
	b.runsAnew(t)
}

// Closing qits does not break off the start of the new container.
func TestAStartOutlivesItsTerminal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		longer, end := lasting(ctx, closing)
		defer end()
		stop()
		time.Sleep(closing - 1)
		synctest.Wait()
		if longer.Err() != nil {
			t.Error("ended too early")
		}
		time.Sleep(1)
		synctest.Wait()
		if longer.Err() == nil {
			t.Error("no end")
		}
	})
}

// A holder of an older qits knows neither replacements nor the mark of an
// update. It must not take the gap for the end, and holds the next lease.
func TestAnUpdateBesideAnOlderHolder(t *testing.T) {
	quick(t)
	b := newBench(t, nobody)
	b.cloud.do(func() {
		b.cloud.daemon, b.cloud.image = "1", "2"
		b.cloud.agents["a"] = &placed{ID: "a", Name: "adhoc-a", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Activity: "BUSY", Running: true, Created: time.Now()}
		b.cloud.leases["lease-1"] = "QUEUED"
	})
	w := b.workspace(t, "ws-7", "lease-1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	old := *w // it replaces nothing
	ctx, stop := context.WithCancel(t.Context())
	gone := make(chan struct{})
	go func() { old.holdOn(ctx); close(gone) }()
	defer func() { stop(); <-gone }()
	b.some(t, 2)
	w.replaces(b.call, service{b.call.Platform})
	if began, err := w.update(t.Context(), placed{ID: "a", Name: "adhoc-a", Image: "2"}, nil, nil); err != nil || !began {
		t.Fatal(began, err)
	}
	b.some(t, 5)
	b.runsAnew(t)
	// A second terminal that asked for the same comes too late, and is content.
	if began, err := w.update(t.Context(), placed{ID: "a", Name: "adhoc-a", Image: "2"}, nil, nil); err != nil || !began {
		t.Error(began, err)
	}
	b.runsAnew(t)
}

func TestASecondTerminalFollowsTheUpdate(t *testing.T) {
	b, p, done := updatingBench(t)
	second := *b.call
	other := &bench{docker: b.docker, cloud: b.cloud, inside: b.inside, home: b.home, call: &second, errs: &bytes.Buffer{}}
	second.Err = other.errs
	q := newPerson(t, other)
	other.line(map[string]any{"agent": "adhoc-one"})
	ended := make(chan error, 1)
	go func() { ended <- restore(t.Context(), other.call) }()
	eventually(t, "the second terminal", func() bool { return q.sees("ready-command-agent-adhoc-one") })
	b.confirm(t, p)
	eventually(t, "the first one", func() bool { return p.sees("ready-resumed-agent-made-up") })
	eventually(t, "the second one", func() bool { return q.sees("ready-resumed-agent-adhoc-one") })
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
	b.runsAnew(t)
	p.types("\x1d")
	q.types("\x1d")
	for _, one := range []chan error{done, ended} {
		if err := <-one; err != nil {
			t.Error(err)
		}
	}
}

// Afterwards a process of this version holds the workspace.
func TestTheHolderOfAnotherVersionGivesWay(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "lease-1")
	path := otherQits(t)
	begin := func(words ...string) *exec.Cmd {
		t.Helper()
		return holder(t, path, w.file(".background.lock"), words...)
	}
	var spawned []string
	spawn := func(words ...string) { spawned = append(spawned, strings.Join(words, " ")) }

	// Whatever else has the lock is left alone.
	for _, words := range [][]string{{"agents", "adhoc", "hold", "ws-8", "l"}, {"agents", "adhoc", "new"}, {"hold", "ws-7"}} {
		one := begin(words...)
		w.takeOver(t.Context(), spawn)
		if pid, err := private.Holder(w.file(".background.lock")); err != nil || pid != one.Process.Pid || len(spawned) != 0 {
			t.Error(words, pid, err, spawned)
		}
		_ = one.Process.Kill()
		_ = one.Wait()
	}
	old := begin("agents", "adhoc", "hold", "ws-7", "lease-1")
	w.takeOver(t.Context(), spawn)
	if err := old.Wait(); err == nil || !strings.Contains(err.Error(), "terminated") {
		t.Error("the old one:", err)
	}
	if !slices.Equal(spawned, []string{"agents adhoc hold ws-7 lease-1"}) {
		t.Error(spawned)
	}
	// Without any, one is started.
	w.takeOver(t.Context(), spawn)
	if len(spawned) != 2 {
		t.Error(spawned)
	}
}

func TestHowFarTheImageIs(t *testing.T) {
	show := &pending{}
	to := &pulled{show: show, parts: map[string]bool{}}
	for _, step := range []struct{ text, want string }{
		{"2026.1: Pulling from qits/workspace\n", "2026.1: Pulling from qits/workspace"},
		{"aa: Already exists\nbb: Pulling fs layer\ncc: Pulling fs", "1 of 2 parts are here"},
		{" layer\nbb: Download complete\n", "1 of 3 parts are here"},
		{"bb: Pull complete\nDigest: sha256:1\n", "2 of 3 parts are here"},
	} {
		if _, err := io.WriteString(to, step.text); err != nil || show.detail != step.want {
			t.Errorf("%q: %q, %v", step.text, show.detail, err)
		}
	}
	other := &pulled{show: show, parts: map[string]bool{}}
	_, _ = io.WriteString(other, "  10% (1.0 MiB of 10.0 MiB, 1.0 MiB/s)\n")
	if show.detail != "10% (1.0 MiB of 10.0 MiB, 1.0 MiB/s)" {
		t.Error(show.detail)
	}
	if text := plainText([]string{show.picture(100, 20)}); !strings.Contains(text, "10%") {
		t.Error(text)
	}
}
