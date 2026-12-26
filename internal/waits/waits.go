package waits

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// owner is who the wait belongs to: an agent, a project's desk, or the desk or
// the project agent that the token is, which no path names.
type owner struct {
	path         string
	projectAgent bool
	work         string // the item an agent's wait is held for
}

const noHolder = "No holder: give --agent <id> or --desk <project>, or --work <item> as a project's long-running agent. The harness sets QITS_AGENT_ID in an agent's environment and QITS_DESK_PROJECT in a project's kept front-desk session, and the MCP server sets either from the caller's token."

const noDeskItem = "--work names the item an agent's wait is for; the wait of a project's desk is held for none. Leave out --work."

// ownerOf is --agent or --desk, else the variables, else the project agent.
func ownerOf(ctx context.Context, call *handwritten.Call) (owner, error) {
	agent, desk, work := call.Text("agent"), call.Text("desk"), strings.TrimSpace(call.Text("work"))
	switch {
	case agent != "" && desk != "":
		return owner{}, failure.Usagef("--agent and --desk are mutually exclusive: a wait belongs to one agent or one project's desk, never both.")
	case desk != "":
		var err error
		if desk, err = resolve.Project(ctx, call.Platform, desk); err != nil {
			return owner{}, err
		}
	case agent == "":
		var ofToken bool
		agent, desk, ofToken = caller(call.Platform)
		if ofToken && work != "" {
			return owner{}, failure.Usagef(noDeskItem)
		}
		if ofToken {
			return owner{path: "/workspaces/api/waits"}, nil
		}
	}
	switch {
	case agent != "":
		return owner{path: answer.Path("/workspaces/api/agents/{}/waits", agent), work: work}, nil
	case desk != "" && work != "":
		return owner{}, failure.Usagef(noDeskItem)
	case desk != "":
		return owner{path: answer.Path("/workspaces/api/desks/{}/waits", desk)}, nil
	}
	return owner{path: "/workspaces/api/project-agent/waits", projectAgent: true, work: work}, nil
}

// oneProject is the form of the id and of the slug by which a token names its project. A token for
// every project has "*".
var oneProject = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)

// caller is the agent or the desk's project that calls: from the environment of
// its harness, or on the MCP server from its token. ofToken is a desk whose token
// names no project (qits-5427): qits-workspaces knows whose waits those are, and
// decides what the token may do with them.
func caller(p *platform.Platform) (agent, desk string, ofToken bool) {
	if p.Handed == "" {
		// A desk is an agent of qits-workspaces too (qits-4851). Its waits are the
		// desk's, as its token says on the MCP server.
		if desk = strings.TrimSpace(p.Env["QITS_DESK_PROJECT"]); desk == "" {
			agent = strings.TrimSpace(p.Env["QITS_AGENT_ID"])
		}
		return agent, desk, false
	}
	claims := p.Claims()
	uuid := func(name string) string {
		if text, _ := claims[name].(string); resolve.IsUUID(text) {
			return strings.TrimSpace(text)
		}
		return ""
	}
	groups, _ := claims["groups"].([]any)
	if agent = uuid("agent"); agent != "" {
		return agent, "", false
	}
	ofDesk := slices.Contains([]any{"desk-session", "desk-delivery"}, claims["context_kind"])
	if ofDesk || slices.Contains(groups, any("qits:desk-admin")) {
		project, isText := claims["project"].(string)
		if oneProject.MatchString(project) {
			return "", project, false
		}
		// Absent, null or blank is no claim; "*" and what is no text are one.
		return "", "", ofDesk && (claims["project"] == nil || isText && strings.TrimSpace(project) == "")
	}
	return "", "", false
}

// declaring is ownerOf for a new wait, which a project agent holds for an item.
func declaring(ctx context.Context, call *handwritten.Call) (owner, error) {
	o, err := ownerOf(ctx, call)
	if err == nil && o.projectAgent && o.work == "" {
		err = failure.Usagef(noHolder)
	}
	return o, err
}

// body is what to declare; what is empty is left out.
type body struct {
	Label     string     `json:"label,omitempty"`
	Selection *selection `json:"selection,omitempty"`
	Timeout   string     `json:"timeout,omitempty"`
	Work      string     `json:"work,omitempty"`
}

type selection struct {
	Event string        `json:"event"`
	When  [][]condition `json:"when"`
}

