package testkit

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Registry is qits-artifacts with one released qits.
type Registry struct {
	*httptest.Server
	Release

	mu    sync.Mutex
	calls []string
}

// Release is what the registry serves.
type Release struct {
	Latest string
	File   []byte
	// Digest and Size are announced in place of the true ones, when set.
	Digest string
	Size   int
	// Cut ends the download after half of it.
	Cut bool
	// List and Get answer in place of the registry, when set.
	List, Get http.HandlerFunc
	// ExtraDaemons optionally serves additional daemon artifacts (e.g.
	// qits-tray-windows-amd64) alongside qits-platform-access-cli.
	ExtraDaemons map[string]*Release
}

// Set changes what is served. A test whose client is another process needs it.
func (r *Registry) Set(change func(*Release)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(&r.Release)
}

func NewRegistry(t *testing.T, latest string, file []byte) *Registry {
	r := &Registry{Release: Release{Latest: latest, File: file}}
	r.Server = httptest.NewServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.Close)
	return r
}

func (r *Registry) serve(w http.ResponseWriter, q *http.Request) {
	r.mu.Lock()
	if strings.Contains(q.URL.Path, "/daemons/") {
		r.calls = append(r.calls, q.Method)
	}
	now := r.Release
	r.mu.Unlock()
	if q.Header.Get("Authorization") != "Bearer access-0" {
		w.WriteHeader(401)
		return
	}
	switch q.URL.Path {
	case "/artifacts/api/repositories/daemons/daemons":
		if now.List != nil {
			now.List(w, q)
			return
		}
		var b strings.Builder
		fmt.Fprintf(&b, `{"daemons":[{"name":"qits-ci-daemon","latestVersion":"2099.1.1"},{"name":"qits-platform-access-cli","latestVersion":%q,"versions":[]}`, now.Latest)
		for name, extra := range now.ExtraDaemons {
			if extra != nil {
				fmt.Fprintf(&b, `,{"name":%q,"latestVersion":%q,"versions":[]}`, name, extra.Latest)
			}
		}
		b.WriteString(`]}`)
		fmt.Fprint(w, b.String())
	case "/artifacts/daemons/qits-platform-access-cli/" + now.Latest:
		serveDaemonFile(w, q, &now)
	default:
		for name, extra := range now.ExtraDaemons {
			if extra != nil && q.URL.Path == "/artifacts/daemons/"+name+"/"+extra.Latest {
				serveDaemonFile(w, q, extra)
				return
			}
		}
		w.WriteHeader(404)
	}
}

func serveDaemonFile(w http.ResponseWriter, q *http.Request, rel *Release) {
	if q.Method == http.MethodGet && rel.Get != nil {
		rel.Get(w, q)
		return
	}
	size, digest := len(rel.File), fmt.Sprintf("sha256:%x", sha256.Sum256(rel.File))
	if q.Method == http.MethodHead {
		if rel.Size != 0 {
			size = rel.Size
		}
		if rel.Digest != "" {
			digest = rel.Digest
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(size))
	w.Header().Set("Docker-Content-Digest", digest)
	if q.Method == http.MethodGet {
		if rel.Cut {
			w.Write(rel.File[:size/2])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Write(rel.File)
	}
}

// Calls are the methods of the calls for daemons since the last time.
func (r *Registry) Calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := slices.Clone(r.calls)
	r.calls = nil
	return calls
}
