package images

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const stored = `{"id":"i-1","projectId":"p-1","projectSlug":"qits","label":"shot.png","mimeType":"image/png","size":4,` +
	`"url":"https://projects.qits.example.test/projects/api/images/i-1/content","markdown":"![shot.png](https://projects.qits.example.test/projects/api/images/i-1/content)"}`

func run(env map[string]string, args ...string) commandtest.Outcome {
	return commandtest.Run(Commands(), env, "", append([]string{"images"}, args...)...)
}

func write(t *testing.T, name, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// body is the JSON the one request sent.
func body(t *testing.T, asked []string) map[string]any {
	t.Helper()
	if len(asked) != 1 {
		t.Fatalf("asked %q", asked)
	}
	_, raw, _ := strings.Cut(asked[0], " {")
	var sent map[string]any
	if err := json.Unmarshal([]byte("{"+raw), &sent); err != nil {
		t.Fatalf("%q: %v", asked[0], err)
	}
	return sent
}

func TestUpload(t *testing.T) {
	s := testkit.NewServices(t, "POST /projects/api/projects/qits/images", "201 "+stored, "POST /projects/api/projects/a%20b/images", "201 "+stored)
	file := write(t, "shot.png", "\x89PNG")

	got := run(s.Env(), "upload", "--project", "qits", file)
	if got.Exit != 0 || got.Out != "![shot.png](https://projects.qits.example.test/projects/api/images/i-1/content)\n" || got.Err != "" {
		t.Errorf("%+v", got)
	}
	sent := body(t, s.Asked())
	if sent["label"] != "shot.png" || sent["dataBase64"] != base64.StdEncoding.EncodeToString([]byte("\x89PNG")) || len(sent) != 2 {
		t.Error(sent)
	}

	got = run(s.Env(), "upload", "--project", "a b", "--label", "Login page", file, "-o", "json")
	var printed map[string]any
	if got.Exit != 0 || json.Unmarshal([]byte(got.Out), &printed) != nil || printed["id"] != "i-1" || printed["projectSlug"] != "qits" {
		t.Errorf("%+v", got)
	}
	if sent := body(t, s.Asked()); sent["label"] != "Login page" {
		t.Error(sent)
	}
}

func TestUploadRefusesWhatIsNoFile(t *testing.T) {
	s := testkit.NewServices(t)
	folder := t.TempDir()
	large := write(t, "large.png", "")
	if err := os.Truncate(large, maxBytes+1); err != nil {
		t.Fatal(err)
	}
	exact := write(t, "exact.png", "")
	if err := os.Truncate(exact, maxBytes); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]struct {
		exit int
		err  string
	}{
		filepath.Join(folder, "missing.png"): {2, "missing.png: no such file or directory"},
		folder:                               {2, "is a directory: name an image file."},
		large:                                {1, "The image is larger than 5 MiB (5242880 bytes): it has 5242881 bytes. Nothing was sent."},
	} {
		got := run(s.Env(), "upload", "--project", "qits", file)
		if got.Exit != want.exit || !strings.Contains(got.Err, want.err) || got.Out != "" {
			t.Errorf("%s: %+v", file, got)
		}
	}
	if asked := s.Asked(); len(asked) != 0 {
		t.Errorf("sent %d requests", len(asked))
	}
	// One of exactly 5 MiB goes to the service.
	if got := run(s.Env(), "upload", "--project", "qits", exact); got.Exit != 1 || !strings.Contains(got.Err, "HTTP 501") {
		t.Errorf("%+v", got)
	}
	if got := run(s.Env(), "upload", file(t)); got.Exit != 2 || !strings.Contains(got.Err, "--project") {
		t.Errorf("%+v", got)
	}
	if got := run(s.Env(), "upload", "--project", "qits"); got.Exit != 2 {
		t.Errorf("%+v", got)
	}
}

func file(t *testing.T) string { return write(t, "a.png", "x") }

