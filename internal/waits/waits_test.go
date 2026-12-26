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
	w := clitest.New(t, Commands, "POST /workspaces/api/agents/a/waits", open, "POST "+project, open, "POST /workspaces/api/desks/qits/waits", open,
		"GET /projects/api/projects", `{"entries":[{"project":{"slug":"qits","name":"Platform"}}]}`,
		"GET /projects/api/projects/0a1b2c3d-0000-0000-0000-000000000001", `{"project":{"slug":"qits"}}`)
	for _, c := range []struct {
		line string
		body string // of the last request
		says string
	}{
		{"wait --agent a --event X --when a=1,2 --when !b --timeout 90m", `{"selection":{"event":"X","when":[[{"path":"a","op":"exact","value":"1,2"}],[{"path":"b","op":"exists","value":false}]]},"timeout":"PT1H30M"}`, `when     a="b c" !d e? g^="\"" h odd i`},
		{"wait --desk qits --event X", `{"selection":{"event":"X","when":[]}}`, "End your turn now"},
		{"wait --desk 0a1b2c3d-0000-0000-0000-000000000001 --after 1h", `{"timeout":"PT1H"}`, "when the time comes"},
		{"wait --desk Platform --after 1h", `{"timeout":"PT1H"}`, "when the time comes"},
		{"wait --event X --work qits-1", `{"selection":{"event":"X","when":[]},"work":"qits-1"}`, "Wait w-1: OPEN"},
		{"wait --agent a --event X --work qits-1", `{"selection":{"event":"X","when":[]},"work":"qits-1"}`, "  work     qits-1"},
		{"wait --agent a --after 1d --label x", `{"label":"x","timeout":"PT24H"}`, "when the time comes"},
	} {
		asked := w.Want("", c.line, 0, c.says)
		if last := asked[len(asked)-1]; !strings.HasSuffix(last, " "+c.body) {
			t.Errorf("%s\n%s", c.line, last)
		}
	}
	for line, says := range map[string]string{
		"wait": "Name the event", "wait --event 1": "is not an event name", "wait --event X": "No holder",
		"wait --event X --desk qits --work qits-1": "Leave out --work", "wait --after 1h --desk qits --work qits-1": "Leave out --work",
		"wait --event X --agent a --desk b": "mutually exclusive", "wait --after 1h --until x": "mutually exclusive",
		"wait --event X --desk other": "No project has the id, slug or name 'other'",
		"wait --until x":              "is not an instant", "wait --until 2001-01-01T00:00:00Z": "is not in the future", "wait --until 2999-01-01T00:00Z": "more than 24h away",
		"wait --after 1h --event X": "takes no --event", "wait --event X --agent a --when a==b": "an operator qits does not know",
		"wait --event X --timeout 5":                                 "is not a duration",
		"wait --event X --agent a" + strings.Repeat(" --when a", 17): "the most is 16",
	} {
		w.Want("", line, 2, says)
	}
}

// A qits-workspaces from before qits-5106 leaves out the item of an agent's wait: that is said.
func TestAnItemThatTheServiceDoesNotKeep(t *testing.T) {
	const kept, left = `201 {"id":"1","state":"OPEN","work":"qits-1"}`, `201 {"id":"1","state":"OPEN"}`
	w := clitest.New(t, Commands, "POST /workspaces/api/agents/a/waits", left, "POST /workspaces/api/agents/a/waits", left,
		"POST /workspaces/api/agents/a/waits", left, "POST /workspaces/api/agents/a/waits", kept)
	const says = "The wait does not carry the item 'qits-1'"
	w.Want("", "wait --event X --agent a --work qits-1", 0, says, "Declared. End your turn now")
	w.Want("", "wait --event X --agent a --work qits-1 -o json", 0, says)
	w.Want("", "wait --event X --agent a", 0, "!does not carry")
	w.Want("", "wait --event X --agent a --work 01a2a64f-a0fd-719d-aacc-1bc33f53b27a", 0, "!does not carry", "work     qits-1")
}

func TestAWaitThatIsOver(t *testing.T) {
	w := clitest.New(t, Commands, "POST /workspaces/api/agents/a/waits", `{"id":"1","state":"BROKEN","brokenReason":"gone"}`,
		"POST /workspaces/api/agents/a/waits", `{"id":"1","state":"MATCHED"}`, "POST /workspaces/api/agents/a/waits", `{"id":"1","state":"TIMED_OUT"}`)
	const line = "wait --event X --agent a"
	w.Want("", line, 1, "already BROKEN: gone")
	w.Want("", line, 0, "Matched already", "timer")
	w.Want("", line, 0, "Already TIMED_OUT")
}

