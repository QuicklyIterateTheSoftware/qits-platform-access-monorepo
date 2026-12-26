package releases

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

// mostNamed is how many tests the refusal of an ambiguous text lists.
const mostNamed = 20

func report(ctx context.Context, call *handwritten.Call) error {
	test, status, text := call.Text("test"), call.Text("status"), call.Text("text")
	list := call.On("tests") || status != "" || text != ""
	if test != "" && list {
		return failure.Usagef("--test prints one test; it cannot go with --tests, --status or --text, which list them.")
	}
	switch lines, contracts := call.On("coverage"), call.On("contracts"); {
	case lines && contracts, (lines || contracts) && (list || test != ""):
		return failure.Usagef("--coverage and --contracts print one thing each; give one of them, without the options for tests.")
	case lines:
		return inFull(ctx, call, coverageBelow, showLines)
	case contracts:
		return inFull(ctx, call, contractsBelow, showContracts)
	}
	path, name, err := requested(call, "/test-report")
	if err != nil {
		return err
	}
	if test != "" {
		return oneTest(ctx, call, name, test)
	}
	if list {
		return listTests(ctx, call, name, status, text)
	}
	said, err := get(ctx, call, path)
	if err != nil {
		return err
	}
	if call.Line.JSON {
		return call.Print(said, nil)
	}
	short, cancel := context.WithTimeout(ctx, glance)
	defer cancel()
	made, more := said.At("report"), extra{}
	var reads sync.WaitGroup
	reads.Go(func() { more.contracts.read(short, call, contractsBelow, "--contracts", contractsText) })
	switch {
	case made.Null() || !made.At("prunedAt").Null(): // the report says it
	case made.Int("numbers.lines") <= 0:
		more.lines.text = nothingMeasured
	default:
		reads.Go(func() { more.lines.read(short, call, coverageBelow, "--coverage", linesText) })
	}
	if made.At("prunedAt").Null() && made.Int("numbers.failed") > 0 {
		var tests *answer.Value
		if tests, err = readTests(ctx, call, "failed", ""); err == nil {
			// A newer report may have come in between: show the one of the tests.
			said.Set("report", tests.At("report"))
			for _, t := range tests.Items("tests") {
				if state := t.Text("status"); state == "failed" || state == "error" {
					more.failed = append(more.failed, t)
				}
			}
		}
	} else if !made.Null() && !made.True("outdated") && made.Int("numbers.failed") == 0 {
		more.readBuild(ctx, call)
	}
	reads.Wait()
	if err != nil {
		return err
	}
	showReport(call, cmp.Or(clean(said.Text("request")), name), said, &more)
	return nil
}

// extra is what the report shows besides its own answer.
type extra struct {
	failed           []*answer.Value // tests
	lines, contracts line
	red              *answer.Value // the verdict of a build that failed though no test did
	unknown          string        // why there is no verdict
}

// readBuild asks how the build ended: it may fail without a failed test.
func (e *extra) readBuild(ctx context.Context, call *handwritten.Call) {
	path, _, err := requested(call, "")
	var said *answer.Value
	if err == nil {
		said, err = get(ctx, call, path)
	}
	if err != nil {
		e.unknown = clean(err.Error())
	} else if verdict := said.At("request.buildVerdict"); verdict.Text("state") == "RED" {
		e.red = verdict
	}
}

func readTests(ctx context.Context, call *handwritten.Call, status, text string) (*answer.Value, error) {
	path, _, err := requested(call, "/test-report/tests", "status", status, "text", text)
	if err != nil {
		return nil, err
	}
	return get(ctx, call, path)
}

func none(name string) string { return name + " has no test report." }

// pruned says that the tests are gone, or "" while they are there.
func pruned(report *answer.Value) string {
	if report.At("prunedAt").Null() {
		return ""
	}
	return "The tests of this report were pruned on " + when(report, "prunedAt") + "; only its numbers are kept."
}

// madeFrom prints the commit of the report. now is the request's current one, "" when it is not known.
func madeFrom(call *handwritten.Call, report *answer.Value, now string) {
	fmt.Fprintf(call.Out, "commit %s\n", report.Cell("sha"))
	if report.True("outdated") {
		fmt.Fprintf(call.Out, "OUTDATED: the request has another commit now%s.\n", about("", ", ", clean(now)))
	}
}

