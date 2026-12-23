package adhoc

import (
	"cmp"
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The tiles.
const (
	noTile = iota
	workTile
	requestTile
	agentTile
	detachTile
)

// head is the heading over the harness: one line, and below it the list of
// the tile that is on.
type head struct {
	name    string
	landing string // the address of the landing app
	lists   lists
	loaded  bool
	offline bool
	note    string  // in place of all other news
	login   string  // what is wrong with Claude's login
	waiting int     // notices the harness has not had
	unheard bool    // a message waits until the person sends their prompt
	old     string  // that the workspace's daemon is outdated, and what comes of it
	stuck   bool    // it is not replaced by itself: the person has to do something
	news    string  // of an agent that is to be shown, until the next key
	crew    []entry // the agents of the workspace
	agents  int     // how many there are
	number  int     // of the one that is shown, 0 when there is no workspace
	calls   bool    // another one has finished and the person has not looked yet

	open     int  // the tile
	focused  bool // the keys go to the list
	selected int
	top      int

	spots  []spot // where the tiles are on the first line
	links  []spot // where the ids are, below it
	height int
}

// spot is a place that takes a click; row counts from 1 as columns do.
type spot struct {
	row, from, to int
	tile, entry   int
}

const (
	reset  = "\x1b[m"
	bar    = "\x1b[48;5;236;38;5;250m"
	strong = "\x1b[1;38;5;255m"
	faint  = "\x1b[38;5;244m"
	plain  = "\x1b[22;38;5;250m"
	red    = "\x1b[38;5;203m"
	green  = "\x1b[38;5;114m"
	blue   = "\x1b[38;5;111m"
)

// entries is the list that is open.
func (h *head) entries() []entry {
	switch h.open {
	case workTile:
		return h.lists.work
	case requestTile:
		return h.lists.requests
	case agentTile:
		return h.crew
	}
	return nil
}

// toggle opens the tile's list, or closes it.
func (h *head) toggle(tile int, focus bool) {
	if h.open == tile && h.focused == focus {
		h.open, h.focused = noTile, false
		return
	}
	if h.open != tile {
		h.selected, h.top = 0, 0
	}
	h.open, h.focused = tile, focus
}

// opens says whether the entry has a page to open.
func (h *head) opens(e entry) bool { return qualified.MatchString(e.id) && under(h.landing, e.page) }

func (h *head) move(by int) {
	n := len(h.entries())
	h.selected = max(0, min(n-1, h.selected+by))
}

func (h *head) scroll(by int) { h.top += by } // render bounds it

// rows is how many entries fit: the harness keeps most of the screen.
func rows(height int) int { return max(1, min(12, height/3)) }

// render makes the lines, exactly as wide as the terminal.
func (h *head) render(width, height int) []string {
	h.spots, h.links = nil, nil
	line := &strip{width: width}
	line.put(bar+strong, " "+h.name+" ")
	put := func(which int, text, alarm string) {
		line.put(bar, " ")
		style := "\x1b[48;5;239;38;5;252m"
		if h.open == which {
			style = "\x1b[48;5;111;38;5;234m"
		} else if alarm != "" {
			style = alarm
		}
		from := line.used + 1
		line.put(style, " "+text+" ")
		h.spots = append(h.spots, spot{row: 1, from: from, to: line.used, tile: which})
	}
	tile := func(which int, key, noun string, list []entry) {
		n, alarm := 0, false
		for _, e := range list {
			// Work that is closed is off the agent's hands; its requests are
			// what it has done so far.
			if !e.ended || which == requestTile {
				n++
			}
			alarm = alarm || e.alarm
		}
		count := fmt.Sprint(n)
		if !h.loaded {
			count = "…"
		}
		style := ""
		if alarm {
			style = "\x1b[48;5;88;38;5;231m"
		}
		put(which, key+" "+count+" "+noun, style)
	}
	tile(workTile, "F1", "work", h.lists.work)
	tile(requestTile, "F2", "rr", h.lists.requests)
	if h.number > 0 {
		text := fmt.Sprintf("F3 agent %d", h.number)
		if h.agents > 1 {
			text += fmt.Sprintf(" of %d", h.agents)
		}
		style := ""
		if h.calls {
			style = "\x1b[48;5;28;38;5;231m"
		}
		put(agentTile, text, style)
		put(detachTile, "F4 detach", "")
	}
	right, tone := "", faint
	if h.waiting > 0 {
		right = fmt.Sprintf("● %d for the agent ", h.waiting)
	}
	if h.old != "" {
		right = "● " + h.old + " "
		if safetext.Cells(right) > width-line.used-1 { // the versions give way
			right = "● daemon outdated: replaced when all are idle "
			if h.stuck {
				right = "● daemon outdated: stop the agents, then restore "
			}
		}
		if h.stuck {
			tone = red
		}
	}
	if h.unheard {
		right, tone = "● message waits: send a prompt ", red
	}
	if h.offline {
		right = "platform not reachable "
	}
	if note := cmp.Or(h.news, h.note, h.login); note != "" {
		right, tone = note, faint
	}
	line.fill(bar, safetext.Cells(right))
	line.put(bar+tone, right)
	out := []string{line.end()}
	if h.open == noTile {
		h.height = len(out)
		return out
	}

	list, room := h.entries(), rows(height)
	h.selected = max(0, min(len(list)-1, h.selected))
	if h.focused { // the selection stays in sight
		h.top = max(min(h.top, h.selected), h.selected-room+1)
	}
	h.top = max(0, min(h.top, len(list)-room))
	last := min(len(list), h.top+room)
	ids, states := 0, 0
	for _, e := range list {
		ids, states = max(ids, cells(e.id)), max(states, cells(e.status))
	}
	if len(list) == 0 {
		line := &strip{width: width}
		text := "No work items yet. Tell the agent to take one: “take qits-123”."
		if h.open == requestTile {
			text = "No release requests yet. Those with a branch of this agent's items show up here."
		}
		if !h.loaded || h.open == agentTile {
			text = "Loading …"
		}
		line.put(reset+faint, "  "+text)
		out = append(out, line.end())
	}
	for i := h.top; i < last; i++ {
		e, line := list[i], &strip{width: width}
		base, mark := reset, "  "
		if h.focused && i == h.selected {
			base, mark = reset+"\x1b[48;5;238m", "▸ "
		}
		line.put(base, mark)
		from := line.used + 1
		if h.opens(e) {
			line.link(base+"\x1b[4m"+blue, e.id, e.page)
		} else {
			line.put(base+blue, e.id)
		}
		h.links = append(h.links, spot{row: len(out) + 1, from: from, to: line.used, tile: h.open, entry: i})
		colour := plain
		switch {
		case e.alarm:
			colour = red
		case e.ended:
			colour = green
		}
		line.put(base, strings.Repeat(" ", ids-cells(e.id)+2))
		line.put(base+colour, e.status+strings.Repeat(" ", states-cells(e.status)+2))
		text := base
		if e.ended {
			text += faint
		}
		line.put(text, e.text)
		line.fill(base, 0)
		out = append(out, line.end())
	}
	hint := " click an id to open it "
	if h.open == agentTile {
		hint = " 1–9, 0 or Enter shows the agent · the others go on working · Esc back "
	} else if h.focused {
		hint = " ↑↓ choose · Enter opens it · Space puts the id into the prompt · Esc back to the agent "
	}
	if hidden := len(list) - (last - h.top); hidden > 0 {
		hint = fmt.Sprintf(" %d–%d of %d ·%s", h.top+1, last, len(list), hint)
	}
	below := &strip{width: width}
	below.put(reset+faint, "──"+hint)
	below.put(reset+faint, strings.Repeat("─", max(0, width-below.used)))
	out = append(out, below.end())
	h.height = len(out)
	return out
}

// at is the spot of a click.
func (h *head) at(m mouse) (spot, bool) {
	for _, one := range append(h.spots, h.links...) {
		if m.row == one.row && m.column >= one.from && m.column <= one.to {
			return one, true
		}
	}
	return spot{}, false
}

func cells(text string) int { return safetext.Cells(safetext.Line(text)) }

// strip is a line that is cut at the width of the terminal.
type strip struct {
	out         strings.Builder
	width, used int
}

// put draws a text of others too: only style can change the terminal.
func (s *strip) put(style, text string) {
	s.out.WriteString(style)
	text = safetext.Line(text)
	full := safetext.Cells(text) > s.width-s.used
	for _, r := range text {
		n := safetext.RuneCells(r)
		if full && s.used+n > s.width-1 {
			if s.used < s.width {
				s.out.WriteString("…")
				s.used++
			}
			return
		}
		s.out.WriteRune(r)
		s.used += n
	}
}

func (s *strip) link(style, text, page string) {
	s.out.WriteString("\x1b]8;;" + strings.ReplaceAll(safetext.Line(page), " ", "%20") + "\x1b\\")
	s.put(style, text)
	s.out.WriteString("\x1b]8;;\x1b\\")
}

// fill leaves room cells at the end.
func (s *strip) fill(style string, room int) {
	if n := s.width - s.used - room; n > 0 {
		s.put(style, strings.Repeat(" ", n))
	}
}

func (s *strip) end() string {
	s.fill("", 0)
	return s.out.String() + reset
}
