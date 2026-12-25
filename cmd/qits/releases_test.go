package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// scene is what the compare tool cannot show: a log that grows, files and a
// terminal.
type scene struct {
	name, stdin, line string
	answers           []string
	asked             []string // but for the reads that find the project and the repository
	out               []string // lines of stdout
	exit              int
	// generated: the command comes from the service's spec, which the Go CLI
	// reads again in the background, as nothing says when it was last read.
	generated bool
}

const specRead = "GET /release/q/openapi"

const aStep = `{"step":{"id":7,"repository":"ci","requestQualifiedId":"ci-rr-1","state":`

var scenes = []scene{
	{name: "create", generated: true, line: "release-request --project qits --repository ci create --branch x --priority high -o json",
		answers: []string{"POST /release/api/repositories/ci/release-requests?project=qits", `{"request":{"id":"u"}}`},
		asked:   []string{`POST /release/api/repositories/ci/release-requests?project=qits {"branch":"x","priority":"high"}`},
		out:     []string{"{", `  "request" : {`, `    "id" : "u"`, "  }", "}"}},
	// The branch is never taken from the folder the command runs in.
	{name: "create without a branch", line: "release-request --project qits --repository ci create", exit: 2},
	{name: "create without a repository", line: "release-request --project qits create --branch x", exit: 2},
	// Blank is an unset variable of a script, not a wish for the default: nothing is sent.
	{name: "approve without a sha in its variable", line: "release-request --project qits approve --request ci-rr-1 --sha=", exit: 2},
	{name: "decline without a sha in its variable", line: "release-request --project qits decline --request ci-rr-1 --sha=", exit: 2},
	{name: "hold without a request in its variable", line: "release-request --project qits --repository ci hold-deploy --request=", exit: 2},
	{name: "regenerate without a request in its variable", line: "release-request --project qits --repository ci regenerate tapes --request=", exit: 2},
	{name: "approve what is there", generated: true, line: "release-request --project qits approve --request ci-rr-1 -o json",
		answers: []string{"POST /release/api/repositories/-/release-requests/ci-rr-1/approve?project=qits", `{"request":{"id":"u"}}`},
		asked:   []string{`POST /release/api/repositories/-/release-requests/ci-rr-1/approve?project=qits {"mergedSha":"current"}`}},
	{name: "follow", line: "release-request --project qits step 7 --follow",
		answers: []string{"GET /release/api/projects/qits/steps/7", aStep + `"RUNNING"}}`, "GET /release/api/projects/qits/steps/7", aStep + `"FAILED","exitCode":3,"finishedAt":"2026-12-22T10:00:00Z","durationSeconds":61}}`,
			"GET /release/api/repositories/-/release-requests/-/steps/7/log", `{"text":"2026-12-22T10:00:01Z a\n2026-12-22T10:00:02Z b\n","source":"LIVE","next":"n"}`,
			"GET /release/api/repositories/-/release-requests/-/steps/7/log?after=n", `{"text":"2026-12-22T10:00:01Z a\n2026-12-22T10:00:02Z b\n2026-12-22T10:00:03Z c\n","source":"STORED"}`},
		asked: []string{"GET /release/api/projects/qits/steps/7", "GET /release/api/repositories/-/release-requests/-/steps/7/log",
			"GET /release/api/projects/qits/steps/7", "GET /release/api/repositories/-/release-requests/-/steps/7/log?after=n"},
		out: []string{"--- following the log of step 7; Ctrl-C stops ---", "2026-12-22T10:00:01Z a", "2026-12-22T10:00:02Z b",
			"--- the container is gone; the rest of the log, as kept when the step ended ---", "2026-12-22T10:00:03Z c", "--- step 7 ended: FAILED, exit 3, took 1m01s ---"}},
	{name: "log of two pages", line: "release-request --project qits step 7 --logs -o json",
		answers: []string{"GET /release/api/projects/qits/steps/7", aStep + `"RUNNING"}}`,
			"GET /release/api/repositories/-/release-requests/-/steps/7/log", `{"text":"a\n","source":"LIVE","truncated":true,"next":"n/1"}`,
			"GET /release/api/repositories/-/release-requests/-/steps/7/log?after=n%2F1", `{"text":"b\n","source":"LIVE","next":"n2"}`},
		asked: []string{"GET /release/api/projects/qits/steps/7", "GET /release/api/repositories/-/release-requests/-/steps/7/log", "GET /release/api/repositories/-/release-requests/-/steps/7/log?after=n%2F1"},
		out:   []string{`    "text" : "a\nb\n",`, `    "cut" : false`}},
	{name: "sign in to a remote", line: "repositories --project qits remote-login",
		answers: []string{"POST /githost/api/projects/qits/repositories/backup-sync", `202 {"scheduled":1}`},
		asked:   []string{"POST /githost/api/projects/qits/repositories/backup-sync"},
		out:     []string{"enter the code X"}},
}

