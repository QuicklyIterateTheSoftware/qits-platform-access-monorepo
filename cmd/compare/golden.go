package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/golden"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// service is what the fake knows of one service: its recordings and its spec.
type service struct {
	recordings []*golden.Recording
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
		if out.recordings, err = golden.Read(os.DirFS(filepath.Join(dir, "golden-masters"))); err != nil {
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
func (s *services) published(names ...string) ([]*golden.Recording, error) {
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
	folder, err := fs.Sub(packed, "golden-masters")
	if err != nil {
		return nil, err
	}
	return golden.Read(folder)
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
