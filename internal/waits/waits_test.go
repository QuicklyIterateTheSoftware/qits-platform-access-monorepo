package waits

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

// cmd/compare runs these commands beside Java's.

const (
	project = "/workspaces/api/project-agent/waits"
	open    = `201 {"id":"w-1","state":"OPEN","label":"l","selection":{"event":"E","when":[[{"path":"a","op":"exact","value":"b c"},{"path":"d","op":"exists","value":false},{"path":"e","op":"exists","value":true},{"path":"g","op":"prefix","value":"\""},{"path":"h","op":"odd","value":"i"}]]},"createdAt":"2026-01-01T00:00:00Z","expiresAt":"2026-01-01T00:00:00Z","work":"qits-1","subjectState":"JOINED"}`
)

func TestDeclare(t *testing.T) {
	w := clitest.New(t, Commands, "POST /workspaces/api/agents/a/waits", open, "POST "+project, open, "POST /workspaces/api/desks/p1/waits", open,
		"GET /projects/api/projects", `{"entries":[{"project":{"id":"p1","slug":"qits"}}]}`,
		"GET /projects/api/work/qits-1", `{"id":"u-1","qualifiedId":"qits-1","archetype":"TICKET"}`,
		"GET /projects/api/work/archetypes", `{"archetypes":[{"archetype":"TICKET","lifecycle":["REPORTED","DONE"]}]}`)
	for _, c := range []struct {
		line string
		body string // of the last request
		says string
	}{
		{"wait --agent a --event X --when a=1,2 --when !b --timeout 90m", `{"selection":{"event":"X","when":[[{"path":"a","op":"exact","value":"1,2"}],[{"path":"b","op":"exists","value":false}]]},"timeout":"PT1H30M"}`, `when     a="b c" !d e? g^="\"" h odd i`},
		{"wait --desk qits --event X", `{"selection":{"event":"X","when":[]}}`, "End your turn now"},
		{"wait --agent a --after 1d --label x", `{"label":"x","timeout":"PT24H"}`, "when the time comes"},
		{"wait branch ticket/qits-1 --until LIVE --repository r", `{"branch":"ticket/qits-1","repository":"r","until":"live"}`, "branch ticket/qits-1 in r is JOINED now; waiting until live."},
		{"wait branch ticket/qits-1 --until live --work qits-2 --project x", `{"branch":"ticket/qits-1","until":"live","work":"qits-2"}`, "--project is deprecated"},
		{"wait release-request 4F2A91C0-1d2e-4c3b-9a8f-0123456789ab --agent a", `{"releaseRequest":"4f2a91c0-1d2e-4c3b-9a8f-0123456789ab"}`, "release request 4f2a91c0 is JOINED"},
		{"wait work qits-1 --status done", `{"label":"qits-1 to reach DONE","selection":{"event":"EntityTransitioned","when":[[{"path":"entities[].entityId","op":"exact","value":"u-1"},{"path":"entities[].status","op":"exact","value":"DONE"}]]},"work":"qits-1"}`, "Wait w-1: OPEN"},
	} {
		asked := w.Want("", c.line, 0, c.says)
		if last := asked[len(asked)-1]; !strings.HasSuffix(last, " "+c.body) {
			t.Errorf("%s\n%s", c.line, last)
		}
	}
	for line, says := range map[string]string{
		"wait": "Name the event", "wait --event 1": "is not an event name", "wait --event X": "No holder",
		"wait --event X --agent a --desk b": "mutually exclusive", "wait --after 1h --until x": "mutually exclusive",
		"wait --until x": "is not an instant", "wait --until 2001-01-01T00:00:00Z": "is not in the future", "wait --until 2999-01-01T00:00Z": "more than 24h away",
		"wait --after 1h --event X": "takes no --event", "wait --event X --agent a --when a==b": "an operator qits does not know",
		"wait --event X --timeout 5": "is not a duration", "wait release-request 4f2a": "is neither",
		"wait work qits-1 --status odd --agent a": "has no status ODD", "wait branch main --until live": "No holder",
		"wait --event X --agent a" + strings.Repeat(" --when a", 17): "the most is 16",
	} {
		w.Want("", line, 2, says)
	}
}

func TestAWaitThatIsOver(t *testing.T) {
	w := clitest.New(t, Commands, "POST /workspaces/api/agents/a/waits", `{"id":"1","state":"BROKEN","brokenReason":"gone","subjectError":"down"}`,
		"POST /workspaces/api/agents/a/waits", `{"id":"1","state":"MATCHED","subjectState":"LIVE"}`, "POST /workspaces/api/agents/a/waits", `{"id":"1","state":"TIMED_OUT"}`,
		"POST /workspaces/api/agents/a/waits", `{"id":"1","subjectState":"FAILED"}`)
	const line = "wait branch x --until live --agent a"
	w.Want("", line, 1, "already BROKEN: gone", "cannot read where branch x stands (down)")
	w.Want("", line, 0, "branch x is already LIVE.", "Matched already", "timer")
	w.Want("", line, 0, "Already TIMED_OUT")
	w.Want("", line, 0, "waiting for its next outcome")
}

