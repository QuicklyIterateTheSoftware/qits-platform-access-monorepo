package artifacts

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func run(s *testkit.Services, args ...string) commandtest.Outcome {
	return commandtest.Run(Commands(), s.Env(), "", append([]string{"artifacts"}, args...)...)
}

func digest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// files are the paths below the folder with their content.
func filesIn(t *testing.T, folder string) map[string]string {
	t.Helper()
	found := map[string]string{}
	_ = filepath.Walk(folder, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			text, _ := os.ReadFile(path)
			relative, _ := filepath.Rel(folder, path)
			found[relative] = string(text)
		}
		return nil
	})
	return found
}

func TestApk(t *testing.T) {
	versions := func(digest string) string {
		return `{"versions":[{"version":"2","digest":"sha256:` + digest + `","sizeBytes":1048576},{"version":"1","digest":"none"},{"version":"../3","digest":"x"}]}`
	}
	s := testkit.NewServices(t, "GET "+apks, `{"apks":[{"name":"a","latestVersion":"2"}]}`, "GET "+apks, `{}`,
		"GET "+apks+"/a/versions", versions(digest("APK")), "GET "+apks+"/none/versions", `{"versions":[]}`, "GET "+apks+"/odd/versions", `{}`,
		"GET "+apks+"/bad/versions", versions(digest("other")), "GET /artifacts/apk/a/2", "APK", "GET /artifacts/apk/bad/2", "APK",
		"GET "+apks+"/gone/versions", versions(digest("x")), "GET /artifacts/apk/gone/2", "404 {}")
	if got := run(s, "apk", "list"); !strings.Contains(got.Out, "a     2") {
		t.Errorf("%+v", got)
	}
	if got := run(s, "apk", "list"); got.Exit != 1 {
		t.Errorf("%+v", got)
	}
	if got := run(s, "apk", "list", "--name", "a"); !strings.Contains(got.Out, "1.0 MiB") {
		t.Errorf("%+v", got)
	}
	folder := filepath.Join(t.TempDir(), "new")
	want := filepath.Join(folder, "a-2.apk")
	for range 2 { // the second replaces the first
		if got := run(s, "apk", "download", "--name", "a", "--out", folder); got.Out != want+"\n" || got.Exit != 0 {
			t.Errorf("%+v", got)
		}
	}
	for args, want := range map[string]string{"none": "No version of none is published.", "a --version 9": "a has no version 9.", "a --version 1": "without a sha256 digest",
		"odd": "without a versions list", "bad": "nothing was written", "gone": "HTTP 404", "a --out /dev/null/x": "Cannot create"} {
		line := append([]string{"apk", "download", "--name"}, strings.Fields(args)...)
		if !strings.Contains(args, "--out") {
			line = append(line, "--out", folder)
		}
		if got := run(s, line...); got.Exit != 1 || !strings.Contains(got.Err, want) || got.Out != "" {
			t.Errorf("%s: %+v", args, got)
		}
	}
	if got := filesIn(t, folder); len(got) != 1 || got["a-2.apk"] != "APK" {
		t.Error(got)
	}
	s.Asked()
	for _, line := range []string{"list --name ../a", "download --name ../a --out x", "download --name a --version ../1 --out x"} {
		if got := run(s, append([]string{"apk"}, strings.Fields(line)...)...); got.Exit != 2 || len(s.Asked()) > 0 {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

func jar(t *testing.T, entries ...string) string {
	var raw bytes.Buffer
	w := zip.NewWriter(&raw)
	for _, name := range entries {
		file, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write([]byte("of " + name))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return raw.String()
}

func TestDeployedPacts(t *testing.T) {
	list := "GET /maintenance/api/deployed-pacts"
	pact := func(consumer, group, version string) string {
		return `{"consumerRepository":"` + consumer + `","groupId":"` + group + `","artifactId":"c-pacts","pactVersion":"` + version + `","deployedVersions":["2","3"]}`
	}
	at := "GET /artifacts/maven/maven/eu/x/c-pacts/1/c-pacts-1.jar"
	good := `{"provider":"p","pacts":[` + pact("c", "eu.x", "1") + `]}`
	folder := t.TempDir()
	fetch := func(s *testkit.Services, more ...string) commandtest.Outcome {
		return run(s, append([]string{"fetch", "deployed-pacts", "--provider", "p", "--out", folder}, more...)...)
	}
	if err := os.MkdirAll(filepath.Join(folder, "c/1"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(folder, "c/1/old_p.json"), nil, 0o644)
	s := testkit.NewServices(t, list, good, at, jar(t, "pacts/c_p.json", "pacts/../../c_p.json", "pacts/sub/c_p.json", "pacts/c_other.json", "pacts/_p.json", "c_p.json"))
	if got := fetch(s); got.Out != "fetched c pact 1 for deployed 2, 3\nfetched 1 pact for p into "+folder+"\n" {
		t.Errorf("%+v", got)
	}
	if got := filesIn(t, folder); len(got) != 1 || got["c/1/c_p.json"] != "of pacts/c_p.json" {
		t.Error(got)
	}
	if got := fetch(s, "-o", "json"); !strings.Contains(got.Out, `"files" : [ "`+folder+`/c/1/c_p.json" ]`) || !strings.Contains(got.Out, `"out" : "`+folder+`"`) {
		t.Errorf("%+v", got)
	}
	if got := fetch(testkit.NewServices(t, list, `{"pacts":[]}`)); got.Out != "no deployed consumer pacts for p\n" {
		t.Errorf("%+v", got)
	}
	two := `{"pacts":[` + pact("c", "eu.x", "1") + `,` + pact("d", "eu.x", "1") + `]}`
	if got := fetch(testkit.NewServices(t, list, two, at, jar(t, "pacts/c_p.json"))); !strings.Contains(got.Out, "fetched 2 pacts for p") {
		t.Errorf("%+v", got)
	}
	for _, c := range []struct{ answer, jar, want string }{
		{"503 {}", "", "Cannot list the deployed consumer pacts of p, so none was fetched: "},
		{`{}`, "", "without a pacts list"},
		{`{"pacts":[` + pact("../c", "eu.x", "1") + `]}`, "", "whose consumerRepository is not a plain name"},
		{`{"pacts":[` + pact("c", "eu..x", "1") + `]}`, "", "whose groupId is not a plain name"},
		{good, "404 {}", "Cannot download eu.x:c-pacts:1: "},
		{good, "nonsense", "is not a readable jar"},
		{good, jar(t, "pacts/c_other.json"), "holds no pacts/*_p.json."},
	} {
		if got := fetch(testkit.NewServices(t, list, c.answer, at, c.jar)); got.Exit != 1 || !strings.Contains(got.Err, c.want) {
			t.Errorf("%s: %+v", c.want, got)
		}
	}
	if got := run(s, "fetch", "deployed-pacts", "--provider", "p", "--out", "/dev/null/x"); got.Exit != 1 {
		t.Errorf("%+v", got)
	}
	if got := run(s, "fetch", "deployed-pacts", "--provider", "a/b", "--out", folder); got.Exit != 2 {
		t.Errorf("%+v", got)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBaselines(t *testing.T) {
	before := waits
	waits = []time.Duration{time.Millisecond, time.Millisecond}
	defer func() { waits = before }()
	root := t.TempDir()
	ref := func(name, content string) string {
		write(t, filepath.Join(root, ".baselines", name+".ref"), fmt.Sprintf("sha256:%s %d\n", digest(content), len(content)))
		return "GET /artifacts/api/repositories/ci-baselines/blobs/" + digest(content)
	}
	pull := func(s *testkit.Services, more ...string) commandtest.Outcome {
		return run(s, append([]string{"baselines", "pull", "--root", root}, more...)...)
	}
	if got := pull(testkit.NewServices(t)); got.Exit != 0 || got.Out != "0 references, 0 downloaded, 0 already there\n" {
		t.Errorf("%+v", got)
	}
	one, two := ref("a/one.png", "ONE"), ref("two.html", "TWO")
	write(t, filepath.Join(root, "two.html"), "old")
	write(t, filepath.Join(root, "mine.html"), "mine")
	// A store that is away for a moment is asked again.
	s := testkit.NewServices(t, one, "503 {}", one, "502 {}", one, "ONE", two, "TWO")
	if got := pull(s, "--include", "**/*.png"); got.Out != "1 references, 1 downloaded, 0 already there\n" || got.Exit != 0 {
		t.Errorf("%+v", got)
	}
	if got := pull(s, "--verbose"); got.Out != "2 references, 1 downloaded, 1 already there\n" || got.Err != "downloaded two.html\n" {
		t.Errorf("%+v", got)
	}
	s.Asked()
	if got := pull(s); got.Out != "2 references, 0 downloaded, 2 already there\n" || len(s.Asked()) > 0 {
		t.Errorf("%+v", got)
	}
	have := filesIn(t, root)
	if len(have) != 5 || have["a/one.png"] != "ONE" || have["two.html"] != "TWO" || have["mine.html"] != "mine" {
		t.Error(have)
	}

	// Each failure is named, and stops no other.
	wrong, gone, good := ref("wrong", "WRONG"), ref("gone", "GONE"), ref("good", "GOOD")
	write(t, filepath.Join(root, ".baselines", "odd.ref"), "sha256:x 1\n")
	got := pull(testkit.NewServices(t, wrong, "other", gone, "404 {}", good, "GOOD"))
	if got.Exit != 1 || got.Out != "6 references, 1 downloaded, 2 already there\n" || !strings.HasSuffix(got.Err, "3 of 6 references were not pulled.") {
		t.Errorf("%+v", got)
	}
	for _, want := range []string{"wrong.ref: the store's blob is", "gone.ref: ", "HTTP 404", "odd.ref: it is not a baseline reference"} {
		if !strings.Contains(got.Err, want) {
			t.Errorf("no %q in %s", want, got.Err)
		}
	}
	if have := filesIn(t, root); have["good"] != "GOOD" || len(have) != 10 {
		t.Error(have)
	}
	away := testkit.NewServices(t, gone, "503 {}")
	if got := pull(away, "--include", "gone"); got.Exit != 2 || len(away.Asked()) != 3 {
		t.Errorf("a store that stays away may be back later: %+v", got)
	}
	write(t, filepath.Join(root, "file"), "")
	ref("file/below", "X")
	if got := pull(testkit.NewServices(t), "--include", "file/*"); got.Exit != 2 {
		t.Errorf("%+v", got)
	}
	for args, want := range map[string]string{"--root /no/such": "is not a directory", "--store-repository a/b": "is not a plain name", "--include /x": "must be relative", "--include [z-a]": "is not a glob", "--include=": "--include is empty"} {
		if got := pullArgs(s, root, args); got.Exit != 1 || !strings.Contains(got.Err, want) {
			t.Errorf("%s: %+v", args, got)
		}
	}
}

func pullArgs(s *testkit.Services, root, args string) commandtest.Outcome {
	line := append([]string{"baselines", "pull"}, strings.Fields(args)...)
	if !strings.Contains(args, "--root") {
		line = append(line, "--root", root)
	}
	return run(s, line...)
}

func TestGlobs(t *testing.T) {
	for glob, paths := range map[string][]string{ // the first matches, the others do not
		"src/*.html": {"src/a.html", "src/a/b.html", "src/a.htm"}, "src/**": {"src/a/b", "x/src/a"}, "**/x/**": {"a/x/b", "x/b"},
		"a.{png,gif}": {"a.gif", "a.jpg", "axgif"}, "?[!b-c]-ä": {"xa-ä", "xb-ä", "/a-ä"}, "a,b": {"a,b", "a"},
	} {
		pattern, err := regexp.Compile(expression(glob))
		if err != nil {
			t.Fatal(glob, err)
		}
		if i := slices.IndexFunc(paths, func(path string) bool { return !pattern.MatchString(path) }); i != 1 {
			t.Error(glob, paths, i)
		}
		if slices.ContainsFunc(paths[1:], pattern.MatchString) {
			t.Error(glob, "matches too much")
		}
	}
}

// A repository cannot make the pull write outside of the checkout.
func TestABaselineStaysInTheRoot(t *testing.T) {
	outside := t.TempDir()
	write(t, filepath.Join(outside, "file"), "mine")
	for name, prepare := range map[string]func(root string) error{
		"folder/new": func(root string) error { return os.Symlink(outside, filepath.Join(root, "folder")) },
		"a/b/new": func(root string) error {
			return errors.Join(os.Mkdir(filepath.Join(root, "a"), 0o755), os.Symlink(outside, filepath.Join(root, "a/b")))
		},
		"link": func(root string) error {
			return os.Symlink(filepath.Join(outside, "file"), filepath.Join(root, "link"))
		},
		"dangling": func(root string) error {
			return os.Symlink(filepath.Join(outside, "none"), filepath.Join(root, "dangling"))
		},
		"sub/..":          func(root string) error { return nil },
		"sub/.git/config": func(root string) error { return nil },
		".GIT/config":     func(root string) error { return nil },
	} {
		root := t.TempDir()
		if err := prepare(root); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, ".baselines")+"/"+name+".ref", fmt.Sprintf("sha256:%s 4\n", digest("EVIL")))
		s := testkit.NewServices(t, "GET /artifacts/api/repositories/ci-baselines/blobs/"+digest("EVIL"), "EVIL")
		got := run(s, "baselines", "pull", "--root", root)
		if got.Exit != 1 || !strings.Contains(got.Err, name+".ref: ") || len(s.Asked()) > 0 {
			t.Errorf("%s: %+v", name, got)
		}
		if have := filesIn(t, outside); len(have) != 1 || have["file"] != "mine" {
			t.Errorf("%s wrote outside: %v", name, have)
		}
	}
	for _, refs := range []string{"../x", outside} {
		if got := run(testkit.NewServices(t), "baselines", "pull", "--root", t.TempDir(), "--refs", refs); got.Exit != 1 || !strings.Contains(got.Err, "below --root") {
			t.Errorf("%+v", got)
		}
	}
	// The root holds also when a link comes after the check.
	folder := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(folder, "late")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := Replace(root, "late/file", func(*os.File) error { return nil }); err == nil {
		t.Error("written through a link")
	}
}

// The same for the other two commands that write files.
func TestDownloadsStayInTheirFolder(t *testing.T) {
	outside, folder := t.TempDir(), t.TempDir()
	write(t, filepath.Join(outside, "file"), "mine")
	write(t, filepath.Join(outside, "1/keep"), "mine")
	if err := errors.Join(os.Symlink(outside, filepath.Join(folder, "c")), os.Symlink(filepath.Join(outside, "file"), filepath.Join(folder, "a-2.apk"))); err != nil {
		t.Fatal(err)
	}
	s := testkit.NewServices(t, "GET "+apks+"/a/versions", `{"versions":[{"version":"2","digest":"sha256:`+digest("APK")+`"}]}`, "GET /artifacts/apk/a/2", "APK",
		"GET /maintenance/api/deployed-pacts", `{"pacts":[{"consumerRepository":"c","groupId":"g","artifactId":"p","pactVersion":"1"}]}`,
		"GET /artifacts/maven/maven/g/p/1/p-1.jar", jar(t, "pacts/c_p.json"))
	if got := run(s, "fetch", "deployed-pacts", "--provider", "p", "--out", folder); got.Exit != 1 || !strings.Contains(got.Err, "c/1") {
		t.Errorf("%+v", got)
	}
	if got := run(s, "apk", "download", "--name", "a", "--out", folder); got.Exit != 0 { // the link itself is replaced
		t.Errorf("%+v", got)
	}
	if have := filesIn(t, outside); len(have) != 2 || have["file"] != "mine" || have["1/keep"] != "mine" {
		t.Error("written outside:", have)
	}
}

func TestADownloadMayPause(t *testing.T) {
	s := testkit.NewServices(t)
	s.Config.Handler = testkit.Pauses(200*time.Millisecond, "application/octet-stream", "one", "two")
	var got strings.Builder
	p := &platform.Platform{Env: s.Env(), Silence: 20 * time.Millisecond}
	if err := download(t.Context(), p, "/artifacts/apk/a/2", &got); err != nil || got.String() != "onetwo" {
		t.Errorf("%q %v", got.String(), err)
	}
}
