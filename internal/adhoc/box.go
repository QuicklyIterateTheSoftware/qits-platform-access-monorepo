package adhoc

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// draftBox is the text that the person writes below the harness (qits-5436). The
// harness's own prompt stays empty meanwhile, so the platform's messages get in.
type draftBox struct {
	glyphs  []glyph
	at      int        // the cursor is before this one
	top     int        // the first row in sight
	w       *workspace // that has the images, when it is on this machine
	pasting bool       // the terminal is in the middle of a pasted text
	empty   bool       // and nothing of it came yet
	cr      bool       // the last piece of it ended with a CR
}

// glyph is a character as the person sees it, a line break, or an image.
type glyph struct {
	text   string
	image  *picked
	pasted bool // the person may not have written it
}

// picked is an image of the message. path is empty while it is on its way.
type picked struct {
	number int
	path   string
}

func (g glyph) newline() bool { return g.text == "\n" }
func (g glyph) space() bool   { return g.text == " " || g.text == "\t" }

// shown is the glyph on the screen.
func (g glyph) shown() string {
	switch {
	case g.image != nil:
		return fmt.Sprintf("[Image #%d]", g.image.number)
	case g.text == "\t":
		return "    "
	case g.newline():
		return ""
	}
	return g.text
}

func (g glyph) cells() int { return safetext.Cells(g.shown()) }

// clean leaves out what a terminal could take for a key or a command, and what
// the person would not see. The joiners and U+FE0E/F make emoji and some scripts.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\t', '\u200c', '\u200d', '\ufe0e', '\ufe0f':
			return r
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))
}

func (b *draftBox) insert(text string) { b.add(text, false) }

func (b *draftBox) add(text string, pasted bool) {
	var in []glyph
	for text = clean(text); text != ""; {
		one, _ := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
		if one == "" {
			break
		}
		text = text[len(one):]
		if g := (glyph{text: one, pasted: pasted}); g.cells() > 0 || g.newline() {
			in = append(in, g)
		} else if len(in) > 0 { // it belongs to the one before
			in[len(in)-1].text += one
		} else if b.at > 0 && b.glyphs[b.at-1].image == nil && !b.glyphs[b.at-1].newline() {
			b.glyphs[b.at-1].text += one
			b.glyphs[b.at-1].pasted = pasted || b.glyphs[b.at-1].pasted
		}
	}
	b.put(in...)
}

func (b *draftBox) put(in ...glyph) {
	b.glyphs = slices.Insert(b.glyphs, b.at, in...)
	b.at += len(in)
}

// cut takes out the glyphs between the cursor and to.
func (b *draftBox) cut(to int) {
	from := min(b.at, to)
	b.glyphs = slices.Delete(b.glyphs, from, max(b.at, to))
	b.at = from
}

func (b *draftBox) clear() { b.glyphs, b.at, b.top, b.w = nil, 0, 0, nil }

// picture puts in the mark of an image that is on its way.
func (b *draftBox) picture() *picked {
	n := 0
	for _, one := range b.images() {
		n = max(n, one.number)
	}
	one := &picked{number: n + 1}
	b.put(glyph{image: one})
	return one
}

// drop takes the image's mark out again.
func (b *draftBox) drop(one *picked) {
	if i := slices.IndexFunc(b.glyphs, func(g glyph) bool { return g.image == one }); i >= 0 {
		b.glyphs = slices.Delete(b.glyphs, i, i+1)
		if b.at > i {
			b.at--
		}
	}
}

func (b *draftBox) images() (all []*picked) {
	for _, g := range b.glyphs {
		if g.image != nil {
			all = append(all, g.image)
		}
	}
	return all
}

// text is what the person wrote, with the marks of the images.
func (b *draftBox) text() string {
	var out strings.Builder
	for _, g := range b.glyphs {
		if g.image != nil {
			out.WriteString(g.shown())
		} else {
			out.WriteString(g.text)
		}
	}
	return out.String()
}

// message is what to send: without the blanks around it.
func (b *draftBox) message() []glyph {
	blank := func(g glyph) bool { return g.newline() || g.space() }
	from, to := 0, len(b.glyphs)
	for from < to && blank(b.glyphs[from]) {
		from++
	}
	for to > from && blank(b.glyphs[to-1]) {
		to--
	}
	return b.glyphs[from:to]
}

// row is a line on the screen: the glyphs from from up to to.
type row struct{ from, to int }

// rows wraps the text between words. A row has room for the cursor behind it.
func (b *draftBox) rows(width int) (all []row) {
	from, used, space := 0, 0, -1 // space is behind the last one in the row
	for i, g := range b.glyphs {
		if g.newline() {
			all = append(all, row{from, i})
			from, used, space = i+1, 0, -1
			continue
		}
		n := g.cells()
		if used+n > width && i > from {
			cut := i
			if space > from && !g.space() {
				cut = space
			}
			all = append(all, row{from, cut})
			from, used, space = cut, 0, -1
			for _, before := range b.glyphs[cut:i] {
				used += before.cells()
			}
		}
		used += n
		if g.space() {
			space = i + 1
		}
	}
	return append(all, row{from, len(b.glyphs)})
}

