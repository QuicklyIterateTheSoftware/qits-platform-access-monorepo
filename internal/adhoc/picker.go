package adhoc

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// picker is the list `restore` shows.
type picker struct {
	all           []session
	home          string
	filter        string
	selected, top int
}

func (p *picker) shown() (out []session) {
	for _, one := range p.all {
		name := ""
		if one.record != nil {
			name = one.record.Name
		}
		text := strings.ToLower(name + " " + one.title + " " + one.folder + " " + one.id)
		if !strings.Contains(text, strings.ToLower(p.filter)) {
			continue
		}
		out = append(out, one)
	}
	return out
}

func ago(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func (p *picker) render(width, height int) []string {
	list := p.shown()
	room := max(1, height-3)
	p.selected = max(0, min(len(list)-1, p.selected))
	p.top = max(min(p.top, p.selected), p.selected-room+1, 0)
	first := &strip{width: width}
	first.put(bar+strong, " Restore an ad-hoc agent ")
	first.put(bar, " "+p.filter+"▏")
	first.fill(bar, 0)
	out := []string{first.end(), ""}
	if len(list) == 0 {
		out = append(out, faint+"  Nothing matches."+reset)
	}
	names := 0
	for _, one := range p.all {
		if one.record != nil {
			names = max(names, len(one.record.Name))
		}
	}
	names = max(names, len("(claude)"))
	for i := p.top; i < min(len(list), p.top+room); i++ {
		one, line := list[i], &strip{width: width}
		base, mark := reset, "  "
		if i == p.selected {
			base, mark = reset+"\x1b[48;5;238m", "▸ "
		}
		name, style := "(claude)", faint
		if one.record != nil {
			name, style = one.record.Name, blue
		}
		folder := one.folder
		if rest, ok := strings.CutPrefix(folder, p.home); ok {
			folder = "~" + rest
		}
		line.put(base+style, fmt.Sprintf("%s%-*s  ", mark, names, name))
		line.put(base+faint, fmt.Sprintf("%8s  ", ago(one.used)))
		title := safetext.Line(one.title)
		if title == "" {
			title = "(no title)"
		}
		line.put(base, title+"  ")
		line.put(base+faint, safetext.Line(folder))
		line.fill(base, 0)
		out = append(out, line.end())
	}
	for len(out) < height-1 {
		out = append(out, "")
	}
	return append(out, faint+"  ↑↓ choose · Enter restores · type to filter · Esc quits"+reset)
}

// press takes a key; done with the session chosen, or with none.
func (p *picker) press(t token) (chosen *session, done bool) {
	switch t.key {
	case "up":
		p.selected--
	case "down":
		p.selected++
	case "page-up":
		p.selected -= 10
	case "page-down":
		p.selected += 10
	case "enter":
		if list := p.shown(); p.selected < len(list) {
			return &list[p.selected], true
		}
	case "escape", "ctrl-c":
		return nil, true
	case "backspace":
		_, n := utf8.DecodeLastRuneInString(p.filter)
		p.filter = p.filter[:len(p.filter)-n]
	case "":
		if t.mouse == nil && t.raw[0] != 0x1b {
			p.filter += strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return -1
				}
				return r
			}, string(t.raw))
			p.selected = 0
		}
	}
	p.selected = max(0, min(len(p.shown())-1, p.selected))
	return nil, false
}

// choose shows the sessions until one is chosen; nil is none.
func choose(in, out *os.File, home string, all []session) (*session, error) {
	before, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return nil, failure.Usagef("This needs an interactive terminal. (%v)", err)
	}
	fmt.Fprint(out, "\x1b[?1049h\x1b[?25l\x1b[?7l")
	defer func() {
		fmt.Fprint(out, "\x1b[?7h\x1b[?25h\x1b[?1049l")
		_ = term.Restore(int(in.Fd()), before)
	}()
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	p, keys, buffer := &picker{all: all, home: home}, &reader{}, make([]byte, 4096)
	paint := func() {
		width, height, err := term.GetSize(int(out.Fd()))
		if err == nil {
			_, _ = io.WriteString(out, "\x1b[H"+strings.Join(p.render(width, height), "\x1b[K\r\n")+"\x1b[J")
		}
	}
	for {
		paint()
		n, err := in.Read(buffer) // one read is one key; a lone ESC comes alone
		if err != nil {
			return nil, nil
		}
		for _, t := range append(keys.feed(buffer[:n]), keys.flush()...) {
			if chosen, done := p.press(t); done {
				return chosen, nil
			}
		}
	}
}
