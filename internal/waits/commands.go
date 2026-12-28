// Package waits is the bare `qits wait`: an agent, or a project's desk, declares what it
// waits on, and qits-workspaces gives it a turn when that happens. The command
// never waits itself.
package waits

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// holder are the options for whose wait it is.
var holder = []index.Arg{
	{Key: "agent", Options: []string{"--agent"}, Type: "string", Label: "id", Description: "The agent whose wait it is. Not with --desk. Default: QITS_AGENT_ID, unless QITS_DESK_PROJECT is set (on the MCP server, from the caller's token's agent claim)."},
	{Key: "desk", Options: []string{"--desk"}, Type: "string", Label: "project", Completes: "projects list", Description: "The project whose desk's wait it is: its id, slug or name. Not with --agent. Default: QITS_DESK_PROJECT (on the MCP server, from the caller's token, when it names no agent and is a desk's: its project claim, or without one the platform's own project)."},
	{Key: "work", Options: []string{"--work"}, Type: "string", Label: "item", Description: "The work item this wait is for, of the agent's project, or of any for a long-running agent whose token names no project: its qualified id (qits-123) or its id. Lists and the turn that ends the wait name it. A project's long-running agent names one on every wait. Not for a desk."},
}

var declaration = []index.Arg{
	{Key: "timeout", Options: []string{"--timeout"}, Type: "string", Label: "duration", Description: "Close the wait and wake the agent after this long, if nothing fitted: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H). Default: 8h, the platform's ceiling for an unstated timeout; the most any wait may run is 24h."},
	{Key: "label", Options: []string{"--label"}, Type: "string", Label: "text", Description: "What the agent waits on, in a few words. The platform shows the agent as `waiting on <label>`."},
}

func args(lists ...[]index.Arg) []index.Arg {
	var all []index.Arg
	for _, list := range lists {
		all = append(all, list...)
	}
	return all
}

