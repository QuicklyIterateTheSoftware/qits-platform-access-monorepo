// Package events is `qits events`: the live stream of the domain events, and
// a search in their log.
package events

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/stream"
)

const app = "events"

// Commands are all of this package.
func Commands() []handwritten.Command {
	return []handwritten.Command{
		{Command: eventsText, NoMCP: "it runs until it is stopped", Behaves: handwritten.Streaming, Reads: true, Run: live},
		{Command: queryText, Reads: true, Run: query},
	}
}

// names reads --filter: exact names, or * for every event.
func names(call *handwritten.Call) ([]string, error) {
	var out []string
	for _, name := range strings.Split(call.Text("filter"), ",") {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil, failure.Usagef("--filter names no event. Give event names, comma-separated, or * for every event.")
	}
	for _, name := range out {
		if strings.Contains(name, "*") && name != "*" {
			return nil, failure.Usagef("--filter takes exact event names, or * alone for every event. '%s' is neither: the stream matches no patterns.", name)
		}
	}
	if slices.Contains(out, "*") {
		return []string{"*"}, nil
	}
	return out, nil
}

// joined is the list as the service reads it.
func joined(names []string) string {
	var out []string
	for _, name := range names {
		if name != "*" {
			name = url.QueryEscape(name)
		}
		out = append(out, name)
	}
	return strings.Join(out, ",")
}

func live(ctx context.Context, call *handwritten.Call) error {
	wanted, err := names(call)
	if err != nil {
		return err
	}
	// Without a credential it fails at once, not in the loop.
	if err := call.Platform.Ready(ctx, app); err != nil {
		return err
	}
	path := "/events/api/stream?names=" + joined(wanted)
	return stream.Run(ctx, call, "events", "events", func(ctx context.Context, s *stream.Stream) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		// The body never ends. The timer ends a silent one.
		silence := time.AfterFunc(stream.Idle, cancel)
		defer silence.Stop()
		response, err := call.Platform.Do(ctx, platform.Request{App: app, Method: http.MethodGet, Path: path,
			Header: http.Header{"Accept": {"text/event-stream"}}, Stream: true, Timeout: stream.Idle})
		if err != nil {
			return err
		}
		defer response.Body.Close()
		s.Connected(response.Request.URL.String())
		s.Alive()
		in, data := bufio.NewReader(response.Body), []string(nil)
		for {
			line, err := in.ReadString('\n')
			switch {
			case ctx.Err() != nil:
				return stream.Silent("stream")
			case err == io.EOF:
				return failure.Failedf("the stream ended")
			case err != nil:
				return failure.Failedf("the stream dropped (%v)", err)
			}
			silence.Reset(stream.Idle)
			// Of the event stream format only `data` matters here. A comment
			// is a keepalive.
			line = strings.TrimRight(line, "\r\n")
			if text, ok := strings.CutPrefix(line, "data"); ok && (text == "" || text[0] == ':') {
				data = append(data, strings.TrimPrefix(strings.TrimPrefix(text, ":"), " "))
			} else if line == "" && data != nil {
				if err := s.Print(printed(strings.Join(data, "\n"))); err != nil {
					return err
				}
				data = nil
			}
		}
	})
}

// printed is the event on one line. What is no JSON object is printed as a
// JSON text, so every line stays JSON.
func printed(data string) string {
	event, err := answer.Parse([]byte(data))
	if err != nil || !event.Object() {
		return answer.Of(data).Line()
	}
	return open(event).Line()
}

// open reads the payload, which is JSON in a text.
func open(event *answer.Value) *answer.Value {
	if payload, err := answer.Parse([]byte(event.Text("payload"))); err == nil && event.At("payload").IsText() {
		event.Set("payload", payload)
	}
	return event
}

func query(ctx context.Context, call *handwritten.Call) error {
	wanted, err := names(call)
	if err != nil {
		return err
	}
	window, err := operation.WindowOf(call)
	if err != nil {
		return err
	}
	filter := ""
	if wanted[0] != "*" { // the log takes no *: no name is every event
		filter = "name=" + joined(wanted) + "&"
	}
	// The log has no `until`. It pages from the newest back, and a cursor
	// just after the window begins there.
	cursor := operation.Instant(window.Until.Truncate(time.Microsecond).Add(time.Microsecond)) + ",0"
	var found []*answer.Value
	truncated := false
	for !truncated && cursor != "" {
		path := "/events/api/events?" + filter + answer.Query("since", operation.Instant(window.Since), "order", "desc",
			"limit", answer.Of(window.Limit-len(found)).String(), "cursor", cursor)[1:]
		page, err := answer.Get(ctx, call.Platform, app, path)
		if err != nil {
			return err
		}
		if !page.At("events").IsList() {
			return failure.Failedf("GET %s answered without an events list.", path)
		}
		for _, event := range page.Items("events") {
			if truncated = len(found) == window.Limit; truncated {
				break
			}
			event.Drop("createdAt", "updatedAt") // the live stream has neither
			found = append(found, open(event))
		}
		next := page.Text("nextCursor")
		if next == cursor {
			return failure.Failedf("GET %s answered with the cursor it was asked for; the log cannot be paged further.", path)
		}
		cursor = next
		truncated = truncated || cursor != "" && len(found) >= window.Limit
	}
	slices.Reverse(found)
	window.Print(call, "events", found, truncated, (*answer.Value).Line)
	return nil
}
