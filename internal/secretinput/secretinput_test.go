package secretinput

import (
	"errors"
	"io"
	"strings"
	"testing"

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

func TestReadRealPseudoTerminalHidesSecret(t *testing.T) {
	person, program, err := testkit.PseudoTerminal(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer person.Close()
	defer program.Close()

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

	// Wait for the prompt on the user side of the PTY before typing.
	buf := make([]byte, 256)
	var seen strings.Builder
	for !strings.Contains(seen.String(), "Enter secret: ") {
		n, err := person.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		seen.Write(buf[:n])
	}
	if _, err := io.WriteString(person, secret+"\r"); err != nil {
		t.Fatal(err)
	}

	res := <-done
	if res.err != nil || res.val != secret {
		t.Fatalf("got val=%q err=%v", res.val, res.err)
	}
	// Close the program side so reading the remaining PTY output terminates cleanly.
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
	if strings.Contains(seen.String(), secret) {
		t.Errorf("secret was echoed on PTY: %q", seen.String())
	}
}
