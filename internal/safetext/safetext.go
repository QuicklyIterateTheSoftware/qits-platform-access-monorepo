// Package safetext measures and cleans what goes to a terminal.
package safetext

import (
	"regexp"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/width"
)

// Cells is the room the text takes in a terminal.
func Cells(text string) int {
	n := 0
	for _, r := range text {
		n += RuneCells(r)
	}
	return n
}

func RuneCells(r rune) int {
	if r < 0x300 {
		return 1
	}
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// Control characters could change a terminal, or the order of what it shows.
func Control(r rune) bool {
	return r < 0x20 || r >= 0x7F && r <= 0x9F || r == 0x061C || r == 0x200E || r == 0x200F ||
		r >= 0x2028 && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}

// sequence is a terminal's escape sequence: CSI, a string such as a window
// title, or a short one.
var sequence = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile("(?:\x1b\\[|\u009b)[ -?]*[@-~]?" +
		"|(?:\x1b[\\]PX^_]|[\u0090\u0098\u009d\u009e\u009f])[^\x07\u009c\x1b]*(?:\x07|\u009c|\x1b\\\\)?" +
		"|\x1b[ -/]*[0-~]?")
})

// Text keeps the lines and tabs of a text and nothing else that a terminal obeys.
func Text(text string) string {
	if strings.ContainsFunc(text, Control) {
		text = sequence().ReplaceAllString(text, "")
	}
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && Control(r) {
			return -1
		}
		return r
	}, text)
}

// Line is the text on one line, with nothing in it that a terminal obeys.
func Line(text string) string {
	if strings.ContainsFunc(text, Control) {
		text = sequence().ReplaceAllString(text, "")
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029:
			return ' '
		case Control(r):
			return -1
		}
		return r
	}, text)
}
