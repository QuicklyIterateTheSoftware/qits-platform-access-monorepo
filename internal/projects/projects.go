// Package projects is `qits projects`, as far as no service generates it:
// hand-written until the routes take a project's slug or name.
package projects

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

// send calls the route of the line's project. {} in the path is its id.
func send(ctx context.Context, call *handwritten.Call, method, path string, body any) (project string, v *answer.Value, err error) {
	found, err := resolve.Project(ctx, call.Platform, call.Text("project"))
	if err != nil {
		return "", nil, err
	}
	v, err = rest.Send(ctx, call, method, "projects", answer.Path(path, found.Text("id")), body)
	return resolve.Label(found), v, err
}

// deliveries are the settings with what the service applies when a wrapper
// declares nothing.
var deliveries = [][3]string{{"enabled", "enabled", "false"}, {"startRefined", "start_refined", "false"}, {"approves", "approves", "none"}}

func delivery(ctx context.Context, call *handwritten.Call) error {
	project, err := resolve.Project(ctx, call.Platform, call.Text("project"))
	if err != nil {
		return err
	}
	stated := project.At("delivery")
	if !stated.Object() {
		stated = &answer.Value{}
	}
	return call.Print(stated, func() {
		rest.Say(call, "Project %s: delivery desk", resolve.Label(project))
		var rows [][]string
		for _, setting := range deliveries {
			value := stated.At(setting[0])
			text := value.String()
			if list := stated.Texts(setting[0]); list != nil {
				text = strings.Join(list, ", ")
			} else if value.Null() {
				text = setting[2] + " (default)"
			}
			rows = append(rows, []string{setting[1], text})
		}
		rest.Table(call, []string{"SETTING", "VALUE"}, rows)
	})
}

// session is the path of the front desk, or of the agent --name.
func session(call *handwritten.Call) (path, who string) {
	name := call.Text("name")
	if name == "" {
		return "/projects/api/projects/{}/front-desk", "the front desk"
	}
	return "/projects/api/projects/{}" + answer.Path("/agents/{}", name), "agent " + name
}

func prompt(ctx context.Context, call *handwritten.Call) error {
	path, who := session(call)
	project, v, err := send(ctx, call, http.MethodPost, path+"/prompt", map[string]string{"text": call.Text("text")})
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		to, state := "", v.Text("state")
		if id := v.Text("commandId"); id != "" {
			to = " (command " + id + ")"
		}
		switch {
		case v.True("delivered"):
			rest.Say(call, "Project %s: delivered to %s%s.", project, who, to)
		case v.True("queued") && to == "" && state == "STARTING":
			rest.Say(call, "Project %s: the desk container was stopped; it is starting. The turn waits and is delivered to %s once its session is up.", project, who)
		case v.True("queued"):
			place := "its inbox"
			if position := v.Text("position"); position != "" {
				place = "position " + position
			}
			if state == "" {
				state = "not idle"
			}
			rest.Say(call, "Project %s: queued for %s at %s%s. It is %s; the turn is typed once it is idle.", project, who, place, to, state)
		default:
			rest.Say(call, "Project %s: %s took the turn%s, neither delivered nor queued by its own account.", project, who, to)
		}
	})
}

func lastAnswer(ctx context.Context, call *handwritten.Call) error {
	path, who := session(call)
	project, v, err := send(ctx, call, http.MethodGet, path+"/last-answer", nil)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		if v.At("text").Null() {
			rest.Say(call, "Project %s: %s has not answered yet.", project, who)
			return
		}
		rest.Say(call, "Project %s: the last answer of %s", project, who)
		rest.Fields(call, "at", v.Text("at"), "state", v.Text("state"), "command", v.Text("commandId"), "session", v.Text("sessionId"))
		fmt.Fprintln(call.Out)
		rest.Lines(call, "", v.Text("text"))
	})
}

