package adhoc

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/network"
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
	closing     = time.Minute      // the most that a start or a stop goes on after qits was closed
	lockLimit   = time.Minute      // the most that the end of the container takes, also when another process has the workspace
	mostRefused = 5                // refusals or failed pulls in a row, after which it gives up or tells the person what to do
)

// obtain brings the image of the next container onto this machine.
var obtain = network.Obtain

// replacing is what the holder knows of the replacement.
type replacing struct {
	next time.Time
	over bool // it happened, it is not needed, or the service cannot

	mu      sync.Mutex
	pulling bool // one pull at a time, beside the reports of the lease
	failed  int  // pulls in a row that did not bring the image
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

// typed is said by a terminal at each key, and again and again while the draft
// is there.
func (w *workspace) typed() { touch(w.file(".typing")) }

// typed says so beside the loop: the person's keys and the screen never wait
// for the disk (qits-5435). One touch counts for touchEvery.
func (c *crew) typed(w *workspace) {
	if path := w.file(".typing"); time.Since(c.marked[path]) >= touchEvery {
		c.marked[path] = time.Now()
		go touch(path)
	}
}

// touch makes the file, or makes it new again. It is not synced: only its time
// counts, and only for typingFor.
var touch = func(path string) {
	if private.Folder(filepath.Dir(path)) != nil {
		return
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return
	}
	file.Close()
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// mayReplace replaces the daemon when it is outdated and nobody is in the
// middle of something. running is the image of the container now. It says
// whether the lease is another one now.
func (w *workspace) mayReplace(ctx context.Context, r *replacing, running string) bool {
	if w.all == nil || r.over || wall().Before(r.next) || w.updating() {
		return false
	}
	r.next = wall().Add(waitReplace)
	agents, err := w.all.list(ctx)
	if err != nil {
		return false
	}
	agents = slices.DeleteFunc(agents, func(one placed) bool { return one.Workspace != w.id || !one.Running })
	outdated := slices.IndexFunc(agents, func(one placed) bool { return one.Outdated })
	if outdated < 0 {
		return false
	}
	// The old container goes before the new one starts: without the new
	// image here, nothing would run.
	if !w.obtained(ctx, r, running, agents[outdated].Image) {
		return false
	}
	if !replaceable(agents, w.lease.id) || w.typing() {
		return false
	}
	w.setReplacing(true)
	at, err := w.all.replace(ctx, agents[0].ID, false)
	var refused *failure.Error
	switch code := codeOf(err); {
	case err == nil:
	case code == codeDaemonCurrent:
		r.over = true
		w.setStuck(false)
		return false
	case code == codeAgentBusy: // a turn began since the list; waiting is all it takes
		return false
	case code == codeStillStopping: // the lease has ended: there is no way back
		at.Lease = ""
	case errors.As(err, &refused) && (refused.Status == http.StatusNotFound || refused.Status == http.StatusMethodNotAllowed):
		r.over = true // a service of before qits-4990
		w.setStuck(true)
		return false
	default: // no network, or the service is down
		return false
	}
	r.over = true
	w.setStuck(false)
	if err == nil && at.Lease == w.lease.id {
		return false
	}
	w.moveTo(ctx, agents[0].ID, at.Lease)
	return w.about().Lease != w.lease.id
}

// obtained says that the image of the current version is on this machine. When
// it is not, it is pulled meanwhile, and a later look finds it.
func (w *workspace) obtained(ctx context.Context, r *replacing, running, version string) bool {
	image, ok := imageAt(running, version)
	if !ok || w.allowed(&spec{image: image}) != nil {
		w.setStuck(true) // waiting does not mend it
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pulling {
		return false
	}
	if r.failed >= mostRefused {
		w.setStuck(true)
	}
	there, err := w.engine.hasImage(ctx, image)
	if err != nil {
		return false
	}
	if there {
		if r.failed >= mostRefused {
			w.setStuck(false)
		}
		r.failed = 0
		return true
	}
	r.pulling = true
	call, pull := w.call, obtain
	go func() {
		err := pull(ctx, call.Platform, call.Err, image)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.pulling = false
		if err != nil && ctx.Err() == nil {
			r.failed++
		}
	}()
	return false
}

// imageAt is the image of the container now, at that version.
func imageAt(running, version string) (string, bool) {
	name, _, _ := strings.Cut(running, "@")
	if colon := strings.LastIndex(name, ":"); colon > strings.LastIndex(name, "/") {
		name = name[:colon]
	}
	image := name + ":" + version
	return image, version != "" && imageForm.MatchString(running) && imageForm.MatchString(image)
}

// replaceable says that every agent may be between two turns, in this lease.
// The harness says WAITING a minute after a turn, but also of a question to the
// person: qits-workspaces tells them apart, and refuses the replacement then.
func replaceable(agents []placed, lease string) bool {
	for _, one := range agents {
		if one.Activity != "IDLE" && one.Activity != "WAITING" || one.Lease != lease {
			return false
		}
	}
	return true
}

func (w *workspace) setReplacing(on bool) {
	if a := w.about(); a.Lease == w.lease.id && a.Replacing != on {
		a.Replacing = on
		_ = w.keep(a)
	}
}

// resume goes on with a replacement that another process began. It says
// whether that is over; else it is tried again.
func (w *workspace) resume(ctx context.Context) bool {
	agents, err := w.all.list(ctx)
	if err != nil {
		return false
	}
	at := slices.IndexFunc(agents, func(one placed) bool { return one.Workspace == w.id && one.Running })
	if at < 0 { // they were stopped meanwhile
		w.setReplacing(false)
		w.setUpdating(false)
		return false
	}
	w.moveTo(ctx, agents[at].ID, "")
	return w.about().Lease != w.lease.id // else this lease is held on, or has its end
}

// moveTo ends this container and starts that of the next lease, on the same
// volumes. next is that lease, "" when the platform still waits for this
// machine to say that the old container is gone (qits-5072). A terminal of the
// old one waits for the lock, and finds the new one by what is kept.
func (w *workspace) moveTo(ctx context.Context, agent, next string) {
	err := w.moveLocked(ctx, agent, next)
	if err != nil && ctx.Err() == nil {
		_ = w.finish(ctx, stateExited, "its daemon was to be replaced, but the new container did not start: "+err.Error(), nil, false)
	}
}

func (w *workspace) moveLocked(ctx context.Context, agent, lease string) error {
	lock, err := w.startLock(ctx)
	if err != nil {
		return err
	}
	defer lock.Release()
	if a := w.about(); a.Lease != w.lease.id || !a.Replacing && !w.updating() { // another process was faster
		return nil
	}
	return w.exchange(ctx, agent, lease)
}

// exchange is the part of a replacement that needs the lock of the start: the
// old container goes, and the one of the next lease comes.
func (w *workspace) exchange(ctx context.Context, agent, lease string) error {
	w.away(ctx)
	for try := 1; ; try++ {
		_, _ = w.lease.report(ctx, stateExited, "its daemon was replaced", nil) // again, for it may not have arrived
		if lease != "" {
			break
		}
		at, err := w.all.replace(ctx, agent, false)
		if err == nil && at.Lease != w.lease.id {
			lease = at.Lease
		}
		if lease != "" {
			break
		}
		if try == mostRefused {
			if err == nil {
				err = failure.Failedf("The platform gave no new lease.")
			}
			return err
		}
		if pause(ctx, waitRetry); ctx.Err() != nil {
			return ctx.Err()
		}
	}
	to := *w
	e := *w.engine
	e.secrets = slices.Clone(e.secrets)
	to.engine, to.lease.id = &e, lease
	// Nobody goes on with half a start, so it is not broken off when qits closes.
	ctx, end := lasting(ctx, closing)
	defer end()
	return to.upLocked(ctx, w.call, 0)
}

// lasting goes on for a while after the context has ended.
func lasting(ctx context.Context, d time.Duration) (context.Context, func()) {
	longer, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { pause(longer, d); cancel() })
	return longer, func() { stop(); cancel() }
}

// holdOn holds the workspace, and each lease that follows it on this machine.
// When the person removed the workspace, its files go at the end.
func (w *workspace) holdOn(ctx context.Context) {
	for at := w; ; {
		at.hold(ctx)
		a := at.about()
		if ctx.Err() == nil && a.Ended != "" {
			_, _ = at.clearRemoved(ctx) // what fails, the next command does
		}
		if ctx.Err() != nil || a.Lease == at.lease.id || a.Ended != "" || a.Lease == "" {
			return
		}
		next := *at // the one before may still be in use
		next.lease.id = a.Lease
		at = &next
	}
}
