package attach

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

var target = Target{App: "githost", Path: "/githost/t", Label: "the box", Noun: "the shell"}

var ctx = context.Background()

func quick(t *testing.T) {
	before := waits
	waits = []time.Duration{time.Millisecond, 2 * time.Millisecond}
	t.Cleanup(func() { waits = before })
}

func say(c *websocket.Conn, text string) {
	_ = c.Write(ctx, websocket.MessageText, []byte(text))
}

// piped runs without a terminal.
func piped(s *testkit.Services) (ended bool, out, errs string, err error) {
	var o, e strings.Builder
	ended, err = Run(ctx, &handwritten.Call{In: strings.NewReader("x"), Out: &o, Err: &e, Platform: &platform.Platform{Env: s.Env()}}, target)
	return ended, o.String(), e.String(), err
}

func TestWithoutATerminalItOnlyPrints(t *testing.T) {
	quick(t)
	s := testkit.NewServices(t)
	times := 0
	s.Handle(target.Path, func(c *websocket.Conn) {
		times++
		say(c, fmt.Sprintf("time %d;", times))
		if times == 1 {
			_ = c.Write(ctx, websocket.MessageBinary, []byte("binary"))
			_ = c.Close(websocket.StatusGoingAway, "a release")
			return
		}
		_ = c.Close(websocket.StatusNormalClosure, "")
	})
	ended, out, errs, err := piped(s)
	if !ended || err != nil || out != "time 1;time 2;" {
		t.Error(ended, out, err)
	}
	if want := "qits: the socket closed (code 1001: a release); attaching again in 1ms\n" +
		"qits: attached again; all that the terminal holds comes again\nqits: the shell's terminal closed: the shell ended\n"; errs != want {
		t.Errorf("%q", errs)
	}
}

func TestNothingAnswers(t *testing.T) {
	quick(t)
	s := testkit.NewServices(t, "GET /githost/t", "500 {}")
	_, _, errs, err := piped(s)
	if err == nil || !strings.Contains(err.Error(), "gave up after 2 attempts. The shell may still run: attach again") || strings.Count(errs, "attaching again") != 2 {
		t.Error(err, errs)
	}
	if len(s.Asked()) != 3 {
		t.Error("one try and one after each wait")
	}
	s = testkit.NewServices(t, "GET /githost/t", `404 {"message":"no box"}`)
	if _, _, errs, err := piped(s); err == nil || !strings.Contains(err.Error(), "HTTP 404: no box") || errs != "" || len(s.Asked()) != 1 {
		t.Error("a refusal is final:", err, errs)
	}
	if _, err := Run(ctx, &handwritten.Call{Platform: &platform.Platform{Env: platform.Env{"HOME": t.TempDir()}}}, target); err == nil || !strings.Contains(err.Error(), "qits login") {
		t.Error(err)
	}
}

type closed struct{}

func (closed) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestAClosedStdout(t *testing.T) {
	s := testkit.NewServices(t)
	s.Socket(target.Path, "x")
	var errs strings.Builder
	ended, err := Run(ctx, &handwritten.Call{Out: closed{}, Err: &errs, Platform: &platform.Platform{Env: s.Env()}}, target)
	if ended || err != nil || errs.String() != "qits: stdout is closed; detached, the shell keeps running\n" {
		t.Error(ended, err, errs.String())
	}
}

// pseudoTerminal is both its ends: a person's and the program's.
func pseudoTerminal(t *testing.T) (person, program *os.File) {
	t.Helper()
	person, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { person.Close() })
	number, err := unix.IoctlGetInt(int(person.Fd()), unix.TIOCGPTN)
	if err == nil {
		err = unix.IoctlSetPointerInt(int(person.Fd()), unix.TIOCSPTLCK, 0)
	}
	if err == nil {
		program, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { program.Close() })
	return person, program
}

func size(t *testing.T, of *os.File, width, height uint16) {
	if err := unix.IoctlSetWinsize(int(of.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: width, Row: height}); err != nil {
		t.Fatal(err)
	}
}

