// Package rest is what the commands of work items, projects, agents and
// workspaces share besides the packages answer and resolve.
package rest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Send calls an app; a nil body sends none. A PATCH sends a merge patch. An
// answer without a body is null, as the Java CLI prints it.
func Send(ctx context.Context, call *handwritten.Call, method, app, path string, body any) (*answer.Value, error) {
	request := platform.Request{App: app, Method: method, Path: path}
	if method == http.MethodPatch {
		request.Header = http.Header{"Content-Type": {"application/merge-patch+json"}}
	}
	v, err := answer.Call(ctx, call.Platform, request, body)
	if v == nil && err == nil {
		v = &answer.Value{}
	}
	return v, err
}

// Payload is the JSON object on stdin, or nil for nothing. Only then may a
// required argument be missing; always refuses that too.
func Payload(call *handwritten.Call, always bool) (*answer.Value, error) {
	raw, err := call.Line.Body(call.In, call.Terminal)
	switch {
	case err != nil:
		return nil, err
	case raw != nil:
		return answer.Parse(raw)
	case always:
		return nil, call.Line.Missing
	}
	return nil, nil
}

// SpecSchema prints the schema of an operation's body, read from the service's
// OpenAPI document, in place of a call. path is the spec's: /a/{id}.
func SpecSchema(ctx context.Context, call *handwritten.Call, app, method, path string) error {
	at := "/" + platform.Prefix(app) + "/q/openapi"
	unread := func(err error) error {
		return Unsent(err, "The payload's schema comes from the service's OpenAPI document ("+at+"), which could not be read")
	}
	response, err := call.Platform.Do(ctx, platform.Request{App: app, Method: http.MethodGet, Path: at + "?format=json"})
	if err != nil {
		return unread(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return unread(err)
	}
	found, kind, err := index.BodySchema(raw, method, path)
	if err != nil {
		return unread(err)
	}
	return Schema(call, answer.Of(found), nil, "From the service's OpenAPI document: "+method+" "+path+", "+kind+".")
}

// Schema prints what a command takes on stdin, after stdin had nothing. What
// is said about it goes to stderr, and only to a person.
func Schema(call *handwritten.Call, schema *answer.Value, notes []string, from string) error {
	if !call.Line.JSON {
		lines := append([]string{"Nothing on stdin, so nothing was sent. Pipe in a JSON document of this schema to send it.",
			"Required: " + Listed(schema.Texts("required")) + "."}, append(notes, from)...)
		fmt.Fprintln(call.Err, safetext.Text(strings.Join(lines, "\n"))+"\n")
	}
	fmt.Fprintln(call.Out, schema.JSON())
	return nil
}

// Listed joins names for a sentence.
func Listed(names []string) string {
	if len(names) == 0 {
		return "nothing"
	}
	return strings.Join(names, ", ")
}

// Unsent is an error of a read before the call that matters. It keeps the exit code.
func Unsent(err error, what string) error {
	_, exit := cli.Explain(err)
	return &failure.Error{Message: "Nothing was sent. " + what + ": " + err.Error(), Exit: exit}
}

// Say writes a line for a person. The texts are put on one line, with nothing
// in them that a terminal obeys.
func Say(call *handwritten.Call, format string, args ...any) {
	for i, arg := range args {
		if text, ok := arg.(string); ok {
			args[i] = safetext.Line(text)
		}
	}
	fmt.Fprintf(call.Out, format+"\n", args...)
}

// Lines writes a text a line at a time, with nothing in it that a terminal
// obeys.
func Lines(call *handwritten.Call, indent, text string) {
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		fmt.Fprintln(call.Out, strings.TrimRight(indent+safetext.Line(line), " "))
	}
}

// Table writes rows below their headings. A column whose heading has a ? in
// front is left out when no row has it.
func Table(call *handwritten.Call, headings []string, rows [][]string) {
	var shown []string
	kept := make([][]string, len(rows))
	for column, heading := range headings {
		name, optional := strings.CutPrefix(heading, "?")
		if optional && !slices.ContainsFunc(rows, func(row []string) bool { return row[column] != "" }) {
			continue
		}
		shown = append(shown, name)
		for i, row := range rows {
			kept[i] = append(kept[i], answer.Dash(answer.Line(row[column])))
		}
	}
	call.Table(shown, kept)
}

// Fields writes a name and its value a line. The arguments take turns; one
// whose name has a ? in front is left out when it has no value.
func Fields(call *handwritten.Call, pairs ...string) {
	var shown [][2]string
	longest := 0
	for i := 0; i+1 < len(pairs); i += 2 {
		name, optional := strings.CutPrefix(pairs[i], "?")
		if !optional || pairs[i+1] != "" {
			shown = append(shown, [2]string{name, answer.Dash(answer.Line(pairs[i+1]))})
			longest = max(longest, len(name))
		}
	}
	for _, field := range shown {
		fmt.Fprintf(call.Out, "%-*s  %s\n", longest, field[0], field[1])
	}
}

// Given is Fields without the names that have no value. A long value stays whole.
func Given(call *handwritten.Call, pairs ...string) {
	for i := 0; i+1 < len(pairs); i += 2 {
		pairs[i], pairs[i+1] = "?"+pairs[i], safetext.Line(pairs[i+1])
	}
	Fields(call, pairs...)
}

// Yes is a truth in a table.
func Yes(on bool) string {
	if on {
		return "yes"
	}
	return ""
}
