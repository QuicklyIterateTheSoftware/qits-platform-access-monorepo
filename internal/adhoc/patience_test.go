package adhoc

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// A command does not wait long, nor without a word, for a workspace that
// another process has, or for a Docker that does not answer (qits-5811).

func impatient(t *testing.T) {
	limit, late, lock := clearLimit, lateClear, lateLock
	clearLimit, lateClear, lateLock = 400*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { clearLimit, lateClear, lateLock = limit, late, lock })
}

// lastOne is a workspace that runs, with work in its files and one agent. With
// told, the platform says to the next command that the workspace was removed.
func lastOne(t *testing.T) (b *bench, w *workspace, told, quiet *atomic.Bool) {
	b = newBench(t, nobody)
	var own *workspace
	told, quiet = &atomic.Bool{}, &atomic.Bool{}
	b.call.Err = &says{}
	b.cloud.first = func(_ http.ResponseWriter, r *http.Request) bool {
		gone := r.Method == http.MethodDelete || strings.HasSuffix(r.URL.Path, "/stop")
		if gone && told.Load() {
			b.removes(own)
		}
		if gone && quiet.CompareAndSwap(true, false) {
			b.docker.mu.Lock()
		}
		return false
	}
	w = filled(t, b, "ws-7", "l1")
	own = w
	b.cloud.do(func() {
		b.cloud.agents["x"] = &placed{ID: "x", Name: "adhoc-x", Project: "qits", Workspace: "ws-7", Lease: "l1", Running: true, Created: time.Now()}
	})
	b.line(map[string]any{"agent": "x"})
	return b, w, told, quiet
}

// hinders keeps the workspace from the command: another process has it, or
// with quiet, Docker is silent once the platform was asked for the end of the agent.
func hinders(t *testing.T, b *bench, w *workspace, quiet *atomic.Bool) (free func()) {
	t.Helper()
	if quiet == nil {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		other := holder(t, self, w.file(".start.lock"), "agents")
		return func() { _ = other.Process.Kill(); _, _ = other.Process.Wait() }
	}
	quiet.Store(true)
	return b.docker.mu.Unlock
}

func TestARemovalDoesNotWaitForLong(t *testing.T) {
	for name, one := range map[string]struct {
		silent, told bool
		wants        []string
	}{
		"another process has it": {false, true, []string{"adhoc-x is removed. Waiting for another qits process that has workspace ws-7.\n",
			"The next `qits agents adhoc` command tries again. Another process has had the workspace all the time."}},
		"Docker is silent": {true, true, []string{"adhoc-x is removed. Waiting for Docker to delete the container and the files of workspace ws-7.\n",
			"The next `qits agents adhoc` command tries again. Docker does not answer."}},
		"the platform does not tell the next command": {false, false, []string{"Another process has had the workspace all the time.",
			"command may not know of it. This deletes what is left: docker rm -f NAME; docker volume rm NAME-files NAME-home && docker run --rm "}},
	} {
		t.Run(name, func(t *testing.T) {
			b, w, told, quiet := lastOne(t)
			impatient(t)
			told.Store(one.told)
			if !one.silent {
				quiet = nil
			}
			free := hinders(t, b, w, quiet)
			since := time.Now()
			err := removeAgent(t.Context(), b.call)
			if took := time.Since(since); took > 10*time.Second {
				t.Error("it took", took)
			}
			free()
			if err == nil {
				t.Fatal("it says that all is gone")
			}
			for i := range one.wants {
				one.wants[i] = strings.ReplaceAll(one.wants[i], "NAME", w.name)
			}
			b.contains(t, err, append(one.wants, "adhoc-x is removed, but this machine still has something of it. ")...)
			if there, _ := b.there("x"); there {
				t.Error("the agent is still there")
			}
			b.keeps(t, w)
			if !one.told {
				return
			}
			clearLimit = 20 * time.Second
			b.line(nil)
			if err := listAgents(t.Context(), b.call); err != nil || !b.nothingOf(w) {
				t.Error("the next command does not finish it:", err, b.errs)
			}
		})
	}
}

// Another process gives the workspace back in time: all is deleted, as before.
func TestARemovalThatHadToWait(t *testing.T) {
	b, w, _, _ := lastOne(t)
	impatient(t)
	clearLimit = 20 * time.Second
	free := hinders(t, b, w, nil)
	time.AfterFunc(300*time.Millisecond, free)
	if err := removeAgent(t.Context(), b.call); err != nil || !b.nothingOf(w) {
		t.Error("something of it stays", err)
	}
	b.contains(t, nil, "Waiting for another qits process that has workspace ws-7.", "both are removed, with the container and its files on this machine.")
}

