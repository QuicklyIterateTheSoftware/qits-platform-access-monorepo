package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// ErrNoBody: stdin is the body and holds nothing, so the schema is wanted.
var ErrNoBody = errors.New("nothing on stdin")

// Request is the call the line asks for. stdin is read only when the command
// takes it; terminal says that a person would have to type it.
func (l *Line) Request(stdin io.Reader, terminal bool) (platform.Request, error) {
	c := l.Node.Command
	r := platform.Request{App: c.Service, Method: c.Method, Roles: c.Roles, Header: http.Header{},
		Timeout: c.Timeout()}
	body, err := l.stdin(stdin, terminal)
	if err != nil {
		return r, err
	}
	if l.Missing != nil {
		return r, l.Missing
	}
	path, query := c.Path, url.Values{}
	fields := map[string]any{}
	if field, ok := strings.CutPrefix(c.Stdin, "body."); ok {
		put(fields, field, string(body))
		body = nil
	}
	for _, arg := range c.Args {
		value, ok := l.Values[arg.Key]
		if !ok {
			continue
		}
		texts := texts(value)
		switch arg.In {
		case "path":
			segment := strings.TrimSpace(strings.Join(texts, ","))
			// These would name another path.
			if segment == "" || segment == "." || segment == ".." {
				return r, failure.Usagef("%s cannot be '%s'.", arg.Shown(), segment)
			}
			path = strings.ReplaceAll(path, "{"+arg.Name+"}", escape(segment))
		case "query":
			query[arg.Name] = texts
		case "header":
			r.Header.Set(arg.Name, strings.Join(texts, ","))
		case "cookie":
			r.Header.Add("Cookie", (&http.Cookie{Name: arg.Name, Value: strings.Join(texts, ",")}).String())
		case "body":
			put(fields, arg.Name, value)
		}
	}
	if body == nil && len(fields) < c.MinFields {
		return r, tooLittle(c, len(fields))
	}
	r.Path = path
	if len(query) > 0 {
		r.Path += "?" + strings.ReplaceAll(query.Encode(), "+", "%20")
	}
	if c.AnswerType != "" {
		r.Header.Set("Accept", c.AnswerType)
	}
	if body == nil && (len(fields) > 0 || c.BodyRequired) {
		var encoded bytes.Buffer
		encoder := json.NewEncoder(&encoded)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(fields); err != nil {
			return r, failure.Failedf("cannot write the request body")
		}
		body = bytes.TrimSpace(encoded.Bytes())
	}
	if body != nil {
		r.Body = body
		r.Header.Set("Content-Type", c.BodyType)
	}
	return r, nil
}

// tooLittle refuses a body with fewer fields than its schema wants.
func tooLittle(c *index.Command, given int) error {
	var options []string
	for _, arg := range c.Args {
		if arg.In == "body" && arg.Fixed == nil {
			options = append(options, arg.Shown())
		}
	}
	if given > 0 {
		return failure.Usagef("Give at least %d of %s. Nothing was sent.", c.MinFields, strings.Join(options, ", "))
	}
	list := strings.Join(options, ", ")
	if last := len(options) - 1; last > 0 {
		list = strings.Join(options[:last], ", ") + " or " + options[last]
	}
	return failure.Usagef("Nothing to change: give %s.", list)
}

// escape is one path segment, or a query value.
func escape(text string) string { return strings.ReplaceAll(url.QueryEscape(text), "+", "%20") }

func texts(value any) []string {
	list, ok := value.([]any)
	if !ok {
		list = []any{value}
	}
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = fmt.Sprint(v)
	}
	return out
}

// put sets the field at the path: owner.name.
func put(fields map[string]any, path string, value any) {
	names := strings.Split(path, ".")
	for _, name := range names[:len(names)-1] {
		inner, ok := fields[name].(map[string]any)
		if !ok {
			inner = map[string]any{}
			fields[name] = inner
		}
		fields = inner
	}
	fields[names[len(names)-1]] = value
}

// stdin is what the command takes from it: the JSON body as it was written,
// or a field's text without one trailing line break.
func (l *Line) stdin(in io.Reader, terminal bool) ([]byte, error) {
	c := l.Node.Command
	if c.Stdin == "" {
		return nil, nil
	}
	field, isField := strings.CutPrefix(c.Stdin, "body.")
	if !isField {
		field = "payload"
	}
	var raw []byte
	if !terminal {
		var err error
		if raw, err = io.ReadAll(in); err != nil {
			return nil, failure.Usagef("Cannot read the %s from stdin: %v", field, err)
		}
	}
	if isField {
		text := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		if text == "" {
			return nil, failure.Usagef("Nothing on stdin: pipe the %s in, as in `printf %%s ... | %s`. Nothing was sent.", field, l.Node.Name())
		}
		if !utf8.ValidString(text) {
			return nil, failure.Usagef("The %s on stdin is not UTF-8 text. Nothing was sent.", field)
		}
		return []byte(text), nil
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, ErrNoBody
	}
	if !strings.HasSuffix(c.BodyType, "json") {
		return raw, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		line := ""
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			line = fmt.Sprintf(", line %d", 1+bytes.Count(raw[:min(int(syntax.Offset), len(raw))], []byte("\n")))
		}
		return nil, failure.Usagef("The payload on stdin is not JSON (%v%s). Nothing was sent.", err, line)
	}
	var schema struct{ Type any }
	_ = json.Unmarshal(c.BodySchema, &schema)
	if _, isObject := value.(map[string]any); !isObject && (schema.Type == nil || schema.Type == "object") {
		return nil, failure.Usagef("The payload on stdin must be a JSON object, not %s. Nothing was sent.", kind(value))
	}
	return raw, nil
}

// Body is the JSON object that a command written in Go takes on stdin, as it
// was written, or nil for nothing. A required argument may be missing only
// then: l.Missing has the error for a command that needs it even so.
func (l *Line) Body(in io.Reader, terminal bool) (json.RawMessage, error) {
	raw, err := l.stdin(in, terminal)
	switch {
	case errors.Is(err, ErrNoBody):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return raw, l.Missing
}

func kind(value any) string {
	switch value.(type) {
	case nil:
		return "a null"
	case []any:
		return "an array"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	}
	return "a number"
}
