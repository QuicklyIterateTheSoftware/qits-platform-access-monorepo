package releases

import (
	"fmt"
	"strings"
	"testing"
)

const (
	reportAt    = "GET /release/api/repositories/-/release-requests/ci-rr-2/test-report"
	testsAt     = reportAt + "/tests"
	linesAt     = reportAt + "/changed-coverage"
	requestAt   = "GET /release/api/repositories/-/release-requests/ci-rr-2"
	contractsAt = requestAt + "/changes/contracts"
	inQits      = "?project=qits"
	ofReport    = "release-request report --project qits --request ci-rr-2"

	numbers  = `{"tests":4,"failed":2,"skipped":1,"durationMs":1320,"lines":40,"covered":31}`
	released = `{"request":"ci-rr-1","version":"1.2.3","sha":"r","at":"2026-12-01T00:00:00Z","numbers":{"tests":3,"failed":0,"skipped":1,"durationMs":1900,"lines":38,"covered":30}}`

	tick  = `{"position":1,"suite":"pkg/clock","name":"TestTick","file":"","status":"failed","durationMs":1250,"message":"want 1\u001b[2J","hasStack":false,"hasOutput":true}`
	shows = `{"position":3,"suite":"clock.spec.ts","name":"shows TestTick <b>","file":"clock.spec.ts","status":"error","durationMs":50,"message":"Error: expected 12:00","hasStack":true,"hasOutput":true}`
	zone  = `{"position":2,"suite":"pkg/clock","name":"TestZone","file":"","status":"skipped","durationMs":0,"message":"no zone data","hasStack":false,"hasOutput":false}`
)

// made is a report. more follows its fields.
func made(run int, outdated bool, numbers, prunedAt string) string {
	return fmt.Sprintf(`{"sha":"abc","outdated":%t,"storedAt":"2026-12-22T10:00:00Z","stepRunId":%d,"prunedAt":%s,"warnings":0,"numbers":%s}`, outdated, run, prunedAt, numbers)
}

func whole(report, released string) string {
	return `{"request":"ci-rr-2","sha":"def","report":` + report + `,"released":` + released + `,"green":null}`
}

func listed(report string, tests ...string) string {
	return `{"report":` + report + `,"tests":[` + strings.Join(tests, ",") + `]}`
}

