// Package repositories is `qits repositories`.
package repositories

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func get(ctx context.Context, call *handwritten.Call, path string) (*answer.Value, error) {
	return answer.Get(ctx, call.Platform, "githost", path)
}

func send(ctx context.Context, call *handwritten.Call, method, path string, body any) (*answer.Value, error) {
	return answer.Call(ctx, call.Platform, platform.Request{App: "githost", Method: method, Path: path}, body)
}

// repository is the one that the line names.
func repository(ctx context.Context, call *handwritten.Call) (id, name string, err error) {
	_, found, err := resolve.Both(ctx, call.Platform, call.Text("project"), call.Text("repository"))
	return found.Text("id"), found.Text("name"), err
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
		path, field, slug = answer.Path("/githost/api/projects/{}/repositories", found.Text("id")), "entries", resolve.Label(found)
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
			headings, columns = []string{"NAME", "ARCHETYPE", "DECLARED", "PROJECT", "ID"}, []string{"name", "archetype", "declared", "projectId", "id"}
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

// made is the body that describes a new repository.
func made(call *handwritten.Call) map[string]string {
	body := map[string]string{"name": call.Text("name")}
	for _, key := range []string{"url", "component"} {
		if text := call.Text(key); text != "" {
			body[key] = text
		}
	}
	if archetype := call.Text("archetype"); archetype != "" {
		body["archetype"] = strings.ToUpper(archetype)
	}
	return body
}

func create(ctx context.Context, call *handwritten.Call) error {
	project, err := resolve.Project(ctx, call.Platform, call.Text("project"))
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, answer.Path("/githost/api/projects/{}/repositories", project.Text("id")), made(call))
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == http.StatusForbidden {
		return failure.Failedf("%v\nCreating a repository needs qits:admin or qits:agent. A 403 on an agent credential means the service has not been released with that role for this yet.", err)
	}
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		fmt.Fprintln(call.Out, "Repository "+clean(said.Text("repository.name")))
		rest.Given(call, "archetype", said.Text("repository.archetype"), "component", said.Text("repository.component"),
			"id", said.Text("repository.id"), "wrapper entry", said.Text("wrapperPath"))
	})
}

func restore(ctx context.Context, call *handwritten.Call) error {
	if original, archived := strings.CutPrefix(call.Text("name"), "archived_"); archived {
		return failure.Usagef("Name the repository by its original name, without archived_: --name %s.", original)
	}
	project, err := resolve.Project(ctx, call.Platform, call.Text("project"))
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, answer.Path("/githost/api/projects/{}/repositories/restore", project.Text("id")), made(call))
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		r := said
		if inner := said.At("repository"); inner.Object() {
			r = inner
		}
		fmt.Fprintf(call.Out, "Restored repository %s into the archive.\n", clean(r.Text("name")))
		rest.Given(call, "archived", answer.YesNo(r.True("archived")), "archetype", r.Text("archetype"), "component", r.Text("component"),
			"backup", r.Text("backupUrl"), "id", r.Text("id"))
	})
}

func remove(ctx context.Context, call *handwritten.Call) error {
	id, name, err := repository(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodDelete, answer.Path("/githost/api/repositories/{}", id), nil)
	if err != nil {
		return err
	}
	return call.Print(said, func() { fmt.Fprintf(call.Out, "Deleted repository %s.\n", clean(name)) })
}

func reconcile(ctx context.Context, call *handwritten.Call) error {
	project, err := resolve.Project(ctx, call.Platform, call.Text("project"))
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, answer.Path("/githost/api/projects/{}/repositories/reconcile", project.Text("id")), nil)
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		if len(said.Items("entries")) == 0 {
			fmt.Fprintln(call.Out, "The wrapper declares no repositories.")
			return
		}
		table(call, []string{"NAME", "OUTCOME", "ARCHETYPE", "PATH", "WARNING"}, said.Items("entries"), "name", "outcome", "archetype", "path", "warning")
	})
}

