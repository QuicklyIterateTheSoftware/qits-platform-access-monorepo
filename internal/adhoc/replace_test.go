package adhoc

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The daemon of a workspace that is older than its image is replaced between
// two turns (qits-4990).

func quick(t *testing.T) {
	before := []time.Duration{waitReplace, typingFor, touchEvery}
	waitReplace, typingFor, touchEvery = 20*time.Millisecond, 1500*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { waitReplace, typingFor, touchEvery = before[0], before[1], before[2] })
}

func TestTheHeadingSaysThatTheDaemonIsOutdated(t *testing.T) {
	a := &agent{crew: &crew{known: map[string]time.Time{}, at: placed{ID: "a"}}}
	one := placed{ID: "a", Name: "adhoc-a", Running: true, Command: "c", Activity: "IDLE", Daemon: "2026.1222.95213", Image: "2026.1223.10000", Outdated: true}
	shown := func(width int) string {
		a.gather([]placed{one}, true)
		return safetext.Line(styles.ReplaceAllString(strings.Join(a.head.render(width, 30), ""), ""))
	}
	if got := shown(200); !strings.Contains(got, "● daemon 2026.1222.95213 is outdated (current 2026.1223.10000): it is replaced when every agent here is idle") {
		t.Error(got)
	}
	if got := shown(100); !strings.Contains(got, "● daemon outdated: replaced when all are idle") {
		t.Error(got)
	}
	// When it cannot be replaced by itself, the person is told what to do.
	b := newBench(t, nobody)
	a.crew.w = b.workspace(t, "ws-7", "l1")
	a.crew.w.setStuck(true)
	if got := shown(200); !strings.Contains(got, "(current 2026.1223.10000): stop every agent here (qits agents adhoc stop), then restore it; its session stays") {
		t.Error(got)
	}
	one.Outdated = false
	if got := shown(200); strings.Contains(got, "outdated") {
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
	// Not in the middle of a turn.
	b.some(t, 5)
	if n := b.replaced(); n != 0 {
		t.Fatal("replaced while an agent works:", n)
	}
	// Nor under the person's draft.
	w.typed()
	b.cloud.do(func() { b.cloud.agents["a"].Activity = "IDLE" })
	b.some(t, 5)
	if n := b.replaced(); n != 0 {
		t.Fatal("replaced while the person types:", n)
	}
	// Between two turns, once.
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
		"busy":             {http.StatusConflict, codeAgentBusy, true, true},
		"still stopping":   {http.StatusConflict, codeStillStopping, true, true},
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
	eventually(t, "the replacement", func() bool { return b.replaced() == 1 })
	eventually(t, "the resumed session", func() bool { return p.sees("ready-resumed-agent-adhoc-one") })
	if box := b.docker.box("qits-adhoc-ws-7"); box == nil || box.body["Labels"].(map[string]any)[labelLease] != "lease-2" {
		t.Fatal("the new container")
	}
	p.types("more")
	eventually(t, "the keys reach it", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "more") })
	time.Sleep(50 * time.Millisecond)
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
