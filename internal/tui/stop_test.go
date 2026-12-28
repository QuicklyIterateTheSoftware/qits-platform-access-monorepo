package tui

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// TestMain: as a child process it holds a lock until its input ends, or is the
// credential helper of git.
func TestMain(m *testing.M) {
	if origin := os.Getenv("HELPER_FOR"); origin != "" {
		token, why, err := session.StoreOf(map[string]string{"XDG_CONFIG_HOME": os.Getenv("HELPER_CONFIG")}).
			GitToken(context.Background(), http.DefaultClient, time.Now, origin)
		fmt.Printf("username=oauth2\npassword=%s\n", token)
		fmt.Fprintln(os.Stderr, why, err)
		os.Exit(0)
	}
	if path := os.Getenv("HOLD_LOCK"); path != "" {
		if _, err := private.Acquire(path); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println("held")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// heldElsewhere is the still of a session that another process refreshes until
// done is called.
func heldElsewhere(t *testing.T) (still func(func() error) error, done func()) {
	t.Helper()
	store := session.StoreOf(map[string]string{"XDG_CONFIG_HOME": testkit.SignIn(t, "http://x", time.Hour, time.Hour)})
	other := exec.Command(os.Args[0])
	other.Env = append(os.Environ(), "HOLD_LOCK="+store.Path()+".lock")
	in, err := other.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := other.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); _ = other.Wait() }) // before the cleanup that waits for the command
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("%q", line)
	}
	return store.Still, func() { in.Close() }
}

// stubborn runs a command that ignores SIGTERM, and what it starts does too.
func (w *world) stubborn() *run {
	w.Helper()
	script := "#!/bin/sh\necho \"$*\" >> \"$0.calls\"\n[ \"$*\" = tap ] || exit 0\ntrap '' TERM\necho up\nwhile kill -0 $PPID; do sleep 0.02; done\n"
	if err := os.WriteFile(w.program, []byte(script), 0o755); err != nil {
		w.Fatal(err)
	}
	w.on("tap", "")
	w.keys("ctrl-r")
	w.until("up")
	return w.runner.now
}

func (w *world) ends(one *run) {
	w.Helper()
	select {
	case <-one.ended:
	case <-time.After(10 * time.Second):
		w.Fatal("it still runs")
	}
	if status := one.command.ProcessState.Sys().(syscall.WaitStatus); status.Signal() != syscall.SIGKILL {
		w.Error("ended by", one.command.ProcessState)
	}
}

func (w *world) lives(one *run) {
	w.Helper()
	if over(one.ended) {
		w.Fatal("killed while a sign-in is refreshed: ", one.command.ProcessState)
	}
}

func TestACommandThatIgnoresSIGTERMIsKilled(t *testing.T) {
	for name, stop := range map[string]func(*world){
		"ctrl-c": func(w *world) { w.press(ctrlC) },
		"quit":   func(w *world) { w.runner.end() },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			one := w.stubborn()
			began := time.Now()
			stop(w)
			if name == "quit" && !over(one.ended) {
				t.Error("quitting left it behind")
			}
			w.ends(one)
			if took := time.Since(began); took < grace || took > grace+5*time.Second {
				t.Error("it had", took)
			}
			w.until(" stopped ┐")
		})
	}
}

// While another process refreshes, the screen goes on and nothing is killed.
func TestNothingIsKilledDuringARefresh(t *testing.T) {
	w := newWorld(t)
	var done func()
	w.runner.still, done = heldElsewhere(t)
	one := w.stubborn()
	w.keys("ctrl-c") // returns, though the lock is held
	w.shows(" stopping ┐", "⌃C stop")
	w.keys("ctrl-c")
	w.shows(" stopping ┐")
	w.on("tap past", "")
	w.keys("ctrl-r") // the next one does not wait for the first
	w.until(" exit 0 ┐")
	time.Sleep(50 * time.Millisecond)
	w.lives(one)
	done()
	w.ends(one)
	w.shows(" exit 0 ┐") // of the new one
}

