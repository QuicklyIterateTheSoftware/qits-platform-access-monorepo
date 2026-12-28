package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/stream"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func fast(t *testing.T, idle time.Duration) {
	first, longest, quiet := stream.FirstWait, stream.LongestWait, stream.Idle
	stream.FirstWait, stream.LongestWait, stream.Idle = 10*time.Millisecond, 20*time.Millisecond, idle
	t.Cleanup(func() { stream.FirstWait, stream.LongestWait, stream.Idle = first, longest, quiet })
}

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
	exit := commandtest.RunTo(ctx, Commands(), map[string]string{"QITS_TOKEN": "made-up", "QITS_OBSERVABILITY_URL": address}, "", &out, &errs,
		append([]string{"observe"}, args...)...)
	cancel()
	return commandtest.Outcome{Out: out.String(), Err: errs.String(), Exit: exit}, <-seen
}

// sockets serves one behaviour per connection, the last one again.
func sockets(t *testing.T, serve ...func(ctx context.Context, c *websocket.Conn)) string {
	return socketsWith(t, nil, serve...)
}

func socketsWith(t *testing.T, options *websocket.AcceptOptions, serve ...func(ctx context.Context, c *websocket.Conn)) string {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/observability/stream" || r.Header.Get("Authorization") != "Bearer made-up" {
			t.Error(r.URL.Path, r.Header)
		}
		n := min(int(calls.Add(1)), len(serve)) - 1
		if serve[n] == nil {
			w.WriteHeader(503)
			return
		}
		c, err := websocket.Accept(w, r, options)
		if err != nil {
			return
		}
		defer c.CloseNow()
		serve[n](r.Context(), c)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

const record = `{"kind":"log","record":{"epochNanos":1767323045006000000,"severityNumber":17,"serviceName":"s","body":"a\u001b[31mb","traceId":"0123456789"}}`

func TestTheSocketComesBack(t *testing.T) {
	fast(t, 5*time.Second)
	time.Local = time.UTC
	var filters commandtest.Text
	say := func(ctx context.Context, c *websocket.Conn, texts ...string) {
		_, raw, _ := c.Read(ctx)
		_, _ = filters.Write(append(raw, '\n'))
		for _, text := range texts {
			_ = c.Write(ctx, websocket.MessageText, []byte(text))
		}
	}
	address := sockets(t,
		func(ctx context.Context, c *websocket.Conn) {
			say(ctx, c, "[1]", `{"later":1}`, `{"dropped":3}`, `{"dropped":4}`, record, `{"error":"odd"}`)
			_ = c.Write(ctx, websocket.MessageBinary, []byte("x"))
			_ = c.Close(websocket.StatusGoingAway, "redeploy")
		},
		func(ctx context.Context, c *websocket.Conn) { say(ctx, c) }, // drops it
		nil,
		func(ctx context.Context, c *websocket.Conn) {
			say(ctx, c, `{"kind":"span","record":{"name":"last"}}`)
			_, _, _ = c.Read(ctx)
		})
	got, stopped := follow(t, address, "last", "--filter", "kind=log level>=ERROR", "--filter", "*")
	if want := "03:04:05.006 log    s ERROR ab  [01234567]\n--:--:--.--- span   - -     last\n"; got.Out != want || got.Exit != 0 || !stopped {
		t.Errorf("%+v", got)
	}
	if want := `{"subscribe":[{"conditions":[{"field":"kind","op":"exact","value":"log"},{"field":"severity","op":"min","value":"ERROR"}]},{"conditions":[]}]}`; !strings.HasPrefix(filters.String(), want+"\n") {
		t.Error(filters.String())
	}
	notes := got.Err
	for _, want := range []string{"qits observe: connected to", "not a JSON object; it is skipped", "dropped 3 records", "dropped 4 records", "(7 in all)", "the server says: odd",
		"the server closed the socket (code 1001: redeploy); reconnecting in 10 ms — records in the gap are missed", "connected again to", "the socket dropped (",
		"answered HTTP 503; reconnecting", "connected again to", "qits observe: stopped"} {
		if i := strings.Index(notes, want); i < 0 {
			t.Errorf("no %q in the rest of\n%s", want, got.Err)
		} else {
			notes = notes[i:]
		}
	}
	if got, _ := follow(t, address, `"name":"last"`, "--filter", "*", "-o", "json"); got.Out != `{"kind":"span","record":{"name":"last"}}`+"\n" {
		t.Errorf("%+v", got)
	}
}

