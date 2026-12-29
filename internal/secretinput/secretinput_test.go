package secretinput

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func TestReadPiped(t *testing.T) {
	var errs strings.Builder
	got, err := Read(strings.NewReader("my-secret\r\n"), &errs, false, true, "Prompt: ", "qits test")
	if err != nil || got != "my-secret" || errs.Len() != 0 {
		t.Fatalf("got=%q err=%v errs=%q", got, err, errs.String())
	}

	got, err = Read(strings.NewReader("line1\nline2\n"), &errs, false, false, "Prompt: ", "qits test")
	if err != nil || got != "line1\nline2" {
		t.Fatalf("multiline: got=%q err=%v", got, err)
	}

	for _, empty := range []string{"", "\n", "\r\n"} {
		_, err := Read(strings.NewReader(empty), &errs, false, true, "Prompt: ", "qits test")
		var f *failure.Error
		if !errors.As(err, &f) || f.Exit != failure.Usage || !strings.HasPrefix(f.Message, "Nothing on stdin") {
			t.Errorf("%q: got %#v", empty, err)
		}
	}

	_, err = Read(strings.NewReader("\xff"), &errs, false, true, "Prompt: ", "qits test")
	var f *failure.Error
	if !errors.As(err, &f) || f.Exit != failure.Usage || !strings.Contains(f.Message, "not UTF-8") {
		t.Errorf("invalid utf8: got %#v", err)
	}
}

func TestReadTerminalReaderFallback(t *testing.T) {
	var errs strings.Builder
	got, err := Read(strings.NewReader("hidden-token\n"), &errs, true, true, "Enter secret: ", "qits test")
	if err != nil || got != "hidden-token" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if errs.String() != "Enter secret: \n" {
		t.Errorf("errs=%q", errs.String())
	}
	if strings.Contains(errs.String(), "hidden-token") {
		t.Error("secret echoed to stderr")
	}

	errs.Reset()
	_, err = Read(strings.NewReader("\n"), &errs, true, true, "Enter secret: ", "qits test")
	var f *failure.Error
	if !errors.As(err, &f) || f.Exit != failure.Usage || f.Message != "Nothing was entered. Nothing was sent." {
		t.Errorf("empty terminal: %#v", err)
	}
}

func TestSuppressEchoAndRestore(t *testing.T) {
	// Non-terminal readers return a no-op restore.
	restorePipe, err := SuppressEcho(strings.NewReader("x"))
	if err != nil {
		t.Fatalf("non-file SuppressEcho: %v", err)
	}
	restorePipe()

	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()
	restoreOSPipe, err := SuppressEcho(pr)
	if err != nil {
		t.Fatalf("pipe SuppressEcho: %v", err)
	}
	restoreOSPipe()

	// Real PTY: SuppressEcho clears ECHO and ECHONL, nests safely, and restores exact mode.
	term := testkit.NewTerminal(t, 80, 24)
	before := term.Mode()
	if before.Lflag&unix.ECHO == 0 {
		t.Fatal("expected ECHO enabled initially on PTY")
	}

	restore1, err := SuppressEcho(term.Program)
	if err != nil {
		t.Fatalf("SuppressEcho 1: %v", err)
	}
	if mode := term.Mode(); mode.Lflag&(unix.ECHO|unix.ECHONL) != 0 {
		t.Fatalf("expected ECHO and ECHONL off, got Lflag=%#x", mode.Lflag)
	}

	restore2, err := SuppressEcho(term.Program)
	if err != nil {
		t.Fatalf("SuppressEcho 2: %v", err)
	}
	// Releasing inner guard must keep ECHO off until outer releases.
	restore2()
	restore2() // idempotent
	if mode := term.Mode(); mode.Lflag&unix.ECHO != 0 {
		t.Fatal("inner restore prematurely re-enabled ECHO")
	}

	restore1()
	restore1() // idempotent
	if after := term.Mode(); after != before {
		t.Fatalf("terminal mode not restored: got %+v want %+v", after, before)
	}
}

func TestReadRealPTYImmediateAfterPromptNoEcho(t *testing.T) {
	for _, tc := range []struct {
		name  string
		paste bool
	}{
		{"paste", true},
		{"type", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			person, program, err := testkit.PseudoTerminal(80, 24)
			if err != nil {
				t.Fatal(err)
			}
			defer person.Close()
			defer program.Close()

			before, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}

			const secret = "super-secret-value-123"
			done := make(chan struct {
				val string
				err error
			}, 1)
			go func() {
				val, err := Read(program, program, true, true, "Enter secret: ", "qits test")
				done <- struct {
					val string
					err error
				}{val, err}
			}()

			// Wait for the prompt and immediately type/paste with zero delay.
			buf := make([]byte, 256)
			var seen strings.Builder
			for !strings.Contains(seen.String(), "Enter secret: ") {
				n, err := person.Read(buf)
				if err != nil {
					t.Fatal(err)
				}
				seen.Write(buf[:n])
			}
			if tc.paste {
				if _, err := io.WriteString(person, secret+"\r"); err != nil {
					t.Fatal(err)
				}
			} else {
				for _, ch := range secret + "\r" {
					if _, err := io.WriteString(person, string(ch)); err != nil {
						t.Fatal(err)
					}
				}
			}

			res := <-done
			if res.err != nil || res.val != secret {
				t.Fatalf("got val=%q err=%v", res.val, res.err)
			}

			after, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			if *after != *before {
				t.Errorf("terminal mode not restored: got %+v want %+v", *after, *before)
			}

			_ = program.Close()
			for {
				n, err := person.Read(buf)
				if n > 0 {
					seen.Write(buf[:n])
				}
				if err != nil {
					break
				}
			}
			if got := seen.String(); got != "Enter secret: \r\n" {
				t.Errorf("unexpected PTY output (secret leaked?): %q", got)
			}
		})
	}
}

