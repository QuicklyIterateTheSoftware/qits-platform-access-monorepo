package handwritten

import (
	"strings"
	"testing"
)

// A page or a log can hold what a terminal obeys: a title, a clipboard, a
// cleared screen.
func TestWriteText(t *testing.T) {
	text := "<p>\x1b]52;c;ZXZpbA==\x07\x1b[2Jü\u202e\r\n\tb"
	for width, want := range map[int]string{0: text, 80: "<p>ü\n\tb\n"} {
		var out strings.Builder
		if err := (&Call{Out: &out, Width: width}).WriteText(text); err != nil || out.String() != want {
			t.Errorf("%d: %q %v", width, out.String(), err)
		}
	}
	var out strings.Builder
	if _ = (&Call{Out: &out, Width: 80}).WriteText(""); out.Len() > 0 {
		t.Error("nothing is no line")
	}
}
