package workspaces

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func TestWorkspaceSignIn(t *testing.T) {
	poll = time.Millisecond
	t.Cleanup(func() { poll = 2 * time.Second })

	const (
		sid    = "00000000-0000-4000-8000-000000000009"
		logins = "/workspaces/api/logins"
		start  = "/workspaces/api/sign-ins"
		at     = start + "/" + sid
		url    = "https://auth.example/sign-in"
	)
	loginState := func(harness, state, email string) string {
		emailJSON := "null"
		if email != "" {
			emailJSON = fmt.Sprintf("%q", email)
		}
		return fmt.Sprintf(`{"logins":[{"harness":"%s","held":%t,"usable":%t,"state":"%s","idTokenEmail":%s}]}`,
			harness, state == "OK" || state == "EXPIRING", state == "OK" || state == "EXPIRING", state, emailJSON)
	}
	status := func(harness, state, u, detail string) string {
		uJSON, dJSON := "null", "null"
		if u != "" {
			uJSON = fmt.Sprintf("%q", u)
		}
		if detail != "" {
			dJSON = fmt.Sprintf("%q", detail)
		}
		return fmt.Sprintf(`{"signInId":"%s","harness":"%s","state":"%s","url":%s,"detail":%s}`, sid, harness, state, uJSON, dJSON)
	}

	for _, c := range []struct {
		name    string
		args    string
		in      string
		answers []string
		exit    int
		out     string
		err     string
		asked   []string
	}{
		{
			name:    "already signed in",
			args:    "--harness claude",
			answers: []string{"GET " + logins, loginState("claude", "OK", "")},
			out:     "claude is already signed in.\n",
			asked:   []string{"GET " + logins},
		},
		{
			name: "claude interactive sign-in with typed code",
			args: "--harness claude",
			in:   "abc-123\n",
			answers: []string{
				"GET " + logins, loginState("claude", "MISSING", ""),
				"POST " + start, status("claude", "STARTING", "", "launching container"),
				"GET " + at, status("claude", "AWAITING_CODE", url, ""),
				"POST " + at + "/code", status("claude", "AWAITING_CODE", url, "exchanging code"),
				"GET " + at, status("claude", "COMPLETED", url, ""),
				"GET " + logins, loginState("claude", "OK", "owner@example.com"),
			},
			out: "launching container\nOpen this URL in a browser and sign in:\n  " + url + "\nPaste the code the browser shows:\nexchanging code\nclaude is signed in (owner@example.com).\n",
			asked: []string{
				"GET " + logins,
				"POST " + start + ` {"harness":"claude"}`,
				"GET " + at,
				"POST " + at + `/code {"code":"abc-123"}`,
				"GET " + at,
				"GET " + logins,
			},
		},
		{
			name: "agy sign-in pauses without code and prints resume command",
			args: "--harness agy",
			answers: []string{
				"GET " + logins, loginState("agy", "MISSING", ""),
				"POST " + start, status("agy", "AWAITING_CODE", url, ""),
			},
			exit: 1,
			out:  "Open this URL in a browser and sign in:\n  " + url + "\nPaste the code the browser shows:\n",
			err:  "No code given. Resume with `qits workspaces sign-in --harness agy --sign-in " + sid + " --code <code>`.",
		},
		{
			name: "resume with --sign-in and --code",
			args: "--harness agy --sign-in " + sid + " --code xyz-789",
			answers: []string{
				"GET " + at, status("agy", "AWAITING_CODE", url, ""),
				"POST " + at + "/code", status("agy", "COMPLETED", url, ""),
				"GET " + logins, loginState("agy", "OK", ""),
			},
			out: "agy is signed in.\n",
			asked: []string{
				"GET " + at,
				"POST " + at + `/code {"code":"xyz-789"}`,
				"GET " + logins,
			},
		},
		{
			name: "renew skips initial login check and sends renew=true",
			args: "--harness claude --renew",
			answers: []string{
				"POST " + start, status("claude", "COMPLETED", "", ""),
				"GET " + logins, loginState("claude", "OK", ""),
			},
			out: "claude login is renewed.\n",
			asked: []string{
				"POST " + start + ` {"harness":"claude","renew":true}`,
				"GET " + logins,
			},
		},
		{
			name: "failed sign-in names state and detail",
			args: "--harness claude",
			answers: []string{
				"GET " + logins, loginState("claude", "MISSING", ""),
				"POST " + start, status("claude", "FAILED", "", "container exited"),
			},
			exit: 1,
			err:  "Sign-in for claude FAILED: container exited.",
		},
		{
			name: "timeout cancels sign-in",
			args: "--harness claude --timeout PT0.05S",
			answers: []string{
				"GET " + logins, loginState("claude", "MISSING", ""),
				"POST " + start, status("claude", "STARTING", "", ""),
				"GET " + at, status("claude", "STARTING", "", ""),
				"DELETE " + at, status("claude", "CANCELLED", "", ""),
			},
			exit: 1,
			err:  "Sign-in for claude is still STARTING after PT0.05S.",
		},
		{
			name: "404 during poll explains restart",
			args: "--harness claude --sign-in " + sid,
			answers: []string{
				"GET " + at, status("claude", "STARTING", "", ""),
				"GET " + at, `404 {"message":"sign-in not found"}`,
			},
			exit: 1,
			err:  "qits-workspaces loses active sign-ins when it restarts",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := testkit.NewServices(t, c.answers...)
			got := commandtest.Run(Commands, s.Env(), c.in, strings.Fields("workspaces sign-in "+c.args)...)
			if got.Exit != c.exit || got.Out != c.out || (c.err != "" && !strings.Contains(got.Err, c.err)) || (c.err == "" && got.Err != "") {
				t.Errorf("got %+v\nwant exit=%d out=%q err~=%q", got, c.exit, c.out, c.err)
			}
			if c.asked != nil && !slices.Equal(s.Asked(), c.asked) {
				t.Errorf("asked %q\nwant  %q", s.Asked(), c.asked)
			}
		})
	}
}

func TestWorkspaceSignInUsageErrors(t *testing.T) {
	for line, want := range map[string]string{
		"--harness kimi":                    "--harness must be claude or agy",
		"--code 123":                        "--code needs --sign-in",
		"--renew --sign-in abc":             "--renew goes without --sign-in",
		"--harness claude --timeout nope":   "--timeout 'nope' is not a duration",
		"--harness claude --timeout 0s":     "--timeout must be longer than nothing",
	} {
		s := testkit.NewServices(t)
		got := commandtest.Run(Commands, s.Env(), "", strings.Fields("workspaces sign-in "+line)...)
		if got.Exit != 2 || !strings.HasPrefix(got.Err, want) || len(s.Asked()) > 0 {
			t.Errorf("%s: got %+v", line, got)
		}
	}
}
