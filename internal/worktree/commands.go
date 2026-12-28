package worktree

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/repo"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	usedWrongly = "Used wrongly (an item that is not a ticket or an epic, no checkout), or turned off by QITS_WORKTREE_COMMANDS."
	usedLocally = "Used wrongly (an item that is not a qualified id, no checkout), or turned off by QITS_WORKTREE_COMMANDS."
)

// Groups are the texts of the group.
var Groups = map[string]index.Group{"worktree": {
	Summary: "An item's worktrees, for a project's long-running agent: made, found and removed by one command each.",
	Notes: []string{
		"Each worktree is <checkout parent>/worktrees/<qualified id>/<repository> on ticket/<qualified id> (epic/<qualified id> for an epic), made through the clone it belongs to: the checkout for the wrapper, the submodule .gitmodules names for any other repository. The checkout's working tree is never written.",
		"The checkout is --checkout, else QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>. The wrapper of --checkout is the repository that its origin names. Without --checkout, an item of another project has its worktrees made from that project's checkout beside it, <checkout parent>/<project>, whose wrapper is <project>-<project>; without a clone of that there, take and create refuse and change nothing.",
		"Off when QITS_WORKTREE_COMMANDS is false, 0, off or no: then every command here refuses with exit 2. The delivery desk and its refinement rooms run with it off.",
		"qits work update and qits work status never touch a worktree: these commands are the only ones that do.",
	},
}}

// Commands are the group's.
var Commands = []handwritten.Command{
	command("take", take, index.Command{
		Summary: "Takes an item: assigns it to you, then makes its worktrees and its own Maven repository.",
		Notes: []string{
			"The worktrees are the wrapper's, plus one for each repository the item names: its repository field, every repository its branch is already delivered in, and each --repo. A worktree that is already there on the item's branch is reused, so taking an item twice is harmless.",
			"stdout has one line per step: the assignment, each worktree with its path, and the Maven flags the item's builds take. A worktree that cannot be made is named with the reason and the others are still made.",
			"Your name is what GET /workspaces/api/agents/me answers, so take is for a long-running agent or a worker. An item somebody else holds is refused before anything is made, unless --from names them.",
			"--from takes the item over from its holder. Ask the holder first, unless a person told you to take it. The platform tells them that it is yours now. When the item has gone to somebody else in the meantime, nothing is changed.",
			"Where the item's branch was given up (`qits work branch give-up`) it makes no worktree and says so; `qits worktree create <item> --repo <repository>` makes one all the same.",
			"A new branch starts at origin/main, fetched first; a branch that is on origin already is tracked, and a local one is checked out as it is.",
		},
		Examples: []string{"qits worktree take qits-123", "qits worktree take qits-123 --repo qits-ci-service --repo qits-ci-frontend", "qits worktree take qits-123 --from developer"},
		ExitCodes: []string{"The item is yours and every worktree is there.",
			"The platform refused or cannot be reached, somebody holds the item whom --from does not name, or a worktree could not be made (every other one was still made).",
			"Used wrongly (an item that is not a ticket or an epic, a caller GET /workspaces/api/agents/me does not know, no checkout), or turned off by QITS_WORKTREE_COMMANDS."},
		Args: []index.Arg{repoOption("Another repository to make a worktree of, by name. Repeatable."),
			{Key: "from", Options: []string{"--from"}, Type: "string", Label: "holder", Description: "Take the item over from this holder: the assignee's name, as `qits work details` shows it."}},
	}),
	command("create", create, index.Command{
		Summary: "Makes an item's worktrees without taking it: the same worktrees and Maven repository as take.",
		Notes: []string{
			"With --repo, only those repositories (and the wrapper's, when it is not there yet). It is also the way to a worktree where the item's branch was given up: without --repo none is made there.",
			"stdout has one line per worktree and one for the Maven flags.",
		},
		Examples: []string{"qits worktree create qits-123", "qits worktree create qits-123 --repo qits-projects-service"},
		ExitCodes: []string{"Every worktree is there.",
			"The platform refused or cannot be reached, or a worktree could not be made (every other one was still made).", usedWrongly},
		Args: []index.Arg{repoOption("Only this repository (and the wrapper), by name. Repeatable.")},
	}),
	command("remove", remove, index.Command{
		Summary: "Removes an item's worktrees, each through the clone that made it (git worktree remove), which refuses one with changes.",
		Notes: []string{
			"With --repo, only those; without, every worktree the item has. The branches stay, and so does the item's Maven repository.",
			"Local only: it asks the platform nothing. finish is the one that checks pushes and releases.",
		},
		Examples: []string{"qits worktree remove qits-123 --repo qits-ci-service", "qits worktree remove qits-123"},
		ExitCodes: []string{"Every named worktree is gone.",
			"A worktree could not be removed (git refused it, for example over changes); every other one was still removed.", usedLocally},
		Args: []index.Arg{repoOption("Only this repository's worktree, by name. Repeatable.")},
	}),
	command("finish", finish, index.Command{
		Summary: "Finishes an item: removes every worktree it has and its Maven repository, once nothing would be lost and the work is done.",
		Notes: []string{
			"It refuses, removing nothing, while a worktree has uncommitted changes or untracked files, while a worktree has commits the platform does not hold (on the branch, or in the release request that carried it), while the item is not VERIFIED, DONE or DROPPED, or while a repository its branch is delivered in is not LIVE. A DROPPED item skips the delivery check, never the other two.",
			"Each repository is judged by the branch's latest delivery there. One whose latest request was withdrawn or moved the branch on counts as done when nothing of the branch is off that repository's main.",
			"A branch that was given up (`qits work branch give-up`) counts as done while it is gone at the git host, which keeps its last commit: the worktree may have that commit and all before it. Commits after it refuse. A branch that was pushed again is open work again.",
			"A branch that was merged into another one and went out with that (its delivery stays PUSHED) counts as done when the git host has deleted it, the repository has a worktree here, and the newest released version on main has every commit: the worktree's, the local branch's, and the one the branch was deleted at, which the event log keeps for 30 days. What cannot be checked refuses. This fetches main.",
			"stdout has one line per worktree removed, and one per branch that went out inside another; a refusal names every reason on stderr.",
			"It looks at the item's own branch in the clone too, also when the worktree stands on something else: a commit on it that no remote-tracking ref has, and the platform does not hold either, refuses.",
			"What is pushed is asked of the platform (GET /githost/api/repositories/{id}/commits), never of the worktree's remote-tracking refs, which may lag the git host.",
			"There is no --force: commit, wait for the push, or drop the item.",
		},
		Examples: []string{"qits worktree finish qits-123"},
		ExitCodes: []string{"Every worktree is gone, or the item had none.",
			"Refused (the reasons are named, nothing was removed), the platform refused or cannot be reached, or a worktree could not be removed.", usedWrongly},
	}),
	command("show", show, index.Command{
		Summary:   "Prints an item's worktrees, one line each with its path, its branch and its commit, and the Maven flags its builds take.",
		Notes:     []string{"Local only: it asks the platform nothing."},
		Examples:  []string{"qits worktree show qits-123"},
		ExitCodes: []string{"Done.", "Git cannot be run, or a folder cannot be read.", usedLocally},
	}),
	command("drop-artifact", dropArtifact, index.Command{
		Summary: "Deletes a stale artifact from an item's own Maven repository: one version, or every version when the coordinate names none, so the next build resolves it again.",
		Notes:   []string{"The shared Maven repository is never touched."},
		Examples: []string{"qits worktree drop-artifact qits-123 eu.wohlben.qits:qits-coding-agents:2026.1130.222625",
			"qits worktree drop-artifact qits-123 eu.wohlben.qits:qits-coding-agents"},
		ExitCodes: []string{"Deleted, or it was not there.", "It could not be deleted.",
			"Used wrongly (an item that is not a qualified id, a coordinate that is not <groupId>:<artifactId>[:<version>]), or turned off by QITS_WORKTREE_COMMANDS."},
		Args: []index.Arg{{Key: "coordinate", Type: "string", Position: 2, Required: true, Label: "coordinate", Description: "As Maven names it: <groupId>:<artifactId>[:<version>]."}},
	}),
}

