package adhoc

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// The background process of a workspace, and what replaces it (qits-5299).

// TestMain: started as `… agents adhoc hold`, this program is a background
// process of its own version. It must never run the tests then.
//
// No test here is about a crash of the machine, and together they write some
// 400 files: on a busy disk, waiting for it took longer than all tests may
// (qits-5453).
func TestMain(m *testing.M) {
	private.Sync = func(*os.File) error { return nil }
	if len(os.Args) < 2 || os.Args[1] != "agents" {
		os.Exit(m.Run())
	}
	lock, err := private.TryAcquire(os.Getenv("HOLDER_LOCK"))
	if err != nil || lock == nil {
		os.Exit(1)
	}
	os.Stdout.WriteString("holds\n")
	time.Sleep(time.Minute)
	lock.Release()
}

// otherQits is a program that takes the lock as a qits of another version does.
func otherQits(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "qits")
	if out, err := exec.Command("go", "build", "-o", path, "./testdata/holder").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return path
}

// holder runs the program until the test ends. It has the lock by now.
func holder(t *testing.T, program, lock string, words ...string) *exec.Cmd {
	t.Helper()
	holder := exec.Command(program, words...)
	holder.Env = append(os.Environ(), "HOLDER_LOCK="+lock)
	out, err := holder.StdoutPipe()
	if err == nil {
		err = holder.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "holds\n" {
		t.Fatal(line)
	}
	return holder
}

func TestAHolderOfThisVersionStays(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "lease-1")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	one := holder(t, self, w.file(".background.lock"), "agents", "adhoc", "hold", "ws-7", "lease-1")
	keepsHold(t.Context(), w, func(words ...string) { t.Error("starts", words) })()
	if pid, err := private.Holder(w.file(".background.lock")); err != nil || pid != one.Process.Pid {
		t.Error(pid, err)
	}
}

// The number of a process says nothing: only the one that has the lock now is
// ended, and one that looks the same goes on.
func TestAProcessWithoutTheLockIsLeftAlone(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "lease-1")
	other := holder(t, otherQits(t), filepath.Join(t.TempDir(), "lock"), "agents", "adhoc", "hold", "ws-7", "lease-1")
	ended := make(chan error, 1)
	go func() { _, err := other.Process.Wait(); ended <- err }()
	started := 0
	keepsHold(t.Context(), w, func(...string) { started++ })()
	if started != 1 {
		t.Error("started:", started)
	}
	select {
	case <-ended:
		t.Error("it was ended")
	case <-time.After(100 * time.Millisecond):
	}
}

// Both ways to an agent, and qits closes right after.
func TestOpeningAnAgentReplacesTheHolderOfAnotherVersion(t *testing.T) {
	program := otherQits(t)
	for name, open := range map[string]func(context.Context, *handwritten.Call) error{"adhoc restore": restore, "open": openAgents} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, echo)
			b.cloud.do(func() {
				b.cloud.agents["a"] = &placed{ID: "a", Name: "adhoc-a", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Activity: "BUSY", Running: true, Created: time.Now()}
				b.cloud.leases["lease-1"], b.cloud.commands["a"] = "QUEUED", "command-a"
			})
			w := b.workspace(t, "ws-7", "lease-1")
			if err := w.up(t.Context(), b.call, 0); err != nil {
				t.Fatal(err)
			}
			old := holder(t, program, w.file(".background.lock"), "agents", "adhoc", "hold", "ws-7", "lease-1")
			var spawned []string
			b.call.Spawn = func(words ...string) { spawned = append(spawned, strings.Join(words, " ")) }
			p := newPerson(t, b)
			b.line(map[string]any{"agent": "adhoc-a", "project": "qits"})
			done := make(chan error, 1)
			go func() { done <- open(t.Context(), b.call) }()
			eventually(t, "the agent", func() bool { return p.sees("ready-command-a") })
			p.types("\x1d")
			if err := <-done; err != nil {
				t.Error(err)
			}
			if !slices.Equal(spawned, []string{"agents adhoc hold ws-7 lease-1"}) {
				t.Errorf("started: %q", spawned)
			}
			if pid, err := private.Holder(w.file(".background.lock")); pid != 0 || err != nil {
				t.Fatal("the old one holds on:", pid, err)
			}
			if err := old.Wait(); err == nil || !strings.Contains(err.Error(), "terminated") {
				t.Error("the old one:", err)
			}
			if box := b.docker.box(w.name); box == nil || !box.running || b.cloud.state("lease-1") == stateExited {
				t.Error("the workspace ended")
			}
		})
	}
}
