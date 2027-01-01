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
	foot  string // what goes on meanwhile

	mu     sync.Mutex
	step   string
	detail string // of a step that tells how far it is
	since  time.Time
	shows  *progress // once the container works on it
	at     placed    // a new agent, as soon as it has a name
	failed string
}

// pendingTitle says what the choice does.
func pendingTitle(want placed) string {
	switch {
	case want.ID == "" && want.Admin:
		return "A new admin agent starts in workspace " + want.Workspace
	case want.ID == "":
		return "A new agent starts in workspace " + want.Workspace
	case want.Platform:
		return "Opening " + want.called() + " on " + cmp.Or(machine(want.Host), "the platform")
	case want.Running:
		return "Opening " + want.called()
	}
	return want.called() + " starts again"
}

// says is what happens now.
func (p *pending) says(step string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.step, p.detail, p.since = step, "", time.Now()
}

// watch shows what the container does for the agent. The end stops that, and
// returns only when the showing has stopped: it must not outlive the wait it
// shows, or it would still read what the caller has changed by then.
func (p *pending) watch(ctx context.Context, w *workspace, agent string) (shows *progress, end func()) {
	shows = progressOn(nowhere{})
	ctx, cancel := context.WithCancel(ctx)
	end = cancel
	if p != nil {
		p.mu.Lock()
		p.shows = shows
		p.mu.Unlock()
		done := make(chan struct{})
		go func() {
			defer close(done)
			w.showStart(ctx, shows, agent)
		}()
		end = func() {
			cancel()
			<-done
		}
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
			title = p.at.called() + " starts in workspace " + p.at.Workspace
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
		if p.detail != "" && p.shows == nil {
			add(faint, p.detail)
		}
		add("", "")
		add(faint, cmp.Or(p.foot, "The other agents go on working. F3 shows them, F4 the other workspaces."))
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
		if !c.opening && !a.web && want.ID != "" {
			c.reclaimAudioIfSuperseded(c.at.ID)
		}
		a.head.open = noTile
		return
	}
	w, from, show := c.w, a.source, &pending{title: pendingTitle(want), since: time.Now()}
	if one := a.keeper.agents[want.ID]; one != nil && one.source.p != nil {
		from = one.source // its project is known
	}
	if want.ID == "" {
		want.Host = c.at.Host
	}
	a.leave(ctx, want, news, show, func() opened {
		next := c.ready(ctx, w, want, from, show)
		next.list = list
		return next
	})
	if want.ID == "" {
		a.head.number = len(c.agents) + 1
	}
}

// leave shows the pending screen instead of the agent, until ready says what
// comes next.
func (a *agent) leave(ctx context.Context, want placed, news string, show *pending, ready func() opened) {
	c := a.crew
	if c.leave != nil {
		c.leave()
	}
	c.detachTurnAudio()
	c.try++
	try := c.try
	c.at, c.opening, c.over, a.wait = want, true, false, show
	if c.w != nil && c.w.id != want.Workspace {
		c.w = nil
	}
	a.owner, a.guard = false, guard{}
	a.pasting, a.waited, a.began = false, nil, false
	a.head = head{name: cmp.Or(want.Name, "new agent"), title: want.Title, admin: want.Admin, web: a.web, landing: a.head.landing, login: a.head.login, news: news, pending: true, voiceAgent: c.voiceLabel()}
	a.gather(c.all, false)
	go func() {
		next := ready()
		next.try = try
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
		a.crew.at, a.head.name, a.head.title = at, at.Name, at.Title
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
		a.head.open = placeTile
		if len(a.head.crew) > 0 {
			a.head.open, a.head.selected = agentTile, max(0, a.head.number-1)
		}
	}
}

// tells is how far the step is.
func (p *pending) tells(detail string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.detail = safetext.Line(detail)
}
