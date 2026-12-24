package adhoc

import (
	"context"
	"slices"
	"strings"
	"time"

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
		update.off, update.text = false, "to "+one.Image+", also while its agents work; asks first"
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
	if a.head.open == systemTile && a.head.selected == 0 { // it was opened before this was known
		a.head.selected = 1
	}
}

// act does what the line of the list says.
func (a *agent) act(line int) {
	if line < len(a.head.system) && a.head.system[line].act && !a.head.system[line].off {
		a.askUpdate()
	}
}

// askUpdate asks whether the workspace is to be updated now.
func (a *agent) askUpdate() {
	c := a.crew
	i := slices.IndexFunc(c.agents, func(one placed) bool { return one.ID == c.at.ID })
	if i < 0 || c.w == nil || c.parting != "" || c.opening {
		return
	}
	one := c.agents[i]
	text := "Update workspace " + one.Workspace + " from " + one.Daemon + " to " + one.Image + "? Its agents stop, and go on in a new container. Files and conversations stay."
	var busy, drafts []string
	for _, other := range c.agents {
		if other.Running && other.Activity == "BUSY" {
			busy = append(busy, other.Name)
		}
		if c.drafts[other.ID] != nil {
			drafts = append(drafts, other.Name)
		}
	}
	if len(busy) > 0 {
		text += " Working now: " + strings.Join(busy, ", ") + ". The current step is lost, and what runs in the background; then the agent is told to go on."
	}
	if len(drafts) > 0 {
		text += " Lost too: what you typed and did not send to " + strings.Join(drafts, ", ") + "."
	}
	a.head.open = noTile
	a.asks(&question{update: true, of: one, w: c.w, from: a.source, text: text})
}

func (a *agent) replyUpdate(ctx context.Context, t token) {
	q := a.crew.asks
	yes := t.key == "enter" || isKey(t.raw, 'y')
	if !yes && t.key != "escape" && !isKey(t.raw, 'n') {
		return
	}
	a.crew.asks, a.head.question = nil, ""
	if yes {
		a.update(ctx, q)
	}
}

// update shows the pending screen until the agent runs in the new container.
func (a *agent) update(ctx context.Context, q *question) {
	c, one, w, from := a.crew, q.of, q.w, q.from
	if c.opening || c.w != w { // the terminal went elsewhere since the question
		a.head.news = "workspace " + w.id + " is not updated: you left it "
		return
	}
	if !one.Running { // the workspace runs, so somebody else does
		if i := slices.IndexFunc(c.agents, func(other placed) bool { return other.Running }); i >= 0 {
			one = c.agents[i]
		}
	}
	show := &pending{title: "Updating workspace " + w.id + " to " + one.Image, since: time.Now(),
		foot: "Files and conversations stay. F3 and F4 show other agents meanwhile."}
	c.updates.Add(1)
	a.leave(ctx, one, "", show, func() opened {
		defer c.updates.Done()
		return c.updated(ctx, w, one, from, show)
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
