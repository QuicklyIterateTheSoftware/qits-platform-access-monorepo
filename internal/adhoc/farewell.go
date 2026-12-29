package adhoc

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// question is what qits asks before an agent goes, or before its workspace is
// updated. It takes all keys.
type question struct {
	update bool   // of the workspace, or of qits; nobody goes
	qits   string // the version that qits goes to first, or ""
	box    bool   // the workspace is updated
	of     placed
	w      *workspace // of the agent, whatever the terminal shows by now
	from   source     // of its work items
	last   bool       // the workspace goes with it
	lost   bool       // the platform refused, for something would be lost
	solves bool       // and the agent can resolve it
	leaves bool       // it does so already: the removal can be called off
	text   string
}

// parted is how it went.
type parted struct {
	of      placed
	errand  *errand
	ask     *question // to ask now
	stopped bool      // it is stopped, not removed
	again   bool      // or not: it was started again since
	last    bool
	err     error
	tells   bool       // it resolves its work, and is removed then
	keeps   bool       // that is called off
	why     string     // it was
	left    error      // it is removed, but files are still on this machine
	w       *workspace // whose files those are
}

// waited is what the removal of an agent waits for.
type waited struct{ agent, text string }

// leftover is what this machine still had when an agent was removed.
type leftover struct {
	w    *workspace
	text string
}

// still says whether it is there: another process may have deleted it since,
// and the record goes last.
func (l leftover) still() bool { return l.w == nil || l.w.recorded() }

// part asks whether the agent of a line in the list is to go.
func (a *agent) part(ctx context.Context, line int) {
	c := a.crew
	if line >= len(c.agents) || c.parting != "" || c.opening {
		return
	}
	one := c.agents[line]
	if one.ID == c.at.ID && !c.over { // the list may be older than the terminal
		one.Command = c.at.Command
	}
	switch {
	case one.Platform:
		a.head.news = "The platform ends its own agents "
		return
	case c.w == nil || c.w.id != one.Workspace:
		a.head.news = one.called() + " can only be removed on " + machine(one.Host) + " "
		return
	}
	last := len(c.agents) == 1
	if one.leaving() {
		c.parting = one.ID
		a.asks(&question{of: one, w: c.w, from: a.source, last: last, lost: true, leaves: true,
			text: one.full() + " resolves what is not pushed, and is removed once nothing is left."})
		return
	}
	c.parting, a.head.news = one.ID, "checking … "
	go func(w *workspace, from source) {
		q := &question{of: one, w: w, from: from, last: last, text: "Remove " + one.full() + " with its checkout and conversation"}
		if last {
			q.text += ", and workspace " + one.Workspace + " with it"
		}
		q.text += "?"
		if open, err := from.unverified(ctx, one.ID); err != nil {
			q.text += " Its work items cannot be read now; those that are not verified get unassigned."
		} else if len(open) > 0 {
			q.text += " Not verified yet, and unassigned with it: " + strings.Join(open, ", ") + "."
		}
		c.partings <- parted{of: one, ask: q}
	}(c.w, a.source)
}

// unverified are the items of the agent that somebody still has to finish,
// each with its status. The platform unassigns them after the removal (qits-5784).
func (s source) unverified(ctx context.Context, agent string) (out []string, err error) {
	said, err := resolve.Held(ctx, s.p, answer.Query("assigneeId", agent))
	for _, item := range said.Items("entities") {
		id, status := item.Text("qualifiedId"), item.Text("status")
		if !slices.Contains(endedWork, status) && strings.EqualFold(item.Text("assigneeId"), agent) && qualified.MatchString(id) {
			out = append(out, id+" ("+status+")")
		}
	}
	return out, err
}

// forgets the stops of the agent that are not for this run of it; "" is all.
func (c *crew) forgets(agent, command string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.errands {
		e.past = e.past || e.step == stopping && e.of.ID == agent && (command == "" || e.of.Command != command)
	}
}

// past: starts of agents forget stops beside the loop.
func (c *crew) past(e *errand) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return e.past
}

