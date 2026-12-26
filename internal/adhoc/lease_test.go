package adhoc

import (
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// asked are the calls for a lease, by the start of their path.
func (c *cloud) asked(start string) (n int) {
	c.do(func() {
		for _, call := range c.calls {
			if strings.HasPrefix(call, "POST "+start) {
				n++
			}
		}
	})
	return n
}

const (
	atSystem     = "/system/"
	atWorkspaces = "/workspaces/api/adhoc/leases/"
)

func TestALeaseOfWorkspacesIsNoneOfSystem(t *testing.T) {
	b := newBench(t, nobody)
	w, gone := b.up(t)
	b.cloud.do(func() { b.cloud.code = codeNotClaimed }) // and claims again
	eventually(t, "a second claim", func() (is bool) { b.cloud.do(func() { is = b.cloud.claims > 1 }); return })
	b.cloud.do(func() { b.cloud.leases["l1"] = stateEnded })
	<-gone
	if w.about().Ended != "the platform ended its lease" {
		t.Error(w.about().Ended)
	}
	if n := b.cloud.asked(atSystem); n != 0 {
		t.Error("qits-system was asked", n, "times")
	}
}

// A lease from before qits-5350, with a qits-workspaces that does not have it,
// or that is of before too.
func TestALeaseOfSystemGoesOn(t *testing.T) {
	for name, lacks := range map[string]int{"no such lease": 0, "no operation": 404, "no method": 405} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			b.cloud.inSystem, b.cloud.lacks = true, lacks
			w, gone := b.up(t)
			b.cloud.do(func() { b.cloud.code = codeNotClaimed })
			eventually(t, "a second claim", func() (is bool) { b.cloud.do(func() { is = b.cloud.claims > 1 }); return })
			if a := w.about(); a.Ended != "" || !b.docker.box(w.name).running {
				t.Fatal(a.Ended)
			}
			b.cloud.do(func() { b.cloud.leases["l1"] = stateEnding })
			<-gone
			if w.about().Ended != "the platform stopped it" || b.cloud.state("l1") != stateEnded {
				t.Error(w.about().Ended, b.cloud.state("l1"))
			}
		})
	}
}

// Only a service that has no such lease ends a container: not one that is
// away, nor two that do not know the operation.
func TestAServiceIsAway(t *testing.T) {
	for name, c := range map[string]struct {
		lacks  int
		system bool // is asked
	}{"502": {502, false}, "401": {401, false}, "403": {403, false}, "no operation at both": {404, true}} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w, _ := b.up(t)
			b.cloud.do(func() { b.cloud.lacks, b.cloud.mute, b.cloud.calls = c.lacks, true, nil })
			eventually(t, "three tries", func() bool { return b.cloud.asked(atWorkspaces) > 2 })
			if a, box := w.about(), b.docker.box(w.name); a.Ended != "" || box == nil || !box.running {
				t.Fatal("it ended", a.Ended)
			}
			if asked := b.cloud.asked(atSystem) > 0; asked != c.system {
				t.Error("qits-system was asked:", asked)
			}
			if _, err := w.lease.claim(t.Context()); err == nil || codeOf(err) != "" {
				t.Error(err)
			}
			reports := 0
			b.cloud.do(func() { b.cloud.lacks, reports = 0, len(b.cloud.reports) })
			eventually(t, "a report again", func() (is bool) { b.cloud.do(func() { is = len(b.cloud.reports) > reports }); return })
		})
	}
}

func TestWorkspacesCannotBeReached(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	env := b.cloud.env(b.home)
	env["QITS_WORKSPACES_URL"] = "http://127.0.0.1:1"
	w.lease.p = &platform.Platform{Env: env, Err: io.Discard}
	holds(t, t.Context(), w)
	time.Sleep(200 * time.Millisecond) // some tries
	if a, box := w.about(), b.docker.box(w.name); a.Ended != "" || box == nil || !box.running {
		t.Error("it ended", a.Ended)
	}
	if _, err := w.lease.claim(t.Context()); err == nil || !strings.Contains(err.Error(), "Cannot reach") {
		t.Error(err)
	}
	b.cloud.do(func() {
		if slices.ContainsFunc(b.cloud.calls, func(call string) bool { return strings.Contains(call, atSystem) }) {
			t.Error(b.cloud.calls)
		}
	})
}
