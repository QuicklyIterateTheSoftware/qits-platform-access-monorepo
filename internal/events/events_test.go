package events

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/stream"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

// fast shortens the waits of a stream.
func fast(t *testing.T, idle time.Duration) {
	first, longest, quiet := stream.FirstWait, stream.LongestWait, stream.Idle
	stream.FirstWait, stream.LongestWait, stream.Idle = 10*time.Millisecond, 20*time.Millisecond, idle
	t.Cleanup(func() { stream.FirstWait, stream.LongestWait, stream.Idle = first, longest, quiet })
}

// follow runs `qits events` until it has printed the text on stdout or
// stderr, then stops it as Ctrl-C does.
func follow(t *testing.T, address, until string, args ...string) (commandtest.Outcome, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out, errs commandtest.Text
	seen := make(chan bool, 1)
	go func() {
		for ctx.Err() == nil && !strings.Contains(out.String()+errs.String(), until) {
			time.Sleep(time.Millisecond)
		}
		seen <- ctx.Err() == nil
		cancel()
	}()
	exit := commandtest.RunTo(ctx, Commands(), map[string]string{"QITS_TOKEN": "made-up", "QITS_EVENTS_URL": address}, "", &out, &errs, append([]string{"events"}, args...)...)
	cancel()
	return commandtest.Outcome{Out: out.String(), Err: errs.String(), Exit: exit}, <-seen
}

// The server drops the connection, fails, and comes back: the stream goes on.
func TestTheStreamComesBack(t *testing.T) {
	fast(t, 5*time.Second)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/events/api/stream?names=A,B%2F1" || r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("Authorization") != "Bearer made-up" {
			t.Error(r.URL.RequestURI(), r.Header)
		}
		say := func(text string) { fmt.Fprint(w, text); w.(http.Flusher).Flush() }
		switch calls.Add(1) {
		case 1:
			say(": hello\n\nid: 1\nevent: x\ndata: {\"name\":\"A\",\ndata: \"payload\":\"{\\\"n\\\":1}\"}\n\n")
			say("data: not json\r\n\r\ndata: {\"cut off")
			panic(http.ErrAbortHandler)
		case 2:
			w.WriteHeader(503)
		case 3:
			say("data:{\"name\":\"B\",\"payload\":\"plain\"}\n\n") // and it ends
		default:
			say("data: {\"payload\":5}\n\n")
			<-r.Context().Done()
		}
	}))
	defer server.Close()
	got, stopped := follow(t, server.URL, `{"payload":5}`, "--filter", "A,B/1,A")
	if want := "{\"name\":\"A\",\"payload\":{\"n\":1}}\n\"not json\"\n{\"name\":\"B\",\"payload\":\"plain\"}\n{\"payload\":5}\n"; got.Out != want || got.Exit != 0 || !stopped {
		t.Errorf("%+v", got)
	}
	notes := got.Err
	for _, want := range []string{"qits events: connected to http://", "qits events: the stream dropped (", "; reconnecting in 10 ms — events in the gap are missed (the stream has no replay)\n",
		"answered HTTP 503; reconnecting in 20 ms", "connected again to", "the stream ended; reconnecting in 10 ms", "qits events: stopped\n"} {
		if i := strings.Index(notes, want); i < 0 {
			t.Errorf("no %q in the rest of\n%s", want, got.Err)
		} else {
			notes = notes[i:]
		}
	}
}

func TestASilentStreamIsLeft(t *testing.T) {
	fast(t, 50*time.Millisecond)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	if got, _ := follow(t, server.URL, "not even a keepalive, for 50 ms; reconnecting"); got.Exit != 0 || !strings.Contains(got.Err, "the stream sent nothing") {
		t.Errorf("%+v", got)
	}
}

