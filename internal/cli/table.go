package cli

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testcount"
)

// show writes the answer for people: its rows as a table or its fields one
// per line, then its text.
func (a *App) show(o index.Output, operation string, value any) {
	empty := true
	if len(o.Columns) > 0 {
		data := at(value, o.Rows)
		if rows, isList := data.([]any); isList && len(rows) > 0 {
			a.table(o.Columns, operation, rows)
			empty = false
		} else if !isList && data != nil {
			a.fields(nodeShowColumns(operation, o.Columns, data), data)
			empty = false
		}
	}
	text := nextWorker(operation, value)
	if o.Text != "" {
		text, _ = at(value, o.Text).(string)
	}
	if text == "" {
		text = a.serviceMoves(operation, value)
	}
	if text == "" {
		text = agentTransitionText(operation, value)
	}
	if text == "" {
		text = deskHarnesses(operation, value)
	}
	if text == "" {
		text = a.ideaDetails(operation, value)
	}
	if text != "" {
		if !empty {
			fmt.Fprintln(a.Out)
		}
		_ = a.copyText(strings.NewReader(text)) // a string does not fail
		empty = false
	}
	if empty {
		fmt.Fprintln(a.Err, "Nothing to show.")
	}
}

func (a *App) table(columns []string, operation string, rows []any) {
	var headings []string
	var lines [][]string
	for _, column := range columns {
		headings = append(headings, heading(column))
	}
	for _, row := range rows {
		var line []string
		for _, column := range columns {
			line = append(line, cell(at(row, column)))
		}
		lines = append(lines, line)
	}
	if column, ok := testcount.ColumnOf(operation); ok {
		headings = counted(column, columns, headings, rows, lines)
	}
	if operation == "listWorkers" {
		headings = workerTransitions(columns, headings, rows, lines)
	}
	if operation == "listNodes" {
		headings = nodeKinds(columns, headings, rows, lines)
	}
	answer.Hidden(a.Err, answer.Table(a.Out, a.Width, headings, lines))
}

// nodeKinds adds a KIND column right after TARGET in `qits nodes list` so
// `public-endpoint` nodes stand out from ordinary `node` machines (qits-5995).
func nodeKinds(columns, headings []string, rows []any, lines [][]string) []string {
	if slices.Contains(columns, "kind") {
		return headings
	}
	cells, any := make([]string, len(rows)), false
	for i, row := range rows {
		if kind := safetext.Line(answer.Of(row).Text("kind")); kind != "" {
			cells[i] = kind
			any = true
		}
	}
	if !any {
		return headings
	}
	at := slices.Index(columns, "target") + 1
	if at == 0 {
		at = len(columns)
	}
	for n := range lines {
		lines[n] = slices.Insert(lines[n], at, answer.Dash(cells[n]))
	}
	return slices.Insert(headings, at, "KIND")
}

// nodeShowColumns shows kind and backup roles on `qits nodes show`, and for a public-endpoint
// replaces WireGuard/agent fields with its publicEndpoint management fields (qits-5995, qits-6063).
func nodeShowColumns(operation string, columns []string, data any) []string {
	if operation != "getNode" {
		return columns
	}
	v := answer.Of(data)
	kind := v.Text("kind")
	if kind == "public-endpoint" {
		return []string{
			"target", "kind", "id", "name", "nameProblem", "publicAddresses",
			"publicEndpoint.managementPort", "publicEndpoint.certFingerprint",
			"publicEndpoint.pinnedAt", "publicEndpoint.enrollExpiresAt", "publicEndpoint.pinnedVersion",
		}
	}
	out := slices.Clone(columns)
	if kind != "" && !slices.Contains(out, "kind") {
		at := slices.Index(out, "target") + 1
		if at == 0 {
			at = len(out)
		}
		out = slices.Insert(out, at, "kind")
	}
	if !v.At("backup").Null() {
		for _, field := range []string{"backup.store", "backup.restoreTest"} {
			if !slices.Contains(out, field) {
				out = append(out, field)
			}
		}
	}
	return out
}

// workerTransitions adds a TRANSITION column to `qits workers list` whenever
// any worker has an active harness transition (transitionStatus/transitionTarget).
func workerTransitions(columns, headings []string, rows []any, lines [][]string) []string {
	cells, any := make([]string, len(rows)), false
	for i, row := range rows {
		v := answer.Of(row)
		status := safetext.Line(v.Text("transitionStatus"))
		target := safetext.Line(cmp.Or(v.Text("transitionTargetLabel"), v.Text("transitionTarget")))
		switch {
		case status != "" && target != "":
			cells[i] = status + " -> " + target
			any = true
		case status != "":
			cells[i] = status
			any = true
		case target != "":
			cells[i] = "-> " + target
			any = true
		}
	}
	if !any {
		return headings
	}
	at := slices.Index(columns, "state") + 1
	if at == 0 {
		at = len(columns)
	}
	for n := range lines {
		lines[n] = slices.Insert(lines[n], at, answer.Dash(cells[n]))
	}
	return slices.Insert(headings, at, "TRANSITION")
}

