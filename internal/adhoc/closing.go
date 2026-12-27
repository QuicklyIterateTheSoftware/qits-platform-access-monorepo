package adhoc

import (
	"context"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// What goes on for a moment when the person closes qits, and what qits says of
// it in the terminal: the list is gone by then (qits-5466).

// askLast is the most that qits asks who runs when it closes.
var askLast = 5 * time.Second

// errand is what has to be over before qits closes. The person can end the
// wait for it.
type errand struct {
	of   placed
	step step
}

type step int

const (
	holding step = iota // the background process of the workspace
	stopping
	deleting
	clearing // the platform has deleted the agent, this machine has not
	freeing  // its work items, the last step of a deletion
)

// waits is what qits waits for.
func (e errand) waits() string {
	switch e.step {
	case stopping:
		return "the stop of " + e.of.Name
	case deleting:
		return "the deletion of " + e.of.Name
	case clearing:
		return "the removal of workspace " + e.of.Workspace + " from this machine"
	case freeing:
		return "the unassigning of the work items of " + e.of.Name
	}
	return "the new background process of workspace " + e.of.Workspace
}

// unknown says what is not known when the wait ended before the errand.
func (e errand) unknown() string {
	name := e.of.Name
	switch e.step {
	case stopping:
		return "It is not known whether " + name + " is stopped. " + stopIt(name)
	case deleting:
		return "It is not known whether " + name + " is deleted. `qits agents adhoc list` shows it if not."
	case clearing:
		box := prefix + e.of.Workspace
		return name + " is deleted. It is not known whether this machine still has something of its workspace: the container " + box + ", and the volumes " + box + "-files and " + box + "-home."
	}
	return name + " is deleted, but work items may still be assigned to it."
}

func stopIt(name string) string {
	return "The platform may still count it as running. Stop it with: qits agents adhoc stop " + name
}

// ending is how the platform took the stop of an agent.
type ending struct {
	of  placed
	err error
}

// begins keeps an errand until it is over.
func (c *crew) begins(of placed, at step) *errand {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := &errand{of, at}
	c.errands = append(c.errands, e)
	return e
}

func (c *crew) reaches(e *errand, at step) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e.step = at
}

func (c *crew) finishes(e *errand) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.errands = slices.DeleteFunc(c.errands, func(one *errand) bool { return one == e })
}

// under are the errands that are not over.
func (c *crew) under() (out []errand) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.errands {
		out = append(out, *e)
	}
	return out
}

// goesOn calls the platform beside the loop. When qits closes, the call goes on
// for a while, until the person ends the wait. What is not done by then stays an
// errand.
func (c *crew) goesOn(ctx context.Context, of placed, at step, do func(context.Context, *errand) error) {
	e := c.begins(of, at)
	c.calls.Go(func() {
		ctx, end := lasting(ctx, closing)
		defer end()
		defer context.AfterFunc(c.cut, end)()
		if err := do(ctx, e); err == nil || ctx.Err() == nil {
			c.finishes(e)
		}
	})
}

// stop ends the agent at the platform, and keeps how that went.
func (c *crew) stop(ctx context.Context, of placed) error {
	err := c.l.all.stop(ctx, of.ID)
	if err == nil || ctx.Err() == nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.stops[of.ID] = ending{of, err}
	}
	return err
}

// runsAgain forgets how the last stop of the agent went.
func (c *crew) runsAgain(agent string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.stops, agent)
}

// tellEnd says to the platform that the agent has ended, so that it does not
// start it again.
func (c *crew) tellEnd(ctx context.Context, of placed) {
	c.goesOn(ctx, of, stopping, func(ctx context.Context, _ *errand) error { return c.stop(ctx, of) })
}

// keeps starts the background process of the workspace.
func (c *crew) keeps(w *workspace) {
	e, wait := c.begins(placed{Workspace: w.id}, holding), keepsHold(c.cut, w, c.l.call.Spawn)
	c.holds.Go(func() { wait(); c.finishes(e) })
}

// kept waits for the background processes when qits closes without a word, for
// something failed. A signal hurries them.
func (c *crew) kept(ctx context.Context) {
	defer context.AfterFunc(ctx, c.hurry)()
	c.holds.Wait()
}

