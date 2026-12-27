package network

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func sum(text string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text))) }

// store is a registry with one image, whose blobs come from another host.
type store struct {
	*httptest.Server
	t      *testing.T
	blobs  *httptest.Server
	files  map[string]string // path to content
	realm  string
	status int
}

func newStore(t *testing.T) *store {
	s := &store{t: t, files: map[string]string{}}
	s.Server = httptest.NewServer(s)
	s.realm = s.URL + "/token"
	s.blobs = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the token left the registry")
		}
		io.WriteString(w, s.files[r.URL.Path])
	}))
	t.Cleanup(s.Close)
	t.Cleanup(s.blobs.Close)
	layer, config := "layer", "{}"
	s.files["/blobs/"+sum(layer)], s.files["/blobs/"+sum(config)] = layer, config
	manifest := fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"digest":%q,"size":2},"layers":[{"digest":%q,"size":5},{"digest":%[3]q,"size":5}]}`, ociManifest, sum(config), sum(layer))
	s.files["/manifests/"+sum(manifest)] = manifest
	s.files["/manifests/1"] = fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"digest":"x","platform":{"os":"unknown"}},{"digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"digest":"y","platform":{"os":"linux","architecture":"arm64","variant":"v8"}}]}`, sum(manifest))
	return s
}

