package projects

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// Commands are those of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "projects agent-sessions",
			Summary: "List the agent sessions a project's desk container ran, as the refinement room shows them: each session, the sub-agents it spawned and the sessions forked from it, with the key it ran under (a work item's id, or front-desk), its message count and when it began.",
			Notes: []string{
				"Sends GET /projects/container/{projectId}/agent-sessions, which qits-projects passes on to the project's desk daemon. The table reads the tree depth first; PARENT is the session a fork or a sub-agent came from.",
				"-o json prints the daemon's answer: sessions[].{sessionId,firstRecordedAt,forkedFromSessionId,messageCount,newestCommandId,sessionKey,subagents[],children[]}, children holding the forks in the same shape.",
				"A message count the daemon has not taken yet prints as a dash: it is filled in when the run ends.",
			},
			Examples: []string{"qits projects agent-sessions --project qits", "qits projects agent-sessions --project qits -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true, Completes: "projects list", Description: "The project (required): its id, slug or name."},
			},
		},
		Reads: true,
		Run:   agentSessions,
	},
}
