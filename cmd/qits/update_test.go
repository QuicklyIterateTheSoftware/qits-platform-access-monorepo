package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/mcpserver"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func build(t *testing.T, version string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "qits-"+version)
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", path, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	return path
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// workstation has a session and a qits in a folder of its own.
type workstation struct {
	home, installed string
	env             []string
}

func install(t *testing.T, binary string, registry *testkit.Registry) *workstation {
	// The idp's address gives no address for a service: only the registry is called.
	home := testkit.SignIn(t, "https://nowhere.invalid/idp", time.Hour, time.Hour)
	w := &workstation{home: home, installed: filepath.Join(home, "bin", "qits")}
	if err := os.Mkdir(filepath.Dir(w.installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.installed, read(t, binary), 0o755); err != nil {
		t.Fatal(err)
	}
	w.env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "QITS_NETWORK_ACCESS_PROXY=off", "QITS_ARTIFACTS_URL=" + registry.URL}
	return w
}

func (w *workstation) command(program string, args ...string) *exec.Cmd {
	command := exec.Command(program, args...)
	command.Env = w.env
	return command
}

func (w *workstation) run(args ...string) string {
	out, _ := w.command(w.installed, args...).CombinedOutput()
	return string(out)
}

func (w *workstation) state() string {
	raw, _ := os.ReadFile(filepath.Join(w.home, "qits", "update.json"))
	return string(raw)
}

// alone checks that no temporary file is left.
func (w *workstation) alone(t *testing.T) {
	t.Helper()
	if files, _ := os.ReadDir(filepath.Dir(w.installed)); len(files) != 1 {
		t.Error(files)
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("did not happen: " + what)
		}
	}
}

func TestTheProgramUpdatesItself(t *testing.T) {
	one, two, three := build(t, "2026.1.1"), build(t, "2026.1.2"), build(t, "2026.1.3")
	registry := testkit.NewRegistry(t, "2026.1.2", read(t, two))

	t.Run("on demand, through a symlink", func(t *testing.T) {
		w := install(t, one, registry)
		link := filepath.Join(w.home, "link")
		if err := os.Symlink(w.installed, link); err != nil {
			t.Fatal(err)
		}
		if out, err := w.command(link, "update").CombinedOutput(); err != nil || string(out) != "Updated qits from 2026.1.1 to 2026.1.2.\n" {
			t.Fatal(string(out), err)
		}
		if to, err := os.Readlink(link); err != nil || to != w.installed {
			t.Error("the link was replaced", err)
		}
		if got := w.run("-V"); got != "2026.1.2\n" {
			t.Error(got)
		}
		w.alone(t)
	})

	t.Run("two at once", func(t *testing.T) {
		w := install(t, one, registry)
		both, asked := make(chan struct{}), make(chan struct{}, 2)
		file := read(t, two)
		registry.Set(func(r *testkit.Release) {
			r.Get = func(rw http.ResponseWriter, _ *http.Request) {
				asked <- struct{}{}
				<-both
				rw.Write(file)
			}
		})
		defer registry.Set(func(r *testkit.Release) { r.Get = nil })
		outs := make(chan string, 2)
		for range 2 {
			go func() { outs <- w.run("update") }()
		}
		for range 2 {
			select {
			case <-asked:
			case out := <-outs:
				t.Error(out)
			}
		}
		close(both)
		for range 2 {
			// Both may rename at the same moment: the file is the same.
			if out := <-outs; out != "Updated qits from 2026.1.1 to 2026.1.2.\n" && out != "Another run has already updated qits to 2026.1.2.\n" {
				t.Error(out)
			}
		}
		if got := w.run("-V"); got != "2026.1.2\n" {
			t.Error(got)
		}
		w.alone(t)
	})

	t.Run("in the background", func(t *testing.T) {
		w := install(t, one, registry)
		answer := make(chan struct{})
		registry.Set(func(r *testkit.Release) {
			r.List = func(rw http.ResponseWriter, _ *http.Request) {
				select {
				case <-answer:
				case <-time.After(20 * time.Second):
				}
				rw.WriteHeader(503)
			}
		})
		works := func(r *testkit.Release) { r.List = nil }
		defer registry.Set(works)
		registry.Calls()
		// The registry does not answer yet, and the command is done.
		first := w.run("nope")
		if !strings.HasPrefix(first, "Unmatched argument") {
			t.Error(first)
		}
		eventually(t, "the background call", func() bool { return len(registry.Calls()) == 1 })
		close(answer)
		eventually(t, "the recorded failure", func() bool { return strings.Contains(w.state(), "HTTP 503") })
		registry.Set(works)
		if again := w.run("nope"); !strings.HasPrefix(again, "qits could not update itself: GET "+registry.URL) || !strings.HasSuffix(again, first) {
			t.Error(again)
		}
		if again := w.run("nope"); again != first {
			t.Error(again)
		}
		if calls := registry.Calls(); len(calls) > 0 || w.run("-V") != "2026.1.1\n" {
			t.Error("not within the hour", calls)
		}
		os.WriteFile(filepath.Join(w.home, "qits", "update.json"), []byte(`{"checkedAt":"2026-01-01T00:00:00Z"}`), 0o600)
		w.run("nope")
		eventually(t, "the update", func() bool { return w.run("-V") == "2026.1.2\n" })
		w.alone(t)
		// The new one updates itself too.
		registry.Set(func(r *testkit.Release) { r.Latest, r.File = "2026.1.3", read(t, three) })
		if out := w.run("update"); out != "Updated qits from 2026.1.2 to 2026.1.3.\n" || w.run("-V") != "2026.1.3\n" {
			t.Error(out)
		}
	})

	t.Run("never a test binary", func(t *testing.T) {
		w := install(t, one, registry)
		w.installed += ".test"
		if err := os.Rename(strings.TrimSuffix(w.installed, ".test"), w.installed); err != nil {
			t.Fatal(err)
		}
		if out := w.run("update"); !strings.Contains(out, "does not run from an installed qits") || w.run("-V") != "2026.1.1\n" {
			t.Error(out)
		}
		w.run("nope")
		if w.state() != "" {
			t.Error(w.state())
		}
	})
}

// Each command written in Go is on the list with its reason.
func TestHandWrittenCommandsAreListed(t *testing.T) {
	list := string(read(t, "../../docs/commands.md"))
	for _, c := range append(handWritten, mcpserver.Command(index.Index{}, nil)) {
		name := c.Command.Command
		found := false
		for line := range strings.Lines(list) {
			found = found || strings.HasPrefix(line, fmt.Sprintf("| `%s` |", name)) && strings.Contains(line, "| hand-written |")
		}
		if !found || c.Summary == "" || c.Run == nil {
			t.Errorf("%s: not in docs/commands.md as hand-written, or no summary or Run", name)
		}
	}
}
