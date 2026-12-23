// Package command is the command tree: parsing a command line, help, and the
// request a generated command makes.
package command

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// Node is one word of the tree. It may be a command and a group at once.
type Node struct {
	Words    []string // from the root, without qits
	Command  *index.Command
	Group    index.Group
	Children map[string]*Node
}

// NewTree puts the commands and the groups' texts in a tree. Services may
// share a group: the first summary by service name wins, and all notes show.
func NewTree(commands []index.Command, parts []index.Part) *Node {
	root := &Node{}
	for i := range commands {
		root.at(commands[i].Command).Command = &commands[i]
	}
	parts = slices.Clone(parts)
	slices.SortFunc(parts, func(a, b index.Part) int { return strings.Compare(a.Service, b.Service) })
	for _, part := range parts {
		for words, group := range part.Groups {
			node := root.Find(strings.Fields(words))
			if node == nil {
				continue
			}
			node.Group.Summary = cmp.Or(node.Group.Summary, group.Summary)
			for _, note := range group.Notes {
				if !slices.Contains(node.Group.Notes, note) {
					node.Group.Notes = append(node.Group.Notes, note)
				}
			}
		}
	}
	return root
}

func (n *Node) at(words string) *Node {
	for _, word := range strings.Fields(words) {
		child := n.Children[word]
		if child == nil {
			child = &Node{Words: append(slices.Clone(n.Words), word)}
			if n.Children == nil {
				n.Children = map[string]*Node{}
			}
			n.Children[word] = child
		}
		n = child
	}
	return n
}

// Find is the node at the words, or nil.
func (n *Node) Find(words []string) *Node {
	for _, word := range words {
		if n = n.Children[word]; n == nil {
			return nil
		}
	}
	return n
}

// Sorted are the children by name.
func (n *Node) Sorted() []*Node {
	var out []*Node
	for _, word := range slices.Sorted(maps.Keys(n.Children)) {
		out = append(out, n.Children[word])
	}
	return out
}

// Name is what a person types: qits orchestrator run.
func (n *Node) Name() string { return strings.Join(append([]string{"qits"}, n.Words...), " ") }

// Hidden: help and the lists of commands leave out the node.
func (n *Node) Hidden() bool {
	hidden := true
	n.all(func(c *index.Command) { hidden = hidden && c.Hidden })
	return hidden
}

// all calls f for each command at and below the node.
func (n *Node) all(f func(*index.Command)) {
	if n.Command != nil {
		f(n.Command)
	}
	for _, child := range n.Children {
		child.all(f)
	}
}

// token is an argument that is no word of the command, and its place on the
// command line.
type token struct {
	text  string
	index int
	// plain: no option, because it is an option's value or stands after --.
	plain bool
}

// resolve finds the command's words among the arguments. Options may stand
// anywhere, so an option's value must be told from a word.
func (n *Node) resolve(args []string) (*Node, []token) {
	var rest []token
	positional := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			for i++; i < len(args); i++ {
				rest = append(rest, token{args[i], i, true})
			}
			break
		}
		if isOption(arg) {
			rest = append(rest, token{arg, i, false})
			if i+1 < len(args) && n.takesValue(arg, args[i+1]) {
				i++
				rest = append(rest, token{args[i], i, !isOption(args[i])})
			}
			continue
		}
		if child := n.Children[arg]; child != nil && !positional {
			n = child
			continue
		}
		positional = true
		rest = append(rest, token{arg, i, false})
	}
	return n, rest
}

// takesValue says whether the option's value is the next argument. When only
// some commands below have the option as a switch, a next word decides.
func (n *Node) takesValue(option, next string) bool {
	switch {
	case strings.Contains(option, "="):
		return false
	case option == "-o", option == "--output":
		return true
	}
	value, isSwitch := false, false
	n.all(func(c *index.Command) {
		if arg := find(c, option); arg != nil {
			value = value || !arg.Switch()
			isSwitch = isSwitch || arg.Switch()
		}
	})
	if value && isSwitch {
		return n.Children[next] == nil
	}
	return value || (!isSwitch && isAddress(option))
}

// isAddress: --projects-url and its like, which are gone.
func isAddress(option string) bool {
	return strings.HasPrefix(option, "--") && strings.HasSuffix(option, "-url")
}

// isOption: -5 is a value.
func isOption(arg string) bool {
	return len(arg) > 1 && arg[0] == '-' && (arg[1] < '0' || arg[1] > '9') && arg[1] != '.'
}

func find(c *index.Command, option string) *index.Arg {
	for i := range c.Args {
		if slices.Contains(c.Args[i].Options, option) {
			return &c.Args[i]
		}
	}
	return nil
}
