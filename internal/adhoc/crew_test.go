package adhoc

import (
	"strings"
	"testing"
	"time"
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
	p.types("7")                      // nobody
	time.Sleep(50 * time.Millisecond) // else both numbers are one text
	p.types("2")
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
	eventually(t, "the first agent again", func() bool { return b.dials() > before })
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
	eventually(t, "the second agent again", func() bool { return b.dials() > before })
	time.Sleep(50 * time.Millisecond)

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
	if box := b.docker.box("qits-adhoc-ws-7"); box == nil || !box.running {
		t.Error("the container is gone")
	}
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
	time.Sleep(50 * time.Millisecond)
	b.cloud.do(func() { b.cloud.silent, b.cloud.problem = false, "" })
	before := b.dials()
	p.types("1")
	eventually(t, "the first agent again", func() bool { return b.dials() > before })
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
		p.types("\x1bOR")
		eventually(t, "the list", func() bool { return p.sees("2 ") && p.sees("Delete ends it") })
		time.Sleep(50 * time.Millisecond)
		p.types(key)
	}
	choose("2")
	eventually(t, "the pending screen", func() bool { return p.sees("starts in workspace ws-7") && p.sees("F3 agent 2 of 2") })
	eventually(t, "its name", func() bool { return p.sees("made-up starts in workspace ws-7") && p.sees("The workspace prepares it") })
	p.types("lost-keys\x1bOP")
	time.Sleep(50 * time.Millisecond)

	// Back to the first one meanwhile: the new one goes on.
	before := b.dials()
	choose("1")
	eventually(t, "the first agent again", func() bool { return b.dials() > before })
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
	p.types("\x1bOS")
	time.Sleep(50 * time.Millisecond)
	p.types("q")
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
	if a.head.crew[9].id != "0 new agent" || a.head.crew[1].status != "working" || a.head.crew[0].status != "waits for you" || a.head.calls {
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
