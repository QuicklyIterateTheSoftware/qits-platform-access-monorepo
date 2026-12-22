// Package agents is `qits agents` but for its Claude Code commands:
// hand-written until the routes take a work item in place of an agent.
package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/attach"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

var first = 1.0
var one = &first // the least number of a slot

const api = "/workspaces/api/agents"

// workID is the item's id, which the agents are kept by.
func workID(ctx context.Context, call *handwritten.Call, wanted string) (string, error) {
	if resolve.IsUUID(wanted) {
		return wanted, nil
	}
	item, err := answer.Get(ctx, call.Platform, "projects", answer.Path("/projects/api/work/{}", wanted))
	if err == nil && item.Text("id") == "" {
		err = failure.Failedf("The projects service answered %s without its id.", safetext.Line(wanted))
	}
	return item.Text("id"), err
}

// named is the agent of the line: named by the first position, or by --work: then the only word
// is the second position. second is "" for a command with one position.
func named(ctx context.Context, call *handwritten.Call, second, needs string) (id, value string, err error) {
	agent, work := call.Text("agent"), call.Text("work")
	if second != "" {
		if value = call.Text(second); value == "" && work != "" {
			agent, value = "", agent
		}
		if value == "" {
			return "", "", failure.Usagef("%s", needs)
		}
	}
	switch {
	case agent != "" && work != "":
		return "", "", failure.Usagef("Name the agent or --work, not both.")
	case agent != "":
		return agent, value, nil
	case work == "":
		return "", "", failure.Usagef("Name the agent: its id, as `qits agents list` shows it, or --work <qits-123> for the one active agent on that item.")
	}
	item, err := workID(ctx, call, work)
	if err != nil {
		return "", "", err
	}
	found, err := answer.Get(ctx, call.Platform, "workspaces", api+answer.Query("workId", item, "state", "ACTIVE"))
	if err != nil {
		return "", "", err
	}
	active, label := found.Items("agents"), safetext.Line(work)
	if len(active) == 0 {
		return "", "", failure.Failedf("No active agent works on %s.", label)
	}
	if len(active) > 1 {
		var all []string
		for _, a := range active {
			all = append(all, fmt.Sprintf("%s (slot %s, %s)", a.Cell("agentId"), a.Cell("workspaceRowId"), a.Cell("runState")))
		}
		return "", "", failure.Failedf("%d active agents work on %s: %s. Name one by its id.", len(active), label, strings.Join(all, ", "))
	}
	if id = active[0].Text("agentId"); id == "" {
		return "", "", failure.Failedf("The workspaces service answered the agent on %s without its id.", label)
	}
	return id, value, nil
}

// view shows an answer about the agent.
type view func(call *handwritten.Call, id string, v *answer.Value)

// send calls an operation of the agent id and shows its answer.
func send(ctx context.Context, call *handwritten.Call, id, method, path string, body any, show view) error {
	v, err := rest.Send(ctx, call, method, "workspaces", path, body)
	if err != nil {
		return err
	}
	return call.Print(v, func() { show(call, id, v) })
}

// under is a command that reads what is below the prefix and the agent's id.
func under(prefix, path string, show view) func(context.Context, *handwritten.Call) error {
	return func(ctx context.Context, call *handwritten.Call) error {
		id, _, err := named(ctx, call, "", "")
		if err != nil {
			return err
		}
		return send(ctx, call, id, http.MethodGet, answer.Path(prefix+"/{}", id)+path, nil, show)
	}
}

func read(path string, show view) func(context.Context, *handwritten.Call) error {
	return under(api, path, show)
}

// proxied reads from the daemon of the slot the agent is in now.
func proxied(path string, show view) func(context.Context, *handwritten.Call) error {
	return under("/workspaces/agent", path, show)
}

func list(ctx context.Context, call *handwritten.Call) error {
	work, project := call.Text("work"), call.Text("project")
	var err error
	if work != "" {
		if work, err = workID(ctx, call, work); err != nil {
			return err
		}
	}
	if project != "" {
		found, err := resolve.Project(ctx, call.Platform, project)
		if err != nil {
			return err
		}
		project = found.Text("id")
	}
	return send(ctx, call, "", http.MethodGet, api+answer.Query("workId", work, "workspaceId", call.Text("workspace"),
		"state", call.Text("state"), "projectId", project), nil,
		func(call *handwritten.Call, _ string, v *answer.Value) { Table(call, v.Items("agents")) })
}

func prompt(ctx context.Context, call *handwritten.Call) error {
	id, text, err := named(ctx, call, "text", "The prompt is empty. Say something.")
	if err != nil {
		return err
	}
	body := map[string]any{"text": text, "compactFirst": call.On("compact-first")}
	return send(ctx, call, id, http.MethodPost, answer.Path(api+"/{}/prompt", id), body, showDelivery)
}

func interrupt(ctx context.Context, call *handwritten.Call) error {
	return post(ctx, call, "interrupt", nil, func(call *handwritten.Call, id string, v *answer.Value) {
		done := "not interrupted"
		if v.True("interrupted") {
			done = "interrupted"
		}
		rest.Say(call, "Agent %s: %s.", id, done)
		if detail := v.Text("detail"); detail != "" {
			rest.Say(call, "%s", detail)
		}
	})
}

func post(ctx context.Context, call *handwritten.Call, verb string, body any, show view) error {
	id, _, err := named(ctx, call, "", "")
	if err != nil {
		return err
	}
	return send(ctx, call, id, http.MethodPost, answer.Path(api+"/{}/"+verb, id), body, show)
}

