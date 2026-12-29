package checkout

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// world is a wrapper with a submodule that has a submodule, its releases, and
// qits-events.
type world struct {
	t       *testing.T
	root    string
	env     platform.Env
	silence time.Duration

	mu      sync.Mutex
	newest  string // the answer of the query
	status  int    // of the stream
	streams int
	frames  chan string
	server  *httptest.Server
}

func newWorld(t *testing.T) *world {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	w := &world{t: t, root: root, status: 200, frames: make(chan string), newest: `{"events":[]}`}
	w.server = httptest.NewServer(w)
	t.Cleanup(w.server.Close)
	home := filepath.Join(root, "home")
	os.Mkdir(home, 0o755)
	os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[protocol \"file\"]\n\tallow = always\n"), 0o600)
	w.env = platform.Env{"HOME": home, "PATH": os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM": "1", "QITS_TOKEN": "made-up", "QITS_EVENTS_URL": w.server.URL,
		"GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@b", "GIT_COMMITTER_NAME": "a", "GIT_COMMITTER_EMAIL": "a@b"}
	for _, name := range []string{"webui", "svc", "wrap"} {
		w.git(".", "init", "-q", "--bare", "-b", "main", "git/p/"+name)
		w.git(".", "clone", "-q", "git/p/"+name, "seed/"+name)
		w.write("seed/"+name+"/file", "1")
		w.commit(name)
	}
	w.git("seed/svc", "submodule", "--quiet", "add", "--name", "webui", "../webui", "src/webui")
	w.commit("svc")
	w.git("seed/wrap", "submodule", "--quiet", "add", "--name", "svc", "../svc", "parts/svc")
	w.git("seed/wrap", "config", "-f", ".gitmodules", "submodule.svc.ignore", "all")
	w.git("seed/wrap", "config", "-f", ".gitmodules", "submodule.svc.update", "merge")
	w.commit("wrap")
	w.release("2026.1.1")
	w.git(".", "clone", "-q", "--recurse-submodules", "git/p/wrap", "work")
	return w
}

func (w *world) path(name string) string { return filepath.Join(w.root, name) }

