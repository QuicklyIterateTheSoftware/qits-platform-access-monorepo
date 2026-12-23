package worktree

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// workItem is what the commands need of one.
type workItem struct {
	id, uuid            string
	branch              string // ticket/<id> or epic/<id>
	project, repository string // ids
	status, assignee    string
	holder              string // the assignee's id; "" for nobody and for an old name
}

func (t *tree) get(ctx context.Context, app, template string, values ...string) (*answer.Value, error) {
	return answer.Get(ctx, t.Platform, app, answer.Path(template, values...))
}

// workItem reads the item. Only a ticket and an epic have a branch.
func (t *tree) workItem(ctx context.Context) (workItem, error) {
	wanted := t.Text("item")
	work, err := t.get(ctx, "projects", "/projects/api/work/{}", wanted)
	if err != nil {
		return workItem{}, err
	}
	item := workItem{id: work.Text("qualifiedId"), uuid: work.Text("id"), project: work.Text("projectId"),
		repository: work.Text("repositoryId"), status: work.Text("status"), assignee: work.Text("assignee"), holder: work.Text("assigneeId")}
	if !qualifiedID.MatchString(item.id) {
		return item, failure.Failedf("The platform answered %s without a usable qualified id.", safetext.Line(wanted))
	}
	switch kind := work.Text("archetype"); kind {
	case "TICKET":
		item.branch = "ticket/" + item.id
	case "EPIC":
		item.branch = "epic/" + item.id
	default:
		return item, failure.Usagef("%s is a %s: only a ticket or an epic has a branch of its own, so take its epic instead.", item.id, safetext.Line(strings.ToLower(kind)))
	}
	return item, nil
}

// assign gives the item to the calling agent.
func (t *tree) assign(ctx context.Context, item workItem) error {
	caller, err := resolve.Me(ctx, t.Platform)
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
		return failure.Usagef("take assigns the item to a project's long-running agent, and GET /workspaces/api/agents/me does not know this caller. `qits worktree create` makes the worktrees without the assignment.")
	}
	if err != nil {
		return err
	}
	from := strings.TrimSpace(t.Text("from"))
	me, id := caller.Text("name"), strings.TrimSpace(caller.Text("id"))
	switch {
	case strings.TrimSpace(me) == "" || id == "":
		return failure.Failedf("GET /workspaces/api/agents/me answered without the agent's name or id.")
	case strings.EqualFold(item.holder, id):
		t.step("assignee", "%s is already assigned to %s", item.id, safetext.Line(me))
		return nil
	case (strings.TrimSpace(item.assignee) != "" || item.holder != "") && (from == "" || from != strings.TrimSpace(item.assignee)):
		other := safetext.Line(item.assignee)
		if item.assignee == me {
			other += " (somebody else of that name)"
		}
		if from != "" {
			return failure.Failedf("%s is assigned to %s now, not to %s; nothing was changed.", item.id, other, safetext.Line(from))
		}
		return failure.Failedf("%s is assigned to %s, not to %s; nothing was changed. Leave it to them, or ask them and then take it over with --from.", item.id, other, safetext.Line(me))
	}
	// The platform refuses it when somebody else has it by now.
	body := map[string]any{"assigneeType": "AGENT", "assigneeId": id, "expectedAssigneeId": nil}
	switch {
	case item.holder != "":
		body["expectedAssigneeId"] = item.holder
	case strings.TrimSpace(item.assignee) != "": // a name from before the ids
		delete(body, "expectedAssigneeId")
		body["expectedAssignee"] = item.assignee
	}
	after, err := answer.Call(ctx, t.Platform, platform.Request{App: "projects", Method: http.MethodPatch,
		Path:   answer.Path("/projects/api/work/{}", cmp.Or(item.uuid, item.id)),
		Header: http.Header{"Content-Type": {"application/merge-patch+json"}}}, body)
	if err != nil {
		return err
	}
	if now := after.Text("assigneeId"); now != "" && !strings.EqualFold(now, id) {
		return failure.Failedf("%s went to %s first; nothing was made.", item.id, safetext.Line(after.Text("assignee")))
	}
	t.step("assignee", "%s is now assigned to %s", item.id, safetext.Line(me))
	return nil
}