// A quiet event stream is not cut short by platform.Platform.Silence.
func TestAStreamMayBeSilent(t *testing.T) {
	fast(t, 5*time.Second)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		say := func(text string) { fmt.Fprint(w, text); w.(http.Flusher).Flush() }
		say("data: {\"name\":\"A\",\"payload\":\"{\\\"n\\\":1}\"}\n\n")
		select {
		case <-time.After(150 * time.Millisecond):
		case <-r.Context().Done():
			return
		}
		say("data: {\"name\":\"B\",\"payload\":\"{\\\"n\\\":2}\"}\n\n")
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out, errs commandtest.Text
	go func() {
		for ctx.Err() == nil && !strings.Contains(out.String(), `{"n":2}`) && calls.Load() <= 1 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	err := live(ctx, &handwritten.Call{
		Line:     &command.Line{Values: map[string]any{"filter": "*"}},
		In:       strings.NewReader(""),
		Out:      &out,
		Err:      &errs,
		Platform: &platform.Platform{Env: platform.Env{"QITS_TOKEN": "made-up", "QITS_EVENTS_URL": server.URL}, Err: &errs, Silence: 20 * time.Millisecond},
	})
	want := "{\"name\":\"A\",\"payload\":{\"n\":1}}\n{\"name\":\"B\",\"payload\":{\"n\":2}}\n"
	if err != nil || calls.Load() != 1 || out.String() != want || strings.Contains(errs.String(), "reconnecting") || strings.Contains(errs.String(), "nothing more came") {
		t.Errorf("err=%v calls=%d out=%q errOut=%q", err, calls.Load(), out.String(), errs.String())
	}
}

// A refusal ends the stream: a new connection would not help.
func TestTheStreamIsRefused(t *testing.T) {
	fast(t, time.Second)
	s := testkit.NewServices(t, "GET /events/api/stream", "403 {}")
	if got, stopped := follow(t, s.URL, "never"); got.Exit != 1 || stopped || !strings.Contains(got.Err, "HTTP 403") || len(s.Asked()) != 1 {
		t.Errorf("%+v", got)
	}
	for filter, want := range map[string]string{"Build*": "--filter takes exact event names", ",": "--filter names no event"} {
		if got, _ := follow(t, s.URL, "never", "--filter", filter); got.Exit != 2 || !strings.HasPrefix(got.Err, want) {
			t.Errorf("%+v", got)
		}
	}
	if got := commandtest.Run(Commands(), map[string]string{"QITS_PLATFORM": "true", "QITS_EVENTS_URL": s.URL}, "", "events"); got.Exit != 2 || len(s.Asked()) > 0 {
		t.Errorf("without a credential: %+v", got)
	}
}

func TestQuery(t *testing.T) {
	page := func(next string, ids ...string) string {
		var list []string
		for _, id := range ids {
			list = append(list, `{"id":"`+id+`","createdAt":"x","payload":"{\"n\":1}"}`)
		}
		return `{"events":[` + strings.Join(list, ",") + `],"nextCursor":` + next + `}`
	}
	log := "GET /events/api/events"
	window := []string{"--since", "2026-12-01T00:00:00Z", "--until", "2026-12-02T00:00:00.1Z"}
	run := func(s *testkit.Services, args ...string) commandtest.Outcome {
		return commandtest.Run(Commands(), s.Env(), "", append(append([]string{"events", "query"}, window...), args...)...)
	}
	s := testkit.NewServices(t, log, page(`"c1"`, "3", "2"), log, page(`null`, "1"))
	got := run(s, "--filter", "A,B", "--limit", "5")
	if got.Out != "window: 2026-12-01T00:00:00Z .. 2026-12-02T00:00:00.100Z\n{\"id\":\"1\",\"payload\":{\"n\":1}}\n{\"id\":\"2\",\"payload\":{\"n\":1}}\n{\"id\":\"3\",\"payload\":{\"n\":1}}\n" {
		t.Errorf("%+v", got)
	}
	if asked := s.Asked(); !slices.Equal(asked, []string{
		log + "?name=A,B&since=2026-12-01T00%3A00%3A00Z&order=desc&limit=5&cursor=2026-12-02T00%3A00%3A00.100001Z%2C0",
		log + "?name=A,B&since=2026-12-01T00%3A00%3A00Z&order=desc&limit=3&cursor=c1"}) {
		t.Errorf("%q", asked)
	}
	for _, c := range []struct{ limit, answer, out, err string }{
		{"2", page(`"c1"`, "3", "2"), `{"events":[{"id":"2","payload":{"n":1}},{"id":"3","payload":{"n":1}}],"truncated":true,"window":{"since":"2026-12-01T00:00:00Z","until":"2026-12-02T00:00:00.100Z"}}` + "\n", ""},
		{"1", page(`null`, "3", "2"), `{"events":[{"id":"3","payload":{"n":1}}],"truncated":true,"window":`, ""},
		{"1", `{}`, "", "answered without an events list."},
		{"9", page(`"c"`), "", "the log cannot be paged further."},
		{"9", "500 {}", "", "HTTP 500"},
	} {
		if got := run(testkit.NewServices(t, log, c.answer), "-o", "json", "--limit", c.limit); !strings.HasPrefix(got.Out, c.out) || !strings.Contains(got.Err, c.err) || (c.err != "") != (got.Exit == 1) {
			t.Errorf("%+v %+v", c, got)
		}
	}
	if got := run(testkit.NewServices(t, log, page(`"c"`, "1")), "--limit", "1"); !strings.HasSuffix(got.Out, "… truncated: 1 shown, more in the window\n") {
		t.Errorf("%+v", got)
	}
	s = testkit.NewServices(t)
	for line, want := range map[string]string{"--filter x*": "--filter takes", "--limit 0": "--limit is at least 1", "--since soon": "--since: 'soon' is neither",
		"--until soon": "--until: 'soon' is neither", "--since 1m --until 1h": "--since (", "--since 999999999d": "--since: "} {
		if got := commandtest.Run(Commands(), s.Env(), "", strings.Fields("events query "+line)...); got.Exit != 2 || !strings.HasPrefix(got.Err, want) || len(s.Asked()) > 0 {
			t.Errorf("%s %+v", line, got)
		}
	}
	s = testkit.NewServices(t, log, page(`null`))
	if commandtest.Run(Commands(), s.Env(), "", "events", "query", "--until", "2099-01-01T00:00:00Z"); strings.Contains(s.Asked()[0], "2099") {
		t.Error("a time after now is now")
	}
}
