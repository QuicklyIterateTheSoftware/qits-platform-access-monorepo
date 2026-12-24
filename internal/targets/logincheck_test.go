package targets

import (
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

const (
	before = "2026-12-23T10:00:00Z"
	later  = "2026-12-23T10:01:00Z"
)

// target is a row of the service. slots are its total, then what is reserved
// and the most for a workspace and for a desk.
func target(name, state, slots, claude, checkedAt string) string {
	n := strings.Fields(slots)
	if checkedAt != "null" {
		checkedAt = `"` + checkedAt + `"`
	}
	return `{"id":"id-` + name + `","name":"` + name + `","registered":true,"connectionState":"` + state + `","slotsTotal":` + n[0] +
		`,"reservations":{"workspace":` + n[1] + `,"desk":` + n[2] + `},"maximums":{"workspace":` + n[3] + `,"desk":` + n[4] + `}` +
		`,"login":{"claude":"` + claude + `","kimi":"ABSENT","checkedAt":` + checkedAt + `,"unansweredSince":null}}`
}

const both = "2 0 0 null null"

func list(targets ...string) string { return "[" + strings.Join(targets, ",") + "]" }

func TestLoginCheckOfAll(t *testing.T) {
	poll = time.Millisecond
	const all = "GET /system/api/targets"
	skippedOnes := []string{
		target("laptop", "CONNECTED", "0 0 0 0 0", "ABSENT", before),
		target("gone", "DISCONNECTED", both, "PRESENT", before),
		strings.Replace(target("new", "DISCONNECTED", both, "UNKNOWN", "null"), `"registered":true`, `"registered":false`, 1),
	}
	with := func(targets ...string) string { return list(append(targets, skippedOnes...)...) }
	first := with(target("a", "CONNECTED", both, "PRESENT", before), target("b", "UPGRADING", both, "UNKNOWN", "null"))
	asked := []string{all, "POST /system/api/targets/id-a/login-check", "POST /system/api/targets/id-b/login-check"}
	accept := []string{"POST /system/api/targets/id-a/login-check", "202 ", "POST /system/api/targets/id-b/login-check", "202 "}

	// a answers before b, which was never checked.
	s := testkit.NewServices(t, append(accept, all, first, all, first,
		all, with(target("a", "CONNECTED", both, "PRESENT", later), target("b", "CONNECTED", both, "UNKNOWN", "null")),
		all, with(target("a", "CONNECTED", both, "PRESENT", later), target("b", "CONNECTED", both, "ABSENT", later)))...)
	got := run(s, "login-check")
	want := [][]string{
		{"NAME", "CLAUDE", "KIMI", "AGY", "CHECKED AT", "RESULT", "DETAIL"},
		{"a", "PRESENT", "ABSENT", "-", "2026-12-23 ", "checked", "-"},
		{"b", "ABSENT", "ABSENT", "-", "2026-12-23 ", "checked", "-"},
		{"laptop", "-", "-", "-", "-", "skipped", "release-only: no slot for a workspace or a desk"},
		{"gone", "-", "-", "-", "-", "skipped", "disconnected"},
		{"new", "-", "-", "-", "-", "skipped", "not registered"},
	}
	lines := strings.Split(got.Out, "\n")
	for i, cells := range want {
		at := 0
		for _, cell := range cells {
			next := strings.Index(lines[i][at:], cell)
			if next < 0 {
				t.Fatalf("line %d has no %q behind %d:\n%s", i, cell, at, got.Out)
			}
			at += next + len(cell)
		}
	}
	signIns := "\nNot signed in:\n  qits targets sign-in --target a --harness kimi\n" +
		"  qits targets sign-in --target b --harness claude\n  qits targets sign-in --target b --harness kimi\n"
	if requests := s.Asked(); got.Exit != 0 || got.Err != "" || !strings.HasSuffix(got.Out, signIns) || !slices.Equal(requests, append(slices.Clone(asked), all, all, all)) {
		t.Errorf("%+v %q", got, requests)
	}

	// b does not answer.
	s = testkit.NewServices(t, append(accept, all, first,
		all, with(target("a", "CONNECTED", both, "PRESENT", later), target("b", "UPGRADING", both, "UNKNOWN", "null")))...)
	got = run(s, "login-check --timeout PT0.05S -o json")
	for _, part := range []string{
		`"name" : "a",` + "\n" + `  "result" : "CHECKED",` + "\n" + `  "detail" : "",` + "\n" + `  "login" : {` + "\n" + `    "claude" : "PRESENT"`,
		`"name" : "b",` + "\n" + `  "result" : "NO_ANSWER",` + "\n" + `  "detail" : "no answer within PT0.05S",` + "\n" + `  "login" : null`,
		`"name" : "gone",` + "\n" + `  "result" : "SKIPPED"`,
	} {
		if !strings.Contains(got.Out, part) {
			t.Errorf("no %s in\n%s", part, got.Out)
		}
	}
	if got.Exit != 1 || got.Err != "No new login state of b." {
		t.Errorf("%+v", got)
	}

	// b cannot be asked: it has just gone, or the service fails for it.
	for refusal, c := range map[string]struct {
		detail string
		exit   int
	}{
		`409 {"error":"TARGET_UNAVAILABLE","detail":"gone"}`: {"disconnected", 0},
		`500 {}`: {"HTTP 500", 1},
	} {
		s = testkit.NewServices(t, accept[0], accept[1], accept[2], refusal, all, first,
			all, with(target("a", "CONNECTED", both, "PRESENT", later)))
		if got = run(s, "login-check"); got.Exit != c.exit || !strings.Contains(got.Out, "checked") || !strings.Contains(got.Out, c.detail) {
			t.Errorf("%s: %+v", refusal, got)
		}
	}

	// A refusal of the caller's roles is the same for every target.
	s = testkit.NewServices(t, accept[0], "403 {}", all, first)
	if got = run(s, "login-check"); got.Exit != 1 || got.Out != "" || !strings.Contains(got.Err, "Your roles do not allow this") || !slices.Equal(s.Asked(), asked[:2]) {
		t.Errorf("%+v", got)
	}

	// Nothing to ask.
	s = testkit.NewServices(t, all, list(skippedOnes...))
	if got = run(s, "login-check"); got.Exit != 0 || len(s.Asked()) != 1 || strings.Count(got.Out, "skipped") != 3 {
		t.Errorf("%+v", got)
	}
}

func TestLoginCheckOfOne(t *testing.T) {
	poll = time.Millisecond
	const ask = "POST /system/api/targets/id-box/login-check"
	one := func(claude, checkedAt string) string {
		return target("box", "CONNECTED", "0 0 0 0 0", claude, checkedAt)
	}
	held := strings.Replace(one("PRESENT", later), `"unansweredSince":null`, `"unansweredSince":"`+later+`"`, 1)
	for _, c := range []struct {
		name     string
		answers  []string
		exit     int
		out, err string
	}{
		{"release-only, but named", []string{ask, "202 ", "GET " + path, one("PRESENT", before), "GET " + path, one("PRESENT", later)}, 0, "checked", ""},
		{"disconnected", []string{ask, `409 {"error":"TARGET_UNAVAILABLE","detail":"Target box is not connected"}`, "GET " + path, one("PRESENT", before)}, 1, "", "TARGET_UNAVAILABLE"},
		{"unknown", []string{"GET " + path, "404 {}"}, 1, "", "404"},
		{"the last login is held", []string{ask, "202 ", "GET " + path, one("PRESENT", before), "GET " + path, held}, 1, "the runner could not read the login", "No new login state of box."},
		{"never read", []string{ask, "202 ", "GET " + path, one("UNKNOWN", "null"), "GET " + path, one("UNKNOWN", later)}, 1, "the runner could not read the login", "No new login state of box."},
	} {
		s := testkit.NewServices(t, c.answers...)
		got := run(s, "login-check --target box")
		if got.Exit != c.exit || !strings.Contains(got.Out, c.out) || c.out == "" && got.Out != "" || !strings.Contains(got.Err, c.err) || c.err == "" && got.Err != "" {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	s := testkit.NewServices(t)
	if got := run(s, "login-check --timeout x"); got.Exit != 2 || !strings.Contains(got.Err, "--timeout 'x' is not a duration") || len(s.Asked()) > 0 {
		t.Errorf("%+v", got)
	}
}

// As CanEverRun of qits-system has it.
func TestWhoIsViable(t *testing.T) {
	for slots, viable := range map[string]bool{
		"1 0 1 null null": true, // a desk
		"3 3 0 3 0":       true, // workspaces
		"0 0 0 null null": false,
		"2 0 0 0 0":       false,
		"1 0 1 null 0":    false, // its one slot is held for desks, which may not run
		"1 2 0 null 0":    true,  // more is reserved than there is
	} {
		v, err := answer.Parse([]byte(target("box", "CONNECTED", slots, "PRESENT", before)))
		if err != nil {
			t.Fatal(err)
		}
		if why := notViable(v); (why == "") != viable {
			t.Errorf("%s: %q", slots, why)
		}
	}
}
