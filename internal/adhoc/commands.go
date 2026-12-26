// Package adhoc is `qits agents adhoc`: Claude Code as an agent of the platform
// that a person leads, below a heading with its work items and release
// requests.
//
// The agent runs in a workspace: a container on this machine, for which
// qits-workspaces gives a lease (lease.go, workspace.go) and in which the
// workspace's daemon runs the harness (remote.go). qits-workspaces also knows
// the agent and tells it the news (service.go).
//
// With --no-workspace Claude Code runs directly on this machine (run.go). Then
// qits-workspaces does not know the agent: it is the name its work items are
// assigned to, it acts with the person's credential, and this program tells it
// the news from the event stream (platform.go, hooks.go).
package adhoc

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

var (
	keysNote  = "F1 shows the work items assigned to the agent, F2 its release requests, and below them the branches it pushed that are in no open one, as -behind +ahead of main; F5 what it waits for, such as a release: how that stands, since when, and how long it waits at most. F3 and F4 are below. While a list is open it has the keys: arrows choose, Enter opens the entry in the browser, as a click on its id does, Space puts the id into the prompt, and the same key or Esc closes the list. F3 shows the agents of the workspace: 1 to 9 and 0 show an agent, start a stopped one, or start a new one at the next free number, and an admin agent (see --admin of `qits agents adhoc new`) at the one after it. Delete ends the one that is marked: qits asks first whether to delete it or only stop it. The others go on working. F4 shows the workspaces, on this machine and on others: the same keys go to one. Ctrl-V, or Alt-V where the terminal keeps Ctrl-V for itself, pastes an image from the clipboard of this machine, wherever the agent runs. F12 shows the workspace of the agent: its version, the current one, and an update to that one when it is newer. It updates qits first when a newer one is released: qits then starts again in this terminal. With a current workspace only qits is updated, and the agents go on. The update of the workspace does not wait for the agents to be idle, so qits asks first: a step in work is lost, files and conversations stay, and the agents go on. F6 opens a box below the agent to write in, and closes it; what is in it stays. Enter types the message into the agent's prompt and sends it at once, also while the agent works. Shift-Enter or Alt-Enter breaks the line, and an image can be pasted. The agent's own prompt stays empty meanwhile, so the platform's messages get in. Commands with / or ! go into the agent's own prompt. The heading says `notifications blocked` when the platform's messages would wait: something was typed and not sent, or a key such as Esc or an arrow may have changed the prompt. Sending a prompt ends that, and so does `Unblock notifications` under F12, for a prompt that is empty. While no list and no box is open, every other key goes to Claude."
	leaveNote = "F4 and then q closes qits, and so does closing the terminal: every agent keeps running. Quitting Claude (/exit, or Ctrl-C twice) stops the agent that is shown; qits closes when no other one runs in the workspace. The container stops with its last agent. Its files and Claude's sessions stay on this machine."
	placeNote = "The agent runs in an ad-hoc workspace: a container of this machine's Docker with a checkout of the project. Several agents can share one, each with its own worktree. It uses the Claude login of this machine and cannot renew it: Claude here does that, or qits lets it do so."
	newsNote  = "The platform tells the agent of failed builds, conflicts and releases of its branches, and of comments on its items. With --no-workspace this program does, while it runs; news of the last 24 hours that came while it was closed waits for it."
	hereNote  = "--no-workspace needs no Docker: Claude Code then runs in the current folder, with your rights and your sign-in, and ends when the terminal closes."
	endsCodes = []string{"The agent ended, or you closed qits.", "The platform, Docker or Claude Code failed, or the agent runs in another terminal.", "Used wrongly, not signed in, or there is no interactive terminal."}

	memoryArg = index.Arg{Key: "memory", Options: []string{"--memory"}, Type: "string", Label: "size", Offers: []string{"4g", "8g", "12g"}, Description: "The memory limit of the workspace's container, such as 8g. Default: the platform's. The workspace keeps it."}
	dockerArg = index.Arg{Key: "docker", Options: []string{"--docker"}, Type: "boolean", Description: "Let the agents of the workspace use this machine's Docker, to run containers. That is as good as root on this machine. The workspace keeps it."}
	kvmArg    = index.Arg{Key: "kvm", Options: []string{"--kvm"}, Type: "boolean", Description: "Give the workspace /dev/kvm, for example for an Android emulator. The workspace keeps it."}

	adminArg = index.Arg{Key: "admin", Options: []string{"--admin"}, Type: "boolean", Description: "Start an admin agent: it also has the role qits:admin-agent, with which it can create or delete any project. Only a person with qits:admin may ask for it. The agent keeps it."}

	adminHelp  = "--admin gives the role alone, and --docker does not give it. An admin agent shares a workspace with the other agents, and agents of one workspace can read each other's token: any of them could use its role. --workspace new gives it one of its own. With --docker as well, whatever uses this machine's Docker can read the token of the admin agent."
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
				{Key: "agent", Position: 1, Type: "string", Label: "agent", Description: "The agent's name or id, or the work item it is for (qits-123)."},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Default: "qits", Description: "The project of agents that name none.", Completes: "projects list"},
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
			Notes: []string{keysNote, leaveNote, placeNote, extrasHelp, adminHelp, newsNote, hereNote,
				"The agent's name is the assignee of its items. A release request is the agent's when it has a branch named for one of its items (external/qits-123-...) or for the agent (external/<name>-...)."},
			Examples:  []string{"qits agents adhoc new", "qits agents adhoc new --name adhoc-login --memory 8g", "qits agents adhoc new --kvm --memory 14g", "qits agents adhoc new --admin", "qits agents adhoc new --no-workspace -- --model opus"},
			ExitCodes: endsCodes,
			Args: []index.Arg{
				{Key: "name", Options: []string{"--name"}, Type: "string", Label: "name", Description: "The agent's name: small letters, digits and dashes. Default: a made-up one, such as adhoc-amber-fox."},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Default: "qits", Description: "The project: its id, slug or name.", Completes: "projects list"},
				{Key: "workspace", Options: []string{"--workspace"}, Type: "string", Label: "workspace", Offers: []string{"new"}, Description: "The ad-hoc workspace the agent joins, such as ws-18, or new for another one. Default: one of the project that runs on this machine, else a new one."},
				{Key: "work", Options: []string{"--work"}, Type: "string", Label: "work item", Description: "The work item the agent starts on. It is assigned to the agent, unless it has another assignee."},
				{Key: "harness", Options: []string{"--harness"}, Type: "string", Label: "harness", Description: "The coding-agent harness (such as CLAUDE, AGY, KIMI). Default: the platform's."},
				memoryArg,
				dockerArg,
				kvmArg,
				adminArg,
				{Key: "noWorkspace", Options: []string{"--no-workspace"}, Type: "boolean", Description: "Run Claude Code directly on this machine, in the current folder."},
				{Key: "claude", Position: 1, Type: "array", Items: "string", Raw: true, Label: "claude options", Description: "With --no-workspace, after --: options for claude, as they are."},
			},
			NoOutput: true,
		},
		Behaves: handwritten.Terminal, NoMCP: "needs a terminal", NoTUI: "needs the whole terminal",
		Run: start,
	},
	{
		Command: index.Command{
			Command: listCommand,
			Summary: "List your ad-hoc agents, the last used first: those in workspaces, on every machine, and those that ran with --no-workspace.",
			Notes: []string{
				"WHERE is the machine of the workspace, or the folder an agent without a workspace ran in. Of such an agent it is not known whether it runs.",
				"`qits agents adhoc restore` opens one again. Without a name it also shows your other Claude Code sessions, which are not listed here."},
			Examples:  []string{"qits agents adhoc list", "qits agents adhoc list -o json"},
			ExitCodes: []string{"Listed. When the platform cannot be asked, that is said on stderr and only the agents without a workspace are listed.", "This machine's files cannot be read.", "Used wrongly, or not signed in."},
			Args:      []index.Arg{{Key: "noWorkspace", Options: []string{"--no-workspace"}, Type: "boolean", Description: "Only the agents that ran directly on this machine."}},
		},
		Reads: true, NoMCP: "it is for the caller's machine",
		Run: listAgents,
	},
	{
		Command: index.Command{
			Command: "agents adhoc restore",
			Summary: "Open an earlier ad-hoc agent again, with its files and its conversation. Without a name it shows a list to pick from.",
			Notes: []string{keysNote, leaveNote, newsNote,
				"The list has your agents in workspaces, those that ran with --no-workspace, and your other Claude Code sessions, marked (claude). One of these that you pick becomes an ad-hoc agent without a workspace. --no-workspace leaves out the agents in workspaces."},
			Examples:  []string{"qits agents adhoc restore", "qits agents adhoc restore adhoc-amber-fox"},
			ExitCodes: endsCodes,
			Args: []index.Arg{
				{Key: "agent", Position: 1, Type: "string", Label: "agent", Description: "The agent's name, or the id of a Claude Code session.", Completes: listCommand},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Default: "qits", Description: "The project of a session that was no ad-hoc agent yet.", Completes: "projects list"},
				memoryArg,
				dockerArg,
				kvmArg,
				{Key: "noWorkspace", Options: []string{"--no-workspace"}, Type: "boolean", Description: "Only the agents that ran directly on this machine."},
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
			Notes:     []string{"The container stops with its last agent. The files and the conversation stay."},
			ExitCodes: []string{"The agent is stopped, or it did not run.", "There is no such agent of yours, or the platform or Docker failed.", "Used wrongly, or not signed in."},
			Args:      []index.Arg{{Key: "agent", Position: 1, Type: "string", Label: "agent", Required: true, Description: "The agent's name or id.", Completes: listCommand}},
			NoOutput:  true,
		},
		Behaves: handwritten.Local, NoMCP: "it is for the caller's machine",
		Run: stopAgent,
	},
	{
		Command: index.Command{
			Command:   "agents adhoc remove",
			Summary:   "Delete an ad-hoc agent and its worktree. The workspace goes with its last agent: the container, its files and Claude's sessions in it.",
			Notes:     []string{"It is refused while the agent has work that is not pushed, or while its workspace does not run and so cannot be asked."},
			ExitCodes: []string{"The agent is removed.", "There is no such agent of yours, it has work that would be lost, or the platform or Docker failed.", "Used wrongly, or not signed in."},
			Args: []index.Arg{
				{Key: "agent", Position: 1, Type: "string", Label: "agent", Required: true, Description: "The agent's name or id.", Completes: listCommand},
				{Key: "force", Options: []string{"--force"}, Type: "boolean", Description: "Remove it even if work is lost."},
			},
			NoOutput: true,
		},
		Behaves: handwritten.Local, NoMCP: "it is for the caller's machine",
		Run: removeAgent,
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
	{
		Command: index.Command{
			Command: "agents claude hook adhoc",
			Summary: "The hooks of an ad-hoc agent (`qits agents adhoc`), which registers them itself. Claude runs them; a person does not.",
			Notes: []string{
				"started tells the terminal which session runs, used which release requests a tool call opened or joined, and await waits for news: it then prints it and exits 2, with which Claude Code wakes the session. Outside an ad-hoc agent it does nothing."},
			ExitCodes: []string{"Nothing to say.", "Not used.", "await: there is news, on stderr."},
			Args: []index.Arg{
				{Key: "kind", Position: 1, Type: "string", Label: "kind", Required: true, Enum: []any{started, used, await}, Description: "Which hook runs."},
			},
			NoOutput: true,
		},
		Behaves: handwritten.Local, NoMCP: "Claude Code runs it on the caller's machine", NoTUI: "Claude Code runs it",
		Run: runHook,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"agents adhoc": {Summary: "Ad-hoc agents: Claude Code in this terminal as an agent that you lead, in a workspace on this machine, with its work items and release requests above it."},
}

func sessionOf(event json.RawMessage) string {
	var e struct {
		Session string `json:"session_id"`
	}
	_ = json.Unmarshal(event, &e)
	return e.Session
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
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	name, here := call.Text("name"), call.On("noWorkspace")
	if name == "" && here { // else qits-workspaces makes one up
		name = s.free()
	}
	if name != "" && (!goodName.MatchString(name) || len(name) > longestName) {
		return failure.Usagef("'%s' is no name for an agent: it takes words of small letters and digits with single dashes between them, at most %d characters.", name, longestName)
	}
	if slices.ContainsFunc(s.all(), func(r *record) bool { return r.Name == name }) {
		return failure.Usagef("%s exists: `qits agents adhoc restore %s` opens it.", name, name)
	}
	if !here {
		if len(call.Texts("claude")) > 0 {
			return failure.Usagef("Options for claude work with --no-workspace only.")
		}
		l, err := localOf(ctx, call, s)
		if err != nil {
			return err
		}
		return l.new(ctx, name)
	}
	if call.Text("workspace") != "" || call.Text("memory") != "" || call.Text("work") != "" || call.On("docker") || call.On("kvm") || call.On("admin") {
		return failure.Usagef("--workspace, --work, --memory, --docker, --kvm and --admin do not go with --no-workspace.")
	}
	folder, err := os.Getwd()
	if err != nil {
		return failure.Failedf("%v", err)
	}
	return begin(ctx, call, s, &record{Name: name, Session: newUUID(), Project: call.Text("project"), Folder: folder}, call.Texts("claude"))
}

// begin runs an agent that is new here.
func begin(ctx context.Context, call *handwritten.Call, s store, r *record, more []string) error {
	source, err := prepare(ctx, call, r.Name, r.Project)
	if err != nil {
		return err
	}
	now := time.Now()
	r.Project, r.Created, r.Seen = source.slug, now, now
	return run(ctx, call, s, r, source, more)
}

func restore(ctx context.Context, call *handwritten.Call) error {
	env := call.Platform.Env
	s, err := storeOf(env)
	if err != nil {
		return err
	}
	all := sessions(env, s)
	if !call.On("noWorkspace") {
		agents, err := service{call.Platform}.list(ctx)
		if err != nil {
			call.Warn("The agents in workspaces are not known: %v", err)
		}
		for i, one := range agents {
			all = slices.Insert(all, i, titled(one))
		}
		slices.SortStableFunc(all, func(a, b session) int { return b.used.Compare(a.used) })
	}
	var chosen *session
	if wanted := call.Text("agent"); wanted != "" {
		at := slices.IndexFunc(all, func(one session) bool {
			return one.id == wanted || one.name() == wanted
		})
		if at < 0 && resolve.IsUUID(wanted) { // an older one than the list has
			if file := transcript(env, wanted); file != "" {
				folder, title := about(file, "")
				all, at = append(all, session{id: wanted, title: title, folder: folder}), len(all)
			}
		}
		if at < 0 {
			return failure.Failedf("There is no ad-hoc agent and no Claude Code session '%s'. `qits agents adhoc restore` lists them.", wanted)
		}
		chosen = &all[at]
	} else {
		in, inOK := call.In.(*os.File)
		out, outOK := call.Out.(*os.File)
		if !inOK || !outOK || !call.Terminal || call.Width == 0 {
			return failure.Usagef("The list needs an interactive terminal. Else name the agent.")
		}
		if len(all) == 0 {
			return failure.Failedf("There is nothing to restore. `qits agents adhoc new` starts an agent.")
		}
		if chosen, err = choose(in, out, env["HOME"], all); err != nil || chosen == nil {
			return err
		}
	}
	if chosen.placed != nil {
		l, err := localOf(ctx, call, s)
		if err != nil {
			return err
		}
		return l.restore(ctx, *chosen.placed)
	}
	if info, err := os.Stat(chosen.folder); err != nil || !info.IsDir() {
		return failure.Failedf("The folder of this session is gone: %s", chosen.folder)
	}
	if r := chosen.record; r != nil {
		source, err := prepare(ctx, call, r.Name, r.Project)
		if err != nil {
			return err
		}
		return run(ctx, call, s, r, source, nil)
	}
	return begin(ctx, call, s, &record{Name: s.free(), Session: chosen.id, Project: call.Text("project"), Folder: chosen.folder}, nil)
}
