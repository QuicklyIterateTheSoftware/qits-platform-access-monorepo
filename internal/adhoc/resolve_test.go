package adhoc

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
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
	eventually(t, "the delete submenu", func() bool { return p.reads("Remove made-up with its checkout") && p.sees("▸ Remove") })
	p.types("\r")
	eventually(t, "the choice", func() bool {
		return p.sees("▸ Resolve work, then remove") && p.sees("Force remove (lose work)") && p.sees("Stop only") && p.sees("Cancel")
	})
	p.types("\r")
	eventually(t, "that it goes on", func() bool { return b.goes("agent-made-up") && p.sees("is removed once nothing is left to push") })
	if there, runs := b.there("agent-made-up"); !there || !runs {
		t.Fatal("it is gone or stopped", there, runs)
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
		eventually(t, "the delete submenu", func() bool { return p.reads("Remove made-up with its checkout") && p.sees("▸ Remove") })
		p.types("\r")
		eventually(t, "the choice", func() bool { return p.sees("▸ Resolve work, then remove") })
		p.types("\r")
		eventually(t, "that it goes on", func() bool { return b.goes("agent-made-up") })
		p.shuts(t, "▸ Resolve work, then remove")
	}
	// In the list.
	ask()
	p.forget()
	p.deletes(0)
	eventually(t, "the other submenu", func() bool {
		return p.reads("made-up resolves what is not pushed") && p.sees("▸ Keep agent (cancel removal)")
	})
	p.types("\r")
	eventually(t, "that it stays", func() bool { return !b.goes("agent-made-up") && p.sees("made-up stays: its removal is called off") })
	// By a message.
	ask()
	p.forget()
	p.types("w") // the first key is enough
	eventually(t, "that it stays again", func() bool {
		return !b.goes("agent-made-up") && p.sees("you typed, so made-up stays")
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
	eventually(t, "the delete submenu", func() bool { return p.reads("Remove made-up with its checkout") && p.sees("▸ Remove") })
	p.types("\r")
	eventually(t, "the choice", func() bool { return p.sees("▸ Resolve work, then remove") })
	p.forget()
	p.types("\r")
	eventually(t, "the refusal", func() bool {
		return p.reads("cannot have the agent resolve its work before the removal yet") && p.sees("▸ Cancel") && p.sees("Force remove (lose work)") && p.sees("Stop only")
	})
	p.types("\r") // default is Cancel
	eventually(t, "back to agent actions", func() bool { return p.sees("choose action") })
	if there, runs := b.there("agent-made-up"); !there || !runs {
		t.Error(there, runs)
	}
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
}

// heading is a terminal without a harness that shows the agent x of ws-1.
func heading(t *testing.T) (*agent, placed) {
	a := &agent{crew: newCrew(t.Context(), &local{all: calledOff{}}), input: make(chan []byte, 64), term: idle{}}
	a.crew.looking, a.crew.at = true, placed{ID: "x", Name: "adhoc-x", Workspace: "ws-1"}
	a.head.name = "adhoc-x"
	return a, placed{ID: "x", Name: "adhoc-x", Workspace: "ws-1", Running: true, Asked: true}
}

// calledOff takes the end of a removal.
type calledOff struct{ workspaces }

func (calledOff) keep(context.Context, string) error { return nil }

func plainLines(a *agent, width int) string {
	return strings.Join(strings.Fields(plainText(a.head.render(width, 30))), " ")
}

func TestTheHeadingSaysHowARemovalStands(t *testing.T) {
	a, one := heading(t)
	for _, width := range []int{60, 80, 120} {
		for _, c := range []struct{ held, kept, want string }{
			{"", "", "typing calls it off"},
			{"DIALOG", "", "answer its question first"},
			{"DRAFT", "", "clear its prompt"},
			{"NOTIFICATIONS_BLOCKED", "", "notifications are blocked (F12)"},
			{"", "it ended its turn, and still has work that is not pushed: uncommitted changes in qits-ci-service, 3 commits on work", "3 commits on work"},
		} {
			one.HeldBy, one.Kept = c.held, c.kept
			a.gather([]placed{one}, true)
			if got := plainLines(a, width); !strings.Contains(got, c.want) || strings.Contains(got, "…") && c.kept == "" && !strings.Contains(got, "F1 …") {
				t.Errorf("%d columns: %s, want %q", width, got, c.want)
			}
			// It hides nothing that the person has to know.
			for want, set := range map[string]func(){
				"message waits":          func() { a.head.unheard = true },
				"notifications blocked":  func() { a.head.blocked = true },
				"platform not reachable": func() { a.head.offline = true },
				"Claude is signed out":   func() { a.head.login = "Claude is signed out " },
			} {
				before := a.head
				set()
				if got := plainLines(a, width); !strings.Contains(got, want) || !strings.Contains(got, c.want) {
					t.Errorf("%d columns: %s, want %q and %q", width, got, want, c.want)
				}
				a.head = before
			}
		}
	}
	one.Kept = strings.Repeat("uncommitted changes in qits-ci-service, ", 30)
	a.gather([]placed{one}, true)
	if got := a.head.render(80, 30); len(got) > 2+mostReason || !strings.Contains(plainText(got), "qits agents adhoc list") {
		t.Errorf("%d lines: %s", len(got), plainText(got))
	}
	one.Asked, one.Kept = false, ""
	if a.gather([]placed{one}, true); a.head.removal != "" {
		t.Errorf("%q", a.head.removal)
	}
}

func TestWhatThePersonWrites(t *testing.T) {
	for raw, want := range map[string]bool{
		"w": true, "wait": true, "1": true, " ": true, "é": true, "\r": true, "\n": true, "\x1b[200~": true,
		"\x1bOM": true, "\x1bOq": true, "\x1b[13u": true, "\x1b[13;2u": true, "\x1b[57414u": true, "\x1b[57400u": true, "\x1b[97u": true, "\x1b[97:65;2u": true, "\x1b[27;2;13~": true, "\x1b\r": true,
		"": false, "\x1b[A": false, "\x1bOA": false, "\x1b[1;2D": false, "\x1b[I": false, "\x1b[O": false, "\x1b[?62;4c": false, "\x1b[3;1R": false, "\x1b[15~": false, "\x1bOP": false,
		"\x1b": false, "\x03": false, "\x7f": false, "\t": false, "\x1b[99;5u": false, "\x1b[97;1:3u": false, "\x1b[13;1:3u": false, "\x1b[57352u": false, "\x1b[200~\x1b[201~": false, "\x1b]11;rgb:0/0/0\x07": false,
	} {
		if writes([]byte(raw)) != want {
			t.Errorf("%q is a text: %v", raw, !want)
		}
	}
}

// Whatever is written outside a dialog calls the removal off, and nothing else does.
func TestTypingCallsTheRemovalOff(t *testing.T) {
	goes := func(do func(a *agent)) bool {
		a, one := heading(t)
		a.gather([]placed{one}, true)
		do(a)
		return a.crew.all[0].Asked
	}
	press := func(raw string) func(*agent) {
		return func(a *agent) { a.press(t.Context(), a.keys.feed([]byte(raw))) }
	}
	for name, do := range map[string]func(*agent){
		"a recalled prompt": press("\x1b[A\r"), "a paste that begins with a new line": press("\x1b[200~\nwait\x1b[201~"), "the Enter of the number pad": press("\x1bOM"),
		"an id": func(a *agent) {
			a.head.open, a.head.loaded, a.head.lists.work = workTile, true, []entry{{id: "qits-12"}}
			press(" ")(a)
		},
		"typing while the harness is starting": func(a *agent) {
			a.dialog, a.dialogKnown, a.starting = false, true, true
			press("wait")(a)
		},
	} {
		if goes(do) {
			t.Errorf("%s does not call it off", name)
		}
	}
	for name, do := range map[string]func(*agent){
		"an arrow": press("\x1b[A"), "a focus report": press("\x1b[I"),
		"the answers of a dialog": func(a *agent) {
			a.dialog, a.dialogKnown = true, true
			press("1")(a)
			press("2")(a)
			press("\r")(a)
		},
	} {
		if !goes(do) {
			t.Errorf("%s calls it off", name)
		}
	}
}

// The person typed after the removal was asked for elsewhere, but before this terminal heard of it.
func TestTypingCallsOffARemovalThatWasAskedForElsewhere(t *testing.T) {
	for since, want := range map[time.Duration]bool{-time.Minute: false, time.Minute: true} {
		a, one := heading(t)
		one.Asked = false
		a.gather([]placed{one}, true)
		a.press(t.Context(), a.keys.feed([]byte("wait")))
		one.Asked, one.AskedAt = true, time.Now().Add(since)
		a.gather([]placed{one}, true)
		if a.crew.all[0].Asked != want {
			t.Errorf("asked for %v from now: it goes on: %v", since, !want)
		}
	}
}

// The agent that is shown has resolved its work, while another one stays.
func TestARemovedAgentIsNotCalledStopped(t *testing.T) {
	for name, looked := range map[string]bool{"a look told": true, "no look told": false} {
		t.Run(name, func(t *testing.T) {
			b, p, done := parting(t, func(b *bench) { b.cloud.leftover, b.cloud.resolves = true, true })
			p.deletes(0)
			eventually(t, "the delete submenu", func() bool { return p.reads("Remove made-up with its checkout") && p.sees("▸ Remove") })
			p.types("\r")
			eventually(t, "the choice", func() bool { return p.sees("▸ Resolve work, then remove") })
			p.types("\r")
			eventually(t, "that it goes on", func() bool { return b.goes("agent-made-up") && p.shows("is removed once nothing is left to push") })
			b.cloud.do(func() { delete(b.cloud.agents, "agent-made-up") })
			if looked {
				p.types("\x1bOR")
				eventually(t, "that it is removed", func() bool { return p.sees("made-up has resolved its work and is removed") })
				p.types("\x1b[A") // the next key ends the news
				eventually(t, "that the heading goes on saying it", func() bool { return p.shows("made-up is removed") && !p.shows("once nothing is left") })
			}
			b.ends(t, "agent-made-up")
			eventually(t, "the end of its terminal", func() bool { return p.shows("1 adhoc-one") && (looked || p.sees("has ended") || p.sees("is removed")) })
			p.types("\x1d")
			err := result(t, done)
			if said := b.errs.String(); err != nil || !strings.Contains(said, "made-up is removed. Workspace") || strings.Contains(said, "is stopped") || strings.Contains(said, "Restore this agent") {
				t.Errorf("%v: %s", err, said)
			}
		})
	}
}

// ends ends the harness of the agent, and with it its terminal.
func (b *bench) ends(t *testing.T, agent string) {
	t.Helper()
	var ran string
	b.cloud.do(func() { ran = b.cloud.commands[agent]; delete(b.cloud.commands, agent) })
	b.inside.mu.Lock()
	defer b.inside.mu.Unlock()
	for i, one := range b.inside.dials {
		if one == ran {
			go func(s *websocket.Conn) { _ = s.Close(websocket.StatusNormalClosure, "") }(b.inside.open[i])
		}
	}
}

func busyError() error {
	err := failure.Failedf("The agent is busy")
	err.Status, err.Code = 409, codeBusy
	return err
}

func TestAnAgentThatIsGoneCannotBeKept(t *testing.T) {
	gone := failure.Failedf("Ad-hoc agent not found: x")
	gone.Status = 404
	a, one := heading(t)
	a.gather([]placed{one}, true)
	if a.parted(t.Context(), parted{of: one, keeps: true, err: gone}); !strings.Contains(a.head.news, "adhoc-x is already removed") {
		t.Errorf("%q", a.head.news)
	}
}

// refuses answers each keep with the status, and counts them.
func refuses(b *bench, status int, code string) *atomic.Int64 {
	var n atomic.Int64
	b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodDelete || !strings.HasSuffix(r.URL.Path, "/removal") {
			return false
		}
		n.Add(1)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"code":"`+code+`","message":"refused for a test"}`)
		return true
	}
	return &n
}

// A refusal may last. It is said once, and not asked for again by each look and key.
func TestARefusedCallingOffIsNotRepeated(t *testing.T) {
	for status, code := range map[int]string{409: "AGENT_REMOVED", 403: "", 500: ""} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var n *atomic.Int64
			b, p, done := parting(t, func(b *bench) { b.cloud.resolves = true; n = refuses(b, status, code) })
			asked := func() {
				b.cloud.do(func() { at := b.cloud.agents["agent-made-up"]; at.Asked, at.AskedAt = true, time.Now() })
			}
			looks := func() {
				for range 8 {
					p.types("\x1bOR") // opens the list or shuts it, and looks
					time.Sleep(50 * time.Millisecond)
				}
			}
			asked()
			p.types("w")
			p.types("\x1bOR")
			eventually(t, "the refusal", func() bool { return n.Load() > 0 && p.sees("the removal goes on:") })
			p.types("\x1bOR") // shuts it: the next keys are for the harness
			looks()
			p.types("x")
			looks()
			eventually(t, "what helps now", func() bool { return p.reads("F3 and Delete call it off") })
			if got := n.Load(); got != 1 {
				t.Errorf("%d calls for one removal", got)
			}
			asked() // another one
			looks()
			p.types("y")
			looks()
			if got := n.Load(); got != 2 {
				t.Errorf("%d calls for two removals", got)
			}
			p.types("\x1d")
			_ = result(t, done)
		})
	}
}

// The person typed as the platform removed the agent.
func TestAKeepThatComesTooLateSaysThatTheAgentIsRemoved(t *testing.T) {
	for name, waits := range map[string]bool{"while qits is open": true, "while qits closes": false} {
		t.Run(name, func(t *testing.T) {
			var h *held
			b, p, done := parting(t, func(b *bench) {
				b.cloud.leftover, b.cloud.resolves = true, true
				h = holdBack(b, http.MethodDelete, "/removal", 0)
			})
			defer h.answers()
			p.deletes(0)
			eventually(t, "the delete submenu", func() bool { return p.reads("Remove made-up with its checkout") && p.sees("▸ Remove") })
			p.types("\r")
			eventually(t, "the choice", func() bool { return p.sees("▸ Resolve work, then remove") })
			p.types("\r")
			eventually(t, "that it goes on", func() bool { return b.goes("agent-made-up") && p.shows("is removed once nothing is left to push") })
			p.types("w")
			h.asked(t)
			b.cloud.do(func() { delete(b.cloud.agents, "agent-made-up") })
			if waits {
				h.answers()
				eventually(t, "that it is removed", func() bool { return p.sees("made-up is already removed") })
				b.ends(t, "agent-made-up")
				time.Sleep(100 * time.Millisecond)
				p.types("\x1b[A") // ends the news
				eventually(t, "that the heading says so", func() bool { return p.shows("made-up is removed") && !p.shows("has ended") })
			}
			p.types("\x1d")
			time.Sleep(50 * time.Millisecond)
			h.answers()
			err := result(t, done)
			if said := b.errs.String(); err != nil || !strings.Contains(said, "made-up is removed. Workspace") || strings.Contains(said, "is stopped") || strings.Contains(said, "Restore this agent") {
				t.Errorf("%v: %s", err, said)
			}
		})
	}
}

// The harness keeps a part of a low window.
func TestTheReasonLeavesRoomInALowWindow(t *testing.T) {
	a, one := heading(t)
	one.Kept = strings.Repeat("uncommitted changes in qits-ci-service, ", 30)
	a.gather([]placed{one}, true)
	for height := 5; height <= 30; height++ {
		got := a.head.render(40, height)
		if len(got) >= height || !strings.Contains(plainText(got), "qits agents adhoc list") {
			t.Errorf("%d of %d lines: %s", len(got), height, plainText(got))
		}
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
	if text := workLeft(placed{Name: "adhoc-x"}, busyError(), "Add --resolve").Error(); !strings.Contains(text, "adhoc-x is busy") || strings.Contains(text, "nowhere else") {
		t.Errorf("a busy agent: %s", text)
	}
	if err := do(map[string]any{"resolve": true, "force": true}); err == nil || b.goes("x") {
		t.Errorf("both at once: %v", err)
	}
	if err := do(map[string]any{"resolve": true}); err != nil || !b.goes("x") || !strings.Contains(b.errs.String(), "removes it once it is idle and nothing is left") || !strings.Contains(b.errs.String(), "Your message to it calls the removal off") {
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
