package adhoc

import (
	"encoding/base64"
	"strings"
	"testing"
)

// The harness writes in all ways of cutting; what gets to the person's
// terminal is the same.
func TestTheHarnessCannotReadTheClipboard(t *testing.T) {
	copied := base64.StdEncoding.EncodeToString([]byte("copied"))
	copies := "\x1b]52;c;" + copied + "\x1b\\"
	for name, c := range map[string]struct{ said, want string }{
		"a question":           {"\x1b]52;c;?\x07", ""},
		"with ST":              {"\x1b]52;c;?\x1b\\", ""},
		"no selection":         {"\x1b]52;;?\x1b\\", ""},
		"8 bits":               {"\x9d52;c;?\x9c", ""},
		"8 bits as UTF-8":      {"\u009d52;c;?\u009c", ""},
		"more behind":          {"\x1b]52;c;?;x\x07", ""},
		"a space":              {"\x1b]52;c; ?\x07", ""},
		"a leading zero":       {"\x1b]052;c;?\x07", ""},
		"no base64":            {"\x1b]52;c;a?b\x07", ""},
		"in a title":           {"\x1b]0;x\x9c\x9d52;c;?\x07", ""},
		"in a title, as UTF-8": {"\x1b]0;x\u009c\u009d52;c;?\x07", ""},
		"in a link":            {"\x1b]8;;http://x/\u009c\u009d52;c;?\u009c\x07link\x1b]8;;\x07", ""},
		"in a capability":      {"\x1bP+q\u009c\u009d52;c;?\x1b\\", ""},
		"a copy":               {"\x1b]52;c;" + copied + "\x07", copies},
		"an 8-bit copy":        {"\x9d52;c;" + copied + "\x9c", copies},
		"a copy too large":     {"\x1b]52;c;" + strings.Repeat("QUFB", mostCopied/4+1) + "\x07", ""},
		"far too large":        {"\x1b]52;c;" + strings.Repeat("QUFB", 5<<18) + "\x07", ""},
	} {
		steps := []int{1, 2, 3, 1 << 30}
		if len(c.said) > 1000 {
			steps = []int{32 << 10}
		}
		for _, step := range steps {
			s := newScreen(40, 5)
			for rest := c.said; rest != ""; {
				n := min(step, len(rest))
				_, _ = s.Write([]byte(rest[:n]))
				rest = rest[n:]
			}
			var out strings.Builder
			s.flush(&out)
			got := out.String()
			s.paint(&out, nil, false)
			s.Close()
			if c.want != "" && got != c.want {
				t.Errorf("%s in %d: %.80q", name, step, got)
			}
			if all := out.String(); c.want == "" && (strings.Contains(all, "]52") || strings.ContainsAny(all, "\u009c\u009d") || strings.Contains(all, "\x9d52")) {
				t.Errorf("%s in %d: %.200q", name, step, all)
			}
		}
	}
	s := newScreen(40, 5)
	defer s.Close()
	s.replay = true
	_, _ = s.Write([]byte(copies))
	if s.through.Len() > 0 {
		t.Error("an old copy is copied again")
	}
}

// What the terminal would answer is dropped, however it is cut and however
// slowly it comes; what stands around it gets through.
func TestTheClipboardStaysHere(t *testing.T) {
	held := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a password ", 9)))
	for name, answer := range map[string]string{
		"BEL":             "\x1b]52;c;" + held + "\x07",
		"ST":              "\x1b]52;c;" + held + "\x1b\\",
		"8 bits":          "\x9d52;c;" + held + "\x9c",
		"8 bits as UTF-8": "\u009d52;c;" + held + "\u009c",
		"empty":           "\x1b]52;c;\x07",
	} {
		all := []byte("hé" + answer + "\x1b[A❝52;ü")
		const want = "hé\x1b[A❝52;ü"
		var got strings.Builder
		take := func(tokens []token) {
			for _, one := range tokens {
				got.Write(one.raw)
			}
		}
		for step := 1; step < 12; step++ {
			var r reader
			got.Reset()
			for rest := all; len(rest) > 0; {
				n := min(step, len(rest))
				take(r.feed(rest[:n]))
				rest = rest[n:]
			}
			if got.String() != want {
				t.Errorf("%s in %d: %q", name, step, got.String())
			}
		}
		for pause := range all { // so long that a lone ESC is the key
			var r reader
			got.Reset()
			take(r.feed(all[:pause]))
			take(r.flush())
			take(r.feed(all[pause:]))
			if text := got.String(); text != want && text != "hé\x1b"+strings.TrimPrefix(want, "hé") {
				t.Errorf("%s with a pause at %d: %q", name, pause, text)
			}
		}
	}
	// An answer that never ends does not take the keyboard away.
	var r reader
	r.feed([]byte("\x1b]52;c;QUFB"))
	if tokens := r.feed([]byte("\rls")); len(tokens) != 2 || tokens[0].key != "enter" {
		t.Error(tokens)
	}
	// A large one is no more than its parts.
	r = reader{}
	r.feed([]byte("\x1b]52;c;"))
	for range 100 {
		if tokens := r.feed([]byte(strings.Repeat("QUFB", 1<<10))); len(tokens) > 0 || len(r.held) > 0 {
			t.Fatal("it got through, or is kept")
		}
	}
}
