package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/width"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// gap is the space between two columns.
const gap = 2

// narrowest is what a column keeps when the terminal is small.
const narrowest = 10

// show writes the answer for people: its rows as a table or its fields one
// per line, then its text.
func (a *App) show(o index.Output, answer any) {
	empty := true
	if len(o.Columns) > 0 {
		data := at(answer, o.Rows)
		if rows, isList := data.([]any); isList && len(rows) > 0 {
			a.table(o.Columns, rows)
			empty = false
		} else if !isList && data != nil {
			a.fields(o.Columns, data)
			empty = false
		}
	}
	if text, _ := at(answer, o.Text).(string); o.Text != "" && text != "" {
		if !empty {
			fmt.Fprintln(a.Out)
		}
		_ = a.copyText(strings.NewReader(text)) // a string does not fail
		empty = false
	}
	if empty {
		fmt.Fprintln(a.Err, "Nothing to show.")
	}
}

func (a *App) table(columns []string, rows []any) {
	lines := [][]string{nil}
	for _, column := range columns {
		lines[0] = append(lines[0], heading(column))
	}
	for _, row := range rows {
		var line []string
		for _, column := range columns {
			line = append(line, cell(at(row, column)))
		}
		lines = append(lines, line)
	}
	widths := make([]int, len(columns))
	for _, line := range lines {
		for i, text := range line {
			widths[i] = max(widths[i], cells(text))
		}
	}
	if a.Width > 0 {
		fit(widths, lines[0], a.Width)
	}
	for _, line := range lines {
		var out strings.Builder
		for i, text := range line {
			text = cut(text, widths[i])
			out.WriteString(text + strings.Repeat(" ", widths[i]-cells(text)+gap))
		}
		fmt.Fprintln(a.Out, strings.TrimRight(out.String(), " "))
	}
}

// fields are never cut: a long line wraps and stays readable.
func (a *App) fields(columns []string, object any) {
	longest := 0
	for _, column := range columns {
		longest = max(longest, len(column))
	}
	for _, column := range columns {
		fmt.Fprintf(a.Out, "%-*s  %s\n", longest, column, cell(at(object, column)))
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

// at is the value at the path: owner.name. "" is v itself.
func at(v any, path string) any {
	if path == "" {
		return v
	}
	for _, name := range strings.Split(path, ".") {
		of, _ := v.(map[string]any)
		v = of[name]
	}
	return v
}

// heading: owner.startedAt is OWNER STARTED AT.
func heading(path string) string {
	var out strings.Builder
	before := ' '
	for _, r := range path {
		if r == '.' {
			r = ' '
		} else if unicode.IsUpper(r) && !unicode.IsUpper(before) && before != ' ' {
			out.WriteByte(' ')
		}
		out.WriteRune(unicode.ToUpper(r))
		before = r
	}
	return out.String()
}

// cell is a value on one line, "-" for nothing.
func cell(v any) string {
	text := ""
	switch v := v.(type) {
	case nil:
	case bool:
		text = "no"
		if v {
			text = "yes"
		}
	case string:
		text = line(v)
	case []any:
		text = list(v)
	case map[string]any:
		raw, _ := json.Marshal(v)
		text = line(string(raw))
	default:
		text = fmt.Sprint(v)
	}
	if text == "" {
		return "-"
	}
	return text
}

// list joins plain values; of objects or lists it is the length.
func list(values []any) string {
	var texts []string
	for _, v := range values {
		switch v.(type) {
		case map[string]any, []any:
			return fmt.Sprint(len(values))
		}
		texts = append(texts, cell(v))
	}
	return strings.Join(texts, ", ")
}

// line is a time in the local zone, else the text's first line, with "…"
// when more follow.
func line(text string) string {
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
	if !slices.ContainsFunc([]rune(text), control) {
		return text
	}
	var out strings.Builder
	for _, r := range text {
		out.WriteString(escaped(r))
	}
	return out.String()
}

func escaped(r rune) string {
	if control(r) {
		return fmt.Sprintf(`\u%04X`, r)
	}
	return string(r)
}

// cells is the room the text takes in a terminal.
func cells(text string) int {
	n := 0
	for _, r := range text {
		n += runeCells(r)
	}
	return n
}

func runeCells(r rune) int {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// cut shortens the text to n cells, the last one a "…".
func cut(text string, n int) string {
	if cells(text) <= n {
		return text
	}
	used, end := 0, 0
	for i, r := range text {
		if used += runeCells(r); used > n-1 {
			end = i
			break
		}
	}
	return strings.TrimRight(text[:end], " ") + "…"
}

// copyText writes a text as it is to a pipe. To a terminal it escapes the
// control characters, and ends the last line. What has arrived is written at
// once: a text may be a stream.
func (a *App) copyText(from io.Reader) error {
	if a.Width == 0 {
		_, err := io.Copy(a.Out, from)
		return err
	}
	in, out := bufio.NewReader(from), bufio.NewWriter(a.Out)
	defer out.Flush()
	last := '\n'
	for {
		r, _, err := in.ReadRune()
		if err != nil {
			if last != '\n' {
				out.WriteByte('\n')
			}
			if err == io.EOF {
				return nil
			}
			return err
		}
		if r == '\n' || r == '\t' {
			out.WriteRune(r)
		} else if r != '\r' || !nextIs(in, '\n') {
			out.WriteString(escaped(r))
		}
		last = r
		if in.Buffered() == 0 {
			out.Flush()
		}
	}
}

func nextIs(in *bufio.Reader, b byte) bool {
	next, _ := in.Peek(1)
	return len(next) == 1 && next[0] == b
}
