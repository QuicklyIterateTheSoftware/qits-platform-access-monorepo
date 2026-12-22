package waits

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// owner is who the waits belong to: an agent, a project's desk, or the project
// agent that the token is, which no path names.
type owner struct {
	path         string
	projectAgent bool
	work         string // the item a project agent's wait is held for
}

const noHolder = "No holder: give --agent <id> or --desk <project>, or --work <item> as a project's long-running agent. The harness sets QITS_AGENT_ID in an agent's environment and QITS_DESK_PROJECT in a project's kept front-desk session, and the MCP server sets either from the caller's token."

// ownerOf is --agent or --desk, else the variables, else the project agent.
func ownerOf(ctx context.Context, call *handwritten.Call) (owner, error) {
	agent, desk := call.Text("agent"), call.Text("desk")
	switch {
	case agent != "" && desk != "":
		return owner{}, failure.Usagef("--agent and --desk are mutually exclusive: a wait belongs to one agent or one project's desk, never both.")
	case desk != "":
		project, err := resolve.Project(ctx, call.Platform, desk)
		if err != nil {
			return owner{}, err
		}
		desk = project.Text("id")
	case agent == "":
		agent, desk = caller(call.Platform)
	}
	switch {
	case agent != "":
		return owner{path: answer.Path("/workspaces/api/agents/{}/waits", agent)}, nil
	case desk != "":
		return owner{path: answer.Path("/workspaces/api/desks/{}/waits", desk)}, nil
	}
	return owner{path: "/workspaces/api/project-agent/waits", projectAgent: true, work: call.Text("work")}, nil
}

// caller is the agent or the desk's project that calls: from the environment of
// its harness, or on the MCP server from its token.
func caller(p *platform.Platform) (agent, desk string) {
	if p.Handed == "" {
		if agent = strings.TrimSpace(p.Env["QITS_AGENT_ID"]); agent == "" {
			desk = strings.TrimSpace(p.Env["QITS_DESK_PROJECT"])
		}
		return agent, desk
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
		return agent, ""
	}
	if slices.Contains([]any{"desk-session", "desk-delivery"}, claims["context_kind"]) || slices.Contains(groups, any("qits:desk-admin")) {
		return "", uuid("project")
	}
	return "", ""
}

// declaring is ownerOf for a new wait, which a project agent holds for an item:
// --work, else the one a preset names.
func declaring(ctx context.Context, call *handwritten.Call, item string) (owner, error) {
	o, err := ownerOf(ctx, call)
	if err != nil || !o.projectAgent || o.work != "" {
		return o, err
	}
	if o.work = item; item == "" {
		return o, failure.Usagef(noHolder)
	}
	return o, nil
}

// body is what to declare; what is empty is left out.
type body struct {
	Label          string     `json:"label,omitempty"`
	Selection      *selection `json:"selection,omitempty"`
	Branch         string     `json:"branch,omitempty"`
	Repository     string     `json:"repository,omitempty"`
	Until          string     `json:"until,omitempty"`
	ReleaseRequest string     `json:"releaseRequest,omitempty"`
	Timeout        string     `json:"timeout,omitempty"`
	Work           string     `json:"work,omitempty"`
}

type selection struct {
	Event string        `json:"event"`
	When  [][]condition `json:"when"`
}

