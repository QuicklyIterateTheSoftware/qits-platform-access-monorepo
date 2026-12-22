// Package work is `qits work` and its like, as far as no service generates
// them: hand-written until docs/commands.md's change of the service is there.
package work

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	projects = "projects"
	root     = "/projects/api/work"
	specItem = root + "/{qualifiedId}"
)

func number(n float64) *float64 { return &n }

func optional(arg index.Arg) index.Arg {
	arg.Required = false
	return arg
}

// item is the path of the line's --entity.
func item(call *handwritten.Call) string {
	return root + "/" + rest.Segment(rest.Option(call, "entity"))
}

func upper(call *handwritten.Call, key string) string { return strings.ToUpper(rest.Option(call, key)) }

func list(ctx context.Context, call *handwritten.Call) error {
	project, assignee := rest.Option(call, "project"), rest.Option(call, "assignee")
	mine, unassigned := call.On("assigned-to-me"), call.On("unassigned")
	switch {
	case mine && assignee != "":
		return failure.Usagef("--assigned-to-me and --assignee exclude each other: --assigned-to-me is --assignee <your name>.")
	case mine && unassigned:
		return failure.Usagef("--assigned-to-me and --unassigned exclude each other.")
	case assignee != "" && unassigned:
		return failure.Usagef("--assignee and --unassigned exclude each other.")
	case project == "" && !mine && !unassigned:
		return failure.Usagef(nameTheProject)
	}
	active := ""
	if mine || project == "" {
		me, err := rest.Get(ctx, call, "workspaces", "/workspaces/api/agents/me")
		var refused *failure.Error
		switch {
		case mine && errors.As(err, &refused) && refused.Status == http.StatusNotFound:
			return failure.Usagef("--assigned-to-me is for a project's long-running agent; GET /workspaces/api/agents/me does not know this bearer.")
		case mine && err != nil:
			return err
		}
		if project == "" {
			project = strings.TrimSpace(cmp.Or(rest.Text(me.Value, "projectId"), rest.Text(me.Value, "project")))
		}
		switch {
		case project == "" && mine:
			return failure.Usagef("GET /workspaces/api/agents/me answered without the agent's project.")
		case project == "":
			return failure.Usagef(nameTheProject + " Without it, --unassigned is for a project's long-running agent, and GET /workspaces/api/agents/me does not know this caller.")
		}
		if mine {
			active = "true"
			if assignee = strings.TrimSpace(rest.Text(me.Value, "name")); assignee == "" {
				return failure.Usagef("GET /workspaces/api/agents/me answered without the agent's name.")
			}
		}
	}
	order, free := "", ""
	if call.On("by-priority") {
		order = "priority"
	}
	if unassigned {
		free = "true"
	}
	answer, err := rest.Get(ctx, call, projects, "/projects/api/projects/"+rest.Segment(project)+"/work"+rest.Query(
		"archetype", upper(call, "archetype"), "status", upper(call, "status"), "parent", rest.Option(call, "parent"),
		"outcome", rest.Option(call, "outcome"), "tag", rest.Option(call, "tag"), "assignee", assignee,
		"unassigned", free, "active", active, "order", order, "limit", rest.Option(call, "limit")))
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) { table(call, rest.Objects(value, "entities")) })
}

const nameTheProject = "Name the project: --project <id, slug or name>."

func details(ctx context.Context, call *handwritten.Call) error {
	entity, err := rest.Get(ctx, call, projects, item(call))
	if err != nil {
		return err
	}
	comments, err := rest.Get(ctx, call, projects, item(call)+"/comments")
	if err != nil {
		return err
	}
	children, err := rest.Get(ctx, call, projects, item(call)+"/children")
	if err != nil {
		return err
	}
	closes, known, err := closed(ctx, call, entity.Value)
	if err != nil {
		return err
	}
	thread, below := entries(comments.Raw, "entries"), entries(children.Raw, "children")
	for i, one := range thread {
		var entry struct{ Comment json.RawMessage }
		_ = json.Unmarshal(one, &entry)
		thread[i] = entry.Comment
	}
	if !call.Line.JSON {
		show(call, entity.Value, objects(thread), objects(below), objects(closes), known)
		return nil
	}
	whole := struct {
		Entity     json.RawMessage    `json:"entity"`
		Comments   []json.RawMessage  `json:"comments"`
		Children   []json.RawMessage  `json:"children"`
		Supersedes *[]json.RawMessage `json:"supersedes,omitempty"`
	}{entity.Raw, thread, below, nil}
	if known {
		whole.Supersedes = &closes
	}
	return rest.Answer{Raw: rest.JSON(whole)}.Print(call, nil)
}

