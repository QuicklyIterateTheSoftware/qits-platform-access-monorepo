package tui

import (
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Below this size there is no frame, but one sentence.
const (
	minWidth  = 80
	minHeight = 24
)

const (
	minOutput  = 8 // the rows of the output box, with its borders
	minUpper   = 5
	minBox     = 3
	nameColumn = 20 // where a row's value starts
	extra      = nameColumn + 24
	margin     = 5 // what the borders of a box take from a line
)

const (
	dim     = "\x1b[2m"
	inverse = "\x1b[7m"
	reset   = "\x1b[0m"
)

// view is all that the frame paints.
type view struct {
	header      string
	title       string // of the upper box
	typed       string // on the right of that title
	items       []item
	selected    int
	hint        string
	line        string // the command line
	message     string // below it, or ""
	outputTitle string
	output      []string
	above       int // how many rows of the output to go up
}

// item is one line of the list.
type item struct {
	mark, name, value, extra string
	dim                      bool
}

func fits(width, height int) bool { return width >= minWidth && height >= minHeight }

func tooSmall(width, height int) string {
	return fmt.Sprintf("qits tui needs at least %dx%d and this terminal is %dx%d.", minWidth, minHeight, width, height)
}

// ascii are the signs for a terminal that has no UTF-8.
var ascii = strings.NewReplacer("┌", "+", "┐", "+", "└", "+", "┘", "+", "─", "-", "│", "|", "▸", ">", "·", "-",
	"↑↓", "up/dn", "⏎", "enter", "␛", "esc", "⌃", "^", "…", "...", "•", "*")

// frame paints a view of one size.
type frame struct {
	width, height int
	ascii         bool
}

func (f frame) sign(text string) string {
	if f.ascii {
		return ascii.Replace(text)
	}
	return text
}

// render is the whole screen, one text a line. The output box has half the
// height.
func (f frame) render(v view) []string {
	if !fits(f.width, f.height) {
		return []string{cut(tooSmall(f.width, f.height), f.width)}
	}
	middle, output := f.middle(v), f.outputRows(v)
	upper := f.height - 1 - len(middle) - output

	lines := []string{cut(" "+f.sign(v.header), f.width)}
	lines = append(lines, f.upperBox(v, upper)...)
	lines = append(lines, middle...)
	return append(lines, f.outputBox(v, output)...)
}

// middle is the command line and the message.
func (f frame) middle(v view) []string {
	middle := wrap("$ "+v.line, f.width-1)
	message := 0
	if v.message != "" {
		message = 1
	}
	middle = middle[:min(len(middle), f.height-1-message-minUpper-minBox)]
	for i := range middle {
		middle[i] = " " + middle[i]
	}
	if v.message != "" {
		middle = append(middle, dim+cut("  "+f.sign(v.message), f.width)+reset)
	}
	return middle
}

// outputRows is the height of the output box.
func (f frame) outputRows(v view) int {
	return max(minBox, min(max(minOutput, f.height/2), f.height-1-len(f.middle(v))-minUpper))
}

// wrapped is the output in the rows of its box. A long line goes on in the next.
func (f frame) wrapped(output []string) (rows []string) {
	for _, line := range output {
		rows = append(rows, wrap(line, f.width-margin)...)
	}
	return rows
}

// upperBox is the list, with the keys in its last row.
func (f frame) upperBox(v view, rows int) []string {
	lines := []string{f.border("┌", v.title, v.typed, "┐")}
	body := rows - 3
	first := firstVisible(v.selected, len(v.items), body)
	for i := first; i < first+body; i++ {
		if i < len(v.items) {
			lines = append(lines, f.boxed(f.item(v.items[i], i == v.selected), itemStyle(v.items[i], i == v.selected)))
		} else {
			lines = append(lines, f.boxed("", ""))
		}
	}
	return append(lines, f.boxed(f.sign(v.hint), dim), f.border("└", "", "", "┘"))
}

// outputBox shows the last lines, or those above them.
func (f frame) outputBox(v view, rows int) []string {
	all := f.wrapped(v.output)
	body := rows - 2
	first := max(0, len(all)-body-v.above)
	shown := all[first:min(len(all), first+body)]
	title := v.outputTitle
	if below := len(all) - first - len(shown); below > 0 {
		title = fmt.Sprintf("%d below · PgDn · %s", below, title)
	}
	if first > 0 {
		title = fmt.Sprintf("%d above · PgUp · %s", first, title)
	}
	lines := []string{f.border("┌", "output", title, "┐")}
	for i := range body {
		text := ""
		if i < len(shown) {
			text = shown[i]
		}
		lines = append(lines, f.boxed(text, ""))
	}
	return append(lines, f.border("└", "", "", "┘"))
}

// firstVisible keeps the selected row in the middle where it can.
func firstVisible(selected, size, body int) int {
	return max(0, min(selected-body/2, size-body))
}

func (f frame) item(i item, selected bool) string {
	line := pad(i.mark, 1) + " "
	if i.name != "" {
		line += pad(i.name+" ", nameColumn)
	}
	if selected {
		line += f.sign("▸")
	} else {
		line += " "
	}
	line += " " + i.value
	if i.extra != "" {
		line = pad(line, extra) + " " + i.extra
	}
	return line
}

func itemStyle(i item, selected bool) string {
	style := ""
	if i.dim {
		style = dim
	}
	if selected {
		style += inverse
	}
	return style
}

// border is one line: ┌ title ──── right ┐
func (f frame) border(from, title, right, to string) string {
	line, end := " "+f.sign(from), f.sign(to)
	title, right = safetext.Line(title), safetext.Line(right)
	if title != "" {
		line += " " + f.sign(title) + " "
	}
	if right != "" {
		end = " " + f.sign(right) + " " + end
	}
	line = cut(line, max(0, f.width-safetext.Cells(end)))
	return cut(line+strings.Repeat(f.sign("─"), max(0, f.width-safetext.Cells(line)-safetext.Cells(end)))+end, f.width)
}

func (f frame) boxed(text, style string) string {
	text = pad(cut(text, f.width-margin), f.width-margin)
	if style != "" {
		text = style + text + reset
	}
	side := f.sign("│")
	return " " + side + " " + text + " " + side
}

// wrap breaks the text at the width: a command line is never cut.
func wrap(text string, width int) []string {
	var lines []string
	line, used := "", 0
	for _, r := range safetext.Line(text) {
		if n := safetext.RuneCells(r); used+n > width {
			lines, line, used = append(lines, line), "", 0
		}
		line += string(r)
		used += safetext.RuneCells(r)
	}
	return append(lines, line)
}

// cut is the text without what a terminal obeys, at most width cells of it. All
// that is drawn goes through here or through wrap.
func cut(text string, width int) string {
	text = safetext.Line(text)
	used := 0
	for i, r := range text {
		if used += safetext.RuneCells(r); used > width {
			return text[:i]
		}
	}
	return text
}

func pad(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-safetext.Cells(text)))
}
