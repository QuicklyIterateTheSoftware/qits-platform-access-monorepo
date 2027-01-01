package index

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

const (
	// TTL: a part older than this is refreshed in the background.
	TTL       = 10 * time.Minute
	specLimit = 16 << 20
)

// Store holds the shipped index and the cache over it.
type Store struct {
	Platform *platform.Platform
	Shipped  Index
	// Dir is the cache folder; "" is no cache.
	Dir string
}

// cached is a file of the cache. The time of the last check is the file's.
type cached struct {
	Format int `json:"format"`
	// Base is the address the part came from: another platform, or a test's
	// service, has a file of its own.
	Base      string    `json:"base"`
	FetchedAt time.Time `json:"fetchedAt"`
	Part      Part      `json:"part"`
}

func (s *Store) file(service, base string) string {
	sum := sha256.Sum256([]byte(base))
	return filepath.Join(s.Dir, fmt.Sprintf("%s-%x.json", service, sum[:6]))
}

// Parts are the services' parts: the shipped ones, replaced by newer ones
// from the cache. It uses no network.
func (s *Store) Parts() []Part {
	parts := slices.Clone(s.Shipped.Services)
	if s.Dir == "" {
		return parts
	}
	files, _ := filepath.Glob(filepath.Join(s.Dir, "*.json"))
	for _, file := range files {
		c, _ := readCached(file)
		if c == nil || !c.FetchedAt.After(s.Shipped.MadeAt) {
			continue
		}
		if base, err := s.Platform.Base(c.Part.Service); err != nil || base != c.Base {
			continue
		}
		if i := indexOf(parts, c.Part.Service); i >= 0 {
			parts[i] = c.Part
		} else {
			parts = append(parts, c.Part)
		}
	}
	return parts
}

func indexOf(parts []Part, service string) int {
	return slices.IndexFunc(parts, func(p Part) bool { return p.Service == service })
}

func readCached(file string) (*cached, os.FileInfo) {
	raw, info, err := private.Read(file)
	if err != nil {
		return nil, nil
	}
	var c cached
	if json.Unmarshal(raw, &c) != nil || c.Format != Format {
		return nil, nil
	}
	return &c, info
}

func (s *Store) part(service string) Part {
	parts := s.Parts()
	if i := indexOf(parts, service); i >= 0 {
		return parts[i]
	}
	return Part{Service: service}
}

// Due says whether the part's last check is older than TTL, and marks it as
// checked now, so that one command starts one refresh. Without a cache that
// can be written nothing is due.
func (s *Store) Due(service string) bool {
	base, err := s.Platform.Base(service)
	if s.Dir == "" || err != nil {
		return false
	}
	file := s.file(service, base)
	now := time.Now()
	if c, info := readCached(file); c != nil {
		age := now.Sub(info.ModTime())
		return (age > TTL || age < 0) && os.Chtimes(file, now, now) == nil
	}
	// No FetchedAt: the shipped part stays the newer one.
	return s.write(cached{Format: Format, Base: base, Part: s.part(service)}) == nil
}

func (s *Store) write(c cached) error {
	raw, err := json.Marshal(c)
	if err == nil {
		err = private.Own(s.Dir)
	}
	if err != nil {
		return err
	}
	return private.Write(s.file(c.Part.Service, c.Base), raw)
}

// Refresh asks the service for its spec, and keeps the part it makes.
func (s *Store) Refresh(ctx context.Context, service string) (Part, []string, error) {
	base, err := s.Platform.Base(service)
	if err != nil {
		return Part{}, nil, err
	}
	old := s.part(service)
	part, problems, err := Fetch(ctx, s.Platform, service, old.ETag)
	if err != nil {
		return old, nil, err
	}
	if part == nil { // not changed
		part = &old
	}
	if s.Dir != "" {
		// Without a cache the part still serves this process.
		_ = s.write(cached{Format: Format, Base: base, FetchedAt: time.Now(), Part: *part})
	}
	return *part, problems, nil
}

// Fetch reads a service's spec; nil when it still has this etag.
func Fetch(ctx context.Context, p *platform.Platform, service, etag string) (*Part, []string, error) {
	header := http.Header{}
	if etag != "" {
		header.Set("If-None-Match", etag)
	}
	response, err := p.Do(ctx, platform.Request{
		App: service, Method: http.MethodGet, Path: "/" + platform.Prefix(service) + "/q/openapi", Header: header})
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == http.StatusNotModified {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, specLimit))
	if err != nil {
		return nil, nil, err
	}
	part, problems, err := FromSpec(service, raw)
	part.ETag = response.Header.Get("ETag")
	return &part, problems, err
}

// RefreshAll refreshes every service at once and returns the parts then
// known. A service that does not answer in time keeps its part.
func (s *Store) RefreshAll(ctx context.Context) []Part {
	services, _ := Services(ctx, s.Platform) // else the known ones
	parts := s.Parts()
	for _, part := range parts {
		services = append(services, part.Service)
	}
	slices.Sort(services)
	services = slices.Compact(services)
	fresh := make([]Part, len(services))
	var wait sync.WaitGroup
	for i, service := range services {
		wait.Go(func() { fresh[i], _, _ = s.Refresh(ctx, service) })
	}
	wait.Wait()
	for i, service := range services {
		if fresh[i].Service == "" {
			fresh[i] = Part{Service: service}
		}
	}
	return fresh
}

// Services are the platform's private apps, as qits-dns lists them. The door
// takes qits:admin, qits:agent or qits:system.
func Services(ctx context.Context, p *platform.Platform) ([]string, error) {
	response, err := p.Do(ctx, platform.Request{App: "dns", Method: http.MethodGet, Path: "/dns/api/records"})
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var records []struct {
		Name        string
		Exposure    string
		Application *string
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, specLimit)).Decode(&records); err != nil {
		return nil, fmt.Errorf("the DNS records cannot be read: %w", err)
	}
	var services []string
	for _, r := range records {
		app, ok := strings.CutSuffix(r.Name, ".qits")
		if r.Name == platform.Nodes { // its host is nodes.<domain>
			app, ok = r.Name, true
		}
		// The public host never gets a token; network-access (qits-4989) and system (qits-5346) are retired,
		// and postgres is a TCP database rather than an HTTP service.
		if ok && r.Exposure == "private" && r.Application != nil && !strings.ContainsAny(app, "./") && app != "network-access" && app != "system" && app != "postgres" {
			services = append(services, app)
		}
	}
	return services, nil
}
