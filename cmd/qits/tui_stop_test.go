package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// The real TUI stops a command while the idp, which has spent the old refresh
// token, has not answered yet. The answer comes later than the TUI's grace: the
// new token must be kept, else the next command ends the whole session.
func TestStoppingInTheTUISparesARefresh(t *testing.T) {
	program := goBinary(t)
	// A git host that wants a sign-in: git asks its helper, `qits git-credential`.
	githost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(githost.Close)
	devices := []string{"remembered-devices", "list"}
	pull := []string{"checkout", "sync"}
	for _, c := range []struct {
		name, keys, file string
		command          []string
	}{
		{"ctrl-c", "\x03", "t.json", devices},
		{"quit", "q", "t.json", devices},
		{"quit, not waiting", "q", "t.json", devices},
		{"run again", "\x12", "t.json", devices},
		{"ctrl-c, git", "\x03", "git.json", pull},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			left := -time.Minute
			if c.file == "git.json" {
				left = time.Hour // of the session, which is not under test then
			}
			w := newHelperWorld(t, left, "TERM=xterm", "LANG=C.UTF-8", "XDG_CACHE_HOME="+t.TempDir())
			asked, answer := w.slowIdp()
			if c.file == "git.json" {
				w.signInGit(githost.URL, -time.Minute)
				w.must("git", "config", "--global", "credential."+githost.URL+".helper", "!"+program+" git-credential")
				w.must("git", "init", "-q", "-b", "main", ".")
				w.must("git", "commit", "-q", "--allow-empty", "-m", "one")
				w.must("git", "remote", "add", "origin", githost.URL+"/p/r.git")
			}
			terminal := testkit.NewTerminal(t, 100, 30)
			before := terminal.Mode()
			tui := exec.Command(program, "tui")
			tui.Env, tui.Dir = w.environ(), w.home
			tui.Stdin, tui.Stdout, tui.Stderr = terminal.Program, terminal.Program, terminal.Program
			if err := tui.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = tui.Process.Kill() })
			terminal.Until("┌ qits ─")
			terminal.Type("/" + c.command[0] + "\r")
			terminal.Until("┌ " + c.command[0] + " ─")
			terminal.Type("/" + c.command[1] + "\r")
			terminal.Until("┌ " + c.command[0] + " ▸ " + c.command[1] + " ─")
			terminal.Type("\x12")
			select {
			case <-asked:
			case <-time.After(20 * time.Second):
				t.Fatal("no refresh")
			}
			time.AfterFunc(2*time.Second, answer)
			terminal.Type(c.keys)

			has := func(text string) bool {
				raw, _ := os.ReadFile(w.config() + "/qits/" + c.file)
				return strings.Contains(string(raw), text)
			}
			if c.keys == "q" {
				terminal.Until("\x1b[?25h\x1b[?1049l")
				for end := time.Now().Add(time.Second); terminal.Mode() != before; time.Sleep(time.Millisecond) {
					if time.Now().After(end) {
						t.Fatal("the terminal is not given back")
					}
				}
				if has(`"refresh-1"`) {
					t.Error("the terminal was given back only after the refresh")
				}
				if c.name == "quit, not waiting" {
					_ = tui.Process.Signal(os.Interrupt)
					if err := tui.Wait(); err == nil || has(`"refresh-1"`) {
						t.Error("Ctrl-C did not end the wait:", err)
					}
				}
			}
			for end := time.Now().Add(10 * time.Second); !has(`"refresh-1"`); time.Sleep(10 * time.Millisecond) {
				if time.Now().After(end) {
					t.Error("the new token is lost")
					break
				}
			}
			if c.keys != "q" {
				terminal.Type("q")
			}
			if tui.ProcessState == nil {
				if err := tui.Wait(); err != nil {
					t.Error(err)
				}
			}
			if c.file == "git.json" {
				out, _ := w.run("protocol=http\nhost="+strings.TrimPrefix(githost.URL, "http://")+"\n\n", program, "git-credential", "get")
				if !strings.Contains(out, "password=access-1") {
					t.Error("signed out of git")
				}
			} else if out, _ := w.run("", program, c.command...); strings.Contains(out, "Session ended") {
				t.Error("signed out:", out)
			}
		})
	}
}

// slowIdp makes the idp spend refresh-0 at once and hold its answer until
// answer is called. Every later refresh ends the session.
func (w *helperWorld) slowIdp() (asked <-chan struct{}, answer func()) {
	came, held := make(chan struct{}), make(chan struct{})
	answer = sync.OnceFunc(func() { close(held) })
	w.t.Cleanup(answer)
	first := make(chan struct{}, 1)
	first <- struct{}{}
	w.idp.Answer = func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/idp/token" {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		select {
		case <-first:
		default:
			rw.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(rw, `{"error":"invalid_grant","error_description":"spent"}`)
			return
		}
		close(came)
		<-held
		fmt.Fprint(rw, `{"access_token":"access-1","expires_in":900,"refresh_token":"refresh-1","refresh_expires_in":86400}`)
	}
	return came, answer
}
