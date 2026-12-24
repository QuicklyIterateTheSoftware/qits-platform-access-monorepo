package targets

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// poll is the wait between two looks at a sign-in or a login check.
var poll = 2 * time.Second

var signIn = handwritten.Command{Command: signInText, Behaves: handwritten.Browser, Run: runSignIn}

func runSignIn(ctx context.Context, call *handwritten.Call) error {
	given, harness := call.Text("target"), strings.ToLower(call.Text("harness"))
	running, code := call.Text("sign-in"), call.Text("code")
	renew := call.On("renew")
	switch {
	case code != "" && running == "":
		return failure.Usagef("--code needs --sign-in: it posts the code to a sign-in already running.")
	case harness != "claude" && harness != "kimi" && harness != "agy":
		return failure.Usagef("--harness must be claude, kimi or agy, not '%s'.", call.Text("harness"))
	case given == "" && running != "":
		return failure.Usagef("--sign-in needs --target: it resumes a sign-in on one target.")
	case renew && running != "":
		return failure.Usagef("--renew goes without --sign-in: it starts a sign-in, and --sign-in resumes one.")
	case renew && given == "":
		return failure.Usagef("--renew needs --target: it renews the login on one target.")
	case given == "":
		return needed(ctx, call, harness)
	}
	limit, err := timeout(call)
	if err != nil {
		return err
	}
	return (&attempt{call: call, target: given, harness: harness, renew: renew}).run(ctx, running, code, limit)
}

// timeout is --timeout.
func timeout(call *handwritten.Call) (time.Duration, error) {
	limit, ok := operation.Duration(call.Text("timeout"))
	if !ok {
		return 0, failure.Usagef("--timeout '%s' is not a duration. Write 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H).", call.Text("timeout"))
	}
	if limit <= 0 {
		return 0, failure.Usagef("--timeout must be longer than nothing, not '%s'.", call.Text("timeout"))
	}
	return limit, nil
}

// attempt is one sign-in on one target.
type attempt struct {
	call                  *handwritten.Call
	target, name, harness string
	renew                 bool     // sign in again although the login is there
	seen                  []string // what was printed already
	lastDetail            string   // last non-terminal progress line printed
}

func (l *attempt) ask(ctx context.Context, method, path string, body any) (*answer.Value, error) {
	return answer.Call(ctx, l.call.Platform, platform.Request{App: app, Method: method,
		Path: answer.Path("/system/api/targets/{}", l.target) + path}, body)
}

