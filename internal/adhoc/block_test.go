package adhoc

import (
	"context"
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
	p.types("\x1b[B")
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
	a.press(t.Context(), []token{{key: "down"}})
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
