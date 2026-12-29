package adhoc

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The daemon of a workspace that is older than its image is replaced between
// two turns (qits-4990).

// ages makes the last key one of long ago.
func ages(typing string) {
	then := time.Now().Add(-2 * typingFor)
	_ = os.Chtimes(typing, then, then)
}

// quick has no short typingFor: the reports in between take as long as they do.
func quick(t *testing.T) {
	before := []time.Duration{waitReplace, typingFor, touchEvery}
	waitReplace, typingFor, touchEvery = 20*time.Millisecond, time.Minute, 50*time.Millisecond
	t.Cleanup(func() { waitReplace, typingFor, touchEvery = before[0], before[1], before[2] })
}

func TestTheHeadingSaysThatTheDaemonIsOutdated(t *testing.T) {
	a := &agent{crew: &crew{known: map[string]time.Time{}, at: placed{ID: "a"}}}
	one := placed{ID: "a", Name: "adhoc-a", Running: true, Command: "c", Activity: "IDLE", Daemon: "2026.1222.95213", Image: "2026.1223.10000", Outdated: true}
	shown := func(width int) string {
		a.gather([]placed{one}, true)
		return safetext.Line(styles.ReplaceAllString(strings.Join(a.head.render(width, 30), ""), ""))
	}
	if got := shown(230); !strings.Contains(got, "● daemon 2026.1222.95213 is outdated (current 2026.1223.10000): it is replaced when every agent here is idle") {
		t.Error(got)
	}
	if got := shown(100); !strings.Contains(got, "● daemon outdated: replaced when all are idle") {
		t.Error(got)
	}
	// When it cannot be replaced by itself, the person is told what to do.
	b := newBench(t, nobody)
	a.crew.w = b.workspace(t, "ws-7", "l1")
	a.crew.w.setStuck(true)
	if got := shown(230); !strings.Contains(got, "(current 2026.1223.10000): it is not replaced by itself. F12 updates it, or says why not") {
		t.Error(got)
	}
	a.crew.w.setStuck(false)
	if got := shown(230); !strings.Contains(got, "it is replaced when every agent here is idle, or now with F12") {
		t.Error(got)
	}
	if got := shown(100); !strings.Contains(got, "● daemon outdated: F12 updates it") {
		t.Error(got)
	}
	one.Outdated = false
	if got := shown(230); strings.Contains(got, "outdated") {
		t.Error(got)
	}
}

// replacing is a workspace held with one busy agent, one idle one and one
// that is stopped.
func replacingBench(t *testing.T) (*bench, *workspace, func()) {
	quick(t)
	b := newBench(t, nobody)
	b.cloud.do(func() {
		b.cloud.daemon, b.cloud.image = "1", "2"
		for _, one := range []placed{{ID: "a", Activity: "BUSY", Running: true}, {ID: "b", Activity: "IDLE", Running: true}, {ID: "c"}} {
			one.Name, one.Project, one.Workspace, one.Lease, one.Created = "adhoc-"+one.ID, "qits", "ws-7", "l1", time.Now()
			b.cloud.agents[one.ID] = &one
		}
	})
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	b.docker.do(func() { b.docker.volumes[w.filesVolume()]["/workspace/work"] = []byte("kept") })
	w.replaces(b.call, service{b.call.Platform})
	ctx, stop := context.WithCancel(t.Context())
	gone := make(chan struct{})
	go func() { w.holdOn(ctx); close(gone) }()
	return b, w, func() { stop(); <-gone }
}

func (b *bench) pulls() (got []string) {
	b.docker.do(func() { got = slices.Clone(b.docker.pulls) })
	return got
}

func (b *bench) replaced() (n int) {
	b.cloud.do(func() { n = b.cloud.replaced })
	return n
}

// some waits for so many reports of the lease, for the holder to look meanwhile.
func (b *bench) some(t *testing.T, n int) {
	t.Helper()
	var before int
	b.cloud.do(func() { before = len(b.cloud.reports) })
	eventually(t, "reports", func() bool { var now int; b.cloud.do(func() { now = len(b.cloud.reports) }); return now >= before+n })
}

