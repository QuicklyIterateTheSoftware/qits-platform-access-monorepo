package observe

import (
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const (
	telemetry = "/observability/api/telemetry"
	print     = "0123456789abcdef0123456789abcdef"
)

func run(s *testkit.Services, args ...string) commandtest.Outcome {
	return commandtest.Run(Commands(), s.Env(), "", append([]string{"observe"}, args...)...)
}

func contains(t *testing.T, line string, got commandtest.Outcome, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if got.Exit != 0 || !strings.Contains(got.Out, want) {
			t.Errorf("%s: no %q in %+v", line, want, got)
		}
	}
}

func TestQuery(t *testing.T) {
	search := "POST " + telemetry + "/records/search"
	args := func(more ...string) []string {
		return append([]string{"query", "--filter", "body~a,b", "--since", "2026-12-01T00:00:00Z", "--until", "2026-12-02T00:00:00Z"}, more...)
	}
	s := testkit.NewServices(t, search, `{"records":[`+record+`],"truncated":true,"bufferedSince":"2026-12-01T12:00:00Z"}`)
	got := run(s, args("--source", "x")...)
	contains(t, "query", got, "window: 2026-12-01T00:00:00Z .. 2026-12-02T00:00:00Z\n", " log    s ERROR ab", "… truncated: 1 shown")
	if !strings.Contains(got.Err, "the buffer reaches back only to 2026-12-01T12:00:00Z") {
		t.Error(got.Err)
	}
	if want := []string{search + ` {"limit":100,"since":"2026-12-01T00:00:00Z","source":"x","subscribe":[{"conditions":[{"field":"body","op":"contains","value":"a,b"}]}],"until":"2026-12-02T00:00:00Z"}`}; !slices.Equal(s.Asked(), want) {
		t.Error("not", want)
	}
	for body, want := range map[string]commandtest.Outcome{
		`{"records":[],"bufferedSince":"2026-11-01T00:00:00Z"}`: {Out: `{"records":[],"truncated":false,"window":{"since":"2026-12-01T00:00:00Z","until":"2026-12-02T00:00:00Z"}}` + "\n"},
		`{"records":[]}`:        {Err: "hold no records at all", Out: `{"records":[]`},
		`{}`:                    {Err: "answered without a records list", Exit: 1},
		`400 {"message":"bad"}`: {Err: "The observability service refused the search. POST ", Exit: 2},
		`500 {}`:                {Err: "HTTP 500", Exit: 1},
	} {
		got := run(testkit.NewServices(t, search, body), args("-o", "json")...)
		if got.Exit != want.Exit || !strings.HasPrefix(got.Out, want.Out) || !strings.Contains(got.Err, want.Err) || want.Err == "" && got.Err != "" {
			t.Errorf("%s: %+v", body, got)
		}
	}
	if got := run(s, "query", "--filter", "x"); got.Exit != 2 {
		t.Error(got)
	}
	if got := run(s, args("--since", "x")...); got.Exit != 2 {
		t.Error(got)
	}
}

func TestBuckets(t *testing.T) {
	time.Local = time.UTC
	s := testkit.NewServices(t,
		"GET "+telemetry+"/errors", `{"groups":[{"traceId":"t1","errorSpans":[{"name":"GET /","statusMessage":"boom"}],"errorLogs":[{}]},{"errorSpans":[],"errorLogs":[{"body":"log"}]},{}],"truncated":true,"total":9}`,
		"GET "+telemetry+"/slow-spans", `{"spans":[{"durationMs":1200,"name":"x"}]}`,
		"GET "+telemetry+"/metrics", `{"metrics":[{"name":"m","type":"COUNTER","temporality":"DELTA","value":1.50,"attributes":{"a.b":"c","n":1}}]}`,
		"GET "+telemetry+"/metrics/series", `{"series":[{"name":"m","type":"HISTOGRAM","unit":"ms","attributes":{"a":"b"},"points":[{"epochNanos":1767323045000000000,"value":2,"count":4,"sum":5}]},{"points":[]}]}`,
		"GET "+telemetry+"/metrics/series", `{"series":[]}`)
	b := []string{"--source", "b"}
	contains(t, "errors", run(s, append([]string{"errors", "--limit", "3"}, b...)...), "t1", "GET /: boom", "log", "Showing 3 of 9. Raise --limit for more.")
	contains(t, "slow-spans", run(s, "slow-spans", "--repository-id", "r", "--workspace-id", "w"), "1200 ms")
	contains(t, "metrics", run(s, append([]string{"metrics"}, b...)...), "COUNTER/DELTA", "1.50", "a.b=c n=1")
	history := append([]string{"metrics", "--history", "--name", "m", "--attr", "a=b,c", "--attr", "d=e"}, b...)
	contains(t, "history", run(s, history...), "SERIES m  HISTOGRAM  unit ms", "2026-01-02 03:04:05 UTC  2      4      5")
	if got := run(s, history...); got.Err != "Nothing to show.\n" {
		t.Error(got)
	}
	if asked := s.Asked(); asked[1] != "GET "+telemetry+"/slow-spans?repositoryId=r&thresholdMs=500&workspaceId=w" ||
		asked[3] != "GET "+telemetry+"/metrics/series?attr=a%3Db%2Cc&attr=d%3De&name=m&source=b" {
		t.Errorf("%q", asked)
	}
	for line, want := range map[string]string{"errors": "Name the bucket", "errors --workspace-id w": "go together", "metrics --source b --attr a=b": "add --history",
		"metrics --source b --history": "--history needs --name", "metrics --source b --history --name m --attr a": "--attr is <key>=<value>"} {
		if got := run(s, strings.Fields(line)...); got.Exit != 2 || !strings.Contains(got.Err, want) {
			t.Errorf("%s: %+v", line, got)
		}
	}
	if len(s.Asked()) > 0 {
		t.Error("a wrong line sends nothing")
	}
}

