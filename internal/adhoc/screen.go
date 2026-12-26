package adhoc

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// screen is the harness's terminal, and how it gets onto the person's: the
// cells below the heading, and all that is no text straight through.
type screen struct {
	*cvt.Emulator
	through  strings.Builder // for the person's terminal, before the next paint
	modes    map[int]bool    // that the harness has set
	pushed   int             // of the kitty keyboard protocol
	modified bool            // modifyOtherKeys is on
	replay   bool            // what comes was shown before: no question of it counts
	holding  time.Time       // since when it holds back an unfinished picture
	lines    []string        // on the person's terminal now
	foot     []string        // the lines below the harness
	caret    *[2]int         // the column and the line in foot that has the cursor instead of the harness
	begun    []byte          // the start of a sequence that may ask for a repeat
}

// passed are the modes of the person's terminal that the harness decides.
// Others are the emulator's business: 2048 would tell the size without the
// heading, 1016 counts the mouse in pixels.
var passed = []int{1, 1000, 1002, 1003, 1004, 1006, 1007, 2004, 2031}

// ours are the modes that qits itself needs, for clicks in the heading.
var ours = []int{1000, 1006}

const (
	synchronized = 2026
	resizeReport = 2048
	longestHold  = 150 * time.Millisecond
)

// mostCopied is in base64, so 768 KB of text.
const mostCopied = 1 << 20

var (
	clipboard    = regexp.MustCompile(`^52;([cpqs0-7]*);([A-Za-z0-9+/]+={0,2})$`)
	capabilities = regexp.MustCompile(`^[0-9A-Fa-f;]*$`)
)

// harmless says that the text has no control character in any form. A terminal
// takes the 8-bit ones for the start and the end of a sequence, also when they
// come as UTF-8.
func harmless(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, unicode.IsControl)
}

func newScreen(width, height int) *screen {
	s := &screen{Emulator: cvt.NewEmulator(width, height), modes: map[int]bool{}}
	number := func(mode ansi.Mode) int {
		if dec, ok := mode.(ansi.DECMode); ok {
			return int(dec)
		}
		return -1
	}
	s.SetCallbacks(cvt.Callbacks{
		Bell: func() {
			if !s.replay {
				s.through.WriteByte(7)
			}
		},
		EnableMode:  func(mode ansi.Mode) { s.mode(number(mode), true) },
		DisableMode: func(mode ansi.Mode) { s.mode(number(mode), false) },
	})
	// Questions to the terminal go to the real one. Its answers come back as
	// input, in the order the harness asked.
	sets := func(prefix, last byte) bool { return last == 'm' || last == 'u' && prefix != '?' }
	csi := func(prefix, between, last byte, only func(ansi.Params) bool) {
		s.RegisterCsiHandler(ansi.Command(prefix, between, last), func(params ansi.Params) bool {
			if only != nil && !only(params) {
				return false
			}
			if s.replay && !sets(prefix, last) {
				return true
			}
			s.through.WriteString("\x1b[")
			if prefix != 0 {
				s.through.WriteByte(prefix)
			}
			for i, p := range params {
				if i > 0 {
					s.through.WriteByte(';')
				}
				if n := p.Param(-1); n >= 0 {
					fmt.Fprint(&s.through, n)
				}
			}
			if between != 0 {
				s.through.WriteByte(between)
			}
			s.through.WriteByte(last)
			return true
		})
	}
	first := func(params ansi.Params, missing int) int {
		n, _, _ := params.Param(0, missing)
		return n
	}
	csi(0, 0, 'c', nil)
	csi('>', 0, 'c', nil)
	csi('=', 0, 'c', nil)
	csi('>', 0, 'q', nil)
	csi('?', 0, 'u', nil)
	csi('=', 0, 'u', nil)
	csi('>', 0, 'u', func(ansi.Params) bool { s.pushed++; return true })
	csi('<', 0, 'u', func(params ansi.Params) bool { s.pushed = max(0, s.pushed-max(1, first(params, 1))); return true })
	csi('>', 0, 'm', func(ansi.Params) bool { s.modified = true; return true })
	csi('?', 0, 'n', func(params ansi.Params) bool { return first(params, 0) == 996 }) // light or dark
	csi('?', '$', 'p', func(params ansi.Params) bool { return first(params, 0) != resizeReport })
	for _, code := range []int{0, 1, 2, 4, 9, 10, 11, 12, 22, 99, 104, 777} { // titles, colours, notifications
		s.RegisterOscHandler(code, func(data []byte) bool {
			asks := strings.HasSuffix(string(data), ";?")
			if code >= 10 && code <= 12 && !asks {
				return false // a colour for its own cells
			}
			if s.replay && code > 2 || !harmless(string(data)) { // a question, a notification
				return true
			}
			s.through.WriteString("\x1b]" + string(data) + "\x1b\\")
			return true
		})
	}
	// The harness may copy: the person reads what they copied in there. It may
	// not read the clipboard, which holds what they copied elsewhere.
	s.RegisterOscHandler(52, func(data []byte) bool {
		if copies := clipboard.FindSubmatch(data); copies != nil && len(copies[2]) <= mostCopied && !s.replay {
			fmt.Fprintf(&s.through, "\x1b]52;%s;%s\x1b\\", copies[1], copies[2])
		}
		return true
	})
	s.RegisterDcsHandler(ansi.Command(0, '+', 'q'), func(_ ansi.Params, data []byte) bool {
		if s.replay || !capabilities.Match(data) {
			return true
		}
		s.through.WriteString("\x1bP+q" + string(data) + "\x1b\\")
		return true
	})
	return s
}

