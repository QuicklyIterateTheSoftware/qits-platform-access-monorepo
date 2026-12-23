package registry

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// Which bytes the files get is compared with Java's: cmd/qits/machine_java_test.go.

type world struct {
	*testkit.Services
	t    *testing.T
	home string
	env  platform.Env
}

func newWorld(t *testing.T, answers ...string) *world {
	w := &world{Services: testkit.NewServices(t, answers...), t: t, home: t.TempDir()}
	config := testkit.SignIn(t, w.URL+"/idp", time.Hour, 2*time.Hour)
	bin := filepath.Join(w.home, "bin")
	os.Mkdir(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	w.env = platform.Env{"HOME": w.home, "XDG_CONFIG_HOME": config, "PATH": bin, "QITS_ARTIFACTS_URL": w.URL,
		"QITS_URL_LANDING": "https://qits.example.test"}
	return w
}

func (w *world) run(line string) (string, int) {
	var out strings.Builder
	p := &platform.Platform{Env: w.env, Err: &out}
	app := &cli.App{In: strings.NewReader(""), Out: &out, Err: &out, Platform: p,
		HandWritten: []handwritten.Command{Login, Credential}, Store: &index.Store{Platform: p, Dir: w.t.TempDir()}}
	exit := app.Run(context.Background(), strings.Fields(line))
	return out.String(), exit
}

func (w *world) read(name string) string {
	raw, _ := os.ReadFile(filepath.Join(w.home, name))
	return string(raw)
}

func (w *world) goEnv() string {
	raw, _ := os.ReadFile(filepath.Join(w.env["XDG_CONFIG_HOME"], "go", "env"))
	return string(raw)
}

// The platform names the registries. A name must not add lines to a file.
func TestAnOddNameIsSkipped(t *testing.T) {
	w := newWorld(t, "GET /artifacts/api/repositories", `{"repositories":[{"type":"npm-packages","name":"npm"},`+
		`{"type":"npm-packages","name":"x/:_authToken=a\nregistry=http://evil\n//y"},{"type":"npm-packages","name":"a b"},{"type":"npm-packages","name":""}]}`,
		"GET /artifacts/api/mirror/repositories", `{"repositories":[{"type":"npm-proxy","name":"../x"},{"type":"npm-proxy","name":"npmjs"}]}`)
	said, exit := w.run("registry-login --configure")
	if exit != 0 || strings.Count(said, "Skipping the registry") != 4 {
		t.Fatal(exit, said)
	}
	npmrc := w.read(".npmrc")
	if strings.Contains(npmrc, "evil") || strings.Count(npmrc, "\n") != 4 || strings.Contains(npmrc, "..") {
		t.Error(npmrc)
	}
}

func TestOddValuesAreNotWritten(t *testing.T) {
	good := State{Npmrc: "npmrc", MavenSettings: "s.xml", NpmRegistries: []string{"//a/b/"}, MavenURL: "http://a/b", GoProxy: "http://a,off", GoNoSumDB: "a.b", Netrc: "netrc"}
	for name, change := range map[string]func(*State, *string){
		"token":    func(_ *State, token *string) { *token = "a\nregistry=http://evil" },
		"no token": func(_ *State, token *string) { *token = "" },
		"registry": func(s *State, _ *string) { s.NpmRegistries = []string{"//a/\nx"} },
		"maven":    func(s *State, _ *string) { s.MavenURL = "http://a</url>" },
		"go":       func(s *State, _ *string) { s.GoProxy = "http://a\nGOFLAGS=x" },
		"module":   func(s *State, _ *string) { s.GoNoSumDB = "a b" },
	} {
		dir := t.TempDir()
		s, token := good, "access-1"
		s.Npmrc, s.MavenSettings, s.Netrc = filepath.Join(dir, "npmrc"), filepath.Join(dir, "s.xml"), filepath.Join(dir, "netrc")
		change(&s, &token)
		if _, err := (Logins{Dir: dir}).Apply(s, token, false, false); err == nil || strings.Contains(err.Error(), "\n") {
			t.Error(name, err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Error(name, left)
		}
	}
	if proxyURL("http://a/ b") != "" || proxyURL("a:1\nx=y") != "" || proxyURL("a:1") != "http://a:1" {
		t.Error("a proxy")
	}
}

// Java fails on a file whose lines end with \r alone.
func TestAnyLineEnd(t *testing.T) {
	w := newWorld(t)
	os.WriteFile(filepath.Join(w.home, ".npmrc"), []byte("//x/:_authToken=secret\ra=b\r\nc=d"), 0o600)
	said, exit := w.run("registry-login --configure --dry-run")
	if exit != 0 || strings.Contains(said, "secret") || strings.Contains(said, "access-0") {
		t.Fatal(exit, said)
	}
	if said, exit := w.run("registry-login --configure"); exit != 0 {
		t.Fatal(said)
	}
	if got := w.read(".npmrc"); !strings.HasPrefix(got, "//x/:_authToken=secret\na=b\nc=d\n\n# >>>") {
		t.Error(got)
	}
}

func TestAFileThatIsNoText(t *testing.T) {
	w := newWorld(t)
	os.WriteFile(filepath.Join(w.home, ".npmrc"), []byte("a=\xff\n"), 0o600)
	if said, exit := w.run("registry-login --configure"); exit != 1 || !strings.Contains(said, "is not UTF-8 text") || w.read(".npmrc") != "a=\xff\n" {
		t.Error(exit, said)
	}
}

func TestADiffShowsNoSecret(t *testing.T) {
	settings := "<settings>\n<servers><server><id>a</id><username>me</username><password>one\ntwo</password><privateKey>k</privateKey><passphrase> </passphrase>" +
		"<configuration><httpHeaders><property><value>Basic abc</value></property><property><value>plain</value></property></httpHeaders></configuration></server></servers></settings>"
	if got := maskSettings(settings); strings.Count(got, "\n") != strings.Count(settings, "\n") || strings.Count(got, "<token>") != 6 || !strings.Contains(got, "Basic <token>") {
		t.Error(got)
	}
	if got := redact("x Bearer abc machine a password b _auth = c"); got != "x Bearer <token> machine a password <token> _auth = <token>" {
		t.Error(got)
	}
}

// The platform's own Go modules may carry another domain than its hosts
// (qits-4830). Unset, everything is as before.
func TestTheGoModulePrefix(t *testing.T) {
	const own = "qits.example.test"
	for _, c := range []struct{ prefix, landing, want string }{
		{"", "https://" + own, own},
		{" ", "https://" + own, own},
		{own, "https://" + own, own},
		{"qits.example.org", "https://" + own, "qits.example.org," + own},
		{"qits.example.org", "", "qits.example.org"}, // no domain can be told from the test's idp
	} {
		w := newWorld(t)
		w.env[goPrefix], w.env["QITS_URL_LANDING"] = c.prefix, c.landing
		said, exit := w.run("registry-login --configure")
		if got := w.goEnv(); exit != 0 || !strings.Contains(got, "\nGONOSUMDB="+c.want+"\n") || !strings.Contains(got, "GOPROXY="+w.URL+"/artifacts/go/go,") {
			t.Errorf("%+v: %d %s\n%s", c, exit, said, got)
		}
	}
	for _, bad := range []string{"github.com", "qits.org", "qits.example.org/", "qits.Example.org", "qits.example.org,github.com", "qits.*.org"} {
		w := newWorld(t)
		w.env[goPrefix] = bad
		if said, exit := w.run("registry-login --configure"); exit != 2 || !strings.Contains(said, goPrefix) || w.read(".npmrc") != "" {
			t.Errorf("%s: %d %s", bad, exit, said)
		}
	}
}

func TestInside(t *testing.T) {
	dir := t.TempDir()
	temporary, other := filepath.Join(dir, "tmp"), filepath.Join(dir, "other")
	os.Mkdir(temporary, 0o700)
	os.Mkdir(other, 0o700)
	os.Symlink(temporary, filepath.Join(other, "link"))
	for path, want := range map[string]string{temporary + "/a/b": temporary, temporary: temporary, temporary + "x": "", other + "/a": "", other + "/link/a": temporary} {
		if got := inside(path, []string{temporary}); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
}
