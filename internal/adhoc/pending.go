package adhoc

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// pending is what the person sees from the choice of an agent until its
// terminal is there: never the agent before. It is a terminal that takes no
// keys. The loop draws it; the start says from elsewhere how far it is.
type pending struct {
	idle
	title string

	mu     sync.Mutex
	step   string
	since  time.Time
	shows  *progress // once the container works on it
	at     placed    // a new agent, as soon as it has a name
	failed string
}

// pendingTitle says what the choice does.
func pendingTitle(want placed) string {
	switch {
	case want.ID == "":
		return "A new agent starts in workspace " + want.Workspace
	case want.Platform:
		return "Opening " + want.Name + " on " + cmp.Or(machine(want.Host), "the platform")
	case want.Running:
		return "Opening " + want.Name
	}
	return want.Name + " starts again"
}

// says is what happens now.
func (p *pending) says(step string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.step, p.since = step, time.Now()
}

// watch shows what the container does for the agent. The end stops that.
func (p *pending) watch(ctx context.Context, w *workspace, agent string) (shows *progress, end func()) {
	shows = progressOn(nowhere{})
	ctx, end = context.WithCancel(ctx)
	if p != nil {
		p.mu.Lock()
		p.shows = shows
		p.mu.Unlock()
		go w.showStart(ctx, shows, agent)
	}
	return shows, end
}

// nowhere takes what a progress would print.
type nowhere struct{}

func (nowhere) Write(raw []byte) (int, error) { return len(raw), nil }

func (p *pending) made(at placed) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.at = at
}

func (p *pending) agent() placed {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.at
}

func (p *pending) fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failed = safetext.Line(err.Error())
}

// picture is the screen below the heading.
func (p *pending) picture(width, height int) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var lines []string
	add := func(style, text string) {
		line := &strip{width: width}
		line.put(style, "  "+text)
		lines = append(lines, line.out.String()+reset)
	}
	add("", "")
	switch {
	case p.failed != "":
		add("\x1b[1m"+red, "It did not work: "+p.title)
		add("", "")
		for _, line := range wrapped(p.failed, max(10, width-4)) {
			add("", line)
		}
		add("", "")
		add(faint, "Choose in the list above. The same choice tries again.")
	default:
		title := p.title
		if p.at.Name != "" {
			title = p.at.Name + " starts in workspace " + p.at.Workspace
		}
		add("\x1b[1m", title)
		add("", "")
		now := ""
		if p.step != "" {
			now = p.step + "  " + lasted(time.Since(p.since))
		}
		if p.shows != nil {
			over, line := p.shows.text()
			for _, one := range over {
				add(green, one)
			}
			if line != "" {
				now = line
			}
		}
		add("", now)
		add("", "")
		add(faint, "The other agents go on working. F3 shows them, F4 the other workspaces.")
	}
	return "\x1b[?25l\x1b[m\x1b[2J\x1b[H" + strings.Join(lines[:min(len(lines), height)], "\r\n")
}

// text is every stage that is over, and the one that runs; "" before the first.
func (p *progress) text() (over []string, now string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.at != stageStart && p.at < stageOpen {
		now = strings.TrimSpace(p.line())
	}
	return slices.Clone(p.overs), now
}

// open leaves the agent that is shown at once, for the pending screen of the
// next one. The agent goes on in its container.
func (a *agent) open(ctx context.Context, want placed, news string, list bool) {
	c := a.crew
	if c.at.ID == want.ID && !c.over && (want.ID != "" || c.opening) { // it is shown, or on its way
		a.head.open, a.head.focused = noTile, false
		return
	}
	if c.leave != nil {
		c.leave()
	}
	w, from, show := c.w, a.source, &pending{title: pendingTitle(want), since: time.Now()}
	c.try++
	try := c.try
	if want.ID == "" {
		want.Host = c.at.Host
	}
	c.at, c.opening, c.over, a.wait = want, true, false, show
	if w != nil && w.id != want.Workspace {
		c.w = nil
	}
	a.owner, a.guard = false, guard{}
	a.pasting, a.waited, a.began = false, nil, false
	a.head = head{name: cmp.Or(want.Name, "new agent"), admin: want.Admin, landing: a.head.landing, login: a.head.login, news: news, pending: true}
	a.gather(c.all, false)
	if want.ID == "" {
		a.head.number = len(c.agents) + 1
	}
	go func() {
		next := c.ready(ctx, w, want, from, show)
		next.try, next.list = try, list
		select {
		case c.opens <- next:
		case <-ctx.Done():
		}
	}()
}

// draw puts the pending screen into the emulator.
func (a *agent) draw() {
	if a.wait == nil {
		return
	}
	if at := a.wait.agent(); at.ID != "" && a.crew.at.ID == "" { // the new one has a name now
		a.crew.at, a.head.name = at, at.Name
	}
	_, _ = a.screen.Write([]byte(a.wait.picture(a.screen.Width(), a.screen.Height())))
}

// refused says why the agent cannot be shown, and lets the person choose again.
func (a *agent) refused(err error) {
	c := a.crew
	c.opening, c.over, a.head.news = false, true, ""
	if errors.Is(err, context.Canceled) {
		return
	}
	a.wait.fail(err)
	if a.head.open != agentTile && a.head.open != placeTile {
		a.head.open, a.head.focused = placeTile, true
		if len(a.head.crew) > 0 {
			a.head.open, a.head.selected = agentTile, max(0, a.head.number-1)
		}
	}
}
