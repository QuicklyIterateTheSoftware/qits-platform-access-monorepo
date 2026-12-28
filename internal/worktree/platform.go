package worktree

import (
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
	id                  string // the qualified id
	branch              string // ticket/<id> or epic/<id>
	project, repository string // the slug and the name
	status, assignee    string
	holder              string // the assignee's id; "" for nobody and for an old name
	givenUp             []givenUp
}

// givenUp is one of the item's branches that is never released: the git host
// deleted it and keeps its last commit. That holds only while the branch is
// gone, for somebody may push it again.
type givenUp struct {
	repository, branch, commit, keptRef string
	at                                  time.Time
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
	item := workItem{id: work.Text("qualifiedId"), project: work.Text("projectSlug"),
		repository: work.Text("repositoryName"), status: work.Text("status"), assignee: work.Text("assignee"), holder: work.Text("assigneeId")}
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
	for _, row := range work.Items("givenUpBranches") {
		// What cannot be read settles nothing.
		at, err := time.Parse(time.RFC3339, row.Text("at"))
		if commit := row.Text("commit"); err == nil && commitHash.MatchString(commit) {
			item.givenUp = append(item.givenUp, givenUp{row.Text("repository"), row.Text("branch"), commit, row.Text("keptRef"), at})
		}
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
		Path:   answer.Path("/projects/api/work/{}", item.id),
		Header: http.Header{"Content-Type": {"application/merge-patch+json"}}}, body)
	if errors.As(err, &refused) && (refused.Code == platform.AssigneeChanged || refused.Code == platform.AssigneeHeld) {
		return failure.Failedf("Somebody else took %s first; nothing was made. `qits work details --entity %s` shows who holds it.", item.id, item.id)
	}
	if err != nil {
		return err
	}
	if now := after.Text("assigneeId"); now != "" && !strings.EqualFold(now, id) {
		return failure.Failedf("%s went to %s first; nothing was made.", item.id, safetext.Line(after.Text("assignee")))
	}
	t.step("assignee", "%s is now assigned to %s", item.id, safetext.Line(me))
	return nil
}

// idsOf finds the git host's id of a repository of the project by its name, ""
// for none. The platform is asked once, at the first name.
func (t *tree) idsOf(ctx context.Context, project string) func(string) (string, error) {
	var ids map[string]string
	return func(name string) (string, error) {
		if ids == nil {
			found, err := t.repositoryIDs(ctx, project)
			if err != nil {
				return "", err
			}
			ids = found
		}
		return ids[name], nil
	}
}

// repositoryIDs are the git host's ids of the project's repositories, by name.
func (t *tree) repositoryIDs(ctx context.Context, project string) (map[string]string, error) {
	all, err := t.get(ctx, "githost", "/githost/api/projects/{}/repositories", project)
	ids := map[string]string{}
	for _, entry := range all.Items("entries") {
		if name := entry.Text("repository.name"); name != "" {
			ids[name] = entry.Text("repository.id")
		}
	}
	return ids, err
}

func (t *tree) deliveries(ctx context.Context, item workItem) ([]*answer.Value, error) {
	found, err := answer.Get(ctx, t.Platform, "release", "/release/api/branch-deliveries"+
		answer.Query("branch", item.branch, "project", item.project))
	return found.Items("deliveries"), err
}

// named are the repositories the item names: its own, those that know its
// branch, and extra.
func (t *tree) named(ctx context.Context, item workItem, extra []string) ([]string, error) {
	names := []string{item.repository}
	deliveries, err := t.deliveries(ctx, item)
	for _, delivery := range deliveries {
		names = append(names, delivery.Text("repository"))
	}
	return slices.DeleteFunc(append(names, extra...), func(name string) bool { return strings.TrimSpace(name) == "" }), err
}

// byTime are the deliveries, the newest last. One without a readable time
// counts as the newest; of two alike the later stays the later.
func byTime(deliveries []*answer.Value) []*answer.Value {
	changed := func(v *answer.Value) time.Time {
		at, err := time.Parse(time.RFC3339, v.Text("changedAt"))
		if err != nil {
			return time.Unix(1<<40, 0)
		}
		return at
	}
	return slices.SortedStableFunc(slices.Values(deliveries), func(a, b *answer.Value) int { return changed(a).Compare(changed(b)) })
}

