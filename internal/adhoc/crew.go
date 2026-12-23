package adhoc

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

const (
	mostAgents = 10 // as many as there are digits
	lookEvery  = 10 * time.Second
)

// crew is the agents of the workspace, one of which the terminal shows. The
// others run on: their harnesses are in the container, and qits-workspaces
// tells them the news. Only the loop of the agent touches it.
type crew struct {
	ctx   context.Context // of the terminals
	l     *local
	w     *workspace
	at    placed // the one that is shown
	term  *remote
	leave context.CancelFunc // ends term

	agents  []placed             // the oldest first
	known   map[string]time.Time // since when a hidden one waits, as of when it was hidden
	looks   chan []placed
	looking bool
	looked  time.Time

	opens   chan opened
	try     int // the newest choice
	opening bool
}

// opened is the answer to a choice.
type opened struct {
	try int
	at  placed
	err error
}

func newCrew(ctx context.Context, l *local, w *workspace) *crew {
	return &crew{known: map[string]time.Time{}, ctx: ctx, l: l, w: w, looks: make(chan []placed, 1), opens: make(chan opened, mostAgents)}
}

func (c *crew) found() <-chan []placed {
	if c == nil {
		return nil
	}
	return c.looks
}

func (c *crew) opened() <-chan opened {
	if c == nil {
		return nil
	}
	return c.opens
}

// look asks who is there and what they do.
func (c *crew) look(ctx context.Context) {
	if c == nil || c.looking {
		return
	}
	c.looking, c.looked = true, time.Now()
	go func(before []placed) {
		all, err := c.l.all.list(ctx)
		if err != nil {
			c.looks <- before
			return
		}
		all = slices.DeleteFunc(all, func(one placed) bool { return one.Workspace != c.w.id })
		slices.SortStableFunc(all, func(a, b placed) int {
			if n := a.Created.Compare(b.Created); n != 0 {
				return n
			}
			return strings.Compare(a.ID, b.ID)
		})
		c.looks <- all
	}(c.agents)
}

// ready makes sure that the agent runs. One without an id is new.
func (c *crew) ready(ctx context.Context, want placed, project string) (placed, error) {
	var at placed
	var err error
	if want.ID == "" {
		at, err = c.l.all.create(ctx, wanted{Project: project, Workspace: c.w.id})
	} else {
		at, err = c.l.all.start(ctx, want.ID)
	}
	if err != nil {
		return at, err
	}
	if at.Lease != c.w.lease.id {
		return at, failure.Failedf("Workspace %s starts anew. Detach with F4 and restore the agent.", c.w.id)
	}
	at.Command, err = c.w.waitFor(ctx, c.l.all, at.ID, func(string) {})
	return at, err
}

// turn shows this agent, which runs. The loop begins anew after it.
func (a *agent) turn(at placed) {
	c := a.crew
	if c.leave != nil {
		c.leave()
	}
	a.source.name = at.Name
	a.save, a.record = c.l.record(at, a.source)
	a.head = head{name: at.Name, landing: a.head.landing, login: a.head.login, number: a.head.number}
	a.owner = false
	c.at, c.opening = at, false
	delete(c.known, at.ID)
	a.gather(c.agents, false)
	a.head.render(a.width, a.height)
	var ctx context.Context
	ctx, c.leave = context.WithCancel(c.ctx)
	c.term = attachTo(ctx, c.w, at.ID, at.Command, a.width, a.height-a.head.height)
	a.term = c.term
}

// unheard says that a message cannot reach the agent, although it has nothing
// to do: the workspace never types into a prompt that may hold the person's own
// text, or into a menu.
func (one placed) unheard() bool {
	return one.Unheard && one.Running && !one.Waiting.IsZero() && time.Since(one.Waiting) > 15*time.Second
}

// gather puts the agents into the heading. now says that it is their state now.
func (a *agent) gather(all []placed, now bool) {
	c := a.crew
	c.agents = all
	a.head.crew, a.head.calls, a.head.agents = nil, false, len(all)
	for i, one := range all {
		e := entry{id: numbered(i) + " " + one.Name, status: "starting", text: strings.Join(one.Work, " · ")}
		switch {
		case one.Problem != "":
			e.status, e.text, e.alarm = "does not start", one.Problem, true
		case !one.Running:
			e.status = "stopped"
		case one.Activity == "BUSY":
			e.status = "working"
		case one.Command != "":
			e.status = "waits for you"
		}
		if one.unheard() && one.Problem == "" {
			e.status, e.alarm = "a message waits", true
		}
		if one.ID == c.at.ID {
			a.head.number, a.head.unheard = i+1, one.unheard()
			e.id += " ◂"
		} else if since, known := c.known[one.ID]; !known {
			if now {
				c.known[one.ID] = one.Waiting
			}
		} else if one.Running && !one.Waiting.IsZero() && !one.Waiting.Equal(since) {
			a.head.calls = true
			e.status, e.ended = "finished", true
		}
		a.head.crew = append(a.head.crew, e)
	}
	if n := len(all); n > 0 && n < mostAgents {
		a.head.crew = append(a.head.crew, entry{id: numbered(n) + " new agent", text: "starts one with a checkout of its own"})
	}
}

// numbered is the key of an agent: 0 is the tenth.
func numbered(i int) string {
	if i >= mostAgents {
		return "·"
	}
	return strconv.Itoa((i + 1) % mostAgents)
}

// digit is the number that a key stands for, 10 for 0; or 0 when it is none.
func digit(raw []byte) int {
	text := string(raw)
	if code, ok := strings.CutPrefix(text, "\x1b["); ok { // the kitty protocol
		n, _ := strconv.Atoi(strings.TrimSuffix(code, "u"))
		text = string(rune(n))
	}
	if len(text) != 1 || text[0] < '0' || text[0] > '9' {
		return 0
	}
	if text == "0" {
		return mostAgents
	}
	return int(text[0] - '0')
}

// showCrew opens the list of the agents, or closes it.
func (a *agent) showCrew(ctx context.Context) {
	a.head.toggle(agentTile, true)
	if a.head.open == agentTile {
		a.head.selected = max(0, a.head.number-1)
		a.crew.look(ctx)
	}
}

// pick shows the agent of a line in the list, and starts it if it does not run.
func (a *agent) pick(ctx context.Context, line int) {
	c := a.crew
	if line >= len(a.head.crew) {
		return
	}
	a.head.open, a.head.focused = noTile, false
	c.try++
	c.opening, a.head.news = false, ""
	var want placed
	if line < len(c.agents) {
		want = c.agents[line]
	}
	if want.ID == c.at.ID {
		return
	}
	try, project := c.try, a.source.project
	if want.Running && want.Command != "" && want.Lease == c.w.lease.id {
		c.opens <- opened{try, want, nil}
		return
	}
	c.opening, a.head.news = true, fmt.Sprintf("starting agent %d … ", line+1)
	go func() {
		at, err := c.ready(ctx, want, project)
		select {
		case c.opens <- opened{try, at, err}:
		case <-ctx.Done():
		}
	}()
}
