package tui

import (
	"maps"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/choices"
)

// row is one line a person fills in. Its value is known by its name.
type row struct {
	catalog.Arg
	// secret: the value goes to the command's stdin. It is on no command line
	// and in no history, and the screen shows dots.
	secret bool
}

// stdinRow is the row of a command that reads a text on stdin.
const stdinRow = "<stdin>"

// selection is where a person is in the tree, and what they chose there.
type selection struct {
	path   []*catalog.Command // the root first
	values map[string]string
}

func newSelection(root *catalog.Command) selection {
	return selection{[]*catalog.Command{root}, map[string]string{}}
}

func (s *selection) root() *catalog.Command    { return s.path[0] }
func (s *selection) current() *catalog.Command { return s.path[len(s.path)-1] }

func (s *selection) clone() selection {
	return selection{slices.Clone(s.path), maps.Clone(s.values)}
}

// enter keeps the values: one that a group hands down stays chosen.
func (s *selection) enter(c *catalog.Command) { s.path = append(s.path, c) }

// back drops the values the command above does not take.
func (s *selection) back() bool {
	if len(s.path) == 1 {
		return false
	}
	s.path = s.path[:len(s.path)-1]
	maps.DeleteFunc(s.values, func(name, _ string) bool { return s.current().Arg(name) == nil })
	return true
}

// set: a blank value takes the row off the command line.
func (s *selection) set(name, value string) {
	if strings.TrimSpace(value) == "" {
		delete(s.values, name)
	} else {
		s.values[name] = value
	}
}

// rows are the positions, then the options, required ones first. One whose
// list needs another's value stands right below that one.
func (s *selection) rows() []row {
	var all, out []row
	for _, position := range []bool{true, false} {
		for _, required := range []bool{true, false} {
			for _, arg := range s.current().Args {
				if isPosition := len(arg.Options) == 0; isPosition == position && (isPosition && required || !isPosition && arg.Required == required) {
					all = append(all, row{Arg: arg})
				}
			}
		}
		if position && s.current().Stdin == "text" {
			all = append(all, row{Arg: catalog.Arg{Name: stdinRow, Required: true}, secret: true})
		}
	}
	placed := map[string]bool{}
	var place func(row)
	place = func(r row) {
		if placed[r.Name] {
			return
		}
		placed[r.Name] = true
		for _, other := range all {
			if slices.Contains(s.of().Needs(r.Arg), other.Name) {
				place(other)
			}
		}
		out = append(out, r)
	}
	for _, r := range all {
		place(r)
	}
	return out
}

func (s *selection) row(name string) *row {
	for _, r := range s.rows() {
		if r.Name == name {
			return &r
		}
	}
	return nil
}

// of is the current command with the values, to find where a list comes from.
func (s *selection) of() choices.Of {
	return choices.Of{Root: s.root(), Command: s.current(), Values: s.values}
}

// missing is the first required row without a value.
func (s *selection) missing() *row {
	for _, r := range s.rows() {
		if r.Required && s.values[r.Name] == "" {
			return &r
		}
	}
	return nil
}

// words are the command line without qits.
func (s *selection) words() []string {
	var words []string
	for _, c := range s.path[1:] {
		words = append(words, c.Name)
	}
	for _, r := range s.rows() {
		value, chosen := s.values[r.Name]
		switch {
		case !chosen || r.secret:
		case len(r.Options) == 0:
			words = append(words, value)
		case r.Switch():
			words = append(words, r.Name)
		default:
			words = append(words, r.Name, value)
		}
	}
	return words
}

// secret is what goes to the command's stdin.
func (s *selection) secret() string {
	if s.current().Stdin != "text" {
		return ""
	}
	return s.values[stdinRow]
}

func (s *selection) line() string {
	out := s.root().Name
	for _, word := range s.words() {
		out += " " + quote(word)
	}
	return out
}

func (s *selection) title() string {
	if len(s.path) == 1 {
		return s.root().Name
	}
	var names []string
	for _, c := range s.path[1:] {
		names = append(names, c.Name)
	}
	return strings.Join(names, " ▸ ")
}

// quote writes a word as a shell needs it.
func quote(word string) string {
	if word != "" && !strings.ContainsAny(word, " \t\n'\"\\$`!*?[]{}()<>|&;~#") {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}
