package adhoc

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// token is a piece of what the terminal sent: a key, a mouse event, an
// answer, or a pasted text. raw goes to the harness as it is.
type token struct {
	raw   []byte
	key   string // "f1", "ctrl-f1", "up", "enter", "escape", ... or "" for all else
	mouse *mouse
}

// mouse is an event in the SGR form; column and row count from 1.
type mouse struct {
	button, column, row int
	released            bool
}

func (m mouse) press() bool { return !m.released && m.button&(32|64) == 0 }
func (m mouse) moved() bool { return m.button&32 != 0 }
func (m mouse) wheel() int { // -1 up, 1 down
	if m.button&64 == 0 {
		return 0
	}
	return m.button&1*2 - 1
}

func (m mouse) bytes() []byte {
	end := 'M'
	if m.released {
		end = 'm'
	}
	return fmt.Appendf(nil, "\x1b[<%d;%d;%d%c", m.button, m.column, m.row, end)
}

var pasteStart, pasteEnd = []byte("\x1b[200~"), []byte("\x1b[201~")

// reader cuts the bytes of the terminal into tokens.
type reader struct {
	held    []byte // an escape sequence that has not come whole
	pasting bool
}

// feed takes what came, and returns the tokens that are whole.
func (r *reader) feed(chunk []byte) (out []token) {
	in := append(r.held, chunk...)
	r.held = nil
	for len(in) > 0 {
		if r.pasting { // nothing in a pasted text is a key
			end := bytes.Index(in, pasteEnd)
			if end >= 0 {
				end += len(pasteEnd)
				r.pasting = false
			} else {
				end = len(in)
				for n := min(len(pasteEnd)-1, len(in)); n > 0; n-- {
					if bytes.HasSuffix(in, pasteEnd[:n]) {
						end = len(in) - n
						break
					}
				}
				if end == 0 {
					r.held = bytes.Clone(in)
					return out
				}
			}
			out, in = append(out, token{raw: bytes.Clone(in[:end])}), in[end:]
			continue
		}
		n := length(in)
		if n == 0 {
			r.held = bytes.Clone(in)
			return out
		}
		one := bytes.Clone(in[:n])
		in = in[n:]
		if bytes.Equal(one, pasteStart) {
			r.pasting = true
			out = append(out, token{raw: one})
			continue
		}
		out = append(out, token{raw: one, key: keyOf(one), mouse: mouseOf(one)})
	}
	return out
}

// flush gives up waiting: a lone ESC is the key.
func (r *reader) flush() (out []token) {
	if len(r.held) > 0 && !r.pasting {
		out = []token{{raw: r.held, key: keyOf(r.held)}}
		r.held = nil
	}
	return out
}

// length is that of the first token, 0 when its end has not come.
func length(in []byte) int {
	if in[0] != 0x1b {
		if end := bytes.IndexByte(in, 0x1b); end > 0 && in[0] >= 0x20 && in[0] != 0x7f {
			in = in[:end]
		}
		// A control character is a token of its own, a text is one as a whole.
		for i, b := range in {
			if b < 0x20 || b == 0x7f {
				return max(i, 1)
			}
		}
		return len(in)
	}
	if len(in) == 1 {
		return 0
	}
	switch in[1] {
	case '[':
		for i := 2; i < len(in); i++ {
			if in[i] >= 0x40 && in[i] <= 0x7e && !(i == 2 && in[i] == '[') { // ESC [ [ A is F1 of a console
				return i + 1
			}
		}
		return 0
	case 'O':
		if len(in) < 3 {
			return 0
		}
		return 3
	case ']', 'P', '_', '^', 'X': // an answer, up to BEL or ST
		for i := 2; i < len(in); i++ {
			if in[i] == 0x07 {
				return i + 1
			}
			if in[i] == 0x1b && i+1 < len(in) && in[i+1] == '\\' {
				return i + 2
			}
		}
		if len(in) > 1<<16 {
			return len(in)
		}
		return 0
	case 0x1b:
		return 1
	}
	return 2 // Alt and a key
}

var controlKeys = map[byte]string{'\r': "enter", '\n': "enter", 0x1b: "escape", 0x1a: "ctrl-z", 0x7f: "backspace", 0x08: "backspace", 0x03: "ctrl-c", 0x1d: "ctrl-]"}
var letterKeys = map[byte]string{'A': "up", 'B': "down", 'H': "home", 'F': "end", 'P': "f1", 'Q': "f2"}
var numberKeys = map[int]string{5: "page-up", 6: "page-down", 11: "f1", 12: "f2"}
var codeKeys = map[int]string{13: "enter", 27: "escape", 122: "z", 99: "c", 93: "]"}

// keyOf names a key, in the old form or in that of the kitty protocol. A
// released key is "released".
func keyOf(raw []byte) string {
	if len(raw) == 1 {
		return controlKeys[raw[0]]
	}
	if raw[0] != 0x1b || len(raw) < 3 {
		return ""
	}
	last := raw[len(raw)-1]
	if raw[1] == 'O' {
		return letterKeys[last]
	}
	if raw[1] != '[' {
		return ""
	}
	if string(raw) == "\x1b[[A" {
		return "f1"
	}
	if string(raw) == "\x1b[[B" {
		return "f2"
	}
	parts := strings.Split(string(raw[2:len(raw)-1]), ";")
	code, err := strconv.Atoi(strings.Split(parts[0], ":")[0])
	if err != nil && parts[0] != "" {
		return ""
	}
	name := letterKeys[last]
	switch last {
	case '~':
		name = numberKeys[code]
	case 'u':
		name = codeKeys[code]
	}
	if name == "" || len(parts) < 2 {
		if len(name) == 1 {
			return ""
		}
		return name
	}
	modifier, event, _ := strings.Cut(parts[1], ":")
	if event == "3" {
		return "released"
	}
	bits, _ := strconv.Atoi(modifier)
	switch bits = max(bits-1, 0) & 0b1111; bits { // the locks do not count
	case 0:
		return name
	case 4:
		return "ctrl-" + name
	}
	return ""
}

func mouseOf(raw []byte) *mouse {
	text, ok := strings.CutPrefix(string(raw), "\x1b[<")
	if !ok || len(text) < 2 {
		return nil
	}
	var m mouse
	if n, _ := fmt.Sscanf(text[:len(text)-1], "%d;%d;%d", &m.button, &m.column, &m.row); n != 3 {
		return nil
	}
	m.released = text[len(text)-1] == 'm'
	return &m
}
