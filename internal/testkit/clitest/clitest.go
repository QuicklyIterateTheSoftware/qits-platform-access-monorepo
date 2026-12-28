// Package clitest runs commands written in Go inside a test.
package clitest

import (
	"context"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// World runs command lines against the services.
type World struct {
	*testkit.Services
	t        *testing.T
	commands []handwritten.Command
	// Handed is the token of the MCP service's caller; "" is a workspace.
	Handed string
	// Shipped adds the generated commands of the shipped index.
	Shipped bool
	// Terminal: the stdin of a line is a person's.
	Terminal bool
	// Now is the commands' clock; nil is the real one.
	Now func() time.Time
	// Silence is platform.Platform's.
	Silence time.Duration
}

func New(t *testing.T, commands []handwritten.Command, answers ...string) *World {
	return &World{Services: testkit.NewServices(t, answers...), t: t, commands: commands}
}

// Run is what the line prints, and its exit code. The line is split at spaces.
func (w *World) Run(stdin, line string) (out, errs string, exit int) {
	var o, e strings.Builder
	p := &platform.Platform{Env: w.Env(), Err: &e, Handed: w.Handed, Now: w.Now, Silence: w.Silence}
	store := &index.Store{Platform: p, Dir: w.t.TempDir()}
	if w.Shipped {
		var err error
		if store.Shipped, err = index.Shipped(); err != nil {
			w.t.Fatal(err)
		}
	}
	app := &cli.App{In: strings.NewReader(stdin), Terminal: w.Terminal, Out: &o, Err: &e, Platform: p, HandWritten: w.commands, Store: store}
	exit = app.Run(context.Background(), strings.Fields(line))
	return o.String(), e.String(), exit
}

// Want runs the line and checks the exit code and that each text is printed.
// A text that begins with ! must not be. It returns what was asked.
func (w *World) Want(stdin, line string, exit int, texts ...string) []string {
	w.t.Helper()
	w.Asked()
	out, errs, got := w.Run(stdin, line)
	if got != exit {
		w.t.Errorf("%s: exit %d, want %d\n%s%s", line, got, exit, out, errs)
	}
	for _, text := range texts {
		if not, found := strings.CutPrefix(text, "!"); found == strings.Contains(out+errs, not) {
			w.t.Errorf("%s: %q\n%s%s", line, text, out, errs)
		}
	}
	return w.Asked()
}