func archive(ctx context.Context, call *handwritten.Call) error {
	if call.On("purge") {
		return change(ctx, call, "archive", map[string]bool{"purge": true})
	}
	return change(ctx, call, "archive", nil)
}

func unarchive(ctx context.Context, call *handwritten.Call) error {
	return change(ctx, call, "unarchive", nil)
}

func change(ctx context.Context, call *handwritten.Call, verb string, body any) error {
	id, _, err := repository(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, answer.Path("/githost/api/repositories/{}/"+verb, id), body)
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		purged := ""
		if !said.At("purged").Null() {
			purged = answer.YesNo(said.True("purged"))
		}
		rest.Given(call, "outcome", said.Text("outcome"), "archived", answer.YesNo(said.True("archived")), "previous name", said.Text("previousName"),
			"name", said.Text("name"), "purged", purged, "removed packages", said.Text("removedPackages"), "branch", said.Text("branch"),
			"release request", said.Text("qualifiedId"), "detail", said.Text("detail"))
	})
}

func backupReset(ctx context.Context, call *handwritten.Call) error {
	id, name, err := repository(ctx, call)
	if err != nil {
		return err
	}
	// The service says itself who may do it: no general sentence before it.
	said, err := answer.Call(ctx, call.Platform, platform.Request{App: "githost", Method: http.MethodPost, Roles: []string{"qits:agent"},
		Path: answer.Path("/githost/api/repositories/{}/backup-reset", id)}, map[string]string{"reason": call.Text("reason")})
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		before := said.Text("twinShaBefore")
		if before == "" {
			before = "(none)"
		}
		rest.Given(call, "repository", name, "kind", said.Text("kind"), "twin main", before+" -> "+said.Text("pushedSha"),
			"decided by", said.Text("decidedBy"), "reason", said.Text("reason"))
	})
}

// history reads something of the repository's history. When the githost cut
// the answer, cut says so on stderr.
func history(ctx context.Context, call *handwritten.Call, path string, show func(*answer.Value), cut func(*answer.Value) string) error {
	id, _, err := repository(ctx, call)
	if err != nil {
		return err
	}
	said, err := get(ctx, call, answer.Path("/githost/api/repositories/{}", id)+path)
	if err != nil {
		return err
	}
	err = call.Print(said, func() { show(said) })
	if said.True("truncated") && cut != nil {
		fmt.Fprintln(call.Err, cut(said))
	}
	return err
}

// orNone is the table of the values, or a sentence when there are none.
func orNone(call *handwritten.Call, none string, headings []string, values []*answer.Value, columns ...string) {
	if len(values) == 0 {
		fmt.Fprintln(call.Out, none)
		return
	}
	table(call, headings, values, columns...)
}

func branches(ctx context.Context, call *handwritten.Call) error {
	return history(ctx, call, "/branches", func(said *answer.Value) {
		orNone(call, "The repository has no branches.", []string{"BRANCH", "PARENT", "AHEAD", "BEHIND", "CLEANUP"}, said.Items("branches"),
			"name", "parent", "ahead", "behind", "canCleanup")
	}, nil)
}

func commits(ctx context.Context, call *handwritten.Call) error {
	return history(ctx, call, "/commits"+answer.Query("branch", call.Text("branch")), func(said *answer.Value) {
		if len(said.Items("commits")) == 0 {
			fmt.Fprintln(call.Out, "The branch has no commits of its own.")
			return
		}
		var rows [][]string
		for _, c := range said.Items("commits") {
			rows = append(rows, []string{c.Cell("shortHash"), c.Cell("date"), c.Cell("author"), fmt.Sprint(len(c.Items("files"))), c.Cell("message")})
		}
		call.Table([]string{"COMMIT", "DATE", "AUTHOR", "FILES", "SUBJECT"}, rows)
	}, func(said *answer.Value) string {
		return fmt.Sprintf("The githost cut the list at %d commits: older commits of the branch are not shown.", len(said.Items("commits")))
	})
}

