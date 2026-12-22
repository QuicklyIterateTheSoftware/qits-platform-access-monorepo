package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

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
	schema, kind, err := index.BodySchema(raw, method, path)
	if err != nil {
		return unread(err)
	}
	return Schema(call, schema, nil, "From the service's OpenAPI document: "+method+" "+path+", "+kind+".")
}

// Schema prints what a command takes on stdin, after stdin had nothing. What
// is said about it goes to stderr, and only to a person.
func Schema(call *handwritten.Call, schema json.RawMessage, notes []string, from string) error {
	if !call.Line.JSON {
		var read struct{ Required []string }
		_ = json.Unmarshal(schema, &read)
		required := "nothing"
		if len(read.Required) > 0 {
			required = strings.Join(read.Required, ", ")
		}
		lines := append([]string{"Nothing on stdin, so nothing was sent. Pipe in a JSON document of this schema to send it.",
			"Required: " + required + "."}, append(notes, from)...)
		fmt.Fprintln(call.Err, safetext.Text(strings.Join(lines, "\n"))+"\n")
	}
	text, err := cli.Pretty(schema)
	if err != nil {
		return failure.Failedf("Nothing was sent. The service's schema is not JSON.")
	}
	fmt.Fprintln(call.Out, text)
	return nil
}

// Unsent is an error of a read before the call that matters. It keeps the exit code.
func Unsent(err error, what string) error {
	_, exit := cli.Explain(err)
	return &failure.Error{Message: "Nothing was sent. " + what + ": " + err.Error(), Exit: exit}
}
