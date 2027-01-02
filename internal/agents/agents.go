// Package agents is `qits agents`, as far as no service generates it, but for
// its Claude Code commands.
package agents

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"

	"golang.org/x/term"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/adhoc"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/attach"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const api = "/workspaces/api/agents"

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
		return "", "", failure.Usagef("Name the agent: its id, as `qits agents list` shows it, or --work <qits-123> for the one active agent dispatched on that item, else the one it is assigned to.")
	}
	return work, value, nil // the service knows the one active agent on it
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

// transcript always sends a limit: the service takes a call without one for that of an older qits,
// and tells its reader in a line of the transcript that there is more.
func transcript(ctx context.Context, call *handwritten.Call) error {
	id, session, err := named(ctx, call, "session", "Name the session: its id, as `qits agents sessions` shows it.")
	if err != nil {
		return err
	}
	path := answer.Path(api+"/{}/sessions/{}/transcript", id, session) +
		answer.Query("limit", call.Text("limit"), "bytes", call.Text("bytes"), "before", call.Text("before"), "subagent", call.Text("subagent"))
	v, err := rest.Send(ctx, call, http.MethodGet, "workspaces", path, nil)
	if err != nil {
		return err
	}
	lines := v.Texts("lines")
	if err := call.Print(v, func() {
		if older := v.Text("older"); older == "" || len(lines) > 0 {
			turns(call, lines)
		}
	}); err != nil {
		return err
	}
	if older := v.Text("older"); older != "" {
		call.Warn("There are older lines (the first %s of %s bytes). Add --before %s to read the part before this one, or --limit and --bytes for a longer part.",
			safetext.Line(older), v.Cell("size"), safetext.Line(older))
	}
	return nil
}

func listFiles(ctx context.Context, call *handwritten.Call) error {
	return proxied("/files"+answer.Query("path", call.Text("path")), showFiles)(ctx, call)
}

func attachAgent(ctx context.Context, call *handwritten.Call) error {
	id, _, err := named(ctx, call, "", "")
	if err != nil {
		return err
	}
	if !call.On("raw") && isInteractive(call) {
		return adhoc.Attach(ctx, call, id, call.Text("work") != "")
	}
	_, err = attach.Run(ctx, call, attach.Target{App: "workspaces", Path: answer.Path("/workspaces/agent/{}/terminal", id),
		Label: "agent " + id, Noun: "the harness"})
	return err
}

func isInteractive(call *handwritten.Call) bool {
	in, inOK := call.In.(*os.File)
	out, outOK := call.Out.(*os.File)
	return inOK && outOK && term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(out.Fd()))
}

// An agent without a saved draft is no failure.
func showDraft(ctx context.Context, call *handwritten.Call) error {
	id, _, err := named(ctx, call, "", "")
	if err != nil {
		return err
	}
	if work := call.Text("work"); work != "" { // its HTTP 404 is a failure
		found, err := answer.Get(ctx, call.Platform, "workspaces", answer.Path(api+"/{}", work))
		if err != nil {
			return err
		}
		id = found.Text("agentId")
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
