// Package adhoc is `qits agents adhoc`: Claude Code as an agent of the platform
// that a person leads, below a heading with its work items and release
// requests.
//
// The agent runs in a workspace: a container on this machine, for which
// qits-workspaces gives a lease (lease.go, workspace.go) and in which the
// workspace's daemon runs the harness (remote.go). qits-workspaces also knows
// the agent and tells it the news (service.go).
package adhoc

import (
	"context"
	"os"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

var (
	keysNote  = "F1 shows the work items assigned to the agent, F2 its release requests, and below them the branches it pushed that are in no open one, as -behind +ahead of main; F5 what it waits for, such as a release: how that stands, since when, and how long it waits at most. F3 and F4 are below. While a list is open it has the keys: arrows choose, Enter opens the entry in the browser, as a click on its id does, Space puts the id into the prompt, and the same key or Esc closes the list. F3 shows the agents of the workspace: 1 to 9 and 0 show an agent, start a stopped one, or start a new one at the next free number, and an admin agent (see --admin of `qits agents adhoc new`) at the one after it. The right arrow on an agent opens its actions submenu (Transition to another target, Cancel transition while in handover, or Delete); harness targets also show active 5-hour and weekly quota usage where reported. Delete (or the Delete submenu) opens a confirmation submenu to remove, only stop, or resolve unpushed work before removal (or call off an ongoing removal). The others go on working. F4 shows the workspaces, on this machine and on others: the same keys go to one. Ctrl-V, or Alt-V where the terminal keeps Ctrl-V for itself, pastes an image from the clipboard of this machine, wherever the agent runs. F12 shows the workspace of the agent: its version, the current one, and an update submenu when a newer workspace or qits is available (offering both `Update workspace and qits` as default and `Update qits only`). When updating qits, qits starts again in this terminal; with a current workspace or `Update qits only`, the agents go on. Updating the workspace does not wait for the agents to be idle: a step in work is lost, files and conversations stay, and the agents go on. `Block notifications` under F12 holds the platform's messages, also while you send prompts, until you choose `Unblock notifications` there; those that waited come then. F6 opens a box below the agent to write in, and closes it; what is in it stays. Enter types the message into the agent's prompt and sends it at once, also while the agent works. Shift-Enter or Alt-Enter breaks the line, and an image can be pasted. The agent's own prompt stays empty meanwhile, so the platform's messages get in. Commands with / or ! go into the agent's own prompt. F7 opens a popup to preview the agent's submitted screenshots and any pitched revisions below the original (or opens the browser preview in web terminals), and highlights green when a new pitch arrives: left and right arrows cycle newer and older captures, up and down arrows (or [ and ]) step pitch versions, r refreshes, o opens the original in a local viewer, p opens the active pitch PNG, and F7 or Esc closes it. F8 starts or stops pinned Voice Live on Antigravity (AGY) agents: the voice session stays active uninterrupted across F3 agent and F4 workspace switches, and F7 follows the pinned discussion agent while active; press or click F8 from anywhere to stop it. The heading says `notifications blocked` when you blocked the platform's messages, or when they would wait: something was typed and not sent, or a key such as Esc or an arrow may have changed the prompt. Sending a prompt ends the latter, and so does `Unblock notifications` under F12, for a prompt that is empty. Local workstation audio is bridged automatically on demand for Antigravity (`/voice live`, `/voice dictate`) and Claude Code (`/voice`), natively via workstation audio or `ANTIGRAVITY_MIC` when set. While no list, popup, or box is open, Shift+F1 through Shift+F12 send unmodified F1 through F12 to the harness, and every other key goes to Claude."
	leaveNote = "F4 and then q closes qits, and so does closing the terminal: every agent keeps running. Quitting Claude (/exit, or Ctrl-C twice) stops the agent that is shown; qits closes when no other one runs in the workspace. The container stops with its last agent. Its files and Claude's sessions stay on this machine. A stop or a removal that is not over yet goes on: qits says what it waits for, and Ctrl-C ends the wait. What failed, or is not known to be done, is said last."
	placeNote = "The agent runs in an ad-hoc workspace: a container of this machine's Docker with a checkout of the project. A new one links its repositories from the git mirror that the platform's runner keeps on this machine, and does not start without a mirror. Several agents can share one, each with its own worktree. It uses the Claude login of this machine and cannot renew it: Claude here does that, or qits lets it do so."
	newsNote  = "The platform tells the agent of failed builds, conflicts and releases of its branches, and of comments on its items."
	endsCodes = []string{"The agent ended, or you closed qits.", "The platform, Docker or Claude Code failed, the agent runs in another terminal, or this machine still has something of a workspace that you removed.", "Used wrongly, not signed in, or there is no interactive terminal."}

	memoryArg = index.Arg{Key: "memory", Options: []string{"--memory"}, Type: "string", Label: "size", Offers: []string{"4g", "8g", "12g"}, Description: "The memory limit of the workspace's container, such as 8g. Default: the platform's. The workspace keeps it."}
	dockerArg = index.Arg{Key: "docker", Options: []string{"--docker"}, Type: "boolean", Description: "Let the agents of the workspace use this machine's Docker, to run containers. That is as good as root on this machine. The workspace keeps it."}
	kvmArg    = index.Arg{Key: "kvm", Options: []string{"--kvm"}, Type: "boolean", Description: "Give the workspace /dev/kvm, for example for an Android emulator. The workspace keeps it."}

	adminArg = index.Arg{Key: "admin", Options: []string{"--admin"}, Type: "boolean", Description: "Start an admin agent: it also has the role qits:admin-agent, with which it may do almost all that a person with qits:admin may, such as deleting a project or approving its own work. Only a person with qits:admin, or an admin agent, may ask for it. The agent keeps it."}

	adminHelp  = "--admin gives the role alone, and --docker does not give it. An admin agent shares a workspace with the other agents, and agents of one workspace can read each other's token: any of them could use its role. --workspace new gives it one of its own. With --docker as well, whatever uses this machine's Docker can read the token of the admin agent."
	agentHelp  = "An admin agent may run it too, for the agents of the ad-hoc workspace it runs in itself, and never for itself. Then it only asks the platform: no Docker, no terminal, no file of this machine."
	extrasHelp = "Most work needs neither --docker nor --kvm. An agent joins only a workspace that has what you ask for, and one with Docker only if you ask for Docker or name the workspace; else it gets a new one. A workspace that runs without them needs a stop first. An Android emulator takes about 6 GB of memory: add --memory 14g."
)

// Commands are all of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "agents open",
			Summary: "Open any agent that runs, on this machine or another one, below a heading with its work items and release requests, and switch between them.",
			Notes: []string{keysNote, leaveNote,
				"Without an agent it lists the workspaces with their machines. The list has the platform's agents and your own ad-hoc agents.",
				"The scheduler starts the platform's agents, so here you only go to them. Keys that would end one of them ask first. What you type there counts as that agent's draft: its messages wait until you send or delete it.",
				"A terminal of qits decides the size of an agent's screen, before a browser. An agent whose workspace is older than that takes the size of the one used last."},
			Examples:  []string{"qits agents open", "qits agents open qits-123", "qits agents open adhoc-amber-fox"},
			ExitCodes: []string{"You closed it, or the agent ended.", "No such agent runs, or the platform refused or cannot be reached.", "Used wrongly, not signed in, or no interactive terminal."},
			Args: []index.Arg{
				{Key: "agent", Position: 1, Type: "string", Label: "agent", Completes: "agents list --state ACTIVE", Where: "RUN STATE=RUNNING", Description: "The agent's name or id, or the work item it is for (qits-123)."},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Default: "qits", Description: "The project of agents that name none.", Completes: "projects list"},
				{Key: "web", Options: []string{"--web"}, Type: "boolean", Hidden: true},
			},
			NoOutput: true,
		},
		Behaves: handwritten.Terminal, NoMCP: "needs a terminal", NoTUI: "needs the whole terminal",
		Run: openAgents,
	},
	{
		Command: index.Command{
			Command: "agents adhoc new",
			Summary: "Start an ad-hoc agent in this terminal: Claude Code in a workspace on this machine, led by you, with its work items and release requests in a heading above it.",
			Notes: []string{keysNote, leaveNote, placeNote, extrasHelp, adminHelp, newsNote,
				agentHelp + " It prints the new agent's name and id and ends; `qits agents prompt` tells it something, and `qits agents sessions` and `qits agents transcript` show its answer. The agent joins that workspace, so --workspace, --docker, --kvm and --memory are refused. With 10 agents there, stopped ones too, the platform refuses one more. The new agent shares the container, its memory and its Claude login.",
				"The agent's name is the assignee of its items. A release request is the agent's when it has a branch named for one of its items (external/qits-123-...) or for the agent (external/<name>-...)."},
			Examples:  []string{"qits agents adhoc new", "qits agents adhoc new --name adhoc-login --memory 8g", "qits agents adhoc new --kvm --memory 14g", "qits agents adhoc new --admin"},
			ExitCodes: endsCodes,
			Args: []index.Arg{
				{Key: "name", Options: []string{"--name"}, Type: "string", Label: "name", Description: "The agent's name: small letters, digits and dashes. Default: a made-up one, such as adhoc-amber-fox."},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Default: "qits", Description: "The project: its id, slug or name.", Completes: "projects list"},
				{Key: "workspace", Options: []string{"--workspace"}, Type: "string", Label: "workspace", Offers: []string{"new"}, Description: "The ad-hoc workspace the agent joins, such as ws-18, or new for another one. Default: one of the project that runs on this machine, else a new one."},
				{Key: "work", Options: []string{"--work"}, Type: "string", Label: "work item", Description: "The work item the agent starts on. It is assigned to the agent, unless it has another assignee."},
				{Key: "harness", Options: []string{"--harness"}, Type: "string", Label: "harness", Description: "The coding-agent harness (such as CLAUDE, AGY). Default: the platform's."},
				memoryArg,
				dockerArg,
				kvmArg,
				adminArg,
			},
			NoOutput: true,
		},
		Behaves: handwritten.Terminal, NoMCP: "needs a terminal", NoTUI: "needs the whole terminal",
		Run: start,
	},
	{
		Command: index.Command{
			Command: listCommand,
			Summary: "List your ad-hoc agents, on every machine, the last used first.",
			Notes: []string{
				"NAME is what commands, assignees and mentions take. TITLE is what the landing app and the terminal show.",
				"WHERE is the machine of the workspace.",
				"STATE also says when an agent resolves what is not pushed before its removal, or when it is transitioning to another target, and lines below the table show any refusal, replacement agent or preserved handover. In JSON those are removal and transition.",
				"`qits agents adhoc restore` opens one again.",
				"An admin agent may run it too: it lists the agents of the ad-hoc workspace it runs in itself."},
			Examples:  []string{"qits agents adhoc list", "qits agents adhoc list -o json"},
			ExitCodes: []string{"Listed.", "The platform refused, or cannot be reached.", "Used wrongly, or not signed in."},
		},
		Reads: true, NoMCP: "it is for the caller's machine",
		Run: listAgents,
	},
	{
		Command: index.Command{
			Command:   "agents adhoc restore",
			Summary:   "Open an earlier ad-hoc agent again, with its files and its conversation. Without a name it shows a list to pick from.",
			Notes:     []string{keysNote, leaveNote, newsNote, agentHelp + " It starts the agent named and ends, and takes no option."},
			Examples:  []string{"qits agents adhoc restore", "qits agents adhoc restore adhoc-amber-fox"},
			ExitCodes: endsCodes,
			Args: []index.Arg{
				{Key: "agent", Position: 1, Type: "string", Label: "agent", Description: "The agent's name or id.", Completes: listCommand},
				memoryArg,
				dockerArg,
				kvmArg,
				{Key: "refill", Options: []string{"--refill"}, Type: "boolean", Description: "When the files of the agent's workspace are gone from this machine, begin with new ones. Work that was not pushed is lost then. Files that are still there stay."},
				{Key: "update", Options: []string{"--update"}, Type: "boolean", Hidden: true}, // F12 begins with qits itself
			},
			NoOutput: true,
		},
		Behaves: handwritten.Terminal, NoMCP: "needs a terminal", NoTUI: "needs the whole terminal",
		Run: restore,
	},
	{
		Command: index.Command{
			Command:   "agents adhoc stop",
			Summary:   "Stop an ad-hoc agent that runs in a workspace on this machine. `qits agents adhoc restore` brings it back.",
			Notes:     []string{"The container stops with its last agent. The files and the conversation stay.", agentHelp},
			ExitCodes: []string{"The agent is stopped, or it did not run.", "There is no such agent of yours, or the platform or Docker failed.", "Used wrongly, or not signed in."},
			Args:      []index.Arg{{Key: "agent", Position: 1, Type: "string", Label: "agent", Required: true, Description: "The agent's name or id.", Completes: listCommand}},
			NoOutput:  true,
		},
		Behaves: handwritten.Local, NoMCP: "it is for the caller's machine",
		Run: stopAgent,
	},
	{
		Command: index.Command{
			Command: "agents adhoc remove",
			Summary: "Remove an ad-hoc agent and its worktree. The workspace goes with its last agent: the container, its files and Claude's sessions in it.",
			Notes: []string{"It is refused while the agent has work that is not pushed, or while its workspace does not run and so cannot be asked.",
				"With --resolve an agent that runs is told what is not pushed. The platform removes it once it is idle and nothing is left. If something is still left after its turn, or it cannot be asked, it stays, and `qits agents adhoc list` says why. A message from the person who leads the agent calls the removal off, and so does what they type in its `qits agents adhoc` terminal or the Delete key in the list there. An admin agent's message does not, nor does what you type in `qits agents attach --raw`.",
				"The platform then unassigns the agent's work items, except those that are verified, done or dropped. A stopped agent keeps them.",
				"When another qits process has the workspace, or Docker does not answer, qits waits about 20 seconds for it and then says what is left. The next `qits agents adhoc` command here deletes that. When qits cannot tell whose files these are, they stay: they may be of another platform. qits then says where they are.",
				"`Remove` in the app does the same. When that was a workspace's last agent, this machine deletes its container and files within about a minute while the workspace runs, else when you next run a `qits agents adhoc` command here. When another installation of qits had the workspace too, its files stay.",
				agentHelp},
			Examples:  []string{"qits agents adhoc remove adhoc-amber-fox", "qits agents adhoc remove adhoc-amber-fox --resolve"},
			ExitCodes: []string{"The agent is removed, or with --resolve it was told to resolve its work.", "There is no such agent of yours, it has work that would be lost, or the platform or Docker failed. Or it is removed, but this machine still has something of its workspace.", "Used wrongly, or not signed in."},
			Args: []index.Arg{
				{Key: "agent", Position: 1, Type: "string", Label: "agent", Required: true, Description: "The agent's name or id.", Completes: listCommand},
				{Key: "force", Options: []string{"--force"}, Type: "boolean", Description: "Remove it even if work is lost."},
				{Key: "resolve", Options: []string{"--resolve"}, Type: "boolean", Description: "When it has work that is not pushed, have the agent push or discard it. The command does not wait for that."},
			},
			NoOutput: true,
		},
		Behaves: handwritten.Local, NoMCP: "it is for the caller's machine",
		Run: removeAgent,
	},
	{
		Command: index.Command{
			Command: "agents adhoc transition",
			Summary: "Transition an ad-hoc agent to another target (harness or bearer), list available targets, run a handover-only decommission, or cancel one in progress.",
			Notes: []string{
				"Use --list-targets to see the transition targets currently available for the agent from the platform (such as harness or bearer switches).",
				"Asks the agent to push/clean its worktrees and output a structured handover. Once its turn finishes cleanly, the handover is persisted and, when --target is given, a replacement ad-hoc agent for that target is started in the same workspace with the handover seeded in its prompt.",
				"Omit --target (and deprecated --harness) to run a handover-only decommission (preserves the handover and removes the agent without replacement).",
				"Use --cancel to cancel a transition that is still in the HANDOVER phase before replacement begins.",
				agentHelp,
			},
			Examples: []string{
				"qits agents adhoc transition adhoc-amber-fox --list-targets",
				"qits agents adhoc transition adhoc-amber-fox --target harness:AGY",
				"qits agents adhoc transition adhoc-amber-fox --target bearer:ADMIN --reason 'Need admin role.'",
				"qits agents adhoc transition adhoc-amber-fox --cancel",
			},
			ExitCodes: []string{
				"The targets were listed, or the transition started or was cancelled.",
				"The platform refused (for example same harness/bearer, stopped, already transitioning, or not the leader), or cannot be reached.",
				"Used wrongly, or not signed in.",
			},
			Args: []index.Arg{
				{Key: "agent", Position: 1, Type: "string", Label: "agent", Required: true, Description: "The agent's name or id.", Completes: listCommand},
				{Key: "target", Options: []string{"--target"}, Type: "string", Label: "target", Description: "Target identifier from --list-targets (for example harness:AGY or bearer:ADMIN). Leave out for a handover-only decommission."},
				{Key: "list-targets", Options: []string{"--list-targets"}, Type: "boolean", Description: "List the transition targets currently available for the agent."},
				{Key: "harness", Options: []string{"--harness"}, Type: "string", Label: "harness", Description: "Deprecated alias for --target harness:<HARNESS>."},
				{Key: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Description: "Optional reason for the transition or handover."},
				{Key: "cancel", Options: []string{"--cancel"}, Type: "boolean", Description: "Cancel an in-progress transition that is still in the HANDOVER phase."},
			},
		},
		NoMCP: "it is for the caller's machine",
		Run:   transitionAgent,
	},
	{
		Command: index.Command{
			Command: "agents adhoc hold",
			Summary: "Keep an ad-hoc workspace alive while no terminal is open. `qits agents adhoc` starts it by itself; a person does not.",
			Notes: []string{
				"It tells the platform every minute that the container runs, stops the container when the platform wants that, copies a renewed Claude login into it, and replaces it with a container of the current image when its daemon is outdated and every agent is idle, or goes on with an update that a person began with F12: the agents go on with their sessions. It ends with the container, or follows it to the next one."},
			ExitCodes: []string{"The container ended, or another process does this already.", "Docker or this machine's files failed.", "Used wrongly."},
			Args: []index.Arg{
				{Key: "workspace", Position: 1, Type: "string", Label: "workspace", Required: true, Description: "The workspace's id."},
				{Key: "lease", Position: 2, Type: "string", Label: "lease", Required: true, Description: "The id of its lease."},
			},
			NoOutput: true, Hidden: true,
		},
		Behaves: handwritten.Local, NoMCP: "it is for the caller's machine", NoTUI: "`qits agents adhoc` starts it",
		Run: holdLease,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"agents adhoc": {Summary: "Ad-hoc agents: Claude Code in this terminal as an agent that you lead, in a workspace on this machine, with its work items and release requests above it."},
}