func showReport(call *handwritten.Call, name string, said *answer.Value, more *extra) {
	made := said.At("report")
	if made.Null() {
		call.Println(none(name))
		more.contracts.print(call, "Contracts", contractsOf)
		return
	}
	call.Println("Test report of " + name)
	madeFrom(call, made, said.Text("sha"))
	fmt.Fprintf(call.Out, "stored %s by step %s\n\n", made.Cell("storedAt"), made.Cell("stepRunId"))
	showNumbers(call, said)
	if n := made.Int("warnings"); n > 0 {
		call.Printf("Report files of the build that could not be read: %d. Tests may be missing.\n", n)
	}
	call.Println()
	switch gone := pruned(made); {
	case gone != "":
		call.Println(gone)
	case made.Int("numbers.failed") == 0 && more.red == nil:
		call.Println("No test failed.")
	case made.Int("numbers.failed") == 0: // showRed says it
	default:
		call.Println("Failed tests:")
		rows := make([][]string, len(more.failed))
		for i, t := range more.failed {
			rows[i] = []string{t.Cell("position"), t.Cell("suite"), t.Cell("name"), t.Cell("message")}
		}
		call.Table([]string{"POSITION", "SUITE", "NAME", "MESSAGE"}, rows)
		call.Printf("One of them whole: qits release-request --project %s report --request %s --test <position>\n", clean(call.Text("project")), name)
	}
	if more.red != nil {
		showRed(call, more.red, made.Int("warnings") > 0)
	}
	if more.unknown != "" {
		call.Warn("Whether the build failed all the same could not be read: %s", more.unknown)
	}
	if more.lines.text+more.contracts.text != "" {
		call.Println()
	}
	more.lines.print(call, "Changed lines", "The changed lines no test ran")
	more.contracts.print(call, "Contracts", contractsOf)
}

const contractsOf = "The contract changes of this request"

// showRed names the step that made the build red although no test failed.
// Without it, a red build below a report without failures reads as a mistake.
func showRed(call *handwritten.Call, verdict *answer.Value, unread bool) {
	if unread {
		call.Println("The build failed, but no test in this report did: it failed outside its tests, or in one that could not be read.")
	} else {
		call.Println("The build failed outside its tests: every test in this report passed or was skipped.")
	}
	if detail := clean(verdict.Text("detail")); detail != "" {
		call.Println(detail)
	}
	if step := clean(verdict.Text("stepRunId")); step != "" { // none when the build could not be planned
		call.Printf("Its log: qits release-request --project %s step %s --logs\n", clean(call.Text("project")), step)
	}
}

// showNumbers compares with the newest released version, unless that is this
// request's own.
func showNumbers(call *handwritten.Call, said *answer.Value) {
	now, released := said.At("report.numbers"), said.At("released")
	headings := []string{"NUMBER", "REPORT", "RELEASED", "CHANGE"}
	percent, was := coverage(now), coverage(released.At("numbers"))
	covered := []string{"coverage", percent.String(), was.String(), "-"}
	if percent.measured && was.measured {
		covered[3] = change(fmt.Sprintf("%+.1f", percent.of-was.of), " points")
	}
	rows := [][]string{}
	for _, field := range []string{"tests", "failed", "skipped", "durationMs"} {
		a, b := now.Int(field), released.Int("numbers."+field)
		if field == "durationMs" {
			sign := "+"
			if a < b {
				sign = "-"
			}
			rows = append(rows, []string{"test time", millis(a), millis(b), change(sign+millis(max(a-b, b-a)), "")})
			continue
		}
		rows = append(rows, []string{field, fmt.Sprint(a), fmt.Sprint(b), change(fmt.Sprintf("%+d", a-b), "")})
	}
	rows = append(rows, covered)
	compared := "RELEASED is " + clean(released.Text("version")) + " (" + clean(released.Text("request")) + "), the newest released version with a report."
	switch {
	case released.Null():
		compared = "No released version has a report to compare with."
	case strings.EqualFold(released.Text("request"), said.Text("request")):
		compared = "This request is itself the newest released version with a report: " + clean(released.Text("version")) + "."
	default:
		call.Table(headings, rows)
		call.Println(compared)
		return
	}
	for i := range rows {
		rows[i] = rows[i][:2]
	}
	call.Table(headings[:2], rows)
	call.Println(compared)
}

// change is a difference with its sign; none is 0.
func change(text, unit string) string {
	if strings.Trim(text, "+-0.ms") == "" {
		return "0"
	}
	return text + unit
}

type share struct {
	measured bool
	of       float64
}

func coverage(numbers *answer.Value) share {
	lines := numbers.Int("lines")
	if lines <= 0 {
		return share{}
	}
	return share{true, 100 * float64(numbers.Int("covered")) / float64(lines)}
}

func (s share) String() string {
	if !s.measured {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", s.of)
}

// millis is a test's duration: 50ms, 1.32s, 2m05s.
func millis(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%dms", n)
	case n < 60_000:
		return strconv.FormatFloat(float64(n/10)/100, 'f', -1, 64) + "s"
	}
	return duration(n / 1000)
}

