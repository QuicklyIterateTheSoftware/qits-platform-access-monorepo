package testkit

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Terminal is a pseudo terminal: Person types and reads at one end, a program
// has the other.
type Terminal struct {
	Person, Program *os.File

	t     *testing.T
	mu    sync.Mutex
	shown bytes.Buffer
}

func NewTerminal(t *testing.T, width, height uint16) *Terminal {
	t.Helper()
	person, program, err := PseudoTerminal(width, height)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { person.Close() })
	t.Cleanup(func() { program.Close() })
	terminal := &Terminal{Person: person, Program: program, t: t}
	go func() {
		buffer := make([]byte, 1<<16)
		for {
			n, err := person.Read(buffer)
			if err != nil {
				return
			}
			terminal.mu.Lock()
			terminal.shown.Write(buffer[:n])
			terminal.mu.Unlock()
		}
	}()
	return terminal
}

func (c *Terminal) Resize(width, height uint16) {
	c.t.Helper()
	if err := unix.IoctlSetWinsize(int(c.Person.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: height, Col: width}); err != nil {
		c.t.Fatal(err)
	}
}

func (c *Terminal) Type(text string) {
	c.t.Helper()
	if _, err := c.Person.WriteString(text); err != nil {
		c.t.Fatal(err)
	}
}

// Until waits for the text on the screen, and takes all up to its end.
func (c *Terminal) Until(text string) string {
	c.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		c.mu.Lock()
		shown := c.shown.String()
		if at := strings.Index(shown, text); at >= 0 {
			taken := string(c.shown.Next(at + len(text)))
			c.mu.Unlock()
			return taken
		}
		c.mu.Unlock()
		if time.Now().After(deadline) {
			c.t.Fatalf("%q never came: %q", text, shown)
		}
	}
}

// Mode is how the terminal is set, to see whether a program gave it back.
func (c *Terminal) Mode() unix.Termios {
	c.t.Helper()
	mode, err := unix.IoctlGetTermios(int(c.Program.Fd()), unix.TCGETS)
	if err != nil {
		c.t.Fatal(err)
	}
	return *mode
}

// PseudoTerminal is both its ends: a person's and the program's.
func PseudoTerminal(width, height uint16) (person, program *os.File, err error) {
	person, err = os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	number, err := unix.IoctlGetInt(int(person.Fd()), unix.TIOCGPTN)
	if err == nil {
		err = unix.IoctlSetPointerInt(int(person.Fd()), unix.TIOCSPTLCK, 0)
	}
	if err == nil {
		err = unix.IoctlSetWinsize(int(person.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: height, Col: width})
	}
	if err == nil {
		program, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	}
	if err != nil {
		person.Close()
		return nil, nil, err
	}
	return person, program, nil
}
