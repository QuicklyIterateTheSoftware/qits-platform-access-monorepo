// Package waits is `qits wait`: an agent, or a project's desk, declares what it
// waits on, and qits-workspaces gives it a turn when that happens. The command
// never waits itself.
package waits

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

var states = []any{"OPEN", "MATCHED", "TIMED_OUT", "BROKEN", "CANCELLED"}

// holder are the options of every command: whose waits these are.
var holder = []index.Arg{
	{Key: "agent", Options: []string{"--agent"}, Type: "string", Label: "id", Description: "The agent whose waits these are. Not with --desk. Default: QITS_AGENT_ID (on the MCP server, from the caller's token's agent claim)."},
	{Key: "desk", Options: []string{"--desk"}, Type: "string", Label: "project", Completes: "projects list", Description: "The project whose desk's waits these are: its id, slug or name. Not with --agent. Default: QITS_DESK_PROJECT (on the MCP server, from the caller's token's project claim, when the token names no agent and is a desk's)."},
	{Key: "work", Options: []string{"--work"}, Type: "string", Label: "item", Description: "The work item this wait is for: a project's long-running agent names one on every wait. Its qualified id (qits-123) or its id. Default: the item of `wait work`, or the <id> of `wait branch ticket/<id>` or `epic/<id>`. With list, only that item's waits."},
}

var declaration = []index.Arg{
	{Key: "timeout", Options: []string{"--timeout"}, Type: "string", Label: "duration", Description: "Close the wait and wake the agent after this long, if nothing fitted: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H). Default: 8h, the platform's ceiling for an unstated timeout; the most any wait may run is 24h."},
	{Key: "label", Options: []string{"--label"}, Type: "string", Label: "text", Description: "What the agent waits on, in a few words. The platform shows the agent as `waiting on <label>`. A preset gives one of its own."},
}

func args(lists ...[]index.Arg) []index.Arg {
	var all []index.Arg
	for _, list := range lists {
		all = append(all, list...)
	}
	return all
}