// reply takes a key while the question is open.
func (a *agent) reply(ctx context.Context, t token) {
	c, q := a.crew, a.crew.asks
	if q.update {
		a.replyUpdate(ctx, t)
		return
	}
	stop, remove, resolve := false, false, false
	switch {
	case t.key == "escape" || isKey(t.raw, 'n'):
		c.parting = ""
	case q.leaves && t.key == "enter":
		c.parting, c.asks, a.head.question = "", nil, ""
		a.keeps(ctx, q.of, "")
		return
	case q.solves && t.key == "enter":
		remove, resolve = true, true
	case !q.lost && (t.key == "enter" || isKey(t.raw, 'y')), q.lost && isKey(t.raw, 'f'):
		remove = true
	case isKey(t.raw, 's') && q.of.Running && !q.leaves:
		stop = true
	default:
		return
	}
	c.asks, a.head.question = nil, ""
	if !stop && !remove {
		return
	}
	a.head.news = "removing " + q.of.called() + " … "
	if stop {
		a.head.news = "stopping " + q.of.called() + " … "
	}
	c.deletes = remove
	at := deleting
	switch {
	case stop:
		at = stopping
	case resolve:
		at = telling
		a.head.news = "telling " + q.of.called() + " … "
	}
	c.goesOn(ctx, q.of, at, func(ctx context.Context, e *errand) error {
		out := parted{of: q.of, errand: e, stopped: stop, w: q.w}
		var left error
		late := func(what string) {
			select {
			case c.waits <- waited{q.of.ID, q.of.called() + " is removed. " + what + " "}:
			default:
			}
		}
		if stop {
			out.again, out.err = c.l.all.stop(ctx, q.of.ID, q.of.Command)
		} else if out.last, out.err = c.removes(ctx, q, resolve, &out); out.err == nil && out.last {
			c.clears(e, q.w.name, q.w.dir(), "") // Docker may not answer the next question
			_, left = q.w.clearSoon(ctx, func(ctx context.Context) (bool, error) {
				asking, end := context.WithTimeout(ctx, askLimit)
				c.clears(e, q.w.name, q.w.dir(), q.w.byHand(asking))
				end()
				return q.w.clearOwned(ctx)
			}, late)
		}
		if !stop && !out.tells && out.err == nil && q.last && !out.last {
			c.reaches(e, looking)
			left = c.l.leftBehind(ctx, q.w, late)
		}
		if left != nil {
			out.left = failure.Failedf("%s is removed, but this machine still has something of it. %v", q.of.called(), left)
		}
		if err := cmp.Or(out.err, left); err != nil && ctx.Err() != nil { // the wait ended, so nothing is known
			return err
		}
		var refused *failure.Error
		if errors.As(out.err, &refused) && refused.Status == http.StatusConflict && !stop && !q.lost {
			why := "it has work that is not pushed, or cannot be asked about it."
			code := codeOf(out.err)
			switch code {
			case codeLeftoverWork:
				why = "it has work that is not pushed."
			case codeBusy:
				why = "something of it still runs in the background."
			}
			out.ask, out.err = &question{of: q.of, w: q.w, from: q.from, last: q.last, lost: true, solves: resolvable(q.of, code), text: q.of.full() + " is not removed: " + why}, nil
		}
		if resolve && out.err != nil && ctx.Err() == nil { // the other choices are still there
			out.ask, out.err = &question{of: q.of, w: q.w, from: q.from, last: q.last, lost: true, text: q.of.full() + " is not removed: " + safetext.Line(out.err.Error())}, nil
		}
		if !stop {
			c.partings <- out
			return nil
		}
		if out.err != nil {
			c.finishes(e, out.err) // before the list shows it, which forgets it then
		}
		c.partings <- out
		return out.err
	})
}

// removes asks the platform to remove the agent, or to have it resolve its work
// before that.
func (c *crew) removes(ctx context.Context, q *question, resolve bool, out *parted) (last bool, err error) {
	if !resolve {
		return c.l.all.remove(ctx, q.of.ID, q.lost)
	}
	gone, last, err := c.l.all.resolve(ctx, q.of.ID)
	out.tells = err == nil && !gone
	return last, err
}

// hint is what does the same without the list.
func (q *question) hint() string {
	out := ""
	if q.solves {
		out = "\nHave it resolve that, and be removed then, with: qits agents adhoc remove " + q.of.Name + " --resolve"
	}
	return out + "\nRemove it anyway, and lose that work, with: qits agents adhoc remove " + q.of.Name + " --force"
}

