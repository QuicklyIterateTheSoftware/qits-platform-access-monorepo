package adhoc

import (
	"cmp"
	"context"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-integrations-golib/workspacefill"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// What goes on for a moment when the person closes qits, and what qits says of
// it in the terminal: the list is gone by then (qits-5466).

// errand is what has to be over before qits closes. The person can end the
// wait for it. A stop is kept when it is over, for the end of qits.
type errand struct {
	of   placed
	step step
	over bool
	err  error  // of a stop that is over
	past bool   // a stop of an earlier run, or one that the list has shown
	box  string // the container name of the workspace
	dir  string // the directory of the workspace on this machine
	hand string // the command that deletes the directory of the workspace, if it has one
}

type step int

const (
	holding step = iota // the background process of the workspace
	stopping
	deleting
	clearing // the platform has deleted the agent, this machine has not
	looking  // for files of a workspace that was removed elsewhere
	telling  // the platform that the agent is to resolve its work before its removal
	keeping  // the agent, whose removal is called off
)

// waits is what qits waits for.
func (e errand) waits() string {
	switch e.step {
	case stopping:
		return "the stop of " + e.of.called()
	case deleting:
		return "the removal of " + e.of.called()
	case clearing:
		return "the removal of workspace " + e.of.Workspace + " from this machine"
	case telling, keeping:
		return "the word to the platform about the removal of " + e.of.called()
	case looking:
		return "a look for files of workspace " + e.of.Workspace + " on this machine"
	}
	return "the new background process of workspace " + e.of.Workspace
}

// bad says what failed, or is not known when the wait ended before the errand.
func (e errand) bad() string {
	name := e.of.called()
	switch {
	case e.err != nil && !e.past:
		return "The stop of " + name + " failed: " + e.err.Error() + "\n" + stopIt(e.of.Name)
	case e.over, e.past:
		return ""
	}
	switch e.step {
	case stopping:
		return "It is not known whether " + name + " is stopped. " + stopIt(e.of.Name)
	case deleting:
		return "It is not known whether " + name + " is removed. `qits agents adhoc list` shows it if not."
	case telling, keeping:
		return "It is not known whether " + name + " is removed once it has resolved its work. `qits agents adhoc list` shows it as long as it is there."
	case clearing:
		box, directory := cmp.Or(e.box, prefix+e.of.Workspace), "."
		if e.hand != "" {
			directory = ", and the directory " + cmp.Or(e.dir, workspacefill.Directory(e.of.Workspace)) + ". When the container is gone, this deletes the directory: " + e.hand
		}
		return name + " is removed. It is not known whether this machine still has something of its workspace: the container " + box + ", the volumes " + box + "-files and " + box + "-home" + directory
	}
	return name + " is removed. It is not known whether this machine still has files of workspace " + e.of.Workspace + "."
}

func stopIt(name string) string {
	return "The platform may still count it as running. Stop it with: qits agents adhoc stop " + name
}

// begins keeps an errand until it is over. A new stop speaks for those before.
func (c *crew) begins(of placed, at step) *errand {
	if at == stopping {
		c.forgets(of.ID, "")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := &errand{of: of, step: at}
	c.errands = append(c.errands, e)
	return e
}

func (c *crew) reaches(e *errand, at step) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e.step = at
}

// clears is the step after the platform has deleted the agent.
func (c *crew) clears(e *errand, box, dir, hand string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e.step, e.box, e.dir, e.hand = clearing, box, dir, hand
}

func (c *crew) finishes(e *errand, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e.over, e.err = true, err
	c.errands = slices.DeleteFunc(c.errands, func(one *errand) bool { return one == e && e.step != stopping })
}

// under are the errands, and the stops that are over.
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
			c.finishes(e, err)
		}
	})
}

// tellEnd says to the platform that the agent has ended, so that it does not
// start it again.
func (c *crew) tellEnd(ctx context.Context, of placed) {
	c.goesOn(ctx, of, stopping, func(ctx context.Context, _ *errand) (err error) {
		_, err = c.l.all.stop(ctx, of.ID, of.Command) // its run is over, also when another one goes on
		return err
	})
}

// keeps starts the background process of the workspace.
func (c *crew) keeps(w *workspace) {
	e, wait := c.begins(placed{Workspace: w.id}, holding), keepsHold(c.cut, w, c.l.call.Spawn)
	c.holds.Go(func() { wait(); c.finishes(e, nil) })
}