// Commands are `wait` and those below it.
var Commands = []handwritten.Command{
	{Run: declareAny, Command: index.Command{
		Command: "wait",
		Summary: "Declares what this holder waits on: a domain event that fits a selection. The platform gives the holder a turn when one arrives, or when the timeout passes. The command returns at once; it never blocks.",
		Notes: []string{
			"Bare, it takes the event's name and its conditions. branch, release-request and work are presets for the usual waits; list shows the holder's waits and cancel ends one.",
			"Declare the wait, then end your turn. You get a new turn that names what fired: the event, or the timeout. Never poll in a background loop (sleep, watch, `qits events`) for something a wait can say.",
			"A timer is --after <duration> or --until <instant> instead of an event: the holder gets a turn when that time comes, and no event wakes it. To look at something again later, declare a timer, never a selection made so that it cannot match. A timer takes --label, and neither --event, --when nor --timeout.",
			"Prefer `wait branch` for your own work: a request id goes stale when it refolds or is superseded.",
			"Each --when is one group of conditions, separated by spaces, that must all hold. An event that fits any group matches; with no --when, every event of the name does. Conditions: path=value equal, path^=value starts with, path? present, !path absent. A path is the payload's fields joined by dots; [] after a field means some element of that array, and the conditions of one group that go through the same name[] must hold on the same element (entities[].entityId=<id> entities[].status=VERIFIED). Quote a value that holds spaces or is empty: label=\"two words\", note=\"\". At most 16 groups of 8 conditions.",
			"Two --when are OR, not AND: --when 'repoName=a' --when 'status=b' fires on either; --when 'repoName=a status=b' needs both.",
			"The holder is --agent or --desk, else QITS_AGENT_ID, else QITS_DESK_PROJECT, which the harness sets. The MCP server sets them from the caller's token. An agent may declare and cancel waits for itself only; a project's desk, for its own project's only.",
			"With none of those, the holder is the project's long-running agent the caller's token belongs to, and every wait it declares is held for one work item: --work, else the item `wait work` names, else the <id> of a `wait branch` on ticket/<id> or epic/<id>.",
			"While a wait is open, the platform shows the holder as waiting on its label, not as blocked. A wait closes when it fires, times out, is cancelled, or breaks: the platform decided it can never fire (BROKEN, with a reason). Declare a new one to wait again.",
			"Waits take qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent. Every agent declares, lists and cancels its own waits only; qits:desk-admin acts on the agents of its own project; qits:admin and qits:system act on any agent.",
		},
		Examples: []string{
			"qits wait branch ticket/qits-123 --until released",
			"qits wait release-request qits-ci-service-rr-12",
			"qits wait work qits-123 --status VERIFIED --timeout 2h",
			"qits wait --event ReleaseRequestStepChanged --when 'stepRunId=108974 state=FAILED' --label 'tests to fail'",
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
			"Used wrongly (no holder and no --work, both --agent and --desk, no --event and no timer, a --when, --timeout, --after or --until that cannot be read or is over a limit, a timer given with a selection or --timeout, an --until in the past), not signed in, or the session ended.",
		},
		Args: args([]index.Arg{
			{Key: "event", Options: []string{"--event"}, Type: "string", Label: "Name", Description: "Required, unless a preset is named or the wait is a timer (--after, --until). The event's name, as the bus carries it: ReleaseRequestStepChanged, EntityTransitioned."},
			{Key: "when", Options: []string{"--when"}, Type: "array", Items: "string", Whole: true, Label: "conditions", Description: "One group of conditions, for example 'stepRunId=<id> state=SUCCEEDED'. Give it again for another group, up to 16: that is OR, not AND, so an event fitting either fires the wait. Conditions that must all hold go in the one quoted --when. Without one, every event of the name fits."},
			{Key: "after", Options: []string{"--after"}, Type: "string", Label: "duration", Description: "A timer: wake the holder after this long, with no event. 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H), as --timeout; the most is 24h, and the platform refuses a longer one. Not with --event, --when, --timeout or --until."},
			{Key: "until", Options: []string{"--until"}, Type: "string", Label: "instant", Description: "A timer: wake the holder at this time, with no event. ISO-8601 with a zone: 2026-11-18T03:05:00Z or 2026-11-18T04:05:00+01:00. It must be in the future and at most 24h away. Not with --event, --when, --timeout or --after."},
		}, declaration, holder),
	}},
	{Run: branch, Command: index.Command{
		Command: "wait branch",
		Summary: "Waits until a branch is joined, released or live, or fails, in one repository or in every repository that knows it. Prefer this to `wait release-request` for your own work: a request id goes stale when the request refolds or is superseded, the branch does not.",
		Notes: []string{
			"The platform composes the wait from the branch, --repository and --until. With --repository the target is the repository's step: joined is JOINED or MOVED, released is RELEASED or LIVE, live is LIVE. Without it the target is everywhere, the least advanced step across the branch's repositories. Every target also fires early on a step FAILED, CONFLICTED or WITHDRAWN, so a broken delivery wakes you. failed waits for a step FAILED or CONFLICTED.",
			"A target already reached answers at once: it says so and exits 0. A branch already FAILED or CONFLICTED is old news: the wait stays open for the next outcome, after your fix is pushed and folded. A wait that can never fire (a withdrawn delivery, say) comes back BROKEN and exits 1.",
			"Give the branch's whole name, as you pushed it: the wait matches it exactly.",
			"For a project's long-running agent the wait is held for the item ticket/<id> or epic/<id> names, unless --work names another.",
		},
		Examples: []string{
			"qits wait branch ticket/qits-123 --until released",
			"qits wait branch ticket/qits-123 --until joined --repository qits-ci-service",
			"qits wait branch ticket/qits-123 --until live --timeout 1d",
			"qits wait branch ticket/qits-123 --until failed --repository qits-ci-service",
		},
		ExitCodes: []string{
			"The wait is declared and printed (OPEN), or the branch already reached the target (MATCHED: nothing to wait for); it says which.",
			"The platform refused (the message names the status), cannot be reached, or the wait came back BROKEN already (the message says why).",
			"Used wrongly (no holder, no branch, an --until that is not joined, released, live or failed), not signed in, or the session ended.",
		},
		Args: args([]index.Arg{
			{Key: "branch", Type: "string", Position: 1, Required: true, Label: "branch", Description: "The branch, by its whole name: ticket/qits-123."},
			{Key: "until", Options: []string{"--until"}, Type: "string", Required: true, Enum: []any{"joined", "released", "live", "failed"}, Label: "joined|released|live|failed", Description: "What to wait for: joined (in a release request), released (tagged), live (deployed, or released for a library) or failed (a red fold or a conflict)."},
			{Key: "repository", Options: []string{"--repository"}, Type: "string", Label: "name", Description: "Only this repository's delivery, by name. Default: every repository that knows the branch, by their least advanced step."},
			{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Description: "Deprecated, ignored: the platform does not scope a branch wait by project. Narrow it with --repository."},
		}, declaration, holder),
	}},
	{Run: releaseRequest, Command: index.Command{
		Command: "wait release-request",
		Summary: "Waits for a release request's outcome: FINALIZED (success: released, and deployed where it deploys), REJECTED, CONFLICTED or FAILED. Nothing else fires it.",
		Notes: []string{
			"A request already REJECTED, CONFLICTED or FAILED when the wait is declared is old news: the wait stays open and fires on its next outcome, after a push folds it again or a rerun. A request already FINALIZED answers at once (MATCHED). A request WITHDRAWN or OBSOLETE can have no outcome, so the wait breaks (BROKEN).",
			"Prefer `wait branch` for your own work: a request id goes stale when it refolds or is superseded.",
			"Give the whole id, as `qits release-request list` shows it, or the whole uuid. The wait matches it exactly, so the start of a uuid is refused, and the id must be in the case the list shows.",
		},
		Examples: []string{"qits wait release-request qits-ci-service-rr-12", "qits wait release-request qits-ci-service-rr-12 --timeout 3h",
			"qits wait release-request 4f2a91c0-1d2e-4c3b-9a8f-0123456789ab"},
		ExitCodes: []string{
			"The wait is declared and printed (OPEN), or the request is already FINALIZED (MATCHED: nothing to wait for); it says which.",
			"The platform refused (the message names the status), cannot be reached, or the wait came back BROKEN already (a request WITHDRAWN or OBSOLETE, or one that does not exist; the message says why).",
			"Used wrongly (no holder, not a whole id or uuid), not signed in, or the session ended.",
		},
		Args: args([]index.Arg{{Key: "id", Type: "string", Position: 1, Required: true, Label: "id", Description: "The release request: its id (qits-ci-service-rr-12) or its whole uuid."}}, declaration, holder),
	}},
	{Run: work, Command: index.Command{
		Command: "wait work",
		Summary: "Waits until a work item reaches a status.",
		Notes: []string{
			"The item is looked up first, so its qualified id (qits-123) works. The same as --event EntityTransitioned --when 'entities[].entityId=<its id> entities[].status=<STATUS>'.",
			"Each --status is checked against the item's own lifecycle before anything is declared: an issue walks OPEN, RESOLVED and OBSOLETE, the other archetypes REPORTED to DONE and DROPPED. A word outside it is refused with the legal ones, so no wait is left that can never fire. Give --status again to wait for whichever comes first, such as an issue's two ends.",
		},
		Examples: []string{"qits wait work qits-123 --status VERIFIED", "qits wait work qits-123 --status DONE --timeout 1d --label 'qits-123 to be done'",
			"qits wait work qits-456 --status RESOLVED --status OBSOLETE"},
		ExitCodes: []string{
			"The wait is declared; it is printed. An item already at that status fires it at once (MATCHED), which is 0 too.",
			"The platform refused (for example an item it does not know, HTTP 404), cannot be reached, or the wait came back BROKEN already (the message says why).",
			"Used wrongly (no holder, no --status, a status the item's archetype does not have, or an archetype with no lifecycle), not signed in, or the session ended.",
		},
		Args: args([]index.Arg{
			{Key: "entity", Type: "string", Position: 1, Required: true, Label: "entity", Description: "The work item: its qualified id (qits-123) or its id."},
			{Key: "status", Options: []string{"--status"}, Type: "array", Items: "string", Required: true, Label: "STATUS", Description: "The status to wait for: a word of the item's lifecycle, such as VERIFIED, DONE or DROPPED for a ticket, RESOLVED or OBSOLETE for an issue. Repeatable: the wait fires on whichever is reached first."},
		}, declaration, holder),
	}},
	{Run: list, Reads: true, Command: index.Command{
		Command: "wait list",
		Summary: "The holder's waits: id, state, event (timer, for a timer), label, when it was declared, when it times out and, for a BROKEN wait, why. WORK appears when some wait is held for a work item: a project's long-running agent's.",
		Notes: []string{
			"With no --agent, --desk, QITS_AGENT_ID or QITS_DESK_PROJECT it lists the project's long-running agent's waits, on every item or only --work's.",
		},
		Examples:  []string{"qits wait list", "qits wait list --state OPEN -o json", "qits wait list --work qits-123"},
		ExitCodes: []string{"Done.", "The platform refused (the message names the status), or cannot be reached.", "Used wrongly (a state qits does not know), not signed in, or the session ended."},
		Args:      args([]index.Arg{{Key: "state", Options: []string{"--state"}, Type: "string", Enum: states, Label: "STATE", Description: "Only the waits in this state. Default: all."}}, holder),
	}},
	{Run: cancel, Command: index.Command{
		Command:   "wait cancel",
		Summary:   "Ends one of the holder's open waits. An agent holder gets no turn for it.",
		Notes:     []string{"With no --agent, --desk, QITS_AGENT_ID or QITS_DESK_PROJECT it ends one of the project's long-running agent's waits."},
		Examples:  []string{"qits wait cancel 7c1e2d3f-0000-4000-8000-000000000001"},
		ExitCodes: []string{"Done.", "The platform refused (for example a wait it does not know, HTTP 404), or cannot be reached.", "Used wrongly (no wait id), not signed in, or the session ended."},
		Args:      args([]index.Arg{{Key: "id", Type: "string", Position: 1, Required: true, Label: "wait id", Description: "The wait's id, as `qits wait list` shows it."}}, holder),
	}},
}
