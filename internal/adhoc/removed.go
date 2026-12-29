package adhoc

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// The person can remove a workspace's last agent in the app, too. This machine
// then deletes the files, but only when qits-workspaces says of this very
// workspace that its leader removed it (qits-5784). A lease that ended, an
// agent that is missing in a list, and any error say nothing about the files.

const (
	askLimit   = 5 * time.Second // the question must not hold up a command
	mostLeases = 100             // that qits-workspaces takes at once
)

// All workspaces together, or the one that a command ends: what is left then,
// the next command or the background process deletes.
var (
	clearLimit = 20 * time.Second
	lateClear  = 2 * time.Second // then the person hears of the wait

	errHad    = failure.Failedf("Another process has had the workspace all the time.")
	errSilent = failure.Failedf("Docker does not answer.")
	errNoTime = failure.Failedf("There was no time for all of it.")
)

// listsForTab is set where TAB runs a list, which nobody reads.
const listsForTab = "QITS_COMPLETE_LIST"

// removedOf are the workspaces that their leader removed, by their lease.
// Whatever goes wrong, none is.
func removedOf(ctx context.Context, p *platform.Platform, claimant string, leases []string) map[string]string {
	ctx, end := context.WithTimeout(ctx, askLimit)
	defer end()
	out := map[string]string{}
	for len(leases) > 0 {
		some := leases[:min(len(leases), mostLeases)]
		leases = leases[len(some):]
		said, err := answer.Call(ctx, p, platform.Request{App: "workspaces", Method: http.MethodPost, Path: "/workspaces/api/adhoc/leases/removed"}, struct {
			Claimant string   `json:"claimant"`
			Leases   []string `json:"leaseIds"`
		}{claimant, some})
		if err != nil {
			return out
		}
		for _, one := range said.Items("removed") {
			out[one.Text("leaseId")] = one.Text("workspaceId")
		}
	}
	return out
}

// clearRemoved deletes what this machine has of the workspace if its leader
// removed it. It says whether that is so and all is gone: another process, such
// as the background one, may have deleted it.
func (w *workspace) clearRemoved(ctx context.Context) (bool, error) {
	lease := w.about().Lease
	ask := cmp.Or(lease, w.lease.id)
	if ask == "" || removedOf(ctx, w.lease.p, w.lease.claimant, []string{ask})[ask] != w.id {
		return false, nil
	}
	if lease != "" {
		if cleared, err := w.clearOf(ctx, lease, 0); cleared || err != nil {
			return cleared, err
		}
	}
	there, err := w.here(ctx)
	return err == nil && !there, nil
}

// clearRemoved does so for every workspace that this machine still has files
// of. It says what it deleted, never stops the command that runs it, and does not
// hold it up for long.
func clearRemoved(ctx context.Context, call *handwritten.Call) {
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return
	}
	files, _ := filepath.Glob(filepath.Join(string(s), "workspaces", "*.json"))
	ids, leases := map[string]string{}, []string{}
	for _, file := range files {
		id := strings.TrimSuffix(filepath.Base(file), ".json")
		if lease := (&workspace{folder: filepath.Dir(file), id: id}).about().Lease; lease != "" {
			ids[lease], leases = id, append(leases, lease)
		}
	}
	if len(leases) == 0 {
		return
	}
	claimant, err := os.ReadFile(filepath.Join(string(s), "claimant"))
	if err != nil {
		return
	}
	gone := removedOf(ctx, call.Platform, string(claimant), leases)
	maps.DeleteFunc(gone, func(lease, id string) bool { return id == "" || ids[lease] != id })
	if len(gone) == 0 {
		return
	}
	limited, end := context.WithTimeout(ctx, clearLimit)
	defer end()
	news := make(chan string)
	go func() {
		defer close(news)
		clearAll(limited, call.Platform, s, gone, func(text string) { news <- text })
	}()
	late := time.After(lateClear)
	for {
		select {
		case text, more := <-news:
			if !more {
				return
			}
			call.Warn("%s", text)
		case <-late:
			call.Warn("Deleting what this machine still has of removed workspaces: %s.", strings.Join(slices.Sorted(maps.Values(gone)), ", "))
		}
	}
}