func TestReport(t *testing.T) {
	red := made(105, false, numbers, "null")
	w := world(t, reportAt+inQits, whole(red, released), testsAt+"?status=failed&project=qits", listed(red, tick, shows, zone))
	asked := w.Want("", ofReport, 0, "Test report of ci-rr-2\ncommit abc\nstored 2026-12-22 10:00:00 UTC by step 105\n",
		"NUMBER     REPORT  RELEASED  CHANGE\ntests      4       3         +1\nfailed     2       0         +2\nskipped    1       1         0\ntest time  1.32s   1.9s      -580ms\ncoverage   77.5%   78.9%     -1.4 points\nRELEASED is 1.2.3 (ci-rr-1)",
		"Failed tests:\nPOSITION  SUITE", "1         pkg/clock      TestTick            want 1", "3         clock.spec.ts  shows TestTick <b>  Error: expected 12:00\n", "--request ci-rr-2 --test <position>", "!OUTDATED", "!TestZone", "!\x1b")
	if len(asked) != 4 { // with the two lines, which this service does not have
		t.Error(asked)
	}
	// The JSON is the service's answer, by one call.
	if asked = w.Want("", ofReport+" -o json", 0, `"request" : "ci-rr-2"`, `"green" : null`, "!TestTick"); len(asked) != 1 {
		t.Error(asked)
	}

	// Green, of another commit, and the release itself.
	green := strings.NewReplacer(`"failed":2`, `"failed":0`, `"lines":40`, `"lines":null`).Replace(numbers)
	world(t, reportAt+inQits, whole(made(105, true, green, "null"), strings.Replace(released, "ci-rr-1", "ci-rr-2", 1))).Want("", ofReport, 0,
		"commit abc\nOUTDATED: the request has another commit now, def.\n", "NUMBER     REPORT\n", "coverage   -\n", "itself the newest released version with a report: 1.2.3.", "No test failed.\n")
	world(t, reportAt+inQits, whole(strings.Replace(made(105, false, green, "null"), `"warnings":0`, `"warnings":2`, 1), "null")).Want("", ofReport, 0,
		"No released version has a report", "could not be read: 2. Tests may be missing.")

	// A newer report came in between: all is of that one.
	newer := strings.Replace(made(106, true, strings.Replace(numbers, `"tests":4`, `"tests":9`, 1), "null"), "abc", "fed", 1)
	world(t, reportAt+inQits, whole(red, released), testsAt+"?status=failed&project=qits", listed(newer, tick)).Want("", ofReport, 0, "commit fed\nOUTDATED", "by step 106", "+6")

	// The only open request of a repository.
	const open = "GET /release/api/repositories/ci/release-requests/open/test-report"
	world(t, open+inQits, whole("null", "null")).Want("", "release-request report --project qits --repository ci", 0, "ci-rr-2 has no test report.\n")

	for line, want := range map[string]string{
		"release-request report --project qits": "Name the request", ofReport + " --test 1 --tests": "--test prints one test", ofReport + " --test 1 --text x": "--test prints one test",
		ofReport + " --coverage --contracts": "give one of them", ofReport + " --coverage --test 1": "give one of them", ofReport + " --contracts --status failed": "give one of them",
		ofReport + " --test=": "--test", ofReport + " --status error": "error",
	} {
		w.Want("", line, 2, want)
	}
	// A service without the operation, and one that does not know the request.
	world(t, reportAt+inQits, "404 404 page not found").Want("", ofReport, 1, "test-report?project=qits answered HTTP 404")
	world(t, reportAt+inQits, `404 {"message":"No release request ci-rr-2.","code":"NO_SUCH_RELEASE_REQUEST"}`).Want("", ofReport, 1, "No release request ci-rr-2.")
}

func TestReportWithoutTests(t *testing.T) {
	none := world(t, reportAt+inQits, whole("null", "null"), testsAt+inQits, listed("null"), testsAt+"?text=Tick&project=qits", listed("null"))
	gone := made(105, false, numbers, `"2026-12-24T10:00:00Z"`)
	pruned := world(t, reportAt+inQits, whole(gone, released), testsAt+inQits, listed(gone), testsAt+"?text=Tick&project=qits", listed(gone))
	const were = "The tests of this report were pruned on 2026-12-24 10:00:00 UTC; only its numbers are kept.\n"
	for line, exit := range map[string]int{"": 0, " --tests": 0, " --test 3": 1, " --test Tick": 1} {
		none.Want("", ofReport+line, exit, "ci-rr-2 has no test report.\n")
		calls := 1
		if line == "" {
			calls = 2 // with the contracts
		}
		if asked := pruned.Want("", ofReport+line, exit, were); len(asked) != calls {
			t.Error(asked)
		}
	}
	pruned.Want("", ofReport, 0, "failed     2 ")
}

func TestReportTests(t *testing.T) {
	red := made(105, true, numbers, "null")
	w := world(t, testsAt+inQits, listed(red, tick, shows, zone), testsAt+"?status=skipped&text=a%20b&project=qits", listed(red, zone), testsAt+"?text=none&project=qits", listed(red))
	w.Want("", ofReport+" --tests", 0, "commit abc\nOUTDATED: the request has another commit now.\n", "POSITION  SUITE", "failed", "1.25s", "error", "TestZone", "0ms", "no zone data")
	w.Want("", ofReport+" --tests -o json", 0, `"position" : 2`, `want 1\u001B[2J`)
	w.Want("", ofReport+" --text none", 0, "Nothing to show.")
	w.Want("", ofReport+" --status skipped --text none", 1, "HTTP 501")
}