// place is the row and the column of the cursor.
func (b *draftBox) place(all []row) (y, x int) {
	y = len(all) - 1
	for y > 0 && b.at < all[y].from {
		y--
	}
	for _, g := range b.glyphs[all[y].from:b.at] {
		x += g.cells()
	}
	return y, x
}

// climb moves the cursor by rows, and says whether there was one to go to.
func (b *draftBox) climb(by, width int) bool {
	all := b.rows(width)
	y, x := b.place(all)
	if y+by < 0 || y+by >= len(all) {
		return false
	}
	to := all[y+by]
	last := to.to
	if y+by+1 < len(all) && all[y+by+1].from == to.to && last > to.from { // behind the last one is the next row
		last--
	}
	b.at = to.from
	for used := 0; b.at < last; b.at++ {
		if used += b.glyphs[b.at].cells(); used > x {
			break
		}
	}
	return true
}

// word is where the word before the cursor begins, or the one behind it ends.
func (b *draftBox) word(by int) int {
	blank := func(i int) bool { return b.glyphs[i].space() || b.glyphs[i].newline() }
	at := b.at
	if by < 0 {
		for at > 0 && blank(at-1) {
			at--
		}
		for at > 0 && !blank(at-1) {
			at--
		}
		return at
	}
	for at < len(b.glyphs) && blank(at) {
		at++
	}
	for at < len(b.glyphs) && !blank(at) {
		at++
	}
	return at
}

// edge is where the written line of the cursor begins or ends.
func (b *draftBox) edge(by int) int {
	at := b.at
	for by < 0 && at > 0 && !b.glyphs[at-1].newline() {
		at--
	}
	for by > 0 && at < len(b.glyphs) && !b.glyphs[at].newline() {
		at++
	}
	return at
}

const (
	shift = 1 << iota
	alt
	control
)

// chordOf reads a key with its modifiers, in the old form, in that of the kitty
// protocol, and in that of xterm's modifyOtherKeys. A letter comes as itself.
func chordOf(raw []byte) (name string, held int) {
	text := string(raw)
	if len(raw) == 2 && raw[0] == 0x1b { // Alt and a key
		name, held = chordOf(raw[1:])
		if name == "" && raw[1] > ' ' && raw[1] < 0x7f {
			name = string(raw[1:])
		}
		return name, held | alt
	}
	if len(raw) == 1 {
		switch c := raw[0]; {
		case c == '\n':
			return "enter", control
		case c == 0x08:
			return "backspace", control
		case controlKeys[c] != "" && len(controlKeys[c]) > 1 && !strings.HasPrefix(controlKeys[c], "ctrl-"):
			return controlKeys[c], 0
		case c > 0 && c < 0x1b:
			return string(rune(c + 'a' - 1)), control
		}
		return "", 0
	}
	inner, ok := strings.CutPrefix(text, "\x1b[")
	if !ok || inner == "" {
		return keyOf(raw), 0
	}
	last, parts := inner[len(inner)-1], strings.Split(inner[:len(inner)-1], ";")
	number := func(i int) int {
		if i >= len(parts) {
			return 0
		}
		n, _ := strconv.Atoi(strings.Split(parts[i], ":")[0])
		return n
	}
	if len(parts) > 1 {
		if _, event, _ := strings.Cut(parts[1], ":"); event == "3" {
			return "", 0
		}
		held = max(number(1)-1, 0) & (shift | alt | control)
	}
	code := 0
	switch {
	case last == 'u':
		code = number(0)
	case last == '~' && number(0) == 27 && len(parts) == 3:
		code = number(2)
	case last == '~':
		return numberKeys[number(0)], held
	default:
		return letterKeys[last], held
	}
	switch code {
	case 13, 57414: // the second is that of the number pad
		return "enter", held
	case 8, 127:
		return "backspace", held
	case 27:
		return "escape", held
	}
	if held&^shift == 0 && code >= ' ' && code != 0x7f && !unicode.Is(unicode.Co, rune(code)) { // a text after all
		return string(rune(code)), 0
	}
	if code > ' ' && code < 0x7f {
		return strings.ToLower(string(rune(code))), held
	}
	return "", held
}

// boxKey is what a key means that is not only for the text.
type boxKey int

const (
	forBox boxKey = iota
	sends
	picks   // an image
	scrolls // the harness
)

