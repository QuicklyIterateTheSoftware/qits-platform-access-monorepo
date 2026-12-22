package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// recording is one answer of a golden master, with the values of its state
// filled in.
type recording struct {
	state     string
	method    string
	template  string // /a/{id}
	path      string // escaped
	query     url.Values
	body      any
	headers   map[string]string
	status    int
	answer    []byte
	operation string
}

func (r *recording) ok() bool { return r.status < 300 }

// service is what the fake knows of one service: its recordings and its spec.
type service struct {
	recordings []*recording
	spec       []byte
}

// services reads a service's newest golden masters from the registry and its
// spec from the platform, or both from a checkout. Each only once.
type services struct {
	platform  *platform.Platform
	checkouts map[string]string // by service

	mu    sync.Mutex
	known map[string]func() (*service, error)
}

func (s *services) get(app string) (*service, error) {
	s.mu.Lock()
	read := s.known[app]
	if read == nil {
		read = sync.OnceValues(func() (*service, error) { return s.read(app) })
		s.known[app] = read
	}
	s.mu.Unlock()
	return read()
}

func (s *services) read(app string) (*service, error) {
	name := "qits-" + platform.Prefix(app)
	out := &service{}
	if dir := s.checkouts[app]; dir != "" {
		var err error
		if out.spec, err = os.ReadFile(filepath.Join(dir, "docs/openapi.yml")); err != nil {
			return nil, err
		}
		if out.recordings, err = readGolden(os.DirFS(filepath.Join(dir, "golden-masters"))); err != nil {
			return nil, err
		}
	} else {
		spec, err := s.fetch(app, "/"+platform.Prefix(app)+"/q/openapi")
		if err != nil {
			return nil, err
		}
		out.spec = spec
		if out.recordings, err = s.published(name+"-goservice", name); err != nil {
			return nil, err
		}
	}
	// The daemon in a workspace answers behind these two services' proxies.
	if app == "workspaces" || app == "projects" {
		daemon, err := s.published("qits-workspace-daemon")
		if err != nil {
			return nil, err
		}
		out.recordings = append(out.recordings, daemon...)
	}
	return out, nil
}

// published are the recordings of the newest package among the names; a
// service changes its name when it is rewritten.
func (s *services) published(names ...string) ([]*recording, error) {
	const root = "/artifacts/maven/maven/eu/wohlben/qits/"
	file, newest := "", ""
	for _, name := range names {
		raw, err := s.fetch("registry", root+name+"-golden-masters/maven-metadata.xml")
		var refused *failure.Error
		if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		var metadata struct {
			Latest string `xml:"versioning>latest"`
		}
		if err := xml.Unmarshal(raw, &metadata); err != nil {
			return nil, err
		}
		if newest == "" || later(metadata.Latest, newest) {
			newest = metadata.Latest
			file = root + name + "-golden-masters/" + newest + "/" + name + "-golden-masters-" + newest + ".jar"
		}
	}
	if file == "" {
		return nil, fmt.Errorf("the registry has no golden masters of %s", strings.Join(names, " or "))
	}
	raw, err := s.fetch("registry", file)
	if err != nil {
		return nil, err
	}
	packed, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	golden, err := fs.Sub(packed, "golden-masters")
	if err != nil {
		return nil, err
	}
	return readGolden(golden)
}

func (s *services) fetch(app, path string) ([]byte, error) {
	response, err := s.platform.Do(context.Background(), platform.Request{App: app, Method: http.MethodGet, Path: path,
		Header: http.Header{"Accept": {"*/*"}}})
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return io.ReadAll(response.Body)
}

// later compares versions such as 2026.1222.90719.
func later(a, b string) bool {
	numbers := func(version string) (out []int) {
		for _, part := range strings.Split(version, ".") {
			n, _ := strconv.Atoi(part)
			out = append(out, n)
		}
		return out
	}
	return slices.Compare(numbers(a), numbers(b)) > 0
}

func readGolden(dir fs.FS) ([]*recording, error) {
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
	var out []*recording
	for _, state := range index.States {
		fill := func(text string, escape func(string) string) string {
			for name, value := range state.Params {
				text = strings.ReplaceAll(text, "{"+name+"}", escape(fmt.Sprint(value)))
			}
			return text
		}
		same := func(text string) string { return text }
		for _, op := range state.Operations {
			r := &recording{state: state.Name, operation: op.OperationID, method: op.Method, status: op.Status,
				template: op.Path, path: fill(op.Path, url.PathEscape), query: url.Values{}, headers: map[string]string{}}
			for name, value := range op.Query {
				list, ok := value.([]any)
				if !ok {
					list = []any{value}
				}
				for _, one := range list {
					r.query.Add(name, fill(fmt.Sprint(one), same))
				}
			}
			for name, value := range op.Headers {
				r.headers[strings.ToLower(name)] = fill(value, same)
			}
			r.body = walk(op.Body, func(text string) string { return fill(text, same) })
			if op.File != "" {
				if r.answer, err = fs.ReadFile(dir, path.Clean(op.File)); err != nil {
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

// find is the recording that answers the request, or nil. Of several the one
// with the same path wins, then the same state, then the same query.
func (s *service) find(method, path, state string, query url.Values) *recording {
	var best *recording
	most := -1
	for _, r := range s.recordings {
		if r.method != method || !r.ok() {
			continue
		}
		points := 0
		switch {
		case r.path == path:
			points = 4
		case !fits(r.template, path):
			continue
		}
		if r.state == state {
			points += 2
		}
		if r.query.Encode() == query.Encode() {
			points++
		}
		if points > most {
			best, most = r, points
		}
	}
	return best
}

// fits says whether the path is one of the template: /a/{id}/b.
func fits(template, path string) bool {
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
