package checkout

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/gitconfig"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/repo"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// origin is what the checkout's origin says.
type origin struct {
	url     string
	name    string // of the repository
	project string // "" when the origin does not name it
	parent  string // the origin without its last part, "https://host/git/project/": where the siblings are
}

// originOf reads the origin. /git/<project>/<repository> names the repository;
// /git/<repository id> is the git host's storage and names nothing.
func originOf(ctx context.Context, in repo.Repo, stated string) (origin, error) {
	at, err := in.Run(ctx, "remote", "get-url", "origin")
	if err != nil {
		return origin{}, err
	}
	if at == "" {
		return origin{}, failure.Usagef("The checkout at %s has no origin to follow.", in.Dir)
	}
	o := origin{url: at, name: stated, parent: parentOf(at)}
	path := at
	if _, rest, ok := strings.Cut(path, "://"); ok {
		_, path, _ = strings.Cut(rest, "/")
	}
	path, _, _ = strings.Cut(path, "?")
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' })
	if n := len(parts); n >= 3 && parts[n-3] == "git" && parts[n-2] != "git" && parts[n-1] != "git" {
		o.project = parts[n-2]
		if o.name == "" {
			o.name = parts[n-1]
		}
	}
	if o.name == "" {
		return o, failure.Usagef("Cannot tell which repository the checkout at %s is from its origin %s. An origin of the form /git/<project id>/<repository> names it; /git/<repository id> is the git host's internal storage scheme and names nothing. Pass --repository <name>.", in.Dir, safetext.Line(at))
	}
	return o, nil
}

// parentOf is the URL up to its last part. It never ends inside the host, so
// what is put behind it cannot name another one.
func parentOf(url string) string {
	url = strings.TrimRight(url, "/")
	path := 0
	if at := strings.Index(url, "://"); at >= 0 {
		path = at + len("://")
	}
	cut := strings.LastIndex(url[path:], "/")
	if cut < 0 && path == 0 {
		cut = strings.LastIndex(url, ":") // git@host:repository
	}
	if cut < 0 {
		return url + "/"
	}
	return url[:path+cut+1]
}

// sibling is where the submodule is on the origin's own host: beside the
// origin, by the last part of its URL. The rest of the URL is not followed: a
// relative one with enough "../" names any host. Without a URL it is the name.
func (o origin) sibling(url, name string) string {
	url = strings.TrimRight(strings.TrimSpace(url), "/")
	if url == "" {
		url = name
	}
	return o.parent + url[strings.LastIndexAny(url, "/:")+1:]
}

// requireHelper refuses at the start when Git has no login for the origin's
// host, and not at the first release, days later. A local origin needs none.
func requireHelper(ctx context.Context, in repo.Repo, o origin) error {
	host, err := gitconfig.Origin(o.url)
	if err != nil {
		return nil
	}
	helper, _, err := in.Ask(ctx, "config", "--get-urlmatch", "credential.helper", o.url)
	if err == nil && helper == "" {
		err = failure.Usagef("Git has no credential helper for %s, so a fetch would ask for a password. Run `qits git-login` first.", host)
	}
	return err
}

// held is a checkout that is kept at a release: the root detached at the tag,
// and every submodule, at any depth, detached at the commit that its parent
// recorded. It never stashes, resets or forces.
type held struct {
	repo.Repo
	origin     origin
	submodules bool
	note       func(string, ...any)
}

// hold brings the checkout to the version, and says whether it moved anything.
func (h *held) hold(ctx context.Context, version string) (bool, error) {
	head, err := h.Run(ctx, "rev-parse", "HEAD")
	if err != nil {
		return false, err
	}
	// The tag alone: a branch moves on.
	tag := "refs/tags/" + version
	if _, err := h.Run(ctx, remote("fetch", "--no-recurse-submodules", h.origin.url, tag+":"+tag)...); err != nil {
		return false, err
	}
	target, _, err := h.Ask(ctx, "rev-parse", "--verify", tag+"^{commit}")
	if err != nil {
		return false, err
	}
	shown, there := safetext.Line(version), target == head
	if there {
		current := true
		if h.submodules {
			if current, err = h.atGitlinks(ctx, h.Dir, 1); err != nil {
				return false, err
			}
		}
		if current {
			h.note("already at %s (%s)", shown, head)
			return false, nil
		}
	}
	if err := h.refuseChanges(ctx, version, target); err != nil {
		return false, err
	}
	if !there {
		if _, err := h.Run(ctx, "checkout", "--detach", "--no-overwrite-ignore", version); err != nil {
			return false, err
		}
		if head, err = h.Run(ctx, "rev-parse", "HEAD"); err != nil {
			return false, err
		}
		h.note("at %s (%s)", shown, head)
	}
	if h.submodules {
		if err := h.moveSubmodules(ctx); err != nil {
			return false, err
		}
		if there {
			h.note("the submodules of %s are at the commits it recorded", shown)
		}
	}
	return true, nil
}

