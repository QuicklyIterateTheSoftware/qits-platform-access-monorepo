package adhoc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// A process that waits in the kernel for a file system that does not answer
// outlives SIGKILL, and Docker can then neither stop nor remove its container.
// Such a container gets another name, so that the workspace's next one can
// start on the same volumes. That is safe only because Docker has sent SIGKILL:
// no process in it runs a line of code again.

// killed says that Docker sent SIGKILL and the container is still there.
func killed(err error) bool {
	var refused *refusedByEngine
	return errors.As(err, &refused) && strings.Contains(refused.message, "did not receive an exit event")
}

func (w *workspace) stuckName(id string) string {
	return w.name + "-stuck-" + id[:min(len(id), 12)]
}

// sweep removes the containers that were set aside and have ended since, such
// as by a restart of the machine. It is no reason to fail.
func (w *workspace) sweep(ctx context.Context) {
	filters, _ := json.Marshal(map[string][]string{"label": {labelWorkspace + "=" + w.id}})
	var all []struct {
		ID     string `json:"Id"`
		Names  []string
		State  string
		Labels map[string]string
	}
	if w.engine.call(ctx, http.MethodGet, "/containers/json?all=true&filters="+url.QueryEscape(string(filters)), nil, &all) != nil {
		return
	}
	for _, one := range all {
		if p := one.Labels[labelPlatform]; p != "" && p != w.platform {
			continue
		}
		if len(one.Names) == 1 && one.Names[0] == "/"+w.stuckName(one.ID) && one.State != "running" {
			_ = w.engine.remove(ctx, one.ID)
		}
	}
}