func TestInATerminal(t *testing.T) {
	quick(t)
	person, program := pseudoTerminal(t)
	size(t, person, 90, 24)
	before, err := term.GetState(int(program.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	s := testkit.NewServices(t)
	got := make(chan string, 100)
	drop := make(chan bool)
	s.Handle(target.Path, func(c *websocket.Conn) {
		go func() {
			if <-drop {
				_ = c.CloseNow()
			}
		}()
		for {
			_, message, err := c.Read(ctx)
			if err != nil {
				got <- fmt.Sprint(websocket.CloseStatus(err))
				return
			}
			got <- string(message)
		}
	})
	next := func(want string) {
		t.Helper()
		select {
		case message := <-got:
			if message != want {
				t.Errorf("got %s, want %s", message, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("nothing came, want", want)
		}
	}
	type outcome struct {
		ended bool
		err   error
	}
	var out, errs strings.Builder
	over := make(chan outcome, 1)
	go func() {
		ended, err := Run(ctx, &handwritten.Call{In: program, Terminal: true, Out: &out, Err: &errs, Platform: &platform.Platform{Env: s.Env()}}, target)
		over <- outcome{ended, err}
	}()
	next(`{"cols":90,"rows":24,"type":"resize","viewer":"terminal"}`)
	fmt.Fprint(person, "ls\r\x03") // Ctrl-C is the other side's
	next(`{"data":"ls\r\u0003","type":"data"}`)
	person.WriteString("a\xc3") // a character may come in two reads
	next(`{"data":"a","type":"data"}`)
	person.WriteString("\xa9")
	next(`{"data":"é","type":"data"}`)
	size(t, person, 100, 30)
	_ = syscall.Kill(os.Getpid(), syscall.SIGWINCH)
	next(`{"cols":100,"rows":30,"type":"resize","viewer":"terminal"}`)
	drop <- true
	next("StatusCode(-1)")
	next(`{"cols":100,"rows":30,"type":"resize","viewer":"terminal"}`)
	fmt.Fprint(person, "x\x1dnever sent")
	next(`{"data":"x","type":"data"}`)
	next("StatusNormalClosure")
	if o := <-over; o.ended || o.err != nil {
		t.Error(o)
	}
	if out.String() != clearScreen {
		t.Errorf("%q", out.String())
	}
	if text := errs.String(); !strings.HasPrefix(text, "qits: attached to the box; Ctrl-] detaches\r\n") || !strings.HasSuffix(text, "qits: detached; the shell keeps running\n") {
		t.Errorf("%q", text)
	}
	if after, err := term.GetState(int(program.Fd())); err != nil || *after != *before {
		t.Error("the terminal is not as it was", err)
	}
}

// printed tells when something is printed.
type printed chan bool

func (p printed) Write(text []byte) (int, error) { p <- true; return len(text), nil }

// The keys and the detach key come while an earlier message is still on its
// way. Many times, because the loop then takes either one first.
func TestKeysBeforeTheDetachKeyArrive(t *testing.T) {
	s := testkit.NewServices(t)
	read := make(chan bool)
	got := make(chan string, 3)
	s.Handle(target.Path, func(c *websocket.Conn) {
		c.SetReadLimit(-1)
		say(c, "hello")
		<-read
		for {
			_, message, err := c.Read(ctx)
			if err != nil {
				got <- fmt.Sprint(websocket.CloseStatus(err))
				return
			}
			got <- string(message)
		}
	})
	for range 10 {
		pf := &platform.Platform{Env: s.Env()}
		socket, err := pf.Socket(ctx, platform.Request{App: target.App, Path: target.Path})
		if err != nil {
			t.Fatal(err)
		}
		out := make(printed, 1)
		a := &attachment{Target: target, call: &handwritten.Call{Out: out}, keys: make(chan string, 2)}
		person, leave := context.WithCancelCause(ctx)
		over := make(chan error, 1)
		go func() { over <- a.attached(person, socket) }()
		<-out
		a.keys <- strings.Repeat("a", 16<<20) // more than the socket holds
		for len(a.keys) > 0 {
			time.Sleep(time.Millisecond)
		}
		a.keys <- "x"
		leave(errDetached)
		read <- true
		<-got
		if message := <-got; message != `{"data":"x","type":"data"}` {
			t.Fatalf("got %s, want the x", message)
		}
		if message := <-got; message != "StatusNormalClosure" {
			t.Errorf("got %s", message)
		}
		if err := <-over; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}
}

func TestASignalStopsIt(t *testing.T) {
	s := testkit.NewServices(t)
	s.Handle(target.Path, func(c *websocket.Conn) {
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		_, _, _ = c.Read(ctx)
	})
	if ended, _, errs, err := piped(s); ended || err != nil || errs != "qits: stopped; the shell keeps running\n" {
		t.Error(ended, err, errs)
	}
}