// refuseChanges names every path where a move to the target would lose
// somebody's work: a tracked change, a commit that no branch or tag holds, or
// an untracked file where the target has one. Git itself refuses the last, but
// only when the root has moved already, and it overwrites a file that is ignored.
//
// Each repository is asked by itself, without its submodules. Asked together,
// git reports a submodule that is only at another commit, or `ignore = all`
// hides one with real changes.
func (h *held) refuseChanges(ctx context.Context, version, target string) error {
	changes, err := trackedChanges(ctx, h.Repo)
	if err != nil {
		return err
	}
	var found []string
	for _, path := range changes {
		found = append(found, safetext.Line(path)+" (a tracked change)")
	}
	if held, err := isHeld(ctx, h.Repo); err != nil {
		return err
	} else if !held {
		found = append(found, "HEAD (a commit that no branch or tag holds)")
	}
	if h.submodules {
		if found, err = h.changesBelow(ctx, h.Dir, "", 1, found); err != nil {
			return err
		}
	}
	if found, err = h.inTheWay(ctx, h.Dir, "", target, 1, found); err != nil {
		return err
	}
	if len(found) > 0 {
		return failure.Failedf("The checkout at %s has local changes, so nothing was touched: %s. Commit or remove them, or put a branch on such a commit, and it follows %s again.", h.Dir, strings.Join(found, "; "), safetext.Line(version))
	}
	return nil
}

func (h *held) in(dir string) repo.Repo { return repo.Repo{Dir: dir, Env: h.Env} }

