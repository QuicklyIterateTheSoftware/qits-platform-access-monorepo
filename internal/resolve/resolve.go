// Package resolve finds what a command line names: a project, a repository, a
// release request, a refinement room or a target. An unknown name is a usage
// error, as in the Java CLI.
//
// Two things need no lookup. A service takes a work item's qualified id as it
// is. And no command reads a name from the current checkout.
package resolve

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// The options that name a project and a repository, for commands that need them.
var (
	ProjectArg = index.Arg{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Required: true,
		Completes: "projects list", Description: "The project: its id, slug or name."}
	RepositoryArg = index.Arg{Key: "repository", Options: []string{"--repository"}, Type: "string", Label: "repository", Required: true,
		Completes: "repositories list", Description: "The repository: its id or name."}
)

// Optional is the argument for a command that also works without it.
func Optional(arg index.Arg) index.Arg {
	arg.Required = false
	return arg
}

// Project is the project with this id, slug or name.
func Project(ctx context.Context, p *platform.Platform, wanted string) (*answer.Value, error) {
	if wanted = strings.TrimSpace(wanted); wanted == "" {
		return nil, failure.Usagef("Name the project: --project <id, slug or name>.")
	}
	all, err := answer.Get(ctx, p, "projects", "/projects/api/projects")
	if err != nil {
		return nil, err
	}
	var found []*answer.Value
	var known []string
	for _, entry := range all.Items("entries") {
		project := entry.At("project")
		if !project.Object() {
			continue
		}
		known = append(known, Label(project))
		if names(project, wanted, "id", "slug", "name") {
			found = append(found, project)
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		return nil, failure.Usagef("'%s' names more than one project: %s. Name it by id.", wanted, withIDs(found, Label))
	case len(known) == 0:
		return nil, failure.Usagef("No project has the id, slug or name '%s'. There are no projects.", wanted)
	}
	return nil, failure.Usagef("No project has the id, slug or name '%s'. Projects: %s.", wanted, strings.Join(known, ", "))
}

// Label is the project's slug, else its name.
func Label(project *answer.Value) string {
	if slug := project.Text("slug"); slug != "" {
		return slug
	}
	return project.Text("name")
}

// Repository is the project's repository with this id or name.
func Repository(ctx context.Context, p *platform.Platform, project *answer.Value, wanted string) (*answer.Value, error) {
	if wanted = strings.TrimSpace(wanted); wanted == "" {
		return nil, noRepository
	}
	all, err := answer.Get(ctx, p, "githost", answer.Path("/githost/api/projects/{}/repositories", project.Text("id")))
	if err != nil {
		return nil, err
	}
	var found []*answer.Value
	for _, entry := range all.Items("entries") {
		if repository := entry.At("repository"); repository.Object() && names(repository, wanted, "id", "name") {
			found = append(found, repository)
		}
	}
	label := Label(project)
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, failure.Usagef("Project %s has no repository with the id or name '%s'. `qits repositories --project %s list`"+
			" shows them. The githost lists a repository up to a minute after it is made.", label, wanted, label)
	}
	return nil, failure.Usagef("'%s' names more than one repository of project %s: %s. Name it by id.", wanted, label,
		withIDs(found, func(r *answer.Value) string { return r.Text("name") }))
}

var noRepository = failure.Usagef("Name the repository: --repository <id or name>.")

// Both are the project and its repository. It asks nothing when one is not named.
func Both(ctx context.Context, p *platform.Platform, project, repository string) (*answer.Value, *answer.Value, error) {
	if strings.TrimSpace(project) != "" && strings.TrimSpace(repository) == "" {
		return nil, nil, noRepository
	}
	in, err := Project(ctx, p, project)
	if err != nil {
		return nil, nil, err
	}
	found, err := Repository(ctx, p, in, repository)
	return in, found, err
}

func names(v *answer.Value, wanted string, fields ...string) bool {
	return slices.ContainsFunc(fields, func(field string) bool { return v.Text(field) == wanted })
}

func withIDs(found []*answer.Value, label func(*answer.Value) string) string {
	var out []string
	for _, v := range found {
		out = append(out, label(v)+" (id "+v.Text("id")+")")
	}
	return strings.Join(out, ", ")
}