// declare sends the wait and prints it. subject and waitingFor say where a
// preset's subject stands; "" says nothing.
func declare(ctx context.Context, call *handwritten.Call, o owner, b body, wakes, subject, waitingFor string) error {
	if o.projectAgent {
		b.Work = o.work
	}
	wait, err := answer.Call(ctx, call.Platform, platform.Request{App: "workspaces", Method: http.MethodPost, Path: o.path}, b)
	if err != nil {
		return err
	}
	if why := wait.Text("subjectError"); why != "" && subject != "" {
		call.Warn("cannot read where %s stands (%s); waiting anyway", subject, safetext.Line(why))
	}
	_ = call.Print(wait, func() { show(call, wait) })
	state := wait.Text("state")
	if state == "BROKEN" {
		return failure.Failedf("The wait was declared but is already BROKEN: %s; nothing will fire it, so do not end the turn waiting for it.", safetext.Line(wait.Text("brokenReason")))
	}
	if call.Line.JSON {
		return nil
	}
	call.Println()
	open := state == "" || state == "OPEN"
	if now := safetext.Line(wait.Text("subjectState")); now != "" && subject != "" {
		switch {
		case open && slices.Contains([]string{"REJECTED", "CONFLICTED", "FAILED"}, now):
			call.Printf("%s is %s now; waiting for its next outcome.\n", subject, now)
		case open:
			call.Printf("%s is %s now; waiting %s.\n", subject, now, waitingFor)
		case state == "MATCHED":
			call.Printf("%s is already %s.\n", subject, now)
		}
	}
	switch {
	case open:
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

const whenFired = "when it fires or times out"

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
	o, err := declaring(ctx, call, "")
	if err != nil {
		return err
	}
	return declare(ctx, call, o, body{Label: call.Text("label"), Selection: &chosen, Timeout: timeout}, whenFired, "", "")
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
	o, err := declaring(ctx, call, "")
	if err != nil {
		return err
	}
	return declare(ctx, call, o, body{Label: call.Text("label"), Timeout: timeout}, "when the time comes", "", "")
}

func branch(ctx context.Context, call *handwritten.Call) error {
	name, repository, target := call.Text("branch"), call.Text("repository"), call.Text("until")
	if utf8.RuneCountInString(name) > longestValue {
		return failure.Usagef("The branch's name is longer than %d characters.", longestValue)
	}
	if call.Text("project") != "" {
		call.Warn("--project is deprecated and ignored: the platform does not scope a branch wait by project; narrow it with --repository")
	}
	subject := "branch " + safetext.Line(name)
	if repository != "" {
		subject += " in " + safetext.Line(repository)
	}
	return preset(ctx, call, body{Branch: name, Repository: repository, Until: target}, itemOf(name), subject, "until "+target)
}

// itemOf is the item that a branch is for: <id> of ticket/<id> or epic/<id>.
func itemOf(branch string) string {
	kind, id, _ := strings.Cut(branch, "/")
	if kind != "ticket" && kind != "epic" || strings.Contains(id, "/") {
		return ""
	}
	return id
}

var requestID = regexp.MustCompile(`(?i)^\S+-rr-\d+$`)

func releaseRequest(ctx context.Context, call *handwritten.Call) error {
	id := call.Text("id")
	subject := safetext.Line(id)
	if !requestID.MatchString(id) {
		if !resolve.IsUUID(id) {
			return failure.Usagef("'%s' is neither a release request's id (qits-ci-service-rr-12) nor a whole uuid. A wait matches it exactly, so the start of a uuid is not enough; `qits release-request list` shows the ids.", id)
		}
		id = strings.ToLower(id)
		subject = "release request " + id[:8]
	}
	return preset(ctx, call, body{ReleaseRequest: id}, "", subject, "for its outcome")
}

// preset declares a wait that the service composes. Its label stands when none
// is given, and so does the item it takes from a branch.
func preset(ctx context.Context, call *handwritten.Call, b body, item, subject, waitingFor string) error {
	var err error
	if b.Timeout, err = iso(call.Text("timeout"), "--timeout"); err != nil {
		return err
	}
	o, err := declaring(ctx, call, item)
	if err != nil {
		return err
	}
	b.Label, o.work = call.Text("label"), call.Text("work")
	return declare(ctx, call, o, b, whenFired, subject, waitingFor)
}

func work(ctx context.Context, call *handwritten.Call) error {
	wanted := call.Text("entity")
	var targets []string
	for _, status := range call.Texts("status") {
		if status = strings.ToUpper(status); !slices.Contains(targets, status) {
			targets = append(targets, status)
		}
	}
	// What needs no call is refused first.
	timeout, err := iso(call.Text("timeout"), "--timeout")
	if err != nil {
		return err
	}
	o, err := declaring(ctx, call, wanted)
	if err != nil {
		return err
	}
	item, err := answer.Get(ctx, call.Platform, "projects", answer.Path("/projects/api/work/{}", wanted))
	if err != nil {
		return err
	}
	id, name := item.Text("id"), wanted
	if id == "" {
		return failure.Failedf("The projects service answered %s without its id.", safetext.Line(wanted))
	}
	if qualified := item.Text("qualifiedId"); qualified != "" {
		name = qualified
	}
	registry, err := answer.Get(ctx, call.Platform, "projects", "/projects/api/work/archetypes")
	if err != nil {
		return err
	}
	if err := checkLifecycle(safetext.Line(name), item.Text("archetype"), registry, targets); err != nil {
		return err
	}
	chosen := selection{Event: "EntityTransitioned"}
	for _, target := range targets {
		chosen.When = append(chosen.When, []condition{{"entities[].entityId", "exact", id}, {"entities[].status", "exact", target}})
	}
	label := call.Text("label")
	if label == "" {
		label = safetext.Line(name) + " to reach " + strings.Join(targets, " or ")
	}
	if o.projectAgent && call.Text("work") == "" {
		o.work = name
	}
	return declare(ctx, call, o, body{Label: label, Selection: &chosen, Timeout: timeout}, whenFired, "", "")
}

// checkLifecycle refuses a status that the item cannot have: a wait for it
// would never fire.
func checkLifecycle(item, archetype string, registry *answer.Value, targets []string) error {
	kind := safetext.Line(archetype)
	if kind == "" {
		kind = "work item"
	}
	var lifecycle []string
	for _, entry := range registry.Items("archetypes") {
		if entry.Text("archetype") == archetype {
			lifecycle = entry.Texts("lifecycle")
		}
	}
	if len(lifecycle) == 0 {
		return failure.Usagef("%s is a %s, and the service's archetype registry gives it no lifecycle, so it has no status to wait for. Nothing was declared.", item, kind)
	}
	unknown := slices.DeleteFunc(slices.Clone(targets), func(target string) bool { return slices.Contains(lifecycle, target) })
	if len(unknown) > 0 {
		return failure.Usagef("%s is a %s, which has no status %s: a wait for it could never fire. A %s walks %s. Nothing was declared.",
			item, kind, safetext.Line(strings.Join(unknown, ", ")), kind, safetext.Line(strings.Join(lifecycle, ", ")))
	}
	return nil
}

func list(ctx context.Context, call *handwritten.Call) error {
	o, err := ownerOf(ctx, call)
	if err != nil {
		return err
	}
	state := call.Text("state")
	asked, narrow := state, false
	if o.projectAgent { // its API knows only open, the default, and all
		asked, narrow = "all", state != "" && state != "OPEN"
		if state == "OPEN" {
			asked = ""
		}
	}
	found, err := answer.Get(ctx, call.Platform, "workspaces", o.path+answer.Query("work", o.work, "state", asked))
	if err != nil {
		return err
	}
	waits := waitsOf(found)
	if narrow {
		waits = slices.DeleteFunc(waits, func(wait *answer.Value) bool { return wait.Text("state") != state })
		found = answer.Of(map[string]any{"waits": waits})
	}
	return call.Print(found, func() {
		if len(waits) == 0 {
			kind := ""
			if state != "" {
				kind = state + " "
			}
			call.Printf("No %swaits.\n", kind)
			return
		}
		forWork := slices.ContainsFunc(waits, func(wait *answer.Value) bool { return wait.Text("work") != "" })
		headings := []string{"ID", "STATE"}
		if forWork {
			headings = append(headings, "WORK")
		}
		var rows [][]string
		for _, wait := range waits {
			row := []string{wait.Cell("id"), wait.Cell("state")}
			if forWork {
				row = append(row, wait.Cell("work"))
			}
			rows = append(rows, append(row, event(wait), wait.Cell("label"), wait.Cell("createdAt"), wait.Cell("expiresAt"), wait.Cell("brokenReason")))
		}
		call.Table(append(headings, "EVENT", "LABEL", "CREATED", "EXPIRES", "REASON"), rows)
	})
}

// waitsOf are the waits of a list: bare, or under waits or entries, and there
// each may be under wait.
func waitsOf(found *answer.Value) []*answer.Value {
	items := answer.Of(map[string]any{"all": found}).Items("all")
	for _, name := range []string{"waits", "entries"} {
		if items == nil {
			items = found.Items(name)
		}
	}
	out := make([]*answer.Value, len(items))
	for i, item := range items {
		if out[i] = item; item.At("wait").Object() {
			out[i] = item.At("wait")
		}
	}
	return out
}

func cancel(ctx context.Context, call *handwritten.Call) error {
	o, err := ownerOf(ctx, call)
	if err != nil {
		return err
	}
	id := call.Text("id")
	wait, err := answer.Call(ctx, call.Platform, platform.Request{App: "workspaces", Method: http.MethodDelete, Path: o.path + answer.Path("/{}", id)}, nil)
	if err != nil {
		return err
	}
	if !wait.Object() {
		wait = nil // a 204 prints nothing as JSON
	}
	return call.Print(wait, func() {
		if wait == nil {
			call.Printf("Cancelled wait %s.\n", safetext.Line(id))
		} else {
			show(call, wait)
		}
	})
}
