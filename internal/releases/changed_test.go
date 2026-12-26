package releases

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// linesOf is an answer about the changed lines: changed and measured files.
func linesOf(state string, changed, measured int, files, left string) string {
	return fmt.Sprintf(`{"report":%s,"state":%q,"base":"0123456789","baseTag":null,"changedFiles":%d,"measuredFiles":%d,"files":[%s],"leftOut":[%s]}`,
		made(105, true, numbers, "null"), state, changed, measured, files, left)
}

func contractsWith(state, more string) string {
	return fmt.Sprintf(`{"state":%q,"mergedSha":"def","base":"0123","baseTag":"1.2.3",%s}`, state, more)
}

const (
	clock     = `{"path":"clock.go","lines":40,"covered":31,"uncovered":[[6,8],[21,21]]}`
	gen       = `{"path":"api/x.gen.go","lines":9,"covered":1,"uncovered":[[1,2]]}`
	noChanges = `"pacts":[],"providerStates":{"added":[],"removed":[],"addedTotal":0,"removedTotal":0},"leftOut":[],"leftOutTotal":0`
	aLot      = `"pacts":[{"change":"ADDED","consumer":"ci","provider":"b\u001b[2Jell","path":"pacts/b.json","interactionsBefore":0,"interactionsAfter":2,"providerStates":{"added":["a bell"],"removed":[],"addedTotal":3,"removedTotal":0}},
		{"change":"CHANGED","consumer":"ci","provider":"cat","path":"pacts/c.json","interactionsBefore":3,"interactionsAfter":3,"interactionsAdded":1,"interactionsRemoved":1,"interactionsChanged":1,"providerStates":{}},
		{"change":"REMOVED","consumer":"ci","provider":"dog","path":"pacts/d.json","interactionsBefore":1,"interactionsAfter":0,"providerStates":{"removed":["a dog"],"removedTotal":1}}],
		"providerStates":{"added":[],"removed":["a\u001b]0;x\u0007 day\nor two‮"],"addedTotal":0,"removedTotal":1}`
)

func TestChangedLines(t *testing.T) {
	const left = `{"path":"big.go","reason":"PATCH_TOO_LARGE"}`
	for answer, wants := range map[string][]string{
		linesOf("UNCOVERED", 2, 1, clock, ""): {"4 changed lines in 1 file ran in no test.\n1 of 2 changed files was measured. Nothing is known of the other one: coverage names no test,", "Compared with main at 0123456.\n\nclock.go  4 lines: 6-8, 21\n",
			"commit abc\nOUTDATED: the request has another commit now.\nThe line numbers are those of this commit", "!Generated", "!At least"},
		linesOf("INCOMPLETE", 5, 3, clock+","+gen, left+`,{"path":"sub/a","reason":"NEW_ONE"}`): {"At least 4 changed lines in 1 file", "3 of 5 changed files were measured. Nothing is known of the other 2:",
			"\nGenerated files: 2 lines, not counted above.", "api/x.gen.go  2 lines\n", "Not compared: 2 files with lines no test ran\n  big.go: its diff is too large\n  sub/a: NEW_ONE\n"},
		linesOf("INCOMPLETE", 2, 2, clock, strings.Replace(left, "big.go", "db.sql.go", 1)): {"4 changed lines", "!At least"}, // a generated file is not counted anyway
		linesOf("UNCOVERED", 1, 1, gen, ""):                                                 {"A test ran every changed line that was measured outside generated files.", "1 of 1 changed file was measured.\n"},
		linesOf("INCOMPLETE", 2, 2, "", left):                                               {"A test ran every changed line that was measured in the files that could be compared."},
		linesOf("INCOMPLETE", 2, 1, "", left):                                               {"No measured file could be compared, so nothing is known"},
		linesOf("NOTHING_UNCOVERED", 2, 2, "", ""):                                          {"A test ran every changed line that was measured.\n", "!The line numbers"},
		linesOf("NOTHING_UNCOVERED", 2, 0, "", ""):                                          {"None of the 2 changed files was measured, so nothing is known of their lines.\nCoverage names no test", "!A test ran"},
		linesOf("NOTHING_UNCOVERED", 0, 0, "", ""):                                          {"No file changed.\nCompared"},
		`{"report":null,"state":"NO_REPORT"}`:                                               {"Nothing is known of the changed lines before a build stores a test report.\n", "!commit"},
		linesOf("PRUNED", 0, 0, "", ""):                                                     {"is not known any more"},
		linesOf("NO_COVERAGE", 0, 0, "", ""):                                                {"the build measured no line."},
		linesOf("COMMIT_GONE", 0, 0, "", ""):                                                {"cannot be told"},
	} {
		w := world(t, linesAt+inQits, answer)
		if asked := w.Want("", ofReport+" --coverage", 0, append(wants, "Changed lines of ci-rr-2 that no test ran\n")...); len(asked) != 1 {
			t.Error(asked)
		}
	}
	w := world(t, linesAt+inQits, linesOf("UNCOVERED", 2, 1, clock, ""))
	w.Want("", ofReport+" --coverage -o json", 0, `"state" : "UNCOVERED"`)
	world(t, linesAt+inQits, "503 {}").Want("", ofReport+" --coverage", 1, "HTTP 503")
}

