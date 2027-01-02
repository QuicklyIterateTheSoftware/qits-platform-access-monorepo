// Package complete is TAB in bash and zsh. `qits completions` prints a small
// script; on TAB the script runs `qits complete!`, which knows the answer.
package complete

import (
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/choices"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
)

// Line is a command line without qits. The shell's quotes are gone.
type Line struct {
	Before []string
	Cursor string // the word at the cursor, as far as the cursor
	After  []string
}

// Answer is what can stand at the cursor.
type Answer struct {
	// Head stands before each value in the same word: --project= or a,b,
	Head    string
	Choices []choices.Choice
	Files   bool // the names of files instead
	Open    bool // the value goes on, so no space follows
}

// Finder finds answers.
type Finder struct {
	Tree *command.Node
	Root *catalog.Command
	// List runs a command that only reads, and returns its table's column
	// (optionally filtered by where, e.g. "RUN STATE=RUNNING"). It is quick,
	// or it returns nothing.
	List func(args []string, column, where string) []choices.Choice
}

// Find is the answer for a line.
func (f Finder) Find(line Line) Answer {
	p := f.Tree.Partial(line.Before, line.After)
	current := f.Root.Find(strings.Join(p.Node.Words, " "))
	if current == nil { // a hidden one
		return Answer{}
	}
	at := place{Finder: f, partial: p, command: current}
	if p.Pending != "" {
		return at.value(p.Pending, "", line.Cursor)
	}
	if strings.HasPrefix(line.Cursor, "-") && !p.Ended {
		if option, typed, attached := strings.Cut(line.Cursor, "="); attached {
			return at.value(option, option+"=", typed)
		}
		return Answer{Choices: begins(at.options(line.Cursor), line.Cursor)}
	}
	var answer Answer
	position := at.position()
	if len(p.Words) == 0 {
		for _, c := range current.Commands {
			answer.Choices = append(answer.Choices, named(c.Name, first(c.Description)))
		}
	}
	if position != nil {
		found := at.values(current, *position, "", line.Cursor)
		found.Choices = append(answer.Choices, found.Choices...)
		answer = found
	} else if len(answer.Choices) == 0 && line.Cursor == "" && !p.Ended {
		answer.Choices = at.wanted()
	}
	answer.Choices = begins(answer.Choices, line.Cursor)
	return answer
}

// place is the command at the cursor, and what the line says of it.
type place struct {
	Finder
	partial command.Partial
	command *catalog.Command
}

func (p place) given(arg catalog.Arg) bool {
	return slices.ContainsFunc(arg.Options, func(option string) bool { _, ok := p.partial.Given[option]; return ok })
}

// position is the argument that the next word is for, or nil. One given as an
// option leaves its place to the next.
func (p place) position() *catalog.Arg {
	n := len(p.partial.Words)
	for i, arg := range p.command.Args {
		if arg.Position == 0 || p.given(arg) {
			continue
		}
		if n == 0 || arg.Rest {
			return &p.command.Args[i]
		}
		n--
	}
	return nil
}

// options are those that can still be given. A group has those of its commands.
func (p place) options(typed string) []choices.Choice {
	var found []choices.Choice
	seen := map[string]bool{}
	add := func(name, about string) {
		if !seen[name] {
			seen[name] = true
			found = append(found, named(name, about))
		}
	}
	p.owners(func(c *catalog.Command) bool {
		for _, arg := range c.Args {
			if len(arg.Options) == 0 || p.given(arg) && !arg.Repeats {
				continue
			}
			for _, option := range arg.Options {
				if option == arg.Name || arg.Negate || option == typed {
					add(option, arg.Description)
				}
			}
		}
		return false
	})
	add("--help", "Show this help message and exit.")
	if p.command == p.Root {
		add("--version", "Print version information and exit.")
	}
	return found
}

// wanted are the options when nothing else can stand there: those that are
// still required, else all.
func (p place) wanted() []choices.Choice {
	var required, all []choices.Choice
	for _, arg := range p.command.Args {
		if len(arg.Options) == 0 || p.given(arg) {
			continue
		}
		option := named(arg.Name, arg.Description)
		if all = append(all, option); arg.Required {
			required = append(required, option)
		}
	}
	if len(required) > 0 {
		return required
	}
	return all
}

