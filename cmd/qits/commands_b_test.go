package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/sys/unix"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func built(t *testing.T) string {
	binary := filepath.Join(t.TempDir(), "qits")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	return binary
}

func environment(t *testing.T, of map[string]string) (home string, env []string) {
	home = t.TempDir()
	env = []string{"HOME=" + home, "TMPDIR=" + t.TempDir(), "TZ=UTC"}
	for name, value := range of {
		env = append(env, name+"="+value)
	}
	return home, env
}

// The real program, attached in a terminal of its own.
func TestAttachInATerminal(t *testing.T) {
	binary := built(t)
	for name, end := range map[string]struct {
		act  func(*testkit.Terminal, *os.Process, testkit.Connection)
		says string
	}{
		"Ctrl-]":  {func(s *testkit.Terminal, _ *os.Process, _ testkit.Connection) { s.Type("\x1d") }, "qits: detached; the harness keeps running"},
		"SIGTERM": {func(_ *testkit.Terminal, p *os.Process, _ testkit.Connection) { p.Signal(syscall.SIGTERM) }, "qits: stopped; the harness keeps running"},
		"SIGHUP":  {func(_ *testkit.Terminal, p *os.Process, _ testkit.Connection) { p.Signal(syscall.SIGHUP) }, "qits: stopped; the harness keeps running"},
		"the end": {func(_ *testkit.Terminal, _ *os.Process, c testkit.Connection) {
			c.Close(websocket.StatusNormalClosure, "")
		}, "qits: the harness's terminal closed: the harness ended"},
	} {
		t.Run(name, func(t *testing.T) {
			remote, screen := testkit.NewRemote(t), testkit.NewTerminal(t, 90, 24)
			before := screen.Mode()
			command := exec.Command(binary, "agents", "attach", "a1")
			_, command.Env = environment(t, map[string]string{"QITS_TOKEN": "made-up", "QITS_WORKSPACES_URL": remote.URL})
			command.Stdin, command.Stdout, command.Stderr = screen.Program, screen.Program, screen.Program
			command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true} // so that it gets SIGWINCH and Ctrl-C
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			connection := remote.Next()
			if m := connection.Get(); m.Cols != 90 || m.Rows != 24 {
				t.Error(m)
			}
			screen.Until("qits: attached to agent a1; Ctrl-] detaches\r\n")
			if screen.Mode().Lflag&(unix.ICANON|unix.ECHO|unix.ISIG) != 0 {
				t.Error("the terminal is not raw")
			}
			screen.Type("\x03")
			if m := connection.Get(); m.Data != "\x03" {
				t.Error(m)
			}
			screen.Resize(70, 20)
			if m := connection.Get(); m.Cols != 70 || m.Rows != 20 {
				t.Error(m)
			}
			connection.Print("shown\r\n")
			screen.Until("shown\r\n")
			go connection.Left()
			end.act(screen, command.Process, connection)
			if err := command.Wait(); err != nil {
				t.Error(err)
			}
			screen.Until(end.says)
			if screen.Mode() != before {
				t.Error("the terminal is not as it was")
			}
		})
	}
}

// A hook answers from what it has, and the process it starts brings the rest.
func TestTheHookRefreshesInTheBackground(t *testing.T) {
	services := testkit.NewServices(t, "GET /projects/api/projects", `{"entries":[{"project":{"slug":"other"}}]}`)
	settings := services.Env()
	settings["QITS_LANDING_URL"] = "https://l"
	binary := built(t)
	home, env := environment(t, settings)
	run := func() string {
		command := exec.Command(binary, "agents", "claude", "hook", "work-links")
		command.Env, command.Stdin = env, strings.NewReader(`{"delta":"qits-1 other-1"}`)
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if got := run(); got != `{"hookSpecificOutput":{"hookEventName":"MessageDisplay","displayContent":"[qits-1](https://l/projects/qits/work/detail/qits-1) other-1"}}`+"\n" {
		t.Error(got)
	}
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(run(), "[other-1]"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the refresh did not come")
		}
	}
	if raw, err := os.ReadFile(filepath.Join(home, ".cache/qits/work-links.json")); string(raw) != `{"slugs":["other"]}` {
		t.Error(string(raw), err)
	}
}

// What an agent types most, through the real program.
func TestWorkThroughTheProgram(t *testing.T) {
	services := testkit.NewServices(t, "GET /projects/api/projects/qits/work", `{"entities":[{"qualifiedId":"qits-1","archetype":"TICKET","status":"REFINED","title":"First"}]}`,
		"POST /projects/api/work", `{"qualifiedId":"qits-2"}`)
	binary := built(t)
	_, env := environment(t, services.Env())
	run := func(stdin string, args ...string) string {
		command := exec.Command(binary, args...)
		command.Env, command.Stdin = env, strings.NewReader(stdin)
		out, _ := command.CombinedOutput()
		return string(out)
	}
	if got := run("", "work", "list", "--project", "qits"); got != "ID      ARCHETYPE  STATUS   TITLE  UPDATED\nqits-1  TICKET     REFINED  First  -\n" {
		t.Error(got)
	}
	if got := run(`{"title":"x"}`, "work", "create", "--archetype", "ticket", "-o", "json"); got != "{\n  \"qualifiedId\" : \"qits-2\"\n}\n" {
		t.Error(got)
	}
	if got := run("", "agents", "-h"); !strings.Contains(got, "An agent is named by a work item (qits-123), or by its own id") || !strings.Contains(got, "\n  attach") {
		t.Error(got)
	}
}
