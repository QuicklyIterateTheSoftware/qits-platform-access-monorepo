package network

import (
	"archive/tar"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The registry is a private app, and the Docker daemon never goes through the
// companion. So while a companion runs, qits fetches a new image itself, over
// the registry's HTTP API, and hands it to `docker load`.

const (
	ociIndex      = "application/vnd.oci.image.index.v1+json"
	ociManifest   = "application/vnd.oci.image.manifest.v1+json"
	accepted      = ociIndex + ", application/vnd.docker.distribution.manifest.list.v2+json, " + ociManifest + ", application/vnd.docker.distribution.manifest.v2+json"
	manifestLimit = 4 << 20
	mostRedirects = 5
)

var (
	digestForm = regexp.MustCompile(`^sha256:([0-9a-f]{64})$`)
	parameter  = regexp.MustCompile(`(\w+)="([^"]*)"`)
)

// source is one image at a registry. token is the session's; it goes to the
// registry's own host and nowhere else.
type source struct {
	client *http.Client
	base   *url.URL
	via    string    // the companion
	image  string    // registry.x/qits/name:version, for messages
	seen   io.Writer // gets each byte of a layer as well; nil is none
	token  string

	bearer   string // the registry's own token, once it gave one
	answered []string
}

type descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      *int64 `json:"size"`
	Platform  struct {
		OS           string `json:"os"`
		Architecture string `json:"architecture"`
		Variant      string `json:"variant"`
	} `json:"platform"`
}

type manifest struct {
	SchemaVersion int           `json:"schemaVersion"`
	MediaType     string        `json:"mediaType"`
	Manifests     *[]descriptor `json:"manifests"`
	Config        *descriptor   `json:"config"`
	Layers        []descriptor  `json:"layers"`

	raw    []byte
	digest string
}

// save fetches the image for the daemon's platform (os/arch) into the folder,
// and returns the archive for `docker load`.
func (r *source) save(ctx context.Context, say io.Writer, platform, dir string) (string, error) {
	path, version := splitImage(r.image)
	_, path, _ = strings.Cut(path, "/")
	chosen, err := r.manifest(ctx, path, version, "")
	if err != nil {
		return "", err
	}
	if chosen.Manifests != nil {
		entry, err := choose(*chosen.Manifests, platform, r.image)
		if err != nil {
			return "", err
		}
		if chosen, err = r.manifest(ctx, path, entry.Digest, entry.MediaType); err != nil {
			return "", err
		}
		if chosen.Manifests != nil {
			return "", failure.Failedf("The registry answered an index inside an index for %s.", r.image)
		}
	}
	if chosen.Config == nil || len(chosen.Layers) == 0 {
		return "", failure.Failedf("The registry answered no usable image manifest for %s (a config and its layers).", r.image)
	}
	blobs := append([]descriptor{*chosen.Config}, chosen.Layers...)
	total, word := int64(0), "layers"
	for _, blob := range blobs {
		if blob.Size != nil {
			total += *blob.Size
		}
	}
	if len(chosen.Layers) == 1 {
		word = "layer"
	}
	if r.seen != nil {
		r.seen = &tenths{say: say, size: total}
	}
	fmt.Fprintf(say, "fetching %s through the companion at %s: %d %s, %.1f MB\n", r.image, r.via, len(chosen.Layers), word, float64(total)/1e6)
	files := []string{strings.TrimPrefix(chosen.digest, "sha256:")}
	if err := os.WriteFile(filepath.Join(dir, files[0]), chosen.raw, 0o600); err != nil {
		return "", failure.Failedf("Cannot write %s: %v", filepath.Join(dir, files[0]), err)
	}
	for _, blob := range blobs {
		name, err := r.blob(ctx, path, blob, dir)
		if err != nil {
			return "", err
		}
		files = append(files, name)
	}
	archive := filepath.Join(dir, "image.tar")
	if err := write(archive, dir, r.image, version, chosen, files); err != nil {
		return "", failure.Failedf("Cannot write %s: %v", archive, err)
	}
	return archive, nil
}

