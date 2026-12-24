// Package projects is `qits projects agent-sessions`. The daemon of the
// project's container answers it, and its route takes the project's slug or id.
package projects

import (
	"context"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

// agentSessions shows the desk container's sessions: each one, its
// sub-agents, then the sessions forked from it.
func agentSessions(ctx context.Context, call *handwritten.Call) error {
	project := strings.TrimSpace(call.Text("project"))
	if project == "" {
		return failure.Usagef("Name the project: --project <slug or id>.")
	}
	v, err := rest.Send(ctx, call, http.MethodGet, "projects", answer.Path("/projects/container/{}/agent-sessions", project), nil)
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
