package adhoc

import (
	"context"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// listCommand is where TAB takes the names from.
const listCommand = "agents adhoc list"

// listAgents is `qits agents adhoc list`: the person's agents, the last
// used first. An admin agent sees those of its workspace.
func listAgents(ctx context.Context, call *handwritten.Call) error {
	if call.Platform.Env[listsForTab] == "" && !byAgent(call) {
		clearRemoved(ctx, call)
	}
	all, err := service{call.Platform}.list(ctx)
	if err != nil {
		return err
	}
	slices.SortStableFunc(all, func(a, b placed) int { return b.Used.Compare(a.Used) })
	agents, rows, stay := []any{}, [][]string{}, []string{}
	for _, one := range all {
		state, used := "stopped", ""
		if one.Running {
			state = "runs"
		}
		if one.leaving() {
			state = "resolves its work, is removed then"
		}
		agent := map[string]any{"name": one.Name, "title": one.title(), "id": one.ID, "project": one.Project, "workspaceId": one.Workspace, "admin": one.Admin,
			"running": one.Running, "host": one.Host, "work": append([]string{}, one.Work...)}
		if !one.Used.IsZero() {
			used, agent["usedAt"] = ago(one.Used), one.Used.UTC().Format(time.RFC3339)
		}
		if one.Asked {
			agent["removal"] = map[string]any{"keptBecause": answer.Line(one.Kept)}
		}
		if one.Kept != "" {
			stay = append(stay, one.full()+" stays, although you asked for its removal: "+one.Kept)
		}
		agents = append(agents, agent)
		rows = append(rows, []string{answer.Line(one.Name), answer.Line(one.title()), state, answer.Dash(used), answer.Dash(strings.Join(one.Work, " · ")), answer.Dash(one.Workspace), answer.Dash(answer.Line(one.Host))})
	}
	return call.Print(answer.Of(map[string]any{"agents": agents}), func() {
		call.Table([]string{"NAME", "TITLE", "STATE", "LAST USED", "WORK", "WORKSPACE", "WHERE"}, rows)
		for _, text := range stay {
			call.Warn("%s", text)
		}
	})
}