func repoOption(description string) index.Arg {
	return index.Arg{Key: "repo", Options: []string{"--repo"}, Type: "array", Items: "string", Label: "repository", Description: description}
}

func command(name string, run func(context.Context, *tree) error, c index.Command) handwritten.Command {
	c.Command, c.NoOutput = "worktree "+name, true
	c.Args = append([]index.Arg{{Key: "item", Type: "string", Position: 1, Required: true, Label: "item", Description: "The item: its qualified id, like qits-123."}},
		append(c.Args, index.Arg{Key: "checkout", Options: []string{"--checkout"}, Type: "string", Label: "dir",
			Description: "The wrapper clone the worktrees are made from. Default: QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>."})...)
	return handwritten.Command{Command: c, NoMCP: "it works on a checkout on your machine", Behaves: handwritten.Local,
		Run: func(ctx context.Context, call *handwritten.Call) error {
			t, err := open(ctx, call)
			if err != nil {
				return err
			}
			return run(ctx, t)
		}}
}

func take(ctx context.Context, t *tree) error {
	extra, err := t.repositories()
	if err != nil {
		return err
	}
	item, err := t.workItem(ctx)
	if err == nil {
		err = t.ofProject(ctx, item.project)
	}
	if err == nil {
		err = t.misnamed(ctx, item)
	}
	if err != nil {
		return err
	}
	if err := t.assign(ctx, item); err != nil {
		return err
	}
	return t.makeAll(ctx, item, extra)
}

