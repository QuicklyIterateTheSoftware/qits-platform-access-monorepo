package adhoc

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// The person removed the workspace in the app (qits-5784). Its files go by the
// word of qits-workspaces alone, and by nothing else.

// filled is a workspace that runs, with work in its files.
func filled(t *testing.T, b *bench, id, lease string) *workspace {
	t.Helper()
	w := b.workspace(t, id, lease)
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	b.docker.do(func() { b.docker.volumes[w.filesVolume()]["/workspace/work"] = []byte("kept") })
	return w
}

func (b *bench) keeps(t *testing.T, w *workspace) {
	t.Helper()
	if b.docker.file(w.filesVolume(), "/workspace/work") != "kept" || w.about().Lease == "" {
		t.Error("the files of", w.id, "are gone")
	}
}

func (b *bench) nothingOf(w *workspace) bool {
	files, home := true, true
	b.docker.do(func() {
		files, home = b.docker.volumes[w.filesVolume()] != nil, b.docker.volumes[w.homeVolume()] != nil
	})
	return !files && !home && b.docker.box(w.name) == nil && w.about().Lease == ""
}

// removes is what the platform does when the person removes the workspace.
func (b *bench) removes(w *workspace) {
	b.cloud.do(func() {
		b.cloud.removed = map[string]string{w.lease.id: w.id}
		if b.cloud.leases[w.lease.id] != stateEnded {
			b.cloud.leases[w.lease.id] = stateEnding
		}
	})
}

func (b *bench) questions() (n int) {
	b.cloud.do(func() { n = b.cloud.questions })
	return n
}

func TestTheHolderDeletesARemovedWorkspace(t *testing.T) {
	b := newBench(t, nobody)
	w := filled(t, b, "ws-7", "l1")
	w.replaces(b.call, service{b.call.Platform})
	gone := make(chan struct{})
	go func() { w.holdOn(t.Context()); close(gone) }()
	eventually(t, "a report", func() bool { return b.cloud.state("l1") == stateRunning })
	b.removes(w)
	<-gone
	if !b.nothingOf(w) {
		t.Error("something of it stays")
	}
}

// Each end that is not a removal by the leader, as the holder sees it.
func TestTheHolderKeepsTheFilesOfAnyOtherEnd(t *testing.T) {
	for name, ends := range map[string]func(b *bench, w *workspace){
		"the lease ends":      func(b *bench, w *workspace) { b.cloud.leases["l1"] = stateEnding },
		"the lease has ended": func(b *bench, w *workspace) { b.cloud.leases["l1"] = stateEnded },
		"there is no lease":   func(b *bench, w *workspace) { b.cloud.code, b.cloud.status = codeNoLease, 404 },
		"another machine's":   func(b *bench, w *workspace) { b.cloud.code = codeClaimed },
		"another workspace": func(b *bench, w *workspace) {
			b.cloud.removed, b.cloud.leases["l1"] = map[string]string{"l1": "ws-8"}, stateEnding
		},
		"another lease": func(b *bench, w *workspace) {
			b.cloud.removed, b.cloud.leases["l1"] = map[string]string{"l2": "ws-7"}, stateEnding
		},
		"an older service": func(b *bench, w *workspace) {
			b.cloud.tells, b.cloud.leases["l1"] = answering(404, "404 page not found"), stateEnding
		},
		"a service that fails": func(b *bench, w *workspace) {
			b.cloud.tells, b.cloud.leases["l1"] = answering(500, `{"message":"no"}`), stateEnding
		},
		"gone": func(b *bench, w *workspace) {
			b.cloud.tells, b.cloud.leases["l1"] = answering(410, `{"code":"LEASE_ENDED","message":"no"}`), stateEnding
		},
		"another sign-in": func(b *bench, w *workspace) {
			b.cloud.tells, b.cloud.leases["l1"] = answering(403, `{"code":"ADHOC_PERSON_ONLY","message":"no"}`), stateEnding
		},
		"an answer of others": func(b *bench, w *workspace) {
			b.cloud.tells, b.cloud.leases["l1"] = answering(200, `<html>sign in</html>`), stateEnding
		},
		"without the field": func(b *bench, w *workspace) {
			b.cloud.tells, b.cloud.leases["l1"] = answering(200, `{"state":"ENDED"}`), stateEnding
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w := filled(t, b, "ws-7", "l1")
			gone := make(chan struct{})
			go func() { w.holdOn(t.Context()); close(gone) }()
			eventually(t, "a report", func() bool { return b.cloud.state("l1") == stateRunning })
			b.cloud.do(func() { ends(b, w) })
			<-gone
			if b.questions() != 1 {
				t.Error("it did not ask")
			}
			b.keeps(t, w)
		})
	}
}