// A large directory that is being deleted is not left after clearLimit.
func TestADeletionThatTakesLong(t *testing.T) {
	b, w, _, _ := lastOne(t)
	impatient(t)
	clearLimit = 30 * time.Millisecond
	b.docker.do(func() { b.docker.boxes[w.name+"-erase"] = &box{running: true} })
	_, err := w.clearSoon(t.Context(), func(ctx context.Context) (bool, error) {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(500 * time.Millisecond):
			return w.clearOwned(ctx)
		}
	}, func(string) {})
	if err != nil || !b.nothingOf(w) {
		t.Error("it was broken off", err)
	}
}

func TestAStopDoesNotWaitForLong(t *testing.T) {
	for name, silent := range map[string]bool{"another process has it": false, "Docker is silent": true} {
		t.Run(name, func(t *testing.T) {
			b, w, _, quiet := lastOne(t)
			impatient(t)
			if !silent {
				quiet = nil
			}
			free := hinders(t, b, w, quiet)
			since := time.Now()
			err := stopAgent(t.Context(), b.call)
			if took := time.Since(since); took > 10*time.Second {
				t.Error("it took", took)
			}
			free()
			if err == nil {
				t.Fatal("it says that the container is stopped")
			}
			b.contains(t, err, "Waiting for the end of the container of workspace ws-7.\n", "adhoc-x is stopped, but maybe not the container of workspace ws-7")
			b.keeps(t, w)
		})
	}
}

// Docker is silent from the start: nothing is asked of the platform.
func TestASilentDockerIsSaidBeforeARemoval(t *testing.T) {
	b, w, _, _ := lastOne(t)
	impatient(t)
	b.docker.mu.Lock()
	err := removeAgent(t.Context(), b.call)
	b.docker.mu.Unlock()
	b.contains(t, err, "Waiting for Docker.\n", "Docker does not answer")
	if there, _ := b.there("x"); !there {
		t.Error("the agent is removed")
	}
	b.keeps(t, w)
}

// F3: the list goes on, and says that the agent is removed all the same.
func TestARemovalInTheListDoesNotWaitForLong(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	c := p.a.crew
	w := c.w
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	b.docker.do(func() { b.docker.volumes[w.filesVolume()]["/workspace/work"] = []byte("kept") })
	impatient(t)
	b.cloud.do(func() { delete(b.cloud.agents, "agent-one") })
	b.removes(w)
	hinders(t, b, w, nil)
	c.leave = func() {} // no terminal is open
	c.asks, c.looking = &question{of: c.at, w: c.w, last: true}, true
	p.a.reply(t.Context(), token{raw: []byte("y")})
	eventually(t, "what it waits for", func() bool { return len(c.waits) > 0 })
	if got := <-c.waits; got.agent != "agent-two" || got.text != "adhoc-two is removed. Waiting for another qits process that has workspace ws-7. " || len(c.partings) > 0 {
		t.Error(got)
	}
	eventually(t, "an answer", func() bool { return len(c.partings) > 0 })
	p.a.parted(t.Context(), <-c.partings)
	if got := p.a.head.news; !strings.Contains(got, "is removed, but this machine still has something of it. The next `qits agents adhoc` command tries again.") || c.parting != "" {
		t.Error(got, c.parting)
	}
	b.keeps(t, w)

	// The end of qits says it once more, and nothing of an agent that runs.
	b.call.Err = &says{}
	since := time.Now()
	if err := p.closed(t.Context(), true); err != nil || len(p.bad) != 1 || !strings.HasPrefix(p.bad[0], "adhoc-two is removed, but this machine still has something of it. The next `qits agents adhoc` command tries again.") {
		t.Error(err, p.bad)
	}
	b.contains(t, nil, "Closed. No agent runs any more.")
	b.lacks(t, nil, "keeps running", "Restore this agent", "Its files stay", "qits closes once")
	if took := time.Since(since); took > 5*time.Second {
		t.Error("it waits again:", took)
	}
}

// The person goes on with another workspace after the removal. The end of qits
// says that this one runs, and what the other left, unless that is gone by then.
func TestWhatARemovalLeftIsSaidAtTheEnd(t *testing.T) {
	for name, gone := range map[string]bool{"it is there": false, "another process deleted it": true} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			p := b.closer(t)
			c := p.a.crew
			old, next := filled(t, b, "ws-7", "lease-1"), filled(t, b, "ws-8", "lease-2")
			other := placed{ID: "z", Name: "adhoc-z", Workspace: "ws-8", Running: true}
			c.w, c.at, c.all, c.looking = next, other, []placed{{ID: "agent-two", Workspace: "ws-7", Running: true}, other}, true
			p.a.parted(t.Context(), parted{of: placed{ID: "agent-two", Name: "adhoc-two", Workspace: "ws-7"}, last: true, left: failure.Failedf("adhoc-two is removed, but"), w: old})
			if gone {
				if _, err := old.clearOwned(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if err := p.closed(t.Context(), true); err != nil || (len(p.bad) == 0) != gone {
				t.Error(err, p.bad)
			}
			b.contains(t, nil, "Detached: adhoc-z keeps running in workspace ws-8.", "restore adhoc-z")
			b.lacks(t, nil, "restore adhoc-two")
		})
	}
}