func triggers(ctx context.Context, call *handwritten.Call) error {
	_, v, err := send(ctx, call, http.MethodGet, "/projects/api/projects/{}/desk-triggers"+answer.Query("limit", call.Text("limit")), nil)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		var rows [][]string
		for _, m := range v.Items("messages") {
			var sources []string
			for _, event := range m.Items("events") {
				if source := event.Text("source"); !slices.Contains(sources, source) {
					sources = append(sources, source)
				}
			}
			rows = append(rows, []string{m.Text("openedAt"), m.Text("state"), fmt.Sprint(len(m.Items("events"))), strings.Join(sources, ", "),
				m.Text("attempts"), m.Text("acceptedAt"), m.Text("confirmedAt"), m.Text("issue")})
		}
		rest.Table(call, []string{"OPENED", "STATE", "EVENTS", "SOURCES", "ATTEMPTS", "ACCEPTED", "CONFIRMED", "ISSUE"}, rows)
	})
}

func agents(ctx context.Context, call *handwritten.Call) error {
	_, v, err := send(ctx, call, http.MethodGet, "/projects/api/projects/{}/agents", nil)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		var rows [][]string
		for _, a := range v.Items("agents") {
			rows = append(rows, []string{a.Text("name"), a.Text("surface"), a.Text("state"), a.Text("sessionId"), a.Text("commandId")})
		}
		rest.Table(call, []string{"NAME", "SURFACE", "STATE", "SESSION", "COMMAND"}, rows)
	})
}

func refinements(ctx context.Context, call *handwritten.Call) error {
	_, v, err := send(ctx, call, http.MethodGet, "/projects/api/projects/{}/refinements", nil)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		var rows [][]string
		for _, r := range v.Items("refinements") {
			rows = append(rows, []string{r.Text("id"), r.Text("entityId"), r.Text("label"), r.Text("runtimeStatus"), r.Text("deskStatus")})
		}
		rest.Table(call, []string{"ID", "ENTITY", "LABEL", "STATUS", "DESK"}, rows)
	})
}

// agentSessions shows the desk container's sessions: each one, its
// sub-agents, then the sessions forked from it.
func agentSessions(ctx context.Context, call *handwritten.Call) error {
	_, v, err := send(ctx, call, http.MethodGet, "/projects/container/{}/agent-sessions", nil)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		var rows [][]string
		var add func(session *answer.Value, parent string)
		add = func(session *answer.Value, parent string) {
			id, kind, detail := session.Text("sessionId"), "session", ""
			if from := session.Text("forkedFromSessionId"); from != "" {
				parent = from
			}
			if parent != "" {
				kind = "fork"
			}
			if command := session.Text("newestCommandId"); command != "" {
				detail = "command " + command
			}
			rows = append(rows, []string{kind, id, parent, session.Text("sessionKey"), session.Text("messageCount"), session.Text("firstRecordedAt"), detail})
			for _, sub := range session.Items("subagents") {
				detail := sub.Text("description")
				if kind := sub.Text("agentType"); kind != "" && detail != "" {
					detail = kind + ": " + detail
				} else {
					detail += kind
				}
				rows = append(rows, []string{"sub-agent", sub.Text("agentId"), id, "", sub.Text("messageCount"), sub.Text("firstTimestamp"), detail})
			}
			for _, child := range session.Items("children") {
				add(child, id)
			}
		}
		for _, session := range v.Items("sessions") {
			add(session, "")
		}
		rest.Table(call, []string{"KIND", "ID", "PARENT", "KEY", "MESSAGES", "STARTED", "DETAIL"}, rows)
	})
}

func reconcile(ctx context.Context, call *handwritten.Call) error {
	project, v, err := send(ctx, call, http.MethodPost, "/projects/api/projects/{}/reconcile", nil)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		rest.Say(call, "Project %s: reconciled", project)
		rest.Fields(call, "domain", v.Text("domain"), "?detail", v.Text("domainDetail"))
	})
}
