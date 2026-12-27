package adhoc

import (
	"context"
	"math/rand/v2"
	"slices"
	"time"
)

// What qits keeps of every agent of the workspace that is shown, so that a
// switch shows its work and its release requests at once (qits-5520).

const (
	hiddenAtOnce = 2               // reads for agents that are not shown
	hiddenEvery  = 5 * time.Minute // for them: the events tell what changes
	hiddenSpread = 2 * time.Minute // more at most, so that they do not come together
	mostEarly    = 4000            // events that wait for the first read, the newest
)

// tended is what qits keeps of one agent.
type tended struct {
	at     placed // as the last look had it
	source source
	record *record
	save   func() // keeps the record
	lists  lists
	loaded bool

	// The stream was past the agent's newest event when it came. The record
	// stays at that event until the log has told what is missing.
	behind bool
	early  []event // came before the lists, without which nobody can judge them

	reading bool
	read    time.Time // the end of the last read
	soon    time.Time // the next one, when something asks for it
	spread  time.Duration
	fails   int // since the last good read
}

// next is when the lists are to be read again.
func (k *tended) next(shown bool) time.Time {
	switch {
	case !k.soon.IsZero():
		return k.soon
	case k.read.IsZero():
		return k.read
	case shown:
		return k.read.Add(reloadEvery)
	}
	pause := hiddenEvery + k.spread
	if k.fails > 0 {
		pause = min(pause, reloadEvery<<min(k.fails-1, 4))
	}
	return k.read.Add(pause)
}

// joined keeps a request that the agent takes part in.
func (k *tended) joined(id string) bool {
	if slices.Contains(k.record.Requests, id) {
		return false
	}
	k.record.Requests = append(k.record.Requests, id)
	k.save()
	return true
}

// hears takes an event of the stream.
func (k *tended) hears(e event) {
	switch {
	case !e.at.After(k.record.Seen): // the stream began with that of another agent
	case k.loaded:
		k.judge(e)
	default:
		if len(k.early) == mostEarly {
			k.early = slices.Delete(k.early, 0, 1)
		}
		k.early = append(k.early, e)
	}
}

// judge says whether the lists are old after the event.
func (k *tended) judge(e event) {
	if !k.behind && e.at.After(k.record.Seen) {
		k.record.Seen = e.at
	}
	items := ids(k.lists.work)
	changed := k.source.changes(e, items, k.record.Requests)
	if id := k.source.takesPart(e, items); id != "" && k.joined(id) {
		changed = true
	}
	if changed {
		k.soon = time.Now().Add(reloadSoon)
	}
}

// answered is the end of a read.
type answered struct {
	of     *tended
	source source
	lists  lists
	missed []event // from the log, for one that is behind
	caught bool    // the log answered
}

// keeper has the agents of one workspace. Its reads and its event stream end
// with it. Only the loop touches it: what runs beside gets copies and answers.
type keeper struct {
	workspace string
	ctx       context.Context
	end       context.CancelFunc
	agents    map[string]*tended
	answers   chan answered
	events    chan event
	connected chan error
	following bool
}

// leave ends the reads and the stream, and drops the lists.
func (k *keeper) leave() {
	if k.end != nil {
		k.end()
	}
	*k = keeper{}
}

// enter begins with a workspace, unless it is the one before.
func (k *keeper) enter(ctx context.Context, workspace string) {
	if k.workspace == workspace {
		return
	}
	k.leave()
	if workspace == "" {
		return
	}
	k.workspace, k.agents = workspace, map[string]*tended{}
	k.ctx, k.end = context.WithCancel(ctx)
	k.answers, k.events, k.connected = make(chan answered, mostAgents), make(chan event, 64), make(chan error, 8)
}

// add keeps an agent from now on.
func (k *keeper) add(c *crew, at placed, from source) *tended {
	one := &tended{at: at, source: from, behind: k.following}
	one.save, one.record = c.recordOf(at, from)
	k.agents[at.ID] = one
	return one
}

// recordOf is the record of an agent: on this machine, or as long as qits is
// open for one of the platform's.
func (c *crew) recordOf(at placed, from source) (save func(), r *record) {
	if !at.Platform {
		return c.l.record(at, from)
	}
	if c.records[at.ID] == nil {
		c.records[at.ID] = &record{Name: at.Name, Project: from.slug, Seen: time.Now()}
	}
	return func() {}, c.records[at.ID]
}

