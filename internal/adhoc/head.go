package adhoc

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The tiles.
const (
	noTile = iota
	workTile
	requestTile
	waitTile
	agentTile
	placeTile
	systemTile
	messageTile
	imageTile
	voiceTile
)

// The first-level submenu kinds.
const (
	subNone    = iota
	subHarness // F3 `new agent` / `new agent (admin)` -> harness picker directly
	subActions // F3 existing agent -> action menu (Transition ›, Cancel transition, Delete ›)
	subUpdate  // F12 `Update … ›` -> update confirmation / options
)

// The second-level submenu kinds (to the right of subActions).
const (
	sub2None       = iota
	sub2Transition // F3 agent -> Transition › -> backend transition targets
	sub2Delete     // F3 agent -> Delete › -> delete / stop / resolve confirmation
)

// subItem is one row inside a right-hand submenu.
// When info is true, it is a non-selectable detail or warning line above the choices.
type subItem struct {
	id        string
	label     string
	baseLabel string // backend target label without quota suffix
	desc      string // optional description surfaced in the hint bar while selected
	info      bool
	warn      bool
}

// subPane is one right-hand submenu level attached to the main list (level 1)
// or to the previous submenu (level 2).
type subPane struct {
	anchor   int
	selected int
	items    []subItem
	hint     string
}

func (p *subPane) firstSelectable() int {
	for i, it := range p.items {
		if !it.info {
			return i
		}
	}
	return -1
}

func (p *subPane) clamp() {
	if p == nil || len(p.items) == 0 {
		return
	}
	if p.selected < 0 || p.selected >= len(p.items) || p.items[p.selected].info {
		if first := p.firstSelectable(); first >= 0 {
			p.selected = first
		} else {
			p.selected = 0
		}
	}
}

func (p *subPane) move(by int) {
	if p == nil || len(p.items) == 0 {
		return
	}
	p.clamp()
	if by < -1 { // Home -> first selectable
		if first := p.firstSelectable(); first >= 0 {
			p.selected = first
		}
		return
	}
	if by > 1 { // End -> last selectable
		for i := len(p.items) - 1; i >= 0; i-- {
			if !p.items[i].info {
				p.selected = i
				return
			}
		}
		return
	}
	step := sign(by)
	if step == 0 {
		return
	}
	for next := p.selected + step; next >= 0 && next < len(p.items); next += step {
		if !p.items[next].info {
			p.selected = next
			return
		}
	}
}

func (p *subPane) current() (subItem, bool) {
	if p == nil {
		return subItem{}, false
	}
	p.clamp()
	if p.selected < 0 || p.selected >= len(p.items) || p.items[p.selected].info {
		return subItem{}, false
	}
	return p.items[p.selected], true
}

// head is the heading over the harness: a line with the names, one with the
// tiles, and below them the list of the tile that is on.
type head struct {
	name       string
	title      string // what people see it called; "" is its name
	admin      bool   // it is an admin agent
	web        bool   // running inside a browser terminal (--web)
	landing    string // the address of the landing app
	lists      lists
	loaded     bool
	offline    bool
	note       string  // in place of all other news
	removal    string  // how the removal of the agent stands; it hides no news
	login      string  // what is wrong with Claude's login
	unheard    bool    // a message waits until the person sends their prompt
	blocked    bool    // the next message would wait, for what the person did at the prompt
	held       bool    // the person blocked the platform's messages
	old        string  // that the workspace's daemon is outdated, and what comes of it
	brief      string  // the same in a few words
	stuck      bool    // it is not replaced by itself: the person has to do something
	pending    bool    // the agent is not there yet: nothing is known of its work
	news       string  // of an agent that is to be shown, until the next key
	crew       []entry // the agents of the workspace
	agents     int     // how many there are
	number     int     // of the one that is shown, 0 when there is no workspace
	calls      bool    // another one has ended its turn and the person has not looked yet
	places     []entry // the workspaces
	branches   []entry // that have no request
	waits      []entry // what the agent waits for
	heard      bool    // the platform told them
	system     []entry // the workspace of the agent, and what can be done with it
	branchNote string  // in place of them, or about the rest
	pushes     bool    // the platform tells what the agent pushes
	place      string  // the machine of the one that is shown
	alarm      bool    // an agent in another workspace needs somebody

	open       int    // the tile, whose list has the keys while it is open
	boxOpen    bool   // the compose box below the harness is open
	imageOpen  bool   // the F7 image preview popup is open
	pitchNew   bool   // a newer agent pitch is waiting for F7 on the active discussion target
	voiceAgent string // pinned F8 Voice Live agent label when active, "" when idle
	selected   int
	top        int
	sub1       *subPane // first-level right-hand submenu (F3 or F12)
	sub2       *subPane // second-level right-hand submenu (F3 Transition or Delete)
	subKind    int      // subHarness, subActions, or subUpdate
	sub2Kind   int      // sub2Transition or sub2Delete
	subAdmin   bool     // for subHarness: it is the one for an admin agent
	subAgentID string   // for subActions: the agent that owns the submenu

	spots  []spot // where the tiles are on the menu bar
	links  []spot // where the ids are, below it
	height int
}