// entries are those of the list under the name, as they came.
func entries(raw json.RawMessage, name string) []json.RawMessage {
	var of map[string]json.RawMessage
	_ = json.Unmarshal(raw, &of)
	list := []json.RawMessage{}
	_ = json.Unmarshal(of[name], &list)
	return list
}

func objects(list []json.RawMessage) []entry {
	out := make([]entry, len(list))
	for i, raw := range list {
		out[i] = object(raw)
	}
	return out
}

// closed are the items naming this one as their supersededBy. A refusal is
// said on stderr, and the rest of the item is still shown.
func closed(ctx context.Context, call *handwritten.Call, entity any) (closes []json.RawMessage, known bool, err error) {
	project, id, qualified := rest.Text(entity, "projectId"), rest.Text(entity, "id"), rest.Text(entity, "qualifiedId")
	if project == "" || id == "" {
		return nil, false, nil
	}
	answer, err := rest.Get(ctx, call, projects, "/projects/api/projects/"+rest.Segment(project)+"/work"+
		rest.Query("supersededBy", cmp.Or(qualified, id)))
	var refused *failure.Error
	switch {
	case errors.As(err, &refused) && refused.Exit != failure.Usage:
		fmt.Fprintln(call.Err, safetext.Text("The items this one closes could not be read: "+err.Error()))
		return nil, false, nil
	case err != nil:
		return nil, false, err
	}
	return slices.DeleteFunc(entries(answer.Raw, "entities"), func(raw json.RawMessage) bool {
		by := rest.Text(object(raw), "supersededBy")
		return by == "" || by != id && by != qualified
	}), true, nil
}

func putPage(ctx context.Context, call *handwritten.Call) error {
	page := rest.Option(call, "page")
	body, err := call.Line.Body(call.In, call.Terminal)
	switch {
	case err != nil:
		return err
	case body == nil && page == "":
		return rest.SpecSchema(ctx, call, projects, http.MethodPost, specItem+"/dossier")
	case body == nil:
		return rest.SpecSchema(ctx, call, projects, http.MethodPut, specItem+"/dossier/{page}")
	}
	method, path := http.MethodPost, item(call)+"/dossier"
	if page != "" {
		method, path = http.MethodPut, path+"/"+rest.Segment(page)
	}
	answer, err := rest.Send(ctx, call, method, projects, path, body)
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) {
		written, _ := value.(entry)
		rest.Fields(call, written, "slug", "id", "title", "position", "version", "updatedAt")
	})
}

func showPitch(ctx context.Context, call *handwritten.Call) error {
	path := "/projects/api/pitches/" + rest.Segment(rest.Option(call, "pitch"))
	number := strings.ToLower(rest.Option(call, "number"))
	if number == "" {
		answer, err := rest.Get(ctx, call, projects, path)
		if err != nil {
			return err
		}
		return answer.Print(call, func(value any) {
			pitch, _ := value.(map[string]any)
			rest.Fields(call, pitch, "id", "title", "agent", "repositoryName", "route", "screenshot", "kind", "viewport",
				"colorScheme", "manifestVersion", "note", "archivedAt", "createdAt", "updatedAt")
			fmt.Fprintln(call.Out)
			rest.Table(call, rest.Objects(value, "versions"), "number", "htmlBytes", "note", "createdAt")
		})
	}
	if number != "latest" && (len(number) > 9 || number[0] == '0' || strings.Trim(number, "0123456789") != "") {
		return failure.Usagef("--number is a number from 1, or latest, not %s. Nothing was sent.", safetext.Line(number))
	}
	answer, err := rest.Get(ctx, call, projects, path+"/versions/"+number)
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) { rest.Lines(call, "", rest.Text(value, "html")) })
}
