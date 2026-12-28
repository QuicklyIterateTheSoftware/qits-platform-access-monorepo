// Package program runs other programs: git, docker, systemctl, a browser.
package program

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Result is what a program that ran left behind.
type Result struct {
	Exit     int
	Out, Err string
}

func (r Result) OK() bool { return r.Exit == 0 }

// Said is what it said, stderr first, on one line.
func (r Result) Said() string {
	return safetext.Line(strings.Join(strings.Fields(r.Err+" "+r.Out), " "))
}

// Command is one start of a program. Args[0] is its name or path.
type Command struct {
	Args  []string
	Env   map[string]string
	Dir   string
	Stdin string
	// Limit is the time it gets; 0 is no limit.
	Limit time.Duration
	// Apart: Ctrl-C at the terminal does not reach it.
	Apart bool
}

// ErrTimeout: the program did not end within its limit and was killed.
var ErrTimeout = errors.New("it did not end in time")

// Find is the program on the PATH of env, or "".
func Find(env map[string]string, name string) string {
	if strings.Contains(name, "/") {
		return name
	}
	path, set := env["PATH"]
	if !set && name == "git" { // as execvp does; docker must be named by the person
		path = "/usr/bin:/bin"
	}
	for _, dir := range filepath.SplitList(path) {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return path
		}
	}
	return ""
}

// Run waits for the program. An error means that it did not run, or not to its
// end; any exit code is a Result.
func Run(ctx context.Context, c Command) (Result, error) {
	path := Find(c.Env, c.Args[0])
	if path == "" {
		return Result{}, fmt.Errorf("%s is not on the PATH", c.Args[0])
	}
	if c.Limit > 0 {
		limited, cancel := context.WithTimeout(ctx, c.Limit)
		defer cancel()
		ctx = limited
	}
	var out, errs bytes.Buffer
	process := exec.CommandContext(ctx, path, c.Args[1:]...)
	process.Env, process.Dir, process.Stdout, process.Stderr = Environ(c.Env), c.Dir, &out, &errs
	if c.Apart {
		process.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	process.WaitDelay = time.Second // a child of it may hold the output open
	if c.Stdin != "" {
		process.Stdin = strings.NewReader(c.Stdin)
	}
	err := process.Run()
	var failed *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) && c.Limit > 0 && err != nil:
		return Result{}, ErrTimeout
	case ctx.Err() != nil:
		return Result{}, ctx.Err()
	case err != nil && !errors.As(err, &failed) && !errors.Is(err, exec.ErrWaitDelay):
		return Result{}, err
	}
	return Result{process.ProcessState.ExitCode(), out.String(), errs.String()}, nil
}

// Environ is env as a process takes it.
func Environ(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for name, value := range env {
		out = append(out, name+"="+value)
	}
	return out
}

var plain = regexp.MustCompile(`^[A-Za-z0-9_./:=@%+,-]+$`)

// Plain: the word needs no quotes in a shell.
func Plain(word string) bool { return plain.MatchString(word) }

// Quoted is the word for sh.
func Quoted(word string) string { return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'" }

// Line is the command as a person pastes it into a shell.
func Line(args ...string) string {
	words := make([]string, len(args))
	for i, arg := range args {
		if words[i] = arg; !Plain(arg) {
			words[i] = Quoted(arg)
		}
	}
	return strings.Join(words, " ")
}
