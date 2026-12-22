package rest

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Print writes the answer: as JSON when the line asks for it, else with show.
func (a Answer) Print(call *handwritten.Call, show func(value any)) error {
	if !call.Line.JSON {
		show(a.Value)
		return nil
	}
	text, err := cli.Pretty(a.Raw)
	if err != nil {
		return failure.Failedf("The answer cannot be printed as JSON: %v", err)
	}
	fmt.Fprintln(call.Out, text)
	return nil
}

// Say writes a line for a person. The arguments are put on one line, with
// nothing in them that a terminal obeys.
func Say(call *handwritten.Call, format string, args ...any) {
	for i, arg := range args {
		if text, ok := arg.(string); ok {
			args[i] = safetext.Line(text)
		}
	}
	fmt.Fprintf(call.Out, format+"\n", args...)
}

// Row is a line of a table by column. A column's name is its heading in small
// letters.
type Row = map[string]any

// Table writes the rows in these columns. A column with a ? in front is left
// out when no row has it.
func Table(call *handwritten.Call, rows []Row, columns ...string) {
	var shown []string
	list := make([]any, len(rows))
	for i, row := range rows {
		list[i] = row
	}
	for _, column := range columns {
		name, optional := strings.CutPrefix(column, "?")
		if !optional || slices.ContainsFunc(rows, func(row Row) bool { return row[name] != nil && row[name] != "" }) {
			shown = append(shown, name)
		}
	}
	cli.Show(call.Out, call.Err, call.Width, index.Output{Columns: shown}, any(list))
}

// Fields writes one object, a field a line. A column with a ? in front is
// left out when it has no value.
func Fields(call *handwritten.Call, row Row, columns ...string) {
	var shown []string
	for _, column := range columns {
		name, optional := strings.CutPrefix(column, "?")
		if !optional || row[name] != nil && row[name] != "" {
			shown = append(shown, name)
		}
	}
	cli.Show(call.Out, call.Err, call.Width, index.Output{Columns: shown}, any(row))
}

// Lines writes a text a line at a time, with nothing in it that a terminal
// obeys.
func Lines(call *handwritten.Call, indent, text string) {
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		fmt.Fprintln(call.Out, strings.TrimRight(indent+safetext.Line(line), " "))
	}
}

// Time is a service's time in the local zone, as the tables show it.
func Time(text string) string {
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t.Local().Format("2006-01-02 15:04:05 MST")
	}
	if text == "" {
		return "-"
	}
	return text
}
