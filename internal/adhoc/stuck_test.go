package adhoc

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const stuckID, stuckAside = "0123456789abcdef", "qits-adhoc-ws-7-stuck-0123456789ab"

// stick starts the workspace, whose container Docker can then not end.
func stick(t *testing.T) (*bench, *workspace) {
	t.Helper()
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	b.docker.do(func() { b.docker.boxes[w.name].id, b.docker.boxes[w.name].stuck = stuckID, true })
	return b, w
}

func TestAContainerThatOutlivesSigkillMakesWay(t *testing.T) {
	b, _ := stick(t)
	next := b.workspace(t, "ws-7", "l2")
	if err := next.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	box, aside := b.docker.box(next.name), b.docker.box(stuckAside)
	if box == nil || !box.running || box.stuck || aside == nil || !aside.stuck {
		t.Fatal(box, aside)
	}
	if said := b.errs.String(); !strings.Contains(said, "Stopping the old container of workspace ws-7") || !strings.Contains(said, stuckAside) {
		t.Error(said)
	}
	// It stays while it hangs, and goes when it has ended.
	next.sweep(t.Context())
	if b.docker.box(stuckAside) == nil {
		t.Error("one that hangs is not asked again")
	}
	b.docker.do(func() { aside.running, aside.stuck = false, false })
	next.sweep(t.Context())
	if b.docker.box(stuckAside) != nil || b.docker.box(next.name) == nil {
		t.Error("only the one that was set aside goes")
	}
}

// Only after a SIGKILL is it sure that nothing writes to the files any more.
func TestAnotherRefusalSetsNothingAside(t *testing.T) {
	b, w := stick(t)
	b.docker.do(func() {
		b.docker.boxes[w.name].stuck = false
		b.docker.refuse["DELETE /containers/"+w.name] = "busy"
	})
	if aside := w.away(t.Context()); aside != "" || b.docker.box(w.name) == nil {
		t.Error(aside)
	}
}

func TestCtrlCDuringTheStopStartsNothing(t *testing.T) {
	b, w := stick(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	through := w.engine.client.Transport
	stops := 0
	next := b.workspace(t, "ws-7", "l2")
	b.docker.do(func() { b.docker.asked = nil })
	next.engine.client = &http.Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/stop") {
			stops++
			cancel()
		}
		return through.RoundTrip(r)
	})}
	err := next.up(ctx, b.call, 0)
	if !errors.Is(err, context.Canceled) || stops != 1 {
		t.Error(err, stops)
	}
	b.docker.do(func() {
		if slices.Contains(b.docker.asked, "POST /containers/create") {
			t.Error("a start began", b.docker.asked)
		}
	})
	if b.cloud.state("l2") != stateFailed {
		t.Error("the platform is told")
	}
}

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTheWaitForAnotherProcessIsSaid(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	lock, err := w.startLock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	said := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	go func() { <-said; cancel() }()
	if _, err := b.workspace(t, "ws-7", "l1").startLockSaying(ctx, func() { close(said) }); err == nil {
		t.Error("two have the lock")
	}
	select {
	case <-said:
	default:
		t.Error("nothing was said")
	}
}
