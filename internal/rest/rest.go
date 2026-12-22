// Package rest is what the commands written in Go share to call a service and
// to print its answer.
package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// Answer is a JSON answer: as it came, and read. A 204 is null.
type Answer struct {
	Raw   json.RawMessage
	Value any // numbers are json.Number
}

// Get reads from an app, such as projects.
func Get(ctx context.Context, call *handwritten.Call, app, path string) (Answer, error) {
	return Send(ctx, call, http.MethodGet, app, path, nil)
}

// Send calls an app. body is anything json.Marshal takes, or nil for none; a
// PATCH sends it as a merge patch.
func Send(ctx context.Context, call *handwritten.Call, method, app, path string, body any) (Answer, error) {
	request := platform.Request{App: app, Method: method, Path: path, Header: http.Header{}}
	if body != nil {
		request.Body = JSON(body)
		request.Header.Set("Content-Type", "application/json")
		if method == http.MethodPatch {
			request.Header.Set("Content-Type", "application/merge-patch+json")
		}
	}
	response, err := call.Platform.Do(ctx, request)
	if err != nil {
		return Answer{}, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return Answer{}, failure.Failedf("The answer of %s ended early: %v", response.Request.URL, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("null")
	}
	answer := Answer{Raw: raw}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&answer.Value) != nil {
		return Answer{}, failure.Failedf("%s %s answered with a body that is not JSON.", method, response.Request.URL)
	}
	return answer, nil
}

// JSON is a value that always can be written: a text's < and & stay as they are.
func JSON(value any) json.RawMessage {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
	return bytes.TrimSpace(out.Bytes())
}

// Segment is a text as one segment of a path, or as a value of a query.
func Segment(text string) string {
	return strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

// Query is a query with its ?, or "" without a value. Names and values take
// turns, and a pair without a value is left out.
func Query(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			parts = append(parts, pairs[i]+"="+Segment(pairs[i+1]))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "?" + strings.Join(parts, "&")
}

// Option is an argument of the line as text without blanks around it, "" when
// it is not given.
func Option(call *handwritten.Call, key string) string {
	switch value := call.Line.Values[key].(type) {
	case string:
		return strings.TrimSpace(value)
	case json.Number:
		return value.String()
	}
	return ""
}