// repeats is the wish to repeat the last character (REP), begins the start of
// one at the end of a piece.
var (
	repeats = regexp.MustCompile(`\x1b\[([0-9]*)b`)
	begins  = regexp.MustCompile(`\x1b(\[[0-9]{0,9})?$`)
)

// longestRepeated is in bytes: enough for an emoji of several parts.
const longestRepeated = 32

// Write takes what the harness writes. The emulator repeats only characters of
// one byte, else the last one of these: a line of ─ becomes one of n. So the
// others are written out here.
func (s *screen) Write(raw []byte) (int, error) {
	text := append(s.begun, raw...)
	s.begun = nil
	if at := begins.FindIndex(text); at != nil {
		text, s.begun = text[:at[0]], slices.Clone(text[at[0]:])
	}
	for {
		at := repeats.FindSubmatchIndex(text)
		if at == nil {
			break
		}
		_, _ = s.Emulator.Write(text[:at[0]])
		if last := s.last(); len(last) > 1 {
			n, _ := strconv.Atoi(string(text[at[2]:at[3]]))
			for range min(max(n, 1), s.Width()*s.Height()) { // one by one, so that they never join into one that grows
				if len(last) <= longestRepeated {
					_, _ = s.Emulator.WriteString(last)
				}
			}
		} else {
			_, _ = s.Emulator.Write(text[at[0]:at[1]])
		}
		text = text[at[1]:]
	}
	_, err := s.Emulator.Write(text)
	return len(raw), err
}

func (s *screen) WriteString(text string) (int, error) { return s.Write([]byte(text)) }

// last is the character before the cursor.
func (s *screen) last() string {
	at := s.CursorPosition()
	for x := at.X - 1; x >= 0; x-- { // a wide one has cells without a width after it
		if cell := s.CellAt(x, at.Y); cell != nil && cell.Width > 0 {
			return cell.Content
		}
	}
	return ""
}

func (s *screen) mode(n int, on bool) {
	if n == synchronized {
		s.holding = time.Time{}
		if on {
			s.holding = time.Now()
		}
	}
	s.modes[n] = on
	if !slices.Contains(passed, n) || !on && slices.Contains(ours, n) {
		return
	}
	end := 'l'
	if on {
		end = 'h'
	}
	fmt.Fprintf(&s.through, "\x1b[?%d%c", n, end)
	if !on && (n == 1002 || n == 1003) { // some terminals then report no mouse at all
		s.through.WriteString("\x1b[?1000h")
	}
}

// mouse says whether the harness wants the event.
func (s *screen) mouse(m mouse) bool {
	if m.moved() && m.button&3 == 3 {
		return s.modes[1003]
	}
	if m.moved() {
		return s.modes[1002] || s.modes[1003]
	}
	return s.modes[1000] || s.modes[1002] || s.modes[1003]
}

