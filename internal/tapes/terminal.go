package tapes

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The size of every recording.
const (
	columns = 110
	rows    = 30
)

// cell is one place of the screen. The second cell of a wide character has 0.
type cell struct {
	char         rune
	dim, inverse bool
}

type screen [rows][columns]cell

func blank() *screen {
	var s screen
	for i := range s {
		s.clear(i, 0)
	}
	return &s
}

func (s *screen) clear(row, from int) {
	for i := from; i < columns; i++ {
		s[row][i] = cell{char: ' '}
	}
}

// line is a row as text, without the spaces at its end.
func (s *screen) line(row int) string {
	var out strings.Builder
	for _, c := range s[row] {
		if c.char != 0 {
			out.WriteRune(c.char)
		}
	}
	return strings.TrimRight(out.String(), " ")
}

// String is the screen as the recordings show it. The first column says what
// the row looks like: ">" is highlighted, "." is dim.
func (s *screen) String() string {
	var lines []string
	for row := range s {
		mark := " "
		for _, c := range s[row] {
			if c.inverse {
				mark = ">"
				break
			}
			if c.dim && c.char != ' ' {
				mark = "."
			}
		}
		lines = append(lines, strings.TrimRight(mark+" "+s.line(row), " "))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// terminal does what a terminal does with the bytes of a program. It knows
// only what qits sends, and fails on all else: a library would drop that
// silently.
type terminal struct {
	*screen
	main     *screen // while a program shows the other one
	row, col int
	style    cell   // of the next character
	rest     []byte // the begin of a sequence whose end has not come
	painting bool   // the program says that the screen is not complete
	err      error
}

func newTerminal() *terminal { return &terminal{screen: blank()} }

func (t *terminal) Write(output []byte) (int, error) {
	in := append(t.rest, output...)
	for len(in) > 0 && t.err == nil {
		used := t.take(in)
		if used == 0 {
			break
		}
		in = in[used:]
	}
	t.rest = slices.Clone(in)
	return len(output), t.err
}

// take obeys the first character or sequence and says how long it was, or 0
// when it has no end yet.
func (t *terminal) take(in []byte) int {
	switch in[0] {
	case '\r':
		t.col = 0
		return 1
	case '\n':
		t.down()
		return 1
	case '\b':
		t.col = max(0, min(t.col, columns-1)-1)
		return 1
	case '\t':
		t.col = min(columns-1, t.col/8*8+8)
		return 1
	case '\x1b':
		if len(in) == 1 {
			return 0
		}
		if link := []byte("\x1b]8;"); bytes.HasPrefix(in, link[:min(len(in), len(link))]) && in[1] == ']' {
			// A link: only its text is on the screen.
			if end := bytes.Index(in, []byte("\x1b\\")); end > 0 {
				return end + 2
			}
			return 0
		}
		end := slices.IndexFunc(in[2:], func(r byte) bool { return r >= '@' && r <= '~' })
		if in[1] != '[' {
			t.err = fmt.Errorf("the recorder does not know the sequence %q", in[:2])
		} else if end >= 0 {
			t.sequence(string(in[2:2+end]), in[2+end])
			return end + 3
		}
		return 0
	}
	if !utf8.FullRune(in) {
		return 0
	}
	char, size := utf8.DecodeRune(in)
	if safetext.Control(char) {
		t.err = fmt.Errorf("the recorder does not know the control character %q", char)
		return 0
	}
	t.put(char)
	return size
}

func (t *terminal) put(char rune) {
	width := safetext.RuneCells(char)
	if width == 0 {
		return
	}
	if t.col+width > columns { // a full line breaks only when more comes
		t.col = 0
		t.down()
	}
	one := t.style
	one.char = char
	t.screen[t.row][t.col] = one
	if width == 2 {
		one.char = 0
		t.screen[t.row][t.col+1] = one
	}
	t.col += width
}

func (t *terminal) down() {
	if t.row < rows-1 {
		t.row++
		return
	}
	copy(t.screen[:], t.screen[1:])
	t.clear(rows-1, 0)
}

func (t *terminal) sequence(parameters string, name byte) {
	number := func(text string, missing int) int {
		if n, err := strconv.Atoi(text); err == nil {
			return n
		}
		return missing
	}
	switch full := parameters + string(name); {
	case full == "?1049h":
		t.main, t.screen = t.screen, blank()
	case full == "?1049l":
		t.screen, t.main = t.main, nil
	case full == "?2026h", full == "?2026l":
		t.painting = name == 'h'
	case full == "?25h", full == "?25l", full == "3J": // the cursor and the lines above are not recorded
	case full == "2J":
		*t.screen = *blank()
	case full == "K":
		t.clear(t.row, min(t.col, columns))
	case name == 'H':
		row, col, _ := strings.Cut(parameters, ";")
		t.row, t.col = min(number(row, 1), rows)-1, min(number(col, 1), columns)-1
	case name == 'm':
		for _, one := range strings.Split(parameters, ";") {
			switch one {
			case "", "0":
				t.style = cell{}
			case "2":
				t.style.dim = true
			case "7":
				t.style.inverse = true
			default:
				t.err = fmt.Errorf("the recorder does not know the style %q", one)
			}
		}
	default:
		t.err = fmt.Errorf("the recorder does not know the sequence %q", "\x1b["+full)
	}
}
