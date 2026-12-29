package adhoc

import (
	"cmp"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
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
		if cleared, err := w.clearOf(ctx, lease); cleared || err != nil {
			return cleared, err
		}
	}
	there, err := w.here(ctx)
	return err == nil && !there, nil
}

// clearRemoved does so for every workspace that this machine still has files
// of. It says what it deleted, and never stops the command that runs it.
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
	type keptEntry struct{ id, key string }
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
		if a.Platform == "" && a.Filler != "" && regHost != "" && !fromRegistry(a.Filler, regHost) {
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
	var e *engine
	for lease, id := range removedOf(ctx, call.Platform, string(claimant), leases) {
		if id == "" {
			continue
		}
		for _, item := range entries[lease] {
			if item.id != id {
				continue
			}
			cleared := false
			var err error
			if e == nil {
				e, err = engineOf(ctx, call.Platform.Env)
			}
			if err == nil {
				var w *workspace
				if w, err = workspaceWithKey(call.Platform, e, s, id, lease, item.key); err == nil {
					limited, end := context.WithTimeout(ctx, closing)
					cleared, err = w.clearOf(limited, lease)
					end()
				}
			}
			if err != nil {
				call.Warn("%v", failure.Failedf("Workspace %s was removed, but this machine still has something of it. %v", id, err))
			} else if cleared {
				call.Warn("Workspace %s was removed, so its container and its files on this machine are deleted.", id)
			}
		}
	}
}