func (w *world) write(name, text string) {
	w.t.Helper()
	os.MkdirAll(filepath.Dir(w.path(name)), 0o755)
	if err := os.WriteFile(w.path(name), []byte(text), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) git(dir string, args ...string) string {
	w.t.Helper()
	command := exec.Command("git", append([]string{"-C", w.path(dir)}, args...)...)
	for name, value := range w.env {
		command.Env = append(command.Env, name+"="+value)
	}
	out, err := command.CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *world) commit(name string) {
	w.git("seed/"+name, "add", "-A")
	w.git("seed/"+name, "commit", "-q", "-m", "x")
	w.git("seed/"+name, "push", "-q", "origin", "HEAD:refs/heads/main")
}

func (w *world) release(version string) {
	w.git("seed/wrap", "tag", version)
	w.git("seed/wrap", "push", "-q", "origin", version)
}

// bump releases a new webui all the way up.
func (w *world) bump(version string) {
	w.write("seed/webui/file", version)
	w.commit("webui")
	w.git("seed/svc/src/webui", "pull", "-q", "origin", "main")
	w.commit("svc")
	w.git("seed/wrap/parts/svc", "pull", "-q", "origin", "main")
	w.git("seed/wrap", "add", "parts/svc")
	w.commit("wrap")
	w.release(version)
}

func changed(repository, project, version, state string) string {
	return fmt.Sprintf(`{"name":"ReleaseRequestStateChanged","payload":"{\"repoName\":\"%s\",\"projectSlug\":\"%s\",\"version\":\"%s\",\"state\":\"%s\"}"}`, repository, project, version, state)
}

func (w *world) set(newest string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.newest = `{"events":[` + newest + `]}`
}

func (w *world) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	newest, status := w.newest, w.status
	w.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer made-up" {
		rw.WriteHeader(401)
		return
	}
	if r.URL.Path == "/events/api/events" {
		if r.URL.RawQuery != "name=ReleaseRequestStateChanged&attr=reponame=wrap&attr=state=finalized&attr=projectid=p&order=desc&limit=1" {
			w.t.Error(r.URL.RawQuery)
		}
		fmt.Fprint(rw, newest)
		return
	}
	rw.WriteHeader(status)
	if status != 200 {
		return
	}
	w.mu.Lock()
	w.streams++
	w.mu.Unlock()
	fmt.Fprint(rw, ": hello\n\n")
	rw.(http.Flusher).Flush()
	for {
		select {
		case frame := <-w.frames:
			if frame == "end" {
				return
			}
			fmt.Fprint(rw, frame)
			rw.(http.Flusher).Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// at checks the commits of the checkout against the release.
func (w *world) at(version string) {
	w.t.Helper()
	webui := w.git("work/parts/svc/src/webui", "show", "HEAD:file")
	root := w.git("work", "describe", "--tags", "--exact-match")
	if _, err := exec.Command("git", "-C", w.path("work"), "symbolic-ref", "-q", "HEAD").Output(); err == nil {
		w.t.Error("the root is on a branch")
	}
	if want := map[string]string{"2026.1.1": "1"}[version]; root != version || webui != version && webui != want {
		w.t.Errorf("at %s with webui %s, want %s", root, webui, version)
	}
	if changes := w.git("work", "status", "--porcelain", "--ignore-submodules=none"); changes != "" {
		w.t.Error(changes)
	}
}

func (w *world) app(out, errs *testkit.Log) *cli.App {
	p := &platform.Platform{Env: w.env, Err: errs, Silence: w.silence}
	return &cli.App{In: strings.NewReader(""), Out: out, Err: errs, Platform: p, HandWritten: []handwritten.Command{Daemon, Sync},
		Store: &index.Store{Platform: p, Dir: w.t.TempDir()}}
}

func (w *world) once(args ...string) (out, errs string, exit int) {
	var o, e testkit.Log
	exit = w.app(&o, &e).Run(context.Background(), append([]string{"checkout-daemon", "--once", "--path", w.path("work")}, args...))
	return o.String(), e.String(), exit
}

func TestOnce(t *testing.T) {
	w := newWorld(t)
	want := func(exit int, out, note string, args ...string) {
		t.Helper()
		gotOut, errs, got := w.once(args...)
		if got != exit || gotOut != out || !strings.Contains(errs, note) {
			t.Errorf("exit %d %q\n%s, want %d %q %q", got, gotOut, errs, exit, out, note)
		}
	}
	want(0, "", "nothing is released yet for wrap")
	w.set(changed("wrap", "p", "2026.1.1", "FINALIZED"))
	want(0, "", "already at 2026.1.1")
	w.bump("2026.1.2")
	w.set(changed("other", "p", "2026.1.2", "FINALIZED"))
	want(0, "", "does not name wrap")
	w.set(changed("wrap", "p", "2026.1.2", "FINALIZED"))
	want(0, "2026.1.2\n", "at 2026.1.2")
	w.at("2026.1.2")

	// The root is there, and a nested submodule is not.
	w.git("work/parts/svc/src/webui", "checkout", "-q", "HEAD~1")
	want(0, "2026.1.2\n", "the submodules of 2026.1.2 are at the commits it recorded")
	w.at("2026.1.2")

	// What stops a move: the paths, named from the root. Untracked files do not.
	w.bump("2026.1.3")
	w.set(changed("wrap", "p", "2026.1.3", "FINALIZED"))
	w.write("work/parts/svc/src/webui/untracked", "x")
	w.write("work/file", "mine")
	w.write("work/parts/svc/file", "mine")
	webui := "work/parts/svc/src/webui"
	w.git(webui, "commit", "-q", "--allow-empty", "-m", "nobody holds it")
	want(1, "", "file (a tracked change); parts/svc (changes in the submodule); parts/svc/src/webui (a commit in the submodule that no branch or tag holds)")
	if got, _ := os.ReadFile(w.path("work/file")); string(got) != "mine" || w.git("work", "describe", "--tags") != "2026.1.2" {
		t.Error("it was touched")
	}
	w.git("work", "checkout", "-q", "file")
	w.git("work/parts/svc", "checkout", "-q", "file")
	w.git(webui, "branch", "kept")
	// A staged gitlink that `ignore = all` hides.
	w.git("work/parts/svc", "checkout", "-q", "HEAD~1")
	w.git("work", "add", "-f", "parts/svc")
	w.git("work", "update-index", "--cacheinfo", "160000,"+w.git("work/parts/svc", "rev-parse", "HEAD")+",parts/svc")
	want(1, "", "parts/svc (a tracked change)")
	w.git("work", "reset", "-q", "--", "parts/svc")
	want(0, "2026.1.3\n", "at 2026.1.3")
	os.Remove(w.path(webui + "/untracked"))
	w.at("2026.1.3")

	w.set(changed("wrap", "p", "--upload-pack=x", "FINALIZED"))
	want(1, "", "is no version of a release")
	w.set(changed("wrap", "p", "2026.1.9", "FINALIZED"))
	want(1, "", "failed (exit code 128)") // no such tag
	w.bump("2026.1.4")
	w.set(changed("wrap", "p", "2026.1.4", "FINALIZED"))
	want(0, "2026.1.4\n", "at 2026.1.4", "--no-submodules")
	if w.git("work/parts/svc", "rev-parse", "HEAD") == w.git("work", "rev-parse", "HEAD:parts/svc") {
		t.Error("--no-submodules moved one")
	}
}

// Neither a commit of the root that nobody holds nor a file that git ignores is
// lost, and nothing is moved then.
func TestTheDaemonLosesNoWork(t *testing.T) {
	w := newWorld(t)
	refused := func(note string) {
		t.Helper()
		before := w.git("work", "rev-parse", "HEAD") + w.git("work/parts/svc", "rev-parse", "HEAD")
		if _, errs, exit := w.once(); exit != 1 || !strings.Contains(errs, note) {
			t.Errorf("exit %d\n%s, want %q", exit, errs, note)
		}
		if w.git("work", "rev-parse", "HEAD")+w.git("work/parts/svc", "rev-parse", "HEAD") != before {
			t.Error("it was moved")
		}
	}
	for _, name := range []string{"wrap", "svc", "webui"} {
		w.write("seed/"+name+"/.gitignore", "*.env\nout/\n")
		w.commit(name)
	}
	w.bump("2026.1.2")
	w.set(changed("wrap", "p", "2026.1.2", "FINALIZED"))
	if _, errs, exit := w.once(); exit != 0 {
		t.Fatal(errs)
	}

	for name, file := range map[string]string{"wrap": "my.env", "svc": "out/a", "webui": "sub/my.env"} {
		w.write("seed/"+name+"/"+file, "theirs")
		w.git("seed/"+name, "add", "-f", file)
		w.commit(name)
	}
	w.bump("2026.1.3")
	w.set(changed("wrap", "p", "2026.1.3", "FINALIZED"))
	mine := map[string]string{"my.env": "my.env", "parts/svc/out": "parts/svc/out", "parts/svc/src/webui/sub/my.env/deep.env": "parts/svc/src/webui/sub/my.env/deep.env"}
	for file, named := range mine {
		w.write("work/"+file, "mine")
		refused(named + " (an untracked file, and the release has one there)")
		if got, _ := os.ReadFile(w.path("work/" + file)); string(got) != "mine" {
			t.Error(file, string(got))
		}
		os.RemoveAll(w.path("work/" + file))
	}
	os.RemoveAll(w.path("work/parts/svc/src/webui/sub"))

	w.git("work", "checkout", "-q", "--detach")
	w.git("work", "commit", "-q", "--allow-empty", "-m", "mine")
	refused("HEAD (a commit that no branch or tag holds)")
	w.git("work", "branch", "kept")
	if _, errs, exit := w.once(); exit != 0 {
		t.Error(errs)
	}
	w.at("2026.1.3")
}

// checkout sync leaves an ignored file too.
func TestSyncOverwritesNoIgnoredFile(t *testing.T) {
	w := newWorld(t)
	w.write("seed/wrap/.gitignore", "*.env\n")
	w.write("seed/wrap/my.env", "theirs")
	w.git("seed/wrap", "add", "-f", "my.env")
	w.commit("wrap")
	w.write("work/.git/info/exclude", "*.env\n")
	w.write("work/my.env", "mine")
	out, errs := &testkit.Log{}, &testkit.Log{}
	app := w.app(out, errs)
	if exit := app.Run(context.Background(), []string{"checkout", "sync", "--path", w.path("work")}); exit != 1 || !strings.Contains(out.String(), "fast-forward refused") {
		t.Error(exit, out, errs)
	}
	if got, _ := os.ReadFile(w.path("work/my.env")); string(got) != "mine" {
		t.Error(string(got))
	}
}

func TestDaemonRefusals(t *testing.T) {
	w := newWorld(t)
	want := func(exit int, note string, args ...string) {
		t.Helper()
		if _, errs, got := w.once(args...); got != exit || !strings.Contains(errs, note) {
			t.Errorf("exit %d\n%s, want %d %q", got, errs, exit, note)
		}
	}
	w.git("work", "remote", "set-url", "origin", "https://host.example/git/an-id")
	want(2, "Pass --repository <name>")
	want(2, "Git has no credential helper for https://host.example", "--repository", "wrap")
	w.env["QITS_PLATFORM"], w.env["QITS_TOKEN"] = "true", ""
	want(2, "does not run in the platform")
}

// Only the last run has a short silence, for its stream says nothing more. One
// that has to say something does it as late as it wants: qits would connect again
// meanwhile, and the event be lost with the connection before (qits-5548).
func TestFollow(t *testing.T) {
	firstWait = 10 * time.Millisecond
	defer func() { firstWait, silence = time.Second, time.Minute }()
	w := newWorld(t)
	var out, errs testkit.Log
	ctx, stop := context.WithCancel(t.Context()) // else a failed wait leaves the stream open, and the server waits for it
	ended := make(chan int)
	go func() { ended <- w.app(&out, &errs).Run(ctx, []string{"checkout-daemon", "--path", w.path("work")}) }()
	errs.Wait(t, "connected to")

	send := func(event string) { w.frames <- "id: 1\ndata: " + event + "\n\n" }
	w.bump("2026.1.5")
	send(changed("other", "p", "2026.1.5", "FINALIZED"))
	send(changed("wrap", "p", "2026.1.5", "RELEASED"))
	send("nonsense")
	send(changed("wrap", "p", "2026.1.5", "FINALIZED"))
	out.Wait(t, "2026.1.5\n")
	w.at("2026.1.5")
	send(changed("wrap", "p", "2026.1.1", "FINALIZED"))
	errs.Wait(t, "2026.1.1 is older than 2026.1.5")

	// The origin may name the project by its uuid, so not by this slug: the query knows.
	w.bump("2026.1.6")
	w.set(changed("wrap", "slug", "2026.1.6", "FINALIZED"))
	send(changed("wrap", "slug", "2026.1.6", "FINALIZED"))
	out.Wait(t, "2026.1.6\n")

	// Local changes stop one move, and not the watch.
	w.write("work/file", "mine")
	w.bump("2026.1.7")
	send(changed("wrap", "p", "2026.1.7", "FINALIZED"))
	errs.Wait(t, "file (a tracked change)")
	w.git("work", "checkout", "-q", "file")

	// A release while it was not connected.
	w.set(changed("wrap", "p", "2026.1.7", "FINALIZED"))
	w.frames <- "end"
	out.Wait(t, "2026.1.7\n")
	errs.Wait(t, "connected again to")
	w.at("2026.1.7")
	w.mu.Lock()
	w.status = 502
	w.mu.Unlock()
	w.frames <- "end"
	errs.Wait(t, "HTTP 502")
	w.mu.Lock()
	w.status = 403
	w.mu.Unlock()
	if exit := <-ended; exit != 1 || !strings.Contains(errs.String(), "HTTP 403") {
		t.Error(exit, errs.String())
	}
	if out.String() != "2026.1.5\n2026.1.6\n2026.1.7\n" {
		t.Error(out.String())
	}
	w.status, silence = 200, 300*time.Millisecond
	go func() { ended <- w.app(&out, &errs).Run(ctx, []string{"checkout-daemon", "--path", w.path("work")}) }()
	errs.Wait(t, "already at")
	errs.Wait(t, "not even a keepalive")
	stop()
	if exit := <-ended; exit != 0 || !strings.HasSuffix(errs.String(), "stopped\n") {
		t.Error(exit, errs.String())
	}
}

// A quiet event stream is not cut short by platform.Platform.Silence.
func TestAStreamMayBeSilent(t *testing.T) {
	firstWait = 10 * time.Millisecond
	t.Cleanup(func() { firstWait, silence = time.Second, time.Minute })
	w := newWorld(t)
	w.silence = 20 * time.Millisecond
	w.bump("2026.1.2")

	var out, errs testkit.Log
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan int, 1)
	go func() { ended <- w.app(&out, &errs).Run(ctx, []string{"checkout-daemon", "--path", w.path("work")}) }()
	errs.Wait(t, "connected to")

	time.Sleep(150 * time.Millisecond)
	w.frames <- "data: " + changed("wrap", "p", "2026.1.2", "FINALIZED") + "\n\n"
	out.Wait(t, "2026.1.2\n")
	stop()
	if exit := <-ended; exit != 0 {
		t.Errorf("exit %d\n%s", exit, errs.String())
	}
	w.mu.Lock()
	streams := w.streams
	w.mu.Unlock()
	if streams != 1 || strings.Contains(errs.String(), "reconnecting") || strings.Contains(errs.String(), "nothing more came") {
		t.Errorf("streams=%d\n%s", streams, errs.String())
	}
}

func TestOlder(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"2026.1020.72749", "2026.1020.103656", true}, {"2026.1020.103656", "2026.1020.72749", false}, {"1.0.0", "", false}, {"x", "1.0.0", false}, {"1.0.0", "1.0.0", false}} {
		if older(c.a, c.b) != c.want {
			t.Error(c)
		}
	}
}

