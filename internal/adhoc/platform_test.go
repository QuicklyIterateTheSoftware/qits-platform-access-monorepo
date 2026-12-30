package adhoc

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// A quiet event stream is not cut short by platform.Platform.Silence.
func TestAStreamMayBeSilent(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/events/api/events" {
			fmt.Fprint(w, `{"events":[]}`)
			return
		}
		if r.URL.Path != "/events/api/stream" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		calls.Add(1)
		say := func(at time.Time, id string) {
			fmt.Fprintf(w, "data: {\"name\":\"EntityAssigned\",\"occurredAt\":%q,\"payload\":{\"qualifiedId\":%q}}\n\n", at.Format(time.RFC3339Nano), id)
			w.(http.Flusher).Flush()
		}
		say(base.Add(time.Second), "qits-1")
		select {
		case <-time.After(150 * time.Millisecond):
		case <-r.Context().Done():
			return
		}
		say(base.Add(2*time.Second), "qits-2")
		<-r.Context().Done()
	}))
	defer server.Close()

	s := source{p: &platform.Platform{
		Env:     platform.Env{"QITS_TOKEN": "made-up", "QITS_EVENTS_URL": server.URL},
		Err:     io.Discard,
		Silence: 20 * time.Millisecond,
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	events := make(chan event, 4)
	var mu sync.Mutex
	var errs []error
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.follow(ctx, base, events, func(err error) {
			if err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				cancel()
			}
		})
	}()

	var got []string
	for len(got) < 2 {
		select {
		case e := <-events:
			got = append(got, e.payload.Text("qualifiedId"))
		case <-ctx.Done():
			goto finish
		}
	}
finish:
	cancel()
	<-done

	mu.Lock()
	disconnects := append([]error(nil), errs...)
	mu.Unlock()
	if calls.Load() != 1 || len(disconnects) != 0 || len(got) != 2 || got[0] != "qits-1" || got[1] != "qits-2" {
		t.Errorf("calls=%d got=%v disconnects=%v", calls.Load(), got, disconnects)
	}
}
