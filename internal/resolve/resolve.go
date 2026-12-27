// Package resolve finds what a command line names: a project or a
// repository. An unknown name is a usage error, as in the Java CLI.
//
// Two things need no lookup. A service takes a work item's qualified id as it
// is. And no command reads a name from the current checkout.
package resolve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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

// Project is the slug of the project with this id, slug or name.
func Project(ctx context.Context, p *platform.Platform, wanted string) (string, error) {
	if wanted = strings.TrimSpace(wanted); wanted == "" {
		return "", failure.Usagef("Name the project: --project <id, slug or name>.")
	}
	all, err := answer.Get(ctx, p, "projects", "/projects/api/projects")
	if err != nil {
		return "", err
	}
	var found, known []string
	for _, entry := range all.Items("entries") {
		slug := entry.Text("project.slug")
		if slug == "" {
			continue
		}
		known = append(known, slug)
		if names(entry.At("project"), wanted, "slug", "name") {
			found = append(found, slug)
		}
	}
	if len(found) == 0 && IsUUID(wanted) { // the service knows its ids
		one, err := answer.Get(ctx, p, "projects", answer.Path("/projects/api/projects/{}", wanted))
		var refused *failure.Error
		if err != nil && (!errors.As(err, &refused) || refused.Status != http.StatusNotFound) {
			return "", err
		}
		if slug := one.Text("project.slug"); slug != "" {
			return slug, nil
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		return "", failure.Usagef("'%s' names more than one project: %s. Name it by its slug.", wanted, strings.Join(found, ", "))
	case len(known) == 0:
		return "", failure.Usagef("No project has the id, slug or name '%s'. There are no projects.", wanted)
	}
	return "", failure.Usagef("No project has the id, slug or name '%s'. Projects: %s.", wanted, strings.Join(known, ", "))
}

// Repository is the repository with this id or name. project is a slug.
func Repository(ctx context.Context, p *platform.Platform, project, wanted string) (*answer.Value, error) {
	if wanted = strings.TrimSpace(wanted); wanted == "" {
		return nil, noRepository
	}
	all, err := answer.Get(ctx, p, "githost", answer.Path("/githost/api/projects/{}/repositories", project))
	if err != nil {
		return nil, err
	}
	var found []*answer.Value
	for _, entry := range all.Items("entries") {
		if repository := entry.At("repository"); repository.Object() && names(repository, wanted, "id", "name") {
			found = append(found, repository)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, failure.Usagef("Project %s has no repository with the id or name '%s'. `qits repositories --project %s list`"+
			" shows them. The githost lists a repository up to a minute after it is made.", project, wanted, project)
	}
	return nil, failure.Usagef("'%s' names more than one repository of project %s: %s. Name it by id.", wanted, project, withIDs(found))
}

var noRepository = failure.Usagef("Name the repository: --repository <id or name>.")

// Both are the slug of the project and its repository. It asks nothing when one is not named.
func Both(ctx context.Context, p *platform.Platform, project, repository string) (string, *answer.Value, error) {
	if strings.TrimSpace(project) != "" && strings.TrimSpace(repository) == "" {
		return "", nil, noRepository
	}
	in, err := Project(ctx, p, project)
	if err != nil {
		return "", nil, err
	}
	found, err := Repository(ctx, p, in, repository)
	return in, found, err
}

func names(v *answer.Value, wanted string, fields ...string) bool {
	return slices.ContainsFunc(fields, func(field string) bool { return v.Text(field) == wanted })
}

func withIDs(found []*answer.Value) string {
	var out []string
	for _, v := range found {
		out = append(out, v.Text("name")+" (id "+v.Text("id")+")")
	}
	return strings.Join(out, ", ")
}

// Me is the calling agent: {id, kind, project, name, entityId}, where project
// is a slug and entityId a qualified id. Any other caller gets the service's 404.
func Me(ctx context.Context, p *platform.Platform) (*answer.Value, error) {
	return answer.Get(ctx, p, "workspaces", "/workspaces/api/agents/me")
}

// Held are the work items of one assignee in every project. query is that of
// GET /projects/api/work, with its "?". An answer that does not list them is an
// error: it never means that the assignee holds nothing.
func Held(ctx context.Context, p *platform.Platform, query string) (*answer.Value, error) {
	found, err := answer.Get(ctx, p, "projects", "/projects/api/work"+query)
	var refused *failure.Error
	switch {
	case errors.As(err, &refused) && (refused.Status == http.StatusNotFound || refused.Status == http.StatusMethodNotAllowed):
		return nil, &failure.Error{Exit: failure.Failed, Status: refused.Status, Message: fmt.Sprintf("The work of every project cannot be listed: "+
			"GET /projects/api/work answered HTTP %d, so qits-projects is older than this qits. What is held is not known; try again later.", refused.Status)}
	case err != nil:
		return nil, err
	case !found.At("entities").IsList():
		return nil, failure.Failedf("GET /projects/api/work answered without a list of items. What is held is not known.")
	}
	return found, nil
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// IsUUID says whether the text has the form of a uuid.
func IsUUID(text string) bool { return uuid.MatchString(strings.TrimSpace(text)) }
