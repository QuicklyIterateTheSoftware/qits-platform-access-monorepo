package adhoc

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

func (b *bench) dials() int {
	b.inside.mu.Lock()
	defer b.inside.mu.Unlock()
	return len(b.inside.dials)
}

func TestOneTerminalForSeveralAgents(t *testing.T) {
	b := newBench(t, echo)
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })

	// The next free number starts one.
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("1 adhoc-one ◂") && p.sees("2 new agent") })
	p.types("7\x1b[50u") // 7 is nobody, then 2 as the kitty protocol has it: "72" would be one text
	eventually(t, "the second agent", func() bool { return p.sees("ready-command-agent-made-up") && p.sees("F3 agent 2 of 2") })
	p.types("to-two")
	eventually(t, "its keys", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "to-two") })
	b.cloud.do(func() {
		if one := b.cloud.agents["agent-adhoc-one"]; !one.Running || b.cloud.commands["agent-adhoc-one"] == "" {
			t.Error("the first agent does not run any more")
		}
		b.cloud.agents["agent-adhoc-one"].Activity = "WAITING"
	})

	// Back to the first one, which waits.
	p.types("\x1b[13~")
	eventually(t, "its state", func() bool { return p.sees("waits for you") })
	before := b.dials()
	p.types("1")
	eventually(t, "the first agent again", func() bool { return b.connectedAfter(before) })
	eventually(t, "its heading", func() bool { return p.sees("F3 agent 1 of 2") })

	// One that is stopped starts again.
	b.cloud.do(func() {
		b.cloud.agents["agent-made-up"].Running = false
		delete(b.cloud.commands, "agent-made-up")
	})
	p.types("\x1bOR")
	eventually(t, "the stopped one", func() bool { return p.sees("stopped") })
	before = b.dials()
	p.types("\x1b[50u") // 2, as the kitty protocol has it
	eventually(t, "the second agent again", func() bool { return b.connectedAfter(before) })

	// The one that is shown ends; the other one goes on.
	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("made-up has ended") })
	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
	}
	b.cloud.do(func() {
		if b.cloud.agents["agent-made-up"].Running || !b.cloud.agents["agent-adhoc-one"].Running {
			t.Error("the wrong agent is stopped")
		}
	})
	if box := b.docker.box(b.boxName("ws-7")); box == nil || !box.running {
		t.Error("the container is gone")
	}
}

// A restarted agent's keys must wait for its own socket to send a resize frame,
// even when dialing is slow and a prior socket sends an overlapping redraw
// during that window (qits-5857).
func TestRestartedAgentWaitsForOwnResize(t *testing.T) {
	b := newBench(t, echo)
	p := newPerson(t, b)
	prior, _, err := websocket.Dial(t.Context(), "ws://127.0.0.1:"+b.inside.port()+"/workspaces/container/7/terminal/commands/prior-redraw", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer local-token"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = prior.CloseNow() })
	_, _, _ = prior.Read(t.Context()) // drain echo's initial banner

	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })

	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("1 adhoc-one ◂") && p.sees("2 new agent") })
	p.types("\x1b[50u")
	eventually(t, "the second agent", func() bool { return p.sees("ready-command-agent-made-up") && p.sees("F3 agent 2 of 2") })

	p.types("\x1b[13~")
	eventually(t, "the list again", func() bool { return p.sees("1 adhoc-one") })
	before := b.dials()
	p.types("1")
	eventually(t, "the first agent again", func() bool { return b.connectedAfter(before) })
	eventually(t, "its heading", func() bool { return p.sees("F3 agent 1 of 2") })

	b.cloud.do(func() {
		b.cloud.agents["agent-made-up"].Running = false
		delete(b.cloud.commands, "agent-made-up")
	})
	prevAfterDial := afterDial
	afterDial = func() {
		// An overlapping resize from an earlier socket must not satisfy
		// connectedAfter while this connection has not stored r.socket yet.
		raw, _ := json.Marshal(map[string]any{"type": "resize", "cols": 80, "rows": 24, "viewer": "terminal"})
		_ = prior.Write(t.Context(), websocket.MessageText, raw)
		time.Sleep(50 * time.Millisecond)
	}
	t.Cleanup(func() { afterDial = prevAfterDial })

	p.types("\x1bOR")
	eventually(t, "the stopped one", func() bool { return p.sees("stopped") })
	before = b.dials()
	p.types("\x1b[50u")
	eventually(t, "the second agent again", func() bool { return b.connectedAfter(before) })

	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("made-up has ended") })
	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// The person closes qits right after an agent has ended: the platform hears of
// that end anyway, else it takes the agent for one that runs (qits-5453).
func TestAnEndIsToldAlthoughQitsCloses(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() { b.cloud.agents["a"] = &placed{ID: "a", Name: "adhoc-a", Workspace: "ws-7", Running: true} })
	ctx, closes := context.WithCancel(t.Context())
	closes()
	a := &agent{crew: newCrew(ctx, b.local(t))}
	a.crew.at, a.crew.w, a.crew.term = placed{ID: "a", Name: "adhoc-a"}, b.workspace(t, "ws-7", "l1"), &remote{}
	a.ended(ctx)
	a.crew.calls.Wait()
	b.cloud.do(func() {
		if b.cloud.agents["a"].Running {
			t.Error("the platform thinks that it runs")
		}
	})
}