func (r *source) manifest(ctx context.Context, path, reference, kind string) (*manifest, error) {
	at := r.base.JoinPath("/v2/", path, "manifests", reference)
	response, err := r.get(ctx, at, accepted)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, manifestLimit+1))
	if err != nil {
		return nil, transport(at, err)
	}
	if len(raw) > manifestLimit {
		return nil, failure.Failedf("The registry answered a manifest for %s larger than %d bytes.", r.image, manifestLimit)
	}
	m := manifest{raw: raw, digest: fmt.Sprintf("sha256:%x", sha256.Sum256(raw))}
	if strings.HasPrefix(reference, "sha256:") && reference != m.digest {
		return nil, failure.Failedf("The registry answered manifest %s of %s with other content (sha256 %s); refused.", safetext.Line(reference), r.image, m.digest)
	}
	if json.Unmarshal(raw, &m) != nil {
		return nil, failure.Failedf("The registry answered a manifest for %s that is not JSON.", r.image)
	}
	if m.SchemaVersion != 2 {
		return nil, failure.Failedf("The registry answered a manifest for %s of schema %d; only schema 2 is read.", r.image, m.SchemaVersion)
	}
	if m.MediaType == "" {
		m.MediaType, _, _ = strings.Cut(response.Header.Get("Content-Type"), ";")
		m.MediaType = strings.TrimSpace(m.MediaType)
	}
	if m.MediaType == "" {
		m.MediaType = kind
	}
	if m.MediaType == "" {
		m.MediaType = ociManifest
	}
	return &m, nil
}

// choose is the entry for the daemon's platform: of several, the one with the
// usual variant of the architecture, else one without a variant.
func choose(entries []descriptor, platform, image string) (descriptor, error) {
	parts := append(strings.Split(strings.ToLower(strings.TrimSpace(platform)), "/"), "", "", "")
	system, arch, variant := parts[0], parts[1], parts[2]
	if variant == "" {
		variant = map[string]string{"arm64": "v8", "arm": "v7"}[arch]
	}
	var fitting []descriptor
	var offered []string
	for _, entry := range entries {
		p := entry.Platform
		if p.OS == "" || p.OS == "unknown" { // an attestation, no image
			continue
		}
		name := p.OS + "/" + p.Architecture
		if p.OS == system && p.Architecture == arch {
			fitting = append(fitting, entry)
		}
		if p.Variant != "" {
			name += "/" + p.Variant
		}
		offered = append(offered, name)
	}
	if len(fitting) == 0 {
		what := "no platform"
		if len(offered) > 0 {
			what = safetext.Line(strings.Join(offered, ", "))
		}
		return descriptor{}, failure.Failedf("The registry offers %s for %s, none of them this Docker's %s/%s.", image, what, system, arch)
	}
	for _, wanted := range []string{variant, ""} {
		if i := slices.IndexFunc(fitting, func(d descriptor) bool { return d.Platform.Variant == wanted }); i >= 0 {
			return fitting[i], nil
		}
	}
	return fitting[0], nil
}

// blob streams one blob to a file named by its digest, and checks both.
func (r *source) blob(ctx context.Context, path string, d descriptor, dir string) (string, error) {
	found := digestForm.FindStringSubmatch(d.Digest)
	if found == nil || d.Size == nil || *d.Size < 0 {
		return "", failure.Failedf("The manifest of %s names a blob this command cannot check: %s (only sha256 with a size).", r.image, safetext.Line(d.Digest))
	}
	at := r.base.JoinPath("/v2/", path, "blobs", d.Digest)
	response, err := r.get(ctx, at, "")
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	file, err := os.OpenFile(filepath.Join(dir, found[1]), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", failure.Failedf("Cannot write %s: %v", filepath.Join(dir, found[1]), err)
	}
	defer file.Close()
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, digest, cmp.Or(r.seen, io.Discard)), io.LimitReader(response.Body, *d.Size+1))
	switch got := hex.EncodeToString(digest.Sum(nil)); {
	case err != nil:
		return "", transport(at, err)
	case n > *d.Size:
		return "", failure.Failedf("Blob %s of %s is larger than the %d bytes its manifest names; refused.", d.Digest, r.image, *d.Size)
	case n < *d.Size:
		return "", failure.Failedf("Blob %s of %s is %d bytes, not the %d its manifest names; refused.", d.Digest, r.image, n, *d.Size)
	case got != found[1]:
		return "", failure.Failedf("Blob %s of %s arrived with sha256:%s; refused.", d.Digest, r.image, got)
	}
	if err := file.Close(); err != nil {
		return "", failure.Failedf("Cannot write %s: %v", file.Name(), err)
	}
	return found[1], nil
}

