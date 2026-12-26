package main

import (
	"fmt"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// helperWorld is a home with sign-ins at an idp that ends the session when a
// refresh token comes twice.
type helperWorld struct {
	t    *testing.T
	idp  *testkit.Idp
	home string
	env  []string
}

func newHelperWorld(t *testing.T, left time.Duration, env ...string) *helperWorld {
	w := &helperWorld{t: t, idp: testkit.NewIdp(t), home: t.TempDir()}
	w.idp.AnyClient = true
	config := testkit.SignIn(t, w.idp.URL+"/idp", left, time.Hour)
	w.env = append([]string{"HOME=" + w.home, "XDG_CONFIG_HOME=" + config, "PATH=" + os.Getenv("PATH"), "TZ=UTC",
		"QITS_AUTO_UPDATE=off", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@b", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@b"}, env...)
	return w
}

func (w *helperWorld) config() string { return strings.TrimPrefix(w.env[1], "XDG_CONFIG_HOME=") }

// environ is a copy of env for one process, with a coverage folder of its own.
func (w *helperWorld) environ() []string {
	return append(slices.Clone(w.env), "GOCOVERDIR="+testkit.CoverFolder(w.t))
}

func (w *helperWorld) run(stdin, program string, args ...string) (string, error) {
	command := exec.Command(program, args...)
	command.Env, command.Dir, command.Stdin = w.environ(), w.home, strings.NewReader(stdin)
	out, err := command.CombinedOutput()
	return string(out), err
}

func (w *helperWorld) must(program string, args ...string) string {
	w.t.Helper()
	out, err := w.run("", program, args...)
	if err != nil {
		w.t.Fatalf("%s %v: %v\n%s", program, args, err, out)
	}
	return out
}

func (w *helperWorld) signInGit(origin string, left time.Duration) {
	at := func(d time.Duration) string { return time.Now().Add(d).UTC().Format("2006-01-02T15:04:05Z") }
	text := fmt.Sprintf(`{"credentials":{%q:{"idpUrl":%q,"clientId":"qits-git-workstation","gitOrigin":%q,"accessToken":"access-0","accessExpiresAt":%q,"refreshToken":"refresh-0","refreshExpiresAt":%q}}}`,
		origin, w.idp.URL+"/idp", origin, at(left), at(time.Hour))
	if err := os.WriteFile(w.config()+"/qits/git.json", []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// Real git, many at once, against a git host that wants the current token: one
// refresh serves them all.
func TestManyGitsAtOnce(t *testing.T) {
	program := goBinary(t)
	w := newHelperWorld(t, time.Hour)
	root := t.TempDir()
	w.must("git", "init", "-q", "--bare", "-b", "main", root+"/p/r.git")
	w.must("git", "-C", root+"/p/r.git", "config", "http.receivepack", "true")
	backend := strings.TrimSpace(w.must("git", "--exec-path")) + "/git-http-backend"
	var mu sync.Mutex
	refused := 0
	host := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		user, password, _ := r.BasicAuth()
		refreshes, _ := w.idp.Counts()
		if user != "oauth2" || password != fmt.Sprintf("access-%d", refreshes) || refreshes == 0 {
			mu.Lock()
			refused++
			mu.Unlock()
			rw.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			rw.WriteHeader(401)
			return
		}
		(&cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=x"}}).ServeHTTP(rw, r)
	}))
	defer host.Close()
	w.signInGit(host.URL, 30*time.Second) // too short, so it is due
	w.must("git", "config", "--global", "credential."+host.URL+".helper", "!"+program+" git-credential")

	w.must("git", "init", "-q", "-b", "main", "work")
	w.must("git", "-C", "work", "commit", "-q", "--allow-empty", "-m", "one")
	w.must("git", "-C", "work", "push", "-q", host.URL+"/p/r.git", "HEAD:refs/heads/main")
	w.signInGit(host.URL, 30*time.Second)
	w.idp.Reset()
	var all sync.WaitGroup
	for i := range 24 {
		all.Go(func() {
			if out, err := w.run("", "git", "clone", "-q", host.URL+"/p/r.git", fmt.Sprint("clone-", i)); err != nil {
				t.Errorf("%v %s", err, out)
			}
		})
	}
	all.Wait()
	if refreshes, replays := w.idp.Counts(); refreshes != 1 || replays != 0 {
		t.Errorf("%d refreshes, %d replays", refreshes, replays)
	}

	// Git erases a token that is refused. The sign-in stays, and the next one
	// gets a new token.
	text, _ := os.ReadFile(w.config() + "/qits/git.json")
	os.WriteFile(w.config()+"/qits/git.json", []byte(strings.Replace(string(text), `"access-1"`, `"access-9"`, 1)), 0o600)
	if out, err := w.run("", "git", "ls-remote", host.URL+"/p/r.git"); err == nil {
		t.Error("a wrong token works:", out)
	}
	w.must("git", "ls-remote", host.URL+"/p/r.git")
}

// helpers starts the credential helpers of the programs at the same time, again
// and again while the tokens expire, and wants a good token each time.
func helpers(t *testing.T, rounds int, programs ...string) {
	const origin = "https://githost.qits.example.test"
	w := newHelperWorld(t, time.Second, "QITS_ARTIFACTS_URL=https://registry.qits.example.test")
	git := newHelperWorld(t, time.Second)
	git.signInGit(origin, time.Second)
	w.idp.SetLives(301) // less than a second over the margin of Docker's helper
	git.idp.SetLives(61)
	var all sync.WaitGroup
	for round := range rounds {
		for range 4 {
			for _, program := range programs {
				all.Go(func() {
					if out, err := w.run("registry.qits.example.test", program, "docker-credential", "get"); err != nil || !strings.Contains(out, `"Secret":"access-`) {
						t.Errorf("%s: %v %s", program, err, out)
					}
				})
				all.Go(func() {
					out, err := git.run("protocol=https\nhost=githost.qits.example.test\n\n", program, "git-credential", "get")
					if err != nil || !strings.HasPrefix(out, "username=oauth2\npassword=access-") || strings.Count(out, "\n") != 3 {
						t.Errorf("%s: %v %q", program, err, out)
					}
				})
			}
		}
		if round%2 == 0 {
			time.Sleep(600 * time.Millisecond)
		}
	}
	all.Wait()
	for name, idp := range map[string]*testkit.Idp{"docker": w.idp, "git": git.idp} {
		if refreshes, replays := idp.Counts(); refreshes < 2 || replays != 0 {
			t.Errorf("%s: %d refreshes, %d replays", name, refreshes, replays)
		}
	}
}

func TestManyHelpersAtOnce(t *testing.T) { helpers(t, 8, goBinary(t)) }

// daemons keeps one session with a daemon of each program in turn, while the
// commands of the other use it.
func daemons(t *testing.T, first, second string) {
	w := newHelperWorld(t, time.Second, "QITS_ARTIFACTS_URL=https://registry.qits.example.test")
	w.idp.SetLives(3)
	daemon := exec.Command(first, "session-daemon", "--margin", "1")
	log := &testkit.Log{}
	daemon.Env, daemon.Stderr = w.environ(), log
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	log.Wait(t, "access token valid until")
	if out, err := w.run("", second, "session-daemon"); err == nil || !strings.Contains(out, "another qits session-daemon holds") {
		t.Error("two daemons:", out)
	}
	for range 12 {
		if out, err := w.run("registry.qits.example.test", second, "docker-credential", "get"); err != nil {
			t.Error(err, out)
		}
		time.Sleep(400 * time.Millisecond)
	}
	// Under the lock: a refresh on its way would write the file back, and the
	// daemon would never wait for a login.
	if err := (session.Store{Dir: w.config() + "/qits"}).Delete(); err != nil {
		t.Fatal(err)
	}
	log.Wait(t, "waiting for `qits login`")
	daemon.Process.Signal(syscall.SIGTERM)
	if err := daemon.Wait(); err != nil {
		t.Error(err)
	}
	if text := log.String(); !strings.Contains(text, "stopped") || secretText.MatchString(text) {
		t.Error(text)
	}
	if refreshes, replays := w.idp.Counts(); refreshes < 4 || replays != 0 {
		t.Errorf("%d refreshes, %d replays\n%s", refreshes, replays, log)
	}
}

func TestTheDaemonAndCommands(t *testing.T) {
	program := goBinary(t)
	daemons(t, program, program)
}
