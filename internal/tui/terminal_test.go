package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func pseudoTerminal(t *testing.T, width, height uint16) (person, program *os.File) {
	t.Helper()
	person, program, err := testkit.PseudoTerminal(width, height)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { person.Close(); program.Close() })
	return person, program
}

func TestInATerminal(t *testing.T) {
	person, program := pseudoTerminal(t, 90, 24)
	before, err := term.GetState(int(program.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	output := make(chan string, 1000)
	go func() {
		buffer := make([]byte, 1<<16)
		for {
			n, err := person.Read(buffer)
			if err != nil {
				return
			}
			output <- string(buffer[:n])
		}
	}()
	written := ""
	until := func(text string) {
		t.Helper()
		for !strings.Contains(written, text) {
			select {
			case more := <-output:
				written += more
			case <-time.After(10 * time.Second):
				t.Fatalf("%q never came: %q", text, written)
			}
		}
	}
	call := &handwritten.Call{In: program, Out: program, Err: program,
		Platform: &platform.Platform{Env: platform.Env{"LANG": "C.UTF-8", "QITS_TOKEN": "x", "QITS_DOMAIN": "example.org"}}}
	ended := make(chan error, 1)
	go func() {
		ended <- Command(func() (*catalog.Command, error) { return commands(), nil }).Run(context.Background(), call)
	}()
	until("qits tui · qits.example.org · agent (qits:agent) via token workspace")
	until("┌ qits ─")
	fmt.Fprint(person, "\r")
	until("┌ builds ─")
	written = ""
	if err := unix.IoctlSetWinsize(int(person.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 20, Col: 70}); err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(person, "\x1b[B") // no SIGWINCH here: it is not this process's terminal
	until("this terminal is 70x20.")
	fmt.Fprint(person, "\x03q")
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("q did not end it")
	}
	until("\x1b[?25h\x1b[?1049l")
	if after, err := term.GetState(int(program.Fd())); err != nil || !reflect.DeepEqual(after, before) {
		t.Error("the terminal is not as it was", err)
	}
}

// The list is as one that refreshes the session: it ends later than it is told
// to, and must not be killed before that.
func TestQuittingEndsAList(t *testing.T) {
	w := newWorld(t)
	w.hold()
	busy := w.program + ".busy"
	if err := os.WriteFile(busy, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(busy) }) // before the cleanup that waits for the list
	trap := `#!/bin/sh
trap 'while [ -e "$0.busy" ] && kill -0 $PPID; do sleep 0.01; done; echo ended >> "$0.calls"; exit 1' TERM
`
	if err := os.WriteFile(w.program, []byte(trap+fakeQits), 0o755); err != nil {
		t.Fatal(err)
	}
	w.on("pick", "--thing")
	person, program := pseudoTerminal(t, 100, 30)
	go io.Copy(io.Discard, person)
	quit := make(chan error, 1)
	go func() { quit <- show(context.Background(), program, program, w.app, nil, false) }()
	fmt.Fprint(person, "\r")
	for end := time.Now().Add(10 * time.Second); w.calls()[0] == ""; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the list never started")
		}
	}
	fmt.Fprint(person, "\rq") // Enter closes a list without values; Esc has a time limit
	select {
	case err := <-quit:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("q did not end it")
	}
	if err := os.Remove(busy); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		w.runner.lists.Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the list still runs")
	}
	if calls := w.calls(); !slices.Contains(calls, "ended") {
		t.Error("the list was killed:", calls)
	}
}

func TestWithoutATerminal(t *testing.T) {
	none, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer none.Close()
	_, small := pseudoTerminal(t, 79, 24)
	_, good := pseudoTerminal(t, 80, 24)
	for _, c := range []struct {
		file *os.File
		env  platform.Env
		want string
	}{
		{none, platform.Env{}, "qits tui needs an interactive terminal."},
		{good, platform.Env{"TERM": "dumb"}, "qits tui needs an interactive terminal."},
		{good, platform.Env{noScreen: "0"}, "qits tui needs an interactive terminal."},
		{small, platform.Env{}, "qits tui needs at least 80x24 and this terminal is 79x24."},
		{good, platform.Env{}, "no tree"},
	} {
		err := Command(func() (*catalog.Command, error) { return nil, fmt.Errorf("no tree") }).Run(context.Background(),
			&handwritten.Call{In: c.file, Out: c.file, Platform: &platform.Platform{Env: c.env}})
		if err == nil || err.Error() != c.want {
			t.Errorf("%v: %v", c.env, err)
		}
	}
}

func TestTheHeader(t *testing.T) {
	for want, env := range map[string]platform.Env{
		"qits tui · in platform · dev · not signed in": {"QITS_PLATFORM": "true"},
		"qits tui · in platform · qa · not signed in":  {"QITS_PLATFORM": "true", "QITS_ENV": "qa"},
		"qits tui · no session · not signed in":        {"XDG_CONFIG_HOME": t.TempDir()},
	} {
		if got := header(&platform.Platform{Env: env}); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	for charset, want := range map[string]bool{"de_DE.UTF-8": true, "C.utf8": true, "C": false, "": false} {
		if utf8Terminal(platform.Env{"LANG": charset}) != want {
			t.Error(charset)
		}
	}
}
