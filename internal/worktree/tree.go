// Package worktree is `qits worktree`: the worktrees of a work item, for a
// project's long-running agent.
//
// The checkout is a clone of the wrapper with all its submodules. Its working
// tree is never written. Beside it:
//
//	worktrees/<qualified id>/<repository>     a worktree for each repository
//	worktrees/<qualified id>/.m2/repository   the item's own Maven repository
package worktree

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/repo"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const main = "refs/remotes/origin/main"

var (
	qualifiedID    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*-[0-9]+$`)
	projectSlug    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	repositoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	mavenPart      = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	commitHash     = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	repoLocal      = regexp.MustCompile(`-Dmaven\.repo\.local=(\S+)`)
)

// tree is one run of a command, and the folders it works in.
type tree struct {
	*handwritten.Call
	checkout string // the clone of the wrapper
	wrapper  string // its repository
	root     string // worktrees/
	failed   int    // steps
	declared []repo.Submodule
	inside   []string // what finish says of branches that went out inside another
}

// open refuses where the commands are turned off, before anything is read.
func open(ctx context.Context, call *handwritten.Call) (*tree, error) {
	env := call.Platform.Env
	if off := strings.TrimSpace(env["QITS_WORKTREE_COMMANDS"]); slices.Contains([]string{"false", "0", "off", "no"}, strings.ToLower(off)) {
		return nil, failure.Usagef("qits worktree is turned off here: QITS_WORKTREE_COMMANDS=%s. This container works items in per-ticket workspaces (the delivery desk, a refinement room); nothing was read or changed.", safetext.Line(off))
	}
	wrapper := strings.TrimSpace(env["QITS_WORKTREE_WRAPPER"])
	named := cmp.Or(call.Text("checkout"), strings.TrimSpace(env["QITS_WORKTREE_CHECKOUT"]))
	if named == "" && wrapper != "" {
		named = "/workspace/" + wrapper
	}
	if named == "" {
		return nil, failure.Usagef("Name the checkout the worktrees are made from: --checkout <wrapper clone>, or set QITS_WORKTREE_CHECKOUT.")
	}
	checkout, err := filepath.Abs(named)
	if err != nil {
		return nil, failure.Failedf("%v", err)
	}
	if !repo.Exists(checkout, ".git") {
		return nil, failure.Usagef("%s is not a clone of a wrapper: it has no .git.", safetext.Line(checkout))
	}
	t := &tree{Call: call, checkout: checkout, wrapper: cmp.Or(wrapper, filepath.Base(checkout)),
		root: filepath.Join(filepath.Dir(checkout), "worktrees")}
	if call.Text("checkout") != "" { // QITS_WORKTREE_WRAPPER names that of another checkout
		name, err := t.originName(ctx, checkout)
		if err != nil {
			return nil, err
		}
		t.wrapper = cmp.Or(name, filepath.Base(checkout))
	}
	return t, nil
}

// originName is the name of the repository that the clone's origin is, "" when that says none.
func (t *tree) originName(ctx context.Context, clone string) (string, error) {
	url, _, err := t.in(clone).Ask(ctx, "config", "--get", "remote.origin.url")
	url = strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	name := url[strings.LastIndexAny(url, "/:")+1:]
	if !repositoryName.MatchString(name) || strings.Contains(name, "..") {
		name = ""
	}
	return name, err
}

// ofProject turns to the checkout of the item's project, beside that of QITS_WORKTREE_CHECKOUT, when the item is of
// another project than that one. Whose that is says the name of its wrapper, <slug>-<slug>; without such a name, and
// with --checkout, the checkout stays. The worktrees of all projects are in one folder, so the local commands, which
// know no project, find them all the same.
func (t *tree) ofProject(ctx context.Context, project string) error {
	own := t.wrapper[:len(t.wrapper)/2]
	if t.Text("checkout") != "" || t.wrapper != own+"-"+own || project == own || !projectSlug.MatchString(project) {
		return nil
	}
	checkout := filepath.Join(filepath.Dir(t.checkout), project)
	if !repo.Exists(checkout, ".git") {
		return failure.Usagef("The item is of the project %s, and there is no checkout of it at %s: this container has that of %s. Nothing was changed. Name one with --checkout <wrapper clone>.",
			project, safetext.Line(checkout), own)
	}
	wrapper := project + "-" + project
	switch name, err := t.originName(ctx, checkout); {
	case err != nil:
		return err
	case name != wrapper:
		return failure.Usagef("The item is of the project %s, and %s is no checkout of its wrapper %s: its origin is %s. Nothing was changed. Name one with --checkout <wrapper clone>.",
			project, safetext.Line(checkout), wrapper, cmp.Or(name, "not known"))
	}
	t.checkout, t.wrapper = checkout, wrapper
	return nil
}

// misnamed refuses when the item's worktree of the wrapper is there under another name: git checks a branch out only
// once. A CLI from before qits-5421 took the name from QITS_WORKTREE_WRAPPER, also with --checkout.
func (t *tree) misnamed(ctx context.Context, item workItem) error {
	existing, err := t.existing(item.id)
	if err != nil {
		return err
	}
	common := func(dir string) (string, error) {
		at, _, err := t.in(dir).Ask(ctx, "rev-parse", "--path-format=absolute", "--git-common-dir")
		return at, err
	}
	for _, name := range existing {
		path := t.path(item.id, name)
		on, err := t.branch(ctx, path)
		if err != nil {
			return err
		}
		if name == t.wrapper || on != item.branch {
			continue
		}
		its, err := common(path)
		if err != nil {
			return err
		}
		wrappers, err := common(t.checkout)
		if err != nil {
			return err
		}
		if its != "" && repo.Same(its, wrappers) {
			return failure.Failedf("The item's worktree of %s is at %s, under the name of another repository. Nothing was changed. Move it, then try again: git -C %s worktree move %s %s",
				t.wrapper, safetext.Line(path), safetext.Line(t.checkout), safetext.Line(path), safetext.Line(t.path(item.id, t.wrapper)))
		}
	}
	return nil
}

func (t *tree) in(dir string) repo.Repo { return repo.Repo{Dir: dir, Env: t.Platform.Env} }

func (t *tree) path(id, repository string) string { return filepath.Join(t.root, id, repository) }

func (t *tree) maven(id string) string { return filepath.Join(t.root, id, ".m2", "repository") }

// step prints what a step is about, and what happened.
func (t *tree) step(what, format string, args ...any) {
	t.Printf("%-9s %s\n", what, fmt.Sprintf(format, args...))
}

// worktree prints the step of one worktree. One that fails does not end the
// command.
func (t *tree) worktree(id, repository string, do func() (string, error)) {
	said, err := do()
	if err != nil {
		t.failed++
		said = "failed: " + err.Error()
	}
	t.step("worktree", "%s  %s  %s", repository, t.path(id, repository), said)
}

// end is the exit code: 1 when a step failed.
func (t *tree) end() error {
	switch t.failed {
	case 0:
		return nil
	case 1:
		return failure.Failedf("One step failed; every other step was still done.")
	}
	return failure.Failedf("%d steps failed; every other step was still done.", t.failed)
}

// item is the id that the local commands find an item's folder by.
func (t *tree) item() (string, error) {
	id := t.Text("item")
	if !qualifiedID.MatchString(id) {
		return "", failure.Usagef("Name the item by its qualified id, like qits-123, not '%s'.", safetext.Line(id))
	}
	return id, nil
}

// repositories are those of --repo. Each becomes the name of a folder.
func (t *tree) repositories() ([]string, error) {
	var names []string
	for _, name := range t.Texts("repo") {
		if !repositoryName.MatchString(name) || strings.Contains(name, "..") {
			return nil, failure.Usagef("'%s' is not a repository name.", safetext.Line(name))
		}
		names = append(names, name)
	}
	return names, nil
}

// existing are the folders of the item's worktrees, by name.
func (t *tree) existing(id string) ([]string, error) {
	dir := filepath.Join(t.root, id)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, failure.Failedf("Cannot list %s: %v", safetext.Line(dir), err)
	}
	var names []string
	for _, entry := range entries {
		if info, err := os.Stat(filepath.Join(dir, entry.Name())); err == nil && info.IsDir() && entry.Name() != ".m2" {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// clone is the clone that a repository's worktrees are made from: the checkout,
// or the submodule with that name.
func (t *tree) clone(ctx context.Context, repository string) (string, error) {
	if repository == t.wrapper {
		return t.checkout, nil
	}
	if t.declared == nil {
		var err error
		if t.declared, err = t.in(t.checkout).Submodules(ctx); err != nil {
			return "", err
		}
	}
	find := func(is func(repo.Submodule) bool) string {
		if i := slices.IndexFunc(t.declared, is); i >= 0 {
			return t.declared[i].Path
		}
		return ""
	}
	path := cmp.Or(find(func(s repo.Submodule) bool { return s.Name == repository }),
		find(func(s repo.Submodule) bool { return s.Path == repository || strings.HasSuffix(s.Path, "/"+repository) }))
	if path == "" {
		return "", failure.Failedf("the wrapper's .gitmodules declares no submodule %s", repository)
	}
	clone := filepath.Join(t.checkout, path)
	if !strings.HasPrefix(clone, t.checkout+"/") || !repo.Exists(clone, ".git") {
		return "", failure.Failedf("the submodule %s is not checked out in %s", safetext.Line(path), safetext.Line(t.checkout))
	}
	return clone, nil
}

// create makes or finds the worktree on the branch, and says which.
func (t *tree) create(ctx context.Context, id, repository, branch string) (string, error) {
	path := t.path(id, repository)
	if repo.Exists(path) {
		on, err := t.branch(ctx, path)
		switch {
		case err != nil:
			return "", err
		case on == "":
			return "", failure.Failedf("%s is there and is not a worktree; move it away first", safetext.Line(path))
		case on != branch:
			return "", failure.Failedf("%s is a worktree on %s, not %s", safetext.Line(path), safetext.Line(on), branch)
		}
		return "reused, on " + branch, nil
	}
	clone, err := t.clone(ctx, repository)
	if err != nil {
		return "", err
	}
	git, remote := t.in(clone), "refs/remotes/origin/"+branch
	fetchMain := []string{"fetch", "-q", "--no-recurse-submodules", "origin", "+refs/heads/main:" + main}
	fetched, err := git.Try(ctx, fetchMain...)
	if err != nil {
		return "", err
	}
	for _, args := range [][]string{
		// A new item has no branch on origin yet, so this may fail.
		{"fetch", "-q", "--no-recurse-submodules", "origin", "+refs/heads/" + branch + ":" + remote},
		// git refuses the path of a worktree whose folder was removed by
		// hand. prune forgets only those.
		{"worktree", "prune"},
	} {
		if _, err := git.Try(ctx, args...); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return "", failure.Failedf("Cannot make %s: %v", safetext.Line(filepath.Dir(path)), err)
	}
	from := ""
	for _, source := range []struct {
		ref, name string
		add       []string
	}{
		{"refs/heads/" + branch, "the existing local branch", []string{path, branch}},
		{remote, "origin/" + branch, []string{"--track", "-b", branch, path, "origin/" + branch}},
		{main, "origin/main", []string{"--no-track", "-b", branch, path, main}},
	} {
		there, err := git.Has(ctx, source.ref)
		if err != nil {
			return "", err
		}
		if there {
			if _, err := git.Run(ctx, append([]string{"worktree", "add", "-q"}, source.add...)...); err != nil {
				return "", err
			}
			from = source.name
			break
		}
	}
	if from == "" {
		why := ""
		if !fetched.OK() {
			why = ": " + git.Failed(fetched, fetchMain...).Error()
		}
		return "", failure.Failedf("%s has no origin/main to start %s from%s", safetext.Line(clone), branch, why)
	}
	said := "created on " + branch + " from " + from
	if !fetched.OK() {
		said += " (the fetch of main failed, so origin/main may be behind)"
	}
	return said, nil
}

// own says whether the path is the top of a working tree of its own.
func (t *tree) own(ctx context.Context, path string) (bool, error) {
	top, inside, err := t.in(path).Ask(ctx, "rev-parse", "--show-toplevel")
	return inside && repo.Same(top, path), err
}

// branch is what the worktree is on, or "" when the path is none.
func (t *tree) branch(ctx context.Context, path string) (string, error) {
	if own, err := t.own(ctx, path); err != nil || !own {
		return "", err
	}
	branch, on, err := t.in(path).Ask(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil && !on {
		return "a detached HEAD", nil
	}
	return branch, err
}

func (t *tree) head(ctx context.Context, path string) (string, error) {
	head, _, err := t.in(path).Ask(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	return head, err
}

// remove takes the worktree away through the clone that made it. Git refuses
// one with changes, and that is the only guard: never pass --force.
func (t *tree) remove(ctx context.Context, id, repository string) (string, error) {
	path := t.path(id, repository)
	if !repo.Exists(path) {
		return "not there", nil
	}
	own, err := t.own(ctx, path)
	if err != nil {
		return "", err
	}
	common, there, err := t.in(path).Ask(ctx, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if !own || !there || common == "" {
		return "", failure.Failedf("%s is not a worktree; nothing was removed", safetext.Line(path))
	}
	if _, err := t.in(filepath.Dir(path)).Run(ctx, "--git-dir="+common, "worktree", "remove", path); err != nil {
		return "", err
	}
	return "removed", nil
}

// changes are the changed and the untracked files of the worktree. Ignored
// files are not among them.
func (t *tree) changes(ctx context.Context, path string) ([]string, error) {
	args := []string{"status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=dirty"}
	status, err := t.in(path).Try(ctx, args...)
	if err == nil && !status.OK() {
		err = t.in(path).Failed(status, args...)
	}
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, line := range repo.Lines(status.Out) {
		changed = append(changed, safetext.Line(line[min(3, len(line)):]))
	}
	return changed, nil
}

// localCommits are those that the clone's origin/main lacks, the newest first.
// An old origin/main only makes this longer, so it is what to ask the platform
// about, and not the answer.
func (t *tree) localCommits(ctx context.Context, path string) ([]string, error) {
	head, err := t.head(ctx, path)
	if err != nil || head == "" {
		return nil, err
	}
	args := []string{"rev-list", "HEAD"}
	there, err := t.in(path).Has(ctx, main)
	if err != nil {
		return nil, err
	}
	if there {
		args = append(args, "^"+main)
	}
	out, err := t.in(path).Run(ctx, args...)
	return repo.Lines(out), err
}

// onlyOnBranch are the commits on the local branch, the newest first, that
// neither the worktree's HEAD nor a remote-tracking ref has; none when there is
// no such branch. HEAD's own are localCommits.
func (t *tree) onlyOnBranch(ctx context.Context, path, branch string) ([]string, error) {
	if there, err := t.in(path).Has(ctx, branch); err != nil || !there {
		return nil, err
	}
	args := []string{"rev-list", branch, "--not", "--remotes"}
	switch head, err := t.head(ctx, path); {
	case err != nil:
		return nil, err
	case head != "":
		args = append(args, head)
	}
	out, err := t.in(path).Run(ctx, args...)
	return repo.Lines(out), err
}

// upTo are those of the commits below tip that the given one has in its
// history, itself too. known is false when the clone does not have the given
// one.
func (t *tree) upTo(ctx context.Context, path, tip string, commits []string, last string) (held []string, known bool, _ error) {
	if known, err := t.in(path).Has(ctx, last); err != nil || !known {
		return nil, false, err
	}
	out, err := t.in(path).Run(ctx, "rev-list", tip, "^"+last)
	if err != nil {
		return nil, true, err
	}
	after := repo.Lines(out)
	return slices.DeleteFunc(slices.Clone(commits), func(commit string) bool { return slices.Contains(after, commit) }), true, nil
}

// --- the item's Maven repository

func (t *tree) setUpMaven(id string) error {
	if err := os.MkdirAll(t.maven(id), 0o777); err != nil {
		return failure.Failedf("Cannot make %s: %v", safetext.Line(t.maven(id)), err)
	}
	t.step("maven", "%s", t.mavenFlags(id))
	return nil
}

// mavenFlags make a build write to the item's repository and also read the
// shared one: that of MAVEN_OPTS, else ~/.m2/repository.
func (t *tree) mavenFlags(id string) string {
	flags, env, shared := "-Dmaven.repo.local="+t.maven(id), t.Platform.Env, ""
	if found := repoLocal.FindStringSubmatch(env["MAVEN_OPTS"]); found != nil {
		shared = found[1]
	} else if env["HOME"] != "" {
		shared = filepath.Join(env["HOME"], ".m2", "repository")
	}
	if info, err := os.Stat(shared); err == nil && info.IsDir() {
		if absolute, err := filepath.Abs(shared); err == nil {
			flags += " -Dmaven.repo.local.tail=" + absolute
		}
	}
	return flags
}

// drop deletes one version of an artifact, or all, from the item's repository
// only. It returns the folder it deleted, or "".
func (t *tree) drop(id, coordinate string) (string, error) {
	parts := strings.Split(coordinate, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return "", failure.Usagef("Name the artifact as <groupId>:<artifactId>[:<version>], not '%s'.", safetext.Line(coordinate))
	}
	for _, part := range parts {
		if !mavenPart.MatchString(part) || strings.Contains(part, "..") {
			return "", failure.Usagef("'%s' is not a usable part of a Maven coordinate.", safetext.Line(part))
		}
	}
	parts[0] = strings.ReplaceAll(parts[0], ".", "/")
	target := filepath.Join(append([]string{t.maven(id)}, parts...)...)
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		return "", nil
	}
	if err := os.RemoveAll(target); err != nil {
		return "", failure.Failedf("Cannot delete %s: %v", safetext.Line(target), err)
	}
	return target, nil
}

// dropItem deletes the item's Maven repository, and its folder when nothing
// else is in it.
func (t *tree) dropItem(id string) error {
	dir := filepath.Join(t.root, id)
	if err := os.RemoveAll(filepath.Join(dir, ".m2")); err != nil {
		return failure.Failedf("Cannot delete %s: %v", safetext.Line(filepath.Join(dir, ".m2")), err)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
		if err := os.Remove(dir); err != nil {
			return failure.Failedf("Cannot remove %s: %v", safetext.Line(dir), err)
		}
	}
	return nil
}
