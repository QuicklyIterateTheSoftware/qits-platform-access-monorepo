package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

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

func TestSecretCommandsRealBinaryPTYCtrlCAndEarlyPaste(t *testing.T) {
	program := goBinary(t)

	t.Run("egress-early-paste-during-query", func(t *testing.T) {
		const secret = "bin_early_paste_secret_777"
		hintStarted := make(chan struct{})
		releaseHint := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method + " " + r.URL.Path {
			case "GET /egress/api/secrets":
				close(hintStarted)
				<-releaseHint
				_, _ = io.WriteString(w, `{"secrets":[{"name":"HETZNER_DNS","description":"DNS"}]}`)
			case "POST /egress/api/secrets/HETZNER_DNS/test":
				_, _ = io.WriteString(w, `{"accepted":true,"status":200,"target":"https://api.hetzner.cloud/v1/zones?per_page=1","detail":"ok"}`)
			case "PUT /deployments/api/settings/qits-egress-goservice/dev/QITS_EGRESS_SECRET_HETZNER_DNS":
				_, _ = io.WriteString(w, `{"application":"qits-egress-goservice","environment":"dev","key":"QITS_EGRESS_SECRET_HETZNER_DNS","secret":true,"value":null,"updatedBy":"jordan"}`)
			default:
				w.WriteHeader(http.StatusNotImplemented)
			}
		}))
		defer srv.Close()

		terminal := testkit.NewTerminal(t, 120, 30)
		before := terminal.Mode()

		m := machine.New(t, program)
		cmd := m.Command("egress", "secrets", "set", "HETZNER_DNS")
		cmd.Env = append(cmd.Env, "QITS_TOKEN=made-up", "QITS_EGRESS_URL="+srv.URL, "QITS_DEPLOYMENTS_URL="+srv.URL)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = terminal.Program, terminal.Program, terminal.Program
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}

		select {
		case <-hintStarted:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatal("timed out waiting for GET /egress/api/secrets")
		}
		if terminal.Mode().Lflag&unix.ECHO != 0 {
			t.Error("expected ECHO off during platform query")
		}
		terminal.Type(secret + "\r")
		time.Sleep(30 * time.Millisecond)
		close(releaseHint)

		if err := cmd.Wait(); err != nil {
			t.Fatalf("command failed: %v", err)
		}
		terminal.Program.WriteString("<end>")
		shown := terminal.Until("<end>")
		if terminal.Mode() != before {
			t.Error("terminal mode not restored after egress secrets set")
		}
		for n := 3; n <= len(secret); n++ {
			if strings.Contains(shown, secret[:n]) {
				t.Fatalf("secret prefix %q echoed on PTY: %q", secret[:n], shown)
			}
		}
	})

	t.Run("ctrl-c-restores-echo", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			args []string
		}{
			{"deployments", []string{"deployments", "settings", "set", "--application", "a", "--environment", "dev", "--key", "API_TOKEN", "--secret"}},
			{"egress", []string{"egress", "secrets", "set", "HETZNER_DNS"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/egress/api/secrets" {
						_, _ = io.WriteString(w, `{"secrets":[]}`)
						return
					}
					w.WriteHeader(http.StatusNotImplemented)
				}))
				defer srv.Close()

				terminal := testkit.NewTerminal(t, 120, 30)
				before := terminal.Mode()

				m := machine.New(t, program)
				cmd := m.Command(tc.args...)
				cmd.Env = append(cmd.Env, "QITS_TOKEN=made-up", "QITS_EGRESS_URL="+srv.URL, "QITS_DEPLOYMENTS_URL="+srv.URL)
				cmd.Stdin, cmd.Stdout, cmd.Stderr = terminal.Program, terminal.Program, terminal.Program
				cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}

				shown := terminal.Until("(input hidden): ")
				if terminal.Mode().Lflag&unix.ECHO != 0 {
					t.Error("expected ECHO off at prompt")
				}
				const partial = "ctrlc-secret-prefix"
				terminal.Type(partial)
				terminal.Type("\x03")

				err := cmd.Wait()
				if err == nil {
					t.Fatal("expected SIGINT exit, got 0")
				}
				ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
				if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGINT {
					t.Fatalf("expected SIGINT, got %v (%v)", cmd.ProcessState, err)
				}
				if terminal.Mode() != before {
					t.Errorf("terminal mode not restored after Ctrl-C: got %+v want %+v", terminal.Mode(), before)
				}
				terminal.Program.WriteString("<end>")
				shown += terminal.Until("<end>")
				if strings.Contains(shown, "ctrlc") {
					t.Errorf("partial secret echoed before Ctrl-C: %q", shown)
				}
			})
		}
	})
}