// The platform refused: the agent runs on.
func TestAnAgentThatWasNotRemovedRunsOn(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	c := p.a.crew
	b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return r.Method == http.MethodDelete
	}
	c.asks, c.looking = &question{of: c.at, w: c.w, last: true}, true
	p.a.reply(t.Context(), token{raw: []byte("y")})
	p.a.parted(t.Context(), <-c.partings)
	if err := p.closed(t.Context(), true); err != nil || len(p.bad) != 0 {
		t.Error(err, p.bad)
	}
	b.contains(t, nil, "Detached: adhoc-two keeps running in workspace ws-7.", "restore adhoc-two")
}

// In the list of the workspaces, the one that is empty now stays. At the end no
// agent runs in it.
func TestAnEmptyWorkspaceInTheListRunsNobody(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	c := p.a.crew
	c.leave = func() {} // no terminal is open
	c.all, c.looking = []placed{{ID: c.at.ID, Workspace: "ws-7", Running: true}}, true
	p.a.gather(c.all, false)
	p.a.head.open = placeTile
	p.a.parted(t.Context(), parted{of: c.at, last: true})
	if err := p.closed(t.Context(), true); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "Closed. No agent runs any more.")
}

// Files of which nobody can tell whose they are stay, and are named. What is of
// another platform is not.
func TestARemovalNamesWhatItLeavesInDoubt(t *testing.T) {
	for name, one := range map[string]struct {
		record, label string
		older         bool
		why           string
	}{
		"a damaged record":         {record: "{damaged", why: "their record is damaged"},
		"a record without a lease": {record: "{}", why: "their record names no lease"},
		"another lease":            {record: `{"lease":"other"}`, why: "the lease in their record is not known to be of this workspace"},
		"an older record":          {record: `{"lease":"other"}`, older: true, why: "the lease in their record is not known to be of this workspace"},
		"no record":                {why: "they have no record"},
		"an older one, no record":  {older: true, why: "they have no record"},
		"of another platform":      {label: "https://other"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			b.call.Err = &says{}
			w := b.workspace(t, "ws-7", "l1")
			if one.older {
				w.adoptLegacy()
			}
			if one.record != "" {
				if err := os.WriteFile(w.file(".json"), []byte(one.record), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			b.docker.do(func() {
				b.docker.volumes[w.filesVolume()] = map[string][]byte{"/workspace/work": []byte("kept")}
				b.docker.named[w.filesVolume()] = w.dir()
				if one.label != "" {
					b.docker.volLabels[w.filesVolume()] = map[string]string{labelPlatform: one.label}
				}
			})
			b.cloud.do(func() {
				b.cloud.agents["x"] = &placed{ID: "x", Name: "adhoc-x", Project: "qits", Workspace: "ws-7", Lease: "l1", Created: time.Now()}
			})
			b.line(map[string]any{"agent": "x"})
			if err := removeAgent(t.Context(), b.call); err != nil {
				t.Fatal(err)
			}
			b.docker.do(func() {
				if b.docker.volumes[w.filesVolume()] == nil {
					t.Error("the files are deleted")
				}
			})
			want := "both are removed.\n"
			if one.why != "" {
				want = "both are removed. But this stays on this machine, for qits cannot tell whose files these are (" + one.why + "): " + w.dir() + ", volume " + w.filesVolume()
				if one.record != "" {
					want += ", " + w.file(".json")
				}
				want += ".\n"
			}
			b.contains(t, nil, want)
			b.lacks(t, nil, "docker rm", "docker volume rm", "docker run")
		})
	}
}

// An older workspace of the same label, of which qits cannot tell whose it is,
// is in the hands of another process. It stays, and no command names it.
func TestARemovalNamesNoCommandForWhatMayBeOfOthers(t *testing.T) {
	b := newBench(t, nobody)
	b.call.Err = &says{}
	w := b.workspace(t, "ws-7", "l1")
	old := *w
	old.adoptLegacy()
	raw := []byte(`{"lease":"other"}`)
	if err := os.WriteFile(old.file(".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	b.docker.do(func() { b.docker.volumes[old.filesVolume()] = map[string][]byte{"/workspace/work": []byte("kept")} })
	b.cloud.do(func() {
		b.cloud.agents["x"] = &placed{ID: "x", Name: "adhoc-x", Project: "qits", Workspace: "ws-7", Lease: "l1", Created: time.Now()}
	})
	b.line(map[string]any{"agent": "x"})
	impatient(t)
	hinders(t, b, &old, nil)
	err := removeAgent(t.Context(), b.call)
	if err == nil {
		t.Fatal("it says that all is gone")
	}
	b.contains(t, err, "Waiting for another qits process", "begin with qits-adhoc-ws-7 before you delete them: they may be of another platform.")
	b.lacks(t, err, "docker rm", "docker volume rm", "tries again")
	b.keeps(t, &old)
}