func answering(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { w.WriteHeader(status); _, _ = io.WriteString(w, body) }
}

// The container was about to be replaced when the person removed the workspace.
func TestARemovalDuringAReplacement(t *testing.T) {
	b, w, stop := replacingBench(t)
	defer stop()
	b.some(t, 1)
	w.setReplacing(true)
	b.cloud.do(func() { clear(b.cloud.agents) })
	b.removes(w)
	eventually(t, "that nothing of it stays", func() bool { return b.nothingOf(w) })
}

// Somebody replaces the container right now: a removal waits for the lock, and
// a workspace that has another lease by then is not the one that was asked about.
func TestAClearWaitsForAReplacement(t *testing.T) {
	b := newBench(t, nobody)
	w := filled(t, b, "ws-7", "l1")
	lock, err := private.TryAcquire(w.file(".start.lock"))
	if err != nil || lock == nil {
		t.Fatal(err)
	}
	b.removes(w)
	done := make(chan bool, 1)
	go func() { cleared, _ := w.clearRemoved(t.Context()); done <- cleared }()
	eventually(t, "the question", func() bool { return b.questions() == 1 })
	time.Sleep(3 * waitLock)
	b.keeps(t, w)
	a := w.about()
	a.Lease = "l2"
	if err := w.keep(a); err != nil {
		t.Fatal(err)
	}
	lock.Release()
	if <-done {
		t.Error("deleted by the word about another lease")
	}
	b.keeps(t, w)
}

// Two clear at once, such as the CLI's own removal and the background process.
func TestTwoClearsAtOnce(t *testing.T) {
	b := newBench(t, nobody)
	w := filled(t, b, "ws-7", "l1")
	b.removes(w)
	done := make(chan error, 2)
	other := *w
	go func() { _, err := w.clearOwned(t.Context()); done <- err }()
	go func() { _, err := other.clearRemoved(t.Context()); done <- err }()
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if !b.nothingOf(w) {
		t.Error("something of it stays")
	}
}

// The workspace was stopped, or the machine was off.
func TestTheNextCommandDeletesARemovedWorkspace(t *testing.T) {
	for name, run := range map[string]func(context.Context, *handwritten.Call) error{
		"list": listAgents, "restore": restore, "stop": stopAgent, "remove": removeAgent,
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w, other := filled(t, b, "ws-7", "l1"), filled(t, b, "ws-8", "l2")
			b.cloud.do(func() { b.cloud.leases["l1"] = stateEnded })
			b.removes(w)
			b.line(map[string]any{"agent": "adhoc-one"})
			_ = run(t.Context(), b.call)
			if !b.nothingOf(w) {
				t.Error("something of it stays")
			}
			b.keeps(t, other)
			if got := b.errs.String(); strings.Count(got, "Workspace ws-7 was removed, so its container and its files on this machine are deleted.\n") != 1 || strings.Contains(got, "ws-8") {
				t.Error(got)
			}
			_ = run(t.Context(), b.call)
			if got := b.errs.String(); strings.Count(got, "ws-7") != 1 {
				t.Error("it says so again:", got)
			}
		})
	}
}

func TestTheNextCommandKeepsAllElse(t *testing.T) {
	for name, tells := range map[string]func(http.ResponseWriter){
		"nothing was removed":  nil,
		"an older service":     answering(404, "404 page not found"),
		"a service that fails": answering(503, `{"message":"down"}`),
		"another sign-in":      answering(403, `{"code":"ADHOC_PERSON_ONLY","message":"no"}`),
		"another workspace":    answering(200, `{"removed":[{"leaseId":"l1","workspaceId":"ws-9"}]}`),
		"a workspace alone":    answering(200, `{"removed":[{"workspaceId":"ws-7"}]}`),
		"a lease alone":        answering(200, `{"removed":[{"leaseId":"l1"}]}`),
		"another lease":        answering(200, `{"removed":[{"leaseId":"l3","workspaceId":"ws-7"}]}`),
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w := filled(t, b, "ws-7", "l1")
			b.cloud.do(func() { b.cloud.tells, b.cloud.leases["l1"] = tells, stateEnded })
			b.line(nil)
			if err := listAgents(t.Context(), b.call); err != nil {
				t.Error("the command failed:", err)
			}
			b.keeps(t, w)
			if got := b.errs.String(); b.questions() != 1 || strings.Contains(got, "ws-7") {
				t.Error(got)
			}
		})
	}
}