// runs says whether the agent runs, as far as c.all knows.
func (c *crew) runs(agent string) bool {
	return slices.ContainsFunc(c.all, func(one placed) bool { return one.ID == agent && one.Running })
}

// closer is qits after the last terminal that was shown.
type closer struct {
	*local
	a       *agent
	came    chan os.Signal // which end the wait
	cut     bool           // one came
	fresh   bool           // the platform has just said who runs
	bad     []string       // what failed, or is not known to be done
	unclear bool           // whether the agent that was shown runs, and bad says so
}

// run shows the agents until the person closes qits, and says how it goes on.
func (l *local) run(ctx, shown context.Context, leave func(), a *agent) error {
	err := a.show(shown)
	p := &closer{local: l, a: a, came: make(chan os.Signal, 1)}
	ends := []os.Signal{syscall.SIGINT, syscall.SIGTERM}
	left := a.detached || ctx.Err() != nil
	if ctx.Err() == nil { // else a second one may only say again that the terminal is closed
		ends = append(ends, syscall.SIGHUP)
	}
	signal.Notify(p.came, ends...)
	defer signal.Stop(p.came)
	leave()
	if err == nil {
		err = p.closed(ctx, left)
	} else {
		p.settle()
	}
	if len(p.bad) == 0 {
		return err
	}
	if err != nil && a.restart == nil {
		p.bad = append([]string{err.Error()}, p.bad...)
	}
	said := failure.Failedf("%s", strings.Join(p.bad, "\n"))
	if a.restart != nil {
		l.call.Warn("%v", said)
		return err
	}
	return said
}

// awaits says after a second what qits waits for. It says whether that is over:
// the person can end the wait.
func (p *closer) awaits(over <-chan struct{}, came <-chan os.Signal, what func() string) bool {
	late := time.After(time.Second)
	for {
		select {
		case <-over:
			return true
		case <-came:
			p.cut = true
			return false
		case <-late:
			p.call.Warn("%s", what())
		}
	}
}

// done closes when all of it is over.
func done(all ...func()) <-chan struct{} {
	over := make(chan struct{})
	go func() {
		for _, wait := range all {
			wait()
		}
		close(over)
	}()
	return over
}

func closesAfter(what string) string {
	return "qits closes once this is done: " + what + ". Ctrl-C closes it now."
}

// settle waits for the errands, and says how the ones went that the list did
// not show any more.
func (p *closer) settle() {
	c := p.a.crew
	if !p.awaits(done(c.holds.Wait, c.calls.Wait), p.came, func() string {
		var what []string
		for _, e := range c.under() {
			what = append(what, e.waits())
		}
		return closesAfter(strings.Join(what, ", "))
	}) {
		c.hurry()
		c.holds.Wait() // no workspace is left without one
	}
	for _, e := range c.under() { // before the answers: an errand is over once its answer is there
		p.bad = append(p.bad, e.unknown())
		if e.step >= clearing {
			p.gone(e.of)
		} else if e.of.ID == c.at.ID {
			p.unclear = true
		}
	}
	for {
		select {
		case one := <-c.partings:
			p.parted(one)
			continue
		default:
		}
		return
	}
}

// parted is the answer to a stop or a deletion that no list shows any more.
func (p *closer) parted(one parted) {
	c, name := p.a.crew, one.of.Name
	switch {
	case one.ask != nil && one.ask.lost:
		p.bad = append(p.bad, one.ask.text+"\nDelete it anyway, and lose that work, with: qits agents adhoc remove "+name+" --force")
	case one.ask != nil: // the person did not answer
	case one.stopped && one.err == nil:
		if c.at.ID == one.of.ID {
			c.over = true
			return
		}
		p.call.Warn("%s is stopped.", name)
	case one.stopped: // see stops
	case one.err != nil && one.last:
		p.bad = append(p.bad, name+" is deleted, but this machine still has something of it. "+one.err.Error())
		p.gone(one.of)
	case one.err != nil:
		p.bad = append(p.bad, "The deletion of "+name+" failed: "+one.err.Error())
	case one.items != nil:
		p.bad = append(p.bad, one.items.Error())
		p.gone(one.of)
	default:
		p.call.Warn("%s is deleted.", name)
		p.gone(one.of)
	}
}

