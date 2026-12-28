// Package machine is a workstation for tests: a home, fake programs that write
// down how they were started, and a platform. No test on it reaches the real
// Docker, systemd, network setup or files of the person.
package machine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// Machine is one workstation.
type Machine struct {
	t *testing.T
	// Root holds home, bin (the PATH) and state (of the fake programs).
	Root string
	// Program is the qits to run.
	Program string
	Env     map[string]string
	URL     string

	mu      sync.Mutex
	Answers map[string]string // "GET /path" to an answer, with a status before it
	// AfterStop is what the agent of a node says at /healthz once the companion
	// is stopped; "" is no agent. From its first answer it has the port, so that
	// `docker start` fails, until its proxy is switched off.
	AfterStop string
	ProxyOff  bool // the node's; the platform switches it
	// Broken is a path that answers 502 while the agent has the port.
	Broken   string
	requests []string
	idp      int // the good refresh token
	server   *httptest.Server
}

// Key is what the fake companion makes.
var Key = strings.Repeat("A", 43) + "="

// New is a workstation that nobody has signed in to.
func New(t *testing.T, program string) *Machine {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// A script that each test writes itself is sometimes "busy" when tests run in parallel.
	_, here, _, _ := runtime.Caller(0)
	fake := filepath.Join(filepath.Dir(here), "fake.sh")
	m := &Machine{t: t, Root: root, Program: program, Answers: map[string]string{}}
	for _, dir := range []string{"home", "bin", "state", "tmp", "home/.config"} {
		if err := os.MkdirAll(m.Path(dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(m.Path("home/.config/qits"), 0o700); err != nil {
		t.Fatal(err)
	}
	m.Write("state/docker.keygen", "0\nmade a key\n"+Key+"\n", 0o644)
	m.Write("state/docker.configure", "0\n", 0o644)
	m.Write("state/docker.inspect", "0\n", 0o644)
	for _, name := range []string{"docker", "systemctl", "wslview", "xdg-open"} {
		if err := os.Symlink(fake, m.Path("bin/"+name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"git", "sh", "cat"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, m.Path("bin/"+name)); err != nil {
			t.Fatal(err)
		}
	}
	m.server = httptest.NewServer(m)
	t.Cleanup(m.server.Close)
	m.URL = m.server.URL
	m.Env = map[string]string{"HOME": m.Path("home"), "XDG_CONFIG_HOME": m.Path("home/.config"), "PATH": m.Path("bin"),
		"XDG_CACHE_HOME": m.Path("cache"), "TMPDIR": m.Path("tmp"), "FAKES": m.Path("state"), "TZ": "UTC", "LANG": "C.UTF-8",
		"QITS_AUTO_UPDATE": "off", "GIT_CONFIG_NOSYSTEM": "1", "QITS_GIT_HOST_URL": "https://githost.qits.example.test",
		"QITS_URL_LANDING": "https://qits.example.test"}
	for _, app := range []string{"ARTIFACTS", "NETWORK_ACCESS", "ONBOARDING", "PROJECTS", "GITHOST", "RELEASE", "WORKSPACES", "EVENTS", "CERTIFICATES", "NODES"} {
		m.Env["QITS_"+app+"_URL"] = m.URL
	}
	return m
}

// Path is below Root.
func (m *Machine) Path(name string) string { return filepath.Join(m.Root, name) }

// Write makes a file below Root.
func (m *Machine) Write(name, content string, mode os.FileMode) {
	m.t.Helper()
	path := m.Path(name)
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		err = os.WriteFile(path, []byte(strings.ReplaceAll(content, "<root>", m.Root)), mode)
	}
	if err == nil {
		err = os.Chmod(path, mode)
	}
	if err != nil {
		m.t.Fatal(err)
	}
}

// Read is a file below Root, or "".
func (m *Machine) Read(name string) string {
	raw, _ := os.ReadFile(m.Path(name))
	return string(raw)
}

// Git runs git in the folder, with fixed names and times.
func (m *Machine) Git(dir string, args ...string) string {
	m.t.Helper()
	command := exec.Command("git", append([]string{"-C", m.Path(dir), "-c", "protocol.file.allow=always"}, args...)...)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + m.Path("home"), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@b",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@b", "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z"}
	out, err := command.CombinedOutput()
	if err != nil {
		m.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (m *Machine) Remove(name string) { os.RemoveAll(m.Path(name)) }

const layout = "2006-01-02T15:04:05Z"

// SignIn writes a session whose access token has the time left.
func (m *Machine) SignIn(left time.Duration) {
	m.Write("home/.config/qits/t.json", m.session(left, time.Hour, ""), 0o600)
}

// SignInGit writes a sign-in for the origin.
func (m *Machine) SignInGit(origin string, left time.Duration) {
	m.Write("home/.config/qits/git.json", fmt.Sprintf(`{"credentials": {%q: %s}}`, origin, m.session(left, time.Hour, origin)), 0o600)
}

func (m *Machine) session(left, end time.Duration, origin string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	fields := map[string]string{"idpUrl": m.URL + "/idp", "clientId": "qits-cli",
		"accessToken": fmt.Sprintf("access-%d", m.idp), "accessExpiresAt": time.Now().Add(left).UTC().Format(layout),
		"refreshToken": fmt.Sprintf("refresh-%d", m.idp), "refreshExpiresAt": time.Now().Add(end).UTC().Format(layout)}
	if origin != "" {
		fields["clientId"], fields["gitOrigin"] = "qits-git-workstation", origin
	}
	raw, _ := json.Marshal(fields)
	return string(raw)
}

// ServeHTTP is the platform. Its idp takes each refresh token once.
func (m *Machine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	defer m.mu.Unlock()
	auth := ""
	if value := r.Header.Get("Authorization"); value != "" {
		auth = " [" + value + "]"
	}
	if value := r.Header.Get("Qits-Key"); value != "" {
		auth += " [Qits-Key " + value + "]"
	}
	if r.URL.Path != "/healthz" { // polled
		m.requests = append(m.requests, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+auth+" "+string(body)))
	}
	said, known := m.Answers[r.Method+" "+r.URL.Path]
	const taken = "state/docker.start"
	if known && r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/proxy") && strings.HasPrefix(said, "200") {
		if m.ProxyOff = strings.Contains(string(body), "off"); m.ProxyOff {
			m.Remove(taken)
		}
	}
	if m.AfterStop != "" && !m.ProxyOff && r.URL.Path == "/healthz" {
		log := m.Read("state/log")
		if m.Read(taken) != "" || strings.LastIndex(log, "docker|stop|") > strings.LastIndex(log, "docker|start|") {
			said = m.AfterStop
			m.Write(taken, "1\nBind for 127.0.0.1:47813 failed: port is already allocated\n", 0o644)
		}
	}
	switch {
	case m.Broken == r.URL.Path && m.Read("state/docker.start") != "":
		said = "502 {}"
	case known:
	case r.URL.Path == "/idp/token":
		said = m.token(string(body))
	case r.URL.Path == "/healthz":
		said = `200 {"peerId":"peer-1"}` // the companion
	default:
		said = "404 {}"
	}
	var status int
	code, text, _ := strings.Cut(said, " ")
	fmt.Sscan(code, &status)
	if status == 503 {
		w.Header().Set("Retry-After", "7")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, strings.ReplaceAll(text, "<url>", m.URL))
}

func (m *Machine) token(form string) string {
	if !strings.Contains(form, "code=good") && !strings.Contains(form+"&", fmt.Sprintf("refresh_token=refresh-%d&", m.idp)) {
		return `400 {"error":"invalid_grant","error_description":"spent"}`
	}
	m.idp++
	return fmt.Sprintf(`200 {"access_token":"access-%d","expires_in":900,"refresh_token":"refresh-%[1]d","refresh_expires_in":86400}`, m.idp)
}

// Result is what a run did.
type Result struct {
	Exit              int
	Out, Err          string
	Started, Requests []string // programs, and calls to the platform
	Files             map[string]string
}

// Command is qits, not started yet.
func (m *Machine) Command(args ...string) *exec.Cmd {
	command := exec.Command(m.Program, args...)
	command.Dir = m.Path("home")
	if folder := testkit.CoverFolder(m.t); folder != "" {
		command.Env = append(command.Env, "GOCOVERDIR="+folder)
	}
	for name, value := range m.Env {
		command.Env = append(command.Env, name+"="+strings.ReplaceAll(value, "<root>", m.Root))
	}
	return command
}

// Run runs qits to its end.
func (m *Machine) Run(stdin string, args ...string) Result {
	m.t.Helper()
	os.Remove(m.Path("state/log"))
	m.mu.Lock()
	m.requests = nil
	m.mu.Unlock()
	command := m.Command(args...)
	command.Stdin = strings.NewReader(stdin)
	var out, errs bytes.Buffer
	command.Stdout, command.Stderr = &out, &errs
	if err := command.Start(); err != nil {
		m.t.Fatal(err)
	}
	stop := time.AfterFunc(time.Minute, func() { command.Process.Kill() })
	command.Wait()
	stop.Stop()
	m.mu.Lock()
	defer m.mu.Unlock()
	result := Result{Exit: command.ProcessState.ExitCode(), Out: m.Plain(out.String()), Err: m.Plain(errs.String()), Files: m.files()}
	for _, request := range m.requests {
		result.Requests = append(result.Requests, m.Plain(request))
	}
	if log := m.Read("state/log"); log != "" {
		result.Started = strings.Split(strings.TrimSpace(m.Plain(log)), "\n")
	}
	return result
}

var (
	moment  = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(\.\d+)?(Z| UTC|\+00:00)?`)
	scratch = regexp.MustCompile(`\S*/qits-companion-\d+\.tar`)
	random  = regexp.MustCompile(`((?:code_challenge|state|code_verifier)=)[A-Za-z0-9_-]{20,}|127\.0\.0\.1(:|%3A)\d+(/|%2F)callback`)
)

// Plain is the text without what differs from run to run.
func (m *Machine) Plain(text string) string {
	text = strings.ReplaceAll(text, strings.TrimPrefix(m.URL, "http://"), "<host>")
	text = strings.ReplaceAll(text, url.QueryEscape(strings.TrimPrefix(m.URL, "http://")), "<host>")
	text = strings.ReplaceAll(text, m.Program, "<qits>")
	text = strings.ReplaceAll(text, filepath.Dir(m.Program), "<bin>")
	text = strings.ReplaceAll(text, m.Root, "<root>")
	text = strings.ReplaceAll(text, "<port>"+m.URL[strings.LastIndex(m.URL, ":")+1:]+"<", "<port>-<")
	text = scratch.ReplaceAllString(text, "<scratch>")
	return random.ReplaceAllString(moment.ReplaceAllString(text, "<time>"), "${1}<random>")
}

// files are the content, kind and mode of all files of the home, and the
// helper beside qits. Our own JSON counts by its fields.
func (m *Machine) files() map[string]string {
	files := map[string]string{}
	filepath.WalkDir(m.Path("home"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || strings.HasSuffix(path, ".lock") || entry.Name() == "update.json" {
			return nil
		}
		name, _ := filepath.Rel(m.Path("home"), path)
		if entry.IsDir() && slices.Contains([]string{".git", "repos"}, entry.Name()) {
			return filepath.SkipDir
		}
		files[name] = m.describe(path)
		return nil
	})
	files["docker-credential-qits"] = m.describe(filepath.Join(filepath.Dir(m.Program), "docker-credential-qits"))
	return files
}

func (m *Machine) describe(path string) string {
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		return "none"
	case info.Mode()&os.ModeSymlink != 0:
		to, _ := os.Readlink(path)
		return "-> " + m.Plain(to)
	case info.IsDir():
		return info.Mode().String()
	}
	raw, _ := os.ReadFile(path)
	if strings.HasSuffix(filepath.Dir(path), "/qits") && strings.HasSuffix(path, ".json") {
		var value any
		if json.Unmarshal(raw, &value) == nil {
			raw, _ = json.Marshal(withoutNull(value))
		}
	}
	return info.Mode().String() + "\n" + m.Plain(string(raw))
}

func withoutNull(value any) any {
	if fields, ok := value.(map[string]any); ok {
		for name, field := range fields {
			if field == nil {
				delete(fields, name)
			} else {
				withoutNull(field)
			}
		}
	}
	return value
}