// On the MCP server the holder comes from the caller's token, and not from the
// environment of the server.
func TestTheHolderOfAToken(t *testing.T) {
	const id = "7c1e2d3f-0000-4000-8000-000000000001"
	for claims, want := range map[string]string{
		`{"agent":"` + id + `","project":"x"}`:                               "/workspaces/api/agents/" + id + "/waits",
		`{"project":"` + id + `","context_kind":"desk-session"}`:             "/workspaces/api/desks/" + id + "/waits",
		`{"project":"` + id + `","groups":["qits:desk-admin"]}`:              "/workspaces/api/desks/" + id + "/waits",
		`{"project":"qits","context_kind":"desk-delivery"}`:                  "/workspaces/api/desks/qits/waits",
		`{"project":"*","groups":["qits:desk-admin"]}`:                       project,
		`{"project":"` + id + `","groups":["qits:agent"],"agent":"no uuid"}`: project,
		// Without a project claim the service says whose waits a desk's are (qits-5427).
		`{"context_kind":"desk-delivery","groups":["qits:agent","qits:desk","qits:desk-admin"]}`: "/workspaces/api/waits",
		`{"context_kind":"desk-session","project":null}`:                                         "/workspaces/api/waits",
		`{"context_kind":"desk-delivery","project":" "}`:                                         "/workspaces/api/waits",
		`{"context_kind":"desk-delivery","agent":"` + id + `"}`:                                  "/workspaces/api/agents/" + id + "/waits",
		`{"context_kind":"desk-delivery","project":"*"}`:                                         project,
		`{"context_kind":"desk-delivery","project":[]}`:                                          project,
		`{"context_kind":"project-agent","agent_id":"` + id + `"}`:                               project,
		`{"groups":["qits:desk-admin"]}`:                                                         project,
	} {
		s := testkit.NewServices(t)
		env := s.Env()
		env["QITS_AGENT_ID"] = "the-server"
		var out strings.Builder
		p := &platform.Platform{Env: env, Err: &out, Handed: "x." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".y"}
		app := &cli.App{In: strings.NewReader(""), Out: &out, Err: &out, Platform: p, HandWritten: Commands, Store: &index.Store{Platform: p, Dir: t.TempDir()}}
		line := []string{"wait", "--event", "X"}
		item := append(slices.Clone(line), "--work", "qits-1")
		if strings.Contains(want, "/desks/") || want == "/workspaces/api/waits" { // whose waits take no item
			if code := app.Run(context.Background(), item); code != 2 || !strings.Contains(out.String(), "Leave out --work") || len(s.Asked()) != 0 {
				t.Error(claims, code, out.String())
			}
		} else {
			line = item
		}
		app.Run(context.Background(), line)
		if asked := s.Asked(); !slices.ContainsFunc(asked, func(a string) bool { return strings.HasPrefix(a, "POST "+want+" ") }) {
			t.Error(claims, asked)
		}
	}
}

// In a harness it comes from the environment, where a desk is an agent too: its waits are the
// desk's, so that all of them are in one list (qits-4851).
func TestTheHolderInAHarness(t *testing.T) {
	const agent, desk = "7c1e2d3f-0000-4000-8000-000000000001", "7c1e2d3f-0000-4000-8000-000000000002"
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"an agent":            {map[string]string{"QITS_AGENT_ID": agent}, "/workspaces/api/agents/" + agent + "/waits"},
		"a desk":              {map[string]string{"QITS_DESK_PROJECT": desk}, "/workspaces/api/desks/" + desk + "/waits"},
		"a desk and an agent": {map[string]string{"QITS_DESK_PROJECT": desk, "QITS_AGENT_ID": agent}, "/workspaces/api/desks/" + desk + "/waits"},
	} {
		gotAgent, gotDesk, _ := caller(&platform.Platform{Env: c.env})
		got := "/workspaces/api/desks/" + gotDesk + "/waits"
		if gotAgent != "" {
			got = "/workspaces/api/agents/" + gotAgent + "/waits"
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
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

// The generated `wait branch` sends the project it is given, never another one (qits-5168).
func TestTheProjectOfABranchWait(t *testing.T) {
	w := clitest.New(t, Commands, "POST /workspaces/api/waits", open)
	w.Shipped = true
	for line, body := range map[string]string{
		"wait branch ticket/qits-1 --until live --repository app --project qits": `{"branch":"ticket/qits-1","project":"qits","repository":"app","until":"live"}`,
		"wait branch ticket/qits-1 --until live":                                 `{"branch":"ticket/qits-1","until":"live"}`,
	} {
		if got := w.Want("", line, 0, "w-1"); !slices.Equal(got, []string{"POST /workspaces/api/waits " + body}) {
			t.Errorf("%s\n%q", line, got)
		}
	}
	w.Want("", "wait branch --help", 0, "With --project only that")
}