// `checkout sync` finds the daemon by the words of its command line.
func TestTheDaemonIsFound(t *testing.T) {
	proc, root := t.TempDir(), t.TempDir()
	process := func(pid, cwd string, args ...string) {
		os.Mkdir(filepath.Join(proc, pid), 0o755)
		os.WriteFile(filepath.Join(proc, pid, "cmdline"), []byte(strings.Join(args, "\x00")+"\x00"), 0o644)
		os.Symlink(cwd, filepath.Join(proc, pid, "cwd"))
	}
	process("self", root, "qits", "checkout-daemon")
	process("1", root, "sh", "-c", "qits checkout-daemon --path "+root)
	process("2", root, "qits", "checkout", "sync")
	process("3", "/", "qits", "checkout-daemon")
	if pid := daemonOf(root, proc); pid != "" {
		t.Error(pid)
	}
	process("4", "/", "/usr/bin/qits", "checkout-daemon", "--path", root)
	if pid := daemonOf(root, proc); pid != "4" {
		t.Error(pid)
	}
	os.RemoveAll(filepath.Join(proc, "4"))
	process("5", filepath.Dir(root), "qits", "checkout-daemon", "--path="+filepath.Base(root))
	if pid := daemonOf(root, proc); pid != "5" {
		t.Error(pid)
	}
}
