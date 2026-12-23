package adhoc

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

const (
	cloneProject = "git -c core.hooksPath=/dev/null clone --progress --filter=blob:none https://githost.x/git/p/qits-qits /workspace/base"
	getOne       = "git -c core.hooksPath=/dev/null -C /workspace/base submodule update --init --progress --filter=blob:none -- "
	checkOutOne  = "git -c core.hooksPath=/dev/null worktree add --detach /workspace/agents/"
	threePaths   = "[submodule \"b\"]\n\tpath = components/x/b\n\turl = ../b.git\n[submodule \"a\"]\n\tpath = components/x/a\n[submodule \"c\"]\n\tpath = components/x/c\n"
)

func TestTheCommandsOfAStart(t *testing.T) {
	for command, want := range map[string]struct {
		at   stage
		path string
	}{
		cloneProject:                      {stageProject, ""},
		getOne + "components/x/b":         {stageRepositories, "components/x/b"},
		checkOutOne + "me/qits-qits main": {stageCheckout, ""},
		checkOutOne + "me/qits-qits/components/x/a refs/remotes/origin/main": {stageCheckout, "components/x/a"},
		checkOutOne + "other/qits-qits/components/x/a main":                  {stageStart, ""},
		"git clone https://x/y /tmp/z":                                       {stageStart, ""},
		"grep clone /workspace/base":                                         {stageStart, ""},
		"git":                                                                {stageStart, ""},
		"":                                                                   {stageStart, ""},
	} {
		if at, path := readCommand(command, "me"); at != want.at || path != want.path {
			t.Errorf("%q is stage %d of %q", command, at, path)
		}
	}
}

// progressScreen is a progress on a terminal of the width, with a clock of its own.
func progressScreen(width int) (*progress, *bytes.Buffer, func(time.Duration)) {
	var out bytes.Buffer
	now := time.Unix(1000, 0)
	p := progressOn(&out)
	p.width, p.now, p.since = func() int { return width }, func() time.Time { return now }, now
	return p, &out, func(d time.Duration) { now = now.Add(d) }
}

func TestTheProgressLine(t *testing.T) {
	p, out, wait := progressScreen(120)
	shows := func(want string) {
		t.Helper()
		out.Reset()
		p.draw()
		if got := out.String(); got != "\r"+want+"\x1b[K" {
			t.Errorf("shows %q, not %q", got, want)
		}
	}
	p.saw([]string{"claude --resume other"}, "me", -1) // another agent's
	wait(2 * time.Second)
	shows("  The workspace starts  2 s")
	p.saw([]string{cloneProject}, "me", 1_000_000)
	wait(2 * time.Second)
	p.saw([]string{cloneProject}, "me", 5_000_000)
	shows("  Getting the project  4.0 MB  2.0 MB/s  2 s")

	p.saw([]string{"sleep 1", getOne + "components/x/b"}, "me", 5_000_000)
	if got := out.String(); !strings.HasSuffix(got, "\r\x1b[K  Project: 4.0 MB, 2 s\n") {
		t.Errorf("the project ends with %q", got)
	}
	if !p.lacksPaths() {
		t.Error("it does not ask for the repositories")
	}
	p.know(repositoryPaths(threePaths))
	wait(time.Second)
	p.saw([]string{getOne + "components/x/a"}, "me", 8_000_000)
	shows("  Getting the repositories  [######--------------] 2/3  3.0 MB  2.3 MB/s  1 s  a")
	p.saw([]string{getOne + "components/x/b"}, "me", -1) // never back
	p.saw(nil, "me", 8_000_000)
	wait(70 * time.Second)
	shows("  Getting the repositories  [######--------------] 2/3  3.0 MB  2.3 MB/s  1:11 min  a")

	// The checkout goes by name, and says nothing about the network.
	p.saw([]string{checkOutOne + "me/qits-qits/components/x/b main"}, "me", 9_000_000)
	if got := out.String(); !strings.Contains(got, "  Repositories: 3, 4.0 MB, 1:11 min\n") {
		t.Errorf("the repositories end with %q", got)
	}
	shows("  Checking out the agent's files  [######--------------] 2/3  0 s  b")
	p.reach(stageProject)
	shows("  Checking out the agent's files  [######--------------] 2/3  0 s  b")

	p.saw([]string{"claude --resume other", "claude --version", "claude auth status"}, "me", -1)
	if p.at != stageCheckout {
		t.Errorf("a question to Claude Code is stage %d", p.at)
	}
	p.saw([]string{"claude --resume other", "/usr/bin/claude --session-id me"}, "me", -1)
	if p.at != stageClaude {
		t.Errorf("Claude Code runs at stage %d", p.at)
	}
	p.reach(stageOpen)
	out.Reset()
	p.draw()
	p.close()
	if out.Len() != 0 {
		t.Errorf("after the end it writes %q", out.String())
	}
}

func TestTheLineFitsTheTerminal(t *testing.T) {
	p, out, _ := progressScreen(12)
	p.draw()
	if got := out.String(); got != "\r  The works\x1b[K" {
		t.Errorf("shows %q", got)
	}
	out.Reset()
	p.close()
	p.close()
	if got := out.String(); got != "\r\x1b[K" {
		t.Errorf("closes with %q", got)
	}
}

// Without a terminal there is no changing line.
func TestTheProgressInAFile(t *testing.T) {
	p, out, wait := progressScreen(0)
	p.saw([]string{cloneProject}, "me", 0)
	p.draw()
	wait(time.Second)
	p.saw(nil, "me", 2_000_000)
	p.reach(stageClaude)
	p.reach(stageOpen)
	if got := out.String(); got != "Getting the project.\n  Project: 2.0 MB, 1 s\nClaude Code starts.\n  Claude Code: 0 s\n" {
		t.Errorf("writes %q", got)
	}
}

func TestTheProgressOfAContainer(t *testing.T) {
	b := newBench(t, nobody)
	w, _ := b.up(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	p, _, _ := progressScreen(120)
	b.docker.do(func() {
		b.docker.runs, b.docker.came = []string{getOne + "components/x/c"}, 7_000_000
		box := b.docker.boxes[w.name]
		b.docker.at(box, workspaceFolder)[baseFolder+"/.gitmodules"] = []byte(threePaths)
	})
	over := make(chan struct{})
	go func() { w.showStart(ctx, p, "me"); close(over) }()
	eventually(t, "the third repository is shown", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return strings.Contains(p.line(), " 3/3 ") && strings.HasSuffix(p.line(), "  c")
	})
	stop()
	<-over
	// A Docker that does not answer changes nothing.
	b.docker.do(func() { b.docker.refuse["GET /containers/"] = "no" })
	short, end := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer end()
	w.showStart(short, p, "me")
}
