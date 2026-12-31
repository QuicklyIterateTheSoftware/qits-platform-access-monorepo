package adhoc

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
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
	held     []byte // an escape sequence or a character that has not come whole
	pasting  bool
	dropping bool // the rest of what the clipboard holds
	escaped  bool // the last token was an ESC on its own
}

// clip finds where a terminal's answer with the clipboard's content begins:
// ESC ] 52 ; or its 8-bit form. Nothing here asks for it, so it goes nowhere.
// whole is false when more has to come to know it.
func clip(in []byte) (at int, whole bool) {
	const code = "52;"
	for i := 0; i < len(in); {
		r, n := utf8.DecodeRune(in[i:])
		switch {
		case r == 0x9d, r == utf8.RuneError && in[i] == 0x9d:
		case in[i] == 0x1b && i+1 < len(in) && in[i+1] == ']':
			n = 2
		default:
			i += n
			continue
		}
		rest := in[i+n:]
		if len(rest) >= len(code) && string(rest[:len(code)]) == code {
			return i, true
		}
		if strings.HasPrefix(code, string(rest)) {
			return i, false
		}
		i += n
	}
	return len(in), true
}

// clipEnd is where the answer ends, or -1.
func clipEnd(in []byte) int {
	for i, b := range in {
		switch {
		case b == 0x9c, b == 0x07:
			return i + 1
		case b == 0x1b && i+1 == len(in):
			return -1
		case b == 0x1b && in[i+1] == '\\':
			return i + 2
		case b < 0x20: // a key: the answer was cut off
			return i
		}
	}
	return -1
}

// partial is the length of a character at the end that has not come whole.
func partial(in []byte) int {
	for i := 1; i < utf8.UTFMax && i <= len(in); i++ {
		if start := in[len(in)-i:]; utf8.RuneStart(start[0]) {
			if !utf8.FullRune(start) {
				return i
			}
			return 0
		}
	}
	return 0
}

