package adhoc

import (
	"cmp"
	"context"
	"fmt"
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
	a := w.about()
	lease := ""
	if a.Platform == "" || a.Platform == w.platform {
		lease = a.Lease
	}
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

// keptEntry names one local workspace record file on this machine.
type keptEntry struct{ id, key string }

// clearRemoved does so for every workspace that this machine still has files
// of. It says what it deleted, never stops the command that runs it, and does not
// hold it up for long.
func clearRemoved(ctx context.Context, call *handwritten.Call) {
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return
	}
	plat, err := platformID(call.Platform)
	if err != nil {
		return
	}
	regHost := registryHost(call.Platform)
	files, _ := filepath.Glob(filepath.Join(string(s), "workspaces", "*.json"))
	entries, leases := map[string][]keptEntry{}, []string{}
	for _, file := range files {
		stem := strings.TrimSuffix(filepath.Base(file), ".json")
		a := (&workspace{folder: filepath.Dir(file), key: stem}).about()
		if a.Lease == "" {
			continue
		}
		if a.Platform != "" && a.Platform != plat {
			continue
		}
		if a.Platform == "" && imageHost(a.Filler) != "" && regHost != "" && !fromRegistry(a.Filler, regHost) {
			continue
		}
		id := cmp.Or(a.Workspace, stem)
		if len(entries[a.Lease]) == 0 {
			leases = append(leases, a.Lease)
		}
		entries[a.Lease] = append(entries[a.Lease], keptEntry{id: id, key: stem})
	}
	if len(leases) == 0 {
		return
	}
	claimant, err := os.ReadFile(filepath.Join(string(s), "claimant"))
	if err != nil {
		return
	}
	gone := removedOf(ctx, call.Platform, string(claimant), leases)
	todo := map[string][]keptEntry{}
	var ids []string
	for lease, id := range gone {
		if id == "" {
			continue
		}
		for _, item := range entries[lease] {
			if item.id == id {
				todo[lease] = append(todo[lease], item)
				ids = append(ids, id)
			}
		}
	}
	if len(todo) == 0 {
		return
	}
	slices.Sort(ids)
	limited, end := context.WithTimeout(ctx, clearLimit)
	defer end()
	news := make(chan string)
	go func() {
		defer close(news)
		clearAll(limited, call.Platform, s, todo, ids, func(text string) { news <- text })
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
			call.Warn("Deleting what this machine still has of removed workspaces: %s.", strings.Join(ids, ", "))
		}
	}
}

