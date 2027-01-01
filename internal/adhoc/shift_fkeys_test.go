package adhoc

import (
	"context"
	"strings"
	"testing"
)

func TestShiftFKeysParsing(t *testing.T) {
	cases := map[string]string{
		// xterm / VT CSI Shift+F1..F12
		"\x1b[1;2P":  "shift-f1",
		"\x1b[1;2Q":  "shift-f2",
		"\x1b[1;2R":  "shift-f3",
		"\x1b[1;2S":  "shift-f4",
		"\x1b[15;2~": "shift-f5",
		"\x1b[17;2~": "shift-f6",
		"\x1b[18;2~": "shift-f7",
		"\x1b[19;2~": "shift-f8",
		"\x1b[20;2~": "shift-f9",
		"\x1b[21;2~": "shift-f10",
		"\x1b[23;2~": "shift-f11",
		"\x1b[24;2~": "shift-f12",

		// VT220 / Kitty CSI-tilde Shift+F1..F4
		"\x1b[11;2~": "shift-f1",
		"\x1b[12;2~": "shift-f2",
		"\x1b[13;2~": "shift-f3",
		"\x1b[14;2~": "shift-f4",

		// Legacy SS3 Shift+F1..F4
		"\x1bO2P": "shift-f1",
		"\x1bO2Q": "shift-f2",
		"\x1bO2R": "shift-f3",
		"\x1bO2S": "shift-f4",

		// Kitty press (:1), repeat (:2), and lock bits (CapsLock=64 -> 66, NumLock=128 -> 130, both -> 194)
		"\x1b[1;2:1P":    "shift-f1",
		"\x1b[1;2:2P":    "shift-f1",
		"\x1b[1;2:1R":    "shift-f3",
		"\x1b[1;2:2R":    "shift-f3",
		"\x1b[1;66P":     "shift-f1",
		"\x1b[1;130R":    "shift-f3",
		"\x1b[1;194S":    "shift-f4",
		"\x1b[17;2:1~":   "shift-f6",
		"\x1b[17;2:2~":   "shift-f6",
		"\x1b[18;66~":    "shift-f7",
		"\x1b[18;130:2~": "shift-f7",
		"\x1b[24;194:1~": "shift-f12",

		// Kitty releases keep returning "released"
		"\x1b[1;2:3P":   "released",
		"\x1b[1;2:3Q":   "released",
		"\x1b[1;2:3R":   "released",
		"\x1b[1;2:3S":   "released",
		"\x1b[13;2:3~":  "released",
		"\x1b[17;2:3~":  "released",
		"\x1b[18;66:3~": "released",
		"\x1b[24;2:3~":  "released",
		"\x1b[1;1:3P":   "released",
		"\x1b[13;2:3u":  "released",
		"\x1b[1;2:3A":   "released",

		// Plain F7..F12 remain plain F-keys (never remapped from rxvt)
		"\x1b[18~": "f7",
		"\x1b[19~": "f8",
		"\x1b[20~": "f9",
		"\x1b[21~": "f10",
		"\x1b[23~": "f11",
		"\x1b[24~": "f12",

		// CPR non-collisions for CSI 'R'
		"\x1b[1;1R":   "",
		"\x1b[3;7R":   "",
		"\x1b[2;2R":   "",
		"\x1b[1;5R":   "",
		"\x1b[1;3R":   "",
		"\x1b[1;2;3R": "",
		"\x1b[R":      "",

		// Non-F-key shifted sequences and non-Shift modifiers remain unrecognized
		"\x1b[13;2u": "",
		"\x1b[1;2A":  "",
		"\x1b[3;2~":  "",
		"\x1bO2A":    "",
		"\x1bO3P":    "",
		"\x1bO5P":    "",
		"\x1bO6P":    "",
		"\x1b[1;3P":  "",
		"\x1b[1;4P":  "",
		"\x1b[1;6P":  "",
		"\x1b[1;9P":  "",
		"\x1b[1;10P": "",
		"\x1b[17;3~": "",
		"\x1b[17;6~": "",
		"\x1b[17;9~": "",
		"\x1b[25~":   "",
		"\x1b[34~":   "",
	}
	for raw, want := range cases {
		if got := keyOf([]byte(raw)); got != want {
			t.Errorf("keyOf(%q) = %q, want %q", raw, got, want)
		}
		// Feed byte-by-byte through reader to verify framing (including 4-byte SS3).
		r := &reader{}
		var tokens []token
		for i := range len(raw) {
			tokens = append(tokens, r.feed([]byte{raw[i]})...)
		}
		tokens = append(tokens, r.flush()...)
		if len(tokens) != 1 || string(tokens[0].raw) != raw || tokens[0].key != want {
			t.Errorf("byte-by-byte feed(%q) = %+v, want single token with key %q", raw, tokens, want)
		}
	}

	// Verify isShiftFKeyRelease discriminates Shift+F1..F12 releases from all other releases/sequences.
	for raw, want := range map[string]bool{
		"\x1b[1;2:3P":    true,
		"\x1b[1;2:3Q":    true,
		"\x1b[1;2:3R":    true,
		"\x1b[1;2:3S":    true,
		"\x1b[1;66:3R":   true,
		"\x1b[1;130:3P":  true,
		"\x1b[11;2:3~":   true,
		"\x1b[13;2:3~":   true,
		"\x1b[15;2:3~":   true,
		"\x1b[17;2:3~":   true,
		"\x1b[18;2:3~":   true,
		"\x1b[24;2:3~":   true,
		"\x1b[24;194:3~": true,
		"\x1b[1;2P":      false,
		"\x1b[1;2:1P":    false,
		"\x1b[1;2:2P":    false,
		"\x1b[1;1:3P":    false,
		"\x1b[1;5:3P":    false,
		"\x1b[1;3:3P":    false,
		"\x1b[1;6:3P":    false,
		"\x1b[24;1:3~":   false,
		"\x1b[24;5:3~":   false,
		"\x1b[13;2:3u":   false,
		"\x1b[1;2:3A":    false,
		"\x1b[1;1R":      false,
		"\x1b[2;2R":      false,
		"\x1bO2P":        false,
	} {
		if got := isShiftFKeyRelease([]byte(raw)); got != want {
			t.Errorf("isShiftFKeyRelease(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestShiftFKeysTranslationAndSuppression(t *testing.T) {
	a := &agent{
		crew:  newCrew(t.Context(), nil),
		input: make(chan []byte, 64),
		head:  head{name: "adhoc-a", number: 1, loaded: true},
	}
	a.crew.looking = true
	a.crew.at = placed{ID: "agent-a", Name: "adhoc-a"}

	drain := func() []string {
		var out []string
		for len(a.input) > 0 {
			out = append(out, string(<-a.input))
		}
		return out
	}

	// All 12 Shift+F1..F12 encodings translate to unmodified F1..F12 when harness is focused.
	for _, tc := range []struct {
		raw, want string
	}{
		{"\x1b[1;2P", "\x1bOP"},
		{"\x1b[11;2~", "\x1bOP"},
		{"\x1bO2P", "\x1bOP"},
		{"\x1b[1;66:2P", "\x1bOP"},
		{"\x1b[1;2Q", "\x1bOQ"},
		{"\x1b[12;2~", "\x1bOQ"},
		{"\x1bO2Q", "\x1bOQ"},
		{"\x1b[1;2R", "\x1bOR"},
		{"\x1b[13;2~", "\x1bOR"},
		{"\x1bO2R", "\x1bOR"},
		{"\x1b[1;130:1R", "\x1bOR"},
		{"\x1b[1;2S", "\x1bOS"},
		{"\x1b[14;2~", "\x1bOS"},
		{"\x1bO2S", "\x1bOS"},
		{"\x1b[15;2~", "\x1b[15~"},
		{"\x1b[17;2~", "\x1b[17~"},
		{"\x1b[18;2~", "\x1b[18~"},
		{"\x1b[19;2~", "\x1b[19~"},
		{"\x1b[20;2~", "\x1b[20~"},
		{"\x1b[21;2~", "\x1b[21~"},
		{"\x1b[23;2~", "\x1b[23~"},
		{"\x1b[24;2~", "\x1b[24~"},
	} {
		a.press(t.Context(), (&reader{}).feed([]byte(tc.raw)))
		got := drain()
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("press(%q) sent %q, want [%q]", tc.raw, got, tc.want)
		}
		if a.head.open != noTile || a.boxOpen {
			t.Fatalf("press(%q) opened UI: open=%d boxOpen=%v", tc.raw, a.head.open, a.boxOpen)
		}
	}

	// Kitty Shift+F1..F12 release events are suppressed cleanly.
	for _, rel := range []string{"\x1b[1;2:3P", "\x1b[1;2:3R", "\x1b[13;2:3~", "\x1b[17;2:3~", "\x1b[18;66:3~", "\x1b[24;2:3~"} {
		a.press(t.Context(), (&reader{}).feed([]byte(rel)))
		if got := drain(); len(got) != 0 {
			t.Errorf("Shift+F release %q leaked %q", rel, got)
		}
	}

	// Non-Shift-F-key release events continue passing through untouched.
	for _, rel := range []string{"\x1b[1;1:3P", "\x1b[13;2:3u", "\x1b[1;2:3A", "\x1b[24;1:3~"} {
		a.press(t.Context(), (&reader{}).feed([]byte(rel)))
		if got := drain(); len(got) != 1 || got[0] != rel {
			t.Errorf("non-Shift-F release %q sent %q, want [%q]", rel, got, rel)
		}
	}

	// Plain F9..F11 pass straight through unchanged.
	for _, plain := range []string{"\x1b[20~", "\x1b[21~", "\x1b[23~"} {
		a.press(t.Context(), (&reader{}).feed([]byte(plain)))
		if got := drain(); len(got) != 1 || got[0] != plain {
			t.Errorf("plain %q sent %q, want [%q]", plain, got, plain)
		}
	}
	// Plain F8 is intercepted by qits for pinned voice toggle (never leaks to harness).
	a.press(t.Context(), (&reader{}).feed([]byte("\x1b[19~")))
	if got := drain(); len(got) != 0 {
		t.Errorf("plain F8 leaked %q", got)
	}

	// Plain F1/F2/F5/F12 and Ctrl+F1/F2/F5 keep toggling qits lists; F6 keeps toggling compose box; F7 keeps toggling image popup.
	for _, tc := range []struct {
		raw  string
		tile int
	}{
		{"\x1bOP", workTile},
		{"\x1b[1;5P", workTile},
		{"\x1bOQ", requestTile},
		{"\x1b[1;5Q", requestTile},
		{"\x1b[15~", waitTile},
		{"\x1b[15;5~", waitTile},
		{"\x1b[24~", systemTile},
	} {
		a.head.open = noTile
		a.press(t.Context(), (&reader{}).feed([]byte(tc.raw)))
		if a.head.open != tc.tile || len(a.input) != 0 {
			t.Errorf("plain/ctrl %q: open=%d want %d, leaked=%d", tc.raw, a.head.open, tc.tile, len(a.input))
		}
	}
	a.head.open = noTile
	a.press(t.Context(), (&reader{}).feed([]byte("\x1b[17~")))
	if !a.boxOpen || len(a.input) != 0 {
		t.Errorf("plain F6 did not open box: boxOpen=%v leaked=%d", a.boxOpen, len(a.input))
	}
	a.press(t.Context(), (&reader{}).feed([]byte("\x1b[17~")))
	if a.boxOpen {
		t.Errorf("second plain F6 did not close box")
	}
	a.press(t.Context(), (&reader{}).feed([]byte("\x1b[18~")))
	if !a.imageView.open || len(a.input) != 0 {
		t.Errorf("plain F7 did not open image popup: open=%v leaked=%d", a.imageView.open, len(a.input))
	}
	a.press(t.Context(), (&reader{}).feed([]byte("\x1b[18~")))
	if a.imageView.open || len(a.input) != 0 {
		t.Errorf("second plain F7 did not close image popup: open=%v leaked=%d", a.imageView.open, len(a.input))
	}
}

func TestShiftFKeysAbsorbedInMenusComposeAndPending(t *testing.T) {
	allShifted := []string{
		"\x1b[1;2P", "\x1b[1;2Q", "\x1b[1;2R", "\x1b[1;2S",
		"\x1b[11;2~", "\x1b[12;2~", "\x1b[13;2~", "\x1b[14;2~",
		"\x1bO2P", "\x1bO2Q", "\x1bO2R", "\x1bO2S",
		"\x1b[15;2~", "\x1b[17;2~", "\x1b[18;2~", "\x1b[19;2~",
		"\x1b[20;2~", "\x1b[21;2~", "\x1b[23;2~", "\x1b[24;2~",
		"\x1b[1;2:3P", "\x1b[1;2:3R", "\x1b[17;2:3~",
	}

	// Open menus and submenus absorb all Shift+F1..F12 without switching menus or leaking.
	for _, tile := range []int{workTile, requestTile, waitTile, agentTile, placeTile, systemTile} {
		a := &agent{
			crew:  newCrew(t.Context(), nil),
			input: make(chan []byte, 32),
			head:  head{name: "adhoc-a", number: 1, loaded: true, open: tile},
		}
		for _, seq := range allShifted {
			a.press(t.Context(), (&reader{}).feed([]byte(seq)))
		}
		if a.head.open != tile || len(a.input) != 0 {
			t.Errorf("tile %d: open=%d leaked=%d", tile, a.head.open, len(a.input))
		}
	}

	// Submenu level 1 and level 2 absorb all Shift+F1..F12.
	sub1 := &subPane{items: []subItem{{id: "delete", label: "Delete"}}}
	sub2 := &subPane{items: []subItem{{id: "stop", label: "Stop"}}}
	for name, setup := range map[string]func(*agent){
		"sub1": func(a *agent) { a.head.open = agentTile; a.head.sub1 = sub1; a.head.subKind = subActions },
		"sub2": func(a *agent) {
			a.head.open = agentTile
			a.head.sub1 = sub1
			a.head.sub2 = sub2
			a.head.subKind = subActions
			a.head.sub2Kind = sub2Delete
		},
	} {
		a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 32), head: head{name: "adhoc-a", number: 1}}
		setup(a)
		for _, seq := range allShifted {
			a.press(t.Context(), (&reader{}).feed([]byte(seq)))
		}
		if a.head.open != agentTile || a.head.sub1 != sub1 || len(a.input) != 0 {
			t.Errorf("%s: submenu state changed or leaked: open=%d leaked=%d", name, a.head.open, len(a.input))
		}
	}

	// F6 compose box absorbs all Shift+F1..F12 (including Shift+F3 \x1b[1;2R!) without inserting text or leaking.
	a := &agent{
		crew:    newCrew(t.Context(), nil),
		input:   make(chan []byte, 32),
		width:   80,
		boxOpen: true,
		head:    head{name: "adhoc-a", number: 1},
	}
	a.crew.at = placed{ID: "agent-a", Name: "adhoc-a"}
	a.box().insert("draft")
	for _, seq := range allShifted {
		a.press(t.Context(), (&reader{}).feed([]byte(seq)))
	}
	if !a.boxOpen || a.box().text() != "draft" || len(a.input) != 0 {
		t.Errorf("compose box: boxOpen=%v text=%q leaked=%d", a.boxOpen, a.box().text(), len(a.input))
	}
	// Real CPR reports still pass through compose.go to the harness.
	for _, cpr := range []string{"\x1b[1;1R", "\x1b[3;7R", "\x1b[2;2R"} {
		a.press(t.Context(), (&reader{}).feed([]byte(cpr)))
		if len(a.input) != 1 || string(<-a.input) != cpr {
			t.Errorf("compose box blocked CPR %q", cpr)
		}
	}

	// F7 image popup absorbs all Shift+F1..F12 (including Shift+F7) without closing or leaking.
	imgAgent := &agent{
		crew:      newCrew(t.Context(), nil),
		input:     make(chan []byte, 32),
		head:      head{name: "adhoc-a", number: 1, imageOpen: true},
		imageView: imagePopup{open: true},
	}
	for _, seq := range allShifted {
		imgAgent.press(t.Context(), (&reader{}).feed([]byte(seq)))
	}
	if !imgAgent.imageView.open || len(imgAgent.input) != 0 {
		t.Errorf("image popup: open=%v leaked=%d", imgAgent.imageView.open, len(imgAgent.input))
	}

	// Pending screen absorbs all Shift+F1..F12.
	p := &agent{
		crew:  newCrew(t.Context(), nil),
		input: make(chan []byte, 32),
		head:  head{name: "adhoc-a", number: 1, pending: true},
	}
	for _, seq := range allShifted {
		p.press(t.Context(), (&reader{}).feed([]byte(seq)))
	}
	if p.head.open != noTile || p.boxOpen || len(p.input) != 0 {
		t.Errorf("pending: open=%d boxOpen=%v leaked=%d", p.head.open, p.boxOpen, len(p.input))
	}
}