func TestAnOutdatedDaemonIsReplacedBetweenTurns(t *testing.T) {
	b, w, stop := replacingBench(t)
	defer stop()
	// The new image comes first, while the agent works.
	eventually(t, "the new image", func() bool { return len(b.pulls()) > 0 })
	// Not in the middle of a turn.
	b.some(t, 5)
	if n := b.replaced(); n != 0 {
		t.Fatal("replaced while an agent works:", n)
	}
	if got := b.pulls(); len(got) != 1 || got[0] != "registry.test/qits/workspace:2" {
		t.Fatal("pulled:", got)
	}
	// Nor under the person's draft.
	w.typed()
	b.cloud.do(func() { b.cloud.agents["a"].Activity = "IDLE" })
	b.some(t, 5)
	if n := b.replaced(); n != 0 {
		t.Fatal("replaced while the person types:", n)
	}
	// Between two turns, once.
	b.cloud.do(func() { b.cloud.agents["b"].Activity = "WAITING" }) // it rests for more than a minute
	_ = os.Remove(w.file(".typing"))
	eventually(t, "the replacement", func() bool { return b.replaced() == 1 })
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
	box := b.docker.box(w.name)
	if box == nil || !box.running || box.body["Labels"].(map[string]any)[labelLease] != "lease-2" {
		t.Fatalf("the new container: %+v", box)
	}
	if a := w.about(); a.Lease != "lease-2" || a.Ended != "" {
		t.Errorf("%+v", a)
	}
	if b.docker.file(w.filesVolume(), "/workspace/work") != "kept" {
		t.Error("the files are gone")
	}
	var removed bool
	b.docker.do(func() { removed = has(b.docker.asked, "DELETE /containers/"+w.name) })
	if !removed || b.cloud.state("l1") != stateEnded {
		t.Error("the old container stays", b.cloud.state("l1"))
	}
	b.some(t, 5)
	if n := b.replaced(); n != 1 || w.stuck() {
		t.Error("replaced again:", n)
	}
}

func TestARefusedReplacement(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		code   string
		again  bool // it is tried again
		stuck  bool // the person is told what to do
	}{
		"an older service": {http.StatusNotFound, "", false, true},
		"no such method":   {http.StatusMethodNotAllowed, "", false, true},
		"current":          {http.StatusConflict, codeDaemonCurrent, false, false},
		"busy":             {http.StatusConflict, codeAgentBusy, true, false}, // a long turn: waiting mends it
	} {
		t.Run(name, func(t *testing.T) {
			b, w, stop := replacingBench(t)
			defer stop()
			b.cloud.do(func() { b.cloud.refusal, b.cloud.why, b.cloud.agents["a"].Activity = c.status, c.code, "IDLE" })
			eventually(t, "a try", func() bool { return b.replaced() == 1 })
			if c.again {
				eventually(t, "the tries after it", func() bool { return b.replaced() > mostRefused })
			} else {
				b.some(t, 5)
			}
			if n := b.replaced(); (n > 1) != c.again {
				t.Error(n, "tries")
			}
			if w.stuck() != c.stuck {
				t.Error("stuck:", w.stuck())
			}
			if a := w.about(); a.Lease != "l1" || a.Ended != "" {
				t.Errorf("%+v", a)
			}
		})
	}
}

// The terminal that asked for the replacement was closed before it was over:
// the next process that holds the workspace goes on with it.
func TestAReplacementThatAnotherProcessBegan(t *testing.T) {
	for name, left := range map[string]bool{"the old container runs": true, "it is gone": false} {
		t.Run(name, func(t *testing.T) {
			b, w, stop := replacingBench(t)
			b.some(t, 1)
			stop()
			w.setReplacing(true)
			b.cloud.do(func() { b.cloud.leases["l1"] = stateEnding })
			if !left {
				w.away(t.Context())
			}
			ctx, end := context.WithCancel(t.Context())
			gone := make(chan struct{})
			go func() { w.holdOn(ctx); close(gone) }()
			defer func() { end(); <-gone }()
			eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
			if a := w.about(); a.Lease != "lease-2" || a.Ended != "" || a.Replacing {
				t.Errorf("%+v", a)
			}
		})
	}
}

// Without a replacement, the end of the lease is the end.
func TestAStoppedWorkspaceIsNotReplaced(t *testing.T) {
	b, w, stop := replacingBench(t)
	defer stop()
	b.cloud.do(func() { b.cloud.leases["l1"] = stateEnding })
	eventually(t, "the end", func() bool { return w.about().Ended != "" })
	if n := b.replaced(); n != 0 || w.about().Lease != "l1" {
		t.Errorf("%d %+v", n, w.about())
	}
}

// The platform has ended the lease and gives no new one: the person is told why
// the agent is gone.
func TestAReplacementThatGetsNoNewLease(t *testing.T) {
	b, w, stop := replacingBench(t)
	defer stop()
	b.cloud.do(func() {
		b.cloud.refusal, b.cloud.why, b.cloud.agents["a"].Activity = http.StatusConflict, codeStillStopping, "IDLE"
	})
	eventually(t, "the end", func() bool { return w.about().Ended != "" })
	if a := w.about(); a.Lease != "l1" || !strings.Contains(a.Ended, "its daemon was to be replaced, but the new container did not start: ") {
		t.Errorf("%+v", a)
	}
	if n := b.replaced(); n != mostRefused+1 {
		t.Error(n, "tries")
	}
	if b.docker.box(w.name) != nil || b.cloud.state("l1") != stateEnded {
		t.Error("the old container stays", b.cloud.state("l1"))
	}
}