func (a *agent) asks(q *question) { a.crew.asks, a.head.question = q, q.text+"  "+q.keys() }

// keys says which ones answer the question.
func (q *question) keys() string {
	if q.update {
		return "Enter update · Esc keep it"
	}
	out := "Enter remove"
	switch {
	case q.leaves:
		return "Enter keep it, the removal is called off · f remove it now, work that is not pushed is lost · Esc go on"
	case q.solves:
		out = "Enter the agent resolves it, then it is removed · f remove anyway, that work is lost"
	case q.lost:
		out = "f remove anyway, that work is lost"
	}
	if q.of.Running {
		out += " · s only stop it"
	}
	return out + " · Esc keep it"
}

// parted goes on after an answer. It says whether qits has nobody left to show.
func (a *agent) parted(ctx context.Context, p parted) (over bool) {
	c := a.crew
	a.head.news = ""
	if p.ask != nil {
		a.asks(p.ask)
		return false
	}
	if p.keeps {
		switch {
		case isGone(p.err):
			c.isRemoved(p.of.ID)
			a.gather(c.all, false)
			a.head.news = p.of.called() + " is already removed "
		case p.err != nil:
			a.head.news = "the removal goes on: " + safetext.Line(p.err.Error()) + " "
		default:
			if c.keptOnce[p.of.ID].IsZero() { // the next one is another removal
				delete(c.keptOnce, p.of.ID)
			}
			a.head.news = p.why + p.of.called() + " stays: its removal is called off "
		}
		c.look(ctx)
		return false
	}
	c.parting, c.deletes = "", false
	if p.tells && p.err == nil {
		c.marks(p.of.ID, true)
		a.gather(c.all, false)
		if c.at.ID != p.of.ID {
			a.head.news = p.of.called() + " resolves what is not pushed, and is removed then "
		}
		a.head.open = noTile // the person can watch it
		c.look(ctx)
		return false
	}
	if p.stopped && c.past(p.errand) { // the agent was started again since
		return false
	}
	if p.err == nil && !p.again {
		delete(c.drafts, p.of.ID)
	}
	switch {
	case p.err != nil:
		if p.stopped { // the person sees it now, so nobody says it at the end
			c.forgets(p.of.ID, "") // those before are forgotten since it began
		}
		a.head.news = safetext.Line(p.err.Error()) + " "
		c.look(ctx)
		return false
	case p.again:
		a.head.news = p.of.called() + " was started again, and goes on "
		c.look(ctx)
		return false
	case p.stopped: // when it is the one that is shown, its terminal ends too
		a.head.news = p.of.called() + " is stopped "
		if c.at.ID == p.of.ID {
			if !c.others() {
				c.over = true
				return true
			}
			c.over, a.head.open = true, agentTile
		}
		c.look(ctx)
		return false
	}
	c.gone[p.of.ID] = true
	c.all = slices.DeleteFunc(slices.Clone(c.all), func(one placed) bool { return one.ID == p.of.ID })
	shown := c.at.ID == p.of.ID
	if shown {
		c.leave()
		a.wait = nil
		c.at = placed{Workspace: p.of.Workspace, Host: p.of.Host, Admin: p.of.Admin}
		if p.last {
			c.w, c.at = nil, placed{}
		}
	}
	a.gather(c.all, false)
	a.head.news = p.of.called() + " is removed "
	if p.left != nil {
		a.head.news = safetext.Line(p.left.Error()) + " "
		one := leftover{text: p.left.Error()}
		if p.w != nil && p.w.recorded() {
			one.w = p.w
		}
		c.left = append(c.left, one) // the end of qits says it too
	}
	if !shown {
		c.look(ctx)
		return false
	}
	news := a.head.news
	c.farewell = news
	a.head = head{name: noAgent, landing: a.head.landing, login: a.head.login, news: news}
	a.gather(c.all, false)
	if next := slices.IndexFunc(c.agents, func(one placed) bool { return one.Running }); next >= 0 {
		a.open(ctx, c.agents[next], news, false)
	} else if len(c.places) == 0 && len(c.agents) == 0 {
		return true
	} else if a.head.open = placeTile; len(c.agents) > 0 {
		a.head.open = agentTile
	}
	c.look(ctx)
	return false
}
