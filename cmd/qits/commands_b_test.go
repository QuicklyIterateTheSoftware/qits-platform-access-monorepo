package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

// The real program, attached in a terminal of its own (wrapped TUI, --raw TTY, and non-TTY pipe).
func TestAttachInATerminal(t *testing.T) {
	binary := built(t)

	// 1. Wrapped TUI attach on a TTY (agent id and --work).
	t.Run("wrapped TUI", func(t *testing.T) {
		type wsServer struct {
			*testkit.Remote
			setState func(string)
			conns    chan testkit.Connection
		}
		startServer := func(t *testing.T) *wsServer {
			t.Helper()
			var mu sync.Mutex
			runState := "RUNNING"
			done := make(chan struct{})
			t.Cleanup(func() { close(done) })
			s := &wsServer{
				Remote: testkit.NewRemote(t),
				setState: func(st string) {
					mu.Lock()
					runState = st
					mu.Unlock()
				},
				conns: make(chan testkit.Connection, 8),
			}
			s.Refuse = func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer made-up" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case "/workspaces/api/adhoc/agents", "/workspaces/api/agents":
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(map[string]string{"message": "forbidden"})
				case "/workspaces/api/agents/a1", "/workspaces/api/agents/qits-9":
					mu.Lock()
					st := runState
					mu.Unlock()
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"agentId":        "a1",
						"entityId":       "qits-9",
						"name":           "worker-1",
						"kind":           "WORKER",
						"projectSlug":    "qits",
						"harness":        "CLAUDE",
						"workspaceRowId": 20,
						"runState":       st,
						"phase":          "READY",
						"activity":       "IDLE",
					})
				case "/workspaces/api/workspaces/20":
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(map[string]any{"workspace": map[string]string{"targetName": "node-1"}})
				case "/workspaces/agent/a1/terminal":
					s.Path = r.URL.Path
					socket, err := websocket.Accept(w, r, nil)
					if err != nil {
						t.Error(err)
						return
					}
					s.conns <- testkit.Connection{Conn: socket}
					<-done
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}
			return s
		}

		readMsg := func(t *testing.T, c testkit.Connection) testkit.Message {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			_, raw, err := c.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var m testkit.Message
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			return m
		}
		waitMsg := func(t *testing.T, c testkit.Connection, desc string, match func(testkit.Message) bool) testkit.Message {
			t.Helper()
			for {
				m := readMsg(t, c)
				if match(m) {
					return m
				}
			}
		}

		for name, tc := range map[string]struct {
			args []string
			act  func(*testing.T, *testkit.Terminal, *os.Process, testkit.Connection, func(string))
		}{
			"Ctrl-]": {
				args: []string{"agents", "attach", "a1"},
				act:  func(_ *testing.T, s *testkit.Terminal, _ *os.Process, _ testkit.Connection, _ func(string)) { s.Type("\x1d") },
			},
			"--work Ctrl-]": {
				args: []string{"agents", "attach", "--work", "qits-9"},
				act:  func(_ *testing.T, s *testkit.Terminal, _ *os.Process, _ testkit.Connection, _ func(string)) { s.Type("\x1d") },
			},
			"SIGTERM": {
				args: []string{"agents", "attach", "a1"},
				act:  func(_ *testing.T, _ *testkit.Terminal, p *os.Process, _ testkit.Connection, _ func(string)) { _ = p.Signal(syscall.SIGTERM) },
			},
			"SIGHUP": {
				args: []string{"agents", "attach", "a1"},
				act:  func(_ *testing.T, _ *testkit.Terminal, p *os.Process, _ testkit.Connection, _ func(string)) { _ = p.Signal(syscall.SIGHUP) },
			},
			"the end": {
				args: []string{"agents", "attach", "a1"},
				act: func(_ *testing.T, s *testkit.Terminal, _ *os.Process, c testkit.Connection, setState func(string)) {
					setState("STOPPED")
					_ = c.Close(websocket.StatusNormalClosure, "")
					s.Until("has ended")
					s.Type("q")
				},
			},
		} {
			t.Run(name, func(t *testing.T) {
				srv, screen := startServer(t), testkit.NewTerminal(t, 90, 24)
				before := screen.Mode()
				command := exec.Command(binary, tc.args...)
				_, command.Env = environment(t, map[string]string{
					"QITS_TOKEN":          "made-up",
					"QITS_WORKSPACES_URL": srv.URL,
					"DOCKER_HOST":         "unix:///nonexistent/docker.sock",
				})
				command.Stdin, command.Stdout, command.Stderr = screen.Program, screen.Program, screen.Program
				command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
				if err := command.Start(); err != nil {
					t.Fatal(err)
				}
				var conn testkit.Connection
				select {
				case conn = <-srv.conns:
				case <-time.After(20 * time.Second):
					t.Fatal("no websocket connection came")
				}
				// Wrapped TUI takes 2 header rows on a 90x24 screen (initial resize is 90x21 then redraw to 90x22).
				waitMsg(t, conn, "initial resize", func(m testkit.Message) bool { return m.Type == "resize" && m.Cols == 90 && m.Rows == 22 })
				if err := conn.Write(t.Context(), websocket.MessageText, []byte("harness-ready\r\n")); err != nil {
					t.Fatal(err)
				}
				screen.Until("F3 agent")
				screen.Until("harness-ready")
				if screen.Mode().Lflag&(unix.ICANON|unix.ECHO|unix.ISIG) != 0 {
					t.Error("the terminal is not raw")
				}
				screen.Type("hi")
				waitMsg(t, conn, "typed data", func(m testkit.Message) bool { return m.Type == "data" && m.Data == "hi" })
				screen.Resize(70, 20)
				waitMsg(t, conn, "resized", func(m testkit.Message) bool { return m.Type == "resize" && m.Cols == 70 && m.Rows == 18 })
				go func() {
					for {
						if _, _, err := conn.Read(t.Context()); err != nil {
							return
						}
					}
				}()
				tc.act(t, screen, command.Process, conn, srv.setState)
				if err := command.Wait(); err != nil {
					t.Error(err)
				}
				if screen.Mode() != before {
					t.Error("the terminal is not as it was")
				}
			})
		}
	})

	// 2. Raw TTY attach (--raw): preserves exact bare WebSocket behavior.
	t.Run("raw TTY", func(t *testing.T) {
		for name, end := range map[string]struct {
			act  func(*testkit.Terminal, *os.Process, testkit.Connection)
			says string
		}{
			"Ctrl-]":  {func(s *testkit.Terminal, _ *os.Process, _ testkit.Connection) { s.Type("\x1d") }, "qits: detached; the harness keeps running"},
			"SIGTERM": {func(_ *testkit.Terminal, p *os.Process, _ testkit.Connection) { _ = p.Signal(syscall.SIGTERM) }, "qits: stopped; the harness keeps running"},
			"SIGHUP":  {func(_ *testkit.Terminal, p *os.Process, _ testkit.Connection) { _ = p.Signal(syscall.SIGHUP) }, "qits: stopped; the harness keeps running"},
			"the end": {func(_ *testkit.Terminal, _ *os.Process, c testkit.Connection) {
				_ = c.Close(websocket.StatusNormalClosure, "")
			}, "qits: the harness's terminal closed: the harness ended"},
		} {
			t.Run(name, func(t *testing.T) {
				remote, screen := testkit.NewRemote(t), testkit.NewTerminal(t, 90, 24)
				before := screen.Mode()
				command := exec.Command(binary, "agents", "attach", "--raw", "a1")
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
	})

	// 3. Non-TTY piped streaming: uses raw WebSocket path automatically without --raw.
	t.Run("non-TTY pipe", func(t *testing.T) {
		remote := testkit.NewRemote(t)
		command := exec.Command(binary, "agents", "attach", "a1")
		_, command.Env = environment(t, map[string]string{"QITS_TOKEN": "made-up", "QITS_WORKSPACES_URL": remote.URL})
		var stdout, stderr bytes.Buffer
		command.Stdin = strings.NewReader("")
		command.Stdout, command.Stderr = &stdout, &stderr
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		conn := remote.Next()
		conn.Print("streamed-output\n")
		_ = conn.Close(websocket.StatusNormalClosure, "")
		if err := command.Wait(); err != nil {
			t.Fatalf("piped attach failed: %v stderr=%q", err, stderr.String())
		}
		if stdout.String() != "streamed-output\n" {
			t.Errorf("stdout = %q, want %q", stdout.String(), "streamed-output\n")
		}
		if !strings.Contains(stderr.String(), "the harness ended") {
			t.Errorf("stderr = %q", stderr.String())
		}
	})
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
	if got := run(); got != `{"hookSpecificOutput":{"hookEventName":"MessageDisplay","displayContent":"[qits-1](https://l/work/detail/qits-1) other-1"}}`+"\n" {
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
