package projects

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// Commands are those of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "projects delivery",
			Summary: "A project's delivery desk: whether its front desk holds the delivery rights, whether it may move a REFINED item to READY_FOR_DEV itself, and the approvals it may give. The desk runs only when a person prompts it.",
			Notes: []string{
				"The project's wrapper declares it in .config/qits/project.yml under front_desk.delivery. A setting it does not declare prints as the default, marked (default).",
				"-o json prints the project's delivery object as the service sent it, null when it sent none.",
			},
			Examples: []string{"qits projects delivery --project qits", "qits projects delivery --project qits -o json"},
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
		Run:   delivery,
	},
	{
		Command: index.Command{
			Command: "projects desk prompt",
			Summary: "Type a turn into the project's front desk session. The words after the options are joined with spaces into the turn's text.",
			Notes: []string{
				"Sends POST /projects/api/projects/{projectId}/front-desk/prompt. When the session is idle the turn is typed at once (delivered). While it is busy or waiting on a permission prompt, the turn waits in the desk's queue and is typed in order once the session is idle (queued, with its position). Either way it prints the command id; `qits projects desk answer` shows what the desk answered.",
				"Takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403).",
				"The turn goes to the session the front desk keeps. While the turn runs the session is busy, and a later turn waits in the queue until it is idle again.",
				"A delivery pass runs only when prompted, as in the last example; nothing starts one on a schedule (qits-1597).",
				"-o json prints the service's answer: commandId, state, delivered, queued, position.",
			},
			Examples: []string{"qits projects desk prompt --project qits What is in flight right now?", "qits projects desk prompt --project qits -o json Summarise the open release requests", "qits projects desk prompt --project qits Run one pass of the delivery loop."},
			ExitCodes: []string{
				"The desk took the turn: delivered, or queued.",
				"The platform refused (for example your roles, HTTP 403, a project it does not know, HTTP 404, a front desk that is not running, HTTP 409, a full queue, HTTP 429, or no projects daemon to reach the desk, HTTP 503), or cannot be reached.",
				"Used wrongly (for example no --project, one the platform does not know, or no text), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "text", Position: 1, Type: "string", Label: "text", Required: true, Words: true, Description: "The turn's text (required). The words are joined with spaces."},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true, Completes: "projects list", Description: "The project (required): its id, slug or name."},
			},
		},
		Run: prompt,
	},
	{
		Command: index.Command{
			Command: "projects desk answer",
			Summary: "Show the last answer of the project's front desk session: its text, when it was given, the command and session it came from, and the session's state.",
			Notes: []string{
				"Reads GET /projects/api/projects/{projectId}/front-desk/last-answer. A desk that has not answered yet says so and exits with 0.",
				"Takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403), although it changes nothing.",
				"The last answer is the session's, whatever turn it answered: a prompt of yours or somebody else's.",
				"-o json prints the service's answer: commandId, sessionId, state, text, at.",
			},
			Examples: []string{"qits projects desk answer --project qits", "qits projects desk answer --project qits -o json"},
			ExitCodes: []string{
				"Done, also when the desk has not answered yet.",
				"The platform refused (for example your roles, HTTP 403, a project it does not know, HTTP 404, or no projects daemon to reach the desk, HTTP 503), or cannot be reached.",
				"Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true, Completes: "projects list", Description: "The project (required): its id, slug or name."},
			},
		},
		Reads: true,
		Run:   lastAnswer,
	},
	{
		Command: index.Command{
			Command: "projects desk triggers",
			Summary: "The messages the project's desk triggers sent its front desk: one row per window, newest first by when it opened.",
			Notes: []string{
				"Reads GET /projects/api/projects/{projectId}/desk-triggers. A window is OPEN (still collecting), OWED (closed, not yet delivered), SENT (typed into the desk, its turn not yet in the desk's transcript), QUEUED (behind a running turn), DELIVERED (the transcript shows its turn, at CONFIRMED), UNDELIVERED (typed and given a lone Enter, never taken: ISSUE names the issue filed for it), FAILED (never to be delivered) or REDUNDANT (nothing left to say).",
				"Open to qits:agent as well as a person or admin agent: it reads but does not write.",
				"--limit is 1 to 100; the service defaults to 20 when it is not given.",
				"The table shows one row per message: when it opened, its state, how many lines it collected, their sources, how many deliveries were tried, when the desk's daemon accepted it, when the desk's transcript confirmed its turn and the issue an undelivered one raised. -o json prints the service's answer in full, each message's events included.",
			},
			Examples: []string{"qits projects desk triggers --project qits", "qits projects desk triggers --project qits --limit 50", "qits projects desk triggers --project qits -o json"},
			ExitCodes: []string{
				"Done, also when there are no messages.",
				"The platform refused (for example a --limit outside 1..100, HTTP 400, or a project it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true, Completes: "projects list", Description: "The project (required): its id, slug or name."},
				{Key: "limit", Options: []string{"--limit"}, Type: "integer", Label: "n", Description: "At most this many messages, the newest. 1 to 100. Default: 20."},
			},
		},
		Reads: true,
		Run:   triggers,
	},
	{
		Command: index.Command{
			Command: "projects agents list",
			Summary: "List the project's named agents: their surface, state, session and terminal command id.",
			Notes: []string{
				"Sends GET /projects/api/projects/{projectId}/agents. state is one of STOPPED, STARTING, IDLE, BUSY or FAILED; the desk is listed first.",
				"-o json prints the service's answer: agents[].{name,surface,state,sessionId,commandId}.",
			},
			Examples: []string{"qits projects agents list --project qits", "qits projects agents list --project qits -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true, Completes: "projects list", Description: "The project (required): its id, slug or name."},
			},
		},
		Reads: true,
		Run:   agents,
	},
	{
		Command: index.Command{
			Command: "projects agents prompt",
			Summary: "Type a turn into a named agent's kept session. The words after the options are joined with spaces into the turn's text.",
			Notes: []string{
				"Sends POST /projects/api/projects/{projectId}/agents/{name}/prompt. When the agent's session is idle the turn is typed at once (delivered). While it is busy, the turn waits in the agent's own queue and is typed once it is idle (queued, with its position). When the desk container is stopped, prompting it starts the container; the turn then waits and is delivered once the agent's session first comes up. Either way it prints the command id; `qits projects agents answer` shows what the agent answered.",
				"A named agent is a kept Claude session in the project's desk container (qits-2154): `desk` is the front desk, `ui-builder` the UI builder's agent.",
				"Takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403).",
				"The turn goes to the named agent's own session, beside the desk's; prompting it never disturbs the front desk's session or queue.",
				"-o json prints the service's answer: commandId, state, delivered, queued, position.",
			},
			Examples: []string{"qits projects agents prompt --project qits --name ui-builder Pitch a calmer header.", "qits projects agents prompt --project qits --name ui-builder -o json Mock the empty state."},
			ExitCodes: []string{
				"The agent took the turn: delivered, queued, or the desk container is starting and the turn waits.",
				"The platform refused (for example your roles, HTTP 403, a project it does not know, or an agent the project does not name, HTTP 404, a prompt already waiting or the agent not running, HTTP 409, a full inbox, HTTP 429, or no projects daemon to reach the desk container, HTTP 503), or cannot be reached.",
				"Used wrongly (for example no --project, one the platform does not know, no --name, or no text), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "text", Position: 1, Type: "string", Label: "text", Required: true, Words: true, Description: "The turn's text (required). The words are joined with spaces."},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true, Completes: "projects list", Description: "The project (required): its id, slug or name."},
				{Key: "name", Options: []string{"--name"}, Type: "string", Label: "name", Required: true, Completes: "projects agents list", Description: "The named agent (required): desk, ui-builder, or another the project declares."},
			},
		},
		Run: prompt,
	},
	{
		Command: index.Command{
			Command: "projects agents answer",
			Summary: "Show a named agent's last answer: its text, when it was given, the command and session it came from, and the session's state.",
			Notes: []string{
				"Sends GET /projects/api/projects/{projectId}/agents/{name}/last-answer. An agent that has not answered yet says so and exits with 0.",
				"Takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403), although it changes nothing.",
				"The last answer is that agent's own session's, whatever turn it answered: a prompt of yours or somebody else's.",
				"-o json prints the service's answer: commandId, sessionId, state, text, at.",
			},
			Examples: []string{"qits projects agents answer --project qits --name ui-builder", "qits projects agents answer --project qits --name ui-builder -o json"},
			ExitCodes: []string{
				"Done, also when the agent has not answered yet.",
				"The platform refused (for example your roles, HTTP 403, a project it does not know, or an agent the project does not name, HTTP 404, or no projects daemon to reach the desk container, HTTP 503), or cannot be reached.",
				"Used wrongly (for example no --project, one the platform does not know, or no --name), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true, Completes: "projects list", Description: "The project (required): its id, slug or name."},
				{Key: "name", Options: []string{"--name"}, Type: "string", Label: "name", Required: true, Completes: "projects agents list", Description: "The named agent (required): desk, ui-builder, or another the project declares."},
			},
		},
		Reads: true,
		Run:   lastAnswer,
	},
	{
		Command: index.Command{
			Command: "projects refinements",
			Summary: "List a project's open refinement rooms, as the Refinement page does: id, item, label, the room's status and its desk session's status.",
			Notes: []string{
				"Sends GET /projects/api/projects/{id}/refinements. `qits work --entity <item> refinement` acts on one room.",
			},
			Examples: []string{"qits projects refinements --project qits", "qits projects refinements --project qits -o json"},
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
		Run:   refinements,
	},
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
	{
		Command: index.Command{
			Command: "projects reconcile",
			Summary: "Reconcile a project's own configuration: read its wrapper's .config/qits/project.yml again and store any value that moved, and assert its dns record again through the registrar. Prints the dns outcome and its detail.",
			Notes: []string{
				"Sends POST /projects/api/projects/{id}/reconcile. Reading project.yml is best effort and is not in the answer. A failed dns assertion is still exit 0: the outcome says FAILED and why.",
				"The repository rows are not touched here: `qits repositories reconcile` brings them in line with the wrapper, and asks the githost.",
				"-o json prints the service's answer: {domain, domainDetail}, domain one of REGISTERED, NOT_CONFIGURED (the project stores no dns record) or FAILED.",
				"A plain agent may not run it: the service answers 403.",
			},
			Examples: []string{"qits projects reconcile --project qits", "qits projects reconcile --project qits -o json"},
			ExitCodes: []string{
				"The reconcile ran; the DOMAIN column says how the dns half went.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true, Completes: "projects list", Description: "The project (required): its id, slug or name."},
			},
		},
		Run: reconcile,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"projects desk": {Summary: "A project's front desk: prompt types a turn into its kept front desk session, answer shows that session's last answer, triggers shows the messages its desk triggers sent it.", Notes: []string{
		"The session is the one the project's front desk keeps running in its agent container. It runs only when a person prompts it; nothing prompts it on a schedule. It is not a session a person started from the desk panel.",
		"prompt and answer take qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403). triggers is a plain read, open to qits:agent too.",
	}},
	"projects agents": {Summary: "A project's named agents: list shows them, prompt types a turn into one's kept session, answer shows that session's last answer.", Notes: []string{
		"A named agent is a kept Claude session in the project's desk container (qits-2154): `desk` is the front desk, `ui-builder` the UI builder's agent. Each runs only when prompted and stops when idle; prompting one starts the desk container when it is stopped.",
		"Every subcommand takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403), list and answer included, although neither writes.",
	}},
}
