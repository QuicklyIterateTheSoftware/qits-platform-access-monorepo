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
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// The person can remove a workspace's last agent in the app, too. This machine
// then deletes the files, but only when qits-workspaces says of this very
// workspace that its leader removed it (qits-5784). A lease that ended, an
// agent that is missing in a list, and any error say nothing about the files.

const (
	askLimit   = 5 * time.Second // the question must not hold up a command
	mostLeases = 100             // that qits-workspaces takes at once
)

// All workspaces together: what is left then, the next command or the
// background process deletes.
var (
	clearLimit = 20 * time.Second
	lateClear  = 2 * time.Second // then the person hears of the wait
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