// agentTransitionText renders the transition state, replacement agent and
// preserved handover below `qits agents show` when an agent has a transition.
func agentTransitionText(operation string, value any) string {
	if operation != "getAgent" {
		return ""
	}
	tr := answer.Of(value).At("transition")
	if tr.Null() {
		return ""
	}
	status := safetext.Line(tr.Text("status"))
	if status == "" {
		return ""
	}
	target := safetext.Line(cmp.Or(tr.Text("targetLabel"), tr.Text("targetHarness")))
	header := "Transition: " + status
	if target != "" {
		header += " -> " + target
	} else {
		header += " (handover-only)"
	}
	if tr.True("automatic") {
		header += " [automatic]"
	}
	lines := []string{header}
	if reason := safetext.Line(tr.Text("reason")); reason != "" {
		lines = append(lines, "Reason: "+reason)
	}
	if rep := safetext.Line(tr.Text("replacementAgentId")); rep != "" {
		lines = append(lines, "Replacement agent: "+rep)
	}
	if fail := safetext.Line(tr.Text("failureReason")); fail != "" {
		lines = append(lines, "Failure: "+fail)
	}
	out := strings.Join(lines, "\n") + "\n"
	if handover := strings.TrimSpace(tr.Text("handover")); handover != "" {
		out += "\nHandover:\n" + handover + "\n"
	}
	return out
}

// counted puts the test counts of the rows into the table, if there are any,
// and returns its headings. A service that names the column itself keeps its place.
func counted(column testcount.Column, columns, headings []string, rows []any, lines [][]string) []string {
	counts, any := make([]string, len(rows)), false
	for i, row := range rows {
		counts[i] = column.Cell(answer.Of(row))
		any = any || counts[i] != ""
	}
	if i := slices.Index(columns, column.Path); i >= 0 {
		for n := range lines {
			lines[n][i] = answer.Dash(counts[n])
		}
		return headings
	}
	if !any {
		return headings
	}
	at := slices.Index(columns, column.After) + 1
	if at == 0 {
		at = len(columns)
	}
	for n := range lines {
		lines[n] = slices.Insert(lines[n], at, answer.Dash(counts[n]))
	}
	return slices.Insert(headings, at, testcount.Heading)
}

// fields are never cut: a long line wraps and stays readable.
func (a *App) fields(columns []string, object any) {
	longest := 0
	for _, column := range columns {
		longest = max(longest, len(column))
	}
	for _, column := range columns {
		fmt.Fprintf(a.Out, "%-*s  %s\n", longest, column, cell(at(object, column)))
	}
}

// at is the value at the path: owner.name. "" is v itself.
func at(v any, path string) any {
	if path == "" {
		return v
	}
	for _, name := range strings.Split(path, ".") {
		of, _ := v.(map[string]any)
		v = of[name]
	}
	return v
}

// heading: owner.startedAt is OWNER STARTED AT.
func heading(path string) string {
	var out strings.Builder
	before := ' '
	for _, r := range path {
		if r == '.' {
			r = ' '
		} else if unicode.IsUpper(r) && !unicode.IsUpper(before) && before != ' ' {
			out.WriteByte(' ')
		}
		out.WriteRune(unicode.ToUpper(r))
		before = r
	}
	return out.String()
}

// cell is a value on one line, "-" for nothing.
func cell(v any) string {
	text := ""
	switch v := v.(type) {
	case nil:
	case bool:
		text = "no"
		if v {
			text = "yes"
		}
	case string:
		text = answer.Line(v)
	case []any:
		text = list(v)
	case map[string]any:
		raw, _ := json.Marshal(v)
		text = answer.Line(string(raw))
	default:
		text = fmt.Sprint(v)
	}
	if text == "" {
		return "-"
	}
	return text
}

// list joins plain values; of objects or lists it is the length.
func list(values []any) string {
	var texts []string
	for _, v := range values {
		switch v.(type) {
		case map[string]any, []any:
			return fmt.Sprint(len(values))
		}
		texts = append(texts, cell(v))
	}
	return strings.Join(texts, ", ")
}

// copyText writes a text as it is to a pipe. To a terminal it escapes the
// control characters, and ends the last line. What has arrived is written at
// once: a text may be a stream.
func (a *App) copyText(from io.Reader) error {
	if a.Width == 0 {
		_, err := io.Copy(a.Out, from)
		return err
	}
	in, out := bufio.NewReader(from), bufio.NewWriter(a.Out)
	defer out.Flush()
	last := '\n'
	for {
		r, _, err := in.ReadRune()
		if err != nil {
			if last != '\n' {
				out.WriteByte('\n')
			}
			if err == io.EOF {
				return nil
			}
			return err
		}
		if r == '\n' || r == '\t' {
			out.WriteRune(r)
		} else if r != '\r' || !nextIs(in, '\n') {
			out.WriteString(answer.Escaped(r))
		}
		last = r
		if in.Buffered() == 0 {
			out.Flush()
		}
	}
}

func nextIs(in *bufio.Reader, b byte) bool {
	next, _ := in.Peek(1)
	return len(next) == 1 && next[0] == b
}
