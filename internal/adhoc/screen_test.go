package adhoc

import "testing"

func TestRepeatsTheLastCharacter(t *testing.T) {
	for in, want := range map[string]string{
		"─\x1b[4b": "─────", "n\r\n─\x1b[4b": "─────", "a\x1b[4b": "aaaaa", "n\x1b[2;1H\x1b[31m─\x1b[4b│": "─────│", "né\x1b[3b": "néééé",
		"─\x1b[b": "──", "宽\x1b[2b": "宽宽宽", "─\x1b[32m\x1b[2bx": "───x", "\x1b[3bx": "x",
	} {
		s := newScreen(20, 3)
		_, _ = s.WriteString(in)
		y := s.CursorPosition().Y
		got := ""
		for x := range s.CursorPosition().X {
			if cell := s.CellAt(x, y); cell.Width > 0 {
				got += cell.Content
			}
		}
		if got != want {
			t.Errorf("%q gives %q, not %q", in, got, want)
		}
	}

	// A sequence may come in pieces.
	s := newScreen(20, 3)
	for _, piece := range []string{"─", "\x1b", "[", "1", "2b", "|\x1b[1m!"} {
		_, _ = s.WriteString(piece)
	}
	if at := s.CursorPosition(); at.X != 15 || s.CellAt(12, 0).Content != "─" || s.CellAt(13, 0).Content != "|" {
		t.Error(at)
	}
}

// Characters that join must not make a cell that grows with each repeat.
func TestRepeatsStaySmall(t *testing.T) {
	for _, in := range []string{"\u1100", "👩\u200d", "e\u0301", "🇩", "\u200d", "a\u0300\u0301\u0302\u0303\u0304\u0305\u0306\u0307\u0308\u0309\u030a\u030b\u030c\u030d\u030e\u030f\u0310"} {
		s := newScreen(20, 3)
		_, _ = s.WriteString(in)
		for range 20 {
			_, _ = s.WriteString("\x1b[999999999b")
		}
		for y := range s.Height() {
			for x := range s.Width() {
				if cell := s.CellAt(x, y); cell != nil && len(cell.Content) > 2*longestRepeated {
					t.Fatalf("%q makes a cell of %d bytes", in, len(cell.Content))
				}
			}
		}
	}
}
