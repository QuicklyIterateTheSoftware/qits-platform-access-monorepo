// Package work is `qits work` and its like, as far as no service generates
// them: hand-written until docs/commands.md's change of the service is there.
package work

import (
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
	// Without a project, the issues and what the caller holds are read across
	// all projects; anything else of one.
	held := mine && project == ""
	issues := project == "" && !mine && !unassigned && upper(call, "archetype") == "ISSUE"
	switch {
	case mine && assignee != "":
		return failure.Usagef("--assigned-to-me and --assignee exclude each other.")
	case mine && unassigned:
		return failure.Usagef("--assigned-to-me and --unassigned exclude each other.")
	case assignee != "" && unassigned:
		return failure.Usagef("--assignee and --unassigned exclude each other.")
	case project == "" && !mine && !unassigned && !issues:
		return failure.Usagef(nameTheProject)
	}
	active, holder := "", ""
	if mine || project == "" && !issues {
		me, err := resolve.Me(ctx, call.Platform)
		var refused *failure.Error
		switch {
		case mine && errors.As(err, &refused) && refused.Status == http.StatusNotFound:
			return failure.Usagef("--assigned-to-me is for a project's long-running agent; GET /workspaces/api/agents/me does not know this bearer.")
		case mine && err != nil:
			return err
		}
		if mine {
			active, holder = "true", strings.TrimSpace(me.Text("id"))
		} else {
			project = strings.TrimSpace(me.Text("project"))
		}
		switch {
		case mine && holder == "":
			return failure.Usagef("GET /workspaces/api/agents/me answered without the agent's id.")
		case !mine && project == "":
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
	query := answer.Query(
		"archetype", upper(call, "archetype"), "status", upper(call, "status"), "parent", call.Text("parent"),
		"outcome", call.Text("outcome"), "tag", call.Text("tag"), "assignee", assignee, "assigneeId", holder,
		"unassigned", free, "active", active, "order", order, "limit", call.Text("limit"))
	var found *answer.Value
	var err error
	switch {
	case held:
		found, err = resolve.Held(ctx, call.Platform, query)
	case issues:
		found, err = get(ctx, call, root+query)
	default:
		found, err = get(ctx, call, answer.Path("/projects/api/projects/{}/work", project)+query)
	}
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

const nameTheProject = "Name the project: --project <id, slug or name>. Only --archetype ISSUE and --assigned-to-me list all projects without it."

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

// closed are the items of any project naming this one as their supersededBy.
// A refusal is said on stderr, and the rest of the item is still shown.
func closed(ctx context.Context, call *handwritten.Call, entity *answer.Value) (closes []*answer.Value, known bool, err error) {
	project, id := entity.Text("projectSlug"), entity.Text("qualifiedId")
	if project == "" || id == "" {
		return nil, false, nil
	}
	closes, err = closing(ctx, call, project, id)
	var refused *failure.Error
	switch {
	case errors.As(err, &refused) && refused.Exit != failure.Usage:
		fmt.Fprintln(call.Err, safetext.Text("The items this one closes could not be read: "+err.Error()))
		return nil, false, nil
	case err != nil:
		return nil, false, err
	}
	return closes, true, nil
}

// closing asks the item's own project first, then each other one: the service
// lists by project. One that cannot be read makes the whole answer unknown.
func closing(ctx context.Context, call *handwritten.Call, own, id string) (closes []*answer.Value, err error) {
	ask := func(project string) error {
		found, err := get(ctx, call, answer.Path("/projects/api/projects/{}/work", project)+answer.Query("supersededBy", id))
		for _, i := range found.Items("entities") {
			if i.Text("supersededByQualifiedId") == id {
				closes = append(closes, i)
			}
		}
		return err
	}
	if err := ask(own); err != nil {
		return nil, err
	}
	all, err := get(ctx, call, "/projects/api/projects")
	switch {
	case err != nil:
		return nil, err
	case !all.At("entries").IsList():
		return nil, failure.Failedf("GET /projects/api/projects answered without a list of projects.")
	}
	for _, entry := range all.Items("entries") {
		if slug := entry.Text("project.slug"); slug != "" && slug != own {
			if err := ask(slug); err != nil {
				return nil, err
			}
		}
	}
	return closes, nil
}

func listDossier(ctx context.Context, call *handwritten.Call) error {
	found, err := get(ctx, call, item(call)+"/dossier?includeBody=false")
	if err != nil {
		return err
	}
	pages := found.Items("pages")
	for _, p := range pages {
		p.Drop("body")
	}
	return call.Print(found, func() {
		var rows [][]string
		var largePages []*answer.Value
		for _, p := range pages {
			size := humanSize(p.Int("size"))
			if p.True("large") || p.Int("size") > largeAttachmentBytes {
				size += " [large]"
				largePages = append(largePages, p)
			}
			rows = append(rows, []string{
				p.Text("position"),
				p.Text("slug"),
				p.Text("title"),
				size,
				p.Text("version"),
				p.Text("updatedAt"),
			})
		}
		rest.Table(call, []string{"POSITION", "SLUG", "TITLE", "SIZE", "VERSION", "UPDATED AT"}, rows)
		if len(largePages) > 0 {
			entityID := call.Text("entity")
			fmt.Fprintln(call.Out)
			for _, p := range largePages {
				if attID := p.Text("attachmentId"); attID != "" {
					rest.Say(call, "Large page %s (%s): read with `qits work dossier get --entity %s --page %s` or download with `qits work attachments download --entity %s --attachment %s --output <file>`.",
						p.Text("slug"), humanSize(p.Int("size")), entityID, p.Text("slug"), entityID, attID)
				} else {
					rest.Say(call, "Large page %s (%s): read with `qits work dossier get --entity %s --page %s`.",
						p.Text("slug"), humanSize(p.Int("size")), entityID, p.Text("slug"))
				}
			}
		}
	})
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
