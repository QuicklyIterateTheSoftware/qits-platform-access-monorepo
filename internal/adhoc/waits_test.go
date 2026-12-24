package adhoc

import (
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

func TestWhatTheAgentWaitsFor(t *testing.T) {
	said, err := answer.Parse([]byte(strings.ReplaceAll(`{"waits":[
		{"subjectKind":"RELEASE_REQUEST","subjectQualifiedId":"qx-rr-3","subjectRef":"u-u-i-d","subjectState":"FOLDED","label":"it is out","work":"qits-7","createdAt":"2026-12-23T10:00:00Z","expiresAt":"UNTIL"},
		{"subjectKind":"CI_RUN","subjectId":"u-u-i-d","subjectRef":"272392","subjectState":"RUNNING"},
		{"subjectKind":"COMMENTS","subjectQualifiedId":"qits-9"},
		{"subjectKind":"WORK_ITEM","subjectQualifiedId":"qits-8","subjectState":"IMPLEMENTING","label":"qits-8"},
		{"subjectKind":"TIMER","label":"look\u001b[2J again","expiresAt":"UNTIL"},
		{"subjectKind":"BRANCH","subjectRef":"ticket/qits-9","label":"ticket/qits-9 is live"},
		{"subjectKind":"OTHER","brokenReason":"no such event","label":"x"}]}`, "UNTIL", time.Now().Add(125*time.Minute).Format(time.RFC3339))))
	if err != nil {
		t.Fatal(err)
	}
	clock := func(text string) string {
		at, _ := time.Parse(time.RFC3339, text)
		return at.Local().Format("15:04")
	}
	until := "2h05m left"
	want := []entry{
		{id: "qx-rr-3", status: "FOLDED", text: "since " + clock("2026-12-23T10:00:00Z") + ", " + until + " · it is out · qits-7", page: "https://q.eu/projects/qits/release-requests/qx-rr-3"},
		{id: "step 272392", status: "RUNNING", page: "https://q.eu/projects/qits/releases/builds/272392"},
		{id: "comments on qits-9", status: "-", page: "https://q.eu/projects/qits/work/detail/qits-9"},
		{id: "qits-8", status: "IMPLEMENTING", page: "https://q.eu/projects/qits/work/detail/qits-8"},
		{id: "timer", status: "-"},
		{id: "branch", status: "-", text: "ticket/qits-9 is live"},
		{id: "event", status: "broken", text: "no such event · x", alarm: true},
	}
	a := &agent{source: source{slug: "qits"}, head: head{name: "a", landing: "https://q.eu", number: 1, loaded: true}}
	a.layWaits(placed{Waits: waitsOf(said), Heard: true})
	for i, one := range a.head.waits {
		want[i].wait = true
		if i == 4 { // the text of others cannot steer the terminal
			if !strings.HasPrefix(one.text, until+" · look") || strings.Contains(one.text, "\x1b") {
				t.Errorf("%q", one.text)
			}
			one.text = ""
		}
		if one != want[i] {
			t.Errorf("%d: %+v\nwant %+v", i, one, want[i])
		}
		if a.head.opens(one) != (want[i].page != "") {
			t.Errorf("%d opens: %v", i, a.head.opens(one))
		}
	}
	a.head.toggle(waitTile, false)
	lines := strings.Join(a.head.render(100, 40), "\n")
	if !strings.Contains(lines, "F5 7 waits") || !strings.Contains(lines, "step 272392") || strings.Contains(lines, "q closes qits") {
		t.Error(lines)
	}
	a.layWaits(placed{Waits: waitsOf(said)[:1], Heard: true})
	if one := a.head.render(100, 40)[0]; !strings.Contains(one, "F5 1 wait ") {
		t.Error(one)
	}
	a.layWaits(placed{Heard: true})
	if lines := strings.Join(a.head.render(100, 40), "\n"); !strings.Contains(lines, "F5 0 waits") || !strings.Contains(lines, "It waits for nothing") {
		t.Error(lines)
	}
	a.layWaits(placed{})
	if lines := strings.Join(a.head.render(100, 40), "\n"); !strings.Contains(lines, "F5 … waits") || !strings.Contains(lines, "Loading") {
		t.Error(lines)
	}
	for d, want := range map[time.Duration]string{-time.Hour: "ends now", 5 * time.Minute: "5m left", 24 * time.Hour: "24h00m left"} {
		if got := left(d); got != want {
			t.Errorf("%v is %q", d, got)
		}
	}
	for raw, want := range map[string]string{"\x1b[15~": "f5", "\x1b[[E": "f5", "\x1b[15;5~": "ctrl-f5"} {
		if got := keyOf([]byte(raw)); got != want {
			t.Errorf("%q is %q", raw, got)
		}
	}
}
