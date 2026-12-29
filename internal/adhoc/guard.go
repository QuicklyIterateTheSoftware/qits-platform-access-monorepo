package adhoc

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// guard asks before the keys that end the harness of an agent that the
// platform runs: nobody would start it again here.
type guard struct {
	key  string // that was pressed
	at   time.Time
	held bool   // the second press was kept back
	line string // typed since the last Enter: the picture comes later
}

const guardFor = 3 * time.Second

// leaving are the words that end Claude Code.
var leaving = []string{"exit", "quit", ":q", ":q!", ":wq", ":wq!"}

// isKey says whether the token is this letter, or Ctrl with it for a control
// character.
func isKey(raw []byte, key rune) bool {
	if string(raw) == string(key) {
		return true
	}
	if key < 0x20 {
		return string(raw) == "\x1b["+strconv.Itoa(int(key)+96)+";5u"
	}
	return string(raw) == "\x1b["+strconv.Itoa(int(key))+"u"
}

// guards keeps the token back when it would end the agent.
func (a *agent) guards(t token) bool {
	if a.crew == nil || !a.crew.at.Platform {
		return false
	}
	key := ""
	switch {
	case isKey(t.raw, 0x03):
		key = "Ctrl-C"
	case isKey(t.raw, 0x04):
		key = "Ctrl-D"
	case t.key == "enter" && (a.screen.leaves() || leaves(a.guard.line)):
		key = "Enter"
	}
	before := a.guard
	a.guard = guard{key: key, at: time.Now(), line: before.line}
	switch text := string(t.raw); {
	case key == "Enter": // it may be kept back
	case t.key == "backspace":
		if r := []rune(before.line); len(r) > 0 {
			a.guard.line = string(r[:len(r)-1])
		}
	case t.key == "enter" || !harmless(text):
		a.guard.line = ""
	default:
		a.guard.line += text
	}
	if key == "" {
		return false
	}
	again := before.key == key && time.Since(before.at) < guardFor
	switch {
	case key == "Enter" && again:
		a.guard.line = ""
		return false
	case key != "Enter" && !again:
		return false // one interrupts or clears; Claude ends with the second
	case before.held && again:
		a.send(t.raw) // the harness has forgotten the first by now
		return false
	}
	a.guard.held = true
	a.head.news = "This ends " + a.crew.at.called() + " on the platform. " + key + " again to do so "
	return true
}

// leaves says whether the prompt holds a command that ends the harness, or the
// start of one that its menu completes.
func (s *screen) leaves() bool {
	for y := s.Height() - 1; y >= 0; y-- {
		var line strings.Builder
		for x := range s.Width() {
			if cell := s.CellAt(x, y); cell != nil {
				line.WriteString(cell.Content)
			}
		}
		text, prompt := strings.CutPrefix(strings.TrimLeft(line.String(), " │|\u00a0"), "❯")
		if !prompt {
			continue
		}
		if leaves(strings.Trim(text, " │|\u00a0")) {
			return true
		}
	}
	return false
}

func leaves(line string) bool {
	line = strings.TrimSpace(line)
	return slices.Contains(leaving, line) || len(line) > 1 && (strings.HasPrefix("/exit", line) || strings.HasPrefix("/quit", line))
}
