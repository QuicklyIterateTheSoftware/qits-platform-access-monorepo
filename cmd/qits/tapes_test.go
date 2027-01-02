package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/tapes"
)

const tapeFolder = "../../tapes"

// unrecorded are the commands without a tape, and why.
var unrecorded = map[string]string{
	"mcp": "a service: it shows no screen",

	"agents adhoc new":     "runs a container and Claude Code",
	"agents open":          "shows a live terminal of an agent",
	"agents adhoc list":    "it lists what is on this machine too: internal/adhoc tests it",
	"agents adhoc restore": "runs a container and Claude Code",
	"agents adhoc stop":    "needs a container",
	"agents adhoc remove":  "needs a container",
	"agents adhoc hold":    "`qits agents adhoc` runs it",

	"login":                     onTheMachine,
	"git-login":                 onTheMachine,
	"git-credential":            onTheMachine,
	"registry-login":            onTheMachine,
	"docker-credential":         onTheMachine,
	"session-daemon":            onTheMachine,
	"checkout sync":             onTheMachine,
	"checkout-daemon":           onTheMachine,
	"worktree take":             onTheMachine,
	"worktree create":           onTheMachine,
	"worktree remove":           onTheMachine,
	"worktree finish":           onTheMachine,
	"worktree show":             onTheMachine,
	"worktree drop-artifact":    onTheMachine,
	"network-access browser":    onTheMachine,
	"setup windows-integration": onTheMachine,
	"offboarding":               onTheMachine,

	"users register": "it calls without a token, which a tape's platform refuses; internal/users tests it",

	"workers transition":        "the golden masters of qits-projects from before qits-6221 have no answer: its tape comes with their next version",
	"agents transition":         "the golden masters of qits-workspaces from before qits-6221 have no answer: its tape comes with their next version",
	"agents transition-cancel":  "the golden masters of qits-workspaces from before qits-6221 have no answer: its tape comes with their next version",
	"agents transition-targets": "the golden masters of qits-workspaces from before qits-6221 have no answer: its tape comes with their next version",
	"agents adhoc transition":   "it is for the caller's ad-hoc agents: internal/adhoc tests it",
	"agents images list":      "the golden masters of qits-workspaces from before qits-6095 have no answer: its tape comes with their next version",
	"agents images pitch":     "the golden masters of qits-workspaces from before qits-6095 have no answer: its tape comes with their next version",
}

const onTheMachine = "it needs a browser, git, Docker or keys of its own: machine_test.go and git_scenes_test.go test it"

// TestTapes plays every tape and compares its text with tapes/golden. AGENTS.md
// says how to add one and how to write the texts again.
func TestTapes(t *testing.T) {
	all, err := tapes.Read(tapeFolder)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	build := exec.Command("go", "build", "-ldflags", "-X main.version=2026.101.120000 -X main.clock="+tapes.Clock, "-o", bin+"/qits", ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	update, gifs := os.Getenv("QITS_GOLDEN_UPDATE") == "true", os.Getenv("QITS_TAPES_GIFS")
	for _, tape := range all {
		t.Run(tape.Name, func(t *testing.T) {
			t.Parallel()
			recording, err := tape.Play(bin)
			if err != nil {
				t.Fatal(err)
			}
			if err := tapes.CheckHiddenOutput(recording.Text); err != nil {
				t.Fatal(err)
			}
			if gifs != "" {
				if err := recording.WriteGIF(filepath.Join(gifs, tape.Name+".gif")); err != nil {
					t.Error(err)
				}
			}
			file := filepath.Join(tapeFolder, "golden", tape.Name+".txt")
			if update {
				err = os.WriteFile(file, []byte(recording.Text), 0o644)
			} else {
				err = tapes.Compare(file, recording.Text)
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
}

func TestEveryCommandHasATape(t *testing.T) {
	all, err := tapes.Read(tapeFolder)
	if err != nil {
		t.Fatal(err)
	}
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	commands, _ := index.Commands(shipped.Services, shipped)
	for _, c := range allWritten(shipped, nil) {
		commands = append(commands, c.Command)
	}
	tree, recorded := command.NewTree(commands, shipped.Services), map[string]bool{}
	for _, tape := range all {
		for _, args := range tape.Lines() {
			if line, err := tree.Parse(args); err == nil && line.Node.Command != nil && !line.Help {
				recorded[line.Node.Command.Command] = true
			} else if node := tree.Find(args); node != nil && node.Command != nil { // opened in the TUI
				recorded[node.Command.Command] = true
			}
		}
	}
	for _, c := range commands {
		if reason := unrecorded[c.Command]; recorded[c.Command] == (reason != "") {
			t.Errorf("`qits %s` needs a tape in tapes/, or a reason in `unrecorded`, and not both", c.Command)
		}
	}
	for name := range unrecorded {
		if !slices.ContainsFunc(commands, func(c index.Command) bool { return c.Command == name }) {
			t.Errorf("`qits %s` is in `unrecorded` and does not exist", name)
		}
	}
}

func TestEveryTextHasATape(t *testing.T) {
	texts, _ := filepath.Glob(filepath.Join(tapeFolder, "golden", "*"))
	for _, text := range texts {
		name := strings.TrimSuffix(filepath.Base(text), ".txt")
		if _, err := os.Stat(filepath.Join(tapeFolder, name+".tape")); err != nil {
			t.Errorf("%s has no tape: delete it", text)
		}
	}
}
