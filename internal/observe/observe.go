// Package observe is `qits observe`: what qits-observability takes in, live
// and as it is stored.
package observe

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const app = "observability"

// Commands are all of this package.
func Commands() []handwritten.Command {
	command := func(c handwritten.Command) handwritten.Command { c.Reads = true; return c }
	return []handwritten.Command{
		{Command: observeText, NoMCP: "it runs until it is stopped", Behaves: handwritten.Streaming, Reads: true, Run: live},
		{Command: queryText, Reads: true, Run: query},
		operation.Command(app, errorsText, bucket, showErrors),
		operation.Command(app, slowSpansText, bucket, func(call *handwritten.Call, v *answer.Value) {
			var rows [][]string
			for _, s := range v.Items("spans") {
				rows = append(rows, []string{s.Cell("durationMs") + " ms", s.Cell("serviceName"), s.Cell("name"), s.Cell("status"), s.Cell("traceId")})
			}
			call.Table([]string{"DURATION", "SERVICE", "NAME", "STATUS", "TRACE"}, rows)
			cut(call, v, len(rows))
		}),
		operation.Command(app, metricsText, metrics, showMetrics),
		command(handwritten.Command{Command: memoryText, Run: memory}),
		command(handwritten.Command{Command: issuesShowText, Run: issue}),
		operation.Command(app, rulesListText, rules, func(call *handwritten.Call, v *answer.Value) {
			for _, rule := range v.Items("rules") {
				rule.Set("note", strings.Join(notes(rule), "; "))
				for _, number := range []string{"value", "warn", "crit"} {
					rule.Set(number, short(rule.At(number)))
				}
			}
			operation.Table(call, v.Items("rules"), columns("STATE state", "SINCE since", "REPOSITORY repositoryId", "NAME repoName", "RULE ruleId",
				"VALUE value", "WARN warn", "CRIT crit", "DESCRIPTION description", "NOTE note")...)
		}),
	}
}

func columns(texts ...string) (out []operation.Column) {
	for _, text := range texts {
		i := strings.LastIndex(text, " ")
		out = append(out, operation.Column{Heading: text[:i], Path: text[i+1:]})
	}
	return out
}

func cut(call *handwritten.Call, v *answer.Value, shown int) {
	if v.True("truncated") {
		fmt.Fprintf(call.Out, "Showing %d of %d. Raise --limit for more.\n", shown, v.Int("total"))
	}
}

func query(ctx context.Context, call *handwritten.Call) error {
	groups, err := filters(call)
	if err != nil {
		return err
	}
	window, err := operation.WindowOf(call)
	if err != nil {
		return err
	}
	body := map[string]any{"subscribe": groups, "since": operation.Instant(window.Since), "until": operation.Instant(window.Until),
		"limit": window.Limit, "source": nil}
	if source := call.Text("source"); source != "" {
		body["source"] = source
	}
	v, err := answer.Call(ctx, call.Platform, platform.Request{App: app, Method: http.MethodPost, Path: queryText.Path, Roles: queryText.Roles}, body)
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == http.StatusBadRequest {
		return failure.Usagef("The observability service refused the search. %s", refused.Message)
	}
	if err != nil {
		return err
	}
	if !v.At("records").IsList() {
		return failure.Failedf("POST %s answered without a records list.", queryText.Path)
	}
	// An empty answer must not be read as proof.
	if oldest, err := time.Parse(time.RFC3339Nano, v.Text("bufferedSince")); err != nil {
		fmt.Fprintln(call.Err, "qits observe query: the searched sources hold no records at all, so an empty answer is not proof that nothing happened.")
	} else if window.Since.Before(oldest) {
		fmt.Fprintf(call.Err, "qits observe query: the buffer reaches back only to %s, and the window starts at %s."+
			" Before %[1]s the service has forgotten, so an empty answer there is not proof that nothing happened.\n",
			operation.Instant(oldest), operation.Instant(window.Since))
	}
	window.Print(call, "records", v.Items("records"), v.True("truncated"), recordLine)
	return nil
}

