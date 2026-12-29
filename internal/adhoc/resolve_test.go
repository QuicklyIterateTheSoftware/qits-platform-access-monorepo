package adhoc

import (
	"context"
	"strings"
	"testing"
	"time"
)

// reads is sees for a text that may be broken between its words.
func (p *person) reads(text string) bool {
	for _, word := range strings.Split(text, " · ") {
		if !p.sees(word) {
			// Each half is on one line, wherever the break is.
			words, found := strings.Fields(word), false
			for i := 1; i < len(words) && !found; i++ {
				found = p.sees(strings.Join(words[:i], " ")) && p.sees(strings.Join(words[i:], " "))
			}
			if !found {
				return false
			}
		}
	}
	return true
}

// goes says whether the removal of the agent goes on.
func (b *bench) goes(agent string) (goes bool) {
	b.cloud.do(func() { at := b.cloud.agents[agent]; goes = at != nil && at.leaving() })
	return goes
}

// deletes asks for the removal of an agent in the list, up lines above the one that is shown.
func (p *person) deletes(up int) { p.types("\x1bOR" + strings.Repeat("\x1b[A", up) + "\x1b[3~") }

// With work that is not pushed the agent can resolve it. It stays shown and
// works, and the platform removes it.
func TestTheAgentResolvesItsWorkBeforeItGoes(t *testing.T) {
	b, p, done := parting(t, func(b *bench) { b.cloud.leftover, b.cloud.resolves = true, true })
	p.forget()
	p.deletes(0)
	eventually(t, "the question", func() bool { return p.sees("Remove made-up with its checkout") })
	p.types("\r")
	eventually(t, "the choice", func() bool {
		return p.reads("Enter the agent resolves it, then it is removed · f remove anyway, that work is lost · s only stop it · Esc keep it")
	})
	p.types("\r")
	eventually(t, "that it goes on", func() bool { return b.goes("agent-made-up") && p.sees("is removed once nothing is left to push") })
	if there, runs := b.there("agent-made-up"); !there || !runs {
		t.Fatal("it is gone or stopped", there, runs)
	}
	p.types("y") // one key answers a dialog of the agent, and is no message
	p.types("\r")
	time.Sleep(50 * time.Millisecond)
	if !b.goes("agent-made-up") {
		t.Fatal("an answer called it off")
	}
	// It is clean, and the platform removes it.
	p.forget()
	b.cloud.do(func() { delete(b.cloud.agents, "agent-made-up") })
	p.types("\x1bOR") // looks at once
	eventually(t, "that it is removed", func() bool { return p.sees("made-up has resolved its work and is removed") })
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
}

func TestTheRemovalIsCalledOff(t *testing.T) {
	b, p, done := parting(t, func(b *bench) { b.cloud.leftover, b.cloud.resolves = true, true })
	ask := func() {
		t.Helper()
		p.shuts(t, "Delete removes it")
		p.deletes(0)
		eventually(t, "the question", func() bool { return p.sees("Remove made-up with its checkout") })
		p.types("\r")
		eventually(t, "the choice", func() bool { return p.reads("Enter the agent resolves it") })
		p.types("\r")
		eventually(t, "that it goes on", func() bool { return b.goes("agent-made-up") })
		p.shuts(t, "Enter the agent resolves it")
	}
	// In the list.
	ask()
	p.forget()
	p.deletes(0)
	eventually(t, "the other question", func() bool {
		return p.reads("made-up resolves what is not pushed") && p.reads("Enter keep it, the removal is called off")
	})
	p.types("\r")
	eventually(t, "that it stays", func() bool { return !b.goes("agent-made-up") && p.sees("made-up stays: its removal is called off") })
	// By a message.
	ask()
	p.forget()
	p.types("wait")
	p.types("\r")
	eventually(t, "that it stays again", func() bool {
		return !b.goes("agent-made-up") && p.sees("you wrote to it, so made-up stays")
	})
	if there, runs := b.there("agent-made-up"); !there || !runs {
		t.Error(there, runs)
	}
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
}