func (h *held) changesBelow(ctx context.Context, dir, prefix string, depth int, found []string) ([]string, error) {
	declared, err := h.initialised(ctx, dir, depth)
	if err != nil {
		return nil, err
	}
	for _, sub := range declared {
		inside, name := h.in(filepath.Join(dir, sub.Path)), prefix+sub.Path
		changes, err := trackedChanges(ctx, inside)
		if err != nil {
			return nil, err
		}
		if len(changes) > 0 {
			found = append(found, safetext.Line(name)+" (changes in the submodule)")
		} else if lost, err := h.unheld(ctx, dir, sub.Path, inside); err != nil {
			return nil, err
		} else if lost {
			found = append(found, safetext.Line(name)+" (a commit in the submodule that no branch or tag holds)")
		}
		if found, err = h.changesBelow(ctx, inside.Dir, name+"/", depth+1, found); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// unheld says whether the submodule's commit would be lost. The one that its
// parent records is not: the parent's history holds it.
func (h *held) unheld(ctx context.Context, parent, sub string, inside repo.Repo) (bool, error) {
	head, err := inside.Run(ctx, "rev-parse", "HEAD")
	if err != nil {
		return false, err
	}
	recorded, err := gitlink(ctx, h.in(parent), sub)
	if err != nil || recorded == head {
		return false, err
	}
	held, err := isHeld(ctx, inside)
	return !held, err
}

// isHeld says whether a branch or a tag has the commit that is checked out.
func isHeld(ctx context.Context, in repo.Repo) (bool, error) {
	refs, err := in.Run(ctx, "for-each-ref", "--contains", "HEAD", "--count=1", "refs/heads", "refs/remotes", "refs/tags")
	return refs != "", err
}

// inTheWay adds the untracked files, ignored ones too, that a move of the
// repository to the target would overwrite, and those of its submodules.
func (h *held) inTheWay(ctx context.Context, dir, prefix, target string, depth int, found []string) ([]string, error) {
	in := h.in(dir)
	added, err := in.Run(ctx, "diff-tree", "-r", "-z", "--no-renames", "--diff-filter=A", "HEAD", target)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(added, "\x00") // ":<mode> <mode> <id> <id> A", path, and so on
	for i := 0; i+1 < len(fields); i += 2 {
		if strings.HasPrefix(fields[i], ":000000 160000 ") {
			continue // git clones a submodule into an empty folder only
		}
		blocking, err := untrackedAt(ctx, in, fields[i+1])
		if err != nil {
			return nil, err
		}
		if line := safetext.Line(prefix+blocking) + " (an untracked file, and the release has one there)"; blocking != "" && !slices.Contains(found, line) {
			found = append(found, line)
		}
	}
	if !h.submodules {
		return found, nil
	}
	declared, err := h.initialised(ctx, dir, depth)
	if err != nil {
		return nil, err
	}
	for _, sub := range declared {
		entry, _, err := in.Ask(ctx, "ls-tree", target, "--", sub.Path)
		if err != nil {
			return nil, err
		}
		parts := strings.Fields(entry)
		if len(parts) < 3 || parts[0] != "160000" {
			continue
		}
		inside := h.in(filepath.Join(dir, sub.Path))
		if err := h.bring(ctx, dir, sub, parts[2]); err != nil {
			return nil, err
		}
		if found, err = h.inTheWay(ctx, inside.Dir, prefix+sub.Path+"/", parts[2], depth+1, found); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// untrackedAt is the untracked file at the path, below it, or in the place of
// one of its folders; "" is none.
func untrackedAt(ctx context.Context, in repo.Repo, path string) (string, error) {
	for at := path; at != "."; at = filepath.Dir(at) {
		if _, err := os.Lstat(filepath.Join(in.Dir, at)); err != nil {
			continue // not there, or a parent is a file
		}
		others, err := in.Run(ctx, "--literal-pathspecs", "ls-files", "--others", "-z", "--", at)
		if err != nil || at == path {
			first, _, _ := strings.Cut(others, "\x00")
			return first, err
		}
		if others = strings.TrimSuffix(others, "\x00"); others == at {
			return at, nil
		}
		return "", nil
	}
	return "", nil
}

// bring fetches the submodule's commit when it is not there, as `git submodule
// update` would do later.
func (h *held) bring(ctx context.Context, dir string, sub repo.Submodule, commit string) error {
	in := h.in(filepath.Join(dir, sub.Path))
	if there, err := in.Has(ctx, commit); there || err != nil {
		return err
	}
	if err := h.lead(ctx, dir, sub); err != nil {
		return err
	}
	fetched, err := in.Try(ctx, remote("fetch", "--quiet", "--no-recurse-submodules", "origin")...)
	if err != nil {
		return err
	}
	if there, err := in.Has(ctx, commit); there || err != nil {
		return err
	}
	if !fetched.OK() {
		return in.Failed(fetched, "fetch", "origin")
	}
	_, err = in.Run(ctx, remote("fetch", "--quiet", "--no-recurse-submodules", "origin", commit)...)
	return err
}

// remote are the arguments of a git that may talk to a host: only to the one it
// is told, so no redirect, and no fetch in a submodule whose URL nobody checked.
func remote(args ...string) []string {
	return append([]string{"-c", "http.followRedirects=false", "-c", "submodule.recurse=false", "-c", "fetch.recurseSubmodules=false"}, args...)
}

// lead makes the submodule's URLs name its sibling (qits-5078): the one that git
// clones from, and the origin of the clone, which a later fetch asks. Only
// .git/config changes, which is nobody's work, and only when it names another
// repository.
func (h *held) lead(ctx context.Context, dir string, sub repo.Submodule) error {
	if slices.Contains(strings.Split(sub.Name, "/"), "..") {
		return nil // git ignores such an entry
	}
	in, key := h.in(dir), "submodule."+sub.Name+".url"
	declared, _, err := in.Ask(ctx, "config", "-f", ".gitmodules", "--get", key)
	if err != nil {
		return err
	}
	url := h.origin.sibling(declared, sub.Name)
	if err := set(ctx, in, "--local", key, url); err != nil {
		return err
	}
	store, err := in.Run(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	// The clone may be there without a checkout.
	if file := filepath.Join(store, "modules", sub.Name, "config"); repo.Exists(file) {
		if err := set(ctx, in, "--file="+file, "remote.origin.url", url); err != nil {
			return err
		}
	}
	// A path such as "." or "a/.." is not the submodule but this repository.
	recorded, err := gitlink(ctx, in, sub.Path)
	if err != nil || recorded == "" || filepath.Clean(sub.Path) == "." {
		return err
	}
	at := filepath.Join(dir, sub.Path)
	if _, own, err := in.Ask(ctx, "rev-parse", "--resolve-git-dir", filepath.Join(at, ".git")); err != nil || !own {
		return err
	}
	return set(ctx, h.in(at), "--local", "remote.origin.url", url)
}

// set makes the URL the only value of the key in the file, unless the file
// names that repository already.
func set(ctx context.Context, in repo.Repo, file, key, url string) error {
	plain := func(url string) string { return strings.TrimSuffix(strings.TrimRight(url, "/"), ".git") }
	now, _, err := in.Ask(ctx, "config", file, "--get-all", key)
	if err != nil || plain(now) == plain(url) {
		return err
	}
	_, err = in.Run(ctx, "config", file, "--replace-all", key, url)
	return err
}

// initialised are the submodules of the repository that are checked out.
func (h *held) initialised(ctx context.Context, dir string, depth int) ([]repo.Submodule, error) {
	if depth > deepest {
		return nil, nil
	}
	declared, err := h.in(dir).Submodules(ctx)
	var out []repo.Submodule
	for _, sub := range declared {
		if repo.Exists(dir, sub.Path, ".git") {
			out = append(out, sub)
		}
	}
	return out, err
}

func (h *held) atGitlinks(ctx context.Context, dir string, depth int) (bool, error) {
	declared, err := h.initialised(ctx, dir, depth)
	if err != nil {
		return false, err
	}
	for _, sub := range declared {
		recorded, err := gitlink(ctx, h.in(dir), sub.Path)
		if err != nil {
			return false, err
		}
		if recorded == "" {
			continue
		}
		at := filepath.Join(dir, sub.Path)
		head, _, err := h.in(at).Ask(ctx, "rev-parse", "HEAD")
		if err != nil || head != recorded {
			return false, err
		}
		if below, err := h.atGitlinks(ctx, at, depth+1); err != nil || !below {
			return false, err
		}
	}
	return true, nil
}

// moveSubmodules moves all submodules, those of submodules too. --checkout is
// what makes them follow the release: the entries say `update = merge`, which
// would merge the commit into whatever branch is there.
func (h *held) moveSubmodules(ctx context.Context) error {
	declared, err := h.leadAll(ctx, h.Dir)
	if err != nil {
		return err
	}
	for _, sub := range declared {
		recorded, err := gitlink(ctx, h.Repo, sub.Path)
		if err != nil {
			return err
		}
		if recorded == "" {
			h.note("the release has no %s, although .gitmodules declares it; skipped", safetext.Line(sub.Path))
			continue
		}
		if _, err := h.Run(ctx, remote("submodule", "update", "--init", "--checkout", "--", sub.Path)...); err != nil {
			return err
		}
		if err := h.moveBelow(ctx, filepath.Join(h.Dir, sub.Path), 2); err != nil {
			return err
		}
	}
	return nil
}

// moveBelow is git's own --recursive, which would not wait for the URLs of the
// next level to be set.
func (h *held) moveBelow(ctx context.Context, dir string, depth int) error {
	if depth > deepest || !repo.Exists(dir, ".git") {
		return nil
	}
	declared, err := h.leadAll(ctx, dir)
	if err != nil || len(declared) == 0 {
		return err
	}
	if _, err := h.in(dir).Run(ctx, remote("submodule", "update", "--init", "--checkout")...); err != nil {
		return err
	}
	for _, sub := range declared {
		if filepath.Clean(sub.Path) == "." {
			continue
		}
		if err := h.moveBelow(ctx, filepath.Join(dir, sub.Path), depth+1); err != nil {
			return err
		}
	}
	return nil
}

// leadAll leads every submodule that the repository declares, before git
// updates the first: git finds the entry of a path by its own rules.
func (h *held) leadAll(ctx context.Context, dir string) ([]repo.Submodule, error) {
	declared, err := h.in(dir).Submodules(ctx)
	for _, sub := range declared {
		if err := h.lead(ctx, dir, sub); err != nil {
			return nil, err
		}
	}
	return declared, err
}

// gitlink is the commit that the repository records for the submodule, or "".
func gitlink(ctx context.Context, in repo.Repo, sub string) (string, error) {
	staged, _, err := in.Ask(ctx, "ls-files", "--stage", "--", sub)
	if fields := strings.Fields(staged); err == nil && len(fields) > 1 && fields[0] == "160000" {
		return fields[1], nil
	}
	return "", err
}
