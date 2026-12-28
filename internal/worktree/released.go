package worktree

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

var releasedVersion = regexp.MustCompile(`^(\d{4})\.(\d{1,4})\.(\d{1,6})$`)

// inAnother is for a branch that no release request had: merged into another
// one it goes out with that, and its delivery stays PUSHED for ever. It
// returns the released version that has all of it, or why that is not known.
// What cannot be checked is a reason, for finish deletes the worktree then.
func (t *tree) inAnother(ctx context.Context, item workItem, repository, id string, delivery *answer.Value, existing []string) (version, why string, _ error) {
	if id == "" {
		return "", "the project has no repository by that name now", nil
	}
	branches, err := t.branches(ctx, id)
	if err != nil {
		return "", "", err
	}
	if _, there := branches[item.branch]; there {
		return "", "the git host still has the branch", nil
	}
	path := t.path(item.id, repository)
	if !slices.Contains(existing, repository) {
		return "", fmt.Sprintf("there is no worktree of it here to look for its commits in. If it went out inside another branch: `qits worktree create %s --repo %s`, then try again", item.id, safetext.Line(repository)), nil
	}
	if own, err := t.own(ctx, path); err != nil || !own {
		return "", "its folder here is not a worktree", err
	}
	git := t.in(path)
	fetch := []string{"fetch", "-q", "--no-recurse-submodules", "origin", "+refs/heads/main:" + main}
	fetched, err := git.Try(ctx, fetch...)
	if err != nil {
		return "", "", err
	}
	if !fetched.OK() {
		return "", "main cannot be fetched: " + git.Failed(fetched, fetch...).Error(), nil
	}
	// A mirror may be behind, and an origin may be another repository.
	if on, err := t.onMain(ctx, path, branches["main"]); err != nil || !on {
		return "", "the main that the worktree's origin has is not the one of the git host, or is behind it. Try again later", err
	}
	version, released, err := t.newestReleased(ctx, path)
	if err != nil {
		return "", "", err
	}
	if version == "" {
		return "", "its main has no released version", nil
	}
	lacks := func(tips ...string) (string, error) {
		out, err := git.Run(ctx, append([]string{"rev-list", "^" + released}, tips...)...)
		missing := strings.Fields(out)
		if err != nil || len(missing) == 0 {
			return "", err
		}
		return fmt.Sprintf("%d commit(s) of it are not in %s, the newest released version on main: %s", len(missing), version, summary(shortAll(missing))), nil
	}
	tips, local := []string{"HEAD"}, "refs/heads/"+item.branch
	if there, err := git.Has(ctx, local); err != nil {
		return "", "", err
	} else if there {
		tips = append(tips, local)
	}
	if why, err := lacks(tips...); err != nil || why != "" {
		return "", why, err
	}

	// Somebody may have pushed more from another clone.
	last, err := t.lastCommit(ctx, id, item.branch, delivery.Text("changedAt"))
	if err != nil {
		return "", "", err
	}
	if last == "" {
		return "", "the platform's event log, which keeps 30 days, does not say at which commit the branch was deleted. Look yourself whether its work is on main, then use `qits worktree remove`", nil
	}
	if there, err := git.Has(ctx, last); err != nil || !there {
		return "", fmt.Sprintf("its last commit %s is not on main", short(last)), err
	}
	if why, err := lacks(last); err != nil || why != "" {
		return "", why, err
	}
	return version, "", nil
}

// lastCommit is where the branch stood when it was deleted, by the event of
// the git host; "" when the log has none since the branch was pushed.
func (t *tree) lastCommit(ctx context.Context, repositoryID, branch, since string) (string, error) {
	if since == "" {
		return "", nil
	}
	page, err := t.get(ctx, "events", "/events/api/events?name=SCMDeleteBranch&attr=repoid={}&attr=branch={}&since={}&order=desc&limit=1", repositoryID, branch, since)
	if err != nil {
		return "", err
	}
	for _, event := range page.Items("events") {
		payload, err := answer.Parse([]byte(event.Text("payload")))
		if err != nil {
			return "", failure.Failedf("The event log answered with a deleted branch that cannot be read.")
		}
		if sha := payload.Text("sha"); payload.Text("repoId") == repositoryID && payload.Text("branch") == branch && commitHash.MatchString(sha) {
			return sha, nil
		}
	}
	return "", nil
}

// onMain says whether the clone's origin/main has the commit.
func (t *tree) onMain(ctx context.Context, path, commit string) (bool, error) {
	if !commitHash.MatchString(commit) {
		return false, nil
	}
	_, on, err := t.in(path).Ask(ctx, "merge-base", "--is-ancestor", commit, main)
	return on, err
}

// newestReleased is the newest version tag of the origin that is on main, and
// its commit. A release is on main only when it is live, and a commit can get
// there without one. The clone's own tags do not count: anybody can make one.
func (t *tree) newestReleased(ctx context.Context, path string) (version, commit string, _ error) {
	out, err := t.in(path).Run(ctx, "ls-remote", "--tags", "origin")
	if err != nil {
		return "", "", err
	}
	commits := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		// A tag with a message has a second line, after its own, with the commit.
		if commit, ref, ok := strings.Cut(line, "\t"); ok {
			commits[strings.TrimSuffix(strings.TrimPrefix(ref, "refs/tags/"), "^{}")] = commit
		}
	}
	var versions []string
	for name := range commits {
		if releasedVersion.MatchString(name) {
			versions = append(versions, name)
		}
	}
	slices.SortFunc(versions, func(a, b string) int { return slices.Compare(numbers(b), numbers(a)) })
	for _, version := range versions {
		if on, err := t.onMain(ctx, path, commits[version]); err != nil || on {
			return version, commits[version], err
		}
	}
	return "", "", nil
}

func numbers(version string) (out []int) {
	for _, part := range releasedVersion.FindStringSubmatch(version)[1:] {
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}
