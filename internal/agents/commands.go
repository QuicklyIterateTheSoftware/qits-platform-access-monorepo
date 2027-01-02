package agents

import (
	"encoding/json"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

var (
	agent = index.Arg{Key: "agent", Position: 1, Type: "string", Label: "agent", Completes: "agents list --state ACTIVE",
		Description: "The agent's id, as `qits agents list` shows it. Leave it out with --work."}
	anyAgent = index.Arg{Key: "agent", Position: 1, Type: "string", Label: "agent", Completes: "agents list",
		Description: "The agent's id, as `qits agents list` shows it. Leave it out with --work."}
	runningAgent = index.Arg{Key: "agent", Position: 1, Type: "string", Label: "agent", Completes: "agents list --state ACTIVE", Where: "RUN STATE=RUNNING",
		Description: "The agent's id, as `qits agents list` shows it. Leave it out with --work."}
	imageAgentArg = index.Arg{Key: "agent", Position: 1, Options: []string{"--agent"}, Type: "string", Label: "agent", Completes: "agents list --state ACTIVE",
		Description: "The agent's id, as `qits agents list` shows it. Leave it out with --work, or to default to QITS_AGENT_ID (or the caller's token agent claim on the MCP server)."}
	work = index.Arg{Key: "work", Options: []string{"--work"}, Type: "string", Label: "work", Completes: "agents list --state ACTIVE", Column: "ENTITY ID",
		Description: "Instead of <agent>: a work item, by its qualified id (qits-123) or its id. It means the one active agent that was dispatched on it, else the one it is assigned to. With none it is refused (exit 1)."}
	runningWork = index.Arg{Key: "work", Options: []string{"--work"}, Type: "string", Label: "work", Completes: "agents list --state ACTIVE", Column: "ENTITY ID", Where: "RUN STATE=RUNNING",
		Description: "Instead of <agent>: a work item, by its qualified id (qits-123) or its id. It means the one active agent that was dispatched on it, else the one it is assigned to. With none it is refused (exit 1)."}
)

// Groups are the texts of command groups owned by this package.
var Groups = map[string]index.Group{
	"agents images": {Summary: "Submitted element captures and versioned design pitches stored for an agent: list captures and submit new pitch revisions for F7 preview."},
}

// Commands are those of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "agents transcript",
			Summary: "The newest part of one of the agent's sessions, turn by turn: who said what, the tools it used named. A removed agent's sessions answer too.",
			Notes: []string{
				"A long session has gigabytes, so one call reads a part: the newest 200 lines, or fewer when they take more than 256 KiB. When there are older ones, stderr names the --before that reads the part before this one. It stays valid while the session grows, and each line comes once.",
				"The session's own transcript has no lines of its subagents: read those with --subagent. `qits agents sessions` lists them.",
				"A line that does not fit in --bytes on its own, such as one with a large image, is only named with its length.",
				"GET /workspaces/api/agents/{id}/sessions/{sessionId}/transcript; {id} is the agent or the work item. With -o json, the raw JSON lines as the service answers them, with `older`, the --before of the part before (null at the start), and `size`, the bytes of the whole transcript. qits:admin, qits:admin-agent, qits:system and the platform's delivery desk read any agent's; qits:agent and every other desk only those of their own project (else HTTP 403).",
			},
			Examples: []string{"qits agents transcript 00000000-0000-4000-8000-0000000000a1 00000000-0000-4000-8000-0000000000d1", "qits agents transcript --work qits-123 00000000-0000-4000-8000-0000000000d1 -o json", "qits agents transcript --work qits-123 00000000-0000-4000-8000-0000000000d1 --limit 1000 --before 48213377"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (HTTP 404: no such agent, or a session or a subagent that is not its; HTTP 400: a --limit, --bytes or --before that it does not take; HTTP 403: an agent of another project), cannot be reached, or --work names an item with no active agent.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				anyAgent,
				{Key: "session", Position: 2, Type: "string", Label: "session", Completes: "agents sessions", Description: "The session's id, as `qits agents sessions` shows it."},
				work,
				{Key: "limit", Options: []string{"--limit"}, Type: "integer", Label: "n", Default: json.Number("200"), Description: "How many lines at most, 1 to 2000."},
				{Key: "bytes", Options: []string{"--bytes"}, Type: "integer", Label: "n", Description: "How many bytes of lines at most, 16384 to 3145728. Default: 262144."},
				{Key: "before", Options: []string{"--before"}, Type: "string", Label: "older", Description: "Read the part before another one: what that one gave as `older`. Default: the newest part."},
				{Key: "subagent", Options: []string{"--subagent"}, Type: "string", Label: "subagent", Description: "Read the transcript of this subagent of the session instead, by its id."},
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
				"The platform refused (the message names the status), cannot be reached, or --work names an item with no active agent.",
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
			Summary: "Attach this terminal to the agent's harness in the wrapped qits TUI (header bar, F3 agent and transition switcher, F7 image/pitch preview, voice/audio bridge, and clipboard paste), or stream raw with --raw or non-TTY I/O.",
			Notes: []string{
				"On an interactive terminal (stdin and stdout both terminals, at least 60x15) without --raw, opens the full wrapped harness TUI focused on the resolved agent with no local Docker required: F1 work items, F2 release requests, F3 agent switcher and backend-driven transitions, F4 workspace switcher, F5 waits, F6 compose box, F7 submitted images and pitches, F8 Voice Live and on-demand local audio bridge, Ctrl-V/Alt-V clipboard image paste, and F12 workspace and notification-block controls.",
				"Ctrl-] (or F3/F4 then q, SIGINT, SIGTERM, SIGHUP) detaches and leaves the harness running; terminal state is restored. Ctrl-C and other harness keys go to the harness (with end-key confirmation on platform agents in the wrapped TUI).",
				"With --raw, or when stdin or stdout is not an interactive terminal, falls back to the bare raw WebSocket terminal stream (`WS /workspaces/agent/{id}/terminal`); with stdin not a terminal it only streams what the harness prints. A dropped raw connection attaches again after 0.5, 1, 2, 4 and 4 s.",
				"Resolves <agent> or --work <item> via GET /workspaces/api/agents/{id} and connects through qits-workspaces' agent proxy (`WS /workspaces/agent/{id}/terminal`, plus `/audio` and `/images` in the wrapped TUI). qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.",
				"An agent that is not RUNNING or has no workspace slot yet is refused (exit 1): it has no terminal.",
				"What you type with --raw does not call off the removal of an ad-hoc agent that resolves its work first; typing in the wrapped TUI or `qits agents prompt` does.",
				"Not an MCP tool: it needs a terminal and runs until the harness ends.",
			},
			Examples: []string{
				"qits agents attach 00000000-0000-4000-8000-0000000000a1",
				"qits agents attach --work qits-123",
				"qits agents attach --raw 00000000-0000-4000-8000-0000000000a1",
			},
			ExitCodes: []string{
				"The harness ended, you detached (Ctrl-] or F3/F4 then q), or it was stopped (SIGINT, SIGTERM, SIGHUP); only the first ends the harness.",
				"The agent is not running or has no workspace slot, the platform refused the request or socket, a raw connection dropped and five attempts to attach again failed, or --work names an item with no active agent.",
				"Used wrongly, not signed in, the session ended (run `qits login`), or the terminal is smaller than 60x15 without --raw.",
			},
			Args: []index.Arg{
				runningAgent,
				runningWork,
				{Key: "raw", Options: []string{"--raw"}, Type: "boolean", Description: "Open a bare raw WebSocket terminal stream instead of the wrapped harness TUI."},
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
				"The platform refused (the message names the status), cannot be reached, or --work names an item with no active agent.",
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
			Command: "agents images list",
			Summary: "List submitted element captures and their versioned pitches stored for an agent, newest first.",
			Notes: []string{
				"GET /workspaces/agent/{id}/images. Without <agent>, --agent or --work, defaults to QITS_AGENT_ID in an agent container (or the caller's token agent claim on the MCP server).",
				"qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read platform agents. Ad-hoc agents answer only their leader, qits:system and themselves.",
			},
			Examples: []string{
				"qits agents images list",
				"qits agents images list 00000000-0000-4000-8000-0000000000a1",
				"qits agents images list --work qits-123 -o json",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), cannot be reached, or --work names an item with no active agent.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				imageAgentArg,
				work,
			},
		},
		Reads: true,
		Run:   listImages,
	},
	{
		Command: index.Command{
			Command: "agents images pitch",
			Summary: "Submit a versioned design pitch (scriptless HTML and/or PNG) for one of an agent's submitted element captures, shown below the original in F7.",
			Notes: []string{
				"POST /workspaces/agent/{id}/images/{imageId}/pitches. Without <agent>, --agent or --work, defaults to QITS_AGENT_ID in an agent container (or the caller's token agent claim on the MCP server).",
				"--image accepts either the capture filename (<uuidv7>.png or <uuidv7>.jpg) or its full container path (/var/tmp/qits-agent-images/<agent>/<uuidv7>.png).",
				"Give scriptless HTML (--html <file>, --html-stdin, or --html-content <html...>) and/or a PNG (--png <file> or --image-base64 <base64>). On the MCP server, pass inline --html-content or --image-base64 (local files and stdin are refused).",
				"When HTML is submitted without a PNG, the workspace daemon validates that it is scriptless and rasterizes it to PNG in headless Chromium with zero script execution and zero network access.",
			},
			Examples: []string{
				`qits agents images pitch --image 019c0000-0000-7000-8000-000000000001.png --html /tmp/pitch.html --note "Tighter padding"`,
				`qits agents images pitch --image /var/tmp/qits-agent-images/00000000-0000-4000-8000-0000000000a1/019c0000-0000-7000-8000-000000000001.png --html-stdin --note "Dark header" < /tmp/pitch.html`,
				`qits agents images pitch --agent 00000000-0000-4000-8000-0000000000a1 --image 019c0000-0000-7000-8000-000000000001.png --html-content "<div>Updated</div>" --width 640 --height 320 -o json`,
			},
			ExitCodes: []string{
				"Pitch stored (HTTP 201).",
				"The platform refused (HTTP 400: invalid/scripted HTML or PNG; HTTP 403: not your agent; HTTP 404: image not found; HTTP 409: pitch cap reached or agent waiting for workspace), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				imageAgentArg,
				work,
				{Key: "image", Options: []string{"--image"}, Type: "string", Label: "image", Required: true, Description: "Capture image id (<uuidv7>.png or <uuidv7>.jpg) or its full container path."},
				{Key: "html", Options: []string{"--html"}, Type: "string", Label: "file", Path: true, Description: "Path to a local scriptless HTML file to pitch (at most 4 MiB; CLI only — use --html-content on MCP)."},
				{Key: "html-content", Options: []string{"--html-content"}, Type: "string", Label: "html", Description: "Inline scriptless HTML document or fragment to pitch (at most 4 MiB; works on CLI and MCP)."},
				{Key: "html-stdin", Options: []string{"--html-stdin"}, Type: "boolean", Description: "Read scriptless HTML from standard input (at most 4 MiB; CLI only — use --html-content on MCP)."},
				{Key: "png", Options: []string{"--png"}, Type: "string", Label: "file", Path: true, Description: "Path to a local PNG image file to pitch (at most 20 MiB; CLI only — use --image-base64 on MCP)."},
				{Key: "image-base64", Options: []string{"--image-base64"}, Type: "string", Label: "base64", Description: "Inline base64-encoded PNG image to pitch (at most 20 MiB decoded; works on CLI and MCP)."},
				{Key: "note", Options: []string{"--note"}, Type: "string", Label: "text", Description: "Optional short pitch note shown in F7 (at most 500 characters)."},
				{Key: "width", Options: []string{"--width"}, Type: "integer", Label: "px", Description: "Optional rasterization viewport width in CSS pixels (16 to 2048)."},
				{Key: "height", Options: []string{"--height"}, Type: "integer", Label: "px", Description: "Optional rasterization viewport height in CSS pixels (16 to 2048)."},
				{Key: "backdrop", Options: []string{"--backdrop"}, Type: "string", Label: "color", Description: "Optional CSS backdrop color override for rasterization."},
				{Key: "color-scheme", Options: []string{"--color-scheme"}, Type: "string", Label: "scheme", Enum: []any{"light", "dark"}, Description: "Optional color scheme override (light or dark)."},
			},
		},
		Run: pitchImage,
	},
}