func TestShiftFKeysPTYStandardAndWeb(t *testing.T) {
	for _, web := range []bool{false, true} {
		name := "standard"
		if web {
			name = "web"
		}
		t.Run(name, func(t *testing.T) {
			b := newBench(t, echo)
			f := newFleet(b)
			ctx, cancel := context.WithCancel(t.Context())
			p := newPerson(t, b)
			args := map[string]any{"agent": "far-1", "project": "qits"}
			if web {
				args["web"] = true
			}
			b.line(args)
			done := make(chan error, 1)
			go func() { done <- openAgents(ctx, b.call) }()
			var closed bool
			finish := func() error {
				if closed {
					return nil
				}
				closed = true
				cancel()
				return <-done
			}
			defer func() { _ = finish() }()

			eventually(t, "far-1 ready", func() bool { return p.sees("ready-far-1") })

			// Shift+F6 and Shift+F7 emit unmodified ESC[17~ and ESC[18~ without opening F6 box or menus.
			p.types("\x1b[17;2~\x1b[18;2~")
			eventually(t, "Shift+F6 and Shift+F7 forwarded", func() bool {
				return strings.Contains(f.got("far-1"), "\x1b[17~\x1b[18~")
			})
			if p.shows("F6 message") && p.shows("Enter sends") {
				t.Error("Shift+F6 opened F6 compose box")
			}

			// All 12 Shift+F1..F12 forward unmodified F1..F12; Kitty release after Shift+F6 is suppressed.
			sendAll := "\x1b[1;2P\x1b[1;2Q\x1b[1;2R\x1b[1;2S\x1b[15;2~\x1b[17;2:1~\x1b[17;2:3~\x1b[18;2~\x1b[19;2~\x1b[20;2~\x1b[21;2~\x1b[23;2~\x1b[24;2~DONE"
			wantAll := "\x1bOP\x1bOQ\x1bOR\x1bOS\x1b[15~\x1b[17~\x1b[18~\x1b[19~\x1b[20~\x1b[21~\x1b[23~\x1b[24~DONE"
			p.types(sendAll)
			eventually(t, "all 12 Shift+F keys forwarded", func() bool {
				return strings.Contains(f.got("far-1"), wantAll)
			})
			if strings.Contains(f.got("far-1"), "2:3") {
				t.Errorf("Kitty Shift+F release leaked to harness: %q", f.got("far-1"))
			}

			// Plain F1 opens work list; Shift+F6 while open is absorbed; Esc closes list.
			beforeMenu := f.got("far-1")
			p.types("\x1bOP")
			eventually(t, "F1 work list open", func() bool { return p.shows("qits-9") && p.shows("IMPLEMENTING") })
			p.types("\x1b[17;2~\x1b[1;2R")
			p.shuts(t, "IMPLEMENTING")
			if f.got("far-1") != beforeMenu {
				t.Errorf("Shift+F keys leaked while F1 open: before=%q after=%q", beforeMenu, f.got("far-1"))
			}

			// Plain F6 opens compose box; Shift+F3 (\x1b[1;2R) and Shift+F6 are absorbed without leaking or inserting text.
			p.types("\x1b[17~")
			eventually(t, "F6 box open", func() bool { return p.shows("Enter sends") })
			p.types("hi\x1b[1;2R\x1b[17;2~!")
			eventually(t, "box text intact", func() bool { return p.shows("hi!") })
			p.types("\x1b[17~")
			eventually(t, "F6 box closed", func() bool { return !p.shows("Enter sends") })
			if f.got("far-1") != beforeMenu {
				t.Errorf("Shift+F keys leaked while F6 box open: before=%q after=%q", beforeMenu, f.got("far-1"))
			}

			if err := finish(); err != nil {
				t.Errorf("openAgents returned %v", err)
			}
		})
	}
}

func TestKeysNoteDocumentsShiftFKeys(t *testing.T) {
	if !strings.Contains(keysNote, "Shift+F1 through Shift+F12") || !strings.Contains(keysNote, "unmodified F1 through F12") {
		t.Errorf("keysNote missing Shift+F1..F12 passthrough documentation: %s", keysNote)
	}
}
