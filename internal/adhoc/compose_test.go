package adhoc

import (
	"context"
	"fmt"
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
		"nothing invisible":        {[]string{"\x1b[200~a\u200bb\u202ec\U000e0041\U000e0101\u3164\u034fd\x1b[201~", "👩\u200d💻"}, "abcd👩\u200d💻|"},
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

// What the person pasted goes on as a paste, as in the harness's own prompt.
func TestAPasteStaysOne(t *testing.T) {
	b := &draftBox{}
	written(t, b, 80, "see ", "\x1b[200~a\tb\r\n", strings.Repeat("x", mostTyped), "\x1b[201~", " ok")
	want := []bite{{text: "see "}, {text: "a\tb\n" + strings.Repeat("x", mostTyped), paste: true}, {text: " ok "}, {enter: true}}
	if got := typing(b); !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	b.clear()
	written(t, b, 80, "\x1b[200~all\x1b[201~")
	if got := typing(b); !slices.Equal(got, []bite{{text: "all", paste: true}, {text: " "}, {enter: true}}) {
		t.Errorf("%+v", got)
	}
}

// Once a part is in the prompt, no more goes there when a dialog opens, or when
// the connection is another one.
func TestAMessageStopsOnItsWay(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*agent, *remote)
		parts  int // that have gone
		note   string
		stays  bool
	}{
		"a dialog in the text":               {func(a *agent, _ *remote) { a.dialog = true }, 1, "a part of the message is in its prompt", true},
		"a dialog before the Enter":          {func(a *agent, _ *remote) { a.dialog = true }, 3, "press Enter there", false},
		"starting in the text":               {func(a *agent, _ *remote) { a.starting = true }, 1, "the agent is still starting: a part of the message is in its prompt", true},
		"starting before the Enter":          {func(a *agent, _ *remote) { a.starting = true }, 3, "the agent is still starting: your message is in its prompt, press Enter there", false},
		"starting before dialog in the text": {func(a *agent, _ *remote) { a.starting, a.dialog = true, true }, 1, "the agent is still starting", true},
		"another connection":                 {func(_ *agent, r *remote) { r.socket = &websocket.Conn{} }, 1, "connection was lost", true},
		"no connection":                      {func(_ *agent, r *remote) { r.socket = nil }, 3, "connection was lost", true},
		"nothing known":                      {func(a *agent, _ *remote) { a.dialogKnown = false }, 1, "connection was lost", true},
	} {
		line := &remote{socket: &websocket.Conn{}}
		a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 8), width: 80, term: line, blockKnown: true, dialogKnown: true,
			heldKnown: true, held: true} // blocked notifications do not hold the person's own message
		a.crew.at, a.boxOpen = placed{ID: "a"}, true
		b := a.box()
		b.insert(strings.Repeat("x", 3*mostTyped-1))
		text := b.text()
		a.post(b)
		for range c.parts {
			a.stepped()
		}
		if len(a.input) != c.parts {
			t.Fatalf("%s: %d parts went", name, len(a.input))
		}
		c.change(a, line)
		a.stepped()
		if len(a.input) != c.parts || a.sending != nil || !strings.Contains(a.boxNote, c.note) || (b.text() == text) != c.stays {
			t.Errorf("%s: %d parts, %q", name, len(a.input), a.boxNote)
		}
	}
}

