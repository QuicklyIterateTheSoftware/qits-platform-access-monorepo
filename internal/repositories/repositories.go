// Package repositories is `qits repositories`.
package repositories

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func get(ctx context.Context, call *handwritten.Call, path string) (*answer.Value, error) {
	return answer.Get(ctx, call.Platform, "githost", path)
}

func clean(text string) string { return safetext.Line(text) }

func list(ctx context.Context, call *handwritten.Call) error {
	project, archived := call.Text("project"), call.On("archived")
	path, field, slug := "/githost/api/repository-records", "repositories", ""
	if call.On("all") {
		if project != "" {
			return failure.Usagef("Name a project or --all, not both.")
		}
	} else {
		found, err := resolve.Project(ctx, call.Platform, project)
		if err != nil {
			return err
		}
		path, field, slug = answer.Path("/githost/api/projects/{}/repositories", resolve.Address(found)), "entries", resolve.Label(found)
	}
	all, err := get(ctx, call, path)
	if err != nil {
		return err
	}
	hint := tokenHint(all, slug) // an archived one also needs the token
	if !archived {
		for _, name := range []string{"entries", "repositories"} { // an answer may have both
			if all.At(name) != nil {
				all.Keep(name, func(r *answer.Value) bool { return !r.True("archived") && !r.True("repository.archived") })
			}
		}
	}
	return call.Print(all, func() {
		headings, columns := []string{"NAME", "ARCHETYPE", "COMPONENT", "ID"}, []string{"repository.name", "repository.archetype", "repository.component", "repository.id"}
		none := "Project " + slug + " has no repositories."
		if call.On("all") {
			headings, columns = []string{"NAME", "ARCHETYPE", "DECLARED", "PROJECT", "ID"}, []string{"name", "archetype", "declared", "projectSlug", "id"}
			none = "There are no repositories."
		}
		if archived {
			headings, columns = append(headings, "ARCHIVED"), append(columns, strings.TrimSuffix(columns[0], "name")+"archived")
		}
		if len(all.Items(field)) == 0 {
			fmt.Fprintln(call.Out, none)
			return
		}
		table(call, headings, all.Items(field), columns...)
		for _, line := range hint {
			fmt.Fprintln(call.Out, line)
		}
	})
}

// projectRepository is the row of the project's own repository, or nil. all are
// the repositories of one project, so its name alone finds it.
func projectRepository(all *answer.Value) *answer.Value {
	name := all.Text("wrapper.repositoryName")
	for _, entry := range all.Items("entries") {
		r := entry.At("repository")
		// Without a name, as from a git host before 2026.1224.31924, it is the
		// one of this archetype: the git host finds it so too.
		if name != "" && r.Text("name") == name || name == "" && r.Text("archetype") == "PROJECT" {
			return r
		}
	}
	return nil
}

// stored has the column UNREADABLE only when a repository has the mark, so that
// it stands out.
func stored(call *handwritten.Call, all *answer.Value) {
	headings, columns := []string{"ID", "PROTECT DEFAULT BRANCH"}, []string{"id", "protectDefaultBranch"}
	repositories := all.Items("repositories")
	if len(repositories) == 0 {
		fmt.Fprintln(call.Err, "Nothing to show.")
		return
	}
	if slices.ContainsFunc(repositories, func(r *answer.Value) bool { return r.True("unreadable") }) {
		headings, columns = append(headings, "UNREADABLE"), append(columns, "unreadable")
	}
	table(call, headings, repositories, columns...)
}

// table shows a field of each value in each column; true and false are yes and no.
func table(call *handwritten.Call, headings []string, values []*answer.Value, columns ...string) {
	var rows [][]string
	for _, v := range values {
		var row []string
		for _, column := range columns {
			cell := v.Cell(column)
			switch cell {
			case "true", "false":
				cell = answer.YesNo(cell == "true")
			}
			row = append(row, cell)
		}
		rows = append(rows, row)
	}
	call.Table(headings, rows)
}
