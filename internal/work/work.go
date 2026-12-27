// Package work is `qits work` and its like, as far as no service generates
// them: hand-written until docs/commands.md's change of the service is there.
package work

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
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
func item(call *handwritten.Call) string { return answer.Path(root+"/{}", call.Text("entity")) }

func get(ctx context.Context, call *handwritten.Call, path string) (*answer.Value, error) {
	return rest.Send(ctx, call, http.MethodGet, projects, path, nil)
}

func list(ctx context.Context, call *handwritten.Call) error {
	project, assignee := call.Text("project"), call.Text("assignee")
	mine, unassigned := call.On("assigned-to-me"), call.On("unassigned")
	// The issues are read across all projects; the other archetypes of one.
	everywhere := project == "" && !mine && !unassigned && upper(call, "archetype") == "ISSUE"
	switch {
	case mine && assignee != "":
		return failure.Usagef("--assigned-to-me and --assignee exclude each other.")
	case mine && unassigned:
		return failure.Usagef("--assigned-to-me and --unassigned exclude each other.")
	case assignee != "" && unassigned:
		return failure.Usagef("--assignee and --unassigned exclude each other.")
	case project == "" && !mine && !unassigned && !everywhere:
		return failure.Usagef(nameTheProject)
	}
	active, holder := "", ""
	if mine || project == "" && !everywhere {
		me, err := resolve.Me(ctx, call.Platform)
		var refused *failure.Error
		switch {
		case mine && errors.As(err, &refused) && refused.Status == http.StatusNotFound:
			return failure.Usagef("--assigned-to-me is for a project's long-running agent; GET /workspaces/api/agents/me does not know this bearer.")
		case mine && err != nil:
			return err
		}
		project = cmp.Or(project, strings.TrimSpace(me.Text("project")))
		if mine {
			active, holder = "true", strings.TrimSpace(me.Text("id"))
		}
		switch {
		case mine && holder == "":
			return failure.Usagef("GET /workspaces/api/agents/me answered without the agent's id.")
		case mine && project == "":
			return failure.Usagef("GET /workspaces/api/agents/me answered without the agent's project.")
		case project == "":
			return failure.Usagef(nameTheProject + " Without it, --unassigned is for a project's long-running agent, and GET /workspaces/api/agents/me does not know this caller.")
		}
	}
	order, free := "", ""
	if call.On("by-priority") {
		order = "priority"
	}
	if unassigned {
		free = "true"
	}
	path := root
	if !everywhere {
		path = answer.Path("/projects/api/projects/{}/work", project)
	}
	found, err := get(ctx, call, path+answer.Query(
		"archetype", upper(call, "archetype"), "status", upper(call, "status"), "parent", call.Text("parent"),
		"outcome", call.Text("outcome"), "tag", call.Text("tag"), "assignee", assignee, "assigneeId", holder,
		"unassigned", free, "active", active, "order", order, "limit", call.Text("limit")))
	if err != nil {
		return err
	}
	rows := found.Items("entities")
	if err := call.Print(found, func() { table(call, rows) }); err != nil {
		return err
	}
	if found.True("truncated") {
		call.Warn("The list was cut at %d; more items match. Narrow it with --status or --project, or set --limit (at most 200).", len(rows))
	}
	return nil
}

const nameTheProject = "Name the project: --project <id, slug or name>. Only --archetype ISSUE lists all projects without it."

func upper(call *handwritten.Call, key string) string { return strings.ToUpper(call.Text(key)) }

func details(ctx context.Context, call *handwritten.Call) error {
	entity, err := get(ctx, call, item(call))
	if err != nil {
		return err
	}
	comments, err := get(ctx, call, item(call)+"/comments")
	if err != nil {
		return err
	}
	children, err := get(ctx, call, item(call)+"/children")
	if err != nil {
		return err
	}
	closes, known, err := closed(ctx, call, entity)
	if err != nil {
		return err
	}
	var thread []*answer.Value
	for _, entry := range comments.Items("entries") {
		if comment := entry.At("comment"); comment.Object() {
			thread = append(thread, comment)
		}
	}
	whole := &answer.Value{}
	whole.Set("entity", entity)
	whole.Set("comments", answer.List(thread))
	whole.Set("children", answer.List(children.Items("children")))
	if known {
		whole.Set("supersedes", answer.List(closes))
	}
	return call.Print(whole, func() { show(call, entity, thread, children.Items("children"), closes, known) })
}