// Quitting gives the terminal back, and then waits until it can kill.
func TestQuittingDuringARefreshGivesTheTerminalBackFirst(t *testing.T) {
	w := newWorld(t)
	var done func()
	w.runner.still, done = heldElsewhere(t)
	one := w.stubborn()
	terminal := testkit.NewTerminal(t, 100, 30)
	before := terminal.Mode()
	quit := make(chan error, 1)
	go func() { quit <- show(context.Background(), terminal.Program, terminal.Program, w.app, nil, false) }()
	terminal.Until("┌ ")
	terminal.Type("q")
	terminal.Until("\x1b[?25h\x1b[?1049l")
	for end := time.Now().Add(10 * time.Second); terminal.Mode() != before; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the terminal is not as it was")
		}
	}
	select {
	case <-quit:
		t.Fatal("it left the command behind")
	case <-time.After(grace + 100*time.Millisecond):
	}
	w.lives(one)
	done()
	select {
	case err := <-quit:
		if err != nil || !over(one.ended) {
			t.Error("the command is left", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it never ended")
	}
	w.ends(one)
}

// A stopped command that ends by itself needs no lock, so quitting does not wait
// for the process that holds it. Nothing is killed later either.
func TestQuittingWaitsForTheCommandAndNotForTheLock(t *testing.T) {
	w := newWorld(t)
	asked, held, sent := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	w.runner.still = func(do func() error) error {
		close(asked)
		<-held
		err := do()
		sent <- err
		return err
	}
	release := sync.OnceFunc(func() { close(held) })
	t.Cleanup(release) // before the cleanup that waits for the command
	busy := w.program + ".busy"
	if err := os.WriteFile(busy, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ntrap 'while [ -e \"$0.busy\" ] && kill -0 $PPID; do sleep 0.01; done; exit 0' TERM\necho up\nwhile kill -0 $PPID; do sleep 0.02; done\n"
	if err := os.WriteFile(w.program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	w.on("tap", "")
	w.keys("ctrl-r")
	w.until("up")
	one := w.runner.now
	ended := make(chan struct{})
	go func() { w.runner.end(); close(ended) }()
	select {
	case <-asked:
	case <-ended:
		t.Fatal("killed without asking")
	case <-time.After(10 * time.Second):
		t.Fatal("it never asked")
	}
	if err := os.Remove(busy); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("it waits for the lock")
	}
	release()
	if err := <-sent; err != nil {
		t.Error("a signal went to a group that is gone:", err)
	}
	if !one.command.ProcessState.Exited() {
		t.Error("it did not end by itself:", one.command.ProcessState)
	}
}

// git and its helper are in the group of the command, and the helper refreshes
// the Git sign-in. It has the output of the command, which so has not ended.
func TestStoppingSparesARefreshBelowGit(t *testing.T) {
	const origin = "https://g.example"
	idp := testkit.NewIdp(t)
	asked, held := make(chan struct{}), make(chan struct{})
	answer := sync.OnceFunc(func() { close(held) })
	t.Cleanup(answer)
	idp.Answer = func(w http.ResponseWriter, _ *http.Request) {
		close(asked)
		<-held
		fmt.Fprint(w, `{"access_token":"access-1","expires_in":900,"refresh_token":"refresh-1","refresh_expires_in":86400}`)
	}
	config := t.TempDir()
	store := session.StoreOf(map[string]string{"XDG_CONFIG_HOME": config})
	if err := store.SaveGit(session.GitSignIn{IdpURL: idp.URL + "/idp", GitOrigin: origin, RefreshToken: "refresh-0", RefreshExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"HOME": t.TempDir(), "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_TERMINAL_PROMPT": "0", "HELPER_CONFIG": config, "HELPER": os.Args[0]} {
		t.Setenv(name, value)
	}
	w := newWorld(t)
	w.runner.still = store.Still
	script := `#!/bin/sh
printf 'protocol=https\nhost=g.example\n\n' | git -c credential.helper= -c 'credential.helper=!HELPER_FOR=` + origin + ` "$HELPER"' credential fill
`
	if err := os.WriteFile(w.program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	w.on("tap", "")
	w.keys("ctrl-r")
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("no refresh:", w.screenText())
	}
	w.keys("ctrl-c")
	time.Sleep(grace) // longer than any SIGKILL took to come
	answer()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if raw, _ := os.ReadFile(store.GitPath()); strings.Contains(string(raw), `"refresh-1"`) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the new token is lost")
		}
	}
}

// A list that takes too long is killed, but not during a refresh.
func TestAListThatIsTooLateIsNotKilledDuringARefresh(t *testing.T) {
	w := newWorld(t)
	w.runner.limit = 10 * time.Millisecond
	var done func()
	w.runner.still, done = heldElsewhere(t)
	w.hold()
	answer := make(chan error, 1)
	go func() {
		_, err := w.runner.list([]string{"things", "--output", "table"})
		answer <- err
	}()
	select {
	case err := <-answer:
		t.Fatal("killed while a sign-in is refreshed: ", err)
	case <-time.After(200 * time.Millisecond):
	}
	done()
	select {
	case err := <-answer:
		if err == nil || !strings.Contains(err.Error(), "no answer in time") {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it still runs")
	}
}

// One that ends in the instant of the stop keeps its own title: nothing would
// ever replace "stopping".
func TestARunThatHasEndedIsNotStopping(t *testing.T) {
	one := &run{ended: make(chan struct{}), title: "exit 0"}
	close(one.ended)
	if one.halt() || one.title != "exit 0" {
		t.Error(one.title)
	}
}
