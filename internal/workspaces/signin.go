package workspaces

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/stream"
)

// poll is the wait between two looks at a running sign-in.
var poll = 2 * time.Second

// clock measures --timeout and transient outages. It is not the call's clock,
// which stands still in a tape.
var clock = time.Now

var workspaceSignInText = index.Command{
	Command: "workspaces sign-in",
	Summary: "Sign the platform's shared harness login in (stored in qits-egress): starts a sign-in container in qits-workspaces (or resumes one with --sign-in), prints its URL as the container reports it, pastes the authorization code typed on stdin back to it, and reloads the shared login status once it completes.",
	Notes: []string{
		"Starting, submitting a code to, and cancelling a sign-in take qits:admin, qits:admin-agent, qits:desk-admin or qits:system. Reading status (`qits workspaces logins` and polling an active sign-in) is also open to qits:agent.",
		"Already OK in `qits workspaces logins`: prints that and exits at once, nothing is started. --renew and --sign-in are the exceptions.",
		"--renew signs in again although the harness reads OK, to renew a login before it expires. It goes without --sign-in.",
		"A sign-in pauses at AWAITING_CODE and asks for the authorization code on stdin. With none given (stdin closed or empty), it prints the command that resumes the same sign-in with --sign-in and --code, and exits 1: the sign-in itself keeps running until it completes or times out.",
		"--sign-in resumes a sign-in already running, whose URL this command already showed, also while the harness reads OK; a renewal is resumed with it too, without --renew. A sign-in that has ended takes no code: its end is the answer. --code needs --sign-in and is a usage error alone.",
		"FAILED or CANCELLED fails naming the state and its detail. --timeout reached cancels the sign-in (best effort) and fails naming the last state.",
		"While it waits, a read that is not answered, is cut short or gets HTTP 5xx does not end it: it asks again until --timeout, with one note on stderr when that begins and one when it is answered again. The first reads, every other error and whatever starts the sign-in or posts the code fail at once.",
		"A restart of qits-workspaces loses an active sign-in: the command then fails with HTTP 404 and says so. `qits workspaces logins` shows whether the login is stored.",
		"--output has no effect here: this command prints notices, never the service's answer.",
	},
	Examples: []string{
		"qits workspaces sign-in --harness claude",
		"qits workspaces sign-in --harness agy",
		"qits workspaces sign-in --harness claude --renew",
		"qits workspaces sign-in --harness claude --sign-in <id> --code 123456",
		"qits workspaces sign-in --harness agy --timeout 15m",
	},
	ExitCodes: []string{
		"The harness is already OK, or the sign-in completed and the shared login status was reloaded.",
		"The platform refused, it could not be reached at the start or until --timeout, the sign-in failed, was cancelled or was lost in a restart of qits-workspaces, no code was given at AWAITING_CODE or it may not have arrived (the message names the command that resumes), or --timeout passed (the message names the last state).",
		"Used wrongly, not signed in, or the session ended (run `qits login`).",
	},
	Args: []index.Arg{
		{Key: "harness", Name: "harness", Options: []string{"--harness"}, Type: "string", Label: "claude|agy", Default: "claude", Offers: []string{"claude", "agy"}, Description: "The harness to sign in."},
		{Key: "renew", Name: "renew", Options: []string{"--renew"}, Type: "boolean", Description: "Sign in again although the harness is already signed in, to renew the login before it expires."},
		{Key: "sign-in", Name: "sign-in", Options: []string{"--sign-in"}, Type: "string", Label: "id", Description: "Resume this sign-in instead of starting a new one."},
		{Key: "code", Name: "code", Options: []string{"--code"}, Type: "string", Description: "The authorization code the browser showed, posted to --sign-in instead of reading one from stdin."},
		{Key: "timeout", Name: "timeout", Options: []string{"--timeout"}, Type: "string", Label: "duration", Default: "10m", Description: "How long to wait: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H)."},
	},
}

