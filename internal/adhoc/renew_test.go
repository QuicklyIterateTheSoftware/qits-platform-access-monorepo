package adhoc

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// The update of qits itself (qits-5299).

// newerQits makes that version the newest qits; installing it ends with err.
func newerQits(t *testing.T, version string, err error) {
	t.Helper()
	newest, renew := newestQits, renewQits
	newestQits = func(context.Context, *handwritten.Call) (string, error) { return version, nil }
	renewQits = func(context.Context, *handwritten.Call) (string, error) { return "/bin/new-qits", err }
	t.Cleanup(func() { newestQits, renewQits = newest, renew })
}

func TestTheSystemListOffersANewerQits(t *testing.T) {
	b := newBench(t, nobody)
	here := b.workspace(t, "ws-7", "l1")
	one := placed{ID: "a", Name: "adhoc-a", Workspace: "ws-7", Host: "laptop", Running: true, Daemon: "1.5", Image: "2.5", Outdated: true}
	current, silent := one, one
	current.Daemon, current.Outdated = "2.5", false
	silent.Daemon, silent.Outdated = "", false
	for name, c := range map[string]struct {
		at        placed
		w         *workspace
		line, ask string
	}{
		"both":            {one, here, "Update the workspace and qits", "Before that, qits goes to 9.1"},
		"only qits":       {current, here, "Update qits", "Update qits from 8.0 to 9.1? It starts again in this terminal. The agents go on."},
		"no daemon":       {silent, here, "Update qits", "Update qits from 8.0 to 9.1?"},
		"another machine": {current, nil, "only on laptop", ""},
	} {
		t.Run(name, func(t *testing.T) {
			a := &agent{crew: newCrew(t.Context(), &local{call: &handwritten.Call{Version: "8.0"}})}
			a.crew.w, a.crew.at, a.crew.newest = c.w, placed{ID: "a", Workspace: "ws-7"}, "9.1"
			a.gather([]placed{c.at}, true)
			a.head.open = systemTile
			if got := plainText(a.head.render(200, 30)); !strings.Contains(got, c.line) {
				t.Error(got)
			}
			a.act(1)
			var info string
			if a.head.sub1 != nil && len(a.head.sub1.items) > 0 {
				info = a.head.sub1.items[0].label
			}
			if !strings.Contains(info, c.ask) || (info == "") != (c.ask == "") {
				t.Error("asks:", info)
			}
			if name == "both" {
				if rendered := plainText(a.head.render(200, 30)); !strings.Contains(rendered, "▸ Update workspace and qits") || !strings.Contains(rendered, "  Update qits only") {
					t.Error("expected both update options in F12 submenu:", rendered)
				}
			}
		})
	}
}

// asksFor opens the list and says yes.
func asksFor(t *testing.T, p *person, line, question string) {
	t.Helper()
	p.types("\x1b[24~")
	eventually(t, "the list", func() bool { return p.sees(line) })
	p.types("\r")
	eventually(t, "the submenu", func() bool { return p.reads(question) && p.sees("▸ Update workspace and qits") })
	p.types("\r")
}

func restarts(t *testing.T, err error, want ...string) {
	t.Helper()
	var next *handwritten.Restart
	if !errors.As(err, &next) || next.Program != "/bin/new-qits" || !slices.Equal(next.Args, want) {
		t.Errorf("%v, not %q", err, want)
		if next != nil {
			t.Errorf("%q", next.Args)
		}
	}
}

func TestAnUpdateBeginsWithQits(t *testing.T) {
	newerQits(t, "9.1", nil)
	b, p, done := updatingBench(t)
	asksFor(t, p, "Update the workspace and qits", "Before that, qits goes to 9.1")
	restarts(t, <-done, "agents", "adhoc", "restore", "made-up", "--update")
	if box := b.docker.box(b.boxName("ws-7")); b.asked() != 0 || box == nil || !box.running {
		t.Error("the old qits touched the workspace")
	}
}

