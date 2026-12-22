package answer

import (
	"fmt"
	"io"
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
// nothing. Cells are clean text on one line: see Line and Value.Cell.
func Table(out io.Writer, width int, headings []string, rows [][]string) {
	all := append([][]string{headings}, rows...)
	widths := make([]int, len(headings))
	for _, line := range all {
		for i, text := range line {
			widths[i] = max(widths[i], safetext.Cells(text))
		}
	}
	if width > 0 {
		fit(widths, headings, width)
	}
	for _, line := range all {
		var text strings.Builder
		for i, cell := range line {
			cell = Cut(cell, widths[i])
			text.WriteString(cell + strings.Repeat(" ", widths[i]-safetext.Cells(cell)+gap))
		}
		fmt.Fprintln(out, strings.TrimRight(text.String(), " "))
	}
}

// fit takes from the widest column until the line fits. The first column
// stays whole, because it is what the next command asks for.
func fit(widths []int, headings []string, terminal int) {
	total := gap * (len(widths) - 1)
	for _, w := range widths {
		total += w
	}
	for ; total > terminal; total-- {
		widest := 0
		for i := 1; i < len(widths); i++ {
			if widths[i] > max(narrowest, len(headings[i])) && (widest == 0 || widths[i] > widths[widest]) {
				widest = i
			}
		}
		if widest == 0 {
			return
		}
		widths[widest]--
	}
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
