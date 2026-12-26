package releases

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

// threadsPath is how the spec names it.
const threadsPath = "/release/api/repositories/{repoId}/release-requests/{requestId}/threads"

// requested is a path below the request, and what the messages call the
// request: the one of --request, else the only open one of --repository.
func requested(call *handwritten.Call, below string, query ...string) (path, name string, err error) {
	repository, request := call.Text("repository"), call.Text("request")
	name = request
	switch {
	case repository == "" && request == "":
		return "", "", failure.Usagef("Name the request: --request <id>, or its repository: --repository <id or name>.")
	case repository == "":
		repository = "-" // the request's own
	case request == "":
		request, name = "open", "the open request of "+repository
	}
	return answer.Path("/release/api/repositories/{}/release-requests/{}", repository, request) + below +
		answer.Query(append(query, "project", call.Text("project"))...), clean(name), nil
}

// payload is the JSON on stdin, or nil after printing its schema.
func payload(ctx context.Context, call *handwritten.Call, method, path string) (*answer.Value, error) {
	sent, err := rest.Payload(call, false)
	if sent != nil || err != nil {
		return sent, err
	}
	return nil, rest.SpecSchema(ctx, call, "release", method, path)
}

func comments(ctx context.Context, call *handwritten.Call) error {
	all := call.On("include-read")
	path, name, err := requested(call, "/threads", "includeRead", strconv.FormatBool(all))
	if err != nil {
		return err
	}
	said, err := get(ctx, call, path)
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		threads := said.Items("threads")
		switch {
		case len(threads) == 0 && all:
			fmt.Fprintf(call.Out, "%s has no review threads.\n", name)
		case len(threads) == 0:
			fmt.Fprintf(call.Out, "No unread comments on %s.\n", name)
		case all:
			fmt.Fprintf(call.Out, "Review threads of %s (%d):\n", name, len(threads))
		default:
			fmt.Fprintf(call.Out, "Review threads of %s with comments you had not read (%d); they are marked read now:\n", name, len(threads))
		}
		for _, t := range threads {
			fmt.Fprintln(call.Out)
			showThread(call, t)
		}
	})
}

// inside is the field of an answer, or the answer itself.
func inside(said *answer.Value, field string) *answer.Value {
	if of := said.At(field); of.Object() {
		return of
	}
	return said
}

func showThread(call *handwritten.Call, t *answer.Value) {
	state := "open"
	if t.True("resolved") {
		state = about("resolved", " by ", t.Text("resolvedBy"))
	}
	where := "on the whole request"
	if a := t.At("anchor"); a.Object() {
		where = a.Text("path") + ":" + a.Text("lineStart")
		if end := a.Text("lineEnd"); end != a.Text("lineStart") {
			where = about(where, "-", end)
		}
		if a.True("outdated") {
			where += " (outdated)"
		}
	}
	fmt.Fprintln(call.Out, clean("Thread "+t.Text("id")+"  "+state+"  "+where))
	for _, c := range t.Items("comments") {
		edited := ""
		if c.Text("editedAt") != "" || c.Int("revision") > 1 {
			edited = "  (edited)"
		}
		fmt.Fprintf(call.Out, "  %s  %s%s\n", c.Cell("author"), c.Cell("createdAt"), edited)
		for _, line := range lines(c.Text("body")) {
			fmt.Fprintln(call.Out, "    "+clean(line))
		}
	}
}

func commentsCreate(ctx context.Context, call *handwritten.Call) error {
	thread, wanted := call.Text("thread"), call.Text("anchor")
	if thread != "" && wanted != "" {
		return failure.Usagef("--anchor starts an anchored thread, so it cannot go with --thread, which replies to one. Nothing was sent.")
	}
	var at body
	if wanted != "" {
		var err error
		if at, err = anchor(wanted); err != nil {
			return err
		}
	}
	spec, below := threadsPath, "/threads"
	if thread != "" {
		spec, below = threadsPath+"/{threadId}/comments", answer.Path("/threads/{}/comments", thread)
	}
	sent, err := payload(ctx, call, http.MethodPost, spec)
	if sent == nil {
		return err
	}
	if at != nil {
		if sent.At("anchor") != nil {
			return failure.Usagef("The payload has an anchor already; give it there or with --anchor, not both. Nothing was sent.")
		}
		sent.Set("anchor", at)
	}
	path, name, err := requested(call, below)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, path, sent)
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		if thread != "" {
			fmt.Fprintf(call.Out, "Replied on thread %s of %s: comment %s.\n", clean(thread), name, clean(inside(said, "comment").Text("id")))
			return
		}
		started := inside(said, "thread")
		fmt.Fprintf(call.Out, "Started thread %s on %s.\n", clean(started.Text("id")), name)
		showThread(call, started)
	})
}

var anchored = regexp.MustCompile(`^(.+?):(\d{1,9})(?::(\d{1,9}))?$`)

// anchor reads path:line or path:start:end.
func anchor(text string) (body, error) {
	parts := anchored.FindStringSubmatch(text)
	if parts == nil {
		return nil, failure.Usagef("--anchor is path:line or path:start:end (src/App.java:40:44), not '%s'. Nothing was sent.", text)
	}
	start, _ := strconv.Atoi(parts[2])
	b := body{"path": parts[1], "lineStart": start}
	end := start
	if parts[3] != "" {
		end, _ = strconv.Atoi(parts[3])
		b["lineEnd"] = end
	}
	if start < 1 || end < start {
		return nil, failure.Usagef("--anchor needs a path and lines counted from 1, the end not before the start: '%s'. Nothing was sent.", text)
	}
	return b, nil
}