func TestAnAgentThatCannotBeShown(t *testing.T) {
	b := newBench(t, echo)
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	b.cloud.do(func() { b.cloud.silent, b.cloud.problem = true, "no room" })
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("2 new agent") })
	p.types("2")
	eventually(t, "the reason", func() bool { return p.sees("It did not work") && p.sees("The agent does not start: no room") })
	p.types("nobody-gets-this")
	b.cloud.do(func() { b.cloud.silent, b.cloud.problem = false, "" })
	before := b.dials()
	p.types("\x1b[49u") // 1, in a form that does not join the text
	eventually(t, "the first agent again", func() bool { return b.connectedAfter(before) })
	eventually(t, "its heading", func() bool { return p.sees("F3 agent 1 of 2") })
	if strings.Contains(strings.Join(b.inside.data(), ""), "nobody") {
		t.Error("an agent got the keys of the pending screen")
	}
	p.types("still-one")
	eventually(t, "the keys of the first", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "still-one") })
	p.types("\x1bOS")
	eventually(t, "the workspaces", func() bool { return p.sees("q closes qits") })
	p.types("q")
	if err := <-done; err != nil || !strings.Contains(b.errs.String(), "adhoc-one keeps running") {
		t.Error(err, b.errs)
	}
}

// From the choice on, the person never sees the agent before.
func TestThePendingScreen(t *testing.T) {
	b := newBench(t, echo)
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	b.cloud.do(func() { b.cloud.silent = true })
	choose := func(key string) {
		p.forget()
		p.types("\x1bOR")
		eventually(t, "the list", func() bool { return (p.shows("2 new agent") || p.shows("2 made-up")) && p.shows("Delete removes it") })
		p.types(key)
	}
	choose("2")
	eventually(t, "the pending screen", func() bool { return p.sees("starts in workspace ws-7") && p.sees("F3 agent 2 of 2") })
	eventually(t, "its name", func() bool { return p.sees("made-up starts in workspace ws-7") && p.sees("The workspace prepares it") })
	p.types("lost-keys\x1bOP")

	// Back to the first one meanwhile: the new one goes on.
	before := b.dials()
	choose("1")
	eventually(t, "the first agent again", func() bool { return b.connectedAfter(before) })
	p.types("for-one")
	eventually(t, "its keys", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "for-one") })
	if strings.Contains(strings.Join(b.inside.data(), ""), "lost-keys") {
		t.Error("an agent got the keys of the pending screen")
	}
	b.cloud.do(func() {
		if n := len(b.cloud.agents); n != 2 {
			t.Error(n, "agents")
		}
		b.cloud.silent = false
	})
	before = b.dials()
	choose("2")
	eventually(t, "the second agent", func() bool { return b.dials() > before && p.sees("ready-command-agent-made-up") })
	p.types("\x1bOSq")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestThePictureOfThePendingScreen(t *testing.T) {
	now := time.Now()
	shows := &progress{out: nowhere{}, width: func() int { return 0 }, now: func() time.Time { return now }, others: -1, since: now}
	shows.reach(stageCheckout)
	shows.know([]string{"a/x", "b/y"})
	now = now.Add(3 * time.Second)
	shows.saw([]string{"git -C /workspace/base/a/x worktree add /workspace/agents/me/qits/a/x"}, "me", -1)
	p := &pending{title: pendingTitle(placed{Workspace: "ws-7"}), shows: shows}
	if got := p.picture(100, 20); !strings.Contains(got, "A new agent starts in workspace ws-7") || !strings.Contains(got, "Checking out the agent's files  [") || !strings.Contains(got, "3 s") {
		t.Errorf("%q", got)
	}
	shows.reach(stageClaude)
	if got := p.picture(100, 20); !strings.Contains(got, "Checkout: 3 s") || !strings.Contains(got, "Claude Code starts") {
		t.Errorf("%q", got)
	}
	p.fail(errGone)
	if got := p.picture(30, 3); strings.Count(got, "\r\n") != 2 || !strings.Contains(got, "It did not work") {
		t.Errorf("%q", got)
	}
	for want, one := range map[string]placed{"Opening far on laptop": {ID: "a", Name: "far", Platform: true, Host: "laptop"}, "Opening near": {ID: "a", Name: "near", Running: true}, "near starts again": {ID: "a", Name: "near"}} {
		if got := pendingTitle(one); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}

func TestTheListOfAgents(t *testing.T) {
	a := &agent{crew: &crew{w: &workspace{}, known: map[string]time.Time{}, at: placed{ID: "j"}}}
	var all []placed
	for _, id := range strings.Split("abcdefghijk", "") {
		all = append(all, placed{ID: id, Name: "adhoc-" + id, Running: true, Command: "c", Activity: "IDLE"})
	}
	all[1].Activity = "BUSY"
	a.gather(all[:9], true)
	if len(a.head.crew) != 11 || a.head.crew[9].id != "0 new agent" || a.head.crew[10].id != "· new agent (admin)" || a.head.crew[1].status != "working" || a.head.crew[0].status != "waits for you" || a.head.calls {
		t.Errorf("%+v", a.head.crew)
	}
	a.gather(all, true)
	if len(a.head.crew) != 11 || a.head.crew[9].id != "0 adhoc-j ◂" || a.head.crew[10].id != "· adhoc-k" || a.head.number != 10 {
		t.Errorf("%+v", a.head.crew)
	}
	// One that ends its turn out of sight is news, until it is shown.
	all[1].Activity, all[1].Waiting = "IDLE", time.Now()
	all[9].Waiting = time.Now() // the person sees that one
	a.gather(all, true)
	if !a.head.calls || a.head.crew[1].status != "new answer" || a.head.crew[9].status != "waits for you" || a.head.crew[0].status != "waits for you" {
		t.Errorf("%+v", a.head.crew)
	}
	// What needs the person is not hidden by it.
	all[1].Attention = "a question"
	a.gather(all, true)
	if one := a.head.crew[1]; one.status != "needs you" || !one.alarm || one.ended || !a.head.calls {
		t.Errorf("%+v", one)
	}
	all[1].Attention = ""
	delete(a.crew.known, "b")
	a.gather(all, true)
	if a.head.calls {
		t.Error("the person has seen it")
	}
	for key, want := range map[string]int{"1": 1, "9": 9, "0": 10, "\x1b[49u": 1, "\x1b[48u": 10, "a": 0, "12": 0, "\x1b[A": 0, "\r": 0, "": 0} {
		if got := digit([]byte(key)); got != want {
			t.Errorf("%q is %d, not %d", key, got, want)
		}
	}
	for raw, want := range map[string]string{"\x1bOR": "f3", "\x1b[13~": "f3", "\x1b[[C": "f3", "\x1bOS": "f4", "\x1b[14~": "f4", "\x1b[[D": "f4", "\x1b[S": "f4", "\x1b[1;1R": "", "\x1b[3;7R": "", "\x1b[13;2u": ""} {
		if got := keyOf([]byte(raw)); got != want {
			t.Errorf("%q is %q, not %q", raw, got, want)
		}
	}
}

// A message that cannot reach an agent with nothing to do is said in the
// heading and in the list (qits-4979).
func TestAMessageThatWaitsIsSaid(t *testing.T) {
	long := time.Now().Add(-time.Minute)
	for name, c := range map[string]struct {
		one  placed
		want bool
	}{
		"idle for long":  {placed{Unheard: true, Running: true, Waiting: long}, true},
		"works":          {placed{Unheard: true, Running: true}, false},
		"just finished":  {placed{Unheard: true, Running: true, Waiting: time.Now()}, false},
		"stopped":        {placed{Unheard: true, Waiting: long}, false},
		"nothing for it": {placed{Running: true, Waiting: long}, false},
	} {
		c.one.ID, c.one.Name, c.one.Command = "a", "adhoc-a", "c"
		a := &agent{crew: &crew{known: map[string]time.Time{}, at: c.one}}
		a.gather([]placed{c.one}, true)
		shown := strings.Contains(strings.Join(a.head.render(120, 30), ""), "message waits: send a prompt")
		if shown != c.want || a.head.crew[0].alarm != c.want {
			t.Errorf("%s: shown %v, %+v", name, shown, a.head.crew[0])
		}
	}
}

func TestDefaultHarnessIndexPrecedence(t *testing.T) {
	opts := []harnessOption{
		{ID: "AGY", Label: "Antigravity"},
		{ID: "CLAUDE", Label: "Claude Code"},
	}
	// 1. No agents anywhere -> first alphabetical option (index 0: Antigravity).
	empty := &crew{}
	if got := empty.defaultHarnessIndex(opts); got != 0 {
		t.Fatalf("empty crew: want 0 (Antigravity), got %d", got)
	}
	// 2. Reconnected to an existing Claude session (no agent created this session yet) -> Claude Code (index 1).
	reconnected := &crew{
		at:     placed{ID: "a1", Harness: "CLAUDE"},
		agents: []placed{{ID: "a1", Harness: "CLAUDE"}},
	}
	if got := reconnected.defaultHarnessIndex(opts); got != 1 {
		t.Fatalf("reconnected claude: want 1 (Claude Code), got %d", got)
	}
	// 3. After creating one with AGY in this session -> AGY (index 0) overrides the existing Claude session.
	reconnected.lastHarness = "AGY"
	if got := reconnected.defaultHarnessIndex(opts); got != 0 {
		t.Fatalf("last created AGY: want 0 (Antigravity), got %d", got)
	}
}

func TestHeadRendersHarnessSubmenuToTheRight(t *testing.T) {
	h := &head{
		name:   "adhoc-one",
		number: 1,
		agents: 1,
		open:   agentTile,
		crew: []entry{
			{id: "1 adhoc-one ◂", status: "waits for you"},
			{id: "2 new agent ›", text: "starts one with a checkout of its own"},
		},
		selected: 1,
		subKind:  subHarness,
		sub1: &subPane{
			anchor:   1,
			selected: 1,
			items: []subItem{
				{id: "AGY", label: "Antigravity"},
				{id: "CLAUDE", label: "Claude Code"},
			},
			hint: " ↑↓ choose harness · Enter or click starts it · ← or Esc back ",
		},
	}
	lines := h.render(100, 30)
	stripANSI := func(s string) string {
		var out strings.Builder
		for i := 0; i < len(s); {
			if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
				i += 2
				for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
					i++
				}
				if i < len(s) {
					i++
				}
				continue
			}
			out.WriteByte(s[i])
			i++
		}
		return out.String()
	}
	var plain []string
	for _, l := range lines {
		plain = append(plain, stripANSI(l))
	}
	joined := strings.Join(plain, "\n")
	for _, want := range []string{"2 new agent ›", "│   Antigravity", "│ ▸ Claude Code", "choose harness"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in rendered heading:\n%s", want, joined)
		}
	}
	// The first submenu row sits to the right of `2 new agent ›` on the same line.
	if !strings.Contains(plain[3], "2 new agent ›") || !strings.Contains(plain[3], "│   Antigravity") {
		t.Errorf("expected Antigravity to the right of `2 new agent ›`, got %q", plain[3])
	}
	// Click spots exist for both submenu options to the right of the left list.
	subSpots := 0
	for _, sp := range h.links {
		if sp.sub {
			subSpots++
		}
	}
	if subSpots != 2 {
		t.Errorf("want 2 submenu click spots, got %d", subSpots)
	}
}