// projectRepositories are the names of the project's repositories by id.
func (t *tree) projectRepositories(ctx context.Context, project string) (map[string]string, error) {
	all, err := t.get(ctx, "githost", "/githost/api/projects/{}/repositories", project)
	names := map[string]string{}
	for _, entry := range all.Items("entries") {
		names[entry.Text("repository.id")] = entry.Text("repository.name")
	}
	return names, err
}

func (t *tree) deliveries(ctx context.Context, item workItem) ([]*answer.Value, error) {
	found, err := answer.Get(ctx, t.Platform, "release", "/release/api/branch-deliveries"+
		answer.Query("branch", item.branch, "project", item.project))
	return found.Items("deliveries"), err
}

// named are the repositories the item names: its own, those that know its
// branch, and extra.
func (t *tree) named(ctx context.Context, item workItem, extra []string) ([]string, error) {
	var names []string
	if item.repository != "" {
		all, err := t.projectRepositories(ctx, item.project)
		if err != nil {
			return nil, err
		}
		names = append(names, all[item.repository])
	}
	deliveries, err := t.deliveries(ctx, item)
	for _, delivery := range deliveries {
		names = append(names, delivery.Text("repository"))
	}
	return slices.DeleteFunc(append(names, extra...), func(name string) bool { return strings.TrimSpace(name) == "" }), err
}

// latest is the newest delivery for each repository, in the order they come. One
// without a readable time counts as the newest; of two alike the later wins.
func latest(deliveries []*answer.Value) []*answer.Value {
	changed := func(v *answer.Value) time.Time {
		at, err := time.Parse(time.RFC3339, v.Text("changedAt"))
		if err != nil {
			return time.Unix(1<<40, 0)
		}
		return at
	}
	var out []*answer.Value
	for _, delivery := range deliveries {
		i := slices.IndexFunc(out, func(known *answer.Value) bool { return known.Text("repository") == delivery.Text("repository") })
		if i < 0 {
			out = append(out, delivery)
		} else if !changed(delivery).Before(changed(out[i])) {
			out[i] = delivery
		}
	}
	return out
}

func hashes(of *answer.Value) (out []string) {
	for _, commit := range of.Items("commits") {
		out = append(out, commit.Text("hash"))
	}
	return out
}

