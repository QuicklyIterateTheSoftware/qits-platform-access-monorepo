// Package checkout is `qits checkout sync`: a clone of a wrapper on a
// workstation, brought to origin/main with all its submodules.
//
// It only ever fast-forwards. A repository that cannot be is left as it was,
// and is named with the reason. Nothing here resets, stashes, switches over
// local work, stages a path or lets git recurse into submodules.
package checkout

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/repo"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Sync is `qits checkout sync`.
var Sync = handwritten.Command{
	Command: index.Command{
		Command: "checkout sync",
		Summary: "Brings a workstation clone of a wrapper up to date: the root and every submodule, nested ones included, fast-forwarded on its own main to origin/main, and every submodule that .gitmodules newly declares initialised and put on main.",
		Notes: []string{
			"Pure git: no sign-in, no platform. Each repository is fetched from its own origin, and moved only by `git merge --ff-only`. A repository that is detached, on another branch, has tracked changes, has commits origin/main lacks, or whose fast-forward git refuses is left exactly as it was and named with the reason. Untracked files never block.",
			"stdout has one line per repository that moved (`<path>  +<n> commits`), then the new ones (`<path>  new`), then the skipped ones (`<path>  skipped: <reason>`), then a summary line.",
			"It never resets, stashes, switches over local work, stages a path or recurses through git: a moved gitlink in a parent's index is the expected drift `ignore = all` hides.",
			"A submodule whose .git file points at a gitdir that is not there (left by a move of the tree) is skipped; the line says how to repair it.",
			"It refuses a project agent container's checkout, a root detached at a release tag or one a `qits checkout-daemon` holds: that checkout follows releases.",
		},
		Examples: []string{"qits checkout sync", "qits checkout sync --path ~/src/qits-qits"},
		ExitCodes: []string{"Every repository is at origin/main, moved there, or new.",
			"A repository was skipped or a fetch or fast-forward failed; every other one was still synced.",
			"Used wrongly: the path is not in a Git repository, or it is a checkout that follows releases (a project agent container's)."},
		NoOutput: true,
		Args: []index.Arg{{Key: "path", Options: []string{"--path"}, Type: "string", Label: "dir", Default: ".",
			Description: "The clone to sync. Default: the directory the command runs in."}},
	},
	NoMCP:   "it changes a clone on your machine",
	Behaves: handwritten.Local,
	Run: func(ctx context.Context, call *handwritten.Call) error {
		return run(ctx, call, call.Platform.Env, "/proc")
	},
}

const (
	upstream = "refs/remotes/origin/main"
	// deepest keeps a .gitmodules that declares itself from going on for ever.
	deepest = 8
)

type syncing struct {
	env                   platform.Env
	moved, fresh, skipped []string
	upToDate              int
}