func TestChangedContracts(t *testing.T) {
	for answer, wants := range map[string][]string{
		contractsWith("CHANGED", aLot+`,"leftOut":[],"leftOutTotal":0`): {"commit def\n1 pact removed, 1 changed, 1 new; 1 provider state removed.\nCompared with 1.2.3.\n", "  removed (1)\n    a day or two\n",
			"\nREMOVED  ci with dog: 1 interaction before, none now\n  pacts/d.json\n  provider states no longer asked for (1)\n    a dog\nCHANGED  ci with cat: 3 interactions before, 3 now: 1 removed, 1 changed, 1 new\n  pacts/c.json\nNEW  ci with bell: 2 interactions, none before\n  pacts/b.json\n  provider states now asked for (3)\n    a bell\n    and 2 more, not named here\n",
			"!\x1b", "!\a", "!‮", "!Not compared"},
		contractsWith("INCOMPLETE", aLot+`,"leftOut":[{"path":null,"reason":"CHANGES_CUT"},{"path":"pacts/e\u001b[2J.json","reason":"NOT_JSON"}],"leftOutTotal":4`): {"At least 1 pact removed", "Not compared, or not in full: 4\n  the list of changed files is too long, so pacts may be missing here\n  pacts/e.json: it is not valid JSON\n  and 2 more, not named here\n"},
		contractsWith("INCOMPLETE", noChanges):                                     {"No change was found in what could be compared, but not everything could be."},
		contractsWith("NOTHING_CHANGED", noChanges):                                {"No pact and no provider state changed.\nCompared with 1.2.3.\n", "!Pacts of", "!Provider states of"},
		contractsWith("NO_CONTRACTS", noChanges):                                   {"commits no contracts"},
		contractsWith("COMMIT_GONE", noChanges):                                    {"cannot be compared"},
		`{"state":"NOT_FOLDED","mergedSha":null,"base":null,` + noChanges + `}`:    {"before the request is folded.\n", "!commit", "!Compared"},
		`{"state":"NOTHING_CHANGED","base":"` + emptyTree + `",` + noChanges + `}`: {"No release came before this request"},
	} {
		w := world(t, contractsAt+inQits, answer)
		if asked := w.Want("", ofReport+" --contracts", 0, append(wants, "Contracts that ci-rr-2 changes\n")...); len(asked) != 1 {
			t.Error(asked)
		}
	}
	world(t, contractsAt+inQits, contractsWith("CHANGED", aLot)).Want("", ofReport+" --contracts -o json", 0, `"state" : "CHANGED"`)
	world(t).Want("", ofReport+" --contracts", 1, "HTTP 501")
}

