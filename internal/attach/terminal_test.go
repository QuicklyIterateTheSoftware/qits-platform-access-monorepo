package attach

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

type outcome struct {
	ended bool
	err   error
}

// text may be written and read at once.
type text struct {
	mu  sync.Mutex
	all bytes.Buffer
}

func (t *text) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.all.Write(p)
}

func (t *text) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.all.String()
}

func attached(t *testing.T, remote *testkit.Remote, in io.Reader, terminal bool, out io.Writer) (result chan outcome, said *text) {
	t.Helper()
	waits = []time.Duration{time.Millisecond, 2 * time.Millisecond}
	said = &text{}
	call := &handwritten.Call{In: in, Terminal: terminal, Out: out, Err: said,
		Platform: &platform.Platform{Env: platform.Env{"QITS_TOKEN": "made-up", "QITS_WORKSPACES_URL": remote.URL}}}
	result = make(chan outcome, 1)
	go func() {
		ended, err := Run(context.Background(), call, Target{App: "workspaces", Path: "/t/1", Label: "command 1", Noun: "the command"})
		result <- outcome{ended, err}
	}()
	return result, said
}

func (o outcome) want(t *testing.T, ended bool, message string) {
	t.Helper()
	if o.ended != ended || (o.err == nil) != (message == "") || o.err != nil && !strings.Contains(o.err.Error(), message) {
		t.Errorf("ended %t, %v", o.ended, o.err)
	}
}

func wait(t *testing.T, result chan outcome) outcome {
	t.Helper()
	select {
	case o := <-result:
		return o
	case <-time.After(20 * time.Second):
		t.Fatal("it did not return")
	}
	return outcome{}
}

func TestATerminal(t *testing.T) {
	remote, screen := testkit.NewRemote(t), testkit.NewTerminal(t, 90, 24)
	before := screen.Mode()
	result, said := attached(t, remote, screen.Program, true, screen.Program)
	first := remote.Next()
	if m := first.Get(); m.Type != "resize" || m.Cols != 90 || m.Rows != 24 {
		t.Error(m)
	}
	if screen.Mode() == before {
		t.Error("the terminal is not raw")
	}
	first.Print("hello \x1b[31mred\r\n")
	if shown := screen.Until("red\r\n"); shown != "hello \x1b[31mred\r\n" {
		t.Errorf("%q", shown)
	}
	screen.Type("ls\r\x03") // Ctrl-C goes there, not here
	typed := ""
	for typed != "ls\r\x03" {
		typed += first.Get().Data
	}
	screen.Type("ü"[:1]) // half a letter waits for the rest
	screen.Type("ü"[1:] + "!")
	for typed = ""; typed != "ü!"; {
		typed += first.Get().Data
	}
	screen.Resize(100, 30)
	if err := syscall.Kill(os.Getpid(), syscall.SIGWINCH); err != nil {
		t.Fatal(err)
	}
	if m := first.Get(); m.Cols != 100 || m.Rows != 30 {
		t.Error(m)
	}

	// A connection that drops is made again, and the screen begins anew.
	_ = first.CloseNow()
	second := remote.Next()
	if m := second.Get(); m.Cols != 100 {
		t.Error(m)
	}
	second.Print("replayed")
	if shown := screen.Until("replayed"); shown != clearScreen+"replayed" {
		t.Errorf("%q", shown)
	}
	left := make(chan websocket.StatusCode, 1)
	go func() { left <- second.Left() }()
	screen.Type("x\x1dy")
	wait(t, result).want(t, false, "")
	if code := <-left; code != websocket.StatusNormalClosure {
		t.Error(code)
	}
	if screen.Mode() != before {
		t.Error("the terminal is not as it was")
	}
	for _, part := range []string{"qits: attached to command 1; Ctrl-] detaches\r\n", "; attaching again in 1ms\r\n", "qits: detached; the command keeps running\n"} {
		if !strings.Contains(said.String(), part) {
			t.Errorf("%q is not in %q", part, said)
		}
	}
}

