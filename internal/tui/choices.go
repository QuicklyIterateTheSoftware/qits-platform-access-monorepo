package tui

import (
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// choice is one value to pick. The label is what a person reads and searches.
type choice struct{ value, label string }

// heading is one of a table: two spaces stand between two of them.
var heading = regexp.MustCompile(`\S+( \S+)*`)

// fromTable reads the table a command prints: a value is in the column with
// that heading, else in the first, and its label is the whole row. A text
// without rows, such as "No projects.", has no choices.
func fromTable(table, column string) []choice {
	lines := strings.Split(strings.TrimRight(table, "\n"), "\n")
	from, to := -1, -1
	for _, at := range heading.FindAllStringIndex(lines[0], -1) {
		if from >= 0 {
			to = at[0]
			break
		}
		if column == "" || lines[0][at[0]:at[1]] == column {
			from = at[0]
		}
	}
	if from < 0 {
		return nil
	}
	var choices []choice
	seen := map[string]bool{}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			break // what follows is no row
		}
		cells := []rune(line)
		end := len(cells)
		if to >= 0 {
			end = min(end, to)
		}
		value := strings.TrimSpace(string(cells[min(from, end):end]))
		if value == "" || value == "-" || seen[value] {
			continue
		}
		seen[value] = true
		choices = append(choices, choice{safetext.Line(value), safetext.Line(line)})
	}
	return choices
}

// matching are the choices whose label has the text in it.
func matching(all []choice, typed string) []choice {
	var kept []choice
	for _, c := range all {
		if strings.Contains(strings.ToLower(c.label), strings.ToLower(typed)) {
			kept = append(kept, c)
		}
	}
	return kept
}
