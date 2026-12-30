package adhoc

import (
	"context"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The list `system` (F12) is about the workspace of the agent that is shown:
// its version, and the update that does not wait for its agents (qits-5151).

// laySystem puts the workspace of the agent into the heading.
func (a *agent) laySystem(one placed) {
	about := entry{id: "workspace " + one.Workspace, status: one.Daemon}
	update := entry{id: "Update the workspace", act: true, off: true}
	switch {
	case one.Platform:
		about.text = "on " + machine(one.Host)
		if one.Host == "" {
			about.text = "one of the platform's"
		}
		update.text = "the platform updates its own workspaces"
	case one.Daemon == "":
		about.text = "its version is not known: its daemon is not connected"
		update.text = "not possible while the version is not known"
	case !one.Outdated:
		about.text = "is the current version"
		update.text = "it is current"
	default:
		about.text = "the current version is " + one.Image
		update.id, update.off, update.text = "Update the workspace ›", false, "to "+one.Image+", also while its agents work"
	}
	if newest := a.crew.newest; newest != "" && a.crew.w != nil && !one.Platform {
		if update.off {
			update.id, update.text = "Update qits ›", "to "+newest+"; its agents go on"
		} else {
			update.id, update.text = "Update the workspace and qits ›", "to "+one.Image+" and "+newest+", also while its agents work"
		}
		update.off = false
	}
	if where := machine(one.Host); a.crew.w == nil && !one.Platform {
		update.off = true
		switch where {
		case "":
			update.text = "only on the machine that runs it"
		case "this machine":
			update.text = "qits does not find its container on this machine"
		default:
			update.text = "only on " + where
		}
	}
	a.head.system = []entry{about, update}
	a.layBlock()
	if a.head.open == systemTile && a.head.selected == 0 { // it was opened before this was known
		a.head.selected = 1
	}
}

const (
	// blockLine is the entry of the list that blocks messages, or ends that.
	blockLine = 2
	// unblockLine lets messages into the prompt again. It is there while something in the prompt blocks them.
	unblockLine = 3
)

// blockAfter is how long the person has not typed before the heading says that messages are blocked:
// a prompt that they are writing blocks them too.
const blockAfter = 3 * time.Second

// layBlock puts into the heading whether the next message would wait because of what the person did at
// the prompt (qits-5324), or because they blocked them all (qits-5759), and says whether that is new.
func (a *agent) layBlock() bool {
	before, held := a.head.blocked, a.head.held
	a.head.held = a.held
	a.head.blocked = a.block != "" && time.Since(a.typedAt) >= blockAfter
	if blockLine <= len(a.head.system) {
		e := entry{id: "Block notifications", act: true, off: !a.heldKnown}
		switch {
		case !a.blockKnown:
			e.text = "nothing is known of the prompt: the workspace is too old, or not connected"
		case !a.heldKnown:
			e.text = "the workspace is too old for this: update it first"
		case a.held:
			e.id, e.text = "Unblock notifications", "you blocked them; those that wait come then"
			if a.block != "" {
				e.text += ", but a key or unsent text blocks them too"
			}
		default:
			e.text = "hold the platform's messages until you unblock them; your own prompts still go to the agent"
		}
		a.head.system = append(a.head.system[:blockLine:blockLine], e)
		if a.block != "" && !a.held {
			e := entry{id: "Unblock notifications", act: true}
			if a.block == "MENU" {
				e.text = "a key may have opened a menu; only choose this when none is open"
			} else {
				e.text = "a key or unsent text blocks them; only choose this when the prompt is empty, or a message is sent with your text"
			}
			a.head.system = append(a.head.system, e)
		}
	}
	return a.head.blocked != before || a.head.held != held
}

// act does what the line of the list says.
func (a *agent) act(line int) {
	switch {
	case line >= len(a.head.system) || !a.head.system[line].act || a.head.system[line].off:
	case line == blockLine:
		if to, ok := a.term.(interface{ blockNotifications(bool) }); ok {
			to.blockNotifications(!a.held)
		}
		a.head.open = noTile
	case line == unblockLine:
		if to, ok := a.term.(interface{ freePrompt() }); ok {
			to.freePrompt()
		}
		a.head.open = noTile
	default:
		a.openUpdateMenu()
	}
}

// openUpdateMenu opens the F12 right-hand submenu with the update summary,
// warnings, and dedicated choices (including `Update qits only` when both
// workspace and qits have updates, with `Update workspace and qits` selected by default).
func (a *agent) openUpdateMenu() {
	q := a.updateQuestion()
	if q == nil {
		return
	}
	a.cancelPendingQuestion()
	a.crew.asks = q
	a.head.open = systemTile
	a.head.selected = 1

	var items []subItem
	items = append(items, subItem{label: q.text, info: true, warn: strings.Contains(q.text, "Working now:") || strings.Contains(q.text, "Lost too:")})
	switch {
	case q.box && q.qits != "":
		items = append(items,
			subItem{id: "update-both", label: "Update workspace and qits"},
			subItem{id: "update-qits", label: "Update qits only"},
			subItem{id: "cancel", label: "Cancel"},
		)
	case q.box:
		items = append(items,
			subItem{id: "update-workspace", label: "Update workspace"},
			subItem{id: "cancel", label: "Cancel"},
		)
	default:
		items = append(items,
			subItem{id: "update-qits", label: "Update qits"},
			subItem{id: "cancel", label: "Cancel"},
		)
	}
	pane := &subPane{
		anchor: 1,
		items:  items,
		hint:   " ↑↓ choose · Enter or click updates · ← or Esc back ",
	}
	pane.clamp()
	a.head.subKind = subUpdate
	a.head.sub2Kind = sub2None
	a.head.sub1 = pane
	a.head.sub2 = nil
}

// updateQuestion is nil when there is nothing to update, or not now.
func (a *agent) updateQuestion() *question {
	c := a.crew
	i := slices.IndexFunc(c.agents, func(one placed) bool { return one.ID == c.at.ID })
	if i < 0 || c.w == nil || c.parting != "" || c.opening {
		return nil
	}
	one := c.agents[i]
	q := &question{update: true, of: one, w: c.w, from: a.source, qits: c.newest, box: one.Outdated}
	if !q.box {
		if q.qits == "" {
			return nil
		}
		q.text = "Update qits from " + c.l.call.Version + " to " + q.qits + "? It starts again in this terminal. The agents go on."
		return q
	}
	text := "Update workspace " + one.Workspace + " from " + one.Daemon + " to " + one.Image + "? Its agents stop, and go on in a new container. Files and conversations stay."
	if q.qits != "" {
		text += " Before that, qits goes to " + q.qits + " and starts again in this terminal."
	}
	var busy, drafts []string
	for _, other := range c.agents {
		if other.Running && other.Activity == "BUSY" {
			busy = append(busy, other.called())
		}
		if b := a.boxes[other.ID]; c.drafts[other.ID] != nil || b != nil && len(b.glyphs) > 0 {
			drafts = append(drafts, other.called())
		}
	}
	if len(busy) > 0 {
		text += " Working now: " + strings.Join(busy, ", ") + ". The current step is lost, and what runs in the background; then the agent is told to go on."
	}
	if len(drafts) > 0 {
		text += " Lost too: what you typed and did not send to " + strings.Join(drafts, ", ") + "."
	}
	q.text = text
	return q
}

func (a *agent) pickUpdateAction(ctx context.Context, idx int) {
	q := a.crew.asks
	if q == nil || !q.update || a.head.sub1 == nil || idx < 0 || idx >= len(a.head.sub1.items) {
		return
	}
	choice := a.head.sub1.items[idx]
	if choice.info {
		return
	}
	a.crew.asks = nil
	a.head.closeSub()
	switch choice.id {
	case "cancel":
		return
	case "update-qits":
		a.head.open = noTile
		only := *q
		only.box = false
		a.update(ctx, &only)
	case "update-both", "update-workspace":
		a.head.open = noTile
		a.update(ctx, q)
	}
}

// goOnWithin is how long the new qits waits to hear of the workspace. Later the
// person would not expect that their agents stop.
const goOnWithin = time.Minute

// goOn goes on with the update that the qits before this one began, once. It
// waits while the platform does not say how the workspace is.
func (a *agent) goOn(ctx context.Context) {
	c, id := a.crew, a.goesOn
	i := slices.IndexFunc(c.agents, func(one placed) bool { return one.ID == c.at.ID })
	switch {
	case c.at.Workspace != id:
		a.head.news = "workspace " + id + " is not updated: you left it "
	case c.opening || c.parting != "" || c.asks != nil || i < 0 || c.agents[i].Daemon == "":
		if time.Now().Before(a.goesOnUntil) {
			return
		}
		a.head.news = "workspace " + id + " is not updated: its version is not known. F12 tries again "
	default:
		if q := a.updateQuestion(); q != nil && q.box {
			q.qits = "" // this is the new one
			a.update(ctx, q)
		}
	}
	a.goesOn = ""
}

// update shows the pending screen until the agent runs in the new container, or
// until the new qits takes over: that one updates the workspace.
func (a *agent) update(ctx context.Context, q *question) {
	c, one, w, from := a.crew, q.of, q.w, q.from
	a.goesOn = ""
	if c.opening || c.w != w { // the terminal went elsewhere since the question
		a.head.news = "workspace " + w.id + " is not updated: you left it "
		return
	}
	if !one.Running { // the workspace runs, so somebody else does
		if i := slices.IndexFunc(c.agents, func(other placed) bool { return other.Running }); i >= 0 {
			one = c.agents[i]
		}
	}
	title := "Updating workspace " + w.id + " to " + one.Image
	if !q.box {
		title = "Updating qits to " + q.qits
	}
	show := &pending{title: title, since: time.Now(),
		foot: "Files and conversations stay. F3 and F4 show other agents meanwhile."}
	c.updates.Add(1)
	a.leave(ctx, one, "", show, func() opened {
		defer c.updates.Done()
		failed := ""
		if q.qits != "" {
			show.says("Getting qits " + q.qits)
			program, err := renewQits(ctx, c.l.call)
			if err == nil {
				args := []string{"agents", "adhoc", "restore", q.of.Name}
				if q.box {
					args = append(args, "--update")
				}
				return opened{restart: &handwritten.Restart{Program: program, Args: args}}
			}
			failed = "qits is not updated: " + safetext.Line(err.Error()) + " "
		}
		if !q.box {
			return opened{at: one, site: w, source: from, news: failed}
		}
		next := c.updated(ctx, w, one, from, show)
		next.news = failed + next.news
		if next.err != nil && failed != "" && ctx.Err() == nil {
			next.err = failure.Failedf("%v %s", next.err, strings.TrimSpace(failed))
		}
		return next
	})
}

// updated is the agent after the update, or where it was when there was none.
func (c *crew) updated(ctx context.Context, w *workspace, one placed, from source, show *pending) opened {
	own := *w
	own.replaces(c.l.call, c.l.all)
	began, err := own.update(ctx, one, c.l.call.Spawn, show)
	if err != nil && !began {
		return opened{at: one, site: w, source: from, news: safetext.Line(err.Error()) + " "}
	}
	if err != nil {
		return opened{err: err}
	}
	at, next, err := c.moved(ctx, w, one, show)
	return opened{at: at, site: next, source: from, err: err}
}
