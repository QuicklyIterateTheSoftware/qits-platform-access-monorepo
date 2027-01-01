package adhoc

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The person sees that messages are blocked before one waits, and F12 lets them in (qits-5324).
func TestThePersonUnblocksThePrompt(t *testing.T) {
	block := func(s *websocket.Conn, reason string) {
		_ = s.Write(context.Background(), websocket.MessageBinary, []byte(`{"type":"prompt","blocked":"`+reason+`"}`))
	}
	b := newBench(t, func(b *bench, command string, s *websocket.Conn) {
		tell(s, "ready-"+command)
		block(s, "DRAFT")
		_ = s.Write(context.Background(), websocket.MessageBinary, []byte(`{"type":"later"}`)) // of a newer daemon
		for b.inside.read(s, "") {
		}
	})
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the heading", func() bool { return p.sees("notifications blocked") })
	if p.sees(`"blocked"`) {
		t.Error("the frame is shown as output")
	}
	p.types("\x1b[24~")
	eventually(t, "the entry", func() bool { return p.sees("Unblock notifications") })
	p.types("\x1b[B\x1b[B")
	eventually(t, "the entry to be marked", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return strings.Contains(styles.ReplaceAllString(p.seen.String(), ""), "▸ Unblock notifications")
	})
	p.types("\r")
	said := func(kind string) bool {
		b.inside.mu.Lock()
		defer b.inside.mu.Unlock()
		return slices.ContainsFunc(b.inside.frames, func(f map[string]any) bool { return f["type"] == kind })
	}
	eventually(t, "the word of the person", func() bool { return said("freePrompt") })
	if !said("watchPrompt") || len(b.inside.data()) != 0 {
		t.Error("a key went to the harness, or it was not asked", b.inside.data())
	}
	p.types("\x1d")
	if err := result(t, done); err != nil { // it reads the times that fast gives back
		t.Error(err)
	}
}

func TestTheHeadingOfABlockedPrompt(t *testing.T) {
	a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 8), term: idle{}}
	a.crew.looking = true
	a.crew.at = placed{ID: "a", Workspace: "ws-7"}
	shows := func(want string, is bool) {
		t.Helper()
		if got := plainText(a.head.render(200, 30)); strings.Contains(got, want) != is {
			t.Errorf("%q is %v in %s", want, !is, got)
		}
	}
	a.gather([]placed{{ID: "a", Name: "adhoc-a", Workspace: "ws-7", Running: true}}, true)
	a.press(t.Context(), []token{{key: "f12"}})
	shows("the workspace is too old", true)
	shows("▸ Update the workspace", true)
	a.press(t.Context(), []token{{key: "f12"}})

	a.block, a.blockKnown = "DRAFT", true
	a.put([]byte("x")) // they are writing
	if a.layBlock() {
		t.Error("blocked while the person writes")
	}
	a.typedAt = time.Now().Add(-blockAfter)
	a.put([]byte("\x1b[I")) // no key
	if !a.layBlock() || a.layBlock() {
		t.Error("not new once")
	}
	shows("notifications blocked", true)
	a.press(t.Context(), []token{{key: "f12"}})
	shows("▸ Update the workspace", true) // as always
	shows("too old for this", true)
	a.press(t.Context(), []token{{key: "down"}, {key: "down"}})
	shows("▸ Unblock notifications", true)
	shows("only choose this when the prompt is empty", true)
	a.press(t.Context(), []token{{raw: []byte("\r"), key: "enter"}})
	if a.head.open != noTile {
		t.Error("the list stays open")
	}
	a.head.unheard = true
	shows("message waits: send a prompt", true)
	a.block = "MENU"
	a.layBlock()
	a.press(t.Context(), []token{{key: "f12"}})
	shows("when none is open", true)
	a.press(t.Context(), []token{{key: "f12"}})
	a.head.unheard, a.block = false, ""
	a.layBlock()
	shows("blocked", false)
}