// branches are those of the git host, with the commit each stands at.
func (t *tree) branches(ctx context.Context, repositoryID string) (map[string]string, error) {
	found, err := t.get(ctx, "githost", "/githost/api/repositories/{}/branches", repositoryID)
	if err != nil {
		return nil, err
	}
	if !found.At("branches").IsList() {
		return nil, failure.Failedf("The git host answered without the branches of a repository.")
	}
	branches := map[string]string{}
	for _, branch := range found.Items("branches") {
		branches[branch.Text("name")] = branch.Text("sha")
	}
	return branches, nil
}

// branchThere says whether the git host has the branch.
func (t *tree) branchThere(ctx context.Context, repositoryID, branch string) (bool, error) {
	branches, err := t.branches(ctx, repositoryID)
	_, there := branches[branch]
	return there, err
}

// settled are the item's own branches that were given up and are still gone,
// by the git host's id of the repository.
func (t *tree) settled(ctx context.Context, item workItem, idOf func(string) (string, error)) (map[string]givenUp, error) {
	settled := map[string]givenUp{}
	for _, row := range item.givenUp {
		if row.branch != item.branch {
			continue // no worktree is on it
		}
		id, err := idOf(row.repository)
		if err != nil {
			return nil, err
		}
		if id == "" {
			continue
		}
		there, err := t.branchThere(ctx, id, row.branch)
		if err != nil {
			return nil, err
		}
		if !there {
			settled[id] = row
		}
	}
	return settled, nil
}

// settles says whether nothing was released of the branch since it was given
// up. A branch that was pushed again and released is gone too: that release
// deleted it.
func (g givenUp) settles(delivery *answer.Value) bool {
	if slices.Contains([]string{"PUSHED", "WITHDRAWN", "MOVED"}, delivery.Text("step")) {
		return true
	}
	at, err := time.Parse(time.RFC3339, delivery.Text("changedAt"))
	return err == nil && !at.After(g.at)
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
	if there, err := t.branchThere(ctx, repositoryID, branch); err != nil || !there {
		return nil, err
	}
	commits, err := answer.Get(ctx, t.Platform, "githost", answer.Path("/githost/api/repositories/{}/commits", repositoryID)+answer.Query("branch", branch))
	return hashes(commits), err
}

// carried are the commits that the release request brought in. The platform
// answers 404 when the request is not one of the repository that has the name
// now.
func (t *tree) carried(ctx context.Context, project, repository, request string) ([]string, error) {
	commits, err := answer.Get(ctx, t.Platform, "release", answer.Path("/release/api/repositories/{}/release-requests/{}/commits", repository, request)+
		answer.Query("project", project))
	return hashes(commits), err
}

// held are the commits that the platform has: on the branch, and in the release
// request that carried it, for a release deletes the branch.
func (t *tree) held(ctx context.Context, item workItem, repository, repositoryID string, delivery *answer.Value) ([]string, error) {
	held, err := t.unmerged(ctx, repositoryID, item.branch)
	if request := delivery.Text("qualifiedId"); err == nil && request != "" {
		var carried []string
		carried, err = t.carried(ctx, item.project, repository, request)
		held = append(held, carried...)
	}
	return held, err
}

