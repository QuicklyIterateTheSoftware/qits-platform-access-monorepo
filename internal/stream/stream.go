// Package stream runs a command that prints until it is stopped, and connects
// again when the platform drops it.
package stream

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The waits before a new connection double from the first to the longest.
// Tests shorten them.
var (
	FirstWait   = time.Second
	LongestWait = 30 * time.Second
	// Idle: a connection that is silent for so long is dead.
	Idle = 60 * time.Second
)

// Stream is one run.
type Stream struct {
	call  *handwritten.Call
	name  string // of the command, for its notes
	what  string // it prints
	wait  time.Duration
	again bool // it was connected before
}

// errClosed ends the run: nobody reads stdout any more.
var errClosed = errors.New("stdout is closed")

// Run calls once for each connection. It ends with success on Ctrl-C and
// SIGTERM, and when stdout is closed; else with the first error that a new
// connection cannot help. what names what is printed: events.
func Run(ctx context.Context, call *handwritten.Call, name, what string, once func(context.Context, *Stream) error) error {
	ctx, stop := Stoppable(ctx)
	defer stop()
	s := &Stream{call: call, name: name, what: what, wait: FirstWait}
	for {
		err := once(ctx, s)
		switch {
		case ctx.Err() != nil:
			Note(call, s.name, "stopped")
			return nil
		case errors.Is(err, errClosed):
			Note(call, s.name, "stdout is closed; stopped")
			return nil
		case !platform.Transient(err):
			message, exit := err.Error(), failure.Failed
			var refused *failure.Error
			if errors.As(err, &refused) {
				exit = refused.Exit
			}
			Note(call, s.name, message)
			return &failure.Error{Exit: exit}
		}
		missed := ""
		if s.again {
			missed = " — " + what + " in the gap are missed (the stream has no replay)"
		}
		Note(call, s.name, fmt.Sprintf("%s; reconnecting in %s%s", err, seconds(s.wait), missed))
		select {
		case <-time.After(s.wait):
		case <-ctx.Done():
		}
		s.wait = min(2*s.wait, LongestWait)
	}
}

// Stoppable ends the context on Ctrl-C and SIGTERM. A closed stdout fails the
// write and no longer ends the program.
func Stoppable(ctx context.Context) (context.Context, func()) {
	pipe := make(chan os.Signal, 1)
	signal.Notify(pipe, syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	return ctx, func() {
		stop()
		signal.Stop(pipe)
	}
}

// Connected is called when a connection is open.
func (s *Stream) Connected(address string) {
	connected := "connected to "
	if s.again {
		connected = "connected again to "
	}
	s.again = true
	Note(s.call, s.name, connected+address)
}

// Alive is called when the other side has said something.
func (s *Stream) Alive() { s.wait = FirstWait }

// Say writes a note on stderr.
func (s *Stream) Say(note string) { Note(s.call, s.name, note) }

// Print writes a line to stdout. Its error ends the run.
func (s *Stream) Print(line string) error {
	if _, err := fmt.Fprintln(s.call.Out, line); err != nil {
		return errClosed
	}
	return nil
}

// Silent is the error of a connection that was silent for too long.
func Silent(kind string) error {
	return failure.Failedf("the %s sent nothing, not even a keepalive, for %s", kind, seconds(Idle))
}

func seconds(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%d s", int(d.Seconds()))
}

// Note writes a line on stderr that begins with the time and the command.
func Note(call *handwritten.Call, name, text string) {
	fmt.Fprintf(call.Err, "%s qits %s: %s\n", operation.Now(call).Local().Format("2006-01-02T15:04:05-07:00"), name, safetext.Text(text))
}
