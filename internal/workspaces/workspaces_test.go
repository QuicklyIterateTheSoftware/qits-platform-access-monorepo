package workspaces

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestLog(t *testing.T) {
	const at = "GET /workspaces/api/technical-processes/p%2F1/events"
	frames := []string{`{"kind":"segment-open","segment":"pull"}`, `{"kind":"ping"}`, `{"kind":"line","segment":"pull","line":"a \u001b[2Jb <c>"}`, `{"kind":"line","line":"d"}`,
		`{"kind":"segment-settled","segment":"pull","status":"OK","hint":"h"}`, `{"kind":"segment-settled","segment":"x"}`, `{"kind":"new"}`, `nonsense`}
	stream := ": hello\n\nevent: a\nid: 1\ndata: " + strings.Join(frames, "\r\n\r\ndata:") + "\n\n"
	done := stream + "data: {\"kind\":\ndata: \"done\",\"status\":\"OK\"}\n\ndata: {\"kind\":\"line\",\"line\":\"never\"}\n\n"
	const shown = "== pull\npull  a b <c>\nd\n== pull: OK (h)\n== x: settled\n"
	w := clitest.New(t, Commands, at, done)
	if out, errs, exit := w.Run("", "workspaces log p/1"); out != shown+"== done: OK\n" || errs != "" || exit != 0 {
		t.Errorf("%q %q %d", out, errs, exit)
	}
	out, _, _ := w.Run("", "workspaces log p/1 -o json")
	if want := `{"kind":"segment-open","segment":"pull"}` + "\n" + `{"kind":"line","segment":"pull","line":"a \u001B[2Jb <c>"}` + "\n"; !strings.HasPrefix(out, want) || strings.Contains(out, "ping") {
		t.Error(out)
	}
	if out, _, exit := clitest.New(t, Commands, at, stream).Run("", "workspaces log p/1"); out != shown || exit != 0 {
		t.Error(out, exit)
	}
	w.Want("", "workspaces log x", 1, "HTTP 501")
	w.Want("", "workspaces log", 2, "'<process>'")
}

// line runs one of the commands with streams of the test's own.
func line(t *testing.T, address string, out *bytes.Buffer, args ...string) error {
	t.Helper()
	tree := []handwritten.Command{}
	tree = append(tree, Commands...)
	for _, c := range tree {
		if words := strings.Fields(c.Command.Command); len(args) >= len(words) && slices.Equal(args[:len(words)], words) {
			values := map[string]any{"process": "p1"}
			for _, arg := range args[len(words):] {
				name, value, _ := strings.Cut(arg, "=")
				values[name] = value
				if value == "" {
					values[name] = true
				}
			}
			return c.Run(context.Background(), &handwritten.Call{Line: &command.Line{Values: values}, In: strings.NewReader(""), Out: out, Err: out,
				Platform: &platform.Platform{Env: platform.Env{"QITS_TOKEN": "made-up", "QITS_WORKSPACES_URL": address}}})
		}
	}
	t.Fatal(args)
	return nil
}

func TestALogThatIsCutOrStopped(t *testing.T) {
	cut := make(chan bool, 1)
	begun := make(chan bool, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("data: {\"kind\":\"line\",\"line\":\"one\"}\n\n"))
		w.(http.Flusher).Flush()
		begun <- true
		select {
		case <-cut:
			panic(http.ErrAbortHandler)
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	var out bytes.Buffer
	cut <- true
	if err := line(t, server.URL, &out, "workspaces", "log"); err == nil || err.Error() != "The log stream of p1 dropped before the process ended." || out.String() != "one\n" {
		t.Error(err, out.String())
	}
	<-begun
	ended := make(chan error, 1)
	go func() { ended <- line(t, server.URL, &out, "workspaces", "log") }()
	<-begun
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

func TestSignIn(t *testing.T) {
	const at = "POST /workspaces/container/1/agents/sign-in"
	w := clitest.New(t, Commands, at, `{"command":{"id":"c1"}}`, "GET /workspaces/container/1/terminal/commands/c1", "404 {}")
	if got := w.Want("", "workspaces agents sign-in open --workspace 1 --harness claude", 0, "command c1. Attach to it with `qits workspaces attach c1 --workspace 1`."); got[0] != at+` {"agentType":"CLAUDE"}` {
		t.Error(got)
	}
	if got := w.Want("", "workspaces agents sign-in open --workspace 1 -o json", 0, `"id" : "c1"`); got[0] != at+" {}" {
		t.Error(got)
	}
	w.Want("", "workspaces agents sign-in open --workspace 1 --harness x", 2, "[CLAUDE, KIMI, AGY]")
	w.Want("", "workspaces agents sign-in open --workspace 2", 1, "HTTP 501")
	w.Want("", "workspaces agents sign-in open --workspace 1 --attach", 1, "command c1. Attaching.\n", "HTTP 404")
	w.Handed = "x"
	if got := w.Want("", "workspaces agents sign-in open --workspace 1 --attach", 2, "Attaching needs a terminal"); len(got) > 0 {
		t.Error(got)
	}
	clitest.New(t, Commands, at, `{}`).Want("", "workspaces agents sign-in open --workspace 1 --attach", 1, "there is nothing to attach to")
}

func TestAttach(t *testing.T) {
	remote := testkit.NewRemote(t)
	var out bytes.Buffer
	ended := make(chan error, 1)
	go func() {
		ended <- line(t, remote.URL, &out, "workspaces", "attach", "command=c1", "workspace=3")
	}()
	connection := remote.Next()
	connection.Print("hello")
	go connection.Left()
	_ = connection.Close(websocket.StatusNormalClosure, "")
	if err := <-ended; err != nil || remote.Path != "/workspaces/container/3/terminal/commands/c1" ||
		out.String() != "helloqits: the command's terminal closed: the command ended\n" {
		t.Error(err, remote.Path, out.String())
	}
}

// A process may say nothing for long.
func TestALogMayBeSilent(t *testing.T) {
	w := clitest.New(t, Commands)
	w.Silence = 20 * time.Millisecond
	w.Config.Handler = testkit.Pauses(200*time.Millisecond, "text/event-stream", "data: {\"kind\":\"line\",\"line\":\"one\"}\n\n", "data: {\"kind\":\"done\",\"status\":\"OK\"}\n\n")
	w.Want("", "workspaces log p1", 0, "one\n== done: OK\n")
}