// The report ends with a line on each, and is whole without them.
func TestReportLines(t *testing.T) {
	report := whole(made(105, false, numbers, "null"), "null")
	tests := testsAt + "?status=failed&project=qits"
	red := listed(made(105, false, numbers, "null"), tick)
	both := world(t, reportAt+inQits, report, tests, red, linesAt+inQits, linesOf("UNCOVERED", 2, 1, clock, ""), contractsAt+inQits, contractsWith("CHANGED", aLot))
	both.Want("", ofReport, 0, "--test <position>\n\nChanged lines: 4 changed lines in 1 file ran in no test. More: --coverage\nContracts: 1 pact removed, 1 changed, 1 new; 1 provider state removed. More: --contracts\n")

	const page = "404 404 page not found"
	world(t, reportAt+inQits, report, tests, red, linesAt+inQits, page, contractsAt+inQits, contractsWith("NOTHING_CHANGED", noChanges)).Want("", ofReport, 0,
		"TestTick", "\nContracts: No pact and no provider state changed.\n", "The changed lines no test ran could not be read: ", "HTTP 404", "!Changed lines:", "!More: --contracts")
	world(t, reportAt+inQits, report, tests, red, linesAt+inQits, linesOf("NOTHING_UNCOVERED", 1, 1, "", ""), contractsAt+inQits, "503 {}").Want("", ofReport, 0,
		"Changed lines: A test ran every changed line that was measured.\n", "The contract changes of this request could not be read: ", "HTTP 503")

	// Nothing was measured, and no report at all: the lines are not asked for.
	unmeasured := strings.Replace(report, `"lines":40`, `"lines":null`, 1)
	for said, want := range map[string]string{unmeasured: "Changed lines: " + nothingMeasured, whole("null", "null"): "ci-rr-2 has no test report.\nContracts: No pact"} {
		for _, call := range world(t, reportAt+inQits, said, tests, red, contractsAt+inQits, contractsWith("NOTHING_CHANGED", noChanges)).Want("", ofReport, 0, want) {
			if strings.Contains(call, "changed-coverage") {
				t.Error(call)
			}
		}
	}

	defer func(was time.Duration) { glance = was }(glance)
	glance = time.Nanosecond
	both.Want("", ofReport, 0, "TestTick", "The changed lines no test ran could not be read: this takes longer than 1ns. --coverage waits for it.", "--contracts waits for it.")
}

// The build is red although no test failed.
func TestReportRedWithoutAFailedTest(t *testing.T) {
	green := strings.Replace(numbers, `"failed":2`, `"failed":0`, 1)
	const failed = `{"request":{"buildVerdict":{"state":"RED","stepRunId":104,"detail":"build/lint \u001b[31mfailed"}}}`
	at := func(report, request string) (string, []string) {
		w := world(t, reportAt+inQits, whole(report, "null"), requestAt+inQits, request)
		out, errs, _ := w.Run("", ofReport)
		return out + errs, w.Asked()
	}
	out, _ := at(made(105, false, green, "null"), failed)
	if want := "The build failed outside its tests: every test in this report passed or was skipped.\nbuild/lint failed\nIts log: qits release-request --project qits step 104 --logs\n"; !strings.Contains(out, want) || strings.Contains(out, "No test failed.") {
		t.Error(out)
	}
	out, _ = at(strings.Replace(made(105, false, green, "null"), `"warnings":0`, `"warnings":1`, 1), failed)
	if !strings.Contains(out, "or in one that could not be read.\nbuild/lint failed\n") {
		t.Error(out)
	}
	out, _ = at(made(105, false, green, "null"), strings.Replace(failed, "104", "null", 1))
	if !strings.Contains(out, "build/lint failed\n") || strings.Contains(out, "Its log") {
		t.Error(out)
	}
	for _, state := range []string{"GREEN", "RUNNING"} {
		if out, _ = at(made(105, false, green, "null"), strings.Replace(failed, "RED", state, 1)); !strings.Contains(out, "No test failed.\n") || strings.Contains(out, "build failed") {
			t.Error(out)
		}
	}
	if out, _ = at(made(105, false, green, "null"), "503 {}"); !strings.Contains(out, "No test failed.\n") || !strings.Contains(out, "Whether the build failed all the same could not be read: ") {
		t.Error(out)
	}
	// The verdict is of another commit than an outdated report.
	out, asked := at(made(105, true, green, "null"), failed)
	if !strings.Contains(out, "No test failed.\n") || strings.Contains(strings.Join(asked, "\n")+"\n", "ci-rr-2?project=qits\n") {
		t.Error(out, asked)
	}
}