func runWorkspaceSignIn(ctx context.Context, call *handwritten.Call) error {
	harness := strings.ToLower(strings.TrimSpace(call.Text("harness")))
	running, code := call.Text("sign-in"), call.Text("code")
	renew := call.On("renew")
	switch {
	case harness != "claude" && harness != "agy":
		return failure.Usagef("--harness must be claude or agy, not '%s'.", safetext.Line(call.Text("harness")))
	case code != "" && running == "":
		return failure.Usagef("--code needs --sign-in: it posts the code to a sign-in already running.")
	case renew && running != "":
		return failure.Usagef("--renew goes without --sign-in: it starts a sign-in, and --sign-in resumes one.")
	}
	limit, err := parseTimeout(call)
	if err != nil {
		return err
	}
	return (&signInAttempt{call: call, harness: harness, renew: renew, outage: pollOutage{call: call}}).run(ctx, running, code, limit)
}

func parseTimeout(call *handwritten.Call) (time.Duration, error) {
	limit, ok := operation.Duration(call.Text("timeout"))
	if !ok {
		return 0, failure.Usagef("--timeout '%s' is not a duration. Write 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H).", call.Text("timeout"))
	}
	if limit <= 0 {
		return 0, failure.Usagef("--timeout must be longer than nothing, not '%s'.", call.Text("timeout"))
	}
	return limit, nil
}

type pollOutage struct {
	call  *handwritten.Call
	since time.Time
	last  error
}

func (o *pollOutage) polled(ctx context.Context, err error) error {
	if err != nil && (ctx.Err() != nil || !platform.Transient(err)) {
		return err
	}
	name := o.call.Line.Node.Command.Command
	switch {
	case err != nil && o.last == nil:
		o.since = clock()
		stream.Note(o.call, name, fmt.Sprintf("asking again until --timeout (%s) is over: %v", o.call.Text("timeout"), err))
	case err == nil && o.last != nil:
		stream.Note(o.call, name, fmt.Sprintf("answered again after %s", clock().Sub(o.since).Round(time.Second)))
	}
	o.last = err
	return nil
}

type signInAttempt struct {
	call       *handwritten.Call
	harness    string
	renew      bool
	seenURL    bool
	lastDetail string
	outage     pollOutage
}

func (a *signInAttempt) ask(ctx context.Context, method, path string, body any) (*answer.Value, error) {
	return answer.Call(ctx, a.call.Platform, platform.Request{App: app, Method: method, Path: path}, body)
}

