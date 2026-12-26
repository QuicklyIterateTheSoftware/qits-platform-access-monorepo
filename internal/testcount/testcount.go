// Package testcount says how many tests a release step ran, as qits-release
// counts them from its log while it runs (qits-5228). The web app says it in
// the same words.
package testcount

import (
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

// Text is `1812 / ~4019, 2 failed` of a live step, and "" when nothing was
// counted. A step that ended says what it counted, without the guess: `4021
// tests, 2 failed`. So does a live one without a guess, or past it.
func Text(tests *answer.Value, live bool) string {
	if tests.At("run").Null() {
		return ""
	}
	run, expected := tests.Int("run"), tests.Int("expected")
	text := fmt.Sprintf("%d tests", run)
	switch {
	case live && expected > 0 && expected >= run:
		text = fmt.Sprintf("%d / ~%d", run, expected)
	case run == 1:
		text = "1 test"
	}
	if failed := tests.Int("failed"); failed > 0 {
		text += fmt.Sprintf(", %d failed", failed)
	}
	return text
}

// Failed are the names of the failed tests, and how many more failed: the
// service names the first 20.
func Failed(tests *answer.Value) (names []string, more int64) {
	names = tests.Texts("failedTests")
	return names, max(0, tests.Int("failed")-int64(len(names)))
}

// Live says whether a step has not ended.
func Live(step *answer.Value) bool {
	if group := step.Text("queue.group"); group != "" {
		return !strings.EqualFold(group, "FINISHED")
	}
	return step.Text("finishedAt") == ""
}

// Column is where the table of a generated command shows the count: a service
// can name only plain fields as columns, and the count is put together.
type Column struct {
	Path  string // of the count in a row
	After string // the column before it
	Note  string // in the help
	step  bool   // the row is a step, else a request with the step it runs now
}

var columns = map[string]Column{
	"listProjectReleaseSteps": {"tests", "state",
		"TESTS is how many tests a step ran. While it runs: `1812 / ~4019, 2 failed`, where ~4019 is a guess from an earlier run, renewed about every 10 seconds. The column is missing when no step has a count. `step` names the failed tests.", true},
	"listProjectReleaseRequests": {"placement.tests", "now",
		"TESTS is how many tests the step in NOW ran so far, such as `1812 / ~4019, 2 failed`. The column is missing when no running step has a count.", false},
}

// ColumnOf is the column that an operation's table gets, if any.
func ColumnOf(operation string) (Column, bool) {
	column, ok := columns[operation]
	return column, ok
}

// Heading is the column's.
const Heading = "TESTS"

// Cell is the count of a row, "" for none.
func (c Column) Cell(row *answer.Value) string {
	return Text(row.At(c.Path), !c.step || Live(row))
}