func TestNewAgentHarnessSubmenuOpensToTheRightAndRemembersSelection(t *testing.T) {
	b := newBench(t, echo)
	b.cloud.do(func() {
		b.cloud.harnesses = []map[string]any{
			{"harness": "KIMI", "displayName": "Kimi Code"},
			{"harness": "CLAUDE", "displayName": "Claude Code"},
			{"harness": "AGY", "displayName": "Antigravity"},
		}
	})
	p := newPerson(t, b)
	mark := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.seen.Len()
	}
	seesSince := func(at int, text string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		all := p.seen.String()
		if at > len(all) {
			return false
		}
		return strings.Contains(all[at:], text)
	}
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })

	// Open F3 and pick `2 new agent`: submenu opens to the right, sorted alphabetically,
	// with Claude Code pre-selected because the reconnected session runs CLAUDE.
	p.types("\x1bOR")
	eventually(t, "new agent chevron", func() bool { return p.sees("2 new agent ›") })
	at := mark()
	p.types("2")
	eventually(t, "harness submenu opens with Claude Code selected", func() bool {
		return seesSince(at, "  Antigravity") && seesSince(at, "▸ Claude Code") && seesSince(at, "  Kimi Code") && seesSince(at, "choose harness")
	})

	// Left arrow closes only the submenu, keeping F3 open.
	at = mark()
	p.types("\x1b[D")
	eventually(t, "submenu closed", func() bool {
		return seesSince(at, "1–9, 0 or Enter shows the agent") && !seesSince(at, "▸ Claude Code")
	})

	// Right arrow on `2 new agent` re-opens the submenu, Up moves to Antigravity, Enter spawns AGY.
	at = mark()
	p.types("\x1b[C")
	eventually(t, "submenu reopened", func() bool { return seesSince(at, "▸ Claude Code") })
	at = mark()
	p.types("\x1b[A")
	eventually(t, "Antigravity selected", func() bool { return seesSince(at, "▸ Antigravity") })
	p.types("\r")
	eventually(t, "second agent running", func() bool { return p.sees("ready-command-agent-made-up") && p.sees("F3 agent 2 of 2") })

	b.cloud.do(func() {
		if len(b.cloud.created) < 2 || b.cloud.created[1] != "AGY" {
			t.Errorf("want second created harness AGY, got %v", b.cloud.created)
		}
	})

	// Next time we open `new agent` in this session, Antigravity is auto-selected!
	at = mark()
	p.types("\x1bOR")
	eventually(t, "third slot", func() bool { return seesSince(at, "3 new agent ›") })
	at = mark()
	p.types("3")
	eventually(t, "Antigravity auto-selected", func() bool { return seesSince(at, "▸ Antigravity") })
	at = mark()
	p.types("\x1b") // closes submenu
	eventually(t, "submenu closed by Esc", func() bool {
		return seesSince(at, "1–9, 0 or Enter shows the agent") && !seesSince(at, "▸ Antigravity")
	})
	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestParseQuotasAndSuffix(t *testing.T) {
	// Wednesday 2026-12-30 14:00 +01:00 (CET).
	cet := time.FixedZone("CET", 3600)
	now := time.Date(2026, 12, 30, 14, 0, 0, 0, cet)
	raw := `{
		"quotas": [
			{"harness": "CLAUDE", "group": null, "window": "FIVE_HOUR", "usedPercent": 42.6, "resetsAt": "2026-12-30T18:30:00+01:00", "reportedAt": "2026-12-30T13:55:00+01:00"},
			{"harness": "CLAUDE", "group": null, "window": "WEEKLY", "usedPercent": 97.1, "resetsAt": "2027-01-03T12:00:00+01:00", "reportedAt": "2026-12-30T13:55:00+01:00"},
			{"harness": "AGY", "group": "gemini", "window": "FIVE_HOUR", "usedPercent": 12, "resetsAt": "2026-12-30T15:15:00+01:00", "reportedAt": "2026-12-30T13:50:00+01:00"},
			{"harness": "AGY", "group": "gemini", "window": "WEEKLY", "usedPercent": 28, "resetsAt": "2026-12-30T22:30:00+01:00", "reportedAt": "2026-12-30T13:50:00+01:00"},
			{"harness": "AGY", "group": "3p", "window": "FIVE_HOUR", "usedPercent": 88, "resetsAt": "2026-12-30T18:00:00+01:00", "reportedAt": "2026-12-30T13:50:00+01:00"},
			{"harness": "AGY", "group": "3p", "window": "WEEKLY", "usedPercent": 91, "resetsAt": "2027-01-02T12:00:00+01:00", "reportedAt": "2026-12-30T13:50:00+01:00"},
			{"harness": "KIMI", "group": null, "window": "FIVE_HOUR", "usedPercent": 50, "resetsAt": "2026-12-30T13:00:00+01:00", "reportedAt": "2026-12-30T10:00:00+01:00"},
			{"harness": "KIMI", "group": null, "window": "WEEKLY", "usedPercent": 15, "resetsAt": null, "reportedAt": "2026-12-29T14:00:00+01:00"}
		],
		"harnesses": [
			{"harness": "CLAUDE", "group": null},
			{"harness": "AGY", "group": "gemini"}
		]
	}`
	val, err := answer.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	got := parseQuotas(val, now)
	// CLAUDE: 4h30m left on 5H, weekly reset on Sunday (>12h away) -> "sun".
	if s := got["CLAUDE"].suffix(now); s != " (4:30h 43% / sun 97%)" {
		t.Errorf("CLAUDE suffix: want %q, got %q", " (4:30h 43% / sun 97%)", s)
	}
	// AGY (prefers gemini group): 1h15m left on 5H, weekly reset at 22:30 (8h30m <= 12h away) -> "22:30".
	if s := got["AGY"].suffix(now); s != " (1:15h 12% / 22:30 28%)" {
		t.Errorf("AGY suffix (prefers gemini group, weekly <=12h): want %q, got %q", " (1:15h 12% / 22:30 28%)", s)
	}
	// KIMI: 5H expired, weekly has no resetsAt (falls back to "W").
	if s := got["KIMI"].suffix(now); s != " (W 15%)" {
		t.Errorf("KIMI suffix (5H expired, W active without resetsAt): want %q, got %q", " (W 15%)", s)
	}
	if s := (harnessQuota{}).suffix(now); s != "" {
		t.Errorf("empty quota suffix: want empty, got %q", s)
	}
}

