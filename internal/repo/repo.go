// Package repo runs git in one repository.
package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Repo is a folder in a repository.
type Repo struct {
	Dir string
	Env map[string]string // of the caller
}

func (r Repo) args(args []string) []string { return append([]string{"git", "-C", r.Dir}, args...) }

// Try is git's whole answer. An error is a git that does not start.
func (r Repo) Try(ctx context.Context, args ...string) (program.Result, error) {
	env := map[string]string{}
	for name, value := range r.Env {
		env[name] = value
	}
	// A fetch that wants a password fails; nobody would see the question.
	if env["GIT_TERMINAL_PROMPT"] == "" {
		env["GIT_TERMINAL_PROMPT"] = "0"
	}
	ran, err := program.Run(ctx, program.Command{Args: r.args(args), Env: env})
	if err != nil {
		return ran, failure.Failedf("Cannot run git: %s", safetext.Line(err.Error()))
	}
	return ran, nil
}

// Run is git's output, and an error for any exit code but 0.
func (r Repo) Run(ctx context.Context, args ...string) (string, error) {
	ran, err := r.Try(ctx, args...)
	if err == nil && !ran.OK() {
		err = r.Failed(ran, args...)
	}
	return strings.TrimSpace(ran.Out), err
}

// Failed says what failed and what git said.
func (r Repo) Failed(ran program.Result, args ...string) error {
	said := strings.Join(strings.Fields(ran.Out+" "+ran.Err), " ")
	if said != "" {
		said = ": " + safetext.Line(said)
	}
	return failure.Failedf("`%s` failed (exit code %d)%s", safetext.Line(program.Line(r.args(args)...)), ran.Exit, said)
}

// Ask is git's output, and "" with false when git says no, as for a ref that
// is not there.
func (r Repo) Ask(ctx context.Context, args ...string) (string, bool, error) {
	ran, err := r.Try(ctx, args...)
	return strings.TrimSpace(ran.Out), err == nil && ran.OK(), err
}

// Has says whether the ref names a commit.
func (r Repo) Has(ctx context.Context, ref string) (bool, error) {
	_, there, err := r.Ask(ctx, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return there, err
}

// Submodule is an entry of .gitmodules.
type Submodule struct{ Name, Path string }

// Submodules are the entries of the repository's .gitmodules, in its order.
func (r Repo) Submodules(ctx context.Context) ([]Submodule, error) {
	keys, _, err := r.Ask(ctx, "config", "-f", ".gitmodules", "--name-only", "--get-regexp", `^submodule\..*\.path$`)
	if err != nil {
		return nil, err
	}
	var all []Submodule
	for _, key := range Lines(keys) {
		path, err := r.Run(ctx, "config", "-f", ".gitmodules", "--get", key)
		if err != nil {
			return nil, err
		}
		if path != "" {
			all = append(all, Submodule{strings.TrimSuffix(strings.TrimPrefix(key, "submodule."), ".path"), path})
		}
	}
	return all, nil
}

// Lines are the lines that are not blank.
func Lines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

// Exists says whether something is there, with links followed.
func Exists(path ...string) bool {
	_, err := os.Stat(filepath.Join(path...))
	return err == nil
}

// Same says whether both paths are one place.
func Same(a, b string) bool {
	x, errA := filepath.EvalSymlinks(a)
	y, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return x == y
}