// gone forgets an agent that the platform has deleted.
func (p *closer) gone(of placed) {
	c := p.a.crew
	c.gone[of.ID] = true
	if c.at.ID == of.ID {
		c.at = placed{Workspace: of.Workspace}
	}
}

// look asks once more who runs: an agent may have stopped since the last time.
func (p *closer) look(ctx context.Context) {
	c := p.a.crew
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), askLast)
	defer end()
	all := c.all
	if !p.cut {
		var now []placed
		var err error
		asked := done(func() { now, err = p.everyone(ctx, nil) })
		if p.awaits(asked, p.came, func() string { return closesAfter("the list of the agents that run") }) && err == nil {
			all, p.fresh = now, true
		}
	}
	p.a.head.open = noTile
	p.a.gather(all, false)
}

// closed says how it goes on. left: the person closed qits, and the agent did
// not end.
func (p *closer) closed(ctx context.Context, left bool) error {
	a, c, call := p.a, p.a.crew, p.call
	there, w := c.term, c.w
	p.awaits(done(c.updates.Wait), nil, func() string {
		return "The update of the workspace has begun. qits closes once the new container runs."
	})
	shown := c.at.ID != "" && a.wait == nil
	if a.restart == nil && shown && w != nil && !left && !c.over && there.failure == nil {
		c.over = true // the last one
		c.tellEnd(c.ctx, c.at)
	}
	p.settle()
	if a.restart != nil {
		p.failures()
		return a.restart
	}
	p.look(ctx)
	p.failures()
	at := c.at
	later := func() { call.Warn("Restore this agent with: qits agents adhoc restore %s", at.Name) }
	switch {
	case at.ID == "" || a.wait != nil || w == nil:
		if len(c.places) == 0 {
			call.Warn("Closed. No agent runs any more.")
			return nil
		}
		call.Warn("Closed. All agents go on working. `qits agents open` shows them again.")
		return nil
	case p.unclear:
		return nil
	case !left && !c.over: // the container is gone, not only the agent
		later()
		return failure.Failedf("Workspace %s ended: %s.", w.id, w.ending())
	case !c.over && p.fresh && !slices.ContainsFunc(c.agents, func(one placed) bool { return one.ID == at.ID }):
		call.Warn("Closed. %s is deleted.", at.Name)
		return nil
	case !c.over && (!p.fresh || c.runs(at.ID)):
		call.Warn("Detached: %s keeps running in workspace %s.", at.Name, w.id)
		later()
		return nil
	}
	defer later()
	if !c.others() {
		if !p.fresh && !p.cut {
			return failure.Failedf("%s is stopped. Whether another agent runs in workspace %s is not known, so its container goes on.", at.Name, w.id)
		}
		var err error
		ended := func() { err = w.emptied(context.WithoutCancel(ctx)) } // goes on in the background process when qits is gone
		if p.cut || !p.awaits(done(ended), p.came, func() string { return closesAfter("the end of the container of workspace " + w.id) }) {
			return failure.Failedf("%s is stopped. It is not known whether the container of workspace %s is stopped too.", at.Name, w.id)
		}
		if err != nil {
			return err
		}
	}
	p.saysStopped(w, at, c.others())
	return nil
}

// failures says which agents the platform may take for running ones, for it did
// not take their stop.
func (p *closer) failures() {
	c := p.a.crew
	c.mu.Lock()
	defer c.mu.Unlock()
	if one, told := c.stops[c.at.ID]; c.over && p.a.wait == nil && c.at.ID != "" && !p.unclear && !told && !(p.fresh && !c.runs(c.at.ID)) {
		p.bad, p.unclear = append(p.bad, errand{c.at, stopping}.unknown()), true
	} else if told && one.err != nil {
		p.unclear = p.unclear || !p.fresh || c.runs(c.at.ID)
	}
	for _, one := range c.stops {
		if one.err != nil && !c.gone[one.of.ID] && (!p.fresh || c.runs(one.of.ID)) {
			p.bad = append(p.bad, "The stop of "+one.of.Name+" failed: "+one.err.Error()+"\n"+stopIt(one.of.Name))
		}
	}
}