// closed are the items naming this one as their supersededBy. A refusal is
// said on stderr, and the rest of the item is still shown.
func closed(ctx context.Context, call *handwritten.Call, entity *answer.Value) (closes []*answer.Value, known bool, err error) {
	project, id := entity.Text("projectSlug"), entity.Text("qualifiedId")
	if project == "" || id == "" {
		return nil, false, nil
	}
	found, err := get(ctx, call, answer.Path("/projects/api/projects/{}/work", project)+
		answer.Query("supersededBy", id))
	var refused *failure.Error
	switch {
	case errors.As(err, &refused) && refused.Exit != failure.Usage:
		fmt.Fprintln(call.Err, safetext.Text("The items this one closes could not be read: "+err.Error()))
		return nil, false, nil
	case err != nil:
		return nil, false, err
	}
	for _, i := range found.Items("entities") {
		if i.Text("supersededByQualifiedId") == id {
			closes = append(closes, i)
		}
	}
	return closes, true, nil
}

func putPage(ctx context.Context, call *handwritten.Call) error {
	page := call.Text("page")
	body, err := rest.Payload(call, false)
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
		method, path = http.MethodPut, path+answer.Path("/{}", page)
	}
	written, err := rest.Send(ctx, call, method, projects, path, body)
	if err != nil {
		return err
	}
	return call.Print(written, func() {
		rest.Fields(call, "slug", written.Text("slug"), "id", written.Text("id"), "title", written.Text("title"),
			"position", written.Text("position"), "version", written.Text("version"), "updated", written.Text("updatedAt"))
	})
}

func showPitch(ctx context.Context, call *handwritten.Call) error {
	path := answer.Path("/projects/api/pitches/{}", call.Text("pitch"))
	number := strings.ToLower(call.Text("number"))
	switch {
	case number == "":
		pitch, err := get(ctx, call, path)
		if err != nil {
			return err
		}
		return call.Print(pitch, func() { showPitchFields(call, pitch) })
	case number != "latest" && (len(number) > 9 || number[0] == '0' || strings.Trim(number, "0123456789") != ""):
		return failure.Usagef("--number is a number from 1, or latest, not %s. Nothing was sent.", safetext.Line(number))
	}
	version, err := get(ctx, call, path+"/versions/"+number)
	if err != nil {
		return err
	}
	return call.Print(version, func() { rest.Lines(call, "", version.Text("html")) })
}

func showPitchFields(call *handwritten.Call, p *answer.Value) {
	freeze := p.Text("kind") + ", " + p.Text("viewport")
	if scheme := p.Text("colorScheme"); scheme != "" {
		freeze += ", " + scheme
	}
	rest.Fields(call, "id", p.Text("id"), "title", p.Text("title"), "agent", p.Text("agent"), "repository", p.Text("repositoryName"),
		"route", p.Text("route"), "screenshot", p.Text("screenshot"), "freeze", freeze+", manifest "+p.Text("manifestVersion"),
		"?archived", p.Text("archivedAt"), "created", p.Text("createdAt"), "updated", p.Text("updatedAt"))
	if note := strings.TrimSpace(p.Text("note")); note != "" {
		fmt.Fprintln(call.Out, "Note:")
		rest.Lines(call, "  ", note)
	}
	fmt.Fprintln(call.Out, "Versions:")
	var rows [][]string
	for _, v := range p.Items("versions") {
		rows = append(rows, []string{v.Text("number"), v.Text("htmlBytes"), v.Text("note"), v.Text("createdAt")})
	}
	rest.Table(call, []string{"VERSION", "BYTES", "NOTE", "CREATED"}, rows)
}
