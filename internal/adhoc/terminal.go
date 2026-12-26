package adhoc

import (
	"os"
)

// terminal is where the agent's harness runs: on this machine, or in a
// workspace. The heading does not know which.
type terminal interface {
	// pieces is what it shows. The channel closes when the harness has ended.
	pieces() <-chan piece
	write(raw []byte)
	resize(width, height int)
}

// piece is some output, or news about the terminal.
type piece struct {
	raw    []byte
	replay bool    // raw was shown before: nobody waits for an answer to it
	fresh  bool    // from here on it is another terminal, which begins empty
	note   *string // for the heading, until the next fresh one
	block  *string // why no message is typed into the prompt; empty when nothing the person did is in the way
	dialog *bool   // with block: whether a dialog is open; nil when the daemon does not know
}

// here is a terminal on this machine.
type here struct {
	pty *os.File
	out chan piece
}

func hereOf(pty *os.File) *here {
	h := &here{pty, make(chan piece, 64)}
	go func() {
		defer close(h.out)
		for {
			buffer := make([]byte, 32<<10)
			n, err := pty.Read(buffer)
			if n > 0 {
				h.out <- piece{raw: buffer[:n]}
			}
			if err != nil { // the harness has ended
				return
			}
		}
	}()
	return h
}

func (h *here) pieces() <-chan piece     { return h.out }
func (h *here) write(raw []byte)         { _, _ = h.pty.Write(raw) }
func (h *here) resize(width, height int) { _ = resizePty(h.pty, width, height) }