// owners calls f for the command at the cursor, else for those below the
// group, until f is true. The root's are too many.
func (p place) owners(f func(*catalog.Command) bool) {
	var walk func(*catalog.Command) bool
	walk = func(c *catalog.Command) bool {
		return c.Runs && f(c) || (!c.Runs || c != p.command) && slices.ContainsFunc(c.Commands, walk)
	}
	if p.command != p.Root {
		walk(p.command)
	}
}

// value completes the value of an option. head is what stands before it in
// the same word.
func (p place) value(option, head, typed string) (answer Answer) {
	p.owners(func(c *catalog.Command) bool {
		for _, arg := range c.Args {
			if slices.Contains(arg.Options, option) {
				answer = p.values(c, arg, head, typed)
				answer.Choices = begins(answer.Choices, strings.TrimPrefix(head+typed, answer.Head))
				return true
			}
		}
		return false
	})
	return answer
}

// values are those the argument of the command can have.
func (p place) values(of *catalog.Command, arg catalog.Arg, head, typed string) Answer {
	if comma := strings.LastIndex(typed, ","); arg.Repeats && !arg.Rest && comma >= 0 {
		head, typed = head+typed[:comma+1], typed[comma+1:]
	}
	answer := Answer{Head: head, Files: arg.Path}
	listed := append(slices.Clone(arg.Values), arg.Offers...)
	if arg.Switch() {
		listed = []string{"true", "false"}
	}
	for _, value := range listed {
		answer.Choices = append(answer.Choices, named(value, ""))
	}
	if arg.Completes == "" {
		return answer
	}
	from := choices.Of{Root: p.Root, Command: of, Values: map[string]string{}}
	words := p.partial.Words
	for _, other := range of.Args {
		for _, option := range other.Options {
			values, given := p.partial.Given[option]
			if value := strings.Join(values, ","); given && !other.Switch() {
				from.Values[other.Name] = value
			} else if given && (value == "" || value == "true") {
				from.Values[other.Name] = "true"
			}
		}
		if other.Position > 0 && len(words) > 0 && !p.given(other) {
			from.Values[other.Name], words = words[0], words[1:]
		}
	}
	if arg.Within != "" && from.Values[arg.Within] == "" {
		return p.within(from, arg, answer, typed)
	}
	answer.Choices = append(answer.Choices, p.list(from, arg)...)
	return answer
}

// within completes a value such as qits-12: first its project, then the item.
func (p place) within(from choices.Of, arg catalog.Arg, answer Answer, typed string) Answer {
	source := p.Root.Find(choices.Command(arg.Completes))
	if source == nil || source.Arg(arg.Within) == nil {
		return answer
	}
	outer := *source.Arg(arg.Within)
	of := *from.Command
	of.Args = append(slices.Clone(of.Args), outer)
	from.Command = &of
	chosen := ""
	outers := p.list(from, outer)
	for _, c := range outers {
		if strings.HasPrefix(typed, c.Value+"-") && len(c.Value) > len(chosen) {
			chosen = c.Value
		}
	}
	if chosen == "" {
		answer.Open = true
		for _, c := range outers {
			answer.Choices = append(answer.Choices, named(c.Value+"-", c.About))
		}
		return answer
	}
	from.Values[arg.Within] = chosen
	answer.Choices = append(answer.Choices, p.list(from, arg)...)
	return answer
}

// list asks the platform, unless something it needs is missing. A value that
// reads as an option is left out.
func (p place) list(from choices.Of, arg catalog.Arg) []choices.Choice {
	if from.Source(arg) == nil {
		return nil
	}
	for _, name := range from.Needs(arg) {
		if from.Values[name] == "" {
			return nil
		}
	}
	return slices.DeleteFunc(p.List(from.Line(arg), arg.Column, arg.Where), func(c choices.Choice) bool {
		return strings.HasPrefix(c.Value, "-") || arg.Repeats && !arg.Rest && strings.Contains(c.Value, ",")
	})
}

// begins keeps the choices that begin with the text, in any case, as options
// take their values.
func begins(all []choices.Choice, typed string) []choices.Choice {
	var kept []choices.Choice
	for _, c := range all {
		if len(c.Value) >= len(typed) && strings.EqualFold(c.Value[:len(typed)], typed) {
			kept = append(kept, c)
		}
	}
	return kept
}

func named(value, about string) choices.Choice {
	return choices.Choice{Value: value, Label: value, About: about}
}

func first(texts []string) string {
	if len(texts) == 0 {
		return ""
	}
	return texts[0]
}