func TestNoReplacementWithoutTheNewImage(t *testing.T) {
	quick(t)
	b := newBench(t, nobody)
	b.docker.do(func() { b.docker.pull = errors.New("offline") })
	b.cloud.do(func() { b.cloud.daemon, b.cloud.image = "1", "2" })
	b.cloud.do(func() {
		one := placed{ID: "a", Name: "adhoc-a", Project: "qits", Workspace: "ws-7", Lease: "l1", Activity: "IDLE", Running: true, Created: time.Now()}
		b.cloud.agents[one.ID] = &one
	})
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	w.replaces(b.call, service{b.call.Platform})
	ctx, stop := context.WithCancel(t.Context())
	gone := make(chan struct{})
	go func() { w.holdOn(ctx); close(gone) }()
	defer func() { stop(); <-gone }()
	eventually(t, "the tries", func() bool { return len(b.pulls()) > mostRefused })
	eventually(t, "the person is told", w.stuck)
	if n := b.replaced(); n != 0 {
		t.Fatal("replaced without the image:", n)
	}
	if box := b.docker.box(w.name); box == nil || !box.running || b.cloud.state("l1") != stateRunning {
		t.Fatalf("the old container: %+v %s", box, b.cloud.state("l1"))
	}
	// Once the image comes, it is replaced.
	b.docker.do(func() { b.docker.pull = nil })
	eventually(t, "the replacement", func() bool { return b.replaced() == 1 })
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })
	if w.stuck() {
		t.Error("still stuck")
	}
}

// The keys go to the harness while the disk is slow (qits-5435).
func TestAKeyDoesNotWaitForTheDisk(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	before, disk, touches := touch, make(chan struct{}), make(chan string, 8)
	touch = func(path string) { touches <- path; <-disk }
	t.Cleanup(func() { close(disk); touch = before })
	a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 8)}
	a.crew.w, a.crew.at = w, placed{ID: "x", Workspace: "ws-7"}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, key := range []string{"a", "b", "c"} {
			a.put([]byte(key))
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a key waits for the disk")
	}
	if len(a.input) != 3 {
		t.Error("keys that reached the harness:", len(a.input))
	}
	if path := <-touches; path != w.file(".typing") || len(touches) != 0 {
		t.Error("touched:", path, "and", len(touches), "more")
	}
}

func TestAnyKeyHoldsTheReplacementBack(t *testing.T) {
	quick(t)
	b := newBench(t, echo)
	b.cloud.do(func() { b.cloud.daemon, b.cloud.image = "1", "2" })
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	eventually(t, "the notice", func() bool { return p.sees("daemon outdated") })
	typing := b.workspace(t, "ws-7", "lease-1").file(".typing")

	// ↑ recalls a prompt, Enter sends it: neither is a text, both are told.
	var told time.Time
	for _, key := range []string{"\x1b[A", "\r"} {
		time.Sleep(2 * touchEvery) // one touch counts that long
		p.types(key)
		eventually(t, "the key is told", func() bool {
			info, err := os.Stat(typing)
			if err != nil || !info.ModTime().After(told) {
				return false
			}
			told = info.ModTime()
			return true
		})
	}
	b.cloud.do(func() { b.cloud.agents["agent-adhoc-one"].Activity = "IDLE" })
	b.some(t, 5)
	if n := b.replaced(); n != 0 {
		t.Fatal("replaced right after a key:", n)
	}
	// Some time after the last key, it is.
	eventually(t, "the replacement", func() bool { ages(typing); return b.replaced() == 1 })
	eventually(t, "the resumed session", func() bool { return p.sees("ready-resumed-agent-adhoc-one") })
	p.types("Q")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestTheTerminalFollowsTheNewDaemon(t *testing.T) {
	quick(t)
	b := newBench(t, echo)
	b.cloud.do(func() { b.cloud.daemon, b.cloud.image = "1", "2" })
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	eventually(t, "the notice", func() bool { return p.sees("daemon outdated") })

	// A draft holds it back until it is sent.
	p.types("draft")
	eventually(t, "the draft is told", func() bool { return b.typing(t) })
	b.cloud.do(func() { b.cloud.agents["agent-adhoc-one"].Activity = "IDLE" })
	b.some(t, 5)
	if n := b.replaced(); n != 0 {
		t.Fatal("replaced under a draft:", n)
	}
	p.types("\r")
	typing := b.workspace(t, "ws-7", "lease-1").file(".typing")
	eventually(t, "the replacement", func() bool { ages(typing); return b.replaced() == 1 })
	eventually(t, "the resumed session", func() bool { return p.sees("ready-resumed-agent-adhoc-one") })
	if box := b.docker.box(b.boxName("ws-7")); box == nil || box.body["Labels"].(map[string]any)[labelLease] != "lease-2" {
		t.Fatal("the new container")
	}
	p.types("more")
	eventually(t, "the keys reach it", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "more") })
	p.types("Q")
	if err := <-done; err != nil {
		t.Error(err)
	}
	if b.cloud.state("lease-2") != stateExited {
		t.Error("the new lease:", b.cloud.state("lease-2"))
	}
}

// typing says whether a terminal said that the person has a draft in ws-7.
func (b *bench) typing(t *testing.T) bool {
	t.Helper()
	return b.workspace(t, "ws-7", "lease-1").typing()
}
