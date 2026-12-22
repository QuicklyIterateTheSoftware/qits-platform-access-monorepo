// Package choices finds the values that an argument can have: from the table
// of the command that its `completes` names. The TUI and TAB in a shell use it.
package choices

import (
	"regexp"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Choice is one value to pick. The label is what a person reads and searches:
// the row of the table. About is the row without the value.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"-"`
	About string `json:"about,omitempty"`
}

// heading is one of a table: two spaces stand between two of them.
var heading = regexp.MustCompile(`\S+( \S+)*`)

// changed: a table writes a control character as \u001B, and only the first
// line of a text. Such a cell is not the value.
var changed = regexp.MustCompile(`\\u[0-9A-F]{4}|…$|\x{FFFD}`)

// FromTable reads the table a command prints: a value is in the column with
// that heading, else in the first, and its label is the whole row. A text
// without rows, such as "No projects.", has no choices.
func FromTable(table, column string) []Choice {
	lines := strings.Split(strings.TrimRight(table, "\n"), "\n")
	for column != "" && len(lines) > 1 && !slices.Contains(heading.FindAllString(lines[0], -1), column) {
		lines = lines[1:] // a text above the table
	}
	from, to := -1, -1
	for _, at := range heading.FindAllStringIndex(lines[0], -1) {
		if from >= 0 {
			to = safetext.Cells(lines[0][:at[0]])
			break
		}
		if column == "" || lines[0][at[0]:at[1]] == column {
			from = safetext.Cells(lines[0][:at[0]])
		}
	}
	if from < 0 {
		return nil
	}
	var choices []Choice
	seen := map[string]bool{}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			break // what follows is no row
		}
		start, end := cell(line, from), len(line)
		if to >= 0 {
			end = cell(line, to)
		}
		value := strings.TrimSpace(line[start:end])
		if value == "" || value == "-" || seen[value] || changed.MatchString(value) || value != safetext.Line(value) {
			continue
		}
		seen[value] = true
		var about []string
		for _, text := range heading.FindAllString(line[:start]+"  "+line[end:], -1) {
			if text != "-" {
				about = append(about, text)
			}
		}
		choices = append(choices, Choice{value, safetext.Line(line), safetext.Line(strings.Join(about, "  "))})
	}
	return choices
}

// cell is where the text at the terminal's nth cell begins in the line.
func cell(line string, n int) int {
	for i, r := range line {
		if n <= 0 {
			return i
		}
		n -= safetext.RuneCells(r)
	}
	return len(line)
}

// Matching are the choices whose label has the text in it.
func Matching(all []Choice, typed string) []Choice {
	var kept []Choice
	for _, c := range all {
		if strings.Contains(strings.ToLower(c.Label), strings.ToLower(typed)) {
			kept = append(kept, c)
		}
	}
	return kept
}
