package targets

import (
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func TestSignIn(t *testing.T) {
	poll = time.Millisecond
	absent := strings.Replace(box, "PRESENT", "ABSENT", 1)
	at := path + "/sign-ins/s1"
	state := func(name, more string) string { return `{"signInId":"s1","state":"` + name + `"` + more + `}` }
	url := `,"url":"https://claude.example/x"`
	open := "Open this URL in a browser and sign in:\n  https://claude.example/x\n"
	shared := "The claude login is shared: this one sign-in renews it for every target.\n"
	renewed := "The shared claude login is renewed (signed in on box).\n"
	for _, c := range []struct {
		name, args, stdin string
		answers           []string
		exit              int
		out, err          string
		asked             []string // the last requests
	}{
		{name: "signed in already", answers: []string{"GET " + path, box}, out: "box is already signed in.\n"},
		{name: "the code is typed once", stdin: " 123 \n", out: "Open this URL in a browser and sign in:\n  https://claude.example/x\nPaste the code the browser shows:\nbox is signed in.\n",
			answers: []string{"GET " + path, absent, "GET " + path, absent, "GET " + path, box, "POST " + path + "/sign-ins", state("STARTING", ""),
				"GET " + at, state("AWAITING_CODE", url), "POST " + at + "/code", state("AWAITING_CODE", url), "GET " + at, state("SUCCEEDED", url)},
			asked: []string{`POST ` + at + `/code {"code":"123"}`, "GET " + at, "GET " + path, "GET " + path}},
		{name: "no code", exit: 1, err: "No code given. Resume with `qits targets sign-in --target box --sign-in s1 --code <code>`.",
			answers: []string{"GET " + path, absent, "POST " + path + "/sign-ins", state("AWAITING_CODE", "")}},
		{name: "kimi shows a code", args: " --harness KIMI", out: "Open this URL in a browser and sign in:\n  https://claude.example/x\nEnter the code AB there.\n", exit: 1,
			err:     "Sign-in for box FAILED: no luck.",
			answers: []string{"GET " + path, box, "POST " + path + "/sign-ins", state("AWAITING_CODE", url+`,"userCode":"AB"`), "GET " + at, state("FAILED", `,"detail":"no luck"`)}},
		{name: "agy takes a code", args: " --harness agy", stdin: "g1\n", out: "Open this URL in a browser and sign in:\n  https://claude.example/x\nPaste the code the browser shows:\nbox is signed in.\n",
			answers: []string{"GET " + path, box, "POST " + path + "/sign-ins", state("AWAITING_CODE", url), "POST " + at + "/code", state("SUCCEEDED", url), "GET " + path, strings.Replace(box, `"kimi"`, `"agy":"PRESENT","kimi"`, 1)},
			asked:   []string{"GET " + path, "POST " + path + `/sign-ins {"harness":"agy"}`, `POST ` + at + `/code {"code":"g1"}`, "GET " + path}},
		{name: "starting progress prints once per change", args: " --harness agy", stdin: "g1\n",
			out: "Pulling image workspace:1...\nStarting agy login in workspace:1...\nOpen this URL in a browser and sign in:\n  https://claude.example/x\nPaste the code the browser shows:\nbox is signed in.\n",
			answers: []string{
				"GET " + path, box,
				"POST " + path + "/sign-ins", state("STARTING", `,"detail":"Pulling image workspace:1..."`),
				"GET " + at, state("STARTING", `,"detail":"Pulling image workspace:1..."`),
				"GET " + at, state("STARTING", `,"detail":"Starting agy login in workspace:1..."`),
				"GET " + at, state("AWAITING_CODE", url),
				"POST " + at + "/code", state("SUCCEEDED", url),
				"GET " + path, strings.Replace(box, `"kimi"`, `"agy":"PRESENT","kimi"`, 1),
			},
			asked: []string{"GET " + path}},
		{name: "resumed with a code", args: " --sign-in s1 --code 9", out: "box is signed in.\n",
			answers: []string{"GET " + path, absent, "GET " + path, box, "GET " + at, state("AWAITING_CODE", ""), "POST " + at + "/code", state("SUCCEEDED", "")}, asked: []string{"GET " + at, `POST ` + at + `/code {"code":"9"}`, "GET " + path}},
		{name: "resumed", args: " --sign-in s1", exit: 1, err: "Sign-in for box EXPIRED.", answers: []string{"GET " + path, absent, "GET " + at, state("EXPIRED", "")}},
		{name: "renewed", args: " --renew", stdin: "123\n", out: shared + open + "Paste the code the browser shows:\n" + renewed,
			answers: []string{"GET " + path, box, "POST " + path + "/sign-ins", state("AWAITING_CODE", url), "POST " + at + "/code", state("SUCCEEDED", url)},
			asked:   []string{"GET " + path, "POST " + path + `/sign-ins {"harness":"claude","renew":true}`, `POST ` + at + `/code {"code":"123"}`, "GET " + path}},
		{name: "kimi renewed", args: " --renew --harness kimi", out: "box is signed in.\n",
			answers: []string{"GET " + path, strings.Replace(box, "ABSENT", "PRESENT", 1), "POST " + path + "/sign-ins", state("SUCCEEDED", "")},
			asked:   []string{"POST " + path + `/sign-ins {"harness":"kimi","renew":true}`, "GET " + path}},
		{name: "renewal without a code", args: " --renew", exit: 1, err: "Resume with `qits targets sign-in --target box --sign-in s1 --code <code>`.",
			answers: []string{"GET " + path, box, "POST " + path + "/sign-ins", state("AWAITING_CODE", "")}},
		{name: "renewal resumed", args: " --sign-in s1 --code 9", out: open + "box is signed in.\n",
			answers: []string{"GET " + path, box, "GET " + at, state("AWAITING_CODE", url), "POST " + at + "/code", state("AWAITING_CODE", url), "GET " + at, state("SUCCEEDED", url)},
			asked:   []string{"GET " + at, `POST ` + at + `/code {"code":"9"}`, "GET " + at, "GET " + path}},
		{name: "resumed after it succeeded", args: " --sign-in s1 --code 9", out: "box is signed in.\n",
			answers: []string{"GET " + path, box, "GET " + at, state("SUCCEEDED", url)}, asked: []string{"GET " + path, "GET " + at, "GET " + path}},
		{name: "resumed after it failed", args: " --sign-in s1 --code 9", exit: 1, err: "Sign-in for box FAILED: no luck.",
			answers: []string{"GET " + path, box, "GET " + at, state("FAILED", url+`,"detail":"no luck"`)}, asked: []string{"GET " + path, "GET " + at}},
		{name: "runner too old", args: " --renew", exit: 1, out: shared, err: "HTTP 409: SIGN_IN_NOT_SUPPORTED: The runner is too old to renew.",
			answers: []string{"GET " + path, box, "POST " + path + "/sign-ins", `409 {"error":"SIGN_IN_NOT_SUPPORTED","detail":"The runner is too old to renew."}`}},
		{name: "too late", args: " --timeout PT0.01S", exit: 1, err: "Sign-in for box is still STARTING after PT0.01S.",
			answers: []string{"GET " + path, absent, "POST " + path + "/sign-ins", state("STARTING", ""), "GET " + at, state("STARTING", ""), "DELETE " + at, "204 "}, asked: []string{"DELETE " + at}},
		{name: "never reported", args: " --timeout PT0.01S", exit: 1, err: "Target box is still ABSENT after PT0.01S.",
			answers: []string{"GET " + path, absent, "POST " + path + "/sign-ins", state("SUCCEEDED", "")}},
		{name: "refused", exit: 1, err: "Your roles do not allow this", answers: []string{"GET " + path, absent, "POST " + path + "/sign-ins", "403 {}"}},
	} {
		s := testkit.NewServices(t, c.answers...)
		got := commandtest.Run(Commands(), s.Env(), c.stdin, strings.Fields("targets sign-in --target box"+c.args)...)
		asked := s.Asked()
		if got.Exit != c.exit || c.out != "" && got.Out != c.out || !strings.Contains(got.Err, c.err) || c.err == "" && got.Err != "" ||
			!slices.Equal(asked[max(0, len(asked)-len(c.asked)):], c.asked) {
			t.Errorf("%s: %+v %q", c.name, got, asked)
		}
	}
}

func TestSignInUsage(t *testing.T) {
	for args, want := range map[string]string{
		"sign-in --renew": "--renew needs --target",
		"sign-in --target box --renew --sign-in s1": "--renew goes without --sign-in",
		"sign-in --target box --renew --code 1":     "--code needs --sign-in",
	} {
		s := testkit.NewServices(t)
		if got := run(s, args); got.Exit != 2 || !strings.Contains(got.Err, want) || len(s.Asked()) != 0 {
			t.Errorf("%s: %+v", args, got)
		}
	}
}

func TestWhoIsNotSignedIn(t *testing.T) {
	s := testkit.NewServices(t, "GET /system/api/targets", `[]`, "GET /system/api/targets", list1)
	if got := run(s, "sign-in"); got.Out != "No targets.\n" {
		t.Error(got)
	}
	if got := run(s, "sign-in"); got.Out != "Every target is signed in for claude.\n" {
		t.Error(got)
	}
	if got := run(s, "sign-in --harness kimi"); !strings.Contains(got.Out, "Not signed in for kimi: 1.") || !strings.Contains(got.Out, "qits targets sign-in --target box --harness kimi\n") {
		t.Error(got)
	}
}
