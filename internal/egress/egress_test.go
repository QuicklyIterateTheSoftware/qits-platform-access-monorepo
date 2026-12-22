package egress

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

// start runs the listener on a free port and returns its address.
func start(t *testing.T, door string) (address string, stop func() int, errs *commandtest.Text) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out commandtest.Text
	errs = &commandtest.Text{}
	done := make(chan int, 1)
	go func() {
		done <- commandtest.RunTo(ctx, Commands(), map[string]string{"QITS_TOKEN": "made-up", "QITS_EGRESS_URL": door}, "", &out, errs,
			"egress", "forward", "--listen", "127.0.0.1:0")
	}()
	stop = func() int { cancel(); return <-done }
	t.Cleanup(cancel)
	return until(t, errs, `listening on (\S+),`), stop, errs
}

func until(t *testing.T, text *commandtest.Text, pattern string) string {
	t.Helper()
	for range 5000 {
		if found := regexp.MustCompile(pattern).FindStringSubmatch(text.String()); found != nil {
			return found[len(found)-1]
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no %s in %q", pattern, text.String())
	return ""
}

func dial(t *testing.T, address string) *net.TCPConn {
	t.Helper()
	c, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	return c.(*net.TCPConn)
}

func TestForward(t *testing.T) {
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/egress/api/forward" || r.Header.Get("Authorization") != "Bearer made-up" {
			t.Error(r.URL.Path)
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		remote := websocket.NetConn(r.Context(), socket, websocket.MessageBinary)
		first := make([]byte, 4)
		if _, err := io.ReadFull(remote, first); err != nil {
			return
		}
		switch string(first) {
		case "ends":
			_, _ = remote.Write([]byte("bye"))
			_ = remote.Close()
		case "drop":
		case "text":
			_ = socket.Write(r.Context(), websocket.MessageText, []byte("no bytes"))
			_, _, _ = socket.Read(r.Context())
		default:
			_, _ = remote.Write(first)
			_, _ = io.Copy(remote, remote)
		}
	}))
	defer door.Close()
	address, stop, errs := start(t, door.URL)

	// Two connections at once, more bytes than one message holds.
	one, two := dial(t, address), dial(t, address)
	big := strings.Repeat("0123456789", 100_000)
	go func() { _, _ = io.WriteString(one, big) }()
	_, _ = io.WriteString(two, "hello")
	got := make([]byte, 5)
	if _, err := io.ReadFull(two, got); err != nil || string(got) != "hello" {
		t.Error(string(got), err)
	}
	all := make([]byte, len(big))
	if _, err := io.ReadFull(one, all); err != nil || string(all) != big {
		t.Error("the bytes are not the same", err)
	}
	one.Close()
	for sent, want := range map[string]string{"ends": "bye", "drop": "", "text": ""} {
		c := dial(t, address)
		_, _ = io.WriteString(c, sent)
		if got, err := io.ReadAll(c); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", sent, got, err)
		}
	}
	// Stopping closes what is open.
	if exit := stop(); exit != 0 || !strings.HasSuffix(errs.String(), "qits egress forward: stopped\n") {
		t.Error(exit, errs.String())
	}
	if _, err := two.Read(got); err == nil {
		t.Error("the connection is still open")
	}
}

// A refused connection is closed and named; the listener goes on.
func TestARefusedConnection(t *testing.T) {
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }))
	defer door.Close()
	address, stop, errs := start(t, door.URL)
	for range 2 {
		if got, err := io.ReadAll(dial(t, address)); err != nil || len(got) > 0 {
			t.Error(got, err)
		}
	}
	until(t, errs, `(?s)HTTP 403.*closed the connection from 127.*HTTP 403.*(closed)`)
	if strings.Contains(errs.String(), "made-up") {
		t.Error("the token is printed")
	}
	stop()
}

func TestListen(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	env := map[string]string{"QITS_TOKEN": "made-up", "QITS_EGRESS_URL": "http://127.0.0.1:1"}
	for listen, exit := range map[string]int{"x": 2, ":80": 2, "::1:80": 2, "127.0.0.1:x": 2, "127.0.0.1:65536": 2, "no-such.invalid:1": 2, taken.Addr().String(): 1} {
		if got := commandtest.Run(Commands(), env, "", "egress", "forward", "--listen", listen); got.Exit != exit {
			t.Errorf("%s: %+v", listen, got)
		}
	}
	if got := commandtest.Run(Commands(), map[string]string{"QITS_PLATFORM": "true"}, "", "egress", "forward"); got.Exit != 2 {
		t.Errorf("without a credential: %+v", got)
	}
}