// recordLine is a record for people: time, kind, service, state, text and
// the start of the trace.
func recordLine(frame *answer.Value) string {
	record, kind := frame.At("record"), frame.Text("kind")
	text := func(path string) string { return strings.TrimSpace(safetext.Line(record.Text(path))) }
	var nanos int64
	state, what := "", ""
	switch kind {
	case "log":
		nanos, state, what = record.Int("epochNanos"), text("severityText"), text("body")
		if n := record.Int("severityNumber"); n >= 1 && n <= 24 {
			state = bands[(n-1)/4]
		}
	case "span":
		nanos, state, what = record.Int("startEpochNanos"), text("status"), text("name")
	case "metric":
		nanos, state, what = record.Int("epochNanos"), text("value"), text("name")
		if n, err := strconv.ParseFloat(state, 64); err == nil && n == float64(int64(n)) {
			state = strconv.FormatInt(int64(n), 10)
		}
		if unit := text("unit"); unit != "" && unit != "1" { // 1 is a plain count
			state += " " + unit
		}
	}
	if nanos == 0 {
		nanos = frame.Int("receivedAtMillis") * int64(time.Millisecond)
	}
	at := "--:--:--.---"
	if nanos > 0 {
		at = time.Unix(0, nanos).Format("15:04:05.000")
	}
	trace := text("traceId")
	if trace != "" {
		trace = "  [" + trace[:min(8, len(trace))] + "]"
	}
	return strings.TrimSpace(fmt.Sprintf("%s %-6s %s %-5s %s%s", at, answer.Dash(safetext.Line(kind)), answer.Dash(text("serviceName")),
		answer.Dash(state), what, trace))
}

// bucket checks that the line names one. The service answers an empty list
// without it.
func bucket(_ context.Context, call *handwritten.Call) error {
	repository, workspace := call.Text("repository-id") != "", call.Text("workspace-id") != ""
	switch {
	case call.Text("source") != "" || repository && workspace:
		return nil
	case repository || workspace:
		return failure.Usagef("--repository-id and --workspace-id go together: give both, or --source <key>.")
	}
	return failure.Usagef("Name the bucket: --source <key> (see `qits observe sources`), or --repository-id <id> with --workspace-id <id>.")
}

func showErrors(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, g := range v.Items("groups") {
		spans, logs := g.Items("errorSpans"), g.Items("errorLogs")
		first := "-"
		if len(spans) > 0 {
			first = spans[0].Cell("name") + ": " + spans[0].Cell("statusMessage")
		} else if len(logs) > 0 {
			first = logs[0].Cell("body")
		}
		rows = append(rows, []string{g.Cell("traceId"), g.Cell("serviceName"), fmt.Sprint(len(spans)), fmt.Sprint(len(logs)), first})
	}
	call.Table([]string{"TRACE", "SERVICE", "SPANS", "LOGS", "FIRST"}, rows)
	cut(call, v, len(rows))
}

// metrics checks the line. --history reads another path.
func metrics(ctx context.Context, call *handwritten.Call) error {
	attributes, _ := call.Line.Values["attr"].([]any)
	if call.On("history") {
		if call.Text("name") == "" {
			return failure.Usagef("--history needs --name <metric>.")
		}
		operation.At(call, metricsText.Path+"/series")
	} else if len(attributes) > 0 {
		return failure.Usagef("--attr narrows the history: add --history.")
	}
	for _, one := range attributes {
		if strings.Index(fmt.Sprint(one), "=") < 1 {
			return failure.Usagef("--attr is <key>=<value>, not '%s'.", one)
		}
	}
	return bucket(ctx, call)
}

func showMetrics(call *handwritten.Call, v *answer.Value) {
	describe := func(m *answer.Value) {
		m.Set("type", m.Text("type")+before("/", m.Text("temporality")))
		var attributes []string
		for _, name := range m.At("attributes").Names() {
			attributes = append(attributes, name+"="+m.At("attributes").Field(name).String())
		}
		m.Set("attributes", strings.Join(attributes, " "))
	}
	if !call.On("history") {
		for _, m := range v.Items("metrics") {
			describe(m)
		}
		operation.Table(call, v.Items("metrics"), columns("NAME name", "TYPE type", "VALUE value", "UNIT unit", "SERVICE serviceName", "ATTRIBUTES attributes")...)
		return
	}
	if len(v.Items("series")) == 0 {
		fmt.Fprintln(call.Err, "Nothing to show.")
	}
	for _, s := range v.Items("series") {
		describe(s)
		fmt.Fprintf(call.Out, "SERIES %s  %s  unit %s  %s  %s\n", s.Cell("name"), s.Cell("type"), s.Cell("unit"), s.Cell("serviceName"), s.Cell("attributes"))
		for _, p := range s.Items("points") {
			p.Set("at", operation.Instant(time.Unix(0, p.Int("epochNanos"))))
		}
		shown := columns("TIME at", "VALUE value")
		if points := s.Items("points"); len(points) > 0 && points[0].Text("count") != "" { // a histogram
			shown = append(shown, columns("COUNT count", "SUM sum", "MIN min", "MAX max")...)
		}
		operation.Table(call, s.Items("points"), shown...)
	}
}