func listTests(ctx context.Context, call *handwritten.Call, name, status, text string) error {
	said, err := readTests(ctx, call, status, text)
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		made := said.At("report")
		if made.Null() {
			call.Println(none(name))
			return
		}
		madeFrom(call, made, "")
		if gone := pruned(made); gone != "" {
			call.Println(gone)
			return
		}
		var rows [][]string
		for _, t := range said.Items("tests") {
			rows = append(rows, []string{t.Cell("position"), t.Cell("suite"), t.Cell("name"), t.Cell("status"), millis(t.Int("durationMs")), t.Cell("message"), t.Cell("file")})
		}
		call.Table([]string{"POSITION", "SUITE", "NAME", "STATUS", "DURATION", "MESSAGE", "FILE"}, rows)
	})
}

// oneTest finds the test, then reads it. A newer report counts its tests anew,
// so one that comes in between makes it look again, once.
func oneTest(ctx context.Context, call *handwritten.Call, name, wanted string) error {
	for again := true; ; again = false {
		made, position, err := findTest(ctx, call, name, wanted)
		if err != nil {
			return err
		}
		path, _, err := requested(call, answer.Path("/test-report/tests/{}", position), "stepRunId", made.Text("stepRunId"))
		if err != nil {
			return err
		}
		test, err := get(ctx, call, path)
		var refused *failure.Error
		if errors.As(err, &refused) {
			switch {
			case refused.Status == http.StatusConflict && refused.Code == "TEST_REPORT_REPLACED" && again:
				continue
			case refused.Code == "NO_SUCH_TEST":
				return failure.Failedf("The report has no test at position %s; --tests lists them.", position)
			case refused.Code == "TEST_REPORT_PRUNED":
				return failure.Failedf("The tests of this report were pruned; only its numbers are kept.")
			}
		}
		if err != nil {
			return err
		}
		return call.Print(test, func() { showTest(call, made, test) })
	}
}

// findTest is the report and the position of its one test that is meant: by
// its position, else by its exact name, else by a part of its suite or name.
func findTest(ctx context.Context, call *handwritten.Call, name, wanted string) (made *answer.Value, position string, err error) {
	number, notNumber := strconv.ParseUint(wanted, 10, 31)
	var said *answer.Value
	if notNumber == nil {
		path, _, wrong := requested(call, "/test-report")
		if wrong != nil {
			return nil, "", wrong
		}
		said, err = get(ctx, call, path)
	} else {
		said, err = readTests(ctx, call, "", wanted)
	}
	if err != nil {
		return nil, "", err
	}
	made = said.At("report")
	if made.Null() {
		return nil, "", failure.Failedf("%s", none(name))
	}
	if gone := pruned(made); gone != "" {
		return nil, "", failure.Failedf("%s", gone)
	}
	if notNumber == nil {
		return made, fmt.Sprint(number), nil
	}
	found := said.Items("tests")
	var exact []*answer.Value
	for _, t := range found {
		if t.Text("name") == wanted {
			exact = append(exact, t)
		}
	}
	if len(exact) > 0 {
		found = exact
	}
	switch len(found) {
	case 0:
		return nil, "", failure.Failedf("No test of the report has '%s' in its suite or name.", wanted)
	case 1:
		return made, found[0].Text("position"), nil
	}
	several := []string{fmt.Sprintf("'%s' fits %d tests. Name one by its position:", wanted, len(found))}
	for _, t := range found[:min(len(found), mostNamed)] {
		several = append(several, fmt.Sprintf("  %s  %s  %s  %s", t.Cell("position"), t.Cell("status"), t.Cell("suite"), t.Cell("name")))
	}
	if more := len(found) - mostNamed; more > 0 {
		several = append(several, fmt.Sprintf("  and %d more: --text lists them all.", more))
	}
	return nil, "", failure.Failedf("%s", strings.Join(several, "\n"))
}

func showTest(call *handwritten.Call, made, test *answer.Value) {
	fmt.Fprintf(call.Out, "Test %s of the report of ", test.Cell("position"))
	madeFrom(call, made, "")
	rest.Given(call, "suite", test.Text("suite"), "name", test.Text("name"), "status", test.Text("status"),
		"duration", millis(test.Int("durationMs")), "file", test.Text("file"))
	for _, part := range []string{"message", "stack", "output"} {
		if text := strings.TrimRight(test.Text(part), "\r\n"); text != "" {
			call.Printf("\n--- %s ---\n", part)
			for _, line := range lines(text) {
				call.Println(clean(line))
			}
		}
	}
}