func (s *store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("Authorization")
	if r.URL.Path == "/token" {
		if token != "Bearer session" || r.URL.RawQuery != "service=reg&scope=repository%3Aqits%2Fcompanion%3Apull" {
			s.t.Error(token, r.URL.RawQuery)
		}
		io.WriteString(w, `{"token":"registry"}`)
		return
	}
	if s.status != 0 {
		w.WriteHeader(s.status)
		return
	}
	if token != "Bearer registry" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="`+s.realm+`",service="reg",scope="repository:qits/companion:pull"`)
		w.WriteHeader(401)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v2/qits/companion")
	if strings.HasPrefix(path, "/blobs/") {
		http.Redirect(w, r, s.blobs.URL+path, http.StatusTemporaryRedirect)
		return
	}
	io.WriteString(w, s.files[path])
}

func (s *store) source() *source {
	base, _ := url.Parse(s.URL)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &source{client: client, base: base, via: "http://companion", image: base.Host + "/qits/companion:1", token: "session"}
}

// fakeDocker writes down its arguments and answers by the word after them.
func fakeDocker(t *testing.T, script string) (docker, func() string) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\necho \"$*\" >> "+dir+"/log\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := dockerOf(platform.Env{"PATH": dir + ":/usr/bin:/bin"})
	if err != nil {
		t.Fatal(err)
	}
	return d, func() string { raw, _ := os.ReadFile(dir + "/log"); return string(raw) }
}

func TestFetch(t *testing.T) {
	s, kept := newStore(t), filepath.Join(t.TempDir(), "kept.tar")
	d, log := fakeDocker(t, "case $1 in version) echo linux/amd64;; load) cp \"$3\" "+kept+";; esac\n")
	var say strings.Builder
	source := s.source()
	if err := d.fetch(context.Background(), &say, source); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(say.String(), "through the companion at http://companion: 2 layers, 0.0 MB") || !strings.Contains(log(), "image inspect "+source.image) {
		t.Error(say.String(), log())
	}
	file, err := os.Open(kept)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for in := tar.NewReader(file); ; {
		header, err := in.Next()
		if err != nil {
			break
		}
		content, _ := io.ReadAll(in)
		files[header.Name] = string(content)
	}
	blob := func(text string) string { return "blobs/sha256/" + strings.TrimPrefix(sum(text), "sha256:") }
	if len(files) != 8 || files[blob("layer")] != "layer" || files[blob("{}")] != "{}" ||
		!strings.Contains(files["manifest.json"], `"RepoTags":["`+source.image+`"]`) || !strings.Contains(files["index.json"], `"org.opencontainers.image.ref.name":"1"`) {
		t.Error(files)
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "qits-companion-image-*")); len(left) > 0 {
		t.Error("left behind:", left)
	}
}

func TestFetchRefuses(t *testing.T) {
	index := newStore(t).files["/manifests/1"]
	real := index[strings.Index(index, "sha256:"):][:71]
	for want, change := range map[string]func(*store){
		"with other content":         func(s *store) { s.files["/manifests/"+real] += " " },
		"arrived with sha256":        func(s *store) { s.files["/blobs/"+sum("layer")] = "laYer" },
		"larger than the 5 bytes":    func(s *store) { s.files["/blobs/"+sum("layer")] = "layers" },
		"is 1 bytes, not the 5":      func(s *store) { s.files["/blobs/"+sum("layer")] = "l" },
		"none of them this Docker's": func(s *store) { s.files["/manifests/1"] = strings.ReplaceAll(index, "linux", "windows") },
		"not JSON":                   func(s *store) { s.files["/manifests/1"] = "<html>" },
		"only schema 2":              func(s *store) { s.files["/manifests/1"] = `{"schemaVersion":1}` },
		"no usable image manifest":   func(s *store) { s.files["/manifests/1"] = `{"schemaVersion":2}` },
		"cannot check": func(s *store) {
			s.files["/manifests/1"] = `{"schemaVersion":2,"config":{"digest":"md5:1","size":1},"layers":[{}]}`
		},
		"is not sent there": func(s *store) { s.realm = "https://evil.example/token" },
		"HTTP 403":          func(s *store) { s.status = 403 },
		"answered HTTP 500": func(s *store) { s.status = 500 },
		"with no Location":  func(s *store) { s.status = 302 },
	} {
		s := newStore(t)
		change(s)
		d, log := fakeDocker(t, "case $1 in version) echo linux/amd64;; esac\n")
		err := d.fetch(context.Background(), io.Discard, s.source())
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "session\"") || strings.Contains(log(), "load") {
			t.Errorf("%s: %v\n%s", want, err, log())
		}
		var refused *failure.Error
		if errors.As(err, &refused) && (refused.Exit == notReady) != (want == "HTTP 403") {
			t.Error(want, refused.Exit)
		}
	}
}

// A docker that never ends is stopped at its limit. One that ends has its own
// answer, however slow the machine is: only what waits in vain has a short
// limit here (qits-5537).
func TestDockerIsSlowOrSilent(t *testing.T) {
	silent, _ := fakeDocker(t, "exec tail -f /dev/null\n")
	if _, err := silent.try(t.Context(), time.Second, "", "pull", "x"); err == nil || err.Error() != "`docker pull x` did not finish within 1 s and was stopped." {
		t.Error(err)
	}
	ends, _ := fakeDocker(t, "[ $1 = load ]\n")
	if err := ends.load(t.Context(), "a.tar", "x:1", "the archive"); err == nil || !strings.Contains(err.Error(), "does not find x:1") {
		t.Error(err)
	}
}

func TestLabels(t *testing.T) {
	for host, want := range map[string]string{"Desk_Top.lan": "desk-top", "--": "workstation", "": "workstation", "a.b": "a", strings.Repeat("x", 70): strings.Repeat("x", 63)} {
		if got := labelOf(host); got != want {
			t.Error(host, got)
		}
	}
}

func TestChoose(t *testing.T) {
	entry := func(variant string) descriptor {
		d := descriptor{Digest: variant}
		d.Platform.OS, d.Platform.Architecture, d.Platform.Variant = "linux", "arm64", variant
		return d
	}
	for _, c := range []struct {
		platform, want string
		entries        []descriptor
	}{
		{"linux/arm64\n", "v8", []descriptor{entry("v9"), entry(""), entry("v8")}},
		{"linux/arm64/v9", "v9", []descriptor{entry("v8"), entry("v9")}},
		{"linux/arm64", "", []descriptor{entry("v9"), entry("")}},
		{"linux/arm64", "v7", []descriptor{entry("v7")}},
	} {
		if got, err := choose(c.entries, c.platform, "x"); err != nil || got.Digest != c.want {
			t.Error(c.platform, got.Digest, err)
		}
	}
	if _, err := choose(nil, "linux/arm64", "x"); err == nil || !strings.Contains(err.Error(), "for no platform") {
		t.Error(err)
	}
}

// The download key follows a redirect on its own host only (qits-5197).
func TestKeyStaysOnItsHost(t *testing.T) {
	got := map[string]string{}
	record := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			got[name+" "+r.URL.Path] = r.Header.Get(keyHeader)
			if to := r.URL.Query().Get("to"); to != "" {
				http.Redirect(w, r, to, http.StatusFound)
			}
		}
	}
	other := httptest.NewServer(record("other"))
	defer other.Close()
	home := httptest.NewServer(record("home"))
	defer home.Close()
	at := home.URL + "/a?to=" + url.QueryEscape(home.URL+"/b?to="+url.QueryEscape(other.URL+"/c"))
	response, err := publicGet(context.Background(), http.DefaultClient, at, "the-key")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if want := map[string]string{"home /a": "the-key", "home /b": "the-key", "other /c": ""}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the key went %v, want %v", got, want)
	}
	if response, err = publicGet(context.Background(), http.DefaultClient, home.URL+"/d", ""); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if key, sent := got["home /d"]; !sent || key != "" {
		t.Errorf("without a key it sent %q", key)
	}
}
