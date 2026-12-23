package adhoc

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// The daemon of a workspace is in its image, and a container keeps the image
// that its lease named. When qits-workspaces says that the daemon is older than
// the image of a new lease, the process that holds the workspace has it
// replaced between two turns: a new lease, a new container on the same volumes,
// and the daemon resumes each session (qits-4990).

var (
	waitReplace = time.Minute      // between two looks, and so between two tries
	typingFor   = 15 * time.Second // a draft that was touched so long ago is not one any more
	touchEvery  = 2 * time.Second  // the terminal says that a draft is there
	mostRefused = 5                // refusals in a row, after which the person is told what to do
)

// replacing is what the holder knows of the replacement.
type replacing struct {
	next    time.Time
	over    bool // it happened, it is not needed, or the service cannot
	refused int
}

// replaces lets the workspace's holder replace an outdated daemon. Without it,
// it does not.
func (w *workspace) replaces(call *handwritten.Call, all workspaces) {
	quiet := *call
	quiet.Err = io.Discard // a terminal may show the harness
	w.call, w.all = &quiet, all
}

// stuck says that the daemon is not replaced by itself.
func (w *workspace) stuck() bool {
	_, err := os.Stat(w.file(".stuck"))
	return err == nil
}

func (w *workspace) setStuck(on bool) {
	if on {
		_ = private.Write(w.file(".stuck"), nil)
	} else {
		_ = os.Remove(w.file(".stuck"))
	}
}

// typing says that a terminal of this machine has the person's unsent text in
// a prompt of the workspace.
func (w *workspace) typing() bool {
	info, err := os.Stat(w.file(".typing"))
	return err == nil && time.Since(info.ModTime()) < typingFor
}

// typed is said by a terminal, again and again while the draft is there.
func (w *workspace) typed() { _ = private.Write(w.file(".typing"), nil) }

// mayReplace replaces the daemon when it is outdated and nobody is in the
// middle of something. It says whether the lease is another one now.
func (w *workspace) mayReplace(ctx context.Context, r *replacing) bool {
	if w.all == nil || r.over || wall().Before(r.next) {
		return false
	}
	r.next = wall().Add(waitReplace)
	agents, err := w.all.list(ctx)
	if err != nil {
		return false
	}
	agents = slices.DeleteFunc(agents, func(one placed) bool { return one.Workspace != w.id || !one.Running })
	if len(agents) == 0 || !slices.ContainsFunc(agents, func(one placed) bool { return one.Outdated }) {
		return false
	}
	if !replaceable(agents, w.lease.id) || w.typing() {
		return false
	}
	at, err := w.all.replace(ctx, agents[0].ID)
	var refused *failure.Error
	switch code := codeOf(err); {
	case err == nil:
	case code == codeDaemonCurrent:
		r.over = true
		w.setStuck(false)
		return false
	case code == codeAgentBusy || code == codeStillStopping:
		if r.refused++; r.refused >= mostRefused {
			w.setStuck(true)
		}
		return false
	case errors.As(err, &refused) && (refused.Status == http.StatusNotFound || refused.Status == http.StatusMethodNotAllowed):
		r.over = true // a service of before qits-4990
		w.setStuck(true)
		return false
	default: // no network, or the service is down
		return false
	}
	r.over = true
	w.setStuck(false)
	if at.Lease == "" || at.Lease == w.lease.id {
		return false
	}
	w.moveTo(ctx, at.Lease)
	return true
}

// replaceable says that every agent is between two turns, in this lease.
func replaceable(agents []placed, lease string) bool {
	for _, one := range agents {
		if one.Activity != "IDLE" || one.Lease != lease {
			return false
		}
	}
	return true
}

// moveTo ends this container and starts that of the next lease, on the same
// volumes. A terminal of the old one finds the new one by what is kept.
func (w *workspace) moveTo(ctx context.Context, lease string) {
	next := *w
	e := *w.engine
	e.secrets = slices.Clone(e.secrets)
	next.engine, next.lease.id = &e, lease
	err := next.up(ctx, w.call, 0)
	if err == nil {
		_, _ = w.lease.report(ctx, stateExited, "its daemon was replaced", nil)
		return
	}
	why := "its daemon was to be replaced, but the new container did not start: " + err.Error()
	_ = w.finish(ctx, stateExited, why, nil, false)
	_ = next.finish(ctx, "", why, nil, false)
}

// holdOn holds the workspace, and each lease that follows it on this machine.
func (w *workspace) holdOn(ctx context.Context) {
	for at := w; ; {
		at.hold(ctx)
		a := at.about()
		if ctx.Err() != nil || a.Lease == at.lease.id || a.Ended != "" || a.Lease == "" {
			return
		}
		next := *at // the one before may still be in use
		next.lease.id = a.Lease
		at = &next
	}
}
