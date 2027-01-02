package tui

import (
	"fmt"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/choices"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// screen is what the upper box shows.
type screen int

const (
	list    screen = iota // commands, or the rows of one
	pick                  // the values of an argument
	field                 // one line to type
	history               // the commands of this session
	confirm               // a question before a command runs
)

const (
	listHint    = "↑↓ move · ⏎ choose · ␛ back · / search · ⌃R run · q quit"
	filterHint  = "type to filter · ⏎ choose · ␛ leave the filter"
	runningHint = "⌃C stop · ↑↓ move · ⏎ choose · ␛ back · q quit"
	historyHint = "⏎ run again · e edit · ␛ close"
	pickHint    = "type to search · ↑↓ move · ⏎ take · ⌃L refetch · ␛ leave unchanged"
	fieldHint   = "type the value · ⏎ accept · ␛ leave unchanged"
	confirmHint = "y run it · n or ␛ do not"

	loading    = "loading…"
	outsideCI  = "run outside CI? y/n"
	remembered = 50 // commands in the history
)

// app is the TUI without a terminal: keys go in, a view comes out. All it
// knows of a command is in the catalog.
type app struct {
	selection
	header     string
	inPlatform bool // where no browser is
	runner     *runner
	changed    func() // there is something new to paint

	screen    screen
	selected  int
	filtering bool
	filter    string
	message   string // until the next key
	above     int    // how many rows the output is scrolled up
	size      frame
	quit      bool

	editing *row
	typed   string
	note    string // about the open editor
	choices []choices.Choice

	known   map[string][]choices.Choice // by the command line that listed them
	asked   *question
	history []selection
}

// question is a list that a command is making. The app reads the answer only
// after done is closed.
type question struct {
	line    string
	done    chan struct{}
	choices []choices.Choice
	err     error
}

func newApp(root *catalog.Command, header string, inPlatform bool, r *runner) *app {
	return &app{selection: newSelection(root), header: header, inPlatform: inPlatform, runner: r,
		changed: r.changed, known: map[string][]choices.Choice{}, size: frame{width: minWidth, height: minHeight}}
}

// entry is an item of the list and what it stands for.
type entry struct {
	item
	child *catalog.Command
	row   *row
}

func (a *app) entries() []entry {
	var all []entry
	current := a.current()
	for _, asDecoration := range []bool{false, true} {
		for _, c := range current.Commands {
			if a.decoration(c) == asDecoration && offered(c) {
				summary := ""
				if len(c.Description) > 0 {
					summary = c.Description[0]
				}
				all = append(all, entry{item: item{name: c.Name, value: summary, dim: asDecoration}, child: c})
			}
		}
	}
	if current.Runs { // else its options are for the commands below it
		for _, r := range a.rows() {
			mark := ""
			if r.Required {
				mark = "*"
			}
			all = append(all, entry{item: item{mark: mark, name: r.Name, value: a.shown(r), extra: strings.Join(r.Values, " ")}, row: &r})
		}
	}
	if !a.filtering {
		return all
	}
	return slices.DeleteFunc(all, func(e entry) bool {
		return !strings.Contains(strings.ToLower(e.name+" "+e.value+" "+e.extra), strings.ToLower(a.filter))
	})
}

func offered(c *catalog.Command) bool {
	return c.Runs && !c.NoTUI || slices.ContainsFunc(c.Commands, offered)
}

// decoration: the command cannot do its work here, so it stands last.
func (a *app) decoration(c *catalog.Command) bool {
	return c.Behaves == handwritten.CI || a.inPlatform && c.Behaves == handwritten.Browser
}

// shown is the chosen value, else the default.
func (a *app) shown(r row) string {
	value, chosen := a.values[r.Name]
	switch {
	case chosen && r.secret:
		return "(typed, not shown)"
	case chosen && r.Switch():
		return "on"
	case chosen:
		return value
	case r.Fallback != "":
		return r.Fallback
	case r.Required:
		return ""
	}
	return "(any)"
}

func (a *app) view() view {
	a.collect()
	v := view{header: a.header, title: a.title(), line: a.line(), message: a.message, hint: listHint, above: a.above}
	v.outputTitle, v.output = a.runner.shown()
	if a.runner.running() {
		v.hint = runningHint
	}
	switch a.screen {
	case list:
		for _, e := range a.entries() {
			v.items = append(v.items, e.item)
		}
		if a.filtering {
			v.hint, v.typed = filterHint, "/"+a.filter
		}
	case pick:
		v.title, v.hint, v.typed = a.editing.Name, pickHint, a.typed
		for _, c := range a.shownChoices() {
			v.items = append(v.items, item{value: c.Label})
		}
	case field:
		v.title, v.hint = a.editing.Name, fieldHint
		text := a.typed
		if a.editing.secret {
			text = strings.Repeat("•", len([]rune(text)))
		}
		v.items = []item{{value: text + "_"}}
	case history:
		v.title, v.hint = "history", historyHint
		for _, s := range a.history {
			v.items = append(v.items, item{value: s.line()})
		}
	case confirm:
		v.hint, v.items = confirmHint, []item{{value: outsideCI}}
	}
	if a.screen == pick || a.screen == field {
		v.message = a.note
		if a.waiting() {
			v.message = loading
		}
	}
	a.selected = max(0, min(a.selected, len(v.items)-1))
	v.selected = a.selected
	return v
}

// press handles one key.
func (a *app) press(k key) {
	a.message = ""
	switch k {
	case up:
		a.move(-1)
	case down:
		a.move(1)
	case enter:
		a.choose()
	case escape, left:
		a.leave()
	case backspace:
		if text := a.typing(); text != nil && *text != "" {
			runes := []rune(*text)
			*text = string(runes[:len(runes)-1])
			a.selected = 0
		}
	case pageUp:
		a.scroll(1)
	case pageDown:
		a.scroll(-1)
	case ctrlR:
		if a.screen == list {
			a.run()
		}
	case ctrlC:
		a.runner.stop()
	case ctrlP:
		a.toggleHistory()
	case ctrlL:
		if a.screen == pick && a.editing.Completes != "" {
			delete(a.known, a.sourceKey())
			a.choices, a.note = nil, ""
			a.ask()
		}
	default:
		if len([]rune(string(k))) == 1 {
			a.char(string(k))
		}
	}
}

// scroll moves the output by so many pages.
func (a *app) scroll(pages int) {
	v := a.view()
	room := a.size.outputRows(v) - 2
	a.above = max(0, min(a.above+pages*(room-1), len(a.size.wrapped(v.output))-room))
}

// typing is the text that a character goes to, or nil.
func (a *app) typing() *string {
	switch {
	case a.screen == pick || a.screen == field:
		return &a.typed
	case a.screen == list && a.filtering:
		return &a.filter
	}
	return nil
}

func (a *app) char(c string) {
	if text := a.typing(); text != nil {
		*text += c
		a.selected = 0
		return
	}
	switch {
	case a.screen == confirm && c == "y":
		a.screen = list
		a.start()
	case a.screen == confirm && c == "n":
		a.leave()
	case a.screen == confirm:
	case c == "q":
		a.quit = true
	case a.screen == history && c == "e":
		a.restore()
	case a.screen == history:
	case c == "/":
		a.filtering, a.selected = true, 0
	case c == "k":
		a.move(-1)
	case c == "j":
		a.move(1)
	}
}

func (a *app) move(by int) {
	size := 0
	switch a.screen {
	case list:
		size = len(a.entries())
	case pick:
		size = len(a.shownChoices())
	case history:
		size = len(a.history)
	}
	if size > 0 {
		a.selected = (a.selected + by + size) % size
	}
}

func (a *app) choose() {
	switch a.screen {
	case pick:
		if shown := a.shownChoices(); a.selected < len(shown) {
			a.take(a.editing.Name, shown[a.selected].Value)
		}
		a.closeEditor()
	case field:
		a.take(a.editing.Name, a.typed)
		a.closeEditor()
	case history:
		a.restore()
		a.run()
	case list:
		all := a.entries()
		if a.selected >= len(all) {
			return
		}
		e := all[a.selected]
		a.top()
		if e.child != nil {
			a.enter(e.child)
		} else {
			a.jump(e.name)
			a.edit(e.row)
		}
	}
}

// top shows the list from its first line, without a filter.
func (a *app) top() { a.screen, a.selected, a.filtering, a.filter = list, 0, false, "" }

func (a *app) leave() {
	switch {
	case a.screen == pick || a.screen == field:
		a.closeEditor()
	case a.screen == confirm:
		a.screen = list
	case a.screen == history || a.filtering:
		a.top()
	default:
		if a.back() {
			a.selected = 0
		}
	}
}

// edit opens a list of values or a line to type. A switch just changes.
func (a *app) edit(r *row) {
	if r.Switch() {
		if a.values[r.Name] == "" {
			a.take(r.Name, "true")
		} else {
			a.take(r.Name, "")
		}
		return
	}
	if missing := a.unmet(r); missing != "" {
		a.message = "pick " + missing + " first"
		a.jump(missing)
		return
	}
	a.editing, a.note, a.typed = r, "", ""
	switch {
	case len(r.Values) > 0:
		a.screen, a.choices = pick, nil
		for _, value := range r.Values {
			a.choices = append(a.choices, choices.Choice{Value: value, Label: value})
		}
	case a.of().Source(r.Arg) != nil:
		a.screen = pick
		var known bool
		if a.choices, known = a.known[a.sourceKey()]; !known {
			a.ask()
		}
	default:
		a.openField()
	}
	a.selected = 0
}

// openField starts with the chosen value, but never with a secret.
func (a *app) openField() {
	a.screen, a.typed = field, ""
	if !a.editing.secret {
		a.typed = a.values[a.editing.Name]
	}
}

func (a *app) closeEditor() {
	at := a.editing.Name
	a.screen, a.editing, a.choices, a.typed, a.note = list, nil, nil, "", ""
	a.jump(at)
}

// unmet is the argument that must be chosen before r's list can be made. Two
// that wait for each other wait for nothing.
func (a *app) unmet(r *row) string {
	missing := func(r *row) string {
		for _, name := range a.of().Needs(r.Arg) {
			if a.values[name] == "" {
				return name
			}
		}
		return ""
	}
	first := missing(r)
	seen := []string{r.Name}
	for name := first; name != ""; name = missing(a.row(name)) {
		if slices.Contains(seen, name) {
			return ""
		}
		seen = append(seen, name)
	}
	return first
}

// jump puts the cursor on a row.
func (a *app) jump(name string) {
	if i := slices.IndexFunc(a.entries(), func(e entry) bool { return e.name == name && e.row != nil }); i >= 0 {
		a.selected = i
	}
}

// take sets a value and drops those that were chosen from a list made with
// the old one, and so on.
func (a *app) take(name, value string) {
	before := a.values[name]
	a.set(name, value)
	if a.values[name] == before {
		return
	}
	changed := []string{name}
	for i := 0; i < len(changed); i++ {
		for _, r := range a.rows() {
			if a.values[r.Name] != "" && !slices.Contains(changed, r.Name) && slices.Contains(a.of().Shared(r.Arg), changed[i]) {
				a.set(r.Name, "")
				changed = append(changed, r.Name)
			}
		}
	}
}

func (a *app) sourceKey() string {
	if a.editing == nil || a.of().Source(a.editing.Arg) == nil {
		return ""
	}
	return strings.Join(append([]string{a.editing.Column, a.editing.Where}, a.of().Line(a.editing.Arg)...), "\x00")
}

// ask starts the command that lists the values.
func (a *app) ask() {
	args, column, where := a.of().Line(a.editing.Arg), a.editing.Column, a.editing.Where
	q := &question{line: a.sourceKey(), done: make(chan struct{})}
	a.asked = q
	a.runner.lists.Go(func() {
		var table string
		if table, q.err = a.runner.list(args); q.err == nil {
			q.choices = choices.FromTableWhere(table, column, where)
		}
		close(q.done)
		a.changed()
	})
}

// waiting: the open list is not there yet.
func (a *app) waiting() bool { return a.asked != nil && a.asked.line == a.sourceKey() }

// collect takes an answer that has come. Without one the value is typed.
func (a *app) collect() {
	if a.asked == nil {
		return
	}
	select {
	case <-a.asked.done:
	default:
		return
	}
	q, open := a.asked, a.screen == pick && a.waiting()
	a.asked = nil
	if q.err == nil {
		a.known[q.line] = q.choices
	}
	switch {
	case !open:
	case q.err != nil:
		typed := a.typed
		a.openField()
		if typed != "" {
			a.typed = typed
		}
		a.note = fmt.Sprintf("could not list %s: %v", a.editing.Name, q.err)
	default:
		a.choices, a.selected = q.choices, 0
	}
}

// shownChoices are those that match. A list of the platform may be shortened,
// so a text that matches nothing in it is a value too.
func (a *app) shownChoices() []choices.Choice {
	shown := choices.Matching(a.choices, a.typed)
	if len(shown) == 0 && a.typed != "" && a.editing.Completes != "" && !a.waiting() {
		return []choices.Choice{{Value: a.typed, Label: "not in the list: " + a.typed}}
	}
	return shown
}

// run starts what the command line shows, or says what it lacks.
func (a *app) run() {
	if r := a.missing(); r != nil && a.current().Runs {
		a.top()
		a.message = r.Name + " is required"
		a.jump(r.Name)
		return
	}
	switch {
	case !a.current().Runs || a.current().NoTUI:
		a.message = "pick a command first"
	case a.current().Behaves == handwritten.CI:
		a.screen, a.selected = confirm, 0
	default:
		a.start()
	}
}

func (a *app) start() {
	behaves := a.current().Behaves
	if behaves == handwritten.Browser {
		a.message = "this opens a browser"
	}
	a.remember()
	// One that takes a terminal gets none here, so it only streams.
	a.above = 0
	a.runner.start(a.words(), behaves == handwritten.Streaming || behaves == handwritten.Terminal, a.secret(), a.size.width-margin)
}

// remember puts the command first in the history, without its secret.
func (a *app) remember() {
	ran := a.clone()
	delete(ran.values, stdinRow)
	line := ran.line()
	a.history = slices.DeleteFunc(a.history, func(s selection) bool { return s.line() == line })
	a.history = append([]selection{ran}, a.history...)
	a.history = a.history[:min(len(a.history), remembered)]
}

// restore puts the selected command of the history back.
func (a *app) restore() {
	a.selection = a.history[a.selected].clone()
	a.top()
}

func (a *app) toggleHistory() {
	switch {
	case a.screen == history:
		a.top()
	case a.screen != list:
	case len(a.history) == 0:
		a.message = "nothing has run yet"
	default:
		a.top()
		a.screen = history
	}
}