// spot is a place that takes a click; row counts from 1 as columns do.
type spot struct {
	row, from, to int
	tile, entry   int
	menu          bool // true for a tile on the menu bar, false for an entry in its list
	sub           bool // true for rows inside a right-hand submenu
	subLevel      int  // 1 for the first-level submenu, 2 for the nested submenu
}

// mostReason is how many lines the removal of the agent may take in a high window.
const mostReason = 4

// noAgent is the name while no agent is shown.
const noAgent = "qits"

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
		if !h.pushes || !h.loaded {
			return h.lists.requests
		}
		title := entry{title: true, text: "Branches without a release request"}
		if h.branchNote != "" {
			title.text += ": " + h.branchNote
		}
		return append(append(slices.Clone(h.lists.requests), title), h.branches...)
	case waitTile:
		return h.waits
	case agentTile:
		return h.crew
	case placeTile:
		return h.places
	case systemTile:
		return h.system
	}
	return nil
}

// sub2Hint returns the hint text for the open second-level submenu, preferring
// the highlighted item's description when present.
func (h *head) sub2Hint() string {
	if h.sub2 == nil {
		return ""
	}
	if cur, ok := h.sub2.current(); ok && cur.desc != "" {
		return " " + cur.desc + " · Enter or click transitions it · ← or Esc back "
	}
	return h.sub2.hint
}

// closeSub closes all open submenus.
func (h *head) closeSub() {
	h.sub1, h.sub2 = nil, nil
	h.subKind, h.sub2Kind, h.subAgentID = subNone, sub2None, ""
}

// closeSub2 closes only the second-level submenu.
func (h *head) closeSub2() {
	h.sub2, h.sub2Kind = nil, sub2None
}

// toggle opens the tile's list, or closes it.
func (h *head) toggle(tile int) {
	h.closeSub()
	if h.open == tile {
		h.open = noTile
		return
	}
	h.open, h.selected, h.top = tile, 0, 0
	if tile == systemTile {
		h.selected = max(0, slices.IndexFunc(h.system, func(e entry) bool { return e.act }))
	}
}

// opens says whether the entry has a page to open.
func (h *head) opens(e entry) bool { return (e.named() || e.wait) && under(h.landing, e.page) }

// named says whether the id has a form that is safe to give to the prompt.
func (e entry) named() bool {
	return qualified.MatchString(e.id) || e.branch && branchForm.MatchString(e.id)
}

func (h *head) move(by int) {
	if h.sub2 != nil {
		h.sub2.move(by)
		return
	}
	if h.sub1 != nil {
		h.sub1.move(by)
		return
	}
	list := h.entries()
	h.selected = max(0, min(len(list)-1, h.selected+by))
	for _, step := range []int{by, -by} { // a title is no choice
		for h.selected < len(list) && list[h.selected].title && h.selected+sign(step) >= 0 && h.selected+sign(step) < len(list) {
			h.selected += sign(step)
		}
	}
}

func (h *head) scroll(by int) { h.top += by } // render bounds it

// rows is how many entries fit: the harness keeps most of the screen.
func rows(height int) int { return max(1, min(12, height/3)) }

type renderedSubRow struct {
	itemIdx int
	text    string
	info    bool
	warn    bool
}