var fingerprint = regexp.MustCompile(`^[0-9a-f]{32}$`)

// issue shows an error issue and the tickets made of it, which another
// service has. The issue shows also when that one fails.
func issue(ctx context.Context, call *handwritten.Call) error {
	wanted := strings.ToLower(call.Text("fingerprint"))
	if !fingerprint.MatchString(wanted) {
		return failure.Usagef("A fingerprint is 32 hex characters, as `qits observe issues list` shows it, not '%s'.", call.Text("fingerprint"))
	}
	call.Line.Values["fingerprint"] = wanted
	found, err := operation.Ask(ctx, call, app)
	if err != nil {
		return err
	}
	both := answer.Of(map[string]any{})
	both.Set("issue", found)
	tickets, err := answer.Get(ctx, call.Platform, "projects",
		answer.Path("/projects/api/projects/{}/work", call.Text("project"))+answer.Query("errorIssue", wanted))
	if err != nil {
		fmt.Fprintf(call.Err, "The tickets of project %s could not be read: %s\n", safetext.Line(call.Text("project")), safetext.Line(err.Error()))
		both.Set("tickets", nil)
	} else {
		both.Set("tickets", answer.List(tickets.Items("entities")))
	}
	return call.Print(both, func() { showIssue(call, found, both, wanted) })
}

func showIssue(call *handwritten.Call, issue, both *answer.Value, wanted string) {
	fmt.Fprintf(call.Out, "ERROR ISSUE %s\n", wanted)
	for _, one := range columns("state state", "service serviceName", "first version firstVersion", "last version lastVersion", "location location",
		"exception exceptionType", "message sampleMessage", "first seen firstSeen", "last seen lastSeen", "occurrences occurrences",
		"regressions regressions", "regressed at regressedAt", "dismissed at dismissedAt", "dismissed by dismissedBy", "last trace sampleTraceId") {
		if issue.Text(one.Path) != "" {
			fmt.Fprintf(call.Out, "  %-13s  %s\n", one.Heading, issue.Cell(one.Path))
		}
	}
	if len(issue.Items("hourly")) > 0 {
		fmt.Fprintln(call.Out)
		operation.Table(call, issue.Items("hourly"), columns("HOUR hour", "COUNT count")...)
	}
	fmt.Fprintf(call.Out, "\nstack trace:\n%s\n\n", strings.TrimSpace(answer.Dash(safetext.Text(issue.Text("sampleStacktrace")))))
	switch tickets := both.At("tickets"); {
	case tickets.Null():
		fmt.Fprintln(call.Out, "tickets: could not be read.")
	case len(tickets.Items("")) == 0:
		fmt.Fprintln(call.Out, "tickets: none.")
	default:
		operation.Table(call, tickets.Items(""), columns("TICKET qualifiedId", "STATUS status", "TITLE title")...)
	}
	fmt.Fprintf(call.Out, "logs: qits observe query --filter 'kind=log attr.qits.error.fingerprint=%s' --since 1d\n", wanted)
}

func rules(ctx context.Context, call *handwritten.Call) error {
	project := call.Text("project")
	if project == "" || resolve.IsUUID(project) {
		return nil
	}
	found, err := resolve.Project(ctx, call.Platform, project)
	call.Line.Values["project"] = found.Text("id")
	return err
}

// notes are what a rule's last column says.
func notes(rule *answer.Value) (out []string) {
	if rule.True("warmingUp") {
		out = append(out, "warming up")
	}
	for _, field := range []string{"error", "note"} {
		if rule.Text(field) != "" {
			out = append(out, field+": "+rule.Text(field))
		}
	}
	return out
}

// short is a number with four digits that count.
func short(v *answer.Value) string {
	n, err := strconv.ParseFloat(v.String(), 64)
	if err != nil {
		return v.String()
	}
	if n, err = strconv.ParseFloat(strconv.FormatFloat(n, 'g', 4, 64), 64); err != nil {
		return v.String()
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}
