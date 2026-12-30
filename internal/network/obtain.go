package network

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

const registryAnswer = 30 * time.Second

var noLogin = regexp.MustCompile(`(?i)unauthorized|denied|authentication required|credentials required|\b401\b|no basic auth credentials`)

// bigLimit is the time for an image of a few GB.
var bigLimit = 3 * time.Hour

// Obtain brings a big image of the platform's registry into Docker and shows
// how far it is on say. Docker pulls it; where it cannot reach the registry,
// qits fetches it through the companion.
func Obtain(ctx context.Context, p *platform.Platform, say io.Writer, image string) error {
	d, err := dockerOf(p.Env)
	if err != nil {
		return err
	}
	// Docker draws its bars only on a terminal, so it gets that one itself.
	pull := exec.CommandContext(ctx, d.path, "pull", image)
	var said strings.Builder
	pull.Env, pull.Stdout, pull.Stderr = program.Environ(d.env), say, &said
	failed := pull.Run()
	if failed == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	words := program.Result{Err: said.String()}.Said()
	host, _, _ := strings.Cut(image, "/")
	switch via := p.Companion(host); {
	case noLogin.MatchString(words):
		return &failure.Error{Exit: notReady, Message: "The registry refused to pull " + image + ": run `qits registry-login --configure` so Docker gets its login from your qits session."}
	case via == "":
		return failure.Failedf("`docker pull %s` failed: %s", image, cmp.Or(words, failed.Error()))
	default:
		token, err := p.Bearer(ctx)
		if err != nil {
			return err
		}
		from := &source{client: p.HTTP(registryAnswer), base: &url.URL{Scheme: "https", Host: host}, via: via, image: image, token: token, seen: io.Discard}
		return d.fetchBig(ctx, say, from)
	}
}

// fetchBig is fetch with more time, and with its files on a disk: a temporary
// folder may be in memory.
func (d docker) fetchBig(ctx context.Context, say io.Writer, r *source) error {
	cache := d.env["XDG_CACHE_HOME"]
	if !filepath.IsAbs(cache) {
		cache = filepath.Join(d.env["HOME"], ".cache")
	}
	cache = filepath.Join(cache, "qits", "images")
	if err := private.Folder(cache); err != nil {
		return failure.Failedf("Cannot use %s: %v", cache, err)
	}
	version, err := d.must(ctx, "", "version", "--format", "{{.Server.Os}}/{{.Server.Arch}}")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(cache, "fetch-")
	if err != nil {
		return failure.Failedf("Cannot make a folder to fetch %s into: %v", r.image, err)
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, bigLimit)
	defer cancel()
	archive, err := r.save(ctx, say, version.Out, dir)
	if err != nil {
		return err
	}
	fmt.Fprintln(say, "loading the image into Docker")
	loaded, err := d.try(ctx, bigLimit, "", "load", "-i", archive)
	if err == nil && !loaded.OK() {
		err = failed([]string{"load", "-i", archive}, loaded)
	}
	return err
}