func TestReportOneTest(t *testing.T) {
	red := made(105, true, numbers, "null")
	// What stands in a test's output is untrusted.
	const long = `{"position":3,"suite":"clock.spec.ts","name":"shows TestTick <b>","file":"clock.spec.ts","status":"error","durationMs":50,"message":"expected 12:00\nreceived 11:59\n","stack":"","output":"one\u001b]52;c;ZXZpbA==\u0007\r\n\u001b[2Jtwo‮\n\nend"}`
	one, three := testsAt+"/1?stepRunId=105&project=qits", testsAt+"/3?stepRunId=105&project=qits"
	w := world(t, reportAt+inQits, whole(red, released), three, long, one, strings.Replace(long, `"position":3`, `"position":1`, 1),
		testsAt+"/9?stepRunId=105&project=qits", `404 {"message":"x","code":"NO_SUCH_TEST"}`,
		testsAt+"/8?stepRunId=105&project=qits", `410 {"message":"x","code":"TEST_REPORT_PRUNED"}`,
		testsAt+"?text=TestTick&project=qits", listed(red, tick, shows), testsAt+"?text=testtick&project=qits", listed(red, tick, shows),
		testsAt+"?text=spec.ts&project=qits", listed(red, shows), testsAt+"?text=nothing&project=qits", listed(red))
	w.Want("", ofReport+" --test 3", 0, "Test 3 of the report of commit abc\nOUTDATED: the request has another commit now.\nsuite     clock.spec.ts\nname      shows TestTick <b>\nstatus    error\nduration  50ms\nfile      clock.spec.ts\n",
		"\n--- message ---\nexpected 12:00\nreceived 11:59\n\n--- output ---\none\ntwo\n\nend\n", "!--- stack", "!\x1b", "!‮", "!\a")
	w.Want("", ofReport+" --test 3 -o json", 0, `"position" : 3`, `one\u001B]52`)
	w.Want("", ofReport+" --test spec.ts", 0, "Test 3 of")
	w.Want("", ofReport+" --test TestTick", 0, "Test 1 of") // the exact name goes before a part of one
	for _, json := range []string{"", " -o json"} {
		w.Want("", ofReport+" --test testtick"+json, 1, "'testtick' fits 2 tests. Name one by its position:\n  1  failed  pkg/clock  TestTick\n  3  error  clock.spec.ts  shows")
	}
	w.Want("", ofReport+" --test nothing", 1, "No test of the report has 'nothing' in its suite or name.")
	w.Want("", ofReport+" --test 9", 1, "no test at position 9")
	w.Want("", ofReport+" --test 8", 1, "were pruned")

	many := make([]string, mostNamed+3)
	for i := range many {
		many[i] = tick
	}
	world(t, testsAt+"?text=TestTick&project=qits", listed(red, many...)).Want("", ofReport+" --test TestTick", 1, "fits 23 tests", "and 3 more")
}

// The report is replaced between the two reads: read again, once.
func TestReportReplaced(t *testing.T) {
	const replaced = `409 {"message":"Another report took its place.","code":"TEST_REPORT_REPLACED"}`
	old, newer := made(105, false, numbers, "null"), made(106, false, numbers, "null")
	const find = testsAt + "?text=TestTick&project=qits"
	three := strings.Replace(tick, `"position":1`, `"position":7`, 1)
	w := world(t, find, listed(old, tick), find, listed(newer, three), testsAt+"/1?stepRunId=105&project=qits", replaced, testsAt+"/7?stepRunId=106&project=qits", three)
	if asked := w.Want("", ofReport+" --test TestTick", 0, "Test 7 of"); len(asked) != 4 {
		t.Error(asked)
	}
	w = world(t, find, listed(old, tick), testsAt+"/1?stepRunId=105&project=qits", replaced)
	if asked := w.Want("", ofReport+" --test TestTick", 1, "Another report took its place."); len(asked) != 4 {
		t.Error(asked)
	}
	// Another conflict is none of a newer report.
	w = world(t, find, listed(old, tick), testsAt+"/1?stepRunId=105&project=qits", `409 {"message":"The name names several."}`)
	if asked := w.Want("", ofReport+" --test TestTick", 1, "names several"); len(asked) != 2 {
		t.Error(asked)
	}
}
