package adhoc

import (
	"cmp"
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
	type handoverNote struct {
		agent string
		text  string
	}
	agents, rows, stay, notes, handovers := []any{}, [][]string{}, []string{}, []string{}, []handoverNote{}
	for _, one := range all {
		state, used := "stopped", ""
		if one.Running {
			state = "runs"
		}
		if one.leaving() {
			state = "resolves its work, is removed then"
		}
		if tr := one.Transition; tr != nil {
			target := cmp.Or(tr.TargetLabel, tr.TargetHarness)
			switch tr.Status {
			case "HANDOVER":
				if target != "" {
					state = "transitioning to " + target + " (handover)"
				} else {
					state = "handover (decommissioning)"
				}
			case "REPLACING":
				if target != "" {
					state = "replacing with " + target
				} else {
					state = "replacing"
				}
			case "COMPLETED":
				if tr.ReplacementAgentID != "" {
					state = "transitioned -> " + tr.ReplacementAgentID
				} else {
					state = "handed over"
				}
			case "FAILED":
				state = "transition failed"
			}
		}
		agent := map[string]any{"name": one.Name, "title": one.title(), "id": one.ID, "project": one.Project, "workspaceId": one.Workspace, "admin": one.Admin,
			"running": one.Running, "host": one.Host, "work": append([]string{}, one.Work...)}
		if !one.Used.IsZero() {
			used, agent["usedAt"] = ago(one.Used), one.Used.UTC().Format(time.RFC3339)
		}
		if one.Asked {
			agent["removal"] = map[string]any{"keptBecause": answer.Line(one.Kept)}
		}
		if tr := one.Transition; tr != nil {
			trMap := map[string]any{
				"status":    tr.Status,
				"automatic": tr.Automatic,
			}
			if tr.TargetHarness != "" {
				trMap["targetHarness"] = tr.TargetHarness
			}
			if tr.TargetID != "" {
				trMap["targetId"] = tr.TargetID
			}
			if tr.TargetLabel != "" {
				trMap["targetLabel"] = tr.TargetLabel
			}
			if tr.TargetKind != "" {
				trMap["targetKind"] = tr.TargetKind
			}
			if tr.TargetAdmin != nil {
				trMap["targetAdmin"] = *tr.TargetAdmin
			}
			if !tr.RequestedAt.IsZero() {
				trMap["requestedAt"] = tr.RequestedAt.UTC().Format(time.RFC3339)
			}
			if tr.RequestedBy != "" {
				trMap["requestedBy"] = tr.RequestedBy
			}
			if tr.Reason != "" {
				trMap["reason"] = tr.Reason
			}
			if tr.Handover != "" {
				trMap["handover"] = tr.Handover
			}
			if !tr.HandoverAt.IsZero() {
				trMap["handoverAt"] = tr.HandoverAt.UTC().Format(time.RFC3339)
			}
			if tr.ReplacementAgentID != "" {
				trMap["replacementAgentId"] = tr.ReplacementAgentID
			}
			if tr.FailureReason != "" {
				trMap["failureReason"] = tr.FailureReason
			}
			if !tr.CompletedAt.IsZero() {
				trMap["completedAt"] = tr.CompletedAt.UTC().Format(time.RFC3339)
			}
			agent["transition"] = trMap
			if tr.FailureReason != "" {
				stay = append(stay, one.full()+" transition failed: "+tr.FailureReason)
			}
			if tr.ReplacementAgentID != "" {
				notes = append(notes, one.full()+" replacement agent: "+tr.ReplacementAgentID)
			}
			if strings.TrimSpace(tr.Handover) != "" {
				handovers = append(handovers, handoverNote{agent: one.full(), text: strings.TrimSpace(tr.Handover)})
			}
		}
		if one.Kept != "" {
			stay = append(stay, one.full()+" stays, although you asked for its removal: "+one.Kept)
		}
		agents = append(agents, agent)
		rows = append(rows, []string{answer.Line(one.Name), answer.Line(one.title()), state, answer.Dash(used), answer.Dash(strings.Join(one.Work, " · ")), answer.Dash(one.Workspace), answer.Dash(answer.Line(one.Host))})
	}
	return call.Print(answer.Of(map[string]any{"agents": agents}), func() {
		call.Table([]string{"NAME", "TITLE", "STATE", "LAST USED", "WORK", "WORKSPACE", "WHERE"}, rows)
		for _, text := range notes {
			call.Println(text)
		}
		for _, h := range handovers {
			call.Println()
			call.Println(h.agent + " handover:")
			_ = call.WriteText(h.text + "\n")
		}
		for _, text := range stay {
			call.Warn("%s", text)
		}
	})
}
