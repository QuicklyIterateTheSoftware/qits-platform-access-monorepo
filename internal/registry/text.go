package registry

import (
	"strings"
	"unicode"
)

// These read text as Java does, so that both programs write the same bytes.

// blank is Java's white space: without the spaces that do not break.
func blank(r rune) bool {
	switch {
	case r >= '\t' && r <= '\r', r >= 0x1c && r <= 0x1f:
		return true
	case r == 0xa0, r == 0x2007, r == 0x202f, r == 0x85:
		return false
	}
	return unicode.In(r, unicode.Z)
}

func strip(text string) string { return strings.TrimFunc(text, blank) }

func isBlank(text string) bool { return strip(text) == "" }

// lines are the lines without their ends, whichever of \n, \r\n and \r these
// are.
func lines(text string) []string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func joined(lines []string) string { return strings.Join(lines, "\n") + "\n" }
