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

// commented finds the request by --request alone, by --repository's only open
// one, or by both.
func commented(ctx context.Context, call *handwritten.Call) (found, error) {
	if call.Text("repository") != "" {
		return find(ctx, call)
	}
	wanted := call.Text("request")
	if wanted == "" {
		return found{}, failure.Usagef("Name the request: --request <id>, or its repository: --repository <id or name>.")
	}
	id, _, err := projectID(ctx, call)
	if err != nil {
		return found{}, err
	}
	said, err := get(ctx, call, answer.Path("/release/api/projects/{}/release-requests/{}", id, wanted))
	request := said.At("request")
	return found{repoID: request.Text("repoId"), request: request, name: nameOf(request)}, err
}

// payload is the JSON on stdin, or nil after printing its schema.
func payload(ctx context.Context, call *handwritten.Call, method, path string) (*answer.Value, error) {
	raw, err := call.Line.Body(call.In, call.Terminal)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, rest.SpecSchema(ctx, call, "release", method, path)
	}
	return answer.Parse(raw)
}

func comments(ctx context.Context, call *handwritten.Call) error {
	f, err := commented(ctx, call)
	if err != nil {
		return err
	}
	all := call.On("include-read")
	said, err := get(ctx, call, f.path("/threads")+answer.Query("includeRead", strconv.FormatBool(all)))
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		threads := said.Items("threads")
		switch {
		case len(threads) == 0 && all:
			fmt.Fprintf(call.Out, "%s has no review threads.\n", f.name)
		case len(threads) == 0:
			fmt.Fprintf(call.Out, "No unread comments on %s.\n", f.name)
		case all:
			fmt.Fprintf(call.Out, "Review threads of %s (%d):\n", f.name, len(threads))
		default:
			fmt.Fprintf(call.Out, "Review threads of %s with comments you had not read (%d); they are marked read now:\n", f.name, len(threads))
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
	f, err := commented(ctx, call)
	if err != nil {
		return err
	}
	said, err := post(ctx, call, http.MethodPost, f.path("")+below, sent)
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		if thread != "" {
			fmt.Fprintf(call.Out, "Replied on thread %s of %s: comment %s.\n", clean(thread), f.name, clean(inside(said, "comment").Text("id")))
			return
		}
		started := inside(said, "thread")
		fmt.Fprintf(call.Out, "Started thread %s on %s.\n", clean(started.Text("id")), f.name)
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

func commentsUpdate(ctx context.Context, call *handwritten.Call) error {
	sent, err := payload(ctx, call, http.MethodPatch, threadsPath+"/{threadId}/comments/{commentId}")
	if sent == nil {
		return err
	}
	f, err := commented(ctx, call)
	if err != nil {
		return err
	}
	thread, comment := call.Text("thread"), call.Text("comment")
	said, err := post(ctx, call, http.MethodPatch, f.path("/threads/{}/comments/{}", thread, comment), sent)
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		revision := inside(said, "comment").Text("revision")
		if revision != "" {
			revision = " (revision " + clean(revision) + ")"
		}
		fmt.Fprintf(call.Out, "Edited comment %s on thread %s of %s%s.\n", clean(comment), clean(thread), f.name, revision)
	})
}

func commentsResolve(ctx context.Context, call *handwritten.Call) error {
	return settle(ctx, call, true, "Resolved")
}

func commentsUnresolve(ctx context.Context, call *handwritten.Call) error {
	return settle(ctx, call, false, "Reopened")
}

func settle(ctx context.Context, call *handwritten.Call, resolved bool, done string) error {
	f, err := commented(ctx, call)
	if err != nil {
		return err
	}
	thread := call.Text("thread")
	said, err := send(ctx, call, http.MethodPut, f.path("/threads/{}/resolved", thread), body{"resolved": resolved})
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		fmt.Fprintf(call.Out, "%s thread %s of %s.\n", done, clean(thread), f.name)
		showThread(call, inside(said, "thread"))
	})
}