func run(ctx context.Context, call *handwritten.Call, env platform.Env, proc string) error {
	dir, err := filepath.Abs(call.Text("path"))
	if err != nil {
		return failure.Failedf("%v", err)
	}
	root, inside, err := repo.Repo{Dir: dir, Env: env}.Ask(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	if !inside || root == "" {
		return failure.Usagef("%s is not in a Git repository.", safetext.Line(dir))
	}
	if err := refuseFollower(ctx, repo.Repo{Dir: root, Env: env}, proc); err != nil {
		return err
	}
	s := syncing{env: env}
	s.forward(ctx, root, ".") // first, so that .gitmodules is the new one
	s.below(ctx, root, "", 1)
	for _, line := range slices.Concat(s.moved, s.fresh, s.skipped) {
		call.Println(line)
	}
	call.Printf("%d moved, %d new, %d skipped, %d up to date\n", len(s.moved), len(s.fresh), len(s.skipped), s.upToDate)
	if len(s.skipped) > 0 {
		return &failure.Error{Exit: failure.Failed} // each is named
	}
	return nil
}

// refuseFollower refuses the checkout of a project agent's container. It is
// detached at a release, or a `qits checkout-daemon` holds it.
func refuseFollower(ctx context.Context, root repo.Repo, proc string) error {
	refuse := func(why string) error {
		return failure.Usagef("%s is a checkout that follows releases, not main: %s. That is a project agent container's checkout, and `qits checkout-daemon` keeps it current; nothing was touched.", safetext.Line(root.Dir), why)
	}
	_, onBranch, err := root.Ask(ctx, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return err
	}
	if !onBranch {
		tags, _, err := root.Ask(ctx, "tag", "--points-at", "HEAD")
		if err != nil {
			return err
		}
		if all := repo.Lines(tags); len(all) > 0 {
			return refuse("its root is detached at the tag " + safetext.Line(strings.TrimSpace(all[0])))
		}
	}
	if pid := daemonOf(root.Dir, proc); pid != "" {
		return refuse("`qits checkout-daemon` (process " + pid + ") holds it")
	}
	return nil
}

// daemonOf is the process that runs `qits checkout-daemon` on the root, or "".
// It compares the words of the command line: a search in the text would also
// find the shell that asked.
func daemonOf(root, proc string) string {
	entries, _ := os.ReadDir(proc)
	for _, entry := range entries {
		pid := entry.Name()
		if strings.Trim(pid, "0123456789") != "" || pid == strconv.Itoa(os.Getpid()) {
			continue
		}
		raw, _ := os.ReadFile(filepath.Join(proc, pid, "cmdline"))
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		if len(args) < 2 || filepath.Base(args[0]) != "qits" || args[1] != "checkout-daemon" {
			continue
		}
		path := "."
		for i := 2; i < len(args); i++ {
			if value, ok := strings.CutPrefix(args[i], "--path="); ok {
				path = value
			} else if args[i] == "--path" && i+1 < len(args) {
				i++
				path = args[i]
			}
		}
		if !filepath.IsAbs(path) {
			cwd, err := filepath.EvalSymlinks(filepath.Join(proc, pid, "cwd"))
			if err != nil {
				continue // another user's
			}
			path = filepath.Join(cwd, path)
		}
		if repo.Exists(path) && repo.Same(path, root) {
			return pid
		}
	}
	return ""
}

func (s *syncing) skip(label, format string, args ...any) {
	s.skipped = append(s.skipped, label+"  skipped: "+fmt.Sprintf(format, args...))
}

// below visits every submodule that the repository declares.
func (s *syncing) below(ctx context.Context, dir, prefix string, depth int) {
	if depth > deepest {
		return
	}
	own := "."
	if prefix != "" {
		own = strings.TrimSuffix(prefix, "/")
	}
	declared, err := repo.Repo{Dir: dir, Env: s.env}.Submodules(ctx)
	if err != nil {
		s.skip(own, "cannot read its .gitmodules: %v", err)
		return
	}
	for _, sub := range declared {
		at, label := filepath.Join(dir, sub.Path), prefix+safetext.Line(sub.Path)
		if !repo.Exists(at, ".git") {
			if s.initialise(ctx, dir, sub.Path, label) {
				s.below(ctx, at, label+"/", depth+1)
			}
			continue
		}
		if broken := brokenPointer(at); broken != "" {
			s.skip(label, "broken gitdir pointer -> %s; repair it with `git -C %s submodule absorbgitdirs`, or remove it and initialise it again", broken, own)
			continue
		}
		s.forward(ctx, at, label)
		s.below(ctx, at, label+"/", depth+1)
	}
}

// git runs a command that changes something, without recursion whatever the
// person's configuration says.
func git(ctx context.Context, in repo.Repo, args ...string) (program.Result, error) {
	return in.Try(ctx, append([]string{"-c", "submodule.recurse=false"}, args...)...)
}

func (s *syncing) forward(ctx context.Context, dir, label string) {
	if reason := s.move(ctx, repo.Repo{Dir: dir, Env: s.env}, label); reason != "" {
		s.skip(label, "%s", reason)
	}
}

// move is why the repository stays as it was, or "".
func (s *syncing) move(ctx context.Context, in repo.Repo, label string) string {
	fetch, err := git(ctx, in, "fetch", "--quiet", "--no-recurse-submodules", "origin")
	if err != nil {
		return err.Error()
	}
	if !fetch.OK() {
		return "fetch failed: " + firstSaid(fetch)
	}
	branch, onBranch, err := in.Ask(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	switch {
	case err != nil:
		return err.Error()
	case !onBranch:
		return "detached"
	case branch != "main":
		return "on " + safetext.Line(branch)
	}
	changes, err := trackedChanges(ctx, in)
	if err != nil {
		return err.Error()
	}
	if len(changes) > 0 {
		return "tracked changes (" + named(changes) + ")"
	}
	if there, err := in.Has(ctx, upstream); err != nil || !there {
		return "no origin/main"
	}
	ahead, err := count(ctx, in, upstream+"..HEAD")
	if err != nil {
		return err.Error()
	}
	behind, err := count(ctx, in, "HEAD.."+upstream)
	if err != nil {
		return err.Error()
	}
	if ahead > 0 {
		reason := plural(ahead, "local commit") + " ahead"
		if behind > 0 {
			reason += fmt.Sprintf(", %d behind", behind)
		}
		return reason
	}
	if behind == 0 {
		s.upToDate++
		return ""
	}
	merge, err := git(ctx, in, "merge", "--ff-only", "--no-overwrite-ignore", "--quiet", upstream)
	if err != nil {
		return err.Error()
	}
	if !merge.OK() {
		return "fast-forward refused: " + firstSaid(merge)
	}
	s.moved = append(s.moved, label+"  +"+plural(behind, "commit"))
	return ""
}

// initialise makes a submodule that .gitmodules newly declares, on main. A
// fresh clone has no local work, so the switch can lose none.
func (s *syncing) initialise(ctx context.Context, parent, sub, label string) bool {
	in := repo.Repo{Dir: parent, Env: s.env}
	staged, _, err := in.Ask(ctx, "ls-files", "--stage", "--", sub)
	if err != nil {
		s.skip(label, "%v", err)
		return false
	}
	if !strings.HasPrefix(staged, "160000 ") {
		s.skip(label, "declared in .gitmodules, but there is no gitlink at that path")
		return false
	}
	made, err := git(ctx, in, "submodule", "update", "--init", "--checkout", "--", sub)
	if err != nil || !made.OK() {
		s.skip(label, "initialising failed: %s", firstSaid(made))
		return false
	}
	inside := repo.Repo{Dir: filepath.Join(parent, sub), Env: s.env}
	args := []string{"switch", "--quiet", "--create", "main", "--track", "origin/main"}
	if there, _ := inside.Has(ctx, "refs/heads/main"); there {
		args = []string{"switch", "--quiet", "main"}
	}
	if on, err := git(ctx, inside, args...); err != nil || !on.OK() {
		s.skip(label, "initialised, but not on main: %s", firstSaid(on))
	} else {
		s.fresh = append(s.fresh, label+"  new")
	}
	return true
}

// trackedChanges are the changed and the staged paths, a staged gitlink too.
// Untracked files, and what is inside a submodule, are not among them.
func trackedChanges(ctx context.Context, in repo.Repo) ([]string, error) {
	status, err := in.Try(ctx, "status", "--porcelain", "--untracked-files=no", "--ignore-submodules=all")
	if err == nil && !status.OK() {
		err = in.Failed(status, "status", "--porcelain")
	}
	if err != nil {
		return nil, err
	}
	var changed []string
	add := func(path string) {
		if path != "" && !slices.Contains(changed, path) {
			changed = append(changed, path)
		}
	}
	for _, line := range repo.Lines(status.Out) {
		add(strings.TrimSpace(line[min(3, len(line)):]))
	}
	staged, err := in.Run(ctx, "diff", "--cached", "--name-only", "--ignore-submodules=none")
	for _, line := range repo.Lines(staged) {
		add(line)
	}
	return changed, err
}

// brokenPointer is the gitdir a submodule's .git file names when it is not
// there: the tree was moved. "" is a good one, or a folder.
func brokenPointer(dir string) string {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil {
		return "(unreadable .git file)"
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if pointer, ok := strings.CutPrefix(line, "gitdir:"); ok && strings.TrimSpace(pointer) != "" {
			pointer = strings.TrimSpace(pointer)
			at := pointer
			if !filepath.IsAbs(at) {
				at = filepath.Join(dir, at)
			}
			if info, err := os.Stat(at); err == nil && info.IsDir() {
				return ""
			}
			return safetext.Line(pointer)
		}
	}
	return "(no gitdir in the .git file)"
}

func count(ctx context.Context, in repo.Repo, span string) (int, error) {
	out, err := in.Run(ctx, "rev-list", "--count", span)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(out)
}

func plural(n int, one string) string {
	if n != 1 {
		one += "s"
	}
	return fmt.Sprintf("%d %s", n, one)
}

// named are the first three changes, and how many more there are.
func named(changes []string) string {
	first := changes[:min(3, len(changes))]
	text := safetext.Line(strings.Join(first, ", "))
	if more := len(changes) - len(first); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// firstSaid is git's first line of explanation.
func firstSaid(ran program.Result) string {
	for _, line := range repo.Lines(ran.Err + "\n" + ran.Out) {
		if line = strings.TrimSpace(safetext.Line(line)); line != "" {
			return line
		}
	}
	return fmt.Sprintf("git exited with %d", ran.Exit)
}