// kept waits for the background processes when qits closes without a word, for
// something failed. A signal hurries them.
func (c *crew) kept(ctx context.Context) {
	defer context.AfterFunc(ctx, c.hurry)()
	c.holds.Wait()
}

// closer is qits after the last terminal that was shown.
type closer struct {
	*local
	a    *agent
	came chan os.Signal // Ctrl-C, which ends the wait
	cut  bool           // one came
	rest []errand       // what was done by then, and what not
	bad  []string       // what failed, or is not known to be done
}

// run shows the agents until the person closes qits, and says how it goes on.
func (l *local) run(ctx, shown context.Context, leave func(), a *agent) error {
	err := a.show(shown)
	p := &closer{local: l, a: a, came: make(chan os.Signal, 1)}
	signal.Notify(p.came, syscall.SIGINT) // the caller hears the others too, and they end no call
	defer signal.Stop(p.came)
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) // nor does an output that is gone, up to the last word
	leave()
	a.crew.closeAudio()
	if err == nil || a.crew.over { // the terminal may be gone, and the agent has ended all the same
		// show and the caller each wait for the signal, and either may be the first.
		err = cmp.Or(err, p.closed(ctx, a.detached || a.signalled || ctx.Err() != nil))
	} else {
		p.settle()
		p.failures()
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
// the person can end the wait, and then qits waits for nothing more.
func (p *closer) awaits(what func() string, do func()) bool {
	over := make(chan struct{})
	go func() { do(); close(over) }()
	if p.cut {
		return false
	}
	late := time.After(time.Second)
	for {
		select {
		case <-over:
			return true
		case <-p.came:
			p.cut = true
			return false
		case <-late:
			p.call.Warn("qits closes once this is done: %s. Ctrl-C closes it now.", what())
		}
	}
}

// step is awaits for one thing.
func (p *closer) step(what string, do func()) bool {
	return p.awaits(func() string { return what }, do)
}

// settle waits for the errands, and says how the ones went that the list did
// not show any more.
func (p *closer) settle() {
	c := p.a.crew
	if !p.awaits(func() string {
		var what []string
		for _, e := range c.under() {
			if !e.over {
				what = append(what, e.waits())
			}
		}
		return strings.Join(what, ", ")
	}, func() { c.holds.Wait(); c.calls.Wait() }) {
		c.hurry()
		c.holds.Wait() // no workspace is left without one
	}
	p.rest = c.under() // before the answers: an errand is over once its answer is there
	for len(c.partings) > 0 {
		one := <-c.partings
		if one.stopped && c.past(one.errand) {
			continue
		}
		for i := range p.rest {
			if e := &p.rest[i]; e.of.ID == one.of.ID && !e.over {
				e.over = true
				if one.stopped {
					e.err = one.err
				}
			}
		}
		p.parted(one)
	}
}

// parted is the answer to a stop or a deletion that no list shows any more.
func (p *closer) parted(one parted) {
	c, name := p.a.crew, one.of.called()
	switch {
	case one.ask != nil && one.ask.lost:
		p.bad = append(p.bad, one.ask.text+one.ask.hint())
	case one.ask != nil: // the person did not answer
	case one.keeps && isGone(one.err):
		p.a.crew.isRemoved(one.of.ID)
		p.call.Warn("%s is already removed.", name)
	case one.err != nil && (one.tells || one.keeps):
		p.bad = append(p.bad, one.err.Error())
	case one.tells:
		p.call.Warn("%s resolves what is not pushed, and is removed then, also while qits is closed.", name)
	case one.keeps:
		p.call.Warn("%s stays: its removal is called off.", name)
	case one.stopped && one.err != nil, one.again && c.at.ID == one.of.ID: // failures and closed say it
	case one.again:
		p.call.Warn("%s was started again, and goes on.", name)
	case one.stopped && c.at.ID == one.of.ID:
		c.over = true
	case one.stopped:
		p.call.Warn("%s is stopped.", name)
	case one.err != nil:
		p.bad = append(p.bad, "The removal of "+name+" failed: "+one.err.Error())
	case one.left != nil:
		p.bad = append(p.bad, one.left.Error())
		p.gone(one.of)
	default:
		p.call.Warn("%s is removed.", name)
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
	p.a.head.open = noTile // else the list keeps the workspaces that are empty now
	p.a.gather(c.all, false)
}

// failures says what did not happen, or is not known to be done.
func (p *closer) failures() {
	for _, one := range p.a.crew.left {
		if one.still() {
			p.bad = append(p.bad, one.text)
		}
	}
	for _, e := range p.rest {
		if text := e.bad(); text != "" && !p.a.crew.gone[e.of.ID] {
			p.bad = append(p.bad, text)
		}
		if (e.step == clearing || e.step == looking) && !e.over {
			p.gone(e.of)
		}
	}
}

// removed says whether the platform has removed the agent that is shown, once it
// had resolved its work. Its terminal may have ended before a look told so.
func (p *closer) removed() bool {
	c := p.a.crew
	if c.removed == c.at.ID || !c.over || !slices.ContainsFunc(c.all, func(one placed) bool { return one.ID == c.at.ID && one.leaving() }) {
		return c.removed == c.at.ID
	}
	ctx, end := lasting(c.ctx, closing)
	defer end()
	gone := make(chan bool, 1)
	if p.step("whether "+c.at.called()+" is removed", func() {
		_, err := c.l.all.get(ctx, c.at.ID)
		gone <- isGone(err)
	}) && <-gone {
		c.isRemoved(c.at.ID)
		return true
	}
	return false
}

// closed says how it goes on. left: the person closed qits, and the agent did
// not end.
func (p *closer) closed(ctx context.Context, left bool) error {
	a, c, w := p.a, p.a.crew, p.a.crew.w
	updated := make(chan struct{})
	go func() { c.updates.Wait(); close(updated) }()
	select {
	case <-updated:
	case <-time.After(time.Second):
		p.call.Warn("The update of the workspace has begun. qits closes once the new container runs, and Ctrl-C does not end this wait.")
		<-updated
	}
	// Of an agent by way of the platform, qits knows no more than its terminal.
	here := func() bool { return c.at.ID != "" && a.wait == nil && w != nil }
	removed := here() && p.removed()
	for range 2 { // the second time is for an agent that has ended, and whose deletion failed
		told := slices.ContainsFunc(c.under(), func(e errand) bool { return e.of.ID == c.at.ID && !e.past })
		if a.restart == nil && here() && c.over && !told && !removed {
			c.tellEnd(c.ctx, c.at)
		}
		p.settle()
	}
	if a.restart != nil && (p.cut || ctx.Err() != nil) { // the person wants no qits any more
		a.restart, left = nil, true
	}
	p.failures()
	at := c.at
	if at.ID == "" && a.wait == nil { // an open list keeps the workspaces that are empty now
		a.head.open = noTile
		a.gather(c.all, false)
	}
	undone := slices.IndexFunc(p.rest, func(e errand) bool { return e.of.ID == at.ID && e.bad() != "" })
	switch {
	case a.restart != nil:
		return a.restart
	case !here():
		if len(c.places) == 0 {
			p.call.Warn("Closed. No agent runs any more.")
			return nil
		}
		p.call.Warn("Closed. All agents go on working. `qits agents open` shows them again.")
		return nil
	case undone >= 0 && p.rest[undone].step == deleting:
		return nil
	}
	removed = removed || here() && c.removed == c.at.ID // a keep that was under way told it
	if !left || c.over || removed {                     // the person may have removed it in the app
		var cleared bool
		var failed error
		ending, end := context.WithTimeout(context.WithoutCancel(ctx), closing)
		defer end()
		if p.step("the removal of workspace "+w.id+" from this machine, if you removed it", func() {
			cleared, failed = w.clearRemoved(ending)
		}) && cleared {
			if failed != nil {
				return failure.Failedf("Workspace %s was removed, but this machine still has something of it. %v", w.id, failed)
			}
			p.call.Warn("Workspace %s was removed, so its container and its files on this machine are deleted.", w.id)
			return nil
		}
	}
	if removed {
		if len(c.agents) > 0 {
			p.call.Warn("%s is removed. Workspace %s stays for its other agents.", at.called(), w.id)
		} else {
			p.call.Warn("%s is removed.", at.called())
		}
		return nil
	}
	defer p.call.Warn("Restore this agent with: qits agents adhoc restore %s", at.Name)
	switch {
	case !left && !c.over: // the container is gone, not only the agent
		looking, end := context.WithCancel(context.WithoutCancel(ctx))
		why := make(chan string, 1)
		p.step("finding out why workspace "+w.id+" ended", func() { why <- w.ending(looking) })
		end()
		return failure.Failedf("Workspace %s ended: %s.", w.id, <-why)
	case undone >= 0: // failures has said it
		return nil
	case !c.over:
		p.call.Warn("Detached: %s keeps running in workspace %s.", at.called(), w.id)
		return nil
	}
	return p.empties(context.WithoutCancel(ctx), w, at, p.step)
}