func (l *attempt) run(ctx context.Context, running, code string, limit time.Duration) error {
	t, err := l.ask(ctx, http.MethodGet, "", nil)
	if err != nil {
		return err
	}
	// A sign-in to resume may renew a login that is there, so it is looked at first.
	if l.name = t.Cell("name"); running == "" && !l.renew && t.Text("login."+l.harness) == "PRESENT" {
		fmt.Fprintf(l.call.Out, "%s is already signed in.\n", l.name)
		return nil
	}
	if l.renew && l.harness == "claude" {
		fmt.Fprintln(l.call.Out, "The claude login is shared: this one sign-in renews it for every target.")
	}
	deadline := time.Now().Add(limit)
	at := func(id string) string { return answer.Path("/sign-ins/{}", id) }
	var now *answer.Value
	if running == "" {
		body := map[string]any{"harness": l.harness}
		if l.renew {
			body["renew"] = true
		}
		now, err = l.ask(ctx, http.MethodPost, "/sign-ins", body)
	} else {
		now, err = l.ask(ctx, http.MethodGet, at(running), nil)
		// A sign-in that has ended takes no code: its state is the answer.
		if err == nil && code != "" && !ended(now.Text("state")) {
			now, err = l.ask(ctx, http.MethodPost, at(running)+"/code", map[string]any{"code": code})
		}
	}
	in := bufio.NewReader(l.call.In)
	for err == nil {
		running = now.Text("signInId")
		state := now.Text("state")
		if !ended(state) {
			if detail := now.Text("detail"); detail != "" && detail != l.lastDetail {
				l.lastDetail = detail
				fmt.Fprintln(l.call.Out, safetext.Line(detail))
			}
			l.say("url", now, "Open this URL in a browser and sign in:\n  %s\n")
			l.say("userCode", now, "Enter the code %s there.\n")
		}
		switch {
		case state == "SUCCEEDED":
			return l.wait(ctx, deadline)
		case ended(state):
			return failure.Failedf("Sign-in for %s %s%s.", l.name, state, after(": ", now, "detail"))
		case state == "AWAITING_CODE" && l.harness != "kimi" && code == "":
			// It stays in this state until the runner has the code, so the code is asked for once.
			fmt.Fprintln(l.call.Out, "Paste the code the browser shows:")
			typed, _ := in.ReadString('\n')
			if code = strings.TrimSpace(typed); code == "" {
				return failure.Failedf("No code given. Resume with `qits targets sign-in --target %s --sign-in %s --code <code>`.",
					safetext.Line(l.target), safetext.Line(running))
			}
			now, err = l.ask(ctx, http.MethodPost, at(running)+"/code", map[string]any{"code": code})
			continue
		case !time.Now().Before(deadline):
			// It ends by itself when this does not reach the service.
			_, _ = l.ask(ctx, http.MethodDelete, at(running), nil)
			return failure.Failedf("Sign-in for %s is still %s after %s.", l.name, now.Cell("state"), l.call.Text("timeout"))
		}
		if err := sleep(ctx, poll); err != nil {
			return err
		}
		now, err = l.ask(ctx, http.MethodGet, at(running), nil)
	}
	return err
}

// ended says whether a sign-in in this state changes no more.
func ended(state string) bool {
	return slices.Contains([]string{"SUCCEEDED", "FAILED", "EXPIRED", "CANCELLED"}, state)
}

// say prints a field of the sign-in the first time it is there.
func (l *attempt) say(field string, now *answer.Value, sentence string) {
	if now.Text(field) != "" && !slices.Contains(l.seen, field) {
		l.seen = append(l.seen, field)
		fmt.Fprintf(l.call.Out, sentence, safetext.Line(now.Text(field)))
	}
}

// wait ends when the target reports the login.
func (l *attempt) wait(ctx context.Context, deadline time.Time) error {
	for {
		t, err := l.ask(ctx, http.MethodGet, "", nil)
		switch state := t.Cell("login." + l.harness); {
		case err != nil:
			return err
		case state == "PRESENT":
			if l.renew && l.harness == "claude" {
				fmt.Fprintf(l.call.Out, "The shared claude login is renewed (signed in on %s).\n", l.name)
			} else {
				fmt.Fprintf(l.call.Out, "%s is signed in.\n", l.name)
			}
			return nil
		case !time.Now().Before(deadline):
			return failure.Failedf("Target %s is still %s after %s.", l.name, state, l.call.Text("timeout"))
		}
		if err := sleep(ctx, poll); err != nil {
			return err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return failure.Failedf("Stopped: %v", ctx.Err())
	}
}

// needed lists the targets that are not signed in.
func needed(ctx context.Context, call *handwritten.Call, harness string) error {
	all, err := answer.Get(ctx, call.Platform, app, "/system/api/targets")
	if err != nil {
		return err
	}
	var text strings.Builder
	n := 0
	for _, t := range all.Items("") {
		if t.Text("login."+harness) != "PRESENT" {
			n++
			fmt.Fprintf(&text, "\n  %s  login %s, slots %s\n    qits targets sign-in --target %[1]s --harness %[4]s\n",
				t.Cell("name"), t.Cell("login."+harness), slots(t), harness)
		}
	}
	switch {
	case len(all.Items("")) == 0:
		fmt.Fprintln(call.Out, "No targets.")
	case n == 0:
		fmt.Fprintf(call.Out, "Every target is signed in for %s.\n", harness)
	default:
		fmt.Fprintf(call.Out, "Not signed in for %s: %d.\n%s", harness, n, text.String())
	}
	return nil
}