// key takes a token of the person.
func (b *draftBox) key(raw []byte, width int) boxKey {
	if b.pasting {
		return b.paste(raw)
	}
	if string(raw) == string(pasteStart) {
		b.pasting, b.empty, b.cr = true, true, false
		return forBox
	}
	if wantsImage(raw) {
		return picks
	}
	if raw[0] >= ' ' && raw[0] != 0x7f {
		b.insert(string(raw))
		return forBox
	}
	name, held := chordOf(raw)
	switch {
	case name == "enter" && held != 0:
		b.insert("\n")
	case name == "enter":
		if b.at > 0 && b.glyphs[b.at-1].text == `\` { // as in Claude Code
			b.cut(b.at - 1)
			b.insert("\n")
			return forBox
		}
		return sends
	case name == "backspace" && held&(alt|control) != 0, name == "w" && held == control:
		b.cut(b.word(-1))
	case name == "backspace":
		b.cut(max(0, b.at-1))
	case name == "delete" && held&(alt|control) != 0, name == "d" && held == alt:
		b.cut(b.word(1))
	case name == "delete", name == "d" && held == control:
		b.cut(min(len(b.glyphs), b.at+1))
	case name == "left" && held&(alt|control) != 0, name == "b" && held == alt:
		b.at = b.word(-1)
	case name == "right" && held&(alt|control) != 0, name == "f" && held == alt:
		b.at = b.word(1)
	case name == "left", name == "b" && held == control:
		b.at = max(0, b.at-1)
	case name == "right", name == "f" && held == control:
		b.at = min(len(b.glyphs), b.at+1)
	case name == "up":
		if !b.climb(-1, width) {
			b.at = 0
		}
	case name == "down":
		if !b.climb(1, width) {
			b.at = len(b.glyphs)
		}
	case name == "home" && held&control != 0:
		b.at = 0
	case name == "end" && held&control != 0:
		b.at = len(b.glyphs)
	case name == "home", name == "a" && held == control:
		b.at = b.edge(-1)
	case name == "end", name == "e" && held == control:
		b.at = b.edge(1)
	case name == "u" && held == control:
		b.cut(b.edge(-1))
	case name == "k" && held == control:
		b.cut(b.edge(1))
	case name == "c" && held == control:
		b.clear()
	case name == "page-up", name == "page-down":
		return scrolls
	case held == 0 && utf8.RuneCountInString(name) == 1:
		b.insert(name)
	}
	return forBox
}

// paste takes a piece of a pasted text. An empty one is how a terminal pastes
// an image.
func (b *draftBox) paste(raw []byte) boxKey {
	text, ended := strings.CutSuffix(string(raw), string(pasteEnd))
	b.pasting = !ended
	if text == "" {
		if ended && b.empty {
			return picks
		}
		return forBox
	}
	b.empty = false
	if b.cr {
		text = strings.TrimPrefix(text, "\n")
	}
	b.cr = strings.HasSuffix(text, "\r")
	b.add(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), true)
	return forBox
}

const (
	boxMark  = " ❯ "
	boxField = "\x1b[48;5;235;38;5;255m"
	boxHint  = "Enter sends, Shift-Enter or Alt-Enter breaks the line "
)

// boxWidth is the room for the text: beside the mark, and with a cell for the
// cursor.
func boxWidth(width int) int { return max(1, width-safetext.Cells(boxMark)-1) }

// render makes the lines of the box, and places the cursor in them.
func (b *draftBox) render(width, height int, note string) (lines []string, x, y int) {
	all := b.rows(boxWidth(width))
	y, x = b.place(all)
	room := min(len(all), rows(height))
	b.top = max(min(b.top, y, len(all)-room), y-room+1, 0)

	bar := &strip{width: width}
	bar.put("\x1b[48;5;236;1;38;5;255m", " F6 message ")
	style, right := faint, boxHint
	if note != "" {
		style, right = red, note+" "
	} else if len(all) > room {
		right = fmt.Sprintf("line %d of %d · ", y+1, len(all)) + right
	}
	if safetext.Cells(right) > width-bar.used { // put cuts it
		bar.put("\x1b[22m"+style, right)
	} else {
		bar.fill("\x1b[22m", safetext.Cells(right))
		bar.put(style, right)
	}
	lines = append(lines, bar.end())

	for i := b.top; i < b.top+room; i++ {
		line := &strip{width: width}
		mark := strings.Repeat(" ", safetext.Cells(boxMark))
		if i == 0 {
			mark = boxMark
		}
		line.put(boxField, mark)
		var text strings.Builder
		for _, g := range b.glyphs[all[i].from:all[i].to] {
			if g.image == nil {
				text.WriteString(g.shown())
				continue
			}
			line.put(boxField, text.String())
			text.Reset()
			line.put("\x1b[48;5;235;38;5;111m", g.shown())
		}
		line.put(boxField, text.String())
		line.fill(boxField, 0)
		lines = append(lines, line.end())
	}
	return lines, safetext.Cells(boxMark) + x, 1 + y - b.top
}