// shown is what is kept of the agent in the heading, or nil.
func (a *agent) shown() *tended {
	if a.crew == nil || a.head.pending || a.head.name == noAgent {
		return nil
	}
	return a.keeper.agents[a.crew.at.ID]
}

// tend follows the crew, and starts the reads that are due.
func (a *agent) tend() {
	c, k := a.crew, &a.keeper
	if c == nil {
		return
	}
	k.enter(c.ctx, c.at.Workspace)
	for id, one := range k.agents {
		one.at.Running = false // until the look has it: one can lack an agent for once
		if c.gone[id] {
			delete(k.agents, id)
		}
	}
	for _, at := range c.agents {
		one := k.agents[at.ID]
		if one == nil {
			if !at.Running {
				continue
			}
			one = k.add(c, at, source{slug: at.Project, pushes: at.Pushes})
		}
		one.at = at
		if !slices.Equal(one.source.pushes, at.Pushes) {
			one.source.pushes, one.soon = at.Pushes, time.Now()
		}
	}
	k.follow(c.told)
	shown := a.shown()
	if shown == nil { // nobody is there yet
		return
	}
	now, hidden := time.Now(), 0
	if !shown.reading && !shown.next(true).After(now) {
		k.read(c.l, shown, shown.source, true)
	}
	for _, one := range k.agents {
		if one != shown && one.reading {
			hidden++
		}
	}
	for ; hidden < hiddenAtOnce; hidden++ {
		var first *tended
		for _, one := range k.agents {
			if one != shown && one.at.Running && !one.reading && !one.next(false).After(now) && (first == nil || one.next(false).Before(first.next(false))) {
				first = one
			}
		}
		if first == nil {
			return
		}
		from := first.source
		if from.p == nil {
			from = a.source // saves the question for the project when it is the same
		}
		k.read(c.l, first, from, false)
	}
}

// read reads the lists of an agent beside the loop.
func (k *keeper) read(l *local, one *tended, from source, shown bool) {
	one.reading, one.soon = true, time.Time{}
	at, known, before := one.at, slices.Clone(one.record.Requests), one.lists.requests
	behind, since := one.behind, one.record.Seen
	go func(ctx context.Context, out chan<- answered) {
		got := answered{of: one, source: from}
		if !shown { // the source of the one that is shown came with its terminal
			got.source, got.lists.err = l.sourceOf(ctx, at, from)
			got.source.id = at.ID
		}
		if got.lists.err == nil {
			got.lists = got.source.read(ctx, known, before)
		}
		if got.lists.err == nil && behind {
			missed, err := got.source.missed(ctx, since)
			got.missed, got.caught = missed, err == nil
		}
		select {
		case out <- got:
		case <-ctx.Done():
		}
	}(k.ctx, k.answers)
}

// answered puts a read in its place. A failed one keeps the lists before.
func (a *agent) answered(got answered) {
	one := got.of
	if a.keeper.agents[got.of.at.ID] != one { // it is gone
		return
	}
	one.reading, one.read, one.spread = false, time.Now(), rand.N(hiddenSpread)
	shown := one == a.shown()
	if shown {
		a.head.offline = got.lists.err != nil
	}
	if got.lists.err != nil {
		one.fails++
		return
	}
	pushes := one.source.pushes // a look may have been faster
	one.source, one.lists, one.loaded, one.fails = got.source, got.lists, true, 0
	one.source.pushes = pushes
	for _, id := range got.lists.joined {
		one.joined(id)
	}
	if got.caught {
		one.behind = false
	}
	for _, e := range append(got.missed, one.early...) {
		one.judge(e)
	}
	one.early = nil
	if shown {
		a.head.lists, a.head.loaded = one.lists, true
		a.layBranches()
	}
}

// follow opens the event stream of the workspace, once: when an agent has its
// lists, and the look has told who is there. It begins with the oldest event
// that one of them has not seen.
func (k *keeper) follow(told bool) {
	if k.following || !told {
		return
	}
	var since time.Time
	var from *source
	for _, one := range k.agents {
		if since.IsZero() || one.record.Seen.Before(since) {
			since = one.record.Seen
		}
		if one.loaded {
			from = &one.source
		}
	}
	if from == nil {
		return
	}
	k.following = true
	go func(from source, ctx context.Context, events chan<- event, connected chan<- error) {
		from.follow(ctx, since, events, func(err error) {
			select {
			case connected <- err:
			case <-ctx.Done():
			}
		})
	}(*from, k.ctx, k.events, k.connected)
}