func TestHeadRendersNestedAgentActionAndTransitionSubmenus(t *testing.T) {
	stripANSI := func(s string) string {
		var out strings.Builder
		for i := 0; i < len(s); {
			if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
				i += 2
				for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
					i++
				}
				if i < len(s) {
					i++
				}
				continue
			}
			out.WriteByte(s[i])
			i++
		}
		return out.String()
	}
	h := &head{
		name:   "adhoc-one",
		number: 1,
		agents: 1,
		open:   agentTile,
		crew: []entry{
			{id: "1 adhoc-one ◂", status: "working"},
			{id: "2 new agent ›", text: "starts one with a checkout of its own"},
		},
		selected: 0,
		subKind:  subActions,
		sub1: &subPane{
			anchor:   0,
			selected: 0,
			items: []subItem{
				{id: "transition", label: "Transition ›"},
				{id: "delete", label: "Delete ›"},
			},
			hint: " ↑↓ choose action · → or Enter opens it · ← or Esc back ",
		},
		sub2Kind: sub2Transition,
		sub2: &subPane{
			anchor:   0,
			selected: 0,
			items: []subItem{
				{id: "harness:AGY", label: "Antigravity (3:00h 12% / sun 28%)", baseLabel: "Antigravity", desc: "Switch coding-agent harness to Antigravity"},
				{id: "bearer:ADMIN", label: "Admin", baseLabel: "Admin", desc: "Switch bearer permissions to Admin"},
			},
			hint: " ↑↓ choose target · Enter or click transitions it · ← or Esc back ",
		},
	}
	lines := h.render(120, 30)
	var plain []string
	for _, l := range lines {
		plain = append(plain, stripANSI(l))
	}
	joined := strings.Join(plain, "\n")
	for _, want := range []string{"1 adhoc-one ◂", "│ ▸ Transition ›", "│   Delete ›", "│ ▸ Antigravity (3:00h 12% / sun 28%)", "│   Admin", "Switch coding-agent harness to Antigravity"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in rendered heading:\n%s", want, joined)
		}
	}
	// Moving down switches the hint bar to the highlighted target's description.
	h.move(1)
	plain = nil
	for _, l := range h.render(120, 30) {
		plain = append(plain, stripANSI(l))
	}
	if !strings.Contains(strings.Join(plain, "\n"), "Switch bearer permissions to Admin") {
		t.Errorf("expected bearer description in hint bar:\n%s", strings.Join(plain, "\n"))
	}
	level1, level2 := 0, 0
	for _, sp := range h.links {
		if sp.sub && sp.subLevel == 1 {
			level1++
		}
		if sp.sub && sp.subLevel == 2 {
			level2++
		}
	}
	if level1 != 2 || level2 != 2 {
		t.Errorf("want 2 level-1 and 2 level-2 submenu spots, got %d and %d", level1, level2)
	}
}

