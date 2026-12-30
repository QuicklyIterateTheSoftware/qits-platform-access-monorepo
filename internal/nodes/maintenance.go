package nodes

import (
	"bufio"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// These commands replace the generated ones, whose tables have only the number of the containers, and
// which cannot ask for one value of an option alone (qits-5915). The rest of `nodes maintenance` is generated.

const windows = "/nodes/api/nodes/{node}/maintenance"

const pause = "Workspaces and agents there pause until the maintenance ends, and then go on by themselves. Commands that run in them at that time are lost."

// sent is how long ago --starts-at may be: a script takes the time of now, and the call takes a moment.
const sent = time.Minute

var ofNode = index.Arg{Key: "node", In: "path", Name: "node", Options: []string{"--node"}, Type: "string", Required: true, Completes: "nodes list",
	Description: "The node's target, by its name in qits-system or its id."}

var showMaintenance = operation.Command(platform.Nodes, index.Command{
	Command: "nodes maintenance show",
	Summary: "Show the maintenance windows of a node, whether one holds and until when, and the containers that one would stop.",
	Notes: []string{
		"running are the containers that `qits nodes maintenance start --containers stop` would stop now. stopped are those that a window has stopped: they start again when it ends.",
		"window is the one by hand, also while it is only planned. `qits nodes maintenance schedule list` has the recurring ones.",
		"`qits nodes list` has maintenance.since and maintenance.until of every node.",
	},
	Examples: []string{"qits nodes maintenance show --node buildbox", "qits nodes maintenance show --node buildbox -o json"},
	Method:   "GET", Path: windows, AnswerType: "application/json",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk", "qits:desk-admin"},
	Args:  []index.Arg{ofNode},
}, nil, maintenance)

var startMaintenance = operation.Command(platform.Nodes, index.Command{
	Command: "nodes maintenance start",
	Summary: "Put a node in maintenance, now or from --starts-at, until --until or until `qits nodes maintenance end`: it gets no new container and starts no stopped one.",
	Notes: []string{
		"**With --containers stop every container there is stopped, the desk and the workspaces too.** It names them and asks first; --yes does not ask. They start again when the maintenance ends.",
		pause,
		"Without --containers stop they run on. A release that runs there can go on and get more memory, but no new container.",
		"--starts-at and --until take a time (2026-12-31T22:00:00Z, or with an offset) or a duration (2h, 90m, 1d, 1h30m, PT2H). A duration in --until counts from --starts-at, or from now when the window has started.",
		"A --starts-at in the past is refused.",
		"A node has one window by hand. Starting another one replaces it, all of it: give the reason and --containers again to make it longer.",
		"Swarm services stay where they are: `docker node update --availability drain <machine>` moves them.",
	},
	Examples: []string{
		`qits nodes maintenance start --node buildbox --until 2h --reason "kernel upgrade"`,
		"qits nodes maintenance start --node buildbox --starts-at 2026-12-31T22:00:00Z --until 4h --containers stop",
	},
	Method: "PUT", Path: windows, BodyType: "application/json", BodyRequired: true, AnswerType: "application/json",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	Args: []index.Arg{
		ofNode,
		{Key: "until", In: "body", Name: "until", Options: []string{"--until"}, Type: "string", Description: "When it ends by itself: a time after its start and after now, or a duration, which counts from its start, or from now when it has started already. Left out: when somebody ends it."},
		{Key: "startsAt", In: "body", Name: "startsAt", Options: []string{"--starts-at"}, Type: "string", Description: "When it starts: a time such as 2026-12-31T22:00:00Z, or a duration from now such as 30m, 2h, 1d or PT2H. Left out: now, or, when the window that it replaces holds already, when that one started."},
		{Key: "reason", In: "body", Name: "reason", Options: []string{"--reason"}, Type: "string", Description: "Why, for people. Whoever is refused because of the window reads it."},
		{Key: "containers", In: "body", Name: "containers", Options: []string{"--containers"}, Type: "string", Enum: []any{"keep", "stop"}, Description: "What becomes of the containers that run when it starts. Left out, it is keep."},
		{Key: "yes", Options: []string{"--yes"}, Type: "boolean", Description: "Do not ask before a window that stops containers."},
	},
}, beforeStart, maintenance)

// beforeStart refuses a start in the past, and asks before a window that stops containers.
func beforeStart(ctx context.Context, call *handwritten.Call) error {
	startsAt, now := call.Text("startsAt"), operation.Now(call)
	at, isTime := instant(startsAt)
	if isTime && at.Before(now.Add(-sent)) {
		return failure.Usagef("--starts-at %s is in the past. Leave it out to start now. Nothing was sent.", startsAt)
	}
	if startsAt == "" || isTime && !at.After(now) {
		return askToStop(ctx, call, true, "")
	}
	return askToStop(ctx, call, false, "The window stops whatever runs there when it starts.")
}

// instant reads a time in the forms that nodes-control takes: in any case, and without seconds too.
func instant(text string) (time.Time, bool) {
	for _, form := range []string{time.RFC3339, "2006-01-02T15:04Z07:00"} {
		if at, err := time.Parse(form, strings.ToUpper(text)); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}

// askToStop asks before a window that stops containers, below the names of those that run there now.
// atOnce: it stops these, and not what runs there later. when says more about its start.
func askToStop(ctx context.Context, call *handwritten.Call, atOnce bool, when string) error {
	if call.Text("containers") != "stop" || call.On("yes") {
		return nil
	}
	if _, err := call.Line.Request(call.In, call.Terminal); err != nil { // an option is missing or wrong
		return err
	}
	node := call.Text("node")
	now, err := answer.Get(ctx, call.Platform, platform.Nodes, answer.Path(strings.Replace(windows, "{node}", "{}", 1), node))
	if err != nil {
		return err
	}
	running := now.Items("running")
	switch {
	case len(running) == 0:
		call.Warn("No container runs on %s now.", answer.Line(node))
	case atOnce:
		call.Warn("This stops on %s:", answer.Line(node))
	default:
		call.Warn("These containers run on %s now, and would be stopped:", answer.Line(node))
	}
	for _, c := range running {
		call.Warn("  %s", container(c))
	}
	if when != "" {
		call.Warn("%s", when)
	}
	if when != "" || slices.ContainsFunc(running, isWorkspace) {
		call.Warn(pause)
	}
	fmt.Fprint(call.Err, "Type yes to go on: ")
	said, _ := bufio.NewReader(call.In).ReadString('\n')
	if !strings.EqualFold(strings.TrimSpace(said), "yes") {
		return failure.Failedf("Nothing was sent. Without a terminal, pass --yes.")
	}
	return nil
}

// workspaces is the client of the service that runs the workspaces and the desk, in any environment.
var workspaces = regexp.MustCompile(`(^|-)qits-workspaces$`)

func isWorkspace(c *answer.Value) bool { return workspaces.MatchString(c.Text("consumer")) }

// container is "qits-workspaces, workspace 17 (2048 MiB)": who requested it, what for, and its memory.
func container(c *answer.Value) string {
	text := c.Cell("consumer")
	if reference := answer.Line(c.Text("reference")); reference != "" {
		text += ", " + reference
	}
	return text + " (" + c.Cell("memoryMb") + " MiB)"
}

// maintenance shows the windows of a node, with a line for each container.
func maintenance(call *handwritten.Call, v *answer.Value) {
	line := func(name, value string) { call.Printf("%-22s  %s\n", name, value) }
	for _, path := range []string{"node.target", "holds", "maintenance.since", "maintenance.until", "maintenance.reason", "maintenance.containers", "nextStartsAt",
		"window.startsAt", "window.until", "window.reason", "window.containers", "window.setBy"} {
		line(path, operation.Cell(v.At(path)))
	}
	line("schedules", fmt.Sprint(len(v.Items("schedules"))))
	for _, name := range []string{"running", "stopped"} {
		if len(v.Items(name)) == 0 {
			line(name, "-")
		}
		for i, c := range v.Items(name) {
			if i > 0 {
				name = ""
			}
			line(name, container(c))
		}
	}
	if v.False("window.holds") && v.Text("window.containers") == "stop" {
		call.Println("\nWhen the planned window starts, it stops the containers that run there then.")
	}
}
