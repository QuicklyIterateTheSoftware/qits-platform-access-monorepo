package adhoc

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// The real program from the F12 list on (qits-5299): it installs a newer qits,
// becomes it, and that one updates the container. Docker, the platform and the
// registry are the fakes; every address of the process is one of theirs.
func TestTheRealProgramUpdatesItself(t *testing.T) {
	const old, next = "2026.7001.7001", "2026.7001.7002"
	bin := t.TempDir()
	installed := filepath.Join(bin, "qits")
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.version="+old, "-o", installed, "../../cmd/qits").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	raw, err := os.ReadFile(installed)
	if err != nil {
		t.Fatal(err)
	}
	registry := testkit.NewRegistry(t, next, bytes.ReplaceAll(raw, []byte(old), []byte(next)))
	at, err := url.Parse(registry.URL)
	if err != nil {
		t.Fatal(err)
	}
	image := at.Host + "/qits/workspace:"

	b := newBench(t, echo)
	b.docker.do(func() { b.docker.images[image+"1"], b.docker.images[image+"2"] = true, true })
	b.cloud.do(func() {
		b.cloud.spec["image"] = image + "1"
		b.cloud.daemon, b.cloud.image = "1", "2"
		b.cloud.agents["a"] = &placed{ID: "a", Name: "adhoc-a", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Activity: "BUSY", Running: true, Created: time.Now()}
		b.cloud.leases["lease-1"] = "QUEUED"
	})
	env := b.call.Platform.Env
	delete(env, "QITS_TOKEN") // a workstation has a session
	env["XDG_CONFIG_HOME"] = testkit.SignIn(t, b.cloud.URL+"/idp", time.Hour, 2*time.Hour)
	env["QITS_ARTIFACTS_URL"], env["TMPDIR"] = registry.URL, t.TempDir()
	w := b.workspace(t, "ws-7", "lease-1")
	background := w.file(".background.lock")

	p := newPerson(t, b)
	mode := func() unix.Termios {
		mode, err := unix.IoctlGetTermios(int(p.theirs.Fd()), unix.TCGETS)
		if err != nil {
			t.Fatal(err)
		}
		return *mode
	}
	before := mode()
	qits := exec.Command(installed, "agents", "adhoc", "restore", "adhoc-a")
	for name, value := range env {
		qits.Env = append(qits.Env, name+"="+value)
	}
	qits.Stdin, qits.Stdout, qits.Stderr = p.theirs, p.theirs, p.theirs
	qits.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := qits.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- qits.Wait() }()
	t.Cleanup(func() { // the background processes outlive their terminal
		_ = qits.Process.Kill()
		links, _ := filepath.Glob("/proc/[0-9]*/exe")
		for _, link := range links {
			if file, _ := os.Readlink(link); strings.HasPrefix(file, bin+"/") {
				pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(link)))
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	// runs is the file that the process runs, also when it was replaced.
	runs := func(pid int) os.FileInfo {
		info, err := os.Stat(fmt.Sprintf("/proc/%d/exe", pid))
		if err != nil {
			return nil
		}
		return info
	}
	is := func(pid int, file os.FileInfo) bool { now := runs(pid); return now != nil && os.SameFile(now, file) }
	first, err := os.Stat(installed)
	if err != nil {
		t.Fatal(err)
	}
	holds := func() int { pid, _ := private.Holder(background); return pid }

	eventually(t, "the agent", func() bool { return p.sees("ready-command-a") })
	eventually(t, "the old background process", func() bool { return is(holds(), first) })
	oldHolder := holds()
	p.types("\x1b[24~")
	eventually(t, "the list", func() bool { return p.sees("Update the workspace and qits") })
	p.types("\r")
	eventually(t, "the question", func() bool { return p.sees("Before that, qits goes to " + next) })
	p.types("\r")
	eventually(t, "the agent in the new container", func() bool { return p.sees("ready-resumed-a") })
	eventually(t, "the new lease runs", func() bool { return b.cloud.state("lease-2") == stateRunning })

	second, err := os.Stat(installed)
	if err != nil || os.SameFile(first, second) {
		t.Fatal("nothing was installed", err)
	}
	if !is(qits.Process.Pid, second) {
		t.Error("the process in the terminal is not the new qits")
	}
	eventually(t, "the new background process", func() bool { return is(holds(), second) })
	if is(oldHolder, first) {
		t.Error("the old background process goes on")
	}
	// Once: one download, one new container.
	time.Sleep(300 * time.Millisecond)
	if gets := strings.Count(strings.Join(registry.Calls(), " "), "HEAD"); gets != 1 {
		t.Error("installed", gets, "times")
	}
	b.runsAnew(t)
	// The keys still reach the agent, and the terminal is given back.
	p.types("more")
	eventually(t, "its keys", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "more") })
	p.types("\x1d")
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it does not close")
	}
	if after := mode(); after != before {
		t.Errorf("the terminal is left as %+v, not %+v", after, before)
	}
}