func TestReadRealPTYTypedBeforePromptNoEcho(t *testing.T) {
	person, program, err := testkit.PseudoTerminal(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer person.Close()
	defer program.Close()

	before, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}

	restore, err := SuppressEcho(program)
	if err != nil {
		t.Fatal(err)
	}

	// Paste the full secret BEFORE Read is even called or prompt is written.
	const secret = "early-pasted-secret-987"
	if _, err := io.WriteString(person, secret+"\r"); err != nil {
		t.Fatal(err)
	}

	val, err := Read(program, program, true, true, "Enter secret: ", "qits test")
	restore()
	if err != nil || val != secret {
		t.Fatalf("got val=%q err=%v", val, err)
	}

	after, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	if *after != *before {
		t.Errorf("terminal mode not restored: got %+v want %+v", *after, *before)
	}

	_ = program.Close()
	raw, _ := io.ReadAll(person)
	if got := string(raw); got != "Enter secret: \r\n" {
		t.Errorf("early paste echoed on PTY: %q", got)
	}
}

// TestSecretInputSignalHelper is invoked as a subprocess by
// TestSuppressEchoRestoresOnCtrlCAndSIGTERM so a real controlling PTY delivers
// real SIGINT / SIGTERM signals without terminating the test runner.
func TestSecretInputSignalHelper(t *testing.T) {
	mode := os.Getenv("QITS_TEST_SIGNAL_HELPER")
	if mode == "" {
		return
	}
	restore, err := SuppressEcho(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "SuppressEcho: %v\n", err)
		os.Exit(10)
	}
	defer restore()

	switch mode {
	case "prompt":
		_, _ = Read(os.Stdin, os.Stderr, true, true, "Enter secret: ", "qits test")
	case "before-prompt":
		_, _ = fmt.Fprintln(os.Stderr, "READY")
		time.Sleep(30 * time.Second)
	}
}

func TestSuppressEchoRestoresOnCtrlCAndSIGTERM(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		helperMode string
		waitFor    string
		sendCtrlC  bool
		wantSignal syscall.Signal
	}{
		{"ctrl-c-at-prompt", "prompt", "Enter secret: ", true, syscall.SIGINT},
		{"sigterm-at-prompt", "prompt", "Enter secret: ", false, syscall.SIGTERM},
		{"ctrl-c-before-prompt", "before-prompt", "READY", true, syscall.SIGINT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			person, program, err := testkit.PseudoTerminal(80, 24)
			if err != nil {
				t.Fatal(err)
			}
			defer person.Close()
			defer program.Close()

			before, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command(exe, "-test.run=^TestSecretInputSignalHelper$")
			cmd.Env = append(os.Environ(), "QITS_TEST_SIGNAL_HELPER="+tc.helperMode)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = program, program, program
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}

			// Collect all PTY output in the background so reads never block.
			outCh := make(chan string, 1)
			ready := make(chan struct{})
			go func() {
				buf := make([]byte, 256)
				var seen strings.Builder
				signaled := false
				for {
					n, err := person.Read(buf)
					if n > 0 {
						seen.Write(buf[:n])
						if !signaled && strings.Contains(seen.String(), tc.waitFor) {
							signaled = true
							close(ready)
						}
					}
					if err != nil {
						break
					}
				}
				outCh <- seen.String()
			}()

			select {
			case <-ready:
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatalf("timed out waiting for %q", tc.waitFor)
			}

			// Confirm ECHO is off while child is active.
			during, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			if during.Lflag&unix.ECHO != 0 {
				t.Error("expected ECHO to be off while child holds SuppressEcho")
			}

			// Paste partial secret before interrupting — nothing may echo.
			const partial = "partial-secret-before-interrupt"
			if _, err := io.WriteString(person, partial); err != nil {
				t.Fatal(err)
			}
			if tc.sendCtrlC {
				if _, err := io.WriteString(person, "\x03"); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			}

			waitErr := cmd.Wait()
			if waitErr == nil {
				t.Fatal("expected signal exit, got exit 0")
			}
			ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
			if !ok || !ws.Signaled() || ws.Signal() != tc.wantSignal {
				t.Fatalf("expected signal %v, got state=%v waitErr=%v", tc.wantSignal, cmd.ProcessState, waitErr)
			}

			// Confirm ECHO is restored on the PTY after the interrupted child exited.
			after, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			if after.Lflag&unix.ECHO == 0 {
				t.Errorf("ECHO was NOT restored after %v: before=%#x after=%#x", tc.wantSignal, before.Lflag, after.Lflag)
			}

			_ = program.Close()
			got := <-outCh
			if strings.Contains(got, partial) || strings.Contains(got, "part") {
				t.Errorf("partial secret echoed on PTY before %v: %q", tc.wantSignal, got)
			}
		})
	}
}