// get follows redirects by hand, for the token must not leave the host, and
// answers each challenge of the registry once.
func (r *source) get(ctx context.Context, at *url.URL, accept string) (*http.Response, error) {
	start := at
	for hops := 0; hops <= mostRedirects; {
		token := r.token
		if r.bearer != "" {
			token = r.bearer
		}
		response, err := r.send(ctx, at, accept, token)
		if err != nil {
			return nil, err
		}
		switch status := response.StatusCode; {
		case status == http.StatusOK:
			return response, nil
		case status == http.StatusUnauthorized && r.own(at):
			response.Body.Close()
			challenge := response.Header.Get("WWW-Authenticate")
			if slices.Contains(r.answered, challenge) {
				return nil, r.refused(status)
			}
			r.answered = append(r.answered, challenge)
			if err := r.answer(ctx, challenge); err != nil {
				return nil, err
			}
		case status == http.StatusForbidden, status == http.StatusUnauthorized:
			response.Body.Close()
			return nil, r.refused(status)
		case status >= 300 && status < 400 && status != http.StatusNotModified:
			response.Body.Close()
			next, err := at.Parse(response.Header.Get("Location"))
			if err != nil || response.Header.Get("Location") == "" {
				return nil, failure.Failedf("GET %s answered HTTP %d with no Location.", at, status)
			}
			at = next
			hops++
		default:
			said := excerpt(response)
			response.Body.Close()
			return nil, failure.Failedf("GET %s answered HTTP %d%s", at, status, said)
		}
	}
	return nil, failure.Failedf("GET %s redirected more than %d times.", start, mostRedirects)
}

func (r *source) send(ctx context.Context, at *url.URL, accept, token string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return nil, transport(at, err)
	}
	request.Header.Set("User-Agent", "qits-network-access")
	if accept != "" {
		request.Header.Set("Accept", accept)
	}
	if r.own(at) && token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := r.client.Do(request)
	if err != nil {
		return nil, transport(at, err)
	}
	return response, nil
}

// own says whether the address is on the registry's host, spoken to in its way.
func (r *source) own(at *url.URL) bool {
	port := func(u *url.URL) string {
		if u.Port() == "" {
			return map[string]string{"http": "80", "https": "443"}[strings.ToLower(u.Scheme)]
		}
		return u.Port()
	}
	return strings.EqualFold(at.Scheme, r.base.Scheme) && strings.EqualFold(at.Hostname(), r.base.Hostname()) && port(at) == port(r.base)
}

// answer asks the realm of the challenge for a registry token, with the
// session's.
func (r *source) answer(ctx context.Context, challenge string) error {
	if len(challenge) < 7 || !strings.EqualFold(challenge[:7], "bearer ") {
		return r.refused(http.StatusUnauthorized)
	}
	realm, query := "", ""
	for _, found := range parameter.FindAllStringSubmatch(challenge[7:], -1) {
		switch name := strings.ToLower(found[1]); name {
		case "realm":
			realm = found[2]
		case "service", "scope":
			query += "&" + name + "=" + url.QueryEscape(found[2])
		}
	}
	at, err := r.base.Parse(realm)
	if err != nil || strings.TrimSpace(realm) == "" {
		return r.refused(http.StatusUnauthorized)
	}
	if !r.own(at) {
		return failure.Failedf("The registry's token realm %s is not on %s; your session's token is not sent there.", safetext.Line(realm), r.base.Hostname())
	}
	at.RawQuery = strings.TrimPrefix(at.RawQuery+query, "&")
	response, err := r.send(ctx, at, "application/json", r.token)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch status := response.StatusCode; {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return r.refused(status)
	case status != http.StatusOK:
		return failure.Failedf("The registry's token realm answered HTTP %d%s", status, excerpt(response))
	}
	raw, _ := io.ReadAll(io.LimitReader(response.Body, manifestLimit))
	said, _ := answer.Parse(raw)
	if r.bearer = said.Text("token"); r.bearer == "" {
		r.bearer = said.Text("access_token")
	}
	if r.bearer == "" {
		return failure.Failedf("The registry's token realm answered no token.")
	}
	return nil
}

func (r *source) refused(status int) error {
	return &failure.Error{Exit: notReady, Message: fmt.Sprintf("The registry refused %s to your qits session (HTTP %d): run `qits login`, then `qits registry-login --configure`, and run `qits network-access up` again.", r.image, status)}
}

func transport(at *url.URL, err error) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		err = wrapped.Err
	}
	return failure.Failedf("GET %s through the companion failed: %s", at, safetext.Line(err.Error()))
}

func excerpt(response *http.Response) string {
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 300))
	if text := strings.TrimSpace(safetext.Line(string(raw))); text != "" {
		return ": " + text
	}
	return ""
}

