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
		{name: "no code", exit: 1, err: "No code given. Resume with `qits targets sign-in --target " + id + " --sign-in s1 --code <code>`.",
			answers: []string{"GET " + path, absent, "POST " + path + "/sign-ins", state("AWAITING_CODE", "")}},
		{name: "kimi shows a code", args: " --harness KIMI", out: "Open this URL in a browser and sign in:\n  https://claude.example/x\nEnter the code AB there.\n", exit: 1,
			err:     "Sign-in for box FAILED: no luck.",
			answers: []string{"GET " + path, box, "POST " + path + "/sign-ins", state("AWAITING_CODE", url+`,"userCode":"AB"`), "GET " + at, state("FAILED", `,"detail":"no luck"`)}},
		{name: "resumed with a code", args: " --sign-in s1 --code 9", out: "box is signed in.\n",
			answers: []string{"GET " + path, absent, "GET " + path, box, "POST " + at + "/code", state("SUCCEEDED", "")}, asked: []string{`POST ` + at + `/code {"code":"9"}`, "GET " + path}},
		{name: "resumed", args: " --sign-in s1", exit: 1, err: "Sign-in for box EXPIRED.", answers: []string{"GET " + path, absent, "GET " + at, state("EXPIRED", "")}},
		{name: "too late", args: " --timeout PT0.01S", exit: 1, err: "Sign-in for box is still STARTING after PT0.01S.",
			answers: []string{"GET " + path, absent, "POST " + path + "/sign-ins", state("STARTING", ""), "GET " + at, state("STARTING", ""), "DELETE " + at, "204 "}, asked: []string{"DELETE " + at}},
		{name: "never reported", args: " --timeout PT0.01S", exit: 1, err: "Target box is still ABSENT after PT0.01S.",
			answers: []string{"GET " + path, absent, "POST " + path + "/sign-ins", state("SUCCEEDED", "")}},
		{name: "refused", exit: 1, err: "Your roles do not allow this", answers: []string{"GET " + path, absent, "POST " + path + "/sign-ins", "403 {}"}},
	} {
		s := testkit.NewServices(t, c.answers...)
		got := commandtest.Run(Commands(), s.Env(), c.stdin, strings.Fields("targets sign-in --target "+id+c.args)...)
		asked := s.Asked()
		if got.Exit != c.exit || c.out != "" && got.Out != c.out || !strings.Contains(got.Err, c.err) || c.err == "" && got.Err != "" ||
			!slices.Equal(asked[max(0, len(asked)-len(c.asked)):], c.asked) {
			t.Errorf("%s: %+v %q", c.name, got, asked)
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