func TestSignalsGiveTheTerminalBack(t *testing.T) {
	for _, s := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		remote, screen := testkit.NewRemote(t), testkit.NewTerminal(t, 90, 24)
		before := screen.Mode()
		result, said := attached(t, remote, screen.Program, true, screen.Program)
		connection := remote.Next()
		connection.Get()
		go connection.Left()
		if err := syscall.Kill(os.Getpid(), s); err != nil {
			t.Fatal(err)
		}
		wait(t, result).want(t, false, "")
		if screen.Mode() != before || !strings.Contains(said.String(), "stopped; the command keeps running") {
			t.Errorf("%s: %s", s, said)
		}
	}
}

func TestTheEndOfTheCommand(t *testing.T) {
	remote, screen := testkit.NewRemote(t), testkit.NewTerminal(t, 0, 0)
	before := screen.Mode()
	result, said := attached(t, remote, screen.Program, true, screen.Program)
	connection := remote.Next()
	if m := connection.Get(); m.Cols != 100 || m.Rows != 30 { // it does not know its size
		t.Error(m)
	}
	_ = connection.Close(websocket.StatusNormalClosure, "")
	wait(t, result).want(t, true, "")
	if screen.Mode() != before || !strings.HasSuffix(said.String(), "qits: the command's terminal closed: the command ended\n") {
		t.Errorf("%q", said)
	}
}

// Without a terminal it prints and sends nothing.
func TestAPipe(t *testing.T) {
	remote := testkit.NewRemote(t)
	out := &text{}
	result, said := attached(t, remote, strings.NewReader("typed"), false, out)
	first := remote.Next()
	first.Print("one ")
	if err := first.Write(context.Background(), websocket.MessageBinary, []byte("no text")); err != nil {
		t.Fatal(err)
	}
	_ = first.Close(websocket.StatusCode(4001), "lost\x1b[2J")
	second := remote.Next()
	second.Print("two")
	got := make(chan websocket.StatusCode, 1)
	go func() { got <- second.Left() }()
	_ = second.Close(websocket.StatusNormalClosure, "")
	wait(t, result).want(t, true, "")
	if out.String() != "one two" {
		t.Errorf("%q", out)
	}
	if !strings.Contains(said.String(), "the socket closed (code 4001: lost); attaching again in 1ms\nqits: attached again") {
		t.Errorf("%q", said)
	}
}

type closed struct{}

func (closed) Write([]byte) (int, error) { return 0, syscall.EPIPE }

func TestAClosedStdout(t *testing.T) {
	remote := testkit.NewRemote(t)
	result, said := attached(t, remote, strings.NewReader(""), false, closed{})
	connection := remote.Next()
	connection.Print("x")
	wait(t, result).want(t, false, "")
	if !strings.Contains(said.String(), "stdout is closed; detached, the command keeps running") {
		t.Error(said)
	}
}

func TestRefusals(t *testing.T) {
	remote, screen := testkit.NewRemote(t), testkit.NewTerminal(t, 90, 24)
	before := screen.Mode()
	asked := 0
	status := http.StatusNotFound
	remote.Refuse = func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(status)
		fmt.Fprint(w, `{"message":"no such command"}`)
	}
	result, _ := attached(t, remote, screen.Program, true, screen.Program)
	wait(t, result).want(t, false, "answered HTTP 404: no such command")
	if asked != 1 || screen.Mode() != before {
		t.Error(asked, "calls, or the terminal is not as it was")
	}
	asked, status = 0, http.StatusBadGateway // may go away
	result, _ = attached(t, remote, screen.Program, true, screen.Program)
	wait(t, result).want(t, false, "gave up after 2 attempts. The command may still run: attach again")
	if asked != 3 || screen.Mode() != before {
		t.Error(asked, "calls, or the terminal is not as it was")
	}
	_, err := Run(context.Background(), &handwritten.Call{Platform: &platform.Platform{Env: platform.Env{"QITS_TOKEN": "x"}}}, Target{App: "workspaces"})
	if err == nil || !strings.Contains(err.Error(), "QITS_DOMAIN is not set") {
		t.Error(err)
	}
}
