package adhoc

import (
	"io"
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

// qits-system has no part in an ad-hoc lease: not while all is well, not while
// qits-workspaces refuses, and not once it has no such lease.
func TestNoLeaseIsAskedForAtSystem(t *testing.T) {
	b := newBench(t, nobody)
	w, gone := b.up(t)
	b.cloud.do(func() { b.cloud.code = codeNotClaimed }) // and claims again
	eventually(t, "a second claim", func() (is bool) { b.cloud.do(func() { is = b.cloud.claims > 1 }); return })
	b.cloud.do(func() { b.cloud.lacks, b.cloud.calls = 404, nil })
	eventually(t, "tries", func() bool { return b.cloud.asked(atWorkspaces) > 2 })
	b.cloud.do(func() { b.cloud.lacks, b.cloud.code, b.cloud.status = 0, codeNoLease, 404 })
	<-gone
	if w.about().Ended != "the platform ended its lease" {
		t.Error(w.about().Ended)
	}
	if n := b.cloud.asked(atSystem); n != 0 {
		t.Error("qits-system was asked", n, "times")
	}
}

func TestAnEndedLeaseEndsTheContainer(t *testing.T) {
	b := newBench(t, nobody)
	w, gone := b.up(t)
	b.cloud.do(func() { b.cloud.leases["l1"] = stateEnded })
	<-gone
	if w.about().Ended != "the platform ended its lease" {
		t.Error(w.about().Ended)
	}
}

// A refusal without a code does not end a container: the service is away, or
// does not know the operation for now.
func TestAServiceIsAway(t *testing.T) {
	for name, status := range map[string]int{"502": 502, "401": 401, "403": 403, "no operation": 404, "no method": 405} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w, _ := b.up(t)
			b.cloud.do(func() { b.cloud.lacks, b.cloud.calls = status, nil })
			eventually(t, "three tries", func() bool { return b.cloud.asked(atWorkspaces) > 2 })
			if a, box := w.about(), b.docker.box(w.name); a.Ended != "" || box == nil || !box.running {
				t.Fatal("it ended", a.Ended)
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
}