// verb stops or restarts the agent.
func verb(name string) func(context.Context, *handwritten.Call) error {
	return func(ctx context.Context, call *handwritten.Call) error {
		return post(ctx, call, name, nil, func(call *handwritten.Call, id string, v *answer.Value) {
			rest.Say(call, "Agent %s: %s.", id, v.Cell("runState"))
		})
	}
}

func discard(ctx context.Context, call *handwritten.Call) error {
	return post(ctx, call, "discard", map[string]bool{"force": call.On("force")}, func(call *handwritten.Call, id string, v *answer.Value) {
		rest.Say(call, "Agent %s: %s.", id, v.Cell("state"))
	})
}

// renewToken gives the agent a new token. The answer never holds it; when the
// old one is still valid at the idp the command says so and exits 1.
func renewToken(ctx context.Context, call *handwritten.Call) error {
	id, _, err := named(ctx, call, "", "")
	if err != nil {
		return err
	}
	v, err := rest.Send(ctx, call, http.MethodPost, "workspaces", answer.Path(api+"/{}/renew-token", id), map[string]bool{"force": call.On("force")})
	if err != nil {
		return err
	}
	if err := call.Print(v, func() { rest.Say(call, "Agent %s: token renewed, %s.", id, v.Cell("runState")) }); err != nil {
		return err
	}
	if !v.True("oldTokenDeleted") {
		return failure.Failedf("The old token of agent %s is still valid at qits-idp: it could not be deleted. The new token is in place.", id)
	}
	return nil
}

func transcript(ctx context.Context, call *handwritten.Call) error {
	id, session, err := named(ctx, call, "session", "Name the session: its id, as `qits agents sessions` shows it.")
	if err != nil {
		return err
	}
	return send(ctx, call, id, http.MethodGet, answer.Path(api+"/{}/sessions/{}/transcript", id, session), nil,
		func(call *handwritten.Call, _ string, v *answer.Value) { turns(call, v.Texts("lines")) })
}

func listFiles(ctx context.Context, call *handwritten.Call) error {
	return proxied("/files"+answer.Query("path", call.Text("path")), showFiles)(ctx, call)
}

func readFile(ctx context.Context, call *handwritten.Call) error {
	id, path, err := named(ctx, call, "path", "Name the file: its path in the worktree.")
	if err != nil {
		return err
	}
	return send(ctx, call, id, http.MethodGet, answer.Path("/workspaces/agent/{}/files/content", id)+answer.Query("path", path), nil,
		func(call *handwritten.Call, _ string, v *answer.Value) {
			if v.True("binary") {
				rest.Say(call, "%s is binary, or over the daemon's 2 MB cap: not shown.", path)
				return
			}
			rest.Lines(call, "", v.Text("content"))
		})
}

func attachAgent(ctx context.Context, call *handwritten.Call) error {
	id, _, err := named(ctx, call, "", "")
	if err != nil {
		return err
	}
	_, err = attach.Run(ctx, call, attach.Target{App: "workspaces", Path: answer.Path("/workspaces/agent/{}/terminal", id),
		Label: "agent " + id, Noun: "the harness"})
	return err
}

// An agent without a saved draft is no failure.
func showDraft(ctx context.Context, call *handwritten.Call) error {
	id, _, err := named(ctx, call, "", "")
	if err != nil {
		return err
	}
	v, err := rest.Send(ctx, call, http.MethodGet, "workspaces", answer.Path(api+"/{}/prompt-draft", id), nil)
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
		return call.Print(answer.Of(map[string]any{"draft": nil}), func() { rest.Say(call, "Agent %s has no saved draft.", id) })
	}
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		// The content is the landing app's: JSON in a text.
		content, _ := answer.Parse([]byte(v.Text("draft.content")))
		rest.Say(call, "Draft of agent %s, written %s:", id, v.Cell("draft.updatedAt"))
		rest.Lines(call, "  ", content.Text("text"))
	})
}

func saveDraft(ctx context.Context, call *handwritten.Call) error {
	id, text, err := named(ctx, call, "text", "Give the draft's text.")
	if err != nil {
		return err
	}
	content := &answer.Value{}
	content.Set("text", text)
	content.Set("picked", []string{})
	raw, err := content.MarshalJSON()
	if err != nil {
		return err
	}
	return send(ctx, call, id, http.MethodPut, answer.Path(api+"/{}/prompt-draft", id),
		map[string]string{"content": string(raw), "serializedPrompt": strings.TrimSpace(text)},
		func(call *handwritten.Call, id string, v *answer.Value) {
			rest.Say(call, "Saved the draft of agent %s, %s.", id, v.Cell("draft.updatedAt"))
		})
}

func discardDraft(ctx context.Context, call *handwritten.Call) error {
	id, _, err := named(ctx, call, "", "")
	if err != nil {
		return err
	}
	if _, err := rest.Send(ctx, call, http.MethodDelete, "workspaces", answer.Path(api+"/{}/prompt-draft", id), nil); err != nil {
		return err
	}
	return call.Print(nil, func() { rest.Say(call, "Discarded the draft of agent %s.", id) })
}

// sorted are the lines of a log by their sequence.
func sorted(lines []*answer.Value) []string {
	lines = slices.Clone(lines)
	slices.SortStableFunc(lines, func(a, b *answer.Value) int { return int(a.Int("sequence") - b.Int("sequence")) })
	var out []string
	for _, line := range lines {
		out = append(out, line.Text("content"))
	}
	return out
}