// The person holds the messages, whatever is in the prompt (qits-5759).
func TestThePersonBlocksNotifications(t *testing.T) {
	said := func(s *websocket.Conn, held bool) {
		raw, _ := json.Marshal(map[string]any{"type": "prompt", "blocked": "", "dialog": false, "notificationsBlocked": held})
		_ = s.Write(context.Background(), websocket.MessageBinary, raw)
	}
	b := newBench(t, func(b *bench, command string, s *websocket.Conn) {
		tell(s, "ready-"+command)
		said(s, false)
		for {
			_, raw, err := s.Read(context.Background())
			if err != nil {
				return
			}
			var frame map[string]any
			_ = json.Unmarshal(raw, &frame)
			b.inside.mu.Lock()
			b.inside.frames = append(b.inside.frames, frame)
			b.inside.mu.Unlock()
			if frame["type"] == "blockNotifications" {
				said(s, frame["block"] == true)
			}
		}
	})
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-") })
	marked := func(text string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return strings.Contains(styles.ReplaceAllString(p.seen.String(), ""), "▸ "+text)
	}
	p.types("\x1b[24~")
	eventually(t, "the entry", func() bool { return p.sees("hold the platform's messages") })
	p.types("\x1b[B")
	eventually(t, "the entry to be marked", func() bool { return marked("Block notifications") })
	p.types("\r")
	eventually(t, "the heading", func() bool { return p.sees("notifications blocked") })
	p.types("\x1b[24~")
	eventually(t, "the other entry", func() bool { return p.sees("you blocked them") })
	p.types("\x1b[B")
	eventually(t, "it to be marked", func() bool { return marked("Unblock notifications") })
	p.types("\r")
	eventually(t, "both", func() bool {
		b.inside.mu.Lock()
		defer b.inside.mu.Unlock()
		var got []any
		for _, f := range b.inside.frames {
			if f["type"] == "blockNotifications" {
				got = append(got, f["block"])
			}
		}
		return slices.Equal(got, []any{true, false})
	})
	if len(b.inside.data()) != 0 {
		t.Error("a key went to the harness", b.inside.data())
	}
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
}

func TestTheHeadingOfBlockedNotifications(t *testing.T) {
	a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 8), term: idle{}}
	a.crew.looking = true
	a.crew.at = placed{ID: "a", Workspace: "ws-7"}
	shows := func(want string, is bool) {
		t.Helper()
		if got := plainText(a.head.render(200, 30)); strings.Contains(got, want) != is {
			t.Errorf("%q is %v in %s", want, !is, got)
		}
	}
	a.gather([]placed{{ID: "a", Name: "adhoc-a", Workspace: "ws-7", Running: true}}, true)
	a.blockKnown, a.heldKnown, a.held = true, true, true
	if !a.layBlock() || a.layBlock() {
		t.Error("not new once")
	}
	shows("● notifications blocked", true)
	a.head.unheard = true
	shows("● notifications blocked", true)
	shows("message waits", false)
	a.press(t.Context(), []token{{key: "f12"}})
	shows("Unblock notifications", true)
	shows("unsent text", false)

	// Unsent text beside it: one entry, which ends the person's own block only.
	a.block = "DRAFT"
	a.layBlock()
	shows("a key or unsent text blocks them too", true)
	if len(a.head.system) != blockLine+1 {
		t.Error(a.head.system)
	}
	a.held = false
	a.layBlock()
	shows("  Block notifications", true) // also beside unsent text
	shows("Unblock notifications", true)
	a.block = ""
	a.layBlock()
	shows("Unblock notifications", false)
}

func TestTheFrameOfThePrompt(t *testing.T) {
	yes, no := true, false
	same := func(got, want *bool) bool {
		return (got == nil) == (want == nil) && (want == nil || *got == *want)
	}
	for raw, want := range map[string]struct {
		block                  string
		dialog, held, starting *bool
	}{
		`{"type":"prompt","blocked":"DRAFT"}`:                                                           {"DRAFT", nil, nil, nil}, // an older daemon
		`{"type":"prompt","blocked":"DRAFT","notificationsBlocked":true}`:                               {"DRAFT", nil, &yes, nil},
		`{"type":"prompt","blocked":"DRAFT","notificationsBlocked":false}`:                              {"DRAFT", nil, &no, nil},
		`{"type":"prompt","blocked":"","dialog":true}`:                                                  {"", &yes, nil, nil}, // omits starting
		`{"type":"prompt","blocked":"","dialog":false,"starting":true,"notificationsBlocked":false}`:    {"", &no, &no, &yes},
		`{"type":"prompt","blocked":"","dialog":false,"starting":false,"notificationsBlocked":false}`:   {"", &no, &no, &no},
		`{"type":"prompt","blocked":"","dialog":true,"starting":false,"notificationsBlocked":true}`:     {"", &yes, &yes, &no},
		`{"type":"prompt","blocked":"MENU","dialog":true,"starting":true,"notificationsBlocked":false}`: {"MENU", &yes, &no, &yes},
	} {
		got, ok := promptBlock([]byte(raw))
		if !ok || got.block == nil || *got.block != want.block || !same(got.dialog, want.dialog) || !same(got.held, want.held) || !same(got.starting, want.starting) {
			t.Errorf("%s: %+v %v", raw, got, ok)
		}
	}
	if _, ok := promptBlock([]byte(`{"type":"later"}`)); ok {
		t.Error("another frame is taken for it")
	}
}