// What cannot be deleted is said, does not stop the command, and is tried again.
func TestAClearThatFailsStopsNoCommand(t *testing.T) {
	b := newBench(t, nobody)
	w := filled(t, b, "ws-7", "l1")
	b.removes(w)
	b.docker.do(func() { b.docker.refuse["DELETE /volumes/"] = "in use" })
	b.line(nil)
	if err := listAgents(t.Context(), b.call); err != nil {
		t.Error(err)
	}
	if got := b.errs.String(); !strings.Contains(got, "This machine still has something of removed workspaces: ws-7. The next `qits agents adhoc` command tries again. Cannot remove the volume") {
		t.Error(got)
	}
	b.docker.do(func() { clear(b.docker.refuse) })
	if err := listAgents(t.Context(), b.call); err != nil || !b.nothingOf(w) {
		t.Error("the next one does not do it:", err)
	}
}

// Another process has two of them, or Docker says nothing: the command goes on
// soon, says what it waited for, and the next one deletes the files.
func TestAClearDoesNotHoldACommandUp(t *testing.T) {
	for name, silent := range map[string]bool{"other processes have them": false, "Docker is silent": true} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w, other := filled(t, b, "ws-7", "l1"), filled(t, b, "ws-8", "l2")
			b.cloud.do(func() {
				b.cloud.leases["l1"], b.cloud.leases["l2"] = stateEnded, stateEnded
				b.cloud.removed = map[string]string{"l1": "ws-7", "l2": "ws-8"}
			})
			limit, late, lock := clearLimit, lateClear, lateLock
			clearLimit, lateClear, lateLock = 400*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond
			defer func() { clearLimit, lateClear, lateLock = limit, late, lock }()
			var free func()
			why := "another process has had it all the time"
			if silent {
				b.docker.mu.Lock()
				free, why = b.docker.mu.Unlock, "Docker does not answer"
			} else {
				one, _ := private.TryAcquire(w.file(".start.lock"))
				two, _ := private.TryAcquire(other.file(".start.lock"))
				free = func() { one.Release(); two.Release() }
			}
			b.line(nil)
			since := time.Now()
			if err := listAgents(t.Context(), b.call); err != nil {
				t.Error(err)
			}
			if took := time.Since(since); took > 10*time.Second { // without the limits it is a minute for each
				t.Error("it took", took)
			}
			free()
			b.keeps(t, w)
			b.keeps(t, other)
			got := b.errs.String()
			if strings.Count(got, "Deleting what this machine still has of removed workspaces: ws-7, ws-8.\n") != 1 ||
				!strings.Contains(got, "This machine still has something of removed workspaces: ") || !strings.Contains(got, why) || strings.Contains(got, "are deleted") {
				t.Error(got)
			}
			clearLimit = limit
			if err := listAgents(t.Context(), b.call); err != nil || !b.nothingOf(w) || !b.nothingOf(other) {
				t.Error("the next one does not do it:", err, b.errs)
			}
		})
	}
}

// TAB runs the list by itself, and a machine without workspaces asks nothing.
func TestAListThatAsksNothing(t *testing.T) {
	b := newBench(t, nobody)
	b.line(nil)
	if err := listAgents(t.Context(), b.call); err != nil || b.questions() != 0 {
		t.Error(err, b.questions())
	}
	w := filled(t, b, "ws-7", "l1")
	b.removes(w)
	b.call.Platform.Env[listsForTab] = "1"
	if err := listAgents(t.Context(), b.call); err != nil || b.questions() != 0 {
		t.Error(err, b.questions())
	}
	b.keeps(t, w)
}

// Another installation's id is not told anything, and none is made up to ask.
func TestWithoutItsIdNothingIsAsked(t *testing.T) {
	b := newBench(t, nobody)
	w := filled(t, b, "ws-7", "l1")
	b.removes(w)
	s, _ := storeOf(b.call.Platform.Env)
	if err := os.Remove(filepath.Join(string(s), "claimant")); err != nil {
		t.Fatal(err)
	}
	b.line(nil)
	if err := listAgents(t.Context(), b.call); err != nil || b.questions() != 0 {
		t.Error(err, b.questions())
	}
	b.keeps(t, w)
}

// What qits says when the terminal of a workspace ends: that its files are
// deleted only when the person removed it, whoever deleted them.
func TestTheTerminalOfARemovedWorkspace(t *testing.T) {
	for name, faster := range map[string]bool{"it deletes them": false, "the background process was faster": true} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w := filled(t, b, "ws-7", "lease-1")
			p := b.closer(t)
			b.removes(w)
			if faster {
				if _, err := w.clearOwned(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if err := p.closed(t.Context(), false); err != nil || !b.nothingOf(w) {
				t.Error("something of it stays", err)
			}
			b.contains(t, nil, "Workspace ws-7 was removed, so its container and its files on this machine are deleted.")
			if strings.Contains(b.said(), "Restore this agent") {
				t.Error(b.said())
			}
		})
	}
}
