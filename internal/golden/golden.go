// Package golden reads the golden masters of a service: the answers it recorded
// of itself, which it checks before each release.
package golden

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"strings"
)

// Recording is one answer of a golden master, with the values of its state
// filled in.
type Recording struct {
	State     string
	Method    string
	Template  string // /a/{id}
	Path      string // escaped
	Query     url.Values
	Body      any
	Headers   map[string]string
	Status    int
	Answer    []byte
	Operation string
}

func (r *Recording) OK() bool { return r.Status < 300 }

// Read reads a folder of golden masters: index.json and the files it names.
func Read(dir fs.FS) ([]*Recording, error) {
	raw, err := fs.ReadFile(dir, "index.json")
	if err != nil {
		return nil, err
	}
	var index struct {
		States []struct {
			Name       string
			Params     map[string]any
			Operations []struct {
				OperationID, Method, Path, File string
				Query                           map[string]any // a text or a list
				Headers                         map[string]string
				Body                            any
				Status                          int
			}
		}
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		return nil, err
	}
	var out []*Recording
	for _, state := range index.States {
		fill := func(text string, escape func(string) string) string {
			for name, value := range state.Params {
				text = strings.ReplaceAll(text, "{"+name+"}", escape(fmt.Sprint(value)))
			}
			return text
		}
		same := func(text string) string { return text }
		for _, op := range state.Operations {
			// Some services write the query into the path.
			template, inPath, _ := strings.Cut(op.Path, "?")
			query, err := url.ParseQuery(fill(inPath, url.QueryEscape))
			if err != nil {
				return nil, fmt.Errorf("the path %s: %w", op.Path, err)
			}
			r := &Recording{State: state.Name, Operation: op.OperationID, Method: op.Method, Status: op.Status,
				Template: template, Path: fill(template, url.PathEscape), Query: query, Headers: map[string]string{}}
			for name, value := range op.Query {
				list, ok := value.([]any)
				if !ok {
					list = []any{value}
				}
				for _, one := range list {
					r.Query.Add(name, fill(fmt.Sprint(one), same))
				}
			}
			for name, value := range op.Headers {
				r.Headers[strings.ToLower(name)] = fill(value, same)
			}
			r.Body = walk(op.Body, func(text string) string { return fill(text, same) })
			if op.File != "" {
				if r.Answer, err = fs.ReadFile(dir, path.Clean(op.File)); err != nil {
					return nil, err
				}
			}
			out = append(out, r)
		}
	}
	return out, nil
}

func walk(value any, change func(string) string) any {
	switch value := value.(type) {
	case string:
		return change(value)
	case []any:
		for i := range value {
			value[i] = walk(value[i], change)
		}
	case map[string]any:
		for name := range value {
			value[name] = walk(value[name], change)
		}
	}
	return value
}

// Find is the recording that answers the request, or nil. Of several the one
// with the same path wins, then the same state, then the same query.
func Find(recordings []*Recording, method, path, state string, query url.Values) *Recording {
	var best *Recording
	most := -1
	for _, r := range recordings {
		if r.Method != method || !r.OK() {
			continue
		}
		points := 0
		switch {
		case Same(r.Path, path):
			points = 4
		case !Fits(r.Template, path):
			continue
		}
		if r.State == state {
			points += 2
		}
		if r.Query.Encode() == query.Encode() {
			points++
		}
		if points > most {
			best, most = r, points
		}
	}
	return best
}

// Same says whether two escaped paths name the same: a client may leave more
// signs as they are than a golden master does.
func Same(a, b string) bool {
	x, wrong := url.PathUnescape(a)
	y, failed := url.PathUnescape(b)
	return a == b || wrong == nil && failed == nil && x == y
}

// Fits says whether the path is one of the template: /a/{id}/b.
func Fits(template, path string) bool {
	a, b := strings.Split(template, "/"), strings.Split(path, "/")
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] && !strings.Contains(a[i], "{") {
			return false
		}
	}
	return true
}
