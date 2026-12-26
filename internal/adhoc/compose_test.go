package adhoc

import (
	"context"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// written types into a box as a terminal would send it.
func written(t *testing.T, b *draftBox, width int, keys ...string) (last boxKey) {
	t.Helper()
	var in reader
	for _, key := range keys {
		for _, one := range append(in.feed([]byte(key)), in.flush()...) {
			last = b.key(one.raw, width)
		}
	}
	return last
}

func TestWritingInTheBox(t *testing.T) {
	for name, c := range map[string]struct {
		keys []string
		want string // | is the cursor
	}{
		"text":                     {[]string{"héllo 你"}, "héllo 你|"},
		"Shift-Enter, kitty":       {[]string{"a", "\x1b[13;2u", "b"}, "a\nb|"},
		"Shift-Enter, xterm":       {[]string{"a", "\x1b[27;2;13~", "b"}, "a\nb|"},
		"Alt-Enter":                {[]string{"a", "\x1b\r", "b"}, "a\nb|"},
		"Ctrl-J":                   {[]string{"a", "\n", "b"}, "a\nb|"},
		"backslash and Enter":      {[]string{`a\`, "\r", "b"}, "a\nb|"},
		"Backspace":                {[]string{"ab", "\x7f"}, "a|"},
		"Backspace at the start":   {[]string{"\x7f", "a"}, "a|"},
		"a released key":           {[]string{"a", "\x1b[13;2:3u"}, "a|"},
		"Shift-Space":              {[]string{"a", "\x1b[32;2u", "\x1b[27;2;66~"}, "a B|"},
		"Ctrl-W":                   {[]string{"one two  ", "\x17"}, "one |"},
		"Ctrl-W, kitty":            {[]string{"one two", "\x1b[119;5u"}, "one |"},
		"Alt-Backspace":            {[]string{"one two", "\x1b\x7f"}, "one |"},
		"left and right":           {[]string{"abc", "\x1b[D", "\x1b[D", "\x1b[C", "x"}, "abx|c"},
		"words":                    {[]string{"one two three", "\x1b[1;5D", "\x1b[1;5D", "\x1b[1;5C"}, "one two| three"},
		"Alt-B and Alt-F":          {[]string{"one two", "\x1bb", "\x1bb", "\x1bf"}, "one| two"},
		"Home and End":             {[]string{"a\x1b\rbc", "\x1b[H", "x", "\x1b[F", "y"}, "a\nxbcy|"},
		"Ctrl-Home":                {[]string{"a\x1b\rbc", "\x1b[1;5H", "x"}, "x|a\nbc"},
		"Ctrl-A, Ctrl-K":           {[]string{"abc", "\x01", "\x0b"}, "|"},
		"Ctrl-U":                   {[]string{"abc", "\x1b[D", "\x15"}, "|c"},
		"Delete":                   {[]string{"abc", "\x01", "\x1b[3~"}, "|bc"},
		"Ctrl-C":                   {[]string{"abc", "\x03"}, "|"},
		"up and down":              {[]string{"abc\x1b\rde", "\x1b[A", "x", "\x1b[B", "y"}, "abxc\nde" + "y|"},
		"up in a wrapped line":     {[]string{"aaaaaaaa bbbbbbb", "\x1b[A", "x"}, "aaaaaaax|a bbbbbbb"},
		"up at the top":            {[]string{"abc", "\x1b[A", "x"}, "x|abc"},
		"a pasted text":            {[]string{"\x1b[200~a\r\nb\rc\td\x1b[201~"}, "a\nb\nc\td|"},
		"pasted in pieces":         {[]string{"\x1b[200~a\r", "\nb", "\x1b[201~", "c"}, "a\nbc|"},
		"no pasted keys":           {[]string{"\x1b[200~a\x1b[31mb\u009bc\x1b[201~"}, "a[31mbc|"},
		"a character of two parts": {[]string{"e", "\u0301", "x", "\x7f", "\x7f"}, "|"},
		"another key":              {[]string{"a", "\x1b", "\x0f", "\x1b[20~"}, "a|"},
	} {
		b := &draftBox{}
		written(t, b, 10, c.keys...)
		before := &draftBox{glyphs: b.glyphs[:b.at]}
		if got := before.text() + "|" + strings.TrimPrefix(b.text(), before.text()); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	for key, want := range map[string]boxKey{"\r": sends, "\x1b[13u": sends, "\x16": picks, "\x1bv": picks, "\x1b[200~\x1b[201~": picks, "\x1b[5~": scrolls, "a": forBox} {
		if got := written(t, &draftBox{}, 10, key); got != want {
			t.Errorf("%q: %d, want %d", key, got, want)
		}
	}
}

func TestTheBoxGrows(t *testing.T) {
	b := &draftBox{}
	lines := func(height int) ([]string, int, int) {
		out, x, y := b.render(40, height, "")
		for _, line := range out {
			if n := cells(styles.ReplaceAllString(line, "")); n != 40 {
				t.Errorf("a line of %d: %q", n, line)
			}
		}
		return out, x, y
	}
	if out, x, y := lines(30); len(out) != 2 || x != 3 || y != 1 {
		t.Error("empty:", len(out), x, y)
	}
	b.insert(strings.Repeat("word ", 7) + "words")
	if out, x, y := lines(30); len(out) != 3 || y != 2 || x != 8 || !strings.Contains(out[2], "words") {
		t.Error("wrapped between words:", len(out), x, y, out)
	}
	b.insert(strings.Repeat("x", 80))
	b.insert(strings.Repeat("\n", 20) + "last")
	out, x, y := lines(30)
	if len(out) != 11 || x != 7 || y != 10 || !strings.Contains(out[10], "last") {
		t.Error("full:", len(out), x, y)
	}
	b.at = 0
	if out, x, y = lines(30); x != 3 || y != 1 || !strings.Contains(out[1], "word") {
		t.Error("it does not scroll to the cursor:", x, y, out[1])
	}
	if got := plainText(func() []string { out, _, _ := b.render(80, 30, "not sent: x"); return out }()); !strings.Contains(got, "not sent: x") {
		t.Error(got)
	}
}

func TestTheMessageIsTyped(t *testing.T) {
	b := &draftBox{}
	b.insert("\n  a\tb\n" + strings.Repeat("é", mostTyped))
	b.picture().path = "/x/1.png"
	b.insert(` c\` + "\n\n")
	got := typing(b)
	var all strings.Builder
	for i, one := range got {
		if n := len([]rune(one.text)); n > mostTyped || (one.image != (one.text == "/x/1.png")) || one.enter != (i == len(got)-1) {
			t.Errorf("%d: %+v", i, one)
		}
		all.WriteString(one.text)
	}
	if want := "a    b\n" + strings.Repeat("é", mostTyped) + `/x/1.png c\ `; all.String() != want {
		t.Errorf("%q", all.String())
	}
	b.at = 0
	two := b.picture()
	if two.number != 2 || len(b.images()) != 2 {
		t.Error("the numbers of the images:", two.number)
	}
	b.drop(two)
	if len(b.images()) != 1 || b.at != 0 {
		t.Error("the mark stays")
	}
}

// asking is a harness whose daemon tells of its prompt.
func asking(states <-chan string) func(*bench, string, *websocket.Conn) {
	return func(b *bench, command string, s *websocket.Conn) {
		tell(s, "ready-"+command)
		go func() {
			for state := range states {
				_ = s.Write(context.Background(), websocket.MessageBinary, []byte(`{"type":"prompt",`+state+`}`))
			}
		}()
		for b.inside.read(s, "") {
		}
	}
}

func TestAMessageFromTheBox(t *testing.T) {
	before := imagePause
	imagePause = 300 * time.Millisecond
	t.Cleanup(func() { imagePause = before })
	states := make(chan string, 9)
	b := newBench(t, asking(states))
	clips(t, b.call.Platform.Env, "image/png", picture(t, png.Encode))
	b.inside.image = func(string, string, []byte) (int, string) { return 201, `{"path":"/x/a-1.png"}` }
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })
	typed := func() string { return strings.Join(b.inside.data(), "") }
	says := func(what string) {
		t.Helper()
		eventually(t, what, func() bool { return p.sees(what) })
		if typed() != "" {
			t.Fatalf("%q went to the agent", typed())
		}
	}

	p.types("\x1b[17~")
	eventually(t, "the box", func() bool { return p.sees("F6 message") })
	p.types("hello\r")
	says("not connected to the agent")
	states <- `"blocked":""`
	time.Sleep(50 * time.Millisecond)
	p.types("\r")
	says("the workspace is too old")
	states <- `"blocked":"","dialog":true`
	time.Sleep(50 * time.Millisecond)
	p.types("\r")
	says("the agent asks something above")
	states <- `"blocked":"DRAFT","dialog":false`
	time.Sleep(50 * time.Millisecond)
	p.types("\r")
	says("there is unsent text")
	states <- `"blocked":"","dialog":false`
	time.Sleep(50 * time.Millisecond)

	// The text comes as typed, the image as a paste, and then the Enter.
	p.types("\x1b[13;2uthis: \x16")
	eventually(t, "the image", func() bool { return p.sees("[Image #1]") })
	time.Sleep(200 * time.Millisecond)
	p.types("\r")
	const want = "hello\nthis: \x1b[200~/x/a-1.png\x1b[201~ \r"
	eventually(t, "the message", func() bool { return typed() == want })
	frames := b.inside.data()
	if !slices.Contains(frames, "hello\nthis: ") || frames[len(frames)-1] != "\r" {
		t.Errorf("%q", frames)
	}

	// A command stays, and closing the box keeps it. Then the keys go to the agent.
	p.types("/clear\r")
	eventually(t, "the refusal", func() bool { return p.sees("commands with / or !") })
	p.types("\x1b[17~")
	time.Sleep(50 * time.Millisecond)
	p.types("x")
	eventually(t, "the key", func() bool { return typed() == want+"x" })
	p.types("\x1b[14~")
	time.Sleep(50 * time.Millisecond)
	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
	}
	close(states)
}

// What cannot go comes back, before what was written since.
func TestAMessageComesBack(t *testing.T) {
	a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 8), width: 80}
	a.crew.at, a.boxOpen = placed{ID: "a"}, true
	a.term = idle{}
	b := a.box()
	b.insert("one")
	s := &sending{to: b, glyphs: b.glyphs, term: &remote{}, parts: typing(b)}
	b.clear()
	b.insert("two")
	a.sending = s
	a.stepped()
	if got := b.text(); got != "one\ntwo" || b.at != len(b.glyphs) || a.sending != nil || len(a.input) != 0 {
		t.Errorf("%q, cursor at %d", got, b.at)
	}
	b.clear()
	for text, want := range map[string]string{"/exit": "commands with /", "!ls": "commands with /", "exit": "end the agent", "x": "not ready"} {
		b.clear()
		b.insert(text)
		a.post(b)
		if !strings.Contains(a.boxNote, want) || b.text() != text {
			t.Errorf("%s: %q", text, a.boxNote)
		}
	}
	b.clear()
	b.picture()
	if a.post(b); !strings.Contains(a.boxNote, "the image is still") {
		t.Error(a.boxNote)
	}
	a.crew.at.ID = "b"
	if a.box() == b {
		t.Error("another agent has the same box")
	}
}

// A click in the box is not for the harness, and a drag into it ends at the
// harness's last line.
func TestTheMouseAtTheBox(t *testing.T) {
	a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 8), screen: newScreen(80, 20)}
	defer a.screen.Close()
	a.head.height, a.screen.foot = 1, []string{"bar", "text"}
	a.screen.modes[1002] = true
	press, drag := mouse{button: 0, column: 5, row: 22}, mouse{button: 32, column: 5, row: 22}
	a.mouse(t.Context(), press)
	a.mouse(t.Context(), drag)
	if len(a.input) != 0 {
		t.Errorf("%q", <-a.input)
	}
	press.row = 10
	a.mouse(t.Context(), press)
	a.mouse(t.Context(), drag)
	if first, second := string(<-a.input), string(<-a.input); first != "\x1b[<0;5;9M" || second != "\x1b[<32;5;20M" {
		t.Errorf("%q %q", first, second)
	}
}