// play runs the scenes with one program, each against services of its own.
// refreshes says whether the program reads specs in the background.
func play(t *testing.T, binary string, refreshes bool) {
	for _, s := range scenes {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			services := testkit.NewServices(t, append([]string{
				"GET /projects/api/projects", `{"entries":[{"project":{"slug":"qits"}}]}`,
				"GET /githost/api/projects/qits/repositories", `{"wrapper":{"repositoryName":"ci"},"entries":[{"repository":{"id":"r1","name":"ci","backupUrl":"https://github.com/o/ci"}}]}`,
			}, s.answers...)...)
			services.Handle("/githost/api/repositories/r1/remote-login", func(c *websocket.Conn) {
				_ = c.Write(t.Context(), websocket.MessageText, []byte("enter the code X\r\n"))
				_ = c.Close(websocket.StatusNormalClosure, "")
			})
			out, errs, exit := start(t, binary, services, t.TempDir(), s.stdin, s.line)
			if exit != s.exit {
				t.Errorf("exit %d, want %d: %s", exit, s.exit, errs)
			}
			// The spec is read at the same time as the command calls, so it has
			// no place in the order. It is read once or never.
			reads, wanted := 0, 0
			if s.generated && refreshes {
				wanted = 1
			}
			asked := slices.DeleteFunc(services.Asked(), func(request string) bool {
				if request == specRead {
					reads++
					return true
				}
				return request == "GET /projects/api/projects" || request == "GET /githost/api/projects/qits/repositories"
			})
			if !slices.Equal(asked, s.asked) {
				t.Errorf("asked\n%s\nwant\n%s", strings.Join(asked, "\n"), strings.Join(s.asked, "\n"))
			}
			if reads != wanted {
				t.Errorf("the spec was read %d times, want %d", reads, wanted)
			}
			lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
			at := 0
			for _, want := range s.out {
				next := slices.Index(lines[at:], want)
				if next < 0 {
					t.Fatalf("no line %q in\n%s%s", want, out, errs)
				}
				at += next + 1
			}
		})
	}
	t.Run("export", func(t *testing.T) {
		t.Parallel()
		services := testkit.NewServices(t, "GET /release/api/signing-keys/android", `{"certificateSha256":"AA:BB"}`,
			"POST /release/api/signing-keys/android/export", `{"keystore":"a2V5","password":"s3cret"}`)
		dir := t.TempDir()
		out, errs, exit := start(t, binary, services, dir, "AA:BB\n", "signing-keys export --out keys")
		if exit != 0 || !strings.HasSuffix(out, "keys/qits-android-signing.p12\nkeys/qits-android-signing.password\n") || strings.Contains(out+errs, "s3cret") {
			t.Error(exit, out, errs)
		}
		for name, want := range map[string]string{"p12": "key", "password": "s3cret\n"} {
			file := filepath.Join(dir, "keys/qits-android-signing."+name)
			raw, err := os.ReadFile(file)
			if err != nil || string(raw) != want {
				t.Errorf("%s: %q %v", name, raw, err)
			} else if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
				t.Error(name, info.Mode())
			}
		}
		services.Asked()
		_, errs, exit = start(t, binary, services, dir, "", "signing-keys export --out keys --confirm AA:BB")
		if want := "keys/qits-android-signing.p12 exists already; nothing was exported. Move it away first.\n"; exit != 1 || errs != want || len(services.Asked()) > 0 {
			t.Errorf("exit %d %q", exit, errs)
		}
	})
}

// start runs the program in the folder, with a home of its own. It returns when
// the processes that the program left in the background have ended too: they
// call the same services, at any time until then.
func start(t *testing.T, binary string, services *testkit.Services, dir, stdin, line string) (out, errs string, exit int) {
	command := exec.Command(binary, strings.Fields(line)...)
	command.Dir = dir
	command.Env = []string{"HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "TZ=UTC", "QITS_AUTO_UPDATE=off", "QITS_DOMAIN=qits.example.org"}
	for name, value := range services.Env() {
		command.Env = append(command.Env, name+"="+value)
	}
	command.Stdin = strings.NewReader(stdin)
	var o, e strings.Builder
	command.Stdout, command.Stderr = &o, &e
	// Each of these processes inherits the pipe's end, and nobody writes to it.
	ended, inherited, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer ended.Close()
	command.ExtraFiles = []*os.File{inherited}
	err = command.Start()
	inherited.Close()
	if err != nil {
		t.Fatal(err)
	}
	_ = command.Wait()
	if _, err := io.Copy(io.Discard, ended); err != nil {
		t.Error(err)
	}
	return o.String(), e.String(), command.ProcessState.ExitCode()
}

func TestTheReleaseCommands(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "qits")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	play(t, binary, true)
}

// A repository around it changes nothing: Java, too, reads no name from one.
func TestTheCheckoutIsNotAsked(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "qits")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "ticket/qits-1"}, {"remote", "add", "origin", "https://githost.qits.example.org/git/qits/ci"}} {
		git := exec.Command("git", args...)
		git.Dir, git.Env = dir, []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
		if out, err := git.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	services := testkit.NewServices(t)
	_, errs, exit := start(t, binary, services, dir, "", "release-request create")
	if want := "Missing required options: '--branch=<branch>', '--project=<project>', '--repository=<repository>'"; exit != 2 || !strings.HasPrefix(errs, want) || len(services.Asked()) > 0 {
		t.Error(fmt.Sprint(exit, " ", errs))
	}
}