// The new qits asks nothing: the person has said yes already.
func TestTheNewQitsGoesOnWithTheUpdate(t *testing.T) {
	b, p, done := updatingBench(t)
	p.types("\x1d")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	b.line(map[string]any{"agent": "adhoc-one", "update": true})
	q := newPerson(t, b)
	b.stopsOnceSeen(q)
	go func() { done <- restore(t.Context(), b.call) }()
	eventually(t, "the pending screen", func() bool { return q.sees("Updating workspace ws-7 to 2") })
	eventually(t, "the agent", func() bool { return q.sees("ready-resumed-agent-adhoc-one") })
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
	q.types("\x1d")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestOnlyQitsIsUpdated(t *testing.T) {
	newerQits(t, "9.1", nil)
	b, p, done := updatingBench(t)
	b.cloud.do(func() { b.cloud.daemon = "2" })
	p.types("\x1b[24~") // it asks again who is there
	eventually(t, "the list", func() bool { return p.sees("its agents go on") })
	p.types("\r")
	eventually(t, "the submenu", func() bool { return p.reads("The agents go on.") && p.sees("▸ Update qits") })
	p.types("\r")
	restarts(t, <-done, "agents", "adhoc", "restore", "made-up")
	if box := b.docker.box(b.boxName("ws-7")); b.asked() != 0 || box == nil || !box.running {
		t.Error("the workspace was touched")
	}
}

func TestUpdateQitsOnlyFromSubmenuWhenWorkspaceAlsoOutdated(t *testing.T) {
	newerQits(t, "9.1", nil)
	b, p, done := updatingBench(t)
	p.types("\x1b[24~")
	eventually(t, "the list", func() bool { return p.sees("Update the workspace and qits ›") })
	p.types("\x1b[C") // right arrow opens the update submenu
	eventually(t, "both update choices", func() bool {
		return p.sees("▸ Update workspace and qits") && p.sees("  Update qits only")
	})
	p.types("\x1b[B\r") // down to `Update qits only`, Enter
	restarts(t, <-done, "agents", "adhoc", "restore", "made-up")
	if box := b.docker.box(b.boxName("ws-7")); b.asked() != 0 || box == nil || !box.running {
		t.Error("the workspace was touched when only updating qits")
	}
}

func TestAFailedUpdateOfQitsDoesNotStopTheWorkspaces(t *testing.T) {
	newerQits(t, "9.1", failure.Failedf("no space left"))
	b, p, done := updatingBench(t)
	asksFor(t, p, "Update the workspace and qits", "Before that, qits goes to 9.1")
	eventually(t, "the agent", func() bool { return p.sees("ready-resumed-agent-made-up") })
	eventually(t, "the reason", func() bool { return p.sees("qits is not updated: no space left") })
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
	p.types("\x1d")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// While another process replaces the container its holder is left alone.
func TestTheHolderAtTheOpening(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "lease-1")
	var spawned []string
	spawn := func(words ...string) { spawned = append(spawned, strings.Join(words, " ")) }
	keepsHold(t.Context(), w, spawn)()
	lock, err := private.TryAcquire(w.file(".start.lock"))
	if err != nil || lock == nil {
		t.Fatal("the lock is kept", err)
	}
	keepsHold(t.Context(), w, spawn)()
	lock.Release()
	keepsHold(t.Context(), w, nil)()
	if want := "agents adhoc hold ws-7 lease-1"; !slices.Equal(spawned, []string{want, want}) {
		t.Error(spawned)
	}
}

// Whatever version came, and whatever the platform says afterwards, the update
// that goes on is one of the workspace, and it is one.
func TestTheNewQitsUpdatesOnce(t *testing.T) {
	b, p, done := updatingBench(t)
	p.types("\x1d")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	renews := 0
	newerQits(t, "9.1", nil)
	renewQits = func(context.Context, *handwritten.Call) (string, error) { renews++; return "/bin/new-qits", nil }
	b.cloud.do(func() { b.cloud.daemon = "" }) // the first look says nothing of the version
	b.line(map[string]any{"agent": "adhoc-one", "update": true})
	q := newPerson(t, b)
	go func() { done <- restore(t.Context(), b.call) }()
	q.types("\x1b[24~")
	eventually(t, "the list", func() bool { return q.sees("its daemon is not connected") })
	if b.asked() != 0 {
		t.Fatal("it updates what it does not know")
	}
	b.cloud.do(func() { b.cloud.daemon = "1" })
	q.types("\x1b[24~\x1b[24~") // looks again
	eventually(t, "the agent", func() bool { return q.sees("ready-resumed-agent-adhoc-one") })
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
	n := b.asked()
	b.cloud.do(func() { b.cloud.daemon = "1" }) // it counts as outdated still
	q.forget()
	q.types("\x1b[24~")
	eventually(t, "the list again", func() bool { return q.sees("Update the workspace and qits") })
	b.some(t, 5)
	if b.asked() != n || renews != 0 || b.cloud.state("lease-3") != "" {
		t.Error("again:", b.asked()-n, renews, b.cloud.state("lease-3"))
	}
	q.shuts(t, "Update the workspace")
	q.types("\x1d")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestWhenTheNewQitsGoesOn(t *testing.T) {
	b := newBench(t, nobody)
	here := b.workspace(t, "ws-7", "l1")
	one := placed{ID: "a", Name: "adhoc-a", Workspace: "ws-7", Running: true, Daemon: "2.5", Image: "2.5"}
	silent, other := one, one
	silent.Daemon = ""
	other.ID, other.Workspace = "b", "ws-8"
	for name, c := range map[string]struct {
		at    placed
		found []placed
		late  bool
		waits bool
		says  string
	}{
		"no answer yet":  {one, nil, false, true, ""},
		"no version yet": {silent, []placed{silent}, false, true, ""},
		"no version":     {silent, []placed{silent}, true, false, "ws-7 is not updated: its version is not known"},
		"current":        {one, []placed{one}, false, false, ""},
		"elsewhere":      {other, []placed{one, other}, false, false, "ws-7 is not updated: you left it"},
	} {
		t.Run(name, func(t *testing.T) {
			a := &agent{crew: newCrew(t.Context(), nil), goesOn: "ws-7", goesOnUntil: time.Now().Add(time.Minute)}
			if c.late {
				a.goesOnUntil = time.Now().Add(-time.Second)
			}
			a.crew.w, a.crew.at = here, c.at
			a.gather(c.found, true)
			a.goOn(t.Context())
			if (a.goesOn != "") != c.waits || a.crew.opening || !strings.Contains(a.head.news, c.says) || (a.head.news == "") != (c.says == "") {
				t.Errorf("waits %v, says %q", a.goesOn != "", a.head.news)
			}
		})
	}
}

func TestWhenNeitherIsUpdated(t *testing.T) {
	newerQits(t, "9.1", failure.Failedf("no space left"))
	b, p, done := updatingBench(t)
	b.docker.do(func() { b.docker.refuse["POST /containers/create"] = "refused by a test" })
	asksFor(t, p, "Update the workspace and qits", "Before that, qits goes to 9.1")
	eventually(t, "both reasons", func() bool { return p.sees("refused by a test") && p.sees("no space left") })
	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
	}
}