func TestListAndCancel(t *testing.T) {
	two := `{"waits":[{"id":"1","state":"OPEN","work":"qits-1"},{"id":"2","state":"MATCHED"}]}`
	w := clitest.New(t, Commands, "GET "+project, two, "GET /workspaces/api/agents/a/waits", `[{"wait":{"id":"3","state":"OPEN"}}]`,
		"GET /workspaces/api/agents/b/waits", `{"entries":[]}`, "DELETE "+project+"/1", "204 ", "DELETE "+project+"/2", `{"id":"2","state":"CANCELLED","closedAt":"x"}`)
	asked := w.Want("", "wait list --state matched --work qits-1", 0, "2 ", "!qits-1")
	if asked[0] != "GET "+project+"?work=qits-1&state=all" {
		t.Error(asked)
	}
	if asked := w.Want("", "wait list --state OPEN -o json", 0, `"waits"`); asked[0] != "GET "+project {
		t.Error(asked)
	}
	w.Want("", "wait list", 0, "WORK", "qits-1")
	w.Want("", "wait list --agent a", 0, "3 ", "!WORK")
	w.Want("", "wait list --agent b --state BROKEN", 0, "No BROKEN waits.")
	w.Want("", "wait cancel 1", 0, "Cancelled wait 1.")
	w.Want("", "wait cancel 1 -o json", 0, "!Cancelled")
	w.Want("", "wait cancel 2", 0, "Wait 2: CANCELLED", "closed")
}

// On the MCP server the holder comes from the caller's token, and not from the
// environment of the server.
func TestTheHolderOfAToken(t *testing.T) {
	const id = "7c1e2d3f-0000-4000-8000-000000000001"
	for claims, want := range map[string]string{
		`{"agent":"` + id + `","project":"x"}`:                               "/workspaces/api/agents/" + id + "/waits",
		`{"project":"` + id + `","context_kind":"desk-session"}`:             "/workspaces/api/desks/" + id + "/waits",
		`{"project":"` + id + `","groups":["qits:desk-admin"]}`:              "/workspaces/api/desks/" + id + "/waits",
		`{"project":"` + id + `","groups":["qits:agent"],"agent":"no uuid"}`: project,
	} {
		s := testkit.NewServices(t)
		env := s.Env()
		env["QITS_AGENT_ID"] = "the-server"
		var out strings.Builder
		p := &platform.Platform{Env: env, Err: &out, Handed: "x." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".y"}
		app := &cli.App{In: strings.NewReader(""), Out: &out, Err: &out, Platform: p, HandWritten: Commands, Store: &index.Store{Platform: p, Dir: t.TempDir()}}
		app.Run(context.Background(), []string{"wait", "list"})
		if asked := s.Asked(); !slices.ContainsFunc(asked, func(a string) bool { return strings.HasPrefix(a, "GET "+want) }) {
			t.Error(claims, asked)
		}
	}
}

func TestDurations(t *testing.T) {
	for given, want := range map[string]string{"30m": "PT30M", "1H30m": "PT1H30M", "1d": "PT24H", "PT2H": "PT2H", "p1dt1.5s": "PT24H1.5S", "PT-1H2H": "", "PT1H-30M": "PT30M",
		"0s": "", "-5m": "", "PT": "", "P1DT": "", "1h ": "", "99999999999999999999h": "", "999999999d": "", "PT0.25S": "PT0.25S"} {
		if got, err := iso(given, "--timeout"); got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q %v", given, got, err)
		}
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 1, time.UTC)
	for given, want := range map[string]string{"2026-01-01T01:00Z": "PT1H", "2026-01-01T01:00:00.5+01": "PT1S", "2026-01-01t01:00:01+01:00": "PT1S", "2026-01-02T00:00:00Z": "PT24H", "2026-01-02T00:00:01Z": ""} {
		if got, _ := until(given, now); got != want {
			t.Errorf("%s: %q, want %q", given, got, want)
		}
	}
}

func TestWhen(t *testing.T) {
	for given, want := range map[string]string{
		`a="b c" d`: "has no operator", `a="b`: "not closed", `a="b"c`: "after the closing quote", `a=b"c"`: "a quote inside", `^=x`: "names no path", `1=x`: "is not one",
		`a?b`: "stands alone", `a^=""`: "every value has", `a=`: "an empty value", `!a=b`: "takes a path alone", ``: "is empty", `a? a? a? a? a? a? a? a? a?`: "the most is 8",
		`a.a.a.a.a.a.a.a.a=1`: "9 segments", strings.Repeat("a", 257) + "=1": "longer than 256", "a=" + strings.Repeat("ä", 1025): "longer than 1024",
	} {
		if _, err := parseWhen(given); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", given, err)
		}
	}
	if got, err := parseWhen(`a="x \"y\\ z" b=""`); err != nil || got[0].Value != `x "y\ z` || got[1].Value != "" {
		t.Error(got, err)
	}
}
