package safetext

import "testing"

func TestLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                       "plain",
		"a\x1b[31mb\x1b[0m":           "ab",
		"a\x1b]0;title\x07b":          "ab",
		"a\x1b]8;;http://x\x1b\\b":    "ab",
		"a\u009b2Jb\x1b(Bc\x1b7d":     "abcd",
		"tab\there\r\nnext":           "tab here  next",
		"left\u202eright\x00\x7f":     "leftright",
		"an open one \x1b]0;for ever": "an open one ",
	} {
		if got := Line(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}

func TestCells(t *testing.T) {
	for in, want := range map[string]int{"": 0, "abc": 3, "é…": 2, "e\u0301": 1, "日本": 4, "a\u200bb": 2} {
		if got := Cells(in); got != want {
			t.Errorf("%q takes %d, not %d", in, got, want)
		}
	}
}
