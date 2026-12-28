// Package tui is `qits tui`: every command, picked instead of remembered. It
// knows no command by name; all it shows is in the catalog.
package tui

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// Command is `qits tui`. commands is read when it runs.
func Command(commands func() (*catalog.Command, error)) handwritten.Command {
	return handwritten.Command{
		Command: index.Command{
			Command: "tui",
			Summary: "Pick a command instead of remembering it: an interactive screen over every qits command.",
			Notes: []string{
				"The upper half is the picker: the commands, then the options of the one chosen, with the values the platform can offer. The command being built is shown between the halves, so the screen also teaches the command line. The lower half is the output of what was run.",
				"Keys: arrows or k/j move, Enter chooses, Esc goes back, / filters, Ctrl-R runs, Ctrl-C stops a run, PgUp and PgDn scroll the output, Ctrl-P shows this session's history, q quits. Esc leaves a filter; there q is a letter.",
				"Needs an interactive terminal of at least 80x24. In a pipe or a CI step it says so and exits 2.",
				"It runs a command by starting this same program again, so a run behaves exactly as it does when typed.",
			},
			Examples:  []string{"qits tui"},
			ExitCodes: []string{"Done.", "The list of commands cannot be read.", "There is no interactive terminal, or it is smaller than 80x24."},
			NoOutput:  true,
		},
		NoMCP: "needs a terminal",
		NoTUI: "is the screen itself",
		Run: func(ctx context.Context, call *handwritten.Call) error {
			in, inOK := call.In.(*os.File)
			out, outOK := call.Out.(*os.File)
			env := call.Platform.Env
			if !inOK || !outOK || env[noScreen] == "0" || env["TERM"] == "dumb" ||
				!term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
				return failure.Usagef("qits tui needs an interactive terminal.")
			}
			width, height, err := term.GetSize(int(out.Fd()))
			if err != nil {
				return failure.Usagef("qits tui needs an interactive terminal. (%v)", err)
			}
			if !fits(width, height) {
				return failure.Usagef("%s", tooSmall(width, height))
			}
			root, err := commands()
			if err != nil {
				return failure.Failedf("%v", err)
			}
			changed := make(chan struct{}, 1)
			r := newRunner(program(), func() {
				select {
				case changed <- struct{}{}:
				default: // a paint is due already
				}
			}, call.Platform.Store().Still)
			app := newApp(root, header(call.Platform), env.Mode() != platform.Workstation, r)
			return show(ctx, in, out, app, changed, !utf8Terminal(env))
		},
	}
}

// program finds this program for each command it starts. After an update the
// path has the new one; while there is none, the running file still works.
func program() func() string {
	path, err := os.Executable()
	return func() string {
		if _, gone := os.Stat(path); err != nil || gone != nil {
			return "/proc/self/exe"
		}
		return path
	}
}

func header(p *platform.Platform) string {
	if p.Env.Mode() == platform.InPlatform {
		return "qits tui · in platform · " + cmp.Or(strings.TrimSpace(p.Env["QITS_ENV"]), "dev") + " · " + p.Who()
	}
	return "qits tui · " + p.Home() + " · " + p.Who()
}

func utf8Terminal(env platform.Env) bool {
	charset := strings.ToLower(cmp.Or(env["LC_ALL"], env["LC_CTYPE"], env["LANG"]))
	return strings.Contains(charset, "utf-8") || strings.Contains(charset, "utf8")
}

// between is the least time between two paints: a command may print a lot.
const between = 30 * time.Millisecond

// show runs the app in the terminal until it ends, and gives the terminal
// back as it was.
func show(ctx context.Context, in, out *os.File, a *app, changed <-chan struct{}, ascii bool) error {
	// The last thing, for it may wait: the person has the terminal back by then,
	// and Ctrl-C ends this program.
	defer a.runner.end()
	// Raw: Ctrl-C is a key, and no signal to this program.
	before, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return failure.Usagef("qits tui needs an interactive terminal. (%v)", err)
	}
	fmt.Fprint(out, "\x1b[?1049h\x1b[?25l") // the other screen, no cursor
	defer func() {
		fmt.Fprint(out, "\x1b[?25h\x1b[?1049l")
		_ = term.Restore(int(in.Fd()), before)
	}()
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	keys := make(chan key, 64)
	go readKeys(in, keys)

	p := painter{out: out, ascii: ascii}
	for !a.quit {
		width, height, err := term.GetSize(int(out.Fd()))
		if err != nil {
			return nil // the terminal is gone
		}
		a.size = frame{width: width, height: height}
		p.paint(a.view(), width, height)
		select {
		case <-ctx.Done():
			return nil
		case k, open := <-keys:
			if !open {
				return nil
			}
			a.press(k)
			for more := len(keys); more > 0 && !a.quit; more-- { // a pasted text is one paint
				a.view() // takes an answer that came
				a.press(<-keys)
			}
		case <-resized:
		case <-changed:
			time.Sleep(between)
		}
	}
	return nil
}

// painter writes only the lines that differ from those on the screen.
type painter struct {
	out           io.Writer
	ascii         bool
	width, height int
	lines         []string
}

func (p *painter) paint(v view, width, height int) {
	var out strings.Builder
	if width != p.width || height != p.height {
		out.WriteString("\x1b[2J")
		p.width, p.height, p.lines = width, height, nil
	}
	next := frame{width, height, p.ascii}.render(v)
	for i, line := range next {
		if i >= len(p.lines) || p.lines[i] != line {
			fmt.Fprintf(&out, "\x1b[%d;1H%s\x1b[K", i+1, line)
		}
	}
	p.lines = next
	if out.Len() > 0 {
		// The terminal shows it as a whole; one that cannot does not mind.
		_, _ = io.WriteString(p.out, "\x1b[?2026h"+out.String()+"\x1b[?2026l")
	}
}