func TestIssue(t *testing.T) {
	path, work := "GET /observability/api/error-issues/"+print, "GET /projects/api/projects/qits/work"
	issue := `{"state":"OPEN","serviceName":"s","sampleStacktrace":"one\n\ttwo\u001b[0m","hourly":[{"hour":"h","count":2}]}`
	s := testkit.NewServices(t, path, issue, work, `{"entities":[{"qualifiedId":"qits-1","title":"T"}]}`)
	contains(t, "show", run(s, "issues", "show", strings.ToUpper(print)), "ERROR ISSUE "+print, "one\n\ttwo\n", "qits-1", "fingerprint="+print)
	if asked := s.Asked(); !slices.Equal(asked, []string{path, work + "?errorIssue=" + print}) {
		t.Errorf("%q", asked)
	}
	contains(t, "json", run(s, "issues", "show", print, "-o", "json"), "\"issue\" : {", "\"tickets\" : [ {")
	contains(t, "none", run(testkit.NewServices(t, path, issue, work, `{"entities":[]}`), "issues", "show", print), "tickets: none.")
	// The issue shows also when the projects service fails.
	s = testkit.NewServices(t, path, issue, work, "500 {}")
	got := run(s, "issues", "show", print)
	contains(t, "tickets", got, "tickets: could not be read.")
	if !strings.HasPrefix(got.Err, "The tickets of project qits could not be read: ") {
		t.Error(got.Err)
	}
	contains(t, "tickets", run(s, "issues", "show", print, "-o", "json"), "\"tickets\" : null")
	if got := run(testkit.NewServices(t), "issues", "show", print); got.Exit != 1 {
		t.Error(got)
	}
	if got := run(s, "issues", "show", "x"); got.Exit != 2 {
		t.Error(got)
	}
}

func TestRules(t *testing.T) {
	list := "GET /observability/api/rules"
	s := testkit.NewServices(t, list, `{"rules":[{"state":"CRIT","ruleId":"r","value":54321000000,"warn":0.123456,"crit":"x","warmingUp":true,"error":"e","note":"n"}]}`,
		"GET /projects/api/projects", `{"entries":[{"project":{"id":"p1","slug":"qits"}}]}`)
	contains(t, "rules", run(s, "rules", "list", "--project", "qits", "--state", "crit"), "54320000000", "0.1235", "x", "warming up; error: e; note: n")
	if asked := s.Asked(); asked[1] != list+"?project=p1&state=CRIT" {
		t.Errorf("%q", asked)
	}
	if got := run(s, "rules", "list", "--project", "nope"); got.Exit != 2 {
		t.Error(got)
	}
}

func TestMemory(t *testing.T) {
	daily, limits := "GET /observability/api/memory", "GET /maintenance/api/memory-limits"
	s := testkit.NewServices(t,
		daily, `{"from":"a","until":"b","services":[{"service":"s","limitBytes":2097152,"workingSetPeakBytes":1048576,"versions":[{"version":"v1"}],"daily":[{"day":"d1"}]}]}`,
		limits, `{"window":{"from":"a"},"decisions":[{"application":"x","current":"256m","headroomBytes":-5,"reason":"KEEP","explanation":"fine","problem":"p"},{"application":"y"}],`+
			`"budget":{"percent":40,"declaredBytes":5},"unclaimed":[{"service":"z"}]}`)
	contains(t, "memory", run(s, "memory", "--service", "s"), "2.0 MiB  1.0 MiB    50%", "v1", "none   unknown", "d1")
	contains(t, "limits", run(s, "memory", "--limits", "--repository", "r"), "-5 B", "fine; p", "40% of the node's", "deployment file: z")
	if got := run(s, "memory", "--limits", "--service", "x", "-o", "json"); !strings.Contains(got.Out, `"x"`) || strings.Contains(got.Out, `"y"`) {
		t.Error(got)
	}
	if asked := s.Asked(); asked[0] != daily+"?days=10&service=s" || asked[1] != limits+"?repository=r" {
		t.Errorf("%q", asked)
	}
	for line, want := range map[string]string{"--repository r": "--repository narrows --limits", "--limits --days 3": "--days does not apply", "--days 36": "--days is at most 35"} {
		if got := run(s, append([]string{"memory"}, strings.Fields(line)...)...); got.Exit != 2 || !strings.HasPrefix(got.Err, want) {
			t.Errorf("%s: %+v", line, got)
		}
	}
	for _, line := range []string{"memory", "memory --limits"} {
		if got := run(testkit.NewServices(t), strings.Fields(line)...); got.Exit != 1 {
			t.Error(got)
		}
	}
}

func TestRecordLine(t *testing.T) {
	time.Local = time.UTC
	for raw, want := range map[string]string{
		`{"kind":"metric","receivedAtMillis":1767323045006,"record":{"serviceName":"s","value":5.0,"unit":"ms","name":"m"}}`: "03:04:05.006 metric s 5 ms  m",
		`{"kind":"metric","record":{"value":0.25,"unit":"1","name":"m"}}`:                                                    "--:--:--.--- metric - 0.25  m",
		`{"kind":"log","record":{"severityText":"odd","body":"two\nlines"}}`:                                                 "--:--:--.--- log    - odd   two lines",
		`{"record":{}}`: "--:--:--.--- -      - -",
	} {
		v, err := answer.Parse([]byte(raw))
		if got := recordLine(v); err != nil || got != want {
			t.Errorf("%q", got)
		}
	}
}
