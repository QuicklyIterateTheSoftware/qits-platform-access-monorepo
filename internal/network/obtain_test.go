package network

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

const bigImage = "registry.test/qits/workspace:1"

func TestObtain(t *testing.T) {
	d, log := fakeDocker(t, "case $1 in pull) echo a bar;; esac\n")
	var say strings.Builder
	p := &platform.Platform{Env: platform.Env{"PATH": d.env["PATH"], "HOME": t.TempDir(), "QITS_TOKEN": "made-up"}}
	if err := Obtain(t.Context(), p, &say, bigImage); err != nil || !strings.Contains(say.String(), "a bar") || strings.TrimSpace(log()) != "pull "+bigImage {
		t.Error(err, say.String(), log())
	}

	for script, want := range map[string]string{
		"echo 'no basic auth credentials' >&2; exit 1": "qits registry-login --configure",
		"echo 'manifest unknown' >&2; exit 1":          "manifest unknown",
		"exit 1":                                       "exit status 1",
	} {
		d, _ = fakeDocker(t, script+"\n")
		p.Env["PATH"] = d.env["PATH"]
		if err := Obtain(t.Context(), p, &say, bigImage); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(script, err)
		}
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Obtain(ended, p, &say, bigImage); err != context.Canceled {
		t.Error(err)
	}
	p.Env["PATH"] = t.TempDir()
	if err := Obtain(t.Context(), p, &say, bigImage); err == nil || !strings.Contains(err.Error(), "no docker on PATH") {
		t.Error(err)
	}
}

// A big image is kept on a disk while it is fetched, and not after that.
func TestFetchBig(t *testing.T) {
	s, cache := newStore(t), t.TempDir()
	d, log := fakeDocker(t, "case $1 in version) echo linux/amd64;; esac\n")
	d.env["XDG_CACHE_HOME"] = cache
	var say strings.Builder
	if err := d.fetchBig(t.Context(), &say, s.source()); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(cache, "qits", "images")
	if !strings.Contains(log(), "load -i "+folder) || !strings.Contains(say.String(), "2 layers") {
		t.Error(log(), say.String())
	}
	if left, err := os.ReadDir(folder); err != nil || len(left) > 0 {
		t.Error(left, err)
	}

	d, _ = fakeDocker(t, "case $1 in version) echo linux/amd64;; load) echo no space >&2; exit 1;; esac\n")
	d.env["HOME"] = t.TempDir()
	delete(d.env, "XDG_CACHE_HOME")
	if err := d.fetchBig(t.Context(), &say, s.source()); err == nil || !strings.Contains(err.Error(), "no space") {
		t.Error(err)
	}
	s.status = 500
	if err := d.fetchBig(t.Context(), &say, s.source()); err == nil {
		t.Error("the registry is broken")
	}
}
