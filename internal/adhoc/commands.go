// Package adhoc is `qits agents adhoc`: Claude Code on this machine as an
// agent of the platform that a person leads, below a heading with its work
// items and release requests.
//
// An experiment: qits-workspaces does not know these agents. An agent is the
// name its work items are assigned to, it acts with the person's credential,
// and this program tells it the news, from the event stream, that
// qits-workspaces tells the platform's own agents.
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
	keysNote  = "F1 shows the work items assigned to the agent, F2 its release requests; the same key hides them. A click on an id opens it in the browser. Ctrl-F1 and Ctrl-F2 also move the keys into the list: arrows choose, Enter opens, Space puts the id into the prompt, Esc goes back. Every other key goes to Claude."
	newsNote  = "While it runs, the agent hears of failed builds, conflicts and releases of its branches, and of comments on its items. News of the last 24 hours that came while it was closed waits for it."
	endsCodes = []string{"The agent ended.", "The platform or Claude Code failed, or the agent runs in another terminal.", "Used wrongly, not signed in, or there is no interactive terminal."}
)

// Commands are all of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "agents adhoc new",
			Summary: "Start an ad-hoc agent in this terminal: Claude Code in the current folder, led by you, with its work items and release requests in a heading above it.",
			Notes: []string{keysNote, newsNote,
				"The agent's name is the assignee of its items. A release request is the agent's when it opened or joined it, or when it has a branch named for one of its items (external/qits-123-...) or for the agent (external/<name>-...).",
				"It is kept in $XDG_STATE_HOME/qits/adhoc (default ~/.local/state/qits/adhoc) for `qits agents adhoc restore`."},
			Examples:  []string{"qits agents adhoc new", "qits agents adhoc new --name adhoc-login -- --model opus"},
			ExitCodes: endsCodes,
			Args: []index.Arg{
				{Key: "name", Options: []string{"--name"}, Type: "string", Label: "name", Description: "The agent's name: small letters, digits and dashes. Default: a made-up one, such as adhoc-amber-fox."},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Default: "qits", Description: "The project: its id, slug or name.", Completes: "projects list"},
				{Key: "claude", Position: 1, Type: "array", Items: "string", Raw: true, Label: "claude options", Description: "After --: options for claude, as they are."},
			},
			NoOutput: true,
		},
		Behaves: handwritten.Terminal, NoMCP: "needs a terminal", NoTUI: "needs the whole terminal",
		Run: start,
	},
	{
		Command: index.Command{
			Command: "agents adhoc restore",
			Summary: "Open an earlier ad-hoc agent again, in its folder and with its conversation. Without a name it shows a list to pick from.",
			Notes: []string{keysNote, newsNote,
				"The list also has your other Claude Code sessions, marked (claude). One that you pick becomes an ad-hoc agent."},
			Examples:  []string{"qits agents adhoc restore", "qits agents adhoc restore adhoc-amber-fox"},
			ExitCodes: endsCodes,
			Args: []index.Arg{
				{Key: "agent", Position: 1, Type: "string", Label: "agent", Description: "The agent's name, or the id of a Claude Code session."},
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Default: "qits", Description: "The project of a session that was no ad-hoc agent yet.", Completes: "projects list"},
			},
			NoOutput: true,
		},
		Behaves: handwritten.Terminal, NoMCP: "needs a terminal", NoTUI: "needs the whole terminal",
		Run: restore,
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
	"agents adhoc": {Summary: "Ad-hoc agents: Claude Code in this terminal as an agent that you lead, with its work items and release requests above it. An experiment."},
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
	found, err := resolve.Project(ctx, call.Platform, project)
	if err != nil {
		return source{}, err
	}
	landing, err := call.Platform.Landing()
	if err != nil {
		return source{}, err
	}
	return source{p: call.Platform, name: name, project: found.Text("id"), slug: found.Text("slug"), landing: strings.TrimRight(landing, "/")}, nil
}

func start(ctx context.Context, call *handwritten.Call) error {
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	name := call.Text("name")
	if name == "" {
		name = s.free()
	}
	if !goodName.MatchString(name) {
		return failure.Usagef("'%s' is no name for an agent: it takes small letters, digits and single dashes, a letter first.", name)
	}
	if slices.ContainsFunc(s.all(), func(r *record) bool { return r.Name == name }) {
		return failure.Usagef("%s exists: `qits agents adhoc restore %s` opens it.", name, name)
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
	var chosen *session
	if wanted := call.Text("agent"); wanted != "" {
		at := slices.IndexFunc(all, func(one session) bool {
			return one.id == wanted || one.record != nil && one.record.Name == wanted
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