// clearAll clears the workspaces, by their lease, until the context ends. They
// come in no order, so that a slow one does not keep the same others waiting
// each time.
func clearAll(ctx context.Context, p *platform.Platform, s store, gone map[string][]keptEntry, allIDs []string, say func(string)) {
	failed := func(ids string, why any) {
		say(fmt.Sprintf("This machine still has something of removed workspaces: %s. The next `qits agents adhoc` command tries again. %v", ids, why))
	}
	e, err := engineOf(ctx, p.Env)
	if err != nil {
		failed(strings.Join(allIDs, ", "), err)
		return
	}
	var left []string
	for lease, items := range gone {
		for _, item := range items {
			if ctx.Err() != nil {
				left = append(left, item.id)
				continue
			}
			cleared := false
			w, err := workspaceWithKey(p, e, s, item.id, lease, item.key)
			if err == nil {
				cleared, err = w.clearOf(ctx, lease, lateLock)
			}
			if err != nil {
				failed(item.id, err)
			} else if cleared {
				say(fmt.Sprintf("Workspace %s was removed, so its container and its files on this machine are deleted.", item.id))
			}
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
func (w *workspace) clearSoon(ctx context.Context, clear func(context.Context) (bool, error), late func(what string)) (cleared bool, err error) {
	at := w // what clearOwned looks at
	if _, exists, _ := w.readAbout(); w.legacyAmbiguous && !exists {
		older := *w
		older.adoptLegacy()
		at = &older
	}
	limited, end := at.limited(ctx)
	defer end()
	type answer struct {
		cleared bool
		err     error
	}
	said := make(chan answer, 1)
	go func() { cleared, err := clear(limited); said <- answer{cleared, err} }()
	waiting(func() {
		var one answer
		select {
		case one = <-said:
		case <-limited.Done():
			select {
			case one = <-said:
			case <-time.After(lateLock): // it tidies up, and Docker may not answer that either
			}
		}
		cleared, err = one.cleared, one.err
	}, func() {
		if at.hadElsewhere() {
			late("Waiting for another qits process that has workspace " + w.id + ".")
		} else {
			late("Waiting for Docker to delete the container and the files of workspace " + w.id + ".")
		}
	})
	if why := context.Cause(limited); why != nil && !cleared {
		err = why
	}
	if err == nil || ctx.Err() != nil {
		return cleared, err
	}
	return false, at.leftOver(ctx, err)
}

// leftOver says who deletes the rest of a removed workspace. It gives the person
// a command only for what is known to be of this platform.
func (w *workspace) leftOver(ctx context.Context, why error) error {
	a := w.about()
	if a.Lease != "" && (a.Platform == "" || a.Platform == w.platform) && removedOf(ctx, w.lease.p, w.lease.claimant, []string{a.Lease})[a.Lease] == w.id {
		return failure.Failedf("The next `qits agents adhoc` command tries again. %v", why)
	}
	asking, end := context.WithTimeout(ctx, askLimit)
	defer end()
	if w.ours(asking) {
		return failure.Failedf("%v\nThe next `qits agents adhoc` command may not know of it. This deletes what is left: docker rm -f %s; %s", why, w.name, w.volumesByHand(asking))
	}
	return failure.Failedf("%v\nThe next `qits agents adhoc` command may not know of it. Look at the container and the volumes that begin with %s before you delete them: they may be of another platform.", why, w.name)
}

// ours says whether all that has the workspace's name here is of this platform.
func (w *workspace) ours(ctx context.Context) bool {
	a := w.about()
	if a.Lease == "" || a.Platform != w.platform && (a.Platform != "" || a.Lease != w.lease.id) {
		return false
	}
	if found, err := w.engine.inspect(ctx, w.name); err != nil || w.otherContainer(found) {
		return false
	}
	for _, volume := range []string{w.filesVolume(), w.homeVolume()} {
		if _, _, labels, err := w.engine.volume(ctx, volume); err != nil || w.otherVolume(labels) {
			return false
		}
	}
	return true
}

// inDoubt names what clearOwned left on this machine because nobody can tell
// whose it is, after a space, or is "". It gives no command to delete that: it
// may be of another platform. What is known to be of one is not named.
func (w *workspace) inDoubt(ctx context.Context) (said string) {
	ctx, end := context.WithTimeout(ctx, askLimit)
	defer end()
	older := *w
	older.adoptLegacy()
	all := []*workspace{w}
	if w.key != w.id {
		all = append(all, &older)
	}
	for _, one := range all {
		a, exists, ok := one.readAbout()
		why := ""
		switch {
		case !exists:
			why = "they have no record"
		case !ok:
			why = "their record is damaged"
		case legacyOwnership(a, w.platform, registryHost(w.lease.p), w.lease.id) == legacyOther:
			continue
		case a.Lease == "":
			why = "their record names no lease"
		default:
			why = "the lease in their record is not known to be of this workspace"
		}
		there, others, err := one.inDocker(ctx)
		if others {
			continue
		}
		if err != nil {
			said += fmt.Sprintf(" It is not known whether files of a workspace %s stay on this machine: %v", w.id, err)
			continue
		}
		if exists {
			there = append(there, one.file(".json"))
		}
		if len(there) > 0 {
			said += fmt.Sprintf(" But this stays on this machine, for qits cannot tell whose files these are (%s): %s.", why, strings.Join(there, ", "))
		}
	}
	return said
}

// inDocker names what Docker has under the workspace's name. others: some of it is
// of another platform.
func (w *workspace) inDocker(ctx context.Context) (there []string, others bool, err error) {
	found, err := w.engine.inspect(ctx, w.name)
	if err != nil || w.otherContainer(found) {
		return nil, err == nil, err
	}
	if found != nil {
		there = append(there, "container "+w.name)
	}
	for _, volume := range []string{w.filesVolume(), w.homeVolume()} {
		known, path, labels, err := w.engine.volume(ctx, volume)
		if err != nil || w.otherVolume(labels) {
			return nil, err == nil, err
		}
		if path != "" {
			there = append(there, path)
		}
		if known {
			there = append(there, "volume "+volume)
		}
	}
	return there, false, nil
}
