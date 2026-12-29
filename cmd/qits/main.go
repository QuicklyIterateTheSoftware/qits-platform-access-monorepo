// Command qits is the qits CLI: commands generated from the services' specs,
// and those written in Go.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/complete"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/manual"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/mcpserver"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/secretinput"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/tui"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/update"
)

// handWritten are the commands written in Go. docs/commands.md says why each
// is not generated.
var handWritten = []handwritten.Command{
	update.Command,
	manual.Guide,
	complete.Command,
}

// groups are the texts of groups whose commands are all written in Go.
var groups = map[string]index.Group{}

// version is set by the release: -ldflags "-X main.version=...".
var version = "unknown"

// clock is a fixed time (RFC 3339) for the recordings in tapes/. A release has
// none.
var clock string

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	// Turn echo off before loading the command index when the command will ask
	// for a secret on a terminal, so typing or pasting right after pressing
	// Enter never echoes.
	if terminal(os.Stdin) && wantsHiddenInput(args) {
		if restore, err := secretinput.SuppressEcho(os.Stdin); err == nil {
			defer restore()
		}
	}
	shipped, err := index.Shipped()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	platform.Version = version
	env := platform.ProcessEnv()
	var app *cli.App
	commands := func() (*catalog.Command, error) { return app.Catalog() }
	services := &platform.Platform{Env: env, Err: os.Stderr}
	if at, err := time.Parse(time.RFC3339, clock); err == nil {
		services.Now = func() time.Time { return at }
	}
	app = &cli.App{
		In: os.Stdin, Terminal: terminal(os.Stdin), Width: columns(os.Stdout), Person: columns(os.Stderr) > 0, Out: os.Stdout, Err: os.Stderr,
		Platform: services, Version: version, Spawn: spawn, Exec: become(services.Store()), Program: "/proc/self/exe", HandWritten: allWritten(shipped, commands), Groups: groups,
		Store: &index.Store{Platform: services, Shipped: shipped, Dir: env.CacheFolders("commands")[0]},
	}
	// In the TUI a person reads what goes to a pipe.
	if width, err := strconv.Atoi(env[tui.WidthOf]); err == nil && app.Width == 0 {
		app.Width, app.Person = width, true
	}
	return app.Run(context.Background(), args)
}

// wantsHiddenInput says whether args name a command that prompts for a secret,
// so terminal echo can be suppressed before the shipped index is parsed.
func wantsHiddenInput(args []string) bool {
	var words []string
	secretFlag := false
	for _, a := range args {
		if a == "-h" || a == "--help" || a == "-V" || a == "--version" {
			return false
		}
		if a == "--secret" || a == "--secret=true" {
			secretFlag = true
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		words = append(words, a)
	}
	if len(words) >= 3 && words[0] == "egress" && words[1] == "secrets" && words[2] == "set" {
		return true
	}
	return len(words) >= 3 && words[0] == "deployments" && words[1] == "settings" && words[2] == "set" && secretFlag
}

// allWritten adds the commands that need the list of all commands.
func allWritten(shipped index.Index, commands func() (*catalog.Command, error)) []handwritten.Command {
	all := append(slices.Clone(handWritten), manual.Skill(commands), tui.Command(commands))
	return append(all, mcpserver.Command(shipped, all))
}

// terminal says whether a person would have to type the input.
func terminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

// columns is the width of the terminal the file is, else 0.
func columns(file *os.File) int {
	var size struct{ rows, columns, x, y uint16 }
	_, _, failed := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	switch {
	case failed != 0:
		return 0
	case size.columns == 0: // a terminal that does not know
		return 80
	}
	return int(size.columns)
}

// become replaces this process by the program: it keeps the terminal.
func become(signIn session.Store) func(program string, args []string) error {
	return func(program string, args []string) error {
		return signIn.Still(func() error {
			return syscall.Exec(program, append([]string{"qits"}, args...), os.Environ())
		})
	}
}

// spawn starts this program without waiting for it. It outlives this one and
// says nothing.
func spawn(args ...string) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	process := exec.Command(self, args...)
	process.Dir = "/"
	process.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if process.Start() == nil {
		_ = process.Process.Release()
	}
}