func TestTheFiltersAreRefused(t *testing.T) {
	fast(t, time.Second)
	address := sockets(t, func(ctx context.Context, c *websocket.Conn) {
		_, _, _ = c.Read(ctx)
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"error":"no such field"}`))
		_, _, _ = c.Read(ctx)
	})
	if got, stopped := follow(t, address, "never", "--filter", "kind=x"); got.Exit != 2 || stopped || !strings.Contains(got.Err, "refused the filters: no such field") {
		t.Errorf("%+v", got)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }))
	defer server.Close()
	if got, stopped := follow(t, server.URL, "never", "--filter", "*"); got.Exit != 1 || stopped || !strings.Contains(got.Err, "HTTP 403") {
		t.Errorf("%+v", got)
	}
	if got, _ := follow(t, "ftp://x", "never", "--filter", "*"); got.Exit != 2 {
		t.Errorf("%+v", got)
	}
}

// A connection whose other side answers no ping is dead; one that answers
// pings only stays. Only the dead one has a short limit: the other one answers
// as late as it wants, and its pings say when it was quiet for longer than Idle
// (qits-5548).
func TestASilentSocketIsLeft(t *testing.T) {
	fast(t, 90*time.Millisecond)
	dead := sockets(t, func(ctx context.Context, c *websocket.Conn) { <-ctx.Done() })
	if got, _ := follow(t, dead, "not even a keepalive, for 90 ms; reconnecting", "--filter", "*"); got.Exit != 0 || !strings.Contains(got.Err, "the socket sent nothing") {
		t.Errorf("%+v", got)
	}
	before := pongLimit
	pongLimit = func() time.Duration { return time.Minute }
	defer func() { pongLimit = before }()
	var pings atomic.Int32
	fourth := make(chan struct{}) // a third of Idle is before each ping
	count := &websocket.AcceptOptions{OnPingReceived: func(context.Context, []byte) bool {
		if pings.Add(1) == 4 {
			close(fourth)
		}
		return true
	}}
	quiet := socketsWith(t, count, func(ctx context.Context, c *websocket.Conn) {
		_, _, _ = c.Read(ctx)
		go func() {
			select {
			case <-fourth:
				_ = c.Write(ctx, websocket.MessageText, []byte(record))
			case <-ctx.Done():
			}
		}()
		_, _, _ = c.Read(ctx) // answers the pings
	})
	if got, _ := follow(t, quiet, "ERROR", "--filter", "*"); strings.Contains(got.Err, "reconnecting") || got.Out == "" {
		t.Errorf("%+v", got)
	}
}

func TestFilter(t *testing.T) {
	for filter, want := range map[string]string{
		"*":                              `[]`,
		`body~"a \"b\", c\\" !attr.x`:    `[{"field":"body","op":"contains","value":"a \"b\", c\\"},{"field":"attribute","key":"x","op":"exists","value":false}]`,
		"trace=ABC resource.a.b^=v":      `[{"field":"traceId","op":"exact","value":"abc"},{"field":"resource","key":"a.b","op":"prefix","value":"v"}]`,
		"level>=warning level>=13 name?": `[{"field":"severity","op":"min","value":"WARN"},{"field":"severity","op":"min","value":13},{"field":"name","op":"exists","value":true}]`,
	} {
		got, err := parse(filter)
		if raw, _ := json.Marshal(got); err != nil || !strings.Contains(string(raw), strings.ReplaceAll(want, ">", `\u003e`)) {
			t.Errorf("%s: %s %v", filter, raw, err)
		}
	}
	for filter, want := range map[string]string{
		"": "is empty", "* kind=x": "stands alone", `body~"a`: "not closed", "kind": "has no operator", "kind==x": "does not know", "kind<x": "does not know",
		"level=ERROR": "takes >= only", "!level": "takes >= only", "kind>=x": "works on level only", "!kind=x": "is not a condition", "=x": "names no field", "nope=x": "the field 'nope'",
		"attr.=x": "names no key", "kind=": "has an empty value", "event?x": "text after the ?", `body~a"b"`: "quote inside the value", `body~"a"b`: "after the closing quote",
		"level>=25": "names no severity",
	} {
		if _, err := parse(filter); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", filter, err)
		}
	}
}