func TestUploadPrintsTheRefusal(t *testing.T) {
	s := testkit.NewServices(t, "POST /projects/api/projects/qits/images", `400 {"message":"Not a PNG, JPEG, GIF or WebP image."}`,
		"POST /projects/api/projects/none/images", `404 {"message":"No such project: none"}`)
	if got := run(s.Env(), "upload", "--project", "qits", file(t)); got.Exit != 1 || !strings.Contains(got.Err, "answered HTTP 400: Not a PNG, JPEG, GIF or WebP image.") {
		t.Errorf("%+v", got)
	}
	if got := run(s.Env(), "upload", "--project", "none", file(t)); got.Exit != 1 || !strings.Contains(got.Err, "HTTP 404: No such project: none") {
		t.Errorf("%+v", got)
	}
	s.Asked()
}

func TestImageID(t *testing.T) {
	s := testkit.NewServices(t)
	got := func(given string) commandtest.Outcome { return run(s.Env(), "download", given, "--out", t.TempDir()) }
	for _, refused := range []string{
		"https://projects.qits.example.test/projects/api/images/i-1/content", // not the platform this one uses
		"https://evil.example/projects/api/images/i-1/content",
		s.URL + "/projects/api/work/qits-1",
		s.URL + "/projects/api/images/i-1/content?x=1",
		s.URL + "/projects/api/images/i-1/other",
		s.URL + "/projects/api/images/../content",
		strings.Replace(s.URL, "http://", "http://user@", 1) + "/projects/api/images/i-1/content",
		"../i-1", "a/b", "", "..",
	} {
		if out := got(refused); out.Exit != 2 || out.Out != "" {
			t.Errorf("%q: %+v", refused, out)
		}
	}
	if asked := s.Asked(); len(asked) != 0 {
		t.Errorf("sent %q", asked)
	}
}

func TestDownload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer made-up":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/projects/api/images/i-1/content":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNG BYTES"))
		case r.URL.Path == "/projects/api/images/i-2/content":
			w.Header().Set("Content-Type", "image/jpeg; charset=binary")
			_, _ = w.Write([]byte("JPEG"))
		case r.URL.Path == "/projects/api/images/text/content":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>"))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No such image: gone"}`))
		}
	}))
	defer server.Close()
	env := map[string]string{"QITS_TOKEN": "made-up", "QITS_PROJECTS_URL": server.URL}

	folder := t.TempDir()
	t.Chdir(folder)
	for given, want := range map[string]string{
		"i-1": "i-1.png",
		server.URL + "/projects/api/images/i-2/content": "i-2.jpg",
		server.URL + "/projects/api/images/i-1":         "i-1.png",
	} {
		if got := run(env, "download", given); got.Exit != 0 || got.Out != want+"\n" {
			t.Errorf("%s: %+v", given, got)
		}
	}
	into := filepath.Join(folder, "into")
	if err := os.Mkdir(into, 0o700); err != nil {
		t.Fatal(err)
	}
	named := filepath.Join(folder, "new", "shot.png")
	for out, want := range map[string]string{into: filepath.Join(into, "i-1.png"), named: named} {
		if got := run(env, "download", "i-1", "--out", out); got.Exit != 0 || got.Out != want+"\n" {
			t.Errorf("%s: %+v", out, got)
		}
		if content, _ := os.ReadFile(want); string(content) != "PNG BYTES" {
			t.Errorf("%s holds %q", want, content)
		}
	}
	for given, want := range map[string]string{"text": "'text/html', which is no PNG, JPEG, GIF or WebP image. Nothing was written.", "gone": "HTTP 404: No such image: gone"} {
		if got := run(env, "download", given); got.Exit != 1 || !strings.Contains(got.Err, want) {
			t.Errorf("%s: %+v", given, got)
		}
	}
	entries, _ := os.ReadDir(folder)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{"i-1.png", "i-2.jpg", "into", "new"}; !slices.Equal(names, want) {
		t.Errorf("the folder holds %v", names)
	}
}

func TestADownloadMayPause(t *testing.T) {
	t.Chdir(t.TempDir())
	w := clitest.New(t, Commands())
	w.Silence = 20 * time.Millisecond
	w.Config.Handler = testkit.Pauses(200*time.Millisecond, "image/png", "PNG ", "BYTES")
	w.Want("", "images download i-1", 0, "i-1.png\n")
	if content, _ := os.ReadFile("i-1.png"); string(content) != "PNG BYTES" {
		t.Errorf("%q", content)
	}
}
