package adhoc

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// listCommand is where TAB takes the names from.
const listCommand = "agents adhoc list"

// listAgents is `qits agents adhoc list`: the agents that `restore` knows by a
// name, the last used first.
func listAgents(ctx context.Context, call *handwritten.Call) error {
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	var all []placed
	if !call.On("noWorkspace") {
		if all, err = (service{call.Platform}).list(ctx); err != nil {
			call.Warn("The agents in workspaces are not known: %v", err)
		}
	}
	for _, r := range s.all() {
		all = append(all, placed{ID: r.Session, Name: r.Name, Project: r.Project, Host: r.Folder, Used: r.Used})
	}
	slices.SortStableFunc(all, func(a, b placed) int { return b.Used.Compare(a.Used) })
	agents, rows := []any{}, [][]string{}
	for _, one := range all {
		state, used, where := "stopped", "", one.Host
		if one.Running {
			state = "runs"
		}
		if one.Workspace == "" { // only its terminal knows whether it runs
			state = ""
			if rest, below := strings.CutPrefix(where, call.Platform.Env["HOME"]+string(filepath.Separator)); below {
				where = "~/" + rest
			}
		}
		agent := map[string]any{"name": one.Name, "id": one.ID, "project": one.Project, "workspaceId": one.Workspace, "admin": one.Admin}
		if one.Workspace != "" {
			agent["running"], agent["host"], agent["work"] = one.Running, one.Host, append([]string{}, one.Work...)
		} else {
			agent["folder"] = one.Host
		}
		if !one.Used.IsZero() {
			used, agent["usedAt"] = ago(one.Used), one.Used.UTC().Format(time.RFC3339)
		}
		agents = append(agents, agent)
		rows = append(rows, []string{answer.Line(one.Name), answer.Dash(state), answer.Dash(used), answer.Dash(strings.Join(one.Work, " · ")), answer.Dash(one.Workspace), answer.Dash(answer.Line(where))})
	}
	return call.Print(answer.Of(map[string]any{"agents": agents}), func() {
		call.Table([]string{"NAME", "STATE", "LAST USED", "WORK", "WORKSPACE", "WHERE"}, rows)
	})
}