// declare sends the wait and prints it.
func declare(ctx context.Context, call *handwritten.Call, o owner, b body, wakes string) error {
	b.Work = o.work
	wait, err := answer.Call(ctx, call.Platform, platform.Request{App: "workspaces", Method: http.MethodPost, Path: o.path}, b)
	if err != nil {
		return err
	}
	_ = call.Print(wait, func() { show(call, wait) })
	if o.work != "" && wait.Text("work") == "" {
		// A qits-workspaces from before qits-5106 leaves the item out and says nothing.
		call.Warn("The wait does not carry the item '%s': this version of qits-workspaces keeps none for an agent's wait. The wait itself is declared.", safetext.Line(o.work))
	}
	state := wait.Text("state")
	if state == "BROKEN" {
		return failure.Failedf("The wait was declared but is already BROKEN: %s; nothing will fire it, so do not end the turn waiting for it.", safetext.Line(wait.Text("brokenReason")))
	}
	if call.Line.JSON {
		return nil
	}
	call.Println()
	switch {
	case state == "" || state == "OPEN":
		call.Printf("Declared. End your turn now: you get a new turn %s. Do not poll.\n", wakes)
	case state == "MATCHED":
		call.Println("Matched already when declared: carry on, there is nothing to wait for.")
	default:
		call.Printf("Already %s: carry on, there is nothing to wait for.\n", safetext.Line(state))
	}
	return nil
}

// event is what a wait matches; a timer matches none.
func event(wait *answer.Value) string {
	if !wait.At("selection").Object() {
		return "timer"
	}
	return answer.Dash(answer.Line(wait.Text("selection.event")))
}

func show(call *handwritten.Call, wait *answer.Value) {
	call.Printf("Wait %s: %s\n", safetext.Line(wait.Text("id")), safetext.Line(wait.Text("state")))
	row := func(name, value string) { call.Printf("  %-9s%s\n", name, value) }
	optional := func(name, field string) {
		if wait.Text(field) != "" {
			row(name, wait.Cell(field))
		}
	}
	row("label", wait.Cell("label"))
	optional("work", "work")
	row("event", event(wait))
	for i, group := range wait.Items("selection.when") {
		name := "or"
		if i == 0 {
			name = "when"
		}
		row(name, written(group))
	}
	row("created", wait.Cell("createdAt"))
	optional("expires", "expiresAt")
	optional("matched", "matchedEventId")
	optional("broken", "brokenReason")
	optional("closed", "closedAt")
}

var eventName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)

func declareAny(ctx context.Context, call *handwritten.Call) error {
	if call.Text("after") != "" || call.Text("until") != "" {
		return timer(ctx, call)
	}
	name := call.Text("event")
	if name == "" {
		return failure.Usagef("Name the event: --event <Name> with --when <conditions>; or a timer, --after <duration> or --until <instant>; or a preset: `qits wait branch <branch> --until released`, `qits wait release-request <id>`, `qits wait work <qits-123> --status <STATUS>`.")
	}
	if len(name) > longestEvent || !eventName.MatchString(name) {
		return failure.Usagef("--event '%s' is not an event name, like EntityTransitioned: letters, digits, '_', '-' or '.', at most %d.", name, longestEvent)
	}
	given := call.Texts("when")
	if len(given) > mostGroups {
		return failure.Usagef("There are %d --when groups; the most is %d.", len(given), mostGroups)
	}
	chosen := selection{Event: name, When: [][]condition{}}
	for _, group := range given {
		all, err := parseWhen(group)
		if err != nil {
			return err
		}
		chosen.When = append(chosen.When, all)
	}
	timeout, err := iso(call.Text("timeout"), "--timeout")
	if err != nil {
		return err
	}
	o, err := declaring(ctx, call)
	if err != nil {
		return err
	}
	return declare(ctx, call, o, body{Label: call.Text("label"), Selection: &chosen, Timeout: timeout}, "when it fires or times out")
}

// timer is a wait with a timeout and no selection.
func timer(ctx context.Context, call *handwritten.Call) error {
	after, at := call.Text("after"), call.Text("until")
	if after != "" && at != "" {
		return failure.Usagef("--after and --until are mutually exclusive: a timer ends after a while or at a time, not both.")
	}
	option := "--after"
	if at != "" {
		option = "--until"
	}
	for _, other := range []string{"event", "when", "timeout"} {
		if _, given := call.Line.Values[other]; given {
			return failure.Usagef("%s declares a timer, which takes no --%s: no event wakes it, and its time is its timeout. Wait on an event or declare a timer, not both.", option, other)
		}
	}
	timeout, err := iso(after, option)
	if at != "" {
		timeout, err = until(at, call.Platform.Time())
	}
	if err != nil {
		return err
	}
	o, err := declaring(ctx, call)
	if err != nil {
		return err
	}
	return declare(ctx, call, o, body{Label: call.Text("label"), Timeout: timeout}, "when the time comes")
}