func commitChanges(ctx context.Context, call *handwritten.Call) error {
	path := answer.Path("/commits/{}/changes", call.Text("commit")) + answer.Query("parent", call.Text("parent"))
	return history(ctx, call, path, func(said *answer.Value) {
		orNone(call, "The commit changed no files.", []string{"CHANGE", "PATH", "OLD PATH"}, said.Items("files"), "changeType", "path", "oldPath")
	}, func(said *answer.Value) string {
		return fmt.Sprintf("The githost cut the list at %d of %d files.", len(said.Items("files")), said.Int("total"))
	})
}

func commitDiff(ctx context.Context, call *handwritten.Call) error {
	path := answer.Path("/commits/{}/diff", call.Text("commit")) + answer.Query("path", call.Text("path"), "parent", call.Text("parent"))
	return history(ctx, call, path, func(said *answer.Value) {
		fmt.Fprintf(call.Out, "%s %s\n", clean(said.Text("changeType")), clean(said.Text("path")))
		for line := range strings.Lines(said.Text("diff")) {
			fmt.Fprintln(call.Out, safetext.Text(strings.TrimRight(line, "\r\n"))) // a tab stays one
		}
	}, func(*answer.Value) string { return "The diff is over 1 MiB, so the githost sent no text." })
}

func commitSubjects(ctx context.Context, call *handwritten.Call) error {
	path := "/commit-subjects" + answer.Query("branch", call.Text("branch"), "limit", call.Text("limit"))
	return history(ctx, call, path, func(said *answer.Value) {
		// Each further count is a kind of subject; the service decides which.
		counts := map[string]int64{}
		for _, name := range said.At("counts").Names() {
			if name != "total" && name != "nonComplying" {
				counts[name] = said.Int("counts." + name)
			}
		}
		kinds := slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
			if counts[a] != counts[b] {
				return int(counts[b] - counts[a])
			}
			return strings.Compare(a, b)
		})
		for i, kind := range kinds {
			kinds[i] = fmt.Sprintf("%d %s", counts[kind], clean(kind))
		}
		text := ""
		if len(kinds) > 0 {
			text = ": " + strings.Join(kinds, ", ")
		}
		fmt.Fprintf(call.Out, "branch %s: %d non-complying of %d%s\n", clean(said.Text("branch")), said.Int("counts.nonComplying"), said.Int("counts.total"), text)
		if wrong := said.Items("nonComplying"); len(wrong) > 0 {
			fmt.Fprintln(call.Out)
			table(call, []string{"COMMIT", "AUTHOR", "SUBJECT"}, wrong, "shortHash", "authorName", "subject")
		}
	}, nil)
}

func loc(ctx context.Context, call *handwritten.Call) error {
	if call.Text("project") != "" {
		return failure.Usagef("loc lists every project's repositories: leave --project out.")
	}
	said, err := get(ctx, call, "/githost/api/loc")
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		if len(said.Items("entries")) == 0 {
			fmt.Fprintln(call.Out, "The githost counts no repository.")
			return
		}
		names := map[string]string{}
		all, _ := get(ctx, call, "/githost/api/repository-records") // without it the ids are shown
		for _, r := range all.Items("repositories") {
			names[r.Text("id")] = r.Text("name")
		}
		var rows [][]string
		for _, e := range said.Items("entries") {
			id := e.Text("repositoryId")
			if name := names[id]; name != "" {
				id = name
			}
			commit := e.Cell("commitSha")
			row := []string{answer.Line(id), e.Cell("status"), commit[:min(12, len(commit))]}
			if len(e.Items("languages")) == 0 {
				rows = append(rows, append(row, "-", "-", "-", "-"))
			}
			for _, l := range e.Items("languages") {
				rows = append(rows, append(slices.Clone(row), l.Cell("language"), l.Cell("category"), fmt.Sprint(l.Int("mainLines")), fmt.Sprint(l.Int("testLines"))))
			}
		}
		call.Table([]string{"REPOSITORY", "STATUS", "COMMIT", "LANGUAGE", "CATEGORY", "MAIN", "TEST"}, rows)
	})
}