// clearAll clears the workspaces, by their lease, until the context ends. They
// come in no order, so that a slow one does not keep the same others waiting
// each time.
func clearAll(ctx context.Context, p *platform.Platform, s store, gone map[string]string, say func(string)) {
	failed := func(ids string, why any) {
		say(fmt.Sprintf("This machine still has something of removed workspaces: %s. The next `qits agents adhoc` command tries again. %v", ids, why))
	}
	e, err := engineOf(ctx, p.Env)
	if err != nil {
		failed(strings.Join(slices.Sorted(maps.Values(gone)), ", "), err)
		return
	}
	var left []string
	for lease, id := range gone {
		if ctx.Err() != nil {
			left = append(left, id)
			continue
		}
		cleared := false
		w, err := workspaceOf(p, e, s, id, lease)
		if err == nil {
			cleared, err = w.clearOf(ctx, lease, lateLock)
		}
		if err != nil {
			failed(id, err)
		} else if cleared {
			say(fmt.Sprintf("Workspace %s was removed, so its container and its files on this machine are deleted.", id))
		}
	}
	if len(left) > 0 {
		slices.Sort(left)
		failed(strings.Join(left, ", "), "There was no time for it.")
	}
}

// waiting runs do, and calls late when that takes long.
func waiting(do, late func()) {
	over := make(chan struct{})
	go func() { do(); close(over) }()
	select {
	case <-over:
	case <-time.After(lateClear):
		late()
		<-over
	}
}

// limited ends with clearLimit, but gives a directory that is being deleted then
// lockLimit: a large one takes a while.
func (w *workspace) limited(ctx context.Context) (context.Context, func()) {
	ctx, end := context.WithTimeoutCause(ctx, lockLimit, errNoTime)
	ctx, cut := context.WithCancelCause(ctx)
	look := time.AfterFunc(clearLimit, func() {
		if w.hadElsewhere() {
			cut(errHad)
			return
		}
		asking, end := context.WithTimeout(ctx, lateLock)
		defer end()
		if found, err := w.engine.inspect(asking, w.name+"-erase"); err != nil {
			cut(errSilent)
		} else if found == nil || !found.State.Running {
			cut(errNoTime)
		}
	})
	return ctx, func() { look.Stop(); cut(nil); end() }
}

// hadElsewhere says whether another process starts or ends the container. This
// one may try the lock at the same moment, which hides the other: so it looks
// more than once.
func (w *workspace) hadElsewhere() bool {
	for range 3 {
		if pid, err := private.Holder(w.file(".start.lock")); pid != 0 || err != nil {
			return true
		}
		time.Sleep(waitLock / 4)
	}
	return false
}

// clearSoon clears the workspace that its last agent leaves, and does not wait
// long for another process or for Docker. late says what it waits for. The
// error says who deletes the rest.
func (w *workspace) clearSoon(ctx context.Context, clear func(context.Context) error, late func(what string)) (err error) {
	limited, end := w.limited(ctx)
	defer end()
	said := make(chan error, 1)
	go func() { said <- clear(limited) }()
	waiting(func() {
		select {
		case err = <-said:
			return
		case <-limited.Done():
		}
		select {
		case err = <-said:
		case <-time.After(lateLock): // it tidies up, and Docker may not answer that either
			err = context.Cause(limited)
		}
	}, func() {
		if w.hadElsewhere() {
			late("Waiting for another qits process that has workspace " + w.id + ".")
		} else {
			late("Waiting for Docker to delete the container and the files of workspace " + w.id + ".")
		}
	})
	if err == nil || ctx.Err() != nil {
		return err
	}
	if why := context.Cause(limited); why != nil {
		err = why
	}
	if lease := w.about().Lease; lease != "" && removedOf(ctx, w.lease.p, w.lease.claimant, []string{lease})[lease] == w.id {
		return failure.Failedf("The next `qits agents adhoc` command tries again. %v", err)
	}
	asking, stop := context.WithTimeout(ctx, askLimit)
	defer stop()
	return failure.Failedf("%v\nThe next `qits agents adhoc` command may not know of it. This deletes what is left: docker rm -f %s; %s", err, w.name, w.volumesByHand(asking))
}