// prepare finds what a run needs of the platform.
func prepare(ctx context.Context, call *handwritten.Call, name, project string) (source, error) {
	slug, err := resolve.Project(ctx, call.Platform, project)
	if err != nil {
		return source{}, err
	}
	landing, err := call.Platform.Landing()
	if err != nil {
		return source{}, err
	}
	return source{p: call.Platform, name: name, slug: slug, landing: strings.TrimRight(landing, "/")}, nil
}

func start(ctx context.Context, call *handwritten.Call) error {
	name := call.Text("name") // else qits-workspaces makes one up
	if name != "" && (!goodName.MatchString(name) || len(name) > longestName) {
		return failure.Usagef("'%s' is no name for an agent: it takes words of small letters and digits with single dashes between them, at most %d characters.", name, longestName)
	}
	if byAgent(call) {
		return startByAgent(ctx, call, name)
	}
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	l, err := localOf(ctx, call, s)
	if err != nil {
		return err
	}
	clearRemoved(ctx, call)
	return l.new(ctx, name)
}

func restore(ctx context.Context, call *handwritten.Call) error {
	if byAgent(call) {
		return restoreByAgent(ctx, call)
	}
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	clearRemoved(ctx, call)
	agents, err := service{call.Platform}.list(ctx)
	if err != nil {
		return err
	}
	slices.SortStableFunc(agents, func(a, b placed) int { return b.Used.Compare(a.Used) })
	var at placed
	if wanted := call.Text("agent"); wanted != "" {
		i := slices.IndexFunc(agents, func(one placed) bool { return one.ID == wanted || one.Name == wanted })
		if i < 0 {
			return failure.Failedf("There is no ad-hoc agent '%s'. `qits agents adhoc list` shows them.", wanted)
		}
		at = agents[i]
	} else {
		in, inOK := call.In.(*os.File)
		out, outOK := call.Out.(*os.File)
		if !inOK || !outOK || !call.Terminal || call.Width == 0 {
			return failure.Usagef("The list needs an interactive terminal. Else name the agent.")
		}
		if len(agents) == 0 {
			return failure.Failedf("There is nothing to restore. `qits agents adhoc new` starts an agent.")
		}
		var all []session
		for _, one := range agents {
			all = append(all, titled(one))
		}
		chosen, err := choose(in, out, all)
		if err != nil || chosen == nil {
			return err
		}
		at = chosen.at
	}
	l, err := localOf(ctx, call, s)
	if err != nil {
		return err
	}
	return l.restore(ctx, at)
}