// Request is the repository's release request with this id
// (<repository>-rr-<n>), this uuid or this start of the uuid, in any state.
func Request(ctx context.Context, p *platform.Platform, project, repository *answer.Value, wanted string) (*answer.Value, error) {
	all, err := requests(ctx, p, repository, "all")
	if err != nil {
		return nil, err
	}
	name := repository.Text("name")
	wanted = strings.TrimSpace(wanted)
	var found []*answer.Value
	for _, r := range all {
		if id := r.Text("qualifiedId"); id != "" && strings.EqualFold(id, wanted) {
			return r, nil
		}
		if strings.HasPrefix(strings.ToLower(r.Text("id")), strings.ToLower(wanted)) {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, failure.Usagef("Repository %[1]s has no release request '%[2]s'. Give its id (%[1]s-rr-<n>), its uuid or the start of the uuid."+
			" `qits release-request --project %[3]s --repository %[1]s list --state all` shows them.", name, wanted, Label(project))
	}
	var which []string
	for _, r := range found {
		text := strings.TrimSpace(r.Text("qualifiedId") + " " + r.Text("id"))
		if state := r.Text("state"); state != "" {
			text += " (" + state + ")"
		}
		which = append(which, text)
	}
	return nil, failure.Usagef("'%s' is the start of more than one release request of %s: %s. Give its id or more of the uuid.",
		wanted, name, strings.Join(which, ", "))
}

// closed are the states of a request that takes no more branches.
var closed = []string{"RELEASED", "FINALIZED", "WITHDRAWN", "OBSOLETE"}

// Closed says whether the release request takes no more branches.
func Closed(request *answer.Value) bool {
	return slices.Contains(closed, strings.ToUpper(request.Text("state")))
}

// OpenRequest is the repository's only release request that takes branches.
func OpenRequest(ctx context.Context, p *platform.Platform, repository *answer.Value) (*answer.Value, error) {
	all, err := requests(ctx, p, repository, "")
	if err != nil {
		return nil, err
	}
	var open []*answer.Value
	var which []string
	for _, r := range all {
		if !Closed(r) {
			open = append(open, r)
			which = append(which, RequestLabel(r)+" ("+r.Text("state")+")")
		}
	}
	switch len(open) {
	case 1:
		return open[0], nil
	case 0:
		return nil, failure.Usagef("Repository %s has no open release request. Name one with --request.", repository.Text("name"))
	}
	return nil, failure.Usagef("Repository %s has more than one open release request: %s. Name one with --request.",
		repository.Text("name"), strings.Join(which, ", "))
}

// RequestLabel is the request's qualified id, else the start of its uuid.
func RequestLabel(request *answer.Value) string {
	if id := request.Text("qualifiedId"); id != "" {
		return id
	}
	id := request.Text("id")
	return id[:min(8, len(id))]
}

func requests(ctx context.Context, p *platform.Platform, repository *answer.Value, state string) ([]*answer.Value, error) {
	all, err := answer.Get(ctx, p, "release", answer.Path("/release/api/repositories/{}/release-requests", repository.Text("id"))+
		answer.Query("state", state))
	return all.Items("requests"), err
}

// Room is the id of the work item's open refinement room. tail ends the
// refusal: ", so it has no designs".
func Room(ctx context.Context, p *platform.Platform, item, tail string) (string, error) {
	room, err := answer.Get(ctx, p, "projects", answer.Path("/projects/api/work/{}/refinement", item))
	if err != nil {
		return "", err
	}
	id := room.Text("refinement.id")
	if id == "" {
		return "", failure.Failedf("No refinement is open for %s%s.", item, tail)
	}
	return id, nil
}

// Me is the calling agent: {id, kind, project, projectId, name, workId}. Any
// other caller gets the service's 404.
func Me(ctx context.Context, p *platform.Platform) (*answer.Value, error) {
	return answer.Get(ctx, p, "workspaces", "/workspaces/api/agents/me")
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// IsUUID says whether the text has the form of a uuid.
func IsUUID(text string) bool { return uuid.MatchString(strings.TrimSpace(text)) }

// Target is the id of the execution target with this name. An id is taken as
// it is.
func Target(ctx context.Context, p *platform.Platform, wanted string) (string, error) {
	if wanted = strings.TrimSpace(wanted); wanted == "" {
		return "", failure.Usagef("Name the target: its name or id (`qits targets list` shows it).")
	}
	if IsUUID(wanted) {
		return wanted, nil
	}
	all, err := answer.Get(ctx, p, "system", "/system/api/targets")
	if err != nil {
		return "", err
	}
	for _, target := range all.Elements() {
		if target.Text("name") == wanted {
			return target.Text("id"), nil
		}
	}
	return "", failure.Usagef("No target named '%s'.", wanted)
}
