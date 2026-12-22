package agents

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

var (
	agent = index.Arg{Key: "agent", Position: 1, Type: "string", Label: "agent", Completes: "agents list",
		Description: "The agent's id, as `qits agents list` shows it. Leave it out with --work."}
	work = index.Arg{Key: "work", Options: []string{"--work"}, Type: "string", Label: "work", Completes: "agents list", Column: "ITEM",
		Description: "Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1)."}
)

// Commands are those of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "agents list",
			Summary: "Agents, newest first: what each works on, its slot, how it runs (RUNNING, STOPPED, ...; QUEUED, PROVISIONING or STARTING until its slot is READY), what it waits on and what it needs a person for. Bare, every agent; --work, one item's; --workspace, one slot's; --state ACTIVE, the live ones; --project, one project's.",
			Notes: []string{
				"WAITING ON is built from each open wait's subject: a release request or work item shows its qualified id and state, a CI run the first 8 characters of its id and state, a comments wait \"comments on <item>\", anything else its label; several are joined with \"; \". With no waits array (an older service), it falls back to waitingOn. ATTENTION is attention.reason, a dash when there is none.",
				"GET /workspaces/api/agents[?workId=&workspaceId=&state=&projectId=]. Any credential may read it, qits:agent included.",
			},
			Examples: []string{"qits agents list --state ACTIVE", "qits agents list --work qits-123", "qits agents list --project qits --state ACTIVE", "qits agents list --workspace 1 -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Completes: "projects list", Description: "Only the agents whose repository is this project's: its id, slug or name. Sent as projectId. Without it, every project's."},
				{Key: "work", Options: []string{"--work"}, Type: "string", Label: "work", Completes: "agents list", Column: "ITEM", Description: "Only this work item's agents: its qualified id (qits-123) or its id."},
				{Key: "workspace", Options: []string{"--workspace"}, Type: "integer", Label: "n", Minimum: one, Completes: "agents list", Column: "SLOT", Description: "Only the agents this slot hosts."},
				{Key: "state", Options: []string{"--state"}, Type: "string", Label: "STATE", Enum: []any{"ACTIVE", "REMOVED"}, Description: "Only the agents in this state: ACTIVE or REMOVED. Default: all. How each runs is the RUN column, not a filter."},
			},
		},
		Reads: true,
		Run:   list,
	},
	{
		Command: index.Command{
			Command: "agents show",
			Summary: "One agent, in any state: what it works on, how it runs and what it waits for to start, its slot, branch and session, what it waits on and what it needs a person for.",
			Notes: []string{
				"GET /workspaces/api/agents/{id}. Any credential may read it, qits:agent included.",
			},
			Examples: []string{"qits agents show 00000000-0000-4000-8000-0000000000a1", "qits agents show --work qits-123 -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (HTTP 404: no such agent), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Reads: true,
		Run:   read("", showAgent),
	},
	{
		Command: index.Command{
			Command: "agents prompt",
			Summary: "Say a turn to one agent: it hears it once its current turn ends (at once if it is idle), as its first turn, or, stopped, it starts again to hear it; an agent whose workspace stopped starts that workspace again to hear it.",
			Notes: []string{
				"POST /workspaces/api/agents/{id}/prompt with {text, compactFirst}. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project), or qits:system. qits:agent alone is refused (HTTP 403) by design.",
				"A blank text is refused before anything goes out; a removed agent is HTTP 409 AGENT_REMOVED.",
			},
			Examples: []string{"qits agents prompt 00000000-0000-4000-8000-0000000000a1 'Check the rounding first.'", "qits agents prompt --work qits-123 'The ticket moved to REVIEW.'", "qits agents prompt --work qits-123 --compact-first 'Start on the second half.'"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				{Key: "text", Position: 2, Type: "string", Label: "text", Description: "The prompt."},
				work,
				{Key: "compact-first", Options: []string{"--compact-first"}, Type: "boolean", Description: "Have the harness compact its context before it hears the prompt."},
			},
		},
		Run: prompt,
	},
	{
		Command: index.Command{
			Command: "agents interrupt",
			Summary: "Interrupt the agent's current turn: ESC into its running harness, as a person at its terminal would press it. How it runs does not change.",
			Notes: []string{
				"POST /workspaces/api/agents/{id}/interrupt, no body. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project), or qits:system. qits:agent alone is refused (HTTP 403) by design.",
				"HTTP 409 AGENT_NOT_RUNNING (no running session) or AGENT_NOT_INTERRUPTIBLE (no harness, not a terminal, not started yet); HTTP 503 AGENT_DAEMON_UNREACHABLE. Nothing was sent.",
			},
			Examples: []string{"qits agents interrupt --work qits-123"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Run: interrupt,
	},
	{
		Command: index.Command{
			Command: "agents stop",
			Summary: "Stop the agent: STOPPED. A placed agent's harness is stopped on its daemon, and its worktree and slot stay; a queued one gives up its place. Nothing places, resumes or drives a stopped agent; a wait that fires for it is heard once it is restarted or prompted.",
			Notes: []string{
				"POST /workspaces/api/agents/{id}/stop, no body. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project), or qits:system. qits:agent alone is refused (HTTP 403) by design.",
				"An agent already STOPPED stays so. A removed agent is HTTP 409 AGENT_REMOVED.",
			},
			Examples: []string{"qits agents stop 00000000-0000-4000-8000-0000000000a1"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Run: verb("stop"),
	},
	{
		Command: index.Command{
			Command: "agents restart",
			Summary: "Restart the agent's harness: a RUNNING agent's is stopped and started again on its session, or its workspace is started again if it stopped; a STOPPED agent goes back to the scheduler as RUNNING (QUEUED without a workspace).",
			Notes: []string{
				"POST /workspaces/api/agents/{id}/restart, no body. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project), or qits:system. qits:agent alone is refused (HTTP 403) by design.",
				"HTTP 409 AGENT_REMOVED, or AGENT_NOT_STARTED for a queued agent; HTTP 503 AGENT_DAEMON_UNREACHABLE when a running agent's daemon does not answer.",
			},
			Examples: []string{"qits agents restart --work qits-123"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Run: verb("restart"),
	},
	{
		Command: index.Command{
			Command: "agents renew-token",
			Summary: "Give the agent a new qits-idp token with the same claims and Git refs, and revoke the old one. A RUNNING agent's harness is restarted on its same session so that it uses the new token; a STOPPED or QUEUED agent is not started, its next start carries it. --force renews it in the middle of a turn.",
			Notes: []string{
				"POST /workspaces/api/agents/{id}/renew-token with {\"force\": false|true}. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project). qits:agent and qits:system are refused (HTTP 403) by design.",
				"The answer is the agent, as restart's, and whether the old token was deleted at qits-idp (oldTokenDeleted). The token itself is never printed. For a standing agent the old token is refused the moment the new one is minted.",
				"HTTP 409 AGENT_BUSY when a turn is running (--force stops it and renews anyway), AGENT_REMOVED, AGENT_NO_TOKEN (the agent holds no token: it gets one on its next start), or AGENT_TOKEN_CHANGED (its token changed while it was renewed: renew it again); HTTP 502 AGENT_TOKEN_UNAVAILABLE when qits-idp did not mint the new token, nothing changed; HTTP 503 AGENT_DAEMON_UNREACHABLE when the daemon of a running agent does not answer the restart: the new token is stored and the old one revoked all the same, and a restart once the daemon answers starts the harness with it; HTTP 404 for an unknown agent.",
			},
			Examples: []string{"qits agents renew-token --work qits-123", "qits agents renew-token 00000000-0000-4000-8000-0000000000a1 --force"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, --work names no active agent or several, or the new token is in place but the old one could not be deleted at qits-idp.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
				{Key: "force", Options: []string{"--force"}, Type: "boolean", Description: "Renew it even in the middle of a turn, which is stopped."},
			},
		},
		Run: renewToken,
	},
	{
		Command: index.Command{
			Command: "agents sessions",
			Summary: "The agent's harness sessions, oldest first, read off the shared harness volume: a removed agent's too. Each with when it started and ended, its messages and its subagents.",
			Notes: []string{
				"GET /workspaces/api/agents/{id}/sessions. Any credential may read it, qits:agent included.",
				"`qits agents transcript <agent> <session>` reads one of them.",
			},
			Examples: []string{"qits agents sessions 00000000-0000-4000-8000-0000000000a1"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (HTTP 404: no such agent), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Reads: true,
		Run:   read("/sessions", showSessions),
	},
	{
		Command: index.Command{
			Command: "agents transcript",
			Summary: "One of the agent's sessions, turn by turn: who said what, the tools it used named. A removed agent's sessions answer too.",
			Notes: []string{
				"GET /workspaces/api/agents/{id}/sessions/{sessionId}/transcript. With -o json, the session's raw JSON lines as the service answers them. Any credential may read it, qits:agent included.",
			},
			Examples: []string{"qits agents transcript 00000000-0000-4000-8000-0000000000a1 00000000-0000-4000-8000-0000000000d1", "qits agents transcript --work qits-123 00000000-0000-4000-8000-0000000000d1 -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (HTTP 404: no such agent, or a session that is not its), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				{Key: "session", Position: 2, Type: "string", Label: "session", Completes: "agents sessions", Description: "The session's id, as `qits agents sessions` shows it."},
				work,
			},
		},
		Reads: true,
		Run:   transcript,
	},
	{
		Command: index.Command{
			Command: "agents chat",
			Summary: "Read the agent's conversation: its harness command's transcript, in order. The agent's Chat tab, without the live socket.",
			Notes: []string{
				"GET /workspaces/agent/{id}/log?channel=TRANSCRIPT: the agent's last command, found by the service. With -o json, the transcript as the daemon answers it. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.",
				"An agent waiting for a slot is HTTP 409: it has no daemon to ask.",
			},
			Examples: []string{"qits agents chat 00000000-0000-4000-8000-0000000000a1", "qits agents chat --work qits-123 -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Reads: true,
		Run:   proxied("/log?channel=TRANSCRIPT", showChat),
	},
	{
		Command: index.Command{
			Command: "agents attach",
			Summary: "Attach this terminal to the agent's harness terminal: what you type goes to the harness, what it prints comes here. The agent's Terminal tab in the landing app.",
			Notes: []string{
				"Ctrl-] detaches and leaves the harness running; Ctrl-C and every other key go to it. The window's size goes along. A dropped connection attaches again after 0.5, 1, 2, 4 and 4 s. With stdin not a terminal it only streams what the harness prints.",
				"WS /workspaces/agent/{id}/terminal: the agent's running command on the daemon of the slot it is placed in now. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.",
				"An agent that is not RUNNING is refused (HTTP 409): it has no terminal.",
				"Not an MCP tool: it needs a terminal and runs until the harness ends.",
			},
			Examples: []string{"qits agents attach 00000000-0000-4000-8000-0000000000a1", "qits agents attach --work qits-123"},
			ExitCodes: []string{
				"The harness ended, you detached (Ctrl-]), or it was stopped (SIGINT, SIGTERM); only the first ends the harness.",
				"The platform refused the socket, the connection dropped and five attempts to attach again failed, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Behaves: "terminal",
		NoMCP:   "needs a terminal",
		Run:     attachAgent,
	},
	{
		Command: index.Command{
			Command: "agents files list",
			Summary: "The agent's worktree: without --path the whole tree, every gitignored directory a stub with its entry count; with --path that directory, one level deep.",
			Notes: []string{
				"GET /workspaces/agent/{id}/files[?path=]. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.",
			},
			Examples: []string{"qits agents files list 00000000-0000-4000-8000-0000000000a1", "qits agents files list --work qits-123 --path node_modules"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
				{Key: "path", Options: []string{"--path"}, Type: "string", Label: "dir", Description: "A directory of the worktree, relative to its root. Default: the whole tree."},
			},
		},
		Reads: true,
		Run:   listFiles,
	},
	{
		Command: index.Command{
			Command: "agents files read",
			Summary: "One file of the agent's worktree, its text. A binary file, or one over the daemon's 2 MB cap, is not shown.",
			Notes: []string{
				"GET /workspaces/agent/{id}/files/content?path=. In the table form each line is made safe for a terminal (a tab becomes a space); -o json keeps the text exact. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.",
			},
			Examples: []string{"qits agents files read 00000000-0000-4000-8000-0000000000a1 src/main/java/app/Login.java", "qits agents files read --work qits-123 README.md"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (HTTP 404: the path names nothing), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				{Key: "path", Position: 2, Type: "string", Label: "path", Description: "The file, relative to the worktree's root."},
				work,
			},
		},
		Reads: true,
		Run:   readFile,
	},
	{
		Command: index.Command{
			Command: "agents files detect",
			Summary: "The frameworks the agent's worktree holds (each with its member paths) and which tests reach each source file: the Files tab's footer and its test links.",
			Notes: []string{
				"GET /workspaces/agent/{id}/detection. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.",
			},
			Examples: []string{"qits agents files detect 00000000-0000-4000-8000-0000000000a1"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Reads: true,
		Run:   proxied("/detection", showDetection),
	},
	{
		Command: index.Command{
			Command: "agents discard",
			Summary: "Remove an agent: its worktrees, credential and draft go. --force removes it anyway.",
			Notes: []string{
				"POST /workspaces/api/agents/{id}/discard with {\"force\": false|true}. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.",
				"Without --force the service refuses (HTTP 409) an agent whose worktrees hold work that never reached the git host (AGENT_HAS_LEFTOVER_WORK), whose daemon does not answer (AGENT_DAEMON_UNREACHABLE) or that is still busy (AGENT_BUSY). --force removes it anyway and throws the leftover work away.",
			},
			Examples: []string{"qits agents discard 00000000-0000-4000-8000-0000000000a1", "qits agents discard --work qits-123 --force"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
				{Key: "force", Options: []string{"--force"}, Type: "boolean", Description: "Remove it despite leftover work or a daemon that does not answer."},
			},
		},
		Run: discard,
	},
	{
		Command: index.Command{
			Command: "agents draft show",
			Summary: "The agent's saved prompt draft: its text and when it was written. An agent with none says so.",
			Notes: []string{
				"GET /workspaces/api/agents/{id}/prompt-draft (HTTP 404: nothing was composed). Any credential may read it, qits:agent included.",
			},
			Examples: []string{"qits agents draft show 00000000-0000-4000-8000-0000000000a1"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Reads: true,
		Run:   showDraft,
	},
	{
		Command: index.Command{
			Command: "agents draft save",
			Summary: "Save the agent's prompt draft, as typing in its prompt box does. The draft holds the text and no picked file ranges.",
			Notes: []string{
				"PUT /workspaces/api/agents/{id}/prompt-draft with {content: '{\"text\":<text>,\"picked\":[]}', serializedPrompt: <text, trimmed>}. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.",
			},
			Examples: []string{"qits agents draft save 00000000-0000-4000-8000-0000000000a1 'Check the rounding.'", "qits agents draft save --work qits-123 'Check the rounding.'"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				{Key: "text", Position: 2, Type: "string", Label: "text", Description: "The draft's text."},
				work,
			},
		},
		Run: saveDraft,
	},
	{
		Command: index.Command{
			Command: "agents draft discard",
			Summary: "Delete the agent's saved prompt draft: Discard on a restored draft.",
			Notes: []string{
				"DELETE /workspaces/api/agents/{id}/prompt-draft. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.",
			},
			Examples: []string{"qits agents draft discard 00000000-0000-4000-8000-0000000000a1"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				agent,
				work,
			},
		},
		Run: discardDraft,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"agents": {Summary: "The platform's agents: list them, show one, prompt, interrupt, stop or restart it, renew its token, read its sessions, its chat and its worktree, attach to its terminal, keep its prompt draft, and discard it. Each on qits-workspaces' agent doors.", Notes: []string{
		"An agent is named by its id (`qits agents list` shows it), or by --work <qits-123>: the one active agent working on that item; none, or several, is refused (exit 1).",
		"`qits agents claude ...` is what Claude Code runs on this machine; a person does not run those.",
		"The reads are open to every credential, qits:agent included. prompt, interrupt, stop and restart need qits:admin, qits:admin-agent, qits:desk-admin, qits:desk (within its own project) or qits:system; renew-token the same without qits:system; discard and draft save|discard need qits:admin, qits:admin-agent or qits:desk-admin. A refused credential is HTTP 403 by design.",
		"chat, attach and files go through the agent proxy to the daemon of the slot the agent is placed in now, so none of them takes the slot. qits:agent reaches only its own agent there.",
	}},
	"agents files": {Summary: "The agent's worktree, as its Files tab shows it: the tree, one file, and the frameworks and test links the tab draws."},
	"agents draft": {Summary: "An agent's saved prompt draft: what the prompt box on its Chat tab holds, kept on the service so it survives a reload and another device."},
}