func TestF3AgentMenuTransitionCancelDeleteAndQuotas(t *testing.T) {
	b := newBench(t, echo)
	now := time.Now()
	reset5h := now.Add(3*time.Hour + 30*time.Minute + 15*time.Second)
	resetWFar := now.Add(72 * time.Hour)
	resetWNear := now.Add(6 * time.Hour)
	wantClaudeW := strings.ToLower(resetWFar.Format("Mon"))
	wantAgyW := resetWNear.Format("15:04")
	future5h := reset5h.UTC().Format(time.RFC3339)
	futureWFar := resetWFar.UTC().Format(time.RFC3339)
	futureWNear := resetWNear.UTC().Format(time.RFC3339)
	b.cloud.do(func() {
		b.cloud.harnesses = []map[string]any{
			{"harness": "KIMI", "displayName": "Kimi Code"},
			{"harness": "CLAUDE", "displayName": "Claude Code"},
			{"harness": "AGY", "displayName": "Antigravity"},
		}
		b.cloud.quotas = []map[string]any{
			{"harness": "CLAUDE", "group": nil, "window": "FIVE_HOUR", "usedPercent": 64, "resetsAt": future5h, "reportedAt": now.UTC().Format(time.RFC3339)},
			{"harness": "CLAUDE", "group": nil, "window": "WEEKLY", "usedPercent": 97, "resetsAt": futureWFar, "reportedAt": now.UTC().Format(time.RFC3339)},
			{"harness": "AGY", "group": "gemini", "window": "FIVE_HOUR", "usedPercent": 12, "resetsAt": future5h, "reportedAt": now.UTC().Format(time.RFC3339)},
			{"harness": "AGY", "group": "gemini", "window": "WEEKLY", "usedPercent": 28, "resetsAt": futureWNear, "reportedAt": now.UTC().Format(time.RFC3339)},
			{"harness": "AGY", "group": "3p", "window": "FIVE_HOUR", "usedPercent": 80, "resetsAt": future5h, "reportedAt": now.UTC().Format(time.RFC3339)},
			{"harness": "AGY", "group": "3p", "window": "WEEKLY", "usedPercent": 90, "resetsAt": futureWFar, "reportedAt": now.UTC().Format(time.RFC3339)},
		}
		b.cloud.quotaHarnesses = []map[string]any{
			{"harness": "CLAUDE", "group": nil},
			{"harness": "AGY", "group": "gemini"},
		}
	})
	p := newPerson(t, b)
	mark := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.seen.Len()
	}
	seesSince := func(at int, text string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		all := p.seen.String()
		if at > len(all) {
			return false
		}
		return strings.Contains(all[at:], text)
	}
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })

	// 1. Open F3 and check that `new agent` harness picker shows reset-time quota suffixes.
	p.types("\x1bOR")
	eventually(t, "new agent chevron", func() bool { return p.sees("2 new agent ›") })
	at := mark()
	p.types("\x1b[B\x1b[C") // down to `2 new agent ›`, right arrow to open harness picker
	eventually(t, "create harness submenu shows quotas", func() bool {
		return seesSince(at, "Antigravity (3:30h 12% / "+wantAgyW+" 28%)") &&
			seesSince(at, "Claude Code (3:30h 64% / "+wantClaudeW+" 97%)") &&
			seesSince(at, "Kimi Code")
	})

	// 2. Step back to F3 list, highlight `1 adhoc-one`, press right arrow -> action submenu.
	at = mark()
	p.types("\x1b[D\x1b[A\x1b[C") // left (close sub), up (to 1 adhoc-one), right (open agent actions)
	eventually(t, "agent action submenu opens", func() bool {
		return seesSince(at, "▸ Transition ›") && seesSince(at, "  Delete ›") && seesSince(at, "choose action")
	})

	// 3. Press right arrow on `Transition ›` -> backend targets (harnesses with quotas + bearer Admin).
	at = mark()
	p.types("\x1b[C")
	eventually(t, "transition targets fetched from backend", func() bool {
		return seesSince(at, "▸ Antigravity (3:30h 12% / "+wantAgyW+" 28%)") &&
			seesSince(at, "  Kimi Code") &&
			seesSince(at, "  Admin") &&
			seesSince(at, "Switch coding-agent harness to Antigravity") &&
			!seesSince(at, "Claude Code")
	})

	// 4. Esc steps back only one level (to agent actions); right arrow opens transition targets again; Enter transitions to harness:AGY.
	at = mark()
	p.types("\x1b")
	eventually(t, "Esc returns to agent actions", func() bool {
		return seesSince(at, "choose action") && seesSince(at, "▸ Transition ›")
	})
	at = mark()
	p.types("\x1b[C")
	eventually(t, "transition targets loaded again", func() bool {
		return seesSince(at, "▸ Antigravity (3:30h 12% / "+wantAgyW+" 28%)")
	})
	at = mark()
	p.types("\r")
	eventually(t, "transition started", func() bool {
		return seesSince(at, "adhoc-one transitions to Antigravity (handover)")
	})
	b.cloud.do(func() {
		tr := b.cloud.agents["agent-adhoc-one"].Transition
		if tr == nil || tr.Status != "HANDOVER" || tr.TargetID != "harness:AGY" || tr.TargetLabel != "Antigravity" || tr.TargetHarness != "AGY" {
			t.Errorf("want HANDOVER -> harness:AGY (Antigravity), got %+v", tr)
		}
	})

	// 5. Reopen F3: agent shows transitioning state, right arrow offers Cancel transition, Enter cancels it.
	at = mark()
	p.types("\x1bOR")
	eventually(t, "F3 shows transitioning state", func() bool {
		return seesSince(at, "transitioning to Antigravity (handover)")
	})
	at = mark()
	p.types("\x1b[C")
	eventually(t, "Cancel transition shown in submenu", func() bool {
		return seesSince(at, "▸ Cancel transition") && seesSince(at, "  Delete ›")
	})
	at = mark()
	p.types("\r")
	eventually(t, "transition cancelled", func() bool {
		return seesSince(at, "transition cancelled for adhoc-one")
	})
	b.cloud.do(func() {
		tr := b.cloud.agents["agent-adhoc-one"].Transition
		if tr == nil || tr.Status != "CANCELLED" {
			t.Errorf("want CANCELLED, got %+v", tr)
		}
	})

	// 6. From F3 action submenu, pressing right arrow on Delete › opens the delete confirmation submenu.
	at = mark()
	p.types("\x1b[C\x1b[B\x1b[C") // right -> down to Delete › -> right
	eventually(t, "delete confirmation submenu opens", func() bool {
		return seesSince(at, "▸ Remove") && seesSince(at, "  Stop only") && seesSince(at, "  Cancel")
	})
	at = mark()
	p.types("\x1b[D") // left steps back from delete submenu to agent actions
	eventually(t, "left returns to agent actions", func() bool {
		return seesSince(at, "choose action")
	})
	p.types("q") // close qits
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestF3TransitionBearerOnlyEmptyErrorAndStaleResponses(t *testing.T) {
	// 1. Bearer-only target is reachable even when no alternate harnesses exist.
	b := newBench(t, echo)
	b.cloud.do(func() {
		b.cloud.harnesses = []map[string]any{
			{"harness": "CLAUDE", "displayName": "Claude Code"},
		}
	})
	p := newPerson(t, b)
	mark := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.seen.Len()
	}
	seesSince := func(at int, text string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		all := p.seen.String()
		if at > len(all) {
			return false
		}
		return strings.Contains(all[at:], text)
	}
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })

	// Open F3 -> right on agent -> Transition › offered despite zero alternate harnesses -> opens bearer:ADMIN.
	p.types("\x1bOR")
	eventually(t, "F3 list", func() bool { return p.sees("1 adhoc-one ◂") })
	at := mark()
	p.types("\x1b[C")
	eventually(t, "Transition offered without alternate harnesses", func() bool {
		return seesSince(at, "▸ Transition ›")
	})
	at = mark()
	p.types("\x1b[C")
	eventually(t, "bearer Admin target loaded", func() bool {
		return seesSince(at, "▸ Admin") && seesSince(at, "Switch bearer permissions to Admin")
	})
	at = mark()
	p.types("\r")
	eventually(t, "bearer transition started", func() bool {
		return seesSince(at, "adhoc-one transitions to Admin (handover)")
	})
	b.cloud.do(func() {
		tr := b.cloud.agents["agent-adhoc-one"].Transition
		if tr == nil || tr.Status != "HANDOVER" || tr.TargetID != "bearer:ADMIN" || tr.TargetLabel != "Admin" || tr.TargetKind != "BEARER" || tr.TargetAdmin == nil || !*tr.TargetAdmin {
			t.Errorf("want HANDOVER -> bearer:ADMIN (Admin), got %+v", tr)
		}
	})
	// Reopen F3 and verify bearer target label renders in status text.
	at = mark()
	p.types("\x1bOR")
	eventually(t, "F3 shows bearer target label", func() bool {
		return seesSince(at, "transitioning to Admin (handover)")
	})
	// Cancel transition so we can test empty and error states.
	at = mark()
	p.types("\x1b[C\r")
	eventually(t, "cancelled", func() bool { return seesSince(at, "transition cancelled for adhoc-one") })

	// 2. Empty target list renders non-selectable info row.
	b.cloud.do(func() {
		b.cloud.onTargets = func(*placed) ([]map[string]any, int, string) {
			return []map[string]any{}, 200, ""
		}
	})
	at = mark()
	p.types("\x1b[C\x1b[C")
	eventually(t, "empty targets info row", func() bool {
		return seesSince(at, "No transition targets available") && seesSince(at, "← or Esc back")
	})
	p.types("\r") // Enter on info row is a no-op
	b.cloud.do(func() {
		if tr := b.cloud.agents["agent-adhoc-one"].Transition; tr != nil && tr.Status == "HANDOVER" {
			t.Errorf("Enter on empty info row must not start a transition: %+v", tr)
		}
	})

	// 3. Backend error renders non-selectable warning row.
	b.cloud.do(func() {
		b.cloud.onTargets = func(*placed) ([]map[string]any, int, string) {
			return nil, 503, "workspaces target discovery unavailable"
		}
	})
	at = mark()
	p.types("\x1b[D\x1b[C") // back to actions, reopen Transition ›
	eventually(t, "error warning row", func() bool {
		return seesSince(at, "HTTP 503:") && seesSince(at, "workspaces target discovery") && seesSince(at, "unavailable") && seesSince(at, "← or Esc back")
	})

	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestStaleTransitionTargetsAndRefreshSubmenu(t *testing.T) {
	now := time.Now()
	c := newCrew(t.Context(), nil)
	c.at = placed{ID: "a1", Name: "adhoc-one", Workspace: "ws-7", Harness: "CLAUDE", Running: true}
	c.agents = []placed{
		c.at,
		{ID: "a2", Name: "adhoc-two", Workspace: "ws-7", Harness: "AGY", Running: true},
	}
	c.quotas = map[string]harnessQuota{
		"AGY": {FiveHour: &quotaWindow{Percent: 25, ExpiresAt: now.Add(time.Hour)}},
	}
	a := &agent{crew: c}
	a.head.open = agentTile
	a.openAgentMenu(0)
	a.openTransitionMenu(t.Context())
	if a.head.sub2 == nil || len(a.head.sub2.items) != 1 || !a.head.sub2.items[0].info || a.head.sub2.items[0].label != "Loading targets …" {
		t.Fatalf("expected initial loading row, got %+v", a.head.sub2)
	}
	firstSeq := c.targetSeq

	// Close and reopen: seq advances, so firstSeq's response must be discarded.
	a.head.closeSub2()
	a.openTransitionMenu(t.Context())
	secondSeq := c.targetSeq
	a.onTransitionTargets(transitionTargetsResult{
		agentID: "a1",
		seq:     firstSeq,
		targets: []transitionTarget{{ID: "harness:STALE", Label: "Stale", Kind: "HARNESS"}},
	})
	if a.head.sub2.items[0].label != "Loading targets …" {
		t.Fatalf("stale seq response should have been discarded, got %+v", a.head.sub2.items)
	}

	// Wrong agentID response must also be discarded.
	a.onTransitionTargets(transitionTargetsResult{
		agentID: "a2",
		seq:     secondSeq,
		targets: []transitionTarget{{ID: "harness:WRONG", Label: "Wrong", Kind: "HARNESS"}},
	})
	if a.head.sub2.items[0].label != "Loading targets …" {
		t.Fatalf("wrong agentID response should have been discarded, got %+v", a.head.sub2.items)
	}

	// Matching response populates backend targets in order with HARNESS quota suffix.
	a.onTransitionTargets(transitionTargetsResult{
		agentID: "a1",
		seq:     secondSeq,
		targets: []transitionTarget{
			{ID: "harness:AGY", Label: "Antigravity", Kind: "HARNESS", Description: "Switch to Antigravity"},
			{ID: "bearer:ADMIN", Label: "Admin", Kind: "BEARER", Description: "Switch to Admin"},
		},
	})
	if len(a.head.sub2.items) != 2 || a.head.sub2.items[0].id != "harness:AGY" || !strings.Contains(a.head.sub2.items[0].label, "Antigravity (5H 25%)") || a.head.sub2.items[1].id != "bearer:ADMIN" {
		t.Fatalf("unexpected targets after load: %+v", a.head.sub2.items)
	}

	// Select bearer:ADMIN, then refresh quotas and call refreshSubmenu: selection preserved by id & quota suffix updated!
	a.head.sub2.selected = 1
	c.quotas["AGY"] = harnessQuota{FiveHour: &quotaWindow{Percent: 80, ExpiresAt: now.Add(time.Hour)}}
	a.refreshSubmenu()
	if a.head.sub2 == nil || len(a.head.sub2.items) != 2 || a.head.sub2.selected != 1 || a.head.sub2.items[1].id != "bearer:ADMIN" || !strings.Contains(a.head.sub2.items[0].label, "Antigravity (5H 80%)") {
		t.Fatalf("refreshSubmenu did not preserve targets/selection or update quota: %+v", a.head.sub2)
	}

	// When agent starts REPLACING (transition disappears from actions), refreshSubmenu closes sub2.
	c.agents[0].Transition = &agentTransition{Status: "REPLACING", TargetLabel: "Admin"}
	a.gather(c.agents, false)
	if a.head.sub2 != nil {
		t.Fatalf("expected sub2 closed when transition disappears, got %+v", a.head.sub2)
	}
	if !strings.Contains(a.head.crew[0].text, "replacing with Admin") {
		t.Errorf("expected F3 list to render replacing with Admin, got %q", a.head.crew[0].text)
	}
}

