package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

var t0 = time.Date(2026, 10, 15, 10, 0, 0, 0, time.UTC)

type desk struct {
	env     platform.Env
	dir     string
	now     time.Time
	binary  string
	started int
}

func newDesk(t *testing.T) *desk {
	home := testkit.SignIn(t, "https://idp.qits.example.org/idp", time.Hour, time.Hour)
	return &desk{env: platform.Env{"XDG_CONFIG_HOME": home}, dir: filepath.Join(home, "qits"), now: t0, binary: "/bin/qits"}
}

func (d *desk) before(line string) string {
	return Before(d.env, strings.Fields(line), d.binary, d.now, func(args ...string) {
		if strings.Join(args, " ") == "update --background" {
			d.started++
		}
	})
}

func (d *desk) want(t *testing.T, name string, started int) {
	t.Helper()
	if d.started != started {
		t.Errorf("%s: %d checks, not %d", name, d.started, started)
	}
}

func TestOneCheckAnHour(t *testing.T) {
	d := newDesk(t)
	d.before("projects list")
	d.want(t, "first", 1)
	raw, _ := os.ReadFile(stateFile(d.dir))
	if string(raw) != `{"checkedAt":"2026-10-15T10:00:00Z"}`+"\n" {
		t.Error(string(raw))
	}
	if info, _ := os.Stat(stateFile(d.dir)); info.Mode() != 0o600 {
		t.Error(info.Mode())
	}
	d.now = t0.Add(59 * time.Minute)
	d.before("work list")
	d.want(t, "within the hour", 1)
	d.now = t0.Add(time.Hour)
	d.before("work list")
	d.want(t, "after the hour", 2)
	d.now = t0.Add(time.Hour - time.Second)
	d.before("work list")
	d.want(t, "started a moment before", 2)
	d.now = t0
	d.before("work list")
	d.want(t, "a clock set back", 3)
}

func TestWhereNoCheckStarts(t *testing.T) {
	d := newDesk(t)
	if err := (state{failure: "it failed"}).write(d.dir); err != nil {
		t.Fatal(err)
	}
	silent := func(name, line string) {
		t.Helper()
		if said := d.before(line); said != "" {
			t.Error(name, said)
		}
		d.want(t, name, 0)
	}
	for _, line := range []string{"", "update", "update --background", "session-daemon", "checkout-daemon --path /x", "git-credential get",
		"docker-credential get", "agents claude hook work-links", "help skill", "--help", "-V", "projects list --help", "work -h", "work --version"} {
		silent(line, line)
	}
	for _, setting := range []string{"QITS_PLATFORM=true", "QITS_TOKEN=x", "QITS_TOKEN_FILE=/x", "QITS_MCP_SERVICE=",
		"QITS_AUTO_UPDATE=false", "QITS_AUTO_UPDATE=0", "QITS_AUTO_UPDATE= Off ", "QITS_AUTO_UPDATE=NO"} {
		name, value, _ := strings.Cut(setting, "=")
		d.env[name] = value
		silent(setting, "projects list")
		delete(d.env, name)
	}
	d.binary = ""
	silent("no installation", "projects list")
	d.binary = "/bin/qits"
	os.Rename(filepath.Join(d.dir, "t.json"), filepath.Join(d.dir, "away"))
	silent("no session", "projects list")
	os.Rename(filepath.Join(d.dir, "away"), filepath.Join(d.dir, "t.json"))
	if said := d.before("projects list"); said != "it failed" {
		t.Error(said)
	}
	d.want(t, "at last", 1)
}

func TestTheLastFailureIsSaidOnce(t *testing.T) {
	d := newDesk(t)
	if err := (state{t0, "it failed"}).write(d.dir); err != nil {
		t.Fatal(err)
	}
	if said := d.before("projects list"); said != "it failed" {
		t.Error(said)
	}
	if said := d.before("projects list"); said != "" {
		t.Error(said)
	}
	d.want(t, "not due", 0)
	if got := readState(d.dir); got != (state{checkedAt: t0}) {
		t.Error(got)
	}
}

// As the Java CLI writes it, and as nobody does.
func TestReadState(t *testing.T) {
	d := newDesk(t)
	for raw, want := range map[string]state{
		`{"checkedAt":"2026-10-15T10:00:00.000000007Z","failure":"x"}`: {t0.Add(7), "x"},
		`{"checkedAt":"yesterday","failure":"x"}`:                      {failure: "x"},
		`{"checkedAt":7,"failure":["x"]}`:                              {},
		`{"failure":"  "}`:                                             {},
		`[]`:                                                           {},
		`not json`:                                                     {},
	} {
		os.WriteFile(stateFile(d.dir), []byte(raw), 0o600)
		if got := readState(d.dir); !got.checkedAt.Equal(want.checkedAt) || got.failure != want.failure {
			t.Errorf("%s: %v", raw, got)
		}
	}
	os.WriteFile(stateFile(d.dir), []byte("not json"), 0o600)
	d.before("projects list")
	d.want(t, "unreadable", 1)
}

// Processes, for the lock is between processes.
func TestManyCommandsMakeOneCheck(t *testing.T) {
	d := newDesk(t)
	started := filepath.Join(t.TempDir(), "started")
	var children []*exec.Cmd
	for range 40 {
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "BEFORE_IN="+d.env["XDG_CONFIG_HOME"], "STARTED="+started)
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		children = append(children, child)
	}
	for _, child := range children {
		if err := child.Wait(); err != nil {
			t.Error(err)
		}
	}
	if raw, _ := os.ReadFile(started); string(raw) != "x" {
		t.Errorf("%d checks", len(raw))
	}
}

func TestMain(m *testing.M) {
	if home := os.Getenv("BEFORE_IN"); home != "" {
		time.Sleep(time.Until(time.Now().Truncate(500 * time.Millisecond).Add(500 * time.Millisecond))) // together
		Before(platform.Env{"XDG_CONFIG_HOME": home}, []string{"work", "list"}, "/bin/qits", time.Now(), func(...string) {
			file, err := os.OpenFile(os.Getenv("STARTED"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				file.WriteString("x")
				file.Close()
			}
		})
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// While somebody has the lock no other command checks, and none waits.
func TestTheLockIsNotWaitedFor(t *testing.T) {
	d := newDesk(t)
	lock, err := private.TryAcquire(lockFile(d.dir))
	if err != nil {
		t.Fatal(err)
	}
	d.before("projects list")
	d.want(t, "locked", 0)
	lock.Release()
	d.before("projects list")
	d.want(t, "free", 1)
}

func TestNoRecordNoCheck(t *testing.T) {
	d := newDesk(t)
	os.Mkdir(stateFile(d.dir), 0o700) // cannot be written
	d.before("projects list")
	d.want(t, "no record", 0)
}