// asking is a harness whose daemon tells of its prompt.
func asking(states <-chan string) func(*bench, string, *websocket.Conn) {
	return func(b *bench, command string, s *websocket.Conn) {
		tell(s, "ready-"+command)
		go func() {
			n := 0
			for state := range states {
				_ = s.Write(context.Background(), websocket.MessageBinary, []byte(`{"type":"prompt",`+state+`}`))
				n++
				tell(s, fmt.Sprintf("heard-%d ", n))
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
	came := make(chan struct{}, 9)
	usual := pictured
	pictured = func() { came <- struct{}{} }
	t.Cleanup(func() { pictured = usual })
	b := newBench(t, asking(states))
	clips(t, b.call.Platform.Env, "image/png", picture(t, png.Encode))
	b.inside.image = func(string, string, []byte) (int, string) { return 201, `{"path":"/x/a-1.png"}` }
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })
	typed := func() string { return strings.Join(b.inside.data(), "") }
	tells := func(n int, state string) {
		t.Helper()
		states <- state
		eventually(t, "the state", func() bool { return p.sees(fmt.Sprintf("heard-%d ", n)) })
	}
	says := func(what string) {
		t.Helper()
		eventually(t, what, func() bool { return p.sees(what) })
		if typed() != "" {
			t.Fatalf("%q went to the agent", typed())
		}
	}

	p.types("\x1b[17~")
	eventually(t, "the box", func() bool { return p.sees("Enter sends") })
	p.types("hello\r")
	says("not connected to the agent")
	tells(1, `"blocked":""`)
	p.types("\r")
	says("the workspace is too old")
	tells(2, `"blocked":"","dialog":false,"starting":true`)
	p.types("\r")
	says("the agent is still starting")
	if p.shows("the agent asks something above") {
		t.Fatal("starting was reported as an open dialog")
	}
	tells(3, `"blocked":"","dialog":true`)
	p.types("\r")
	says("the agent asks something above")
	tells(4, `"blocked":"","dialog":true,"starting":true`)
	p.types("\r")
	eventually(t, "starting precedes dialog", func() bool {
		return p.shows("the agent is still starting") && !p.shows("the agent asks something above")
	})
	if typed() != "" {
		t.Fatalf("%q went to the agent", typed())
	}
	tells(5, `"blocked":"DRAFT","dialog":false,"starting":false`)
	p.types("\r")
	says("there is unsent text")
	tells(6, `"blocked":"","dialog":false,"starting":false`)

	// The text comes as typed, the image as a paste, and then the Enter.
	p.types("\x1b[13;2uthis: \x16")
	eventually(t, "the image", func() bool { return p.sees("[Image #1]") })
	eventually(t, "the image itself", func() bool { return len(came) > 0 })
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
	p.types("\x1b[17~x")
	eventually(t, "the key", func() bool { return typed() == want+"x" })
	p.types("\x1b[14~q")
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

func TestRefusesWhileStarting(t *testing.T) {
	line := &remote{socket: &websocket.Conn{}}
	for name, c := range map[string]struct {
		dialogKnown, dialog, starting bool
		block                         string
		want                          string
	}{
		"starting only":          {true, false, true, "", "not sent: the agent is still starting, wait a moment or type in the prompt above"},
		"starting before dialog": {true, true, true, "", "not sent: the agent is still starting, wait a moment or type in the prompt above"},
		"real dialog":            {true, true, false, "", "not sent: the agent asks something above, answer that first"},
		"ready":                  {true, false, false, "", ""},
		"older daemon no dialog": {false, false, false, "", "not sent: the workspace is too old for messages from here, F12 updates it"},
	} {
		a := &agent{
			crew:        newCrew(t.Context(), nil),
			term:        line,
			blockKnown:  true,
			block:       c.block,
			dialogKnown: c.dialogKnown,
			dialog:      c.dialog,
			starting:    c.starting,
		}
		if got := a.refuses(); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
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

func TestTheMessageTile(t *testing.T) {
	const (
		normalTile = "\x1b[48;5;239;38;5;252m F6 message "
		activeTile = "\x1b[48;5;111;38;5;234m F6 message "
	)
	a := &agent{
		crew:   newCrew(t.Context(), nil),
		input:  make(chan []byte, 8),
		screen: newScreen(110, 20),
		head: head{
			name:   "adhoc-a",
			number: 1,
			loaded: true,
			heard:  true,
			lists:  lists{work: []entry{item("qits-42", "IMPLEMENTING", false, false)}},
		},
	}
	defer a.screen.Close()
	a.crew.at = placed{ID: "agent-a", Name: "adhoc-a"}

	findSpot := func(tile int) spot {
		t.Helper()
		for _, s := range a.head.spots {
			if s.menu && s.tile == tile {
				return s
			}
		}
		t.Fatalf("tile %d spot not found in %+v", tile, a.head.spots)
		return spot{}
	}

	// Closed initially: normal tile style, clickable spot on row 2.
	a.head.boxOpen = a.box() != nil
	lines := a.head.render(110, 30)
	if !strings.Contains(lines[1], normalTile) || strings.Contains(lines[1], activeTile) {
		t.Fatalf("expected normal F6 tile style when closed: %q", lines[1])
	}
	f6 := findSpot(messageTile)
	if f6.row != 2 {
		t.Fatalf("expected F6 spot on row 2, got %+v", f6)
	}

	// Clicking F6 message opens the box and applies the active blue highlight.
	a.mouse(t.Context(), mouse{button: 0, column: f6.from, row: f6.row})
	if !a.boxOpen || a.box() == nil || a.head.open != noTile {
		t.Fatalf("click did not open compose box: boxOpen=%v open=%d", a.boxOpen, a.head.open)
	}
	lines = a.head.render(110, 30)
	if !strings.Contains(lines[1], activeTile) {
		t.Fatalf("expected active F6 tile style when open: %q", lines[1])
	}

	// Write a draft for agent-a, switch to agent-b and write another, then switch back.
	a.box().insert("draft for a")
	a.crew.at = placed{ID: "agent-b", Name: "adhoc-b"}
	if got := a.box().text(); got != "" {
		t.Fatalf("expected fresh draft for agent-b, got %q", got)
	}
	a.box().insert("draft for b")
	a.crew.at = placed{ID: "agent-a", Name: "adhoc-a"}
	if got := a.box().text(); got != "draft for a" {
		t.Fatalf("expected preserved draft for agent-a, got %q", got)
	}

	// Opening F1 while the box is open keeps the box open, and Space inserts the item ID into the box.
	f1 := findSpot(workTile)
	a.mouse(t.Context(), mouse{button: 0, column: f1.from, row: f1.row})
	if a.head.open != workTile || !a.boxOpen {
		t.Fatalf("expected F1 open with compose box preserved: open=%d boxOpen=%v", a.head.open, a.boxOpen)
	}
	a.press(t.Context(), []token{{raw: []byte(" ")}})
	if a.head.open != noTile || !a.boxOpen || len(a.input) != 0 || a.box().text() != "draft for aqits-42 " {
		t.Fatalf("Space did not insert ID into box: open=%d boxOpen=%v input=%d text=%q", a.head.open, a.boxOpen, len(a.input), a.box().text())
	}

	// Clicking F6 closes the box while keeping drafts intact and restoring normal tile style.
	a.head.render(110, 30)
	f6 = findSpot(messageTile)
	a.mouse(t.Context(), mouse{button: 0, column: f6.from, row: f6.row})
	if a.boxOpen || a.box() != nil {
		t.Fatalf("second click did not close compose box")
	}
	lines = a.head.render(110, 30)
	if !strings.Contains(lines[1], normalTile) || strings.Contains(lines[1], activeTile) {
		t.Fatalf("expected normal F6 tile style after close: %q", lines[1])
	}

	// Toggling F6 (via click and via key) closes open dropdowns, submenus, and pending confirmations.
	for name, trigger := range map[string]func(){
		"click": func() {
			a.head.render(110, 30)
			spot := findSpot(messageTile)
			a.mouse(t.Context(), mouse{button: 0, column: spot.from, row: spot.row})
		},
		"key": func() {
			a.press(t.Context(), []token{{key: "f6"}})
		},
	} {
		a.head.open = systemTile
		a.head.sub1 = &subPane{items: []subItem{{id: "ok", label: "Update"}}}
		a.head.sub2 = &subPane{items: []subItem{{id: "yes", label: "Confirm"}}}
		a.head.subKind, a.head.sub2Kind = subUpdate, sub2Delete
		a.crew.asks = &question{update: false}
		a.crew.parting = "agent-a"
		a.boxNote = "old note"
		wasOpen := a.boxOpen
		trigger()
		if a.boxOpen == wasOpen || a.boxNote != "" {
			t.Errorf("%s: box state not toggled cleanly: boxOpen=%v note=%q", name, a.boxOpen, a.boxNote)
		}
		if a.head.open != noTile || a.head.sub1 != nil || a.head.sub2 != nil {
			t.Errorf("%s: dropdown/submenu stayed open: open=%d sub1=%v sub2=%v", name, a.head.open, a.head.sub1, a.head.sub2)
		}
		if a.crew.asks != nil || a.crew.parting != "" {
			t.Errorf("%s: pending confirmation not cancelled: asks=%v parting=%q", name, a.crew.asks, a.crew.parting)
		}
	}

	// Drafts for both agents are still intact after toggling.
	if !a.boxOpen {
		a.toggleBox()
	}
	if got := a.box().text(); got != "draft for aqits-42 " {
		t.Errorf("agent-a draft lost: %q", got)
	}
	a.crew.at = placed{ID: "agent-b", Name: "adhoc-b"}
	if got := a.box().text(); got != "draft for b" {
		t.Errorf("agent-b draft lost: %q", got)
	}

	// Without a crew, clicking a messageTile spot never falls through to head.toggle(messageTile).
	noCrew := &agent{screen: newScreen(110, 20), head: head{name: "adhoc-a", number: 1, loaded: true, heard: true}}
	defer noCrew.screen.Close()
	noCrew.head.render(110, 30)
	var spot spot
	for _, s := range noCrew.head.spots {
		if s.menu && s.tile == messageTile {
			spot = s
		}
	}
	noCrew.mouse(t.Context(), mouse{button: 0, column: spot.from, row: spot.row})
	if noCrew.head.open != noTile || noCrew.boxOpen {
		t.Errorf("click without crew should be a no-op: open=%d boxOpen=%v", noCrew.head.open, noCrew.boxOpen)
	}
}