// Commands is `wait`. Those below it are generated.
var Commands = []handwritten.Command{
	{Run: declareAny, Command: index.Command{
		Command: "wait",
		Summary: "Declares what this holder waits on: a domain event that fits a selection. The platform gives the holder a turn when one arrives, or when the timeout passes. The command returns at once; it never blocks.",
		Notes: []string{
			"Bare, it takes the event's name and its conditions. branch, release-request and work are presets for the usual waits; list shows the holder's waits and cancel ends one.",
			"Declare the wait, then end your turn. You get a new turn that names what fired: the event, or the timeout. Never poll in a background loop (sleep, watch, `qits events`) for something a wait can say.",
			"A timer is --after <duration> or --until <instant> instead of an event: the holder gets a turn when that time comes, and no event wakes it. To look at something again later, declare a timer, never a selection made so that it cannot match. A timer takes --label, and neither --event, --when nor --timeout.",
			"Prefer `wait branch` for your own work: a request id goes stale when it refolds or is superseded.",
			"Each --when is one group of conditions, separated by spaces, that must all hold. An event that fits any group matches; with no --when, every event of the name does, but a step event (ReleaseRequestStepChanged) needs one. Conditions: path=value equal, path^=value starts with, path? present, !path absent. A path is the payload's fields joined by dots; [] after a field means some element of that array, and the conditions of one group that go through the same name[] must hold on the same element (entities[].entityId=<id> entities[].status=VERIFIED). Quote a value that holds spaces or is empty: label=\"two words\", note=\"\". At most 16 groups of 8 conditions.",
			"Two --when are OR, not AND: --when 'repoName=a' --when 'status=b' fires on either; --when 'repoName=a status=b' needs both.",
			"The holder is --agent or --desk, else QITS_DESK_PROJECT, else QITS_AGENT_ID, which the harness sets. The MCP server sets them from the caller's token, and the commands below this one always ask that token. An ordinary agent may declare and cancel waits for itself only; a project's desk, for its own project's only.",
			"With none of those, the holder is the project's long-running agent the caller's token belongs to, and every wait it declares is held for one work item: --work, else the item `wait work` names, else the <id> of a `wait branch` on ticket/<id> or epic/<id>.",
			"While a wait is open, the platform shows the holder as waiting on its label, not as blocked. A wait closes when it fires, times out, is cancelled, or breaks: the platform decided it can never fire (BROKEN, with a reason). Declare a new one to wait again.",
			"Waits take qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent. An ordinary agent declares, lists and cancels its own waits only; qits:desk-admin acts on the agents of its own project; qits:admin, qits:admin-agent and qits:system act on any agent and any desk. But only the person who leads an ad-hoc agent, that agent itself and the platform change its waits.",
		},
		Examples: []string{
			"qits wait branch ticket/qits-123 --until released",
			"qits wait release-request qits-ci-service-rr-12",
			"qits wait work qits-123 --status VERIFIED --timeout 2h",
			"qits wait --event ReleaseRequestStepChanged --when 'stepRunId=108974 state=FAILED' --label 'tests to fail'",
			"qits wait --event ReleaseRequestPhaseEnded --when 'releaseRequestQualifiedId=qits-ci-service-rr-12 phase=build state=SUCCEEDED' --when 'releaseRequestQualifiedId=qits-ci-service-rr-12 phase=build state=FAILED' --label 'the build'",
			"qits wait --event EntityTransitioned --when 'entities[].status=VERIFIED' --timeout 30m",
			"qits wait --after 2h --label 'sweep cancelled runs'",
			"qits wait --until 2026-11-18T03:05:00Z --label '03:00 GC run'",
			"qits wait list --state OPEN",
			"qits wait cancel 7c1e2d3f-0000-4000-8000-000000000001",
			"qits wait release-request qits-ci-service-rr-12 --desk qits",
			"qits wait list --work qits-123",
		},
		ExitCodes: []string{
			"The wait is declared; it is printed. A wait already MATCHED or otherwise closed when declared is 0 too: there is nothing left to wait for.",
			"The platform refused (the message names the status), cannot be reached, or the wait came back BROKEN already (the platform decided it can never fire; the message says why).",
			"Used wrongly (no holder and no --work, both --agent and --desk, --work for a desk, no --event and no timer, a --when, --timeout, --after or --until that cannot be read or is over a limit, a timer given with a selection or --timeout, an --until in the past), not signed in, or the session ended.",
		},
		Args: args([]index.Arg{
			{Key: "event", Options: []string{"--event"}, Type: "string", Label: "Name", Description: "Required, unless a preset is named or the wait is a timer (--after, --until). The event's name, as the bus carries it: ReleaseRequestPhaseEnded, EntityTransitioned. ReleaseRequestStepChanged comes only when a step failed, or when the step `build and test` succeeded."},
			{Key: "when", Options: []string{"--when"}, Type: "array", Items: "string", Raw: true, Label: "conditions", Description: "One group of conditions, for example 'releaseRequestQualifiedId=<id> phase=build state=SUCCEEDED'. Give it again for another group, up to 16: that is OR, not AND, so an event fitting either fires the wait. Conditions that must all hold go in the one quoted --when. Without one, every event of the name fits; a step event needs one."},
			{Key: "after", Options: []string{"--after"}, Type: "string", Label: "duration", Description: "A timer: wake the holder after this long, with no event. 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H), as --timeout; the most is 24h, and the platform refuses a longer one. Not with --event, --when, --timeout or --until."},
			{Key: "until", Options: []string{"--until"}, Type: "string", Label: "instant", Description: "A timer: wake the holder at this time, with no event. ISO-8601 with a zone: 2026-11-18T03:05:00Z or 2026-11-18T04:05:00+01:00. It must be in the future and at most 24h away. Not with --event, --when, --timeout or --after."},
		}, declaration, holder),
	}},
}
