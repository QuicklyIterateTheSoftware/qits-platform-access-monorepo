package targets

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
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// poll is the wait between two looks at a sign-in or a login check.
var poll = 2 * time.Second

// clock measures --timeout and an outage. It is not the call's clock, which is
// for a time that is shown: that one stands still in a tape.
var clock = time.Now

var signIn = handwritten.Command{Command: signInText, Behaves: handwritten.Browser, Run: runSignIn}

func runSignIn(ctx context.Context, call *handwritten.Call) error {
	given, harness := call.Text("target"), strings.ToLower(strings.TrimSpace(call.Text("harness")))
	running, code := call.Text("sign-in"), call.Text("code")
	renew := call.On("renew")
	switch {
	case code != "" && running == "":
		return failure.Usagef("--code needs --sign-in: it posts the code to a sign-in already running.")
	case harness == "":
		return failure.Usagef("--harness cannot be empty.")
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
	return (&attempt{call: call, target: given, harness: harness, renew: renew, outage: outage{call: call}}).run(ctx, running, code, limit)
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
	outage                outage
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
	if l.name = t.Cell("name"); running == "" && !l.renew && harnessState(t, l.harness) == "PRESENT" {
		fmt.Fprintf(l.call.Out, "%s is already signed in.\n", l.name)
		return nil
	}
	if l.renew && l.harness == "claude" {
		fmt.Fprintln(l.call.Out, "The claude login is shared: this one sign-in renews it for every target.")
	}
	deadline := clock().Add(limit)
	at := func(id string) string { return answer.Path("/sign-ins/{}", id) }
	send := func(id, code string) (*answer.Value, error) {
		now, err := l.ask(ctx, http.MethodPost, at(id)+"/code", map[string]any{"code": code})
		if err != nil && ctx.Err() == nil && platform.Transient(err) {
			return nil, failure.Failedf("%v\nIt is not known whether the code arrived. Resume with `%s`.", err, l.resume(id))
		}
		return now, l.gone(err)
	}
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
			now, err = send(running, code)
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
		case state == "AWAITING_CODE" && now.Text("userCode") == "" && code == "":
			// It stays in this state until the runner has the code, so the code is asked for once.
			fmt.Fprintln(l.call.Out, "Paste the code the browser shows:")
			typed, _ := in.ReadString('\n')
			if code = strings.TrimSpace(typed); code == "" {
				return failure.Failedf("No code given. Resume with `%s --code <code>`.", l.resume(running))
			}
			now, err = send(running, code)
			continue
		case !clock().Before(deadline):
			// It ends by itself when this does not reach the service.
			_, _ = l.ask(ctx, http.MethodDelete, at(running), nil)
			if l.outage.last != nil {
				return failure.Failedf("The state of the sign-in for %s is not known now: qits-system did not answer until --timeout (%s) was over. Its last known state is %s. The last error:\n%v",
					l.name, l.call.Text("timeout"), now.Cell("state"), l.outage.last)
			}
			return failure.Failedf("Sign-in for %s is still %s after %s.", l.name, now.Cell("state"), l.call.Text("timeout"))
		}
		if err := sleep(ctx, poll); err != nil {
			return err
		}
		next, failed := l.ask(ctx, http.MethodGet, at(running), nil)
		if err = l.gone(l.outage.polled(ctx, failed)); failed == nil {
			now = next // else the last good answer is kept
		}
	}
	return err
}

// resume is the command that goes on with the sign-in.
func (l *attempt) resume(id string) string {
	command := fmt.Sprintf("qits targets sign-in --target %s --sign-in %s", safetext.Line(l.target), safetext.Line(id))
	if l.harness != "claude" {
		command += " --harness " + safetext.Line(l.harness)
	}
	return command
}

// gone explains the 404 for a sign-in that was there before.
func (l *attempt) gone(err error) error {
	var refused *failure.Error
	if !errors.As(err, &refused) || refused.Status != http.StatusNotFound {
		return err
	}
	said := *refused
	said.Message += fmt.Sprintf("\nThe sign-in was there before: qits-system loses its sign-ins when it restarts. `qits targets login-check --target %s` shows whether the login is there. "+
		"A new sign-in may be refused until the runner has ended the old one, at most 10 minutes after its start.", safetext.Line(l.target))
	return &said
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
		if err := l.outage.polled(ctx, err); err != nil {
			return err
		}
		late := !clock().Before(deadline)
		switch state := harnessState(t, l.harness); {
		case err != nil && late:
			return failure.Failedf("The sign-in for %s succeeded, but it is not known whether the target reads signed in: qits-system did not answer until --timeout (%s) was over. The last error:\n%v",
				l.name, l.call.Text("timeout"), err)
		case err != nil:
		case state == "PRESENT":
			if l.renew && l.harness == "claude" {
				fmt.Fprintf(l.call.Out, "The shared claude login is renewed (signed in on %s).\n", l.name)
			} else {
				fmt.Fprintf(l.call.Out, "%s is signed in.\n", l.name)
			}
			return nil
		case late:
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
		if st := harnessState(t, harness); st != "PRESENT" {
			n++
			fmt.Fprintf(&text, "\n  %s  login %s, slots %s\n    qits targets sign-in --target %[1]s --harness %[4]s\n",
				t.Cell("name"), st, slots(t), harness)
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