// write makes an archive that both older and newer daemons read: `docker
// save`'s manifest.json, and an OCI layout. files are the manifest, the config
// and the layers.
func write(archive, dir, image, version string, m *manifest, files []string) error {
	out, err := os.OpenFile(archive, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	blobs := make([]string, len(files))
	for i, name := range files {
		blobs[i] = "blobs/sha256/" + name
	}
	index, err := json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": ociIndex, "manifests": []any{map[string]any{
		"mediaType": m.MediaType, "digest": m.digest, "size": len(m.raw),
		"annotations": map[string]string{"io.containerd.image.name": image, "org.opencontainers.image.ref.name": version}}}})
	if err != nil {
		return err
	}
	saved, err := json.Marshal([]any{map[string]any{"Config": blobs[1], "RepoTags": []string{image}, "Layers": blobs[2:]}})
	if err != nil {
		return err
	}
	to := tar.NewWriter(out)
	for _, text := range []struct {
		name    string
		content []byte
	}{{"oci-layout", []byte(`{"imageLayoutVersion":"1.0.0"}`)}, {"index.json", index}, {"manifest.json", saved}} {
		if err := to.WriteHeader(&tar.Header{Name: text.name, Mode: 0o644, Size: int64(len(text.content)), Format: tar.FormatUSTAR}); err != nil {
			return err
		}
		if _, err := to.Write(text.content); err != nil {
			return err
		}
	}
	for _, folder := range []string{"blobs/", "blobs/sha256/"} {
		if err := to.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: folder, Mode: 0o755, Format: tar.FormatUSTAR}); err != nil {
			return err
		}
	}
	for i, name := range files {
		if slices.Index(files, name) < i { // two equal layers
			continue
		}
		if err := add(to, blobs[i], filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	if err := to.Close(); err != nil {
		return err
	}
	return out.Close()
}

func add(to *tar.Writer, name, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if err := to.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: info.Size(), Format: tar.FormatUSTAR}); err != nil {
		return err
	}
	_, err = io.Copy(to, file)
	return err
}

// splitImage is the name and the tag of an image.
func splitImage(image string) (name, tag string) {
	at := strings.LastIndex(image, ":")
	if at <= strings.LastIndex(image, "/") {
		return image, ""
	}
	return image[:at], image[at+1:]
}

// fetch brings the image into Docker through the companion.
func (d docker) fetch(ctx context.Context, say io.Writer, r *source) error {
	platform, err := d.must(ctx, "", "version", "--format", "{{.Server.Os}}/{{.Server.Arch}}")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "qits-companion-image-") // 0700
	if err != nil {
		return failure.Failedf("Cannot make a scratch directory to fetch %s into: %v", r.image, err)
	}
	defer os.RemoveAll(dir)
	limited, cancel := context.WithTimeout(ctx, pullLimit)
	defer cancel()
	archive, err := r.save(limited, say, platform.Out, dir)
	if err != nil {
		if errors.Is(limited.Err(), context.DeadlineExceeded) {
			return failure.Failedf("Fetching %s through the companion did not finish within %d s and was stopped.", r.image, int(pullLimit.Seconds()))
		}
		return err
	}
	return d.load(ctx, archive, r.image, "the archive fetched through the companion")
}

// --- the public companion

// downloadLimit is the time for the whole download.
var downloadLimit = 15 * time.Minute