// layoutPane turns a subPane's items into wrapped visual rows bounded by maxW,
// returning the rows, the pane's width, and a map from item index to first visual row.
func layoutPane(p *subPane, maxW int) (out []renderedSubRow, paneW int, itemRow []int) {
	p.clamp()
	itemRow = make([]int, len(p.items))
	infoMax := max(12, maxW-2) // " " + text + " "
	for idx, it := range p.items {
		itemRow[idx] = len(out)
		if it.info {
			lines := wrapped(it.label, infoMax)
			for _, l := range lines {
				if l == "" {
					continue
				}
				out = append(out, renderedSubRow{itemIdx: idx, text: l, info: true, warn: it.warn})
				paneW = max(paneW, cells(l)+2)
			}
			continue
		}
		out = append(out, renderedSubRow{itemIdx: idx, text: it.label})
		paneW = max(paneW, cells(it.label)+4) // "▸ " + label + " "
	}
	paneW = min(maxW, paneW)
	return out, paneW, itemRow
}

// render makes the lines, exactly as wide as the terminal.
func (h *head) render(width, height int) []string {
	h.spots, h.links = nil, nil
	var out []string
	var line *strip
	tileRow := 1
	// The names have a line of their own above the tiles, so that the tiles never move (qits-5853, qits-5981).
	if h.name != noAgent {
		tileRow = 2
		line = &strip{width: width}
		name, room := "", width-2
		if h.title != "" && besideTitle(h.title, h.name) != "" {
			name = "· " + h.name + " "
			room = max(20, room-cells(name)) // a long title gives way to the name
		}
		line.put(bar+strong, " "+clipped(cmp.Or(h.title, h.name), room)+" ")
		if name != "" && line.used+cells(name) <= width {
			line.put(bar+faint, name)
		}
	}

	tiles := &strip{width: width}
	if h.admin {
		tiles.put("\x1b[48;5;94;38;5;231m", " admin ")
	}
	put := func(which int, text, alarm string) {
		if tiles.used > 0 {
			tiles.put(bar, " ")
		}
		style := "\x1b[48;5;239;38;5;252m"
		if h.open == which || (which == messageTile && h.boxOpen) || (which == imageTile && h.imageOpen) {
			style = "\x1b[48;5;111;38;5;234m"
		} else if alarm != "" {
			style = alarm
		}
		from := tiles.used + 1
		tiles.put(style, " "+text+" ")
		h.spots = append(h.spots, spot{row: tileRow, from: from, to: tiles.used, tile: which, menu: true})
	}
	tile := func(which int, key, noun string, list []entry, loaded bool) {
		n, alarm := 0, false
		for _, e := range list {
			// Work that is closed and requests that have ended are off the agent's hands.
			if !e.ended {
				n++
			}
			alarm = alarm || e.alarm
		}
		count := fmt.Sprint(n)
		if !loaded {
			count = "…"
		}
		style := ""
		if alarm {
			style = "\x1b[48;5;88;38;5;231m"
		}
		put(which, key+" "+count+" "+noun, style)
	}
	if h.name != noAgent && !h.pending {
		tile(workTile, "F1", "work", h.lists.work, h.loaded)
		tile(requestTile, "F2", "rr", h.lists.requests, h.loaded)
	}
	if h.number > 0 {
		text := fmt.Sprintf("F3 agent %d", h.number)
		if n := max(h.agents, h.number); n > 1 {
			text += fmt.Sprintf(" of %d", n)
		}
		style := ""
		if h.calls {
			style = "\x1b[48;5;28;38;5;231m"
		}
		put(agentTile, text, style)
	}
	if h.number > 0 || h.name == noAgent {
		text := "F4 workspaces"
		if h.place != "" {
			text = "F4 " + h.place
		}
		style := ""
		if h.alarm {
			style = "\x1b[48;5;88;38;5;231m"
		}
		put(placeTile, text, style)
	}
	const voiceActiveStyle = "\x1b[48;5;28;38;5;231m"
	const pitchNewStyle = "\x1b[48;5;28;38;5;231m"
	imgStyle := ""
	if h.pitchNew {
		imgStyle = pitchNewStyle
	}
	tileCost := func(text string) int {
		if tiles.used > 0 {
			return 3 + cells(text)
		}
		return 2 + cells(text)
	}
	if h.number > 0 && !h.pending {
		tile(waitTile, "F5", map[bool]string{true: "wait", false: "waits"}[len(h.waits) == 1], h.waits, h.heard)
		if !h.web && h.voiceAgent != "" {
			fullVoice := "F8 voice: " + clipped(h.voiceAgent, 18)
			const shortVoice = "F8 voice ●"
			const msgText, imgText, sysText = "F6 message", "F7 image", "F12 system"
			room := width - tiles.used
			msgCost, imgCost, sysCost := 3+cells(msgText), 3+cells(imgText), 3+cells(sysText)
			fullCost, shortCost := 3+cells(fullVoice), 3+cells(shortVoice)
			switch {
			case msgCost+imgCost+fullCost+sysCost <= room:
				put(messageTile, msgText, "")
				put(imageTile, imgText, imgStyle)
				put(voiceTile, fullVoice, voiceActiveStyle)
				put(systemTile, sysText, "")
			case msgCost+imgCost+fullCost <= room:
				put(messageTile, msgText, "")
				put(imageTile, imgText, imgStyle)
				put(voiceTile, fullVoice, voiceActiveStyle)
			case msgCost+imgCost+shortCost <= room:
				put(messageTile, msgText, "")
				put(imageTile, imgText, imgStyle)
				put(voiceTile, shortVoice, voiceActiveStyle)
			case msgCost+shortCost <= room:
				put(messageTile, msgText, "")
				put(voiceTile, shortVoice, voiceActiveStyle)
			case shortCost <= room:
				put(voiceTile, shortVoice, voiceActiveStyle)
			case msgCost <= room:
				put(messageTile, msgText, "")
			}
		} else if text := "F6 message"; tiles.used+3+cells(text) <= width {
			put(messageTile, text, "")
			if text := "F7 image"; tiles.used+3+cells(text) <= width {
				put(imageTile, text, imgStyle)
				if h.web {
					if text := "F12 system"; tiles.used+3+cells(text) <= width { // the first to go
						put(systemTile, text, "")
					}
				} else if text := "F8 voice"; tiles.used+3+cells(text) <= width {
					put(voiceTile, text, "")
					if text := "F12 system"; tiles.used+3+cells(text) <= width { // the first to go
						put(systemTile, text, "")
					}
				}
			}
		}
	} else if !h.web && h.voiceAgent != "" {
		fullVoice := "F8 voice: " + clipped(h.voiceAgent, 18)
		const shortVoice = "F8 voice ●"
		if tiles.used+tileCost(fullVoice) <= width {
			put(voiceTile, fullVoice, voiceActiveStyle)
		} else if tiles.used+tileCost(shortVoice) <= width {
			put(voiceTile, shortVoice, voiceActiveStyle)
		}
	}
	if line == nil {
		line = tiles
	}
	right, tone := "", faint
	if h.old != "" {
		right = "● " + h.old + " "
		if safetext.Cells(right) > width-line.used-1 { // the versions give way
			right = "● " + h.brief + " "
		}
		if h.stuck {
			tone = red
		}
	}
	switch {
	case h.unheard && !h.held:
		right, tone = "● message waits: send a prompt ", red
	case h.held, h.blocked:
		right, tone = "● notifications blocked ", red
	}
	if h.offline {
		right = "platform not reachable "
	}
	if note := cmp.Or(h.news, h.note, h.login); note != "" {
		right, tone = note, faint
	}
	stands := h.removal
	if right == "" && safetext.Cells(stands) <= width-line.used {
		right, stands = stands, ""
	}
	below := "" // what does not fit beside the names gets a line of its own
	if need := safetext.Cells(right); need > width-line.used {
		right, below = "", right
	}
	line.fill(bar, safetext.Cells(right))
	line.put(bar+tone, right)
	out = append(out, line.end())
	if h.name != noAgent {
		tiles.fill(bar, 0)
		out = append(out, tiles.end())
	}
	if below != "" {
		line := &strip{width: width}
		line.put(bar+tone, " "+below)
		line.fill(bar, 0)
		out = append(out, line.end())
	}
	if stands != "" {
		texts := wrapped(stands, width-2)
		if most := min(mostReason, rows(height)); len(texts) > most {
			texts = append(texts[:most-1:most-1], "… all of it: `qits agents adhoc list`")
		}
		for _, text := range texts {
			line := &strip{width: width}
			line.put(bar+faint, " "+text)
			line.fill(bar, 0)
			out = append(out, line.end())
		}
	}
	if h.open == noTile {
		h.height = len(out)
		return out
	}

	list, room := h.entries(), rows(height)
	h.selected = max(0, min(len(list)-1, h.selected))
	h.top = max(min(h.top, h.selected), h.selected-room+1) // the selection stays in sight
	h.top = max(0, min(h.top, len(list)-room))
	last := min(len(list), h.top+room)
	// The branches have columns of their own.
	var ids, states [2]int
	of := func(e entry) int {
		if e.branch {
			return 1
		}
		return 0
	}
	for _, e := range list {
		ids[of(e)], states[of(e)] = max(ids[of(e)], cells(e.id)), max(states[of(e)], cells(e.status))
	}
	if len(list) == 0 || list[0].title {
		line := &strip{width: width}
		text := "No work items yet. Tell the agent to take one: “take qits-123”."
		if h.open == requestTile {
			text = "No release requests yet. Those with a branch of this agent's items show up here."
		}
		if h.open == waitTile && h.heard {
			text = "It waits for nothing. An agent that expects something, such as a release, tells the platform to wake it."
		} else if !h.loaded || h.open >= waitTile {
			text = "Loading …"
		}
		line.put(reset+faint, "  "+text)
		out = append(out, line.end())
	}

	showSub1 := (h.open == agentTile || h.open == systemTile) && h.sub1 != nil && len(h.sub1.items) > 0 && h.sub1.anchor >= h.top && h.sub1.anchor < last
	showSub2 := showSub1 && h.sub2 != nil && len(h.sub2.items) > 0
	var rows1, rows2 []renderedSubRow
	var itemRow1 []int
	sub1Col, sub1W, sub2W, anchor1Row, anchor2Row := 0, 0, 0, -1, -1
	if showSub1 {
		anchor1Row = h.sub1.anchor - h.top
		preferredCol := 2 + ids[0] + 4
		if showSub2 {
			max1W := max(16, min(28, width/3))
			rows1, sub1W, itemRow1 = layoutPane(h.sub1, max1W)
			roomFor2 := max(24, width-min(preferredCol, 26)-2-sub1W-2)
			max2W := min(width-sub1W-4, max(roomFor2, 24))
			if max2W < 16 {
				max2W = max(12, width-sub1W-4)
			}
			rows2, sub2W, _ = layoutPane(h.sub2, max2W)
			sub2Anchor := max(0, min(len(itemRow1)-1, h.sub2.anchor))
			anchor2Row = anchor1Row + itemRow1[sub2Anchor]
			sub1Col = min(preferredCol, max(0, width-sub1W-2-sub2W-2))
		} else {
			max1W := min(width-2, max(24, width-min(preferredCol, width/2)-2))
			rows1, sub1W, _ = layoutPane(h.sub1, max1W)
			sub1Col = min(preferredCol, max(0, width-sub1W-2))
		}
	}
	totalRows := last - h.top
	if showSub1 {
		totalRows = max(totalRows, anchor1Row+len(rows1))
	}
	if showSub2 {
		totalRows = max(totalRows, anchor2Row+len(rows2))
	}
	drawSubRow := func(line *strip, rr renderedSubRow, paneW, selectedIdx int, active bool, level int) {
		line.put(reset+faint, "│ ")
		if rr.info {
			style := reset + "\x1b[48;5;236;38;5;244m"
			if rr.warn {
				style = reset + "\x1b[48;5;236;38;5;203m"
			}
			cell := " " + rr.text
			pad := max(1, paneW-cells(cell))
			line.put(style, cell+strings.Repeat(" ", pad))
			return
		}
		subBase, subMark := reset+"\x1b[48;5;236;38;5;252m", "  "
		if rr.itemIdx == selectedIdx {
			if active {
				subBase, subMark = reset+"\x1b[48;5;111;38;5;234m", "▸ "
			} else {
				subBase, subMark = reset+"\x1b[48;5;238;38;5;255m", "▸ "
			}
		}
		from := line.used + 1
		cell := subMark + rr.text
		pad := max(1, paneW-cells(cell))
		line.put(subBase, cell+strings.Repeat(" ", pad))
		to := line.used
		h.links = append(h.links, spot{row: len(out) + 1, from: from, to: to, tile: h.open, entry: rr.itemIdx, sub: true, subLevel: level})
	}

	for r := 0; r < totalRows; r++ {
		i := h.top + r
		hasSub1 := showSub1 && r >= anchor1Row && r < anchor1Row+len(rows1)
		hasSub2 := showSub2 && r >= anchor2Row && r < anchor2Row+len(rows2)
		line := &strip{width: width}
		var left *strip
		if hasSub1 || hasSub2 {
			left = &strip{width: sub1Col}
		} else {
			left = line
		}
		if i < last {
			e := list[i]
			if e.title {
				left.put(reset+faint, "── "+e.text+" ")
				left.put(reset+faint, strings.Repeat("─", max(0, left.width-left.used)))
			} else {
				base, mark := reset, "  "
				if i == h.selected {
					base, mark = reset+"\x1b[48;5;238m", "▸ "
				}
				left.put(base, mark)
				from := left.used + 1
				if h.opens(e) {
					left.link(base+"\x1b[4m"+blue, e.id, e.page)
				} else {
					left.put(base+map[bool]string{true: faint, false: blue}[e.off], e.id)
				}
				h.links = append(h.links, spot{row: len(out) + 1, from: from, to: left.used, tile: h.open, entry: i})
				colour := plain
				switch {
				case e.alarm:
					colour = red
				case e.ended:
					colour = green
				}
				left.put(base, strings.Repeat(" ", max(0, ids[of(e)]-cells(e.id))+2))
				left.put(base+colour, e.status+strings.Repeat(" ", max(0, states[of(e)]-cells(e.status))+2))
				text := base
				if e.ended || e.off {
					text += faint
				}
				left.put(text, e.text)
				left.fill(base, 0)
			}
		} else {
			left.fill(reset, 0)
		}
		if hasSub1 || hasSub2 {
			line.out.WriteString(left.out.String())
			line.used = left.used
			if hasSub1 {
				drawSubRow(line, rows1[r-anchor1Row], sub1W, h.sub1.selected, !showSub2, 1)
			} else if hasSub2 {
				line.put(reset, strings.Repeat(" ", 2+sub1W))
			}
			if hasSub2 {
				drawSubRow(line, rows2[r-anchor2Row], sub2W, h.sub2.selected, true, 2)
			}
			line.fill(reset, 0)
		}
		out = append(out, line.end())
	}
	hint := " ↑↓ choose · Enter or a click opens it · Space puts the id into the prompt · Esc back "
	switch {
	case showSub2 && h.sub2Hint() != "":
		hint = h.sub2Hint()
	case showSub1 && h.sub1.hint != "":
		hint = h.sub1.hint
	case h.open == agentTile:
		if h.web {
			hint = " 1–9, 0 or Enter shows the agent, the others go on · → actions · Delete removes it · Esc back "
		} else {
			hint = " 1–9, 0 or Enter shows the agent, the others go on · → actions · Delete removes it · q closes qits · Esc back "
		}
	case h.open == placeTile:
		if h.web {
			hint = " 1–9, 0 or Enter goes there · Esc back "
		} else {
			hint = " 1–9, 0 or Enter goes there · q closes qits, all agents go on working · Esc back "
		}
	case h.open == systemTile:
		hint = " ↑↓ choose · → or Enter opens/does it · Esc back "
	}
	if hidden := len(list) - (last - h.top); hidden > 0 {
		hint = fmt.Sprintf(" %d–%d of %d ·%s", h.top+1, last, len(list), hint)
	}
	rule := &strip{width: width}
	rule.put(reset+faint, "──"+hint)
	rule.put(reset+faint, strings.Repeat("─", max(0, width-rule.used)))
	out = append(out, rule.end())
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

// wrapped breaks a text between its words.
func wrapped(text string, width int) (out []string) {
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && cells(line)+1+cells(word) > width {
			out, line = append(out, line), ""
		}
		line = strings.TrimSpace(line + " " + word)
	}
	return append(out, line)
}

func sign(n int) int { return cmp.Compare(n, 0) }

// clipped is the text in at most n cells.
func clipped(text string, n int) string {
	text = safetext.Line(text)
	if safetext.Cells(text) <= n {
		return text
	}
	out, used := "", 0
	for _, r := range text {
		if used += safetext.RuneCells(r); used > n-1 {
			break
		}
		out += string(r)
	}
	return strings.TrimRight(out, " ") + "…"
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
