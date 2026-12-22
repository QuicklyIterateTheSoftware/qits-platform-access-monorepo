package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/golden"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// madeUp is the token the two programs get. Only the tool itself has the real
// session, and it only reads with it.
const madeUp = "made-up-token"

// answer is what the fake says to a request.
type answer struct {
	status int
	body   []byte
	header map[string]string
}

// host is every service in one, for one run of one program. It writes down
// what it is asked.
type host struct {
	*httptest.Server
	services *services
	answer   func(app string, r *http.Request) answer

	mu       sync.Mutex
	requests []string
	wrong    []string // what makes the comparison worthless
}

func newHost(s *services, answers func(string, *http.Request) answer) *host {
	h := &host{services: s, answer: answers}
	h.Server = httptest.NewServer(h)
	return h
}

func (h *host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	app, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if app == "artifacts" {
		app = "registry"
	}
	if strings.HasSuffix(r.URL.Path, "/q/openapi") {
		h.serveSpec(w, r, app)
		return
	}
	if r.Header.Get("Authorization") == "" && strings.HasSuffix(r.URL.Path, "/q/health/ready") {
		w.WriteHeader(http.StatusNotFound) // another program waits for a service that had this port
		return
	}
	asked := h.describe(r)
	h.mu.Lock()
	h.requests = append(h.requests, asked)
	h.mu.Unlock()
	said := h.answer(app, r)
	for name, value := range said.header {
		w.Header().Set(name, value)
	}
	w.WriteHeader(said.status)
	_, _ = w.Write(said.body)
}

// serveSpec: Go names the version of its index. It counts as the current one,
// so a comparison does not change its commands midway.
func (h *host) serveSpec(w http.ResponseWriter, r *http.Request, app string) {
	if r.Header.Get("If-None-Match") != "" {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	known, err := h.services.get(app)
	if err != nil {
		h.fault("the spec of %s cannot be read: %v", app, err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	spec := known.spec
	if r.URL.Query().Get("format") == "json" {
		var doc any
		if err = yaml.Unmarshal(spec, &doc); err == nil {
			spec, err = json.Marshal(doc)
		}
		if err != nil {
			h.fault("the spec of %s cannot be written as JSON: %v", app, err)
		}
	}
	_, _ = w.Write(spec)
}

func (h *host) fault(format string, args ...any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.wrong = append(h.wrong, fmt.Sprintf(format, args...))
}

// plain are the headers that say nothing about the call.
var plain = []string{"Accept", "Accept-Encoding", "Authorization", "Connection", "Content-Length", "Http2-Settings", "Sec-Websocket-Key",
	"Sec-Websocket-Version", "Upgrade", "User-Agent"}

// describe is the request in one form: method, path, sorted query, the other
// headers, and the body with sorted fields.
func (h *host) describe(r *http.Request) string {
	raw, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(strings.NewReader(string(raw)))
	parts := strings.Split(r.URL.EscapedPath(), "/")
	for i, part := range parts {
		if text, err := url.PathUnescape(part); err == nil {
			parts[i] = url.PathEscape(text)
		}
	}
	text := r.Method + " " + strings.Join(parts, "/")
	if query := r.URL.Query(); len(query) > 0 {
		text += "?" + query.Encode()
	}
	for _, name := range slices.Sorted(maps.Keys(r.Header)) {
		if !slices.Contains(plain, name) && (name != "Content-Type" || len(raw) > 0) {
			text += " " + name + ": " + strings.Join(r.Header[name], ", ")
		}
	}
	if r.Header.Get("Authorization") != "Bearer "+madeUp {
		text += " WITHOUT THE CALLER'S TOKEN"
	}
	if len(raw) > 0 {
		var value any
		if json.Unmarshal(raw, &value) == nil {
			raw, _ = json.Marshal(value)
		}
		text += " " + string(raw)
	}
	return text
}

// fake answers from the golden masters: the command's own operation with own,
// every other with a recorded success. Without a recording the run is worth
// nothing, and says so.
func fake(s *services, method, template string, own *answer, state string) *host {
	var h *host
	h = newHost(s, func(app string, r *http.Request) answer {
		if own != nil && r.Method == method && golden.Fits(template, r.URL.EscapedPath()) {
			return *own
		}
		known, err := s.get(app)
		if err != nil {
			h.fault("no fake of %s: %v", app, err)
			return answer{status: http.StatusNotImplemented}
		}
		if found := golden.Find(known.recordings, r.Method, r.URL.EscapedPath(), state, r.URL.Query()); found != nil {
			return replayed(found)
		}
		h.fault("no golden master answers %s %s", r.Method, r.URL.EscapedPath())
		return answer{status: http.StatusNotImplemented}
	})
	return h
}

func replayed(r *golden.Recording) answer {
	return answer{status: r.Status, body: r.Answer, header: map[string]string{"Content-Type": "application/json"}}
}

// live passes reads on to the platform, with the real session, and nothing
// else. The programs know neither the platform's address nor the session.
func live(s *services) *host {
	var h *host
	h = newHost(s, func(app string, r *http.Request) answer {
		if r.Method != http.MethodGet || r.Header.Get("Upgrade") == "websocket" {
			h.fault("a live comparison only reads, and this is a %s of %s", r.Method, r.URL.Path)
			return answer{status: http.StatusForbidden}
		}
		request := platform.Request{App: app, Method: http.MethodGet, Path: r.RequestURI, Header: http.Header{}}
		if accept := r.Header.Get("Accept"); accept != "" {
			request.Header.Set("Accept", accept)
		}
		response, err := s.platform.Send(r.Context(), request)
		for again := 0; err != nil && again < 2; again++ { // a full run makes many calls at once
			time.Sleep(time.Second)
			response, err = s.platform.Send(r.Context(), request)
		}
		if err != nil {
			h.fault("%s cannot be read: %v", app, err)
			return answer{status: http.StatusBadGateway}
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			h.fault("the answer of %s ended early", app)
		}
		return answer{status: response.StatusCode, body: body, header: map[string]string{"Content-Type": response.Header.Get("Content-Type")}}
	})
	return h
}
