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
