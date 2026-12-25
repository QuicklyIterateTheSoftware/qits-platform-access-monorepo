package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

// ask runs qits in a terminal, types the answer after the question, and
// returns all that the person saw, and the exit code.
func ask(t *testing.T, m *machine.Machine, question, answer string, args ...string) (string, int) {
	t.Helper()
	terminal := testkit.NewTerminal(t, 200, 40)
	before := terminal.Mode()
	command := m.Command(args...)
	command.Stdin, command.Stdout, command.Stderr = terminal.Program, terminal.Program, terminal.Program
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	shown := terminal.Until(question)
	terminal.Type(answer)
	command.Wait()
	terminal.Program.WriteString("<end>")
	shown += terminal.Until("<end>")
	if terminal.Mode() != before {
		t.Error("the terminal is not as it was")
	}
	return shown, command.ProcessState.ExitCode()
}

func TestTheOnboardingTokenIsNotShown(t *testing.T) {
	program, secret := goBinary(t), "qits_onb_d_"+strings.Repeat("x", 43)
	for name, c := range map[string]struct {
		typed, says string
		exit        int
	}{
		"good":    {secret + "\n", "Signed in? Run `qits login`", 0},
		"wrong":   {"hunter2\n", "That is not an onboarding token", 2},
		"nothing": {"\n", "No onboarding token", 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := machine.New(t, program)
			onboard(m)
			delete(m.Env, "QITS_ONBOARDING_TOKEN")
			shown, exit := ask(t, m, "(not shown as you type): ", c.typed, "onboarding", "--name", "lap")
			if exit != c.exit || !strings.Contains(shown, c.says) {
				t.Errorf("exit %d\n%s", exit, shown)
			}
			if strings.Contains(shown, "xxx") || strings.Contains(shown, "hunter2") {
				t.Error("the terminal shows what was typed:", shown)
			}
		})
	}
}

// The echo is off once the question is there, and a signal gives the terminal
// back before it ends the program.
func TestASignalAtTheOnboardingQuestion(t *testing.T) {
	program := goBinary(t)
	for _, end := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(end.String(), func(t *testing.T) {
			t.Parallel()
			m := machine.New(t, program)
			onboard(m)
			delete(m.Env, "QITS_ONBOARDING_TOKEN")
			terminal := testkit.NewTerminal(t, 200, 40)
			before := terminal.Mode()
			command := m.Command("onboarding", "--name", "lap")
			command.Stdin, command.Stdout, command.Stderr = terminal.Program, terminal.Program, terminal.Program
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			terminal.Until("(not shown as you type): ")
			if terminal.Mode().Lflag&unix.ECHO != 0 {
				t.Error("the question is there, and the terminal still shows what is typed")
			}
			if err := command.Process.Signal(end); err != nil {
				t.Fatal(err)
			}
			command.Wait()
			if status := command.ProcessState.Sys().(syscall.WaitStatus); status.Signal() != end {
				t.Error("ended by", command.ProcessState)
			}
			if terminal.Mode() != before {
				t.Error("the terminal is not as it was")
			}
		})
	}
}

func TestOffboardingAsks(t *testing.T) {
	program := goBinary(t)
	for typed, leaves := range map[string]bool{"yes\n": true, "YES \n": true, "y\n": false, "\n": false, "\x04": false} {
		t.Run(typed, func(t *testing.T) {
			t.Parallel()
			m := machine.New(t, program)
			everything(m)
			shown, exit := ask(t, m, "Type yes to leave: ", typed, "offboarding")
			gone := m.Read("home/.config/qits/t.json") == ""
			if gone != leaves || (exit == 0) != leaves || strings.Contains(shown, "Nothing was removed.") == leaves {
				t.Errorf("exit %d, gone %t\n%s", exit, gone, shown)
			}
		})
	}
}

// Docker finds docker-credential-qits on the PATH, so it is beside the link to
// qits there, and not where the link points.
func TestTheDockerHelperOfALinkedProgram(t *testing.T) {
	program := goBinary(t)
	for name, folder := range map[string]string{"on the PATH": "bin", "typed": "home/.local/bin"} {
		t.Run(name, func(t *testing.T) {
			m := machine.New(t, program)
			registries(m)
			link := m.Path(folder + "/qits")
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			for from, to := range map[string]string{m.Path("between"): program, link: m.Path("between")} {
				if err := os.Symlink(to, from); err != nil {
					t.Fatal(err)
				}
			}
			if name == "typed" {
				m.Program = link
			}
			if ran := m.Run("", "registry-login", "--configure"); ran.Exit != 0 {
				t.Fatal(ran.Err)
			}
			if text := m.Read(folder + "/docker-credential-qits"); !strings.Contains(strings.ReplaceAll(text, "'", ""), "exec "+link+" docker-credential") {
				t.Error(text)
			}
			if _, err := os.Lstat(filepath.Join(filepath.Dir(program), "docker-credential-qits")); err == nil {
				t.Error("written beside the file behind the link")
			}
		})
	}
}