// A platform from before the call has the choices of before.
func TestAnOlderPlatformResolvesNothing(t *testing.T) {
	b, p, done := parting(t, func(b *bench) { b.cloud.leftover = true })
	p.deletes(0)
	eventually(t, "the question", func() bool { return p.sees("Remove made-up with its checkout") })
	p.types("\r")
	eventually(t, "the choice", func() bool { return p.reads("Enter the agent resolves it") })
	p.forget()
	p.types("\r")
	eventually(t, "the refusal", func() bool {
		return p.reads("cannot have the agent resolve its work before the removal yet") && p.reads("f remove anyway, that work is lost · s only stop it · Esc keep it")
	})
	p.types("\r")
	p.shuts(t, "Esc keep it")
	if there, runs := b.there("agent-made-up"); !there || !runs {
		t.Error(there, runs)
	}
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
}

func TestTheHeadingSaysHowARemovalStands(t *testing.T) {
	a := &agent{crew: newCrew(t.Context(), nil)}
	a.crew.at = placed{ID: "x", Workspace: "ws-1"}
	one := placed{ID: "x", Name: "adhoc-x", Workspace: "ws-1", Running: true, Asked: true}
	for _, c := range []struct{ held, kept, want string }{
		{"", "", "is removed once nothing is left to push"},
		{"DIALOG", "", "answer its question first"},
		{"DRAFT", "", "its prompt has text that is not sent"},
		{"NOTIFICATIONS_BLOCKED", "", "notifications are blocked (F12)"},
		{"", "it still has work that is not pushed", "it stays: it still has work that is not pushed"},
	} {
		one.HeldBy, one.Kept = c.held, c.kept
		if a.gather([]placed{one}, true); !strings.Contains(a.head.note, c.want) {
			t.Errorf("%q, want %q", a.head.note, c.want)
		}
	}
	one.Asked, one.Kept = false, ""
	if a.gather([]placed{one}, true); a.head.note != "" {
		t.Errorf("%q", a.head.note)
	}
	a.head.note = "connecting … "
	one.Asked = true
	if a.gather([]placed{one}, true); a.head.note != "connecting … " {
		t.Errorf("another note is gone: %q", a.head.note)
	}
}

func TestRemoveWithResolve(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() {
		b.cloud.leftover, b.cloud.resolves = true, true
		b.cloud.agents["x"] = &placed{ID: "x", Name: "adhoc-x", Project: "qits", Workspace: "ws-7", Lease: "l1", Running: true, Created: time.Now()}
	})
	do := func(args map[string]any) error {
		args["agent"] = "adhoc-x"
		b.line(args)
		return removeAgent(context.Background(), b.call)
	}
	if err := do(map[string]any{}); err == nil || !strings.Contains(err.Error(), "--resolve") || !strings.Contains(err.Error(), "--force") {
		t.Errorf("the refusal names no way out: %v", err)
	}
	if err := do(map[string]any{"resolve": true, "force": true}); err == nil || b.goes("x") {
		t.Errorf("both at once: %v", err)
	}
	if err := do(map[string]any{"resolve": true}); err != nil || !b.goes("x") || !strings.Contains(b.errs.String(), "removes it once it is idle and nothing is left") {
		t.Errorf("%v %s", err, b.errs)
	}
	b.cloud.do(func() { b.cloud.agents["x"].Kept = "it did not take the message" })
	b.line(map[string]any{})
	if err := listAgents(t.Context(), b.call); err != nil {
		t.Fatal(err)
	}
	b.cloud.do(func() { b.cloud.agents["x"].Running = false })
	if err := do(map[string]any{}); err == nil || strings.Contains(err.Error(), "--resolve") {
		t.Errorf("a stopped agent can resolve nothing: %v", err)
	}
	b.cloud.do(func() { b.cloud.resolves = false })
	if err := do(map[string]any{"resolve": true}); err == nil || !strings.Contains(err.Error(), "This platform cannot") {
		t.Errorf("an older platform: %v", err)
	}
	b.cloud.do(func() { b.cloud.resolves, b.cloud.leftover = true, false })
	if err := do(map[string]any{"resolve": true}); err != nil || !strings.Contains(b.errs.String(), "both are removed") {
		t.Errorf("nothing is left: %v %s", err, b.errs)
	}
}