func TestActionsForPlatformAgents(t *testing.T) {
	c := &crew{}
	ids := func(items []subItem) []string {
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = it.id
		}
		return out
	}

	// Running platform agent (worker, desk, refiner): offers Transition ›, omits Delete ›.
	for _, one := range []placed{
		{ID: "w1", Name: "qits-9", Platform: true, Running: true},
		{ID: "d1", Name: "desk", Platform: true, Running: true},
		{ID: "r1", Name: "refiner", Platform: true, Running: true},
	} {
		got := ids(c.actionsFor(one))
		if len(got) != 1 || got[0] != "transition" {
			t.Errorf("%s: actionsFor = %v, want [transition]", one.Name, got)
		}
	}

	// Platform agent in HANDOVER: offers Cancel transition, omits Delete ›.
	handover := placed{
		ID:         "w1",
		Name:       "qits-9",
		Platform:   true,
		Running:    true,
		Transition: &agentTransition{Status: "HANDOVER", TargetID: "harness:AGY", TargetLabel: "Antigravity"},
	}
	if got := ids(c.actionsFor(handover)); len(got) != 1 || got[0] != "cancel-transition" {
		t.Errorf("platform HANDOVER: actionsFor = %v, want [cancel-transition]", got)
	}

	// Platform agent in REPLACING or stopped: no actions offered (no Delete ›).
	replacing := placed{
		ID:         "w1",
		Name:       "qits-9",
		Platform:   true,
		Running:    true,
		Transition: &agentTransition{Status: "REPLACING"},
	}
	if got := c.actionsFor(replacing); len(got) != 0 {
		t.Errorf("platform REPLACING: actionsFor = %v, want empty", got)
	}
	stopped := placed{ID: "w1", Name: "qits-9", Platform: true, Running: false}
	if got := c.actionsFor(stopped); len(got) != 0 {
		t.Errorf("platform stopped: actionsFor = %v, want empty", got)
	}

	// Ad-hoc agent still offers both Transition › / Cancel transition AND Delete ›.
	adhocRunning := placed{ID: "a1", Name: "adhoc-one", Platform: false, Running: true}
	if got := ids(c.actionsFor(adhocRunning)); len(got) != 2 || got[0] != "transition" || got[1] != "delete" {
		t.Errorf("adhoc running: actionsFor = %v, want [transition delete]", got)
	}
	adhocHandover := placed{
		ID:         "a1",
		Name:       "adhoc-one",
		Platform:   false,
		Running:    true,
		Transition: &agentTransition{Status: "HANDOVER"},
	}
	if got := ids(c.actionsFor(adhocHandover)); len(got) != 2 || got[0] != "cancel-transition" || got[1] != "delete" {
		t.Errorf("adhoc HANDOVER: actionsFor = %v, want [cancel-transition delete]", got)
	}
}
