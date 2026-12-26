package answer

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// gap is the space between two columns.
const gap = 2

// narrowest is what a column keeps when the terminal is small.
const narrowest = 10

// Table writes the rows below their headings. width is the terminal's; 0 cuts
// nothing. Cells are clean text on one line: see Line and Value.Cell. It
// returns the headings of the columns that found no room.
func Table(out io.Writer, width int, headings []string, rows [][]string) (hidden []string) {
	all := append([][]string{headings}, rows...)
	columns := make([]column, len(headings))
	for i, heading := range headings {
		c := column{heading: safetext.Cells(heading), time: true, whole: true}
		for _, row := range rows {
			c.cells = max(c.cells, safetext.Cells(row[i]))
			c.time = c.time && (row[i] == "-" || instant.MatchString(row[i]))
			c.whole = c.whole && (row[i] == "-" || count.MatchString(row[i]))
		}
		c.time = c.time && c.cells > 1
		c.whole = i == 0 || c.whole && c.cells > 1
		columns[i] = c
	}
	widths := fit(columns, width)
	for _, line := range all {
		var text strings.Builder
		for i, cell := range line[:len(widths)] {
			if columns[i].time {
				cell = shorter(cell, widths[i])
			}
			cell = Cut(cell, widths[i])
			text.WriteString(cell + strings.Repeat(" ", widths[i]-safetext.Cells(cell)+gap))
		}
		fmt.Fprintln(out, strings.TrimRight(text.String(), " "))
	}
	return headings[len(widths):]
}

// count is a test count as the package testcount writes it. It is never cut:
// the failures stand at its end.
var count = regexp.MustCompile(`^\d+( / ~\d+| tests?)(, \d+ failed)?$`)

// instant is a time as Line writes it. It is cut to the minute, then to
// the day.
var instant = regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d(:\d\d.*)?$`)

const (
	second = len("2006-01-02 15:04:05")
	minute = len("2006-01-02 15:04")
	day    = len("2006-01-02")
)

// shorter is a time without its zone, its seconds or its hours, as there is room.
func shorter(cell string, room int) string {
	if len(cell) <= room {
		return cell
	}
	for _, end := range []int{second, minute, day} {
		if end <= room && end < len(cell) {
			return cell[:end]
		}
	}
	return cell
}

// column is how much room one takes.
type column struct {
	heading, cells int
	time           bool
	whole          bool // is never cut
}

func (c column) full() int { return max(c.heading, c.cells) }

// Hidden tells a person about the columns that found no room.
func Hidden(errs io.Writer, headings []string) {
	if len(headings) > 0 {
		fmt.Fprintf(errs, "Not shown, for the terminal is too narrow: %s.\n", strings.Join(headings, ", "))
	}
}

// fit is the width of each column. The first one stays whole, because it is
// what the next command asks for, and so does a test count. What does not fit is taken from the long
// texts first, then from the times, then from the headings. When that is not
// enough, the last columns are left out.
func fit(columns []column, terminal int) []int {
	widths, total := make([]int, len(columns)), -gap
	for i, c := range columns {
		widths[i] = c.full()
		total += gap + widths[i]
	}
	if terminal <= 0 {
		return widths
	}
	steps := []func(column) int{
		func(c column) int { return max(narrowest, c.heading) },
		func(c column) int { return max(minute, c.heading) },
		func(c column) int { return max(day, c.heading) },
		func(c column) int { return max(narrowest, min(c.cells, minute)) },
		func(c column) int { return narrowest },
	}
	for step, least := range steps {
		times := step == 1 || step == 2
		for total > terminal {
			widest := 0
			for i := 1; i < len(widths); i++ {
				if c := columns[i]; !c.whole && (step > 2 || c.time == times) && widths[i] > least(c) && (widest == 0 || widths[i] > widths[widest]) {
					widest = i
				}
			}
			if widest == 0 {
				break
			}
			next := widths[widest] - 1
			if c := columns[widest]; c.time { // never in the middle of a time
				next = least(c)
			}
			total -= widths[widest] - next
			widths[widest] = next
		}
	}
	if total > terminal && len(columns) > 1 {
		return fit(columns[:len(columns)-1], terminal)
	}
	for ; total < terminal; total++ { // a shorter time left room for the texts
		least := 0
		for i, c := range columns {
			if !c.time && widths[i] < c.full() && (least == 0 || widths[i] < widths[least]) {
				least = i
			}
		}
		if least == 0 {
			break
		}
		widths[least]++
	}
	return widths
}

// Line is a time in the local zone, else the text's first line, with "…"
// when more follow.
func Line(text string) string {
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t.Local().Format("2006-01-02 15:04:05 MST")
	}
	first, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	first = visible(strings.TrimSpace(strings.ReplaceAll(first, "\t", " ")))
	if rest != "" {
		first += " …"
	}
	return first
}

// visible escapes control characters, as the JSON output does.
func visible(text string) string {
	if !slices.ContainsFunc([]rune(text), safetext.Control) {
		return text
	}
	var out strings.Builder
	for _, r := range text {
		out.WriteString(Escaped(r))
	}
	return out.String()
}

// Escaped is a control character as JSON writes it, else the character.
func Escaped(r rune) string {
	if safetext.Control(r) {
		return fmt.Sprintf(`\u%04X`, r)
	}
	return string(r)
}

// Cut shortens the text to n cells, the last one a "…".
func Cut(text string, n int) string {
	if safetext.Cells(text) <= n {
		return text
	}
	used, end := 0, 0
	for i, r := range text {
		if used += safetext.RuneCells(r); used > n-1 {
			end = i
			break
		}
	}
	return strings.TrimRight(text[:end], " ") + "…"
}
