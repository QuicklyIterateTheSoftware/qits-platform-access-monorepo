package workspaces

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// Commands are those of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "workspaces list",
			Summary: "The ACTIVE workspace slots of one repository, named by --repository: each with its container and placement. The project's Workspaces page.",
			Notes: []string{
				"GET /workspaces/api/workspaces?repositoryId=. Any credential may read it, qits:agent included.",
			},
			Examples: []string{"qits workspaces list --repository 0d9e8f7a-6b5c-4d3e-8f2a-1b0c9d8e7f6a", "qits workspaces list --project qits --repository qits-ci-service"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Completes: "projects list", Description: "The project: its id, slug or name. Needed only when --repository names the repository rather than giving its uuid."},
				{Key: "repository", Options: []string{"--repository"}, Type: "string", Label: "repository", Required: true, Completes: "repositories list", Description: "The wrapper repository whose slots to list: its uuid (as `qits repositories list -o json` shows it), or, with --project, its id or name."},
			},
		},
		Reads: true,
		Run:   list,
	},
	{
		Command: index.Command{
			Command: "workspaces show",
			Summary: "One workspace slot: its container (and its error), placement and daemon, then the live agents placed in it, as `qits agents list` prints them. The status strip of a slot's page.",
			Notes: []string{
				"GET /workspaces/api/workspaces/{id}, then GET /workspaces/api/workspaces/{id}/agents. With -o json, only the first answer, as it always was; the agents' own JSON is `qits agents list --workspace <n> -o json`. A service too old to list a slot's agents (HTTP 404) leaves them out. Any credential may read it, qits:agent included.",
			},
			Examples: []string{"qits workspaces show 1", "qits workspaces show 1 -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "workspace", Position: 1, Type: "integer", Label: "workspace", Minimum: one, Required: true, Completes: "agents list", Column: "SLOT", Description: "The slot's number."},
			},
		},
		Reads: true,
		Run:   show,
	},
	{
		Command: index.Command{
			Command: "workspaces log",
			Summary: "Follow a technical process's log, such as a container's start, until the process ends: its segments, their lines and how each settled. The log of a slot's page.",
			Notes: []string{
				"Each connection replays what the process logged so far, then streams. With -o json, one frame per line as the service sends it; pings are left out. Stops on SIGINT or SIGTERM too.",
				"GET /workspaces/api/technical-processes/{id}/events (Server-Sent Events). Any credential may read it, qits:agent included.",
				"`qits workspaces start` and `qits workspaces active-process` name the process.",
			},
			Examples: []string{"qits workspaces log 00000000-0000-4000-8000-000000000100"},
			ExitCodes: []string{
				"The process ended, or the command was stopped.",
				"The platform refused (for example a process it does not know, HTTP 404), or the stream dropped.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "process", Position: 1, Type: "string", Label: "process", Required: true, Description: "The technical process's id."},
			},
		},
		Reads:   true,
		Behaves: "streaming",
		NoMCP:   "a stream; it runs until the process ends",
		Run:     log,
	},
	{
		Command: index.Command{
			Command: "workspaces attach",
			Summary: "Attach this terminal to a command's terminal on a slot's daemon: what you type goes to the command, what it prints comes here. The agent's Terminal tab in the landing app.",
			Notes: []string{
				"Command ids come from `qits workspaces agents sign-in open` (the sign-in terminal), which also takes --attach, opening and attaching to it at once. An agent's own harness is `qits agents attach`, which takes the agent rather than a command.",
				"Ctrl-] detaches and leaves the command running; Ctrl-C and every other key go to the command. The window's size goes along and follows the window. The command ending ends this too. A dropped connection attaches again after 0.5, 1, 2, 4 and 4 s, and the screen is cleared before the daemon replays up to 256 KB of what the terminal held.",
				"With stdin not a terminal (a pipe, a script, `qits tui`) it only streams what the command prints: nothing is typed and the size is left alone. It still ends when the command does.",
				"WS /workspaces/container/{slot}/terminal/commands/{commandId}. It goes through qits-workspaces' container proxy to the slot's daemon. A person, qits:system, qits:admin or qits:admin-agent may reach any slot; qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there, because the slot is a shell that can push.",
				"Detaching never ends the command.",
				"Not an MCP tool: it needs a terminal and runs until the command ends.",
			},
			Examples: []string{"qits workspaces attach 00000000-0000-4000-8000-000000000100 --workspace 1", "qits workspaces attach 00000000-0000-4000-8000-000000000100 --workspace 1 > terminal.log"},
			ExitCodes: []string{
				"The command ended, you detached (Ctrl-]), or it was stopped (SIGINT, SIGTERM); only the first ends the command.",
				"The platform refused the socket, or the connection dropped and five attempts to attach again failed.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "command", Position: 1, Type: "string", Label: "command", Required: true, Description: "The command's id."},
				{Key: "workspace", Options: []string{"--workspace"}, Type: "integer", Label: "n", Minimum: one, Required: true, Completes: "agents list", Column: "SLOT", Description: "The slot whose daemon runs the command: its number, as `qits workspaces list` shows it."},
			},
		},
		Behaves: "terminal",
		NoMCP:   "needs a terminal",
		Run:     attachCommand,
	},
	{
		Command: index.Command{
			Command: "workspaces agents sign-in open",
			Summary: "Start a harness's sign-in in the slot's container: Open the sign-in terminal. It is an interactive terminal: --attach attaches this one to it at once, or `qits workspaces attach <command> --workspace <n>` later, with the command id this prints. The agent's Terminal tab in the landing app shows the same terminal.",
			Notes: []string{
				"POST /workspaces/container/{slot}/agents/sign-in with {agentType} for --harness, else {}; the answer's command.id is the terminal's command. It goes through qits-workspaces' container proxy to the slot's daemon. A person, qits:system, qits:admin or qits:admin-agent may reach any slot; qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there, because the slot is a shell that can push.",
				"With --attach, Ctrl-] detaches and leaves the sign-in running. --attach needs a terminal for typing, and the MCP service refuses it; without a terminal it streams, read-only.",
			},
			Examples: []string{"qits workspaces agents sign-in open --workspace 1 --harness CLAUDE --attach", "qits workspaces agents sign-in open --workspace 1 --harness CLAUDE"},
			ExitCodes: []string{
				"Done; with --attach, the sign-in ended or you detached.",
				"The platform refused or cannot be reached; with --attach, the connection could not be kept.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "workspace", Options: []string{"--workspace"}, Type: "integer", Label: "n", Minimum: one, Required: true, Completes: "agents list", Column: "SLOT", Description: "The slot: its number, as `qits workspaces list` shows it."},
				{Key: "harness", Options: []string{"--harness"}, Type: "string", Label: "CLAUDE|KIMI", Enum: []any{"CLAUDE", "KIMI"}, Description: "The harness to sign in. Default: the daemon's."},
				{Key: "attach", Options: []string{"--attach"}, Type: "boolean", Description: "Attach to the sign-in terminal once it is open, until it ends or Ctrl-] detaches."},
			},
		},
		Run: signIn,
	},
}