var (
	referenceForm = regexp.MustCompile(`^[A-Za-z0-9._/-]+(:[0-9]+)?(/[A-Za-z0-9._-]+)*:[A-Za-z0-9._-]+$`)
	digestText    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// public gets the newest companion from the platform's public host, for a
// machine that has not joined, and brings it into Docker. origin is
// https://public.qits.<domain>. Nobody asks for a login there, so what comes is
// held to the size and digest it was announced with. key is the download key
// both requests carry, "" for none.
func (d docker) public(ctx context.Context, client *http.Client, say io.Writer, origin, key string) (companion, error) {
	var none companion
	at := origin + "/artifacts/public/companion/latest.json"
	response, err := publicGet(ctx, client, at, key)
	if err != nil {
		return none, err
	}
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 16<<10))
	response.Body.Close()
	latest, err := answer.Parse(raw)
	if err != nil {
		return none, failure.Failedf("GET %s answered no JSON this command can read.", at)
	}
	image, digest, size := strings.TrimSpace(latest.Text("reference")), strings.ToLower(strings.TrimSpace(latest.Text("sha256"))), latest.Int("sizeBytes")
	if !referenceForm.MatchString(image) || strings.HasPrefix(image, "-") || !digestText.MatchString(digest) || size <= 0 {
		return none, failure.Failedf("GET %s answered no usable companion (a reference with its tag, a sha256 and a size).", at)
	}
	from, home := strings.TrimSpace(latest.Text("url")), response.Request.URL
	if from == "" {
		from = origin + "/artifacts/public/companion/latest"
	}
	if to, err := url.Parse(from); err != nil || !strings.EqualFold(to.Scheme, home.Scheme) || !strings.EqualFold(to.Host, home.Host) {
		return none, failure.Failedf("GET %s names a download on another host (%s); this command fetches the companion from %s only.", at, safetext.Line(from), home.Hostname())
	}
	c := companion{entrypoint: companionEntrypoint, user: companionUser}
	c.image, c.version = splitImage(image)
	if there, err := d.has(ctx, image); err != nil {
		return none, err
	} else if there {
		fmt.Fprintf(say, "companion %s is in Docker already\n", image)
		return c, nil
	}
	file, err := os.CreateTemp("", "qits-companion-*.tar") // 0600
	if err != nil {
		return none, failure.Failedf("Cannot make a temporary file to download the companion into: %v", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	fmt.Fprintf(say, "downloading the companion %s (%s) from %s\n", image, mib(size), from)
	limited, cancel := context.WithTimeout(ctx, downloadLimit)
	defer cancel()
	response, err = publicGet(limited, client, from, key)
	if err != nil {
		return none, err
	}
	defer response.Body.Close()
	sum, progress := sha256.New(), &tenths{say: say, size: size}
	n, err := io.Copy(io.MultiWriter(file, sum, progress), io.LimitReader(response.Body, size+1))
	got := hex.EncodeToString(sum.Sum(nil))
	switch {
	case errors.Is(limited.Err(), context.DeadlineExceeded):
		return none, failure.Failedf("Downloading the companion did not finish within %d min and was stopped.", int(downloadLimit.Minutes()))
	case err != nil:
		return none, failure.Failedf("Downloading the companion failed: %v", err)
	case n > size:
		return none, failure.Failedf("The companion download is larger than its announced %d bytes; nothing was loaded.", size)
	case n < size:
		return none, failure.Failedf("The companion download is %d bytes, not the announced %d; nothing was loaded.", n, size)
	case got != digest:
		return none, failure.Failedf("The downloaded companion does not match its sha256 (got %s, want %s); nothing was loaded.", got, digest)
	}
	fmt.Fprintf(say, "  100%% (%s)\n", mib(size))
	if err := file.Close(); err != nil {
		return none, failure.Failedf("Cannot write %s: %v", file.Name(), err)
	}
	if err := d.load(ctx, file.Name(), image, "the downloaded companion archive"); err != nil {
		return none, err
	}
	fmt.Fprintf(say, "companion %s loaded into Docker\n", image)
	return c, nil
}

func publicGet(ctx context.Context, client *http.Client, at, key string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return nil, failure.Usagef("'%s' is not a usable public address.", safetext.Line(at))
	}
	if key != "" {
		request.Header.Set(keyHeader, key)
	}
	response, err := keyed(client, key).Do(request)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return nil, failure.Failedf("Cannot reach or read %s: %v", at, err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, failure.Failedf("GET %s answered HTTP %d.", at, response.StatusCode)
	}
	return response, nil
}

// keyed is the client for a request with the download key: a redirect keeps
// the key only on the host it was sent to. Go would hand it to any other.
func keyed(client *http.Client, key string) *http.Client {
	if key == "" {
		return client
	}
	own := *client
	own.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if !strings.EqualFold(request.URL.Host, via[0].URL.Host) || request.URL.Scheme != via[0].URL.Scheme {
			request.Header.Del(keyHeader)
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(request, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &own
}

func mib(n int64) string { return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20)) }

// tenths says how far a download is.
type tenths struct {
	say        io.Writer
	size, done int64
	next       int64
	since      time.Time
}

func (t *tenths) Write(p []byte) (int, error) {
	if t.since.IsZero() {
		t.since = time.Now()
	}
	t.done += int64(len(p))
	for t.next = max(t.next, 1); t.next <= 9 && t.done*10 >= t.size*t.next; t.next++ {
		fmt.Fprintf(t.say, "  %d%% (%s of %s, %s/s)\n", t.next*10, mib(t.done), mib(t.size), mib(int64(float64(t.done)/max(time.Since(t.since).Seconds(), 0.001))))
	}
	return len(p), nil
}