// unfinished are the reasons why the item's worktrees must stay. It is what
// keeps `finish` from losing work, so what cannot be checked is a reason too.
// It notes in t.inside what went out inside another branch.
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
	idOf := t.idsOf(ctx, item.project)
	settled, err := t.settled(ctx, item, idOf)
	if err != nil {
		return nil, err
	}
	deliveries := map[string]*answer.Value{} // the newest of each name
	// left are withdrawn or moved on: their work may have gone out another
	// way, so they are done when nothing of the branch is off main.
	var left []*answer.Value
	notLive := func(d *answer.Value) string {
		return fmt.Sprintf("%s is %s in %s (%s), not LIVE", item.branch, safetext.Line(d.Text("step")),
			safetext.Line(d.Text("repository")), safetext.Line(d.Text("qualifiedId")))
	}
	// The platform keeps one delivery for each repository, its latest. So two of
	// one name are two repositories, one renamed since, and both must be done.
	// Nothing says then which of them the branch was given up in.
	named := map[string]int{}
	for _, delivery := range all {
		if delivery.Text("projectSlug") == item.project {
			named[delivery.Text("repository")]++
		}
	}
	for _, delivery := range byTime(all) {
		// A name says which repository only within a project.
		if slug := delivery.Text("projectSlug"); slug == "" || slug != item.project {
			if !dropped {
				add("%s has a delivery in %s, and the platform does not say that this is a repository of the item's project", item.branch, safetext.Line(delivery.Text("repository")))
			}
			continue
		}
		repository := delivery.Text("repository")
		deliveries[repository] = delivery
		var up givenUp
		isGivenUp := false
		if len(settled) > 0 && named[repository] == 1 {
			id, err := idOf(repository)
			if err != nil {
				return nil, err
			}
			up, isGivenUp = settled[id]
		}
		switch step := delivery.Text("step"); {
		case dropped || step == "LIVE" || isGivenUp && up.settles(delivery):
		case step == "WITHDRAWN" || step == "MOVED":
			left = append(left, delivery)
		case step == "PUSHED" && named[repository] == 1:
			id, err := idOf(repository)
			if err != nil {
				return nil, err
			}
			version, why, err := t.inAnother(ctx, item, repository, id, delivery, existing)
			if err != nil {
				return nil, err
			}
			if why != "" {
				add("%s: %s", notLive(delivery), why)
				continue
			}
			t.inside = append(t.inside, fmt.Sprintf("%s  %s went out inside another branch: %s has all its commits", repository, item.branch, version))
		default:
			add("%s", notLive(delivery))
		}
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
		delivery := deliveries[repository]
		// compared are those of the commits that the platform holds, and what to
		// say about a branch that was given up.
		compared := func(id, tip string, commits []string) (held []string, more string, _ error) {
			up, isGivenUp := settled[id]
			// A request that was withdrawn does not hold what came after the
			// commit that is kept.
			if !isGivenUp || dropped || delivery.Text("step") == "LIVE" {
				var err error
				if held, err = t.held(ctx, item, repository, id, delivery); err != nil {
					return nil, "", err
				}
			}
			if !isGivenUp {
				return held, "", nil
			}
			more = fmt.Sprintf(". The branch was given up at %s", short(up.commit))
			kept, known, err := t.upTo(ctx, path, tip, commits, up.commit)
			if !known { // the commit that is kept, in the clone
				more += fmt.Sprintf(", which the clone does not have, so nothing can be compared with it: `git -C %s fetch origin %s`, then try again", path, safetext.Line(up.keptRef))
			}
			return append(held, kept...), more, err
		}

		// The branch itself, when the worktree stands on something else.
		tip := "refs/heads/" + item.branch
		aside, err := t.onlyOnBranch(ctx, path, tip)
		if err != nil {
			return nil, err
		}
		if len(aside) > 0 {
			id, err := idOf(repository)
			if err != nil {
				return nil, err
			}
			var held []string
			more := ", and the project has no repository by that name to ask for them"
			if id != "" {
				held, more, err = compared(id, tip, aside)
				// The request is another repository's: it holds nothing of this one.
				var refused *failure.Error
				if err != nil && !(errors.As(err, &refused) && refused.Status == http.StatusNotFound) {
					return nil, err
				}
			}
			if !slices.Contains(held, aside[0]) {
				missing := without(aside, held)
				add("%s: the worktree does not stand on the local branch %s, which has %d commit(s) nobody else holds: %s%s", repository, item.branch, len(missing), summary(shortAll(missing)), more)
			}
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
		held, more, err := compared(id, "HEAD", local)
		if err != nil {
			return nil, err
		}
		_, isGivenUp := settled[id]
		if !slices.Contains(held, local[0]) { // the head
			missing := without(local, held)
			add("%s: %d commit(s) the platform does not hold on %s: %s%s", repository, len(missing), item.branch, summary(shortAll(missing)), more)
		} else if !dropped && !isGivenUp && delivery == nil {
			add("%s: %s carries commits and was never released (no release request knows it)", repository, item.branch)
		}
	}

	for _, delivery := range left {
		// A delivery keeps the name its repository had. After a rename nobody
		// has it, or another repository, whose branches say nothing here.
		repository, request := delivery.Text("repository"), delivery.Text("qualifiedId")
		id, err := idOf(repository)
		if err != nil {
			return nil, err
		}
		if id == "" {
			add("%s, and the project has no repository by that name now to check the branch against. After a rename or an archiving, look there yourself, then use `qits worktree remove`", notLive(delivery))
			continue
		}
		if request == "" {
			add("%s, and the platform names no release request to check the repository by", notLive(delivery))
			continue
		}
		var refused *failure.Error
		if _, err := t.carried(ctx, item.project, repository, request); errors.As(err, &refused) && refused.Status == http.StatusNotFound {
			add("%s, and the repository of that name now does not have the request, so it may be another one. Look at the branch yourself, then use `qits worktree remove`", notLive(delivery))
			continue
		} else if err != nil {
			return nil, err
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

func without(commits, held []string) []string {
	return slices.DeleteFunc(slices.Clone(commits), func(commit string) bool { return slices.Contains(held, commit) })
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