// held: the harness is in the middle of a picture.
func (s *screen) held() bool { return !s.holding.IsZero() && time.Since(s.holding) < longestHold }

// row is a line of the harness as the person's terminal takes it.
func (s *screen) row(y int) string {
	var out strings.Builder
	var style uv.Style
	var link uv.Link
	out.WriteString("\x1b[m")
	for x := 0; x < s.Width(); {
		cell := s.CellAt(x, y)
		if cell == nil || cell.Width == 0 {
			cell = &uv.EmptyCell
		}
		if !cell.Style.Equal(&style) {
			out.WriteString(uv.StyleDiff(&style, &cell.Style))
			style = cell.Style
		}
		if next := cell.Link; next != link {
			if !harmless(next.Params + next.URL) {
				next = uv.Link{}
			}
			link = next
			out.WriteString("\x1b]8;" + link.Params + ";" + link.URL + "\x1b\\")
		}
		if harmless(cell.Content) {
			out.WriteString(cell.Content)
		} else {
			out.WriteString(strings.Repeat(" ", max(1, cell.Width)))
		}
		x += max(1, cell.Width)
		if len(cell.Content) > 1 && x < s.Width() { // the terminal may think it is wider or narrower
			fmt.Fprintf(&out, "\x1b[%dG", x+1)
		}
	}
	if link != (uv.Link{}) {
		out.WriteString("\x1b]8;;\x1b\\")
	}
	out.WriteString("\x1b[m")
	return out.String()
}

// flush sends what does not wait for a paint.
func (s *screen) flush(out io.Writer) {
	if s.through.Len() > 0 {
		_, _ = io.WriteString(out, s.through.String())
		s.through.Reset()
	}
}

// paint writes the lines that changed, and puts the cursor. head are the lines
// above the harness; hidden hides the cursor.
func (s *screen) paint(out io.Writer, head []string, hidden bool) {
	next := slices.Clone(head)
	for y := range s.Height() {
		next = append(next, s.row(y))
	}
	next = append(next, s.foot...)
	var changed strings.Builder
	for i, line := range next {
		if i >= len(s.lines) || s.lines[i] != line {
			fmt.Fprintf(&changed, "\x1b[%d;1H%s", i+1, line)
		}
	}
	s.lines = next
	at := s.CursorPosition()
	cursor := "\x1b[?25l"
	if s.caret != nil {
		at.X, at.Y = s.caret[0], s.Height()+s.caret[1]
		if !hidden {
			cursor = "\x1b[5 q\x1b[?25h"
		}
	} else if !hidden && !s.CursorHidden() {
		style, blink := s.CursorStyle()
		shape := int(style)*2 + 2
		if blink {
			shape--
		}
		cursor = fmt.Sprintf("\x1b[%d q\x1b[?25h", shape)
	}
	fmt.Fprintf(out, "\x1b[?2026h\x1b[?25l%s\x1b[%d;%dH%s\x1b[?2026l", changed.String(), at.Y+1+len(head), at.X+1, cursor)
}

const (
	enter = "\x1b[?1049h\x1b[?7l\x1b[2J\x1b[?1000h\x1b[?1006h"
	// leave turns off all that the harness may have left on.
	leave = "\x1b[m\x1b[?1l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1004l\x1b[?1006l\x1b[?1007l\x1b[?2004l\x1b[?2031l\x1b[?7h\x1b[0 q\x1b[?25h\x1b[?1049l"
)

// quiet turns off what this harness has turned on, before another one draws.
func (s *screen) quiet(out io.Writer) {
	s.flush(out)
	s.keyboard(out)
	for _, mode := range passed {
		if s.modes[mode] && !slices.Contains(ours, mode) {
			fmt.Fprintf(out, "\x1b[?%dl", mode)
		}
	}
	_, _ = io.WriteString(out, "\x1b[?1000h")
}

// left gives the person's terminal back.
func (s *screen) left(out io.Writer) {
	s.flush(out)
	s.keyboard(out)
	_, _ = io.WriteString(out, leave)
}

func (s *screen) keyboard(out io.Writer) {
	if s.pushed > 0 {
		fmt.Fprintf(out, "\x1b[<%du", s.pushed)
	}
	if s.modified {
		_, _ = io.WriteString(out, "\x1b[>4m")
	}
}
