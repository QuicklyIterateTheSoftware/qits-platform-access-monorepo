package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	// noScreen tells a command that the TUI runs it: `qits tui` then refuses.
	noScreen = "QITS_TUI"
	// WidthOf names how wide the output box is, for a command that a person ran.
	WidthOf = "QITS_TUI_WIDTH"
	// kept is how many lines of output stay.
	kept = 500
	// longest is where a line without an end is broken.
	longest = 16 << 10
	// grace is what a stopped command has to end by itself.
	grace = 500 * time.Millisecond
	// listLimit is for a command that lists values.
	listLimit = 60 * time.Second
)

// runner starts this program again for each command, so a command does what
// it does in a shell.
type runner struct {
	program func() string
	changed func() // there is something new to paint
	now     *run

	lists sync.WaitGroup // the commands that list values
	over  context.Context
	leave context.CancelFunc // ends the lists, and lets no new one start
}

func newRunner(program func() string, changed func()) *runner {
	r := &runner{program: program, changed: changed}
	r.over, r.leave = context.WithCancel(context.Background())
	return r
}

// run is one started command and its output.
type run struct {
	command *exec.Cmd
	ended   chan struct{}

	mu       sync.Mutex
	title    string
	lines    []string
	line     []byte // the last one, still without its end
	afterCR  bool
	stopped  bool
	announce func()
}

func (r *runner) command(args []string, stdin string) *exec.Cmd {
	c := exec.Command(r.program(), args...)
	c.Env = append(os.Environ(), noScreen+"=0")
	c.Stdin = strings.NewReader(stdin)
	// A session of its own: the command has no terminal, and all that it
	// starts ends with it.
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.WaitDelay = time.Second
	return c
}

// start stops the command before: there is one output box.
func (r *runner) start(args []string, streams bool, stdin string, width int) {
	r.stop()
	next := &run{command: r.command(args, stdin), ended: make(chan struct{}), title: "running", announce: r.changed}
	next.command.Env = append(next.command.Env, fmt.Sprintf("%s=%d", WidthOf, width))
	if streams {
		next.title = "streaming"
	}
	next.command.Stdout, next.command.Stderr = next, next
	r.now = next
	if err := next.command.Start(); err != nil {
		next.title, next.lines = "cannot start", []string{safetext.Line(err.Error())}
		close(next.ended)
		return
	}
	go func() {
		_ = next.command.Wait() // the state says how it ended
		next.mu.Lock()
		next.title = ending(next.command.ProcessState, next.stopped)
		next.mu.Unlock()
		close(next.ended)
		r.changed()
	}()
}

func ending(state *os.ProcessState, stopped bool) string {
	status, _ := state.Sys().(syscall.WaitStatus)
	switch {
	case stopped:
		return "stopped"
	case status.Signaled():
		return fmt.Sprintf("exit %d", 128+int(status.Signal()))
	}
	return fmt.Sprintf("exit %d", state.ExitCode())
}

func (r *runner) running() bool {
	if r.now == nil {
		return false
	}
	select {
	case <-r.now.ended:
		return false
	default:
		return true
	}
}

// stop ends the command and what it started.
func (r *runner) stop() {
	if !r.running() {
		return
	}
	r.now.mu.Lock()
	r.now.stopped = true
	r.now.mu.Unlock()
	group := -r.now.command.Process.Pid
	_ = syscall.Kill(group, syscall.SIGTERM)
	select {
	case <-r.now.ended:
	case <-time.After(grace):
		_ = syscall.Kill(group, syscall.SIGKILL)
		<-r.now.ended
	}
}

// end is for the end of the TUI: it ends all that runs. A list gets no SIGKILL.
// It may be refreshing the session, and a refresh that is cut short signs the
// person out. Such a list ends by itself after that.
func (r *runner) end() {
	r.leave()
	r.stop()
	ended := make(chan struct{})
	go func() {
		r.lists.Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(grace):
	}
}

// shown are the title and the lines of the output box.
func (r *runner) shown() (string, []string) {
	if r.now == nil {
		return "", nil
	}
	r.now.mu.Lock()
	defer r.now.mu.Unlock()
	lines := r.now.lines[:len(r.now.lines):len(r.now.lines)]
	if len(r.now.line) > 0 {
		lines = append(lines, safetext.Line(string(r.now.line)))
	}
	return r.now.title, lines
}

// Write takes the output of the command. A lone CR ends a line too.
func (r *run) Write(output []byte) (int, error) {
	r.mu.Lock()
	for _, b := range output {
		ends := b == '\r' || b == '\n' && !r.afterCR
		if ends || len(r.line) == longest {
			r.lines = append(r.lines, safetext.Line(string(r.line)))
			r.line = r.line[:0]
		}
		if b != '\r' && b != '\n' {
			r.line = append(r.line, b)
		}
		r.afterCR = b == '\r'
	}
	if len(r.lines) > 2*kept {
		r.lines = append([]string(nil), r.lines[len(r.lines)-kept:]...)
	}
	r.mu.Unlock()
	r.announce()
	return len(output), nil
}

// list runs a command that lists values, and returns what it prints.
func (r *runner) list(args []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), listLimit)
	defer cancel()
	if err := r.over.Err(); err != nil {
		return "", err
	}
	c := r.command(args, "")
	var out, errs bytes.Buffer
	c.Stdout, c.Stderr = &out, &errs
	if err := c.Start(); err != nil {
		return "", err
	}
	late := context.AfterFunc(ctx, func() { _ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL) })
	left := context.AfterFunc(r.over, func() { _ = syscall.Kill(-c.Process.Pid, syscall.SIGTERM) })
	err := c.Wait()
	left()
	switch {
	case !late():
		return "", errors.New("no answer in time")
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		first, _, _ := strings.Cut(strings.TrimSpace(errs.String()), "\n")
		if first == "" {
			first = err.Error()
		}
		return "", errors.New(safetext.Line(first))
	}
	return out.String(), nil
}