// unmerged are the commits on the branch at the git host that its main lacks;
// none when the branch is gone.
func (t *tree) unmerged(ctx context.Context, repositoryID, branch string) ([]string, error) {
	branches, err := t.get(ctx, "githost", "/githost/api/repositories/{}/branches", repositoryID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(branches.Items("branches"), func(b *answer.Value) bool { return b.Text("name") == branch }) {
		return nil, nil
	}
	commits, err := answer.Get(ctx, t.Platform, "githost", answer.Path("/githost/api/repositories/{}/commits", repositoryID)+answer.Query("branch", branch))
	return hashes(commits), err
}

// held are the commits that the platform has: on the branch, and in the release
// request that carried it, for a release deletes the branch.
func (t *tree) held(ctx context.Context, repositoryID, branch string, delivery *answer.Value) ([]string, error) {
	held, err := t.unmerged(ctx, repositoryID, branch)
	if request := delivery.Text("requestId"); err == nil && request != "" {
		var carried *answer.Value
		carried, err = t.get(ctx, "release", "/release/api/repositories/{}/release-requests/{}/commits", repositoryID, request)
		held = append(held, hashes(carried)...)
	}
	return held, err
}

// unfinished are the reasons why the item's worktrees must stay. It is what
// keeps `finish` from losing work, so what cannot be checked is a reason too.
func (t *tree) unfinished(ctx context.Context, item workItem, existing []string) ([]string, error) {
	var reasons []string
	add := func(format string, args ...any) { reasons = append(reasons, fmt.Sprintf(format, args...)) }
	if !slices.Contains([]string{"VERIFIED", "DONE", "DROPPED"}, item.status) {
		add("%s is %s, not VERIFIED, DONE or DROPPED", item.id, safetext.Line(item.status))
	}
	dropped := item.status == "DROPPED"

	all, err := t.deliveries(ctx, item)
	if err != nil {
		return nil, err
	}
	deliveries := map[string]*answer.Value{}
	// left are withdrawn or moved on: their work may have gone out another
	// way, so they are done when nothing of the branch is off main.
	var left []*answer.Value
	notLive := func(d *answer.Value) string {
		return fmt.Sprintf("%s is %s in %s (%s), not LIVE", item.branch, safetext.Line(d.Text("step")),
			safetext.Line(d.Text("repository")), safetext.Line(d.Text("qualifiedId")))
	}
	for _, delivery := range latest(all) {
		deliveries[delivery.Text("repository")] = delivery
		switch step := delivery.Text("step"); {
		case dropped || step == "LIVE":
		case step == "WITHDRAWN" || step == "MOVED":
			left = append(left, delivery)
		default:
			add("%s", notLive(delivery))
		}
	}

	var ids map[string]string // of the project's repositories, by name
	idOf := func(name string) (string, error) {
		if ids == nil {
			names, err := t.projectRepositories(ctx, item.project)
			if err != nil {
				return "", err
			}
			ids = map[string]string{}
			for id, name := range names {
				ids[name] = id
			}
		}
		return ids[name], nil
	}

	for _, repository := range existing {
		path := t.path(item.id, repository)
		on, err := t.branch(ctx, path)
		if err != nil {
			return nil, err
		}
		if on == "" {
			add("%s: %s is not a worktree", repository, path)
			continue
		}
		changes, err := t.changes(ctx, path)
		if err != nil {
			return nil, err
		}
		if len(changes) > 0 {
			add("%s: uncommitted changes or untracked files: %s", repository, summary(changes))
		}
		local, err := t.localCommits(ctx, path)
		if err != nil {
			return nil, err
		}
		if len(local) == 0 {
			continue
		}
		if i := slices.IndexFunc(left, func(d *answer.Value) bool { return d.Text("repository") == repository }); i >= 0 {
			add("%s, and the worktree has %d commit(s) main lacks: %s", notLive(left[i]), len(local), summary(shortAll(local)))
			left = slices.Delete(left, i, i+1)
			continue
		}
		id, err := idOf(repository)
		if err != nil {
			return nil, err
		}
		if id == "" {
			add("%s: the project has no repository by that name, so its %d commit(s) cannot be checked against the platform", repository, len(local))
			continue
		}
		delivery := deliveries[repository]
		held, err := t.held(ctx, id, item.branch, delivery)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(held, local[0]) { // the head
			missing := slices.DeleteFunc(slices.Clone(local), func(commit string) bool { return slices.Contains(held, commit) })
			add("%s: %d commit(s) the platform does not hold on %s: %s", repository, len(missing), item.branch, summary(shortAll(missing)))
		} else if !dropped && delivery == nil {
			add("%s: %s carries commits and was never released (no release request knows it)", repository, item.branch)
		}
	}

	for _, delivery := range left {
		id := delivery.Text("repoId")
		if id == "" {
			if id, err = idOf(delivery.Text("repository")); err != nil {
				return nil, err
			}
		}
		if id == "" {
			add("%s, and the project has no repository by that name to check the branch against", notLive(delivery))
			continue
		}
		unmerged, err := t.unmerged(ctx, id, item.branch)
		if err != nil {
			return nil, err
		}
		if len(unmerged) > 0 {
			add("%s, and the branch still holds %d commit(s) main lacks: %s", notLive(delivery), len(unmerged), summary(shortAll(unmerged)))
		}
	}
	return reasons, nil
}

func short(commit string) string { return commit[:min(8, len(commit))] }

func shortAll(commits []string) []string {
	out := make([]string, len(commits))
	for i, commit := range commits {
		out[i] = short(commit)
	}
	return out
}

func summary(items []string) string {
	first := items[:min(3, len(items))]
	text := strings.Join(first, ", ")
	if more := len(items) - len(first); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}
