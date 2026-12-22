package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// The real program: a cold cache finds a command, then a background process
// brings the change of a service that came later.
func TestTheProgram(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "qits")
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.version=2026.1.1", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	summary := make(chan string, 1)
	summary <- "Old"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/toggles/q/openapi":
			now := <-summary
			summary <- now
			fmt.Fprintf(w, `{"openapi":"3.1.0","info":{"version":"1"},"paths":{"/t":{"get":{"x-qits-action":{"command":"fake show","summary":"%s"}}}}}`, now)
		case "/t":
			fmt.Fprint(w, `{"a":1}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	home, temporary := t.TempDir(), t.TempDir()
	run := func(args ...string) string {
		command := exec.Command(binary, args...)
		// Every address is the fake or nothing: no call leaves this machine.
		command.Env = []string{"HOME=" + home, "TMPDIR=" + temporary, "QITS_TOKEN=x", "QITS_TOGGLES_URL=" + server.URL}
		out, _ := command.CombinedOutput()
		return string(out)
	}
	if got := run("-V"); got != "2026.1.1\n" {
		t.Error(got)
	}
	if got := run("fake", "show"); got != "{\n  \"a\" : 1\n}\n" {
		t.Fatal(got)
	}
	<-summary
	summary <- "New"
	files, _ := filepath.Glob(filepath.Join(temporary, "qits-*-commands/toggles-*.json"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(files[0], old, old)
	run("fake", "show")
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(run("fake", "show", "-h"), "\nNew\n"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the background refresh did not come")
		}
	}
	if left, _ := os.ReadDir(home); len(left) > 0 {
		t.Error("a workspace's repository cannot be cloned there:", left)
	}
}

func TestTerminal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if terminal(null) {
		t.Error("/dev/null is no terminal")
	}
	if columns(null) != 0 {
		t.Error("/dev/null has no columns")
	}
	null.Close()
	if terminal(null) {
		t.Error("a closed file is no terminal")
	}
}

func TestColumns(t *testing.T) {
	terminal, err := os.Open("/dev/ptmx")
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	if got := columns(terminal); got != 80 {
		t.Error("without a size:", got)
	}
	size := [4]uint16{24, 132}
	if _, _, failed := syscall.Syscall(syscall.SYS_IOCTL, terminal.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&size))); failed != 0 {
		t.Fatal(failed)
	}
	if got := columns(terminal); got != 132 {
		t.Error("with a size:", got)
	}
}