func create(ctx context.Context, t *tree) error {
	only, err := t.repositories()
	if err != nil {
		return err
	}
	item, err := t.workItem(ctx)
	if err == nil {
		err = t.ofProject(ctx, item.project)
	}
	if err == nil {
		err = t.misnamed(ctx, item)
	}
	if err != nil {
		return err
	}
	if len(only) == 0 {
		return t.makeAll(ctx, item, nil)
	}
	return t.make(ctx, item, only, only)
}

func (t *tree) makeAll(ctx context.Context, item workItem, extra []string) error {
	named, err := t.named(ctx, item, extra)
	if err != nil {
		return err
	}
	return t.make(ctx, item, named, nil)
}

// make makes the wrapper's worktree, then the others, then the Maven
// repository. Where the item's branch was given up a worktree would bring it
// back, so there it makes none that is not among the wanted.
func (t *tree) make(ctx context.Context, item workItem, repositories, wanted []string) error {
	ids := t.idsOf(ctx, item.project)
	settled, err := t.settled(ctx, item, ids)
	if err != nil {
		return err
	}
	var done []string
	for _, repository := range append([]string{t.wrapper}, repositories...) {
		if slices.Contains(done, repository) {
			continue
		}
		done = append(done, repository)
		if len(settled) > 0 && !slices.Contains(wanted, repository) && !repo.Exists(t.path(item.id, repository)) {
			id, err := ids(repository)
			if err != nil {
				return err
			}
			if up, is := settled[id]; is {
				t.step("worktree", "%s  not made: %s was given up there at %s. `qits worktree create %s --repo %s` makes one all the same",
					repository, item.branch, short(up.commit), item.id, repository)
				continue
			}
		}
		t.worktree(item.id, repository, func() (string, error) { return t.create(ctx, item.id, repository, item.branch) })
	}
	if err := t.setUpMaven(item.id); err != nil {
		t.failed++
		t.step("maven", "failed: %v", err)
	}
	return t.end()
}

func remove(ctx context.Context, t *tree) error {
	id, err := t.item()
	if err != nil {
		return err
	}
	targets, err := t.repositories()
	if err == nil && len(targets) == 0 {
		targets, err = t.existing(id)
	}
	if err != nil {
		return err
	}
	t.removeAll(ctx, id, targets)
	return t.end()
}

func (t *tree) removeAll(ctx context.Context, id string, repositories []string) {
	if len(repositories) == 0 {
		t.step("worktree", "none for %s under %s", id, t.root)
	}
	for _, repository := range repositories {
		t.worktree(id, repository, func() (string, error) { return t.remove(ctx, id, repository) })
	}
}

func finish(ctx context.Context, t *tree) error {
	item, err := t.workItem(ctx)
	if err != nil {
		return err
	}
	existing, err := t.existing(item.id)
	if err != nil {
		return err
	}
	reasons, err := t.unfinished(ctx, item, existing)
	if err != nil {
		return err
	}
	if len(reasons) > 0 {
		return failure.Failedf("Not finished, nothing was removed:\n- %s", strings.Join(reasons, "\n- "))
	}
	for _, said := range t.inside {
		t.step("released", "%s", said)
	}
	t.removeAll(ctx, item.id, existing)
	maven := filepath.Join(t.root, item.id, ".m2")
	had := repo.Exists(maven)
	if err := t.dropItem(item.id); err != nil {
		t.failed++
		t.step("maven", "failed: %v", err)
	} else if had {
		t.step("maven", "removed %s", maven)
	}
	return t.end()
}

func show(ctx context.Context, t *tree) error {
	id, err := t.item()
	if err != nil {
		return err
	}
	existing, err := t.existing(id)
	if err != nil {
		return err
	}
	if len(existing) == 0 {
		t.step("worktree", "none for %s under %s", id, t.root)
	}
	for _, repository := range existing {
		path := t.path(id, repository)
		said, err := t.branch(ctx, path)
		if err != nil {
			return err
		}
		if said == "" {
			said = "not a worktree"
		} else {
			head, err := t.head(ctx, path)
			if err != nil {
				return err
			}
			if said = safetext.Line(said); head != "" {
				said += " at " + short(head)
			}
		}
		t.step("worktree", "%s  %s  %s", repository, path, said)
	}
	if repo.Exists(t.maven(id)) {
		t.step("maven", "%s", t.mavenFlags(id))
	}
	return nil
}

func dropArtifact(_ context.Context, t *tree) error {
	id, err := t.item()
	if err != nil {
		return err
	}
	dropped, err := t.drop(id, t.Text("coordinate"))
	switch {
	case err != nil:
		return err
	case dropped == "":
		t.step("maven", "nothing to drop: %s is not in %s", safetext.Line(t.Text("coordinate")), t.maven(id))
	default:
		t.step("maven", "dropped %s", dropped)
	}
	return nil
}