// feed takes what came, and returns the tokens that are whole.
func (r *reader) feed(chunk []byte) (out []token) {
	in := append(r.held, chunk...)
	r.held = nil
	if n := partial(in); n > 0 {
		defer func(tail []byte) { r.held = append(r.held, tail...) }(bytes.Clone(in[len(in)-n:]))
		in = in[:len(in)-n]
	}
	if r.escaped && len(in) > 0 { // the answer may come behind its ESC with a pause
		r.escaped = false
		if at, whole := clip(append([]byte{0x1b}, in...)); at == 0 && whole {
			r.dropping, in = true, in[1:]
		}
	}
	for len(in) > 0 {
		if r.dropping {
			end := clipEnd(in)
			if end < 0 {
				if in[len(in)-1] == 0x1b { // of its end
					r.held = []byte{0x1b}
				}
				return out
			}
			r.dropping, in = false, in[end:]
			continue
		}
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
		at, whole := clip(in)
		if at == 0 && whole {
			r.dropping, in = true, in[1:]
			continue
		}
		n := 0
		if at > 0 {
			n = length(in[:at])
		}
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
	if len(r.held) > 0 && !r.pasting && !r.dropping && partial(r.held) == 0 && !answers(r.held) {
		out = []token{{raw: r.held, key: keyOf(r.held)}}
		r.escaped = len(r.held) == 1 && r.held[0] == 0x1b
		r.held = nil
	}
	return out
}

// answers says that the start of an answer is held. Alt-] looks like it: it
// waits for the next key.
func answers(held []byte) bool {
	return len(held) > 1 && held[0] == 0x1b && held[1] == ']' || held[0] == 0x9d || bytes.HasPrefix(held, []byte("\u009d"))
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
		if in[2] >= '2' && in[2] <= '9' {
			if len(in) < 4 {
				return 0
			}
			return 4
		}
		return 3
	case ']', 'P', '_', '^', 'X': // an answer, up to BEL or ST
		for i := 2; i < len(in); i++ {
			if in[i] == 0x07 {
				return i + 1
			}
			if in[1] == ']' && in[i] < 0x20 && in[i] != 0x1b { // a key: it was cut off
				return i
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
var letterKeys = map[byte]string{'A': "up", 'B': "down", 'C': "right", 'D': "left", 'H': "home", 'F': "end", 'P': "f1", 'Q': "f2", 'S': "f4"}
var numberKeys = map[int]string{3: "delete", 5: "page-up", 6: "page-down", 11: "f1", 12: "f2", 13: "f3", 14: "f4", 15: "f5", 17: "f6", 18: "f7", 19: "f8", 20: "f9", 21: "f10", 23: "f11", 24: "f12"}
var codeKeys = map[int]string{13: "enter", 27: "escape", 122: "z", 99: "c", 93: "]"}

// unmodifiedFKeys maps a shifted function key to the unmodified VT sequence
// that the underlying harness expects for that function key (qits-6108).
var unmodifiedFKeys = map[string][]byte{
	"shift-f1":  []byte("\x1bOP"),
	"shift-f2":  []byte("\x1bOQ"),
	"shift-f3":  []byte("\x1bOR"),
	"shift-f4":  []byte("\x1bOS"),
	"shift-f5":  []byte("\x1b[15~"),
	"shift-f6":  []byte("\x1b[17~"),
	"shift-f7":  []byte("\x1b[18~"),
	"shift-f8":  []byte("\x1b[19~"),
	"shift-f9":  []byte("\x1b[20~"),
	"shift-f10": []byte("\x1b[21~"),
	"shift-f11": []byte("\x1b[23~"),
	"shift-f12": []byte("\x1b[24~"),
}

// keyOf names a key, in the old form or in that of the kitty protocol. A
// released key is "released".
func keyOf(raw []byte) string {
	key, _ := parseKey(raw)
	return key
}

// isShiftFKeyRelease says whether raw is a Kitty key-release event for
// Shift+F1 through Shift+F12 (with or without lock modifiers).
func isShiftFKeyRelease(raw []byte) bool {
	_, shiftFRelease := parseKey(raw)
	return shiftFRelease
}

func parseKey(raw []byte) (key string, shiftFRelease bool) {
	if len(raw) == 1 {
		return controlKeys[raw[0]], false
	}
	if raw[0] != 0x1b || len(raw) < 3 {
		return "", false
	}
	last := raw[len(raw)-1]
	if raw[1] == 'O' {
		if len(raw) == 3 {
			if last == 'R' { // after a [ it is the place of the cursor
				return "f3", false
			}
			return letterKeys[last], false
		}
		if len(raw) == 4 && raw[2] == '2' {
			name := letterKeys[last]
			if last == 'R' {
				name = "f3"
			}
			if _, ok := unmodifiedFKeys["shift-"+name]; ok {
				return "shift-" + name, false
			}
		}
		return "", false
	}
	if raw[1] != '[' {
		return "", false
	}
	if string(raw) == "\x1b[[A" {
		return "f1", false
	}
	if string(raw) == "\x1b[[B" {
		return "f2", false
	}
	if string(raw) == "\x1b[[C" {
		return "f3", false
	}
	if string(raw) == "\x1b[[D" {
		return "f4", false
	}
	if string(raw) == "\x1b[[E" {
		return "f5", false
	}
	parts := strings.Split(string(raw[2:len(raw)-1]), ";")
	code, err := strconv.Atoi(strings.Split(parts[0], ":")[0])
	if err != nil && parts[0] != "" {
		return "", false
	}
	name := letterKeys[last]
	switch last {
	case '~':
		name = numberKeys[code]
	case 'u':
		name = codeKeys[code]
	}
	if len(parts) < 2 {
		if len(name) == 1 {
			return "", false
		}
		return name, false
	}
	modifier, event, _ := strings.Cut(parts[1], ":")
	bits, _ := strconv.Atoi(modifier)
	bits = max(bits-1, 0) & 0b1111 // the locks do not count
	if last == 'R' {
		if len(parts) != 2 || parts[0] != "1" || bits != 1 {
			return "", false
		}
		name = "f3"
	}
	if name == "" {
		return "", false
	}
	if event == "3" {
		_, shiftF := unmodifiedFKeys["shift-"+name]
		return "released", bits == 1 && shiftF
	}
	switch bits {
	case 0:
		return name, false
	case 1:
		if _, ok := unmodifiedFKeys["shift-"+name]; ok {
			return "shift-" + name, false
		}
	case 4:
		return "ctrl-" + name, false
	}
	return "", false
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