func (a *signInAttempt) run(ctx context.Context, running, code string, limit time.Duration) error {
	if running == "" && !a.renew {
		logins, err := a.ask(ctx, http.MethodGet, "/workspaces/api/logins", nil)
		if err != nil {
			return err
		}
		if entry := findLogin(logins, a.harness); entry != nil && entry.Text("state") == "OK" {
			fmt.Fprintf(a.call.Out, "%s is already signed in.\n", a.harness)
			return nil
		}
	}
	deadline := clock().Add(limit)
	at := func(id string) string { return answer.Path("/workspaces/api/sign-ins/{}", id) }
	send := func(id, code string) (*answer.Value, error) {
		now, err := a.ask(ctx, http.MethodPost, at(id)+"/code", map[string]any{"code": code})
		if err != nil && ctx.Err() == nil && platform.Transient(err) {
			return nil, failure.Failedf("%v\nIt is not known whether the code arrived. Resume with `%s`.", err, a.resume(id))
		}
		return now, a.gone(err)
	}
	var (
		now *answer.Value
		err error
	)
	if running == "" {
		body := map[string]any{"harness": a.harness}
		if a.renew {
			body["renew"] = true
		}
		now, err = a.ask(ctx, http.MethodPost, "/workspaces/api/sign-ins", body)
	} else {
		now, err = a.ask(ctx, http.MethodGet, at(running), nil)
		// A sign-in that has ended takes no code: its state is the answer.
		if err == nil && code != "" && !signInEnded(now.Text("state")) {
			now, err = send(running, code)
		}
	}
	in := bufio.NewReader(a.call.In)
	for err == nil {
		if id := now.Text("signInId"); id != "" {
			running = id
		}
		state := now.Text("state")
		if !signInEnded(state) {
			if detail := now.Text("detail"); detail != "" && detail != a.lastDetail {
				a.lastDetail = detail
				fmt.Fprintln(a.call.Out, safetext.Line(detail))
			}
			if url := now.Text("url"); url != "" && !a.seenURL {
				a.seenURL = true
				fmt.Fprintf(a.call.Out, "Open this URL in a browser and sign in:\n  %s\n", safetext.Line(url))
			}
		}
		switch {
		case state == "COMPLETED":
			return a.finish(ctx)
		case signInEnded(state):
			return failure.Failedf("Sign-in for %s %s%s.", a.harness, state, afterDetail(now))
		case state == "AWAITING_CODE" && code == "":
			fmt.Fprintln(a.call.Out, "Paste the code the browser shows:")
			typed, _ := in.ReadString('\n')
			if code = strings.TrimSpace(typed); code == "" {
				return failure.Failedf("No code given. Resume with `%s --code <code>`.", a.resume(running))
			}
			now, err = send(running, code)
			continue
		case !clock().Before(deadline):
			_, _ = a.ask(ctx, http.MethodDelete, at(running), nil)
			if a.outage.last != nil {
				return failure.Failedf("The state of the sign-in for %s is not known now: qits-workspaces did not answer until --timeout (%s) was over. Its last known state is %s. The last error:\n%v",
					a.harness, a.call.Text("timeout"), now.Cell("state"), a.outage.last)
			}
			return failure.Failedf("Sign-in for %s is still %s after %s.", a.harness, now.Cell("state"), a.call.Text("timeout"))
		}
		if err := sleepPoll(ctx, poll); err != nil {
			return err
		}
		next, failed := a.ask(ctx, http.MethodGet, at(running), nil)
		if err = a.gone(a.outage.polled(ctx, failed)); failed == nil {
			now = next
		}
	}
	return err
}

func (a *signInAttempt) finish(ctx context.Context) error {
	var email string
	if logins, err := a.ask(ctx, http.MethodGet, "/workspaces/api/logins", nil); err == nil {
		if entry := findLogin(logins, a.harness); entry != nil {
			email = safetext.Line(entry.Text("idTokenEmail"))
		}
	}
	switch {
	case a.renew && email != "":
		fmt.Fprintf(a.call.Out, "%s login is renewed (%s).\n", a.harness, email)
	case a.renew:
		fmt.Fprintf(a.call.Out, "%s login is renewed.\n", a.harness)
	case email != "":
		fmt.Fprintf(a.call.Out, "%s is signed in (%s).\n", a.harness, email)
	default:
		fmt.Fprintf(a.call.Out, "%s is signed in.\n", a.harness)
	}
	return nil
}

func (a *signInAttempt) resume(id string) string {
	return fmt.Sprintf("qits workspaces sign-in --harness %s --sign-in %s", safetext.Line(a.harness), safetext.Line(id))
}

func (a *signInAttempt) gone(err error) error {
	var refused *failure.Error
	if !errors.As(err, &refused) || refused.Status != http.StatusNotFound {
		return err
	}
	said := *refused
	said.Message += "\nThe sign-in was there before: qits-workspaces loses active sign-ins when it restarts. `qits workspaces logins` shows whether the login is stored."
	return &said
}

func findLogin(logins *answer.Value, harness string) *answer.Value {
	for _, item := range logins.Items("logins") {
		if strings.EqualFold(item.Text("harness"), harness) {
			return item
		}
	}
	return nil
}

func signInEnded(state string) bool {
	return slices.Contains([]string{"COMPLETED", "FAILED", "CANCELLED"}, state)
}

func afterDetail(v *answer.Value) string {
	if v.Text("detail") == "" {
		return ""
	}
	return ": " + v.Cell("detail")
}

func sleepPoll(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return failure.Failedf("Stopped: %v", ctx.Err())
	}
}
