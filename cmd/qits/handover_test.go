package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeJava stands in for the Java CLI: it says what it was started with.
const fakeJava = `#!/bin/sh
case $1 in
  stdin) cat; exit 7;;
  kill) kill -TERM $$;;
esac
[ "$QITS_CLI_INSTALLED" = "$$:$WANT" ] || echo "QITS_CLI_INSTALLED=$QITS_CLI_INSTALLED"
echo "java[$#]:$*"
`

// withJava builds the program with the fake inside.
func withJava(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "java")
	if err := os.WriteFile(script, []byte(fakeJava), 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "internal/java"), 0o755); err != nil {
		t.Fatal(err)
	}
	packer := filepath.Join(dir, "onefile")
	if out, err := exec.Command("go", "build", "-o", packer, "../onefile").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	pack := exec.Command(packer, "pack", script)
	pack.Dir = dir
	if out, err := pack.CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	replace := map[string]string{}
	for _, file := range []string{"internal/java/java.gz", "internal/java/java.sum"} {
		replace[filepath.Join(root, file)] = filepath.Join(dir, file)
	}
	overlay, _ := json.Marshal(map[string]any{"Replace": replace})
	if err := os.WriteFile(filepath.Join(dir, "overlay.json"), overlay, 0o600); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "bin", "qits")
	if out, err := exec.Command("go", "build", "-tags", "withjava", "-overlay", filepath.Join(dir, "overlay.json"),
		"-ldflags", "-X main.version=2026.1.1", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	return program
}

func TestTheHandOver(t *testing.T) {
	program := withJava(t)
	home := t.TempDir()
	run := func(env []string, stdin string, args ...string) (string, int) {
		command := exec.Command(program, args...)
		command.Env = append([]string{"WANT=" + program, "QITS_CLI_INSTALLED=1:/evil"}, env...)
		command.Stdin = strings.NewReader(stdin)
		out, _ := command.CombinedOutput()
		return string(out), command.ProcessState.ExitCode()
	}
	at := []string{"HOME=" + home}

	for _, c := range []struct{ line, out string }{
		{"work list -o json", "java[4]:work list -o json\n"},
		{"", "java[0]:\n"},
		{"--help", "java[1]:--help\n"},
		{"update --help", "java[2]:update --help\n"},
		{"help update", "java[2]:help update\n"},
		{"orchestrator processes", "java[2]:orchestrator processes\n"},
		{"updates", "java[1]:updates\n"},
		{"work -V", "java[2]:work -V\n"},
		{"-V", "2026.1.1\n"},
		{"--version", "2026.1.1\n"},
	} {
		if out, _ := run(at, "", strings.Fields(c.line)...); out != c.out {
			t.Errorf("%q: %q", c.line, out)
		}
	}
	for line, want := range map[string]string{"mcp": "QITS_DOMAIN must name", "mcp --help": "Usage: qits mcp"} {
		if out, _ := run(at, "", strings.Fields(line)...); !strings.HasPrefix(out, want) {
			t.Errorf("%q: %q", line, out)
		}
	}
	if out, exit := run(at, "", "update"); exit != 2 || strings.Contains(out, "java[") {
		t.Error(out, exit)
	}
	if out, exit := run(at, "a\x00b", "stdin"); out != "a\x00b" || exit != 7 {
		t.Errorf("%q %d", out, exit)
	}
	if out, _ := run(at, "", "a b", "", "\xff*"); out != "java[3]:a b  \xff*\n" {
		t.Errorf("%q", out)
	}
	if _, exit := run(at, "", "kill"); exit != -1 {
		t.Error("a signal ends it:", exit)
	}

	// As qits-publish it is `artifacts publish`, whatever follows.
	alias := filepath.Join(filepath.Dir(program), "qits-publish")
	if err := os.Symlink(program, alias); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(alias, "update")
	command.Env = append([]string{"WANT=" + program}, at...)
	if out, _ := command.CombinedOutput(); string(out) != "java[1]:update\n" {
		t.Errorf("%q", out)
	}

	// Where the cache cannot be, the temporary folder is.
	temporary := t.TempDir()
	in := "TMPDIR=" + temporary
	unpacked := func() int {
		found, _ := filepath.Glob(filepath.Join(temporary, fmt.Sprintf("qits-%d-cli", os.Geteuid()), "*", "cli"))
		return len(found)
	}
	if out, _ := run([]string{in}, "", "a"); out != "java[1]:a\n" || unpacked() != 1 {
		t.Errorf("without HOME: %q", out)
	}
	os.RemoveAll(filepath.Join(temporary, fmt.Sprintf("qits-%d-cli", os.Geteuid())))
	workspace := t.TempDir()
	if out, _ := run([]string{in, "QITS_TOKEN=x", "HOME=" + workspace}, "", "a"); out != "java[1]:a\n" || unpacked() != 1 {
		t.Errorf("a workspace: %q", out)
	}
	if left, _ := os.ReadDir(workspace); len(left) > 0 {
		t.Error("a repository cannot be cloned there:", left)
	}
	os.RemoveAll(filepath.Join(temporary, fmt.Sprintf("qits-%d-cli", os.Geteuid())))
	open := filepath.Join(home, ".cache", "qits", "cli")
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if out, _ := run(append(at, in), "", "a"); out != "java[1]:a\n" || unpacked() != 1 {
		t.Errorf("a cache of others: %q", out)
	}
	out, exit := run(append(at, "TMPDIR="+filepath.Join(program, "no")), "", "a")
	if exit != 1 || !strings.Contains(out, open+" is no folder that only you can write") || !strings.Contains(out, "TMPDIR") {
		t.Errorf("nowhere: %q %d", out, exit)
	}
}
