// Package catalog is every command this program runs, whoever answers it:
// Go, a generated command or the Java CLI. The TUI and SKILL.md show it.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// java is the Java CLI's command tree, written by its CommandTreeFileTest.
//
//go:embed java.json
var java []byte

// Command is one word of the tree: a command, a group or both.
type Command struct {
	Name        string   `json:"name"`
	Description []string `json:"description"` // paragraphs; the first is the summary
	NotesTitle  string   `json:"notesTitle"`  // "" is Examples
	// Notes are lines. Those with two spaces in front are examples.
	Notes     []string   `json:"notes"`
	ExitCodes []string   `json:"exitCodes"` // code:meaning
	Runs      bool       `json:"runs"`      // it is a command
	Behaves   string     `json:"behaves"`   // as in handwritten.Command
	Stdin     string     `json:"stdin"`     // payload (JSON) or text, else ""
	Reads     bool       `json:"reads"`     // it changes nothing
	Args      []Arg      `json:"args"`
	Commands  []*Command `json:"commands"`
	// NoTUI: the TUI does not offer it.
	NoTUI bool `json:"-"`
}

// Arg is an option or a position.
type Arg struct {
	Name        string   `json:"name"`    // the longest option, or the label of the position
	Options     []string `json:"options"` // none for a position
	Label       string   `json:"label"`   // the value's place: <n>; "" for a switch
	Description string   `json:"description"`
	Type        string   `json:"type"` // string, integer, number or boolean
	Required    bool     `json:"required"`
	Needed      bool     `json:"needed"` // not required, but without it the command lists nothing
	Repeats     bool     `json:"repeats"`
	Inherited   bool     `json:"inherited"` // a group hands it to its commands
	Fallback    string   `json:"fallback"`  // the default
	Values      []string `json:"values"`
	// Completes is the command whose table lists the values, in the Column
	// of that heading, or in the first.
	Completes string `json:"completes"`
	Column    string `json:"column"`
}

// Switch says whether the option takes no value.
func (a Arg) Switch() bool { return a.Type == "boolean" && len(a.Options) > 0 }

// New is the tree of a program that has the commands of root and, withJava,
// those of the Java CLI. A command of Go wins over Java's. goHas says whether
// Go answers a command that Java does not know.
func New(root *command.Node, hand []handwritten.Command, withJava bool, goHas func(words string) bool) (*Command, error) {
	tree := &Command{}
	if err := json.Unmarshal(java, tree); err != nil {
		return nil, fmt.Errorf("the Java command tree cannot be read: %w", err)
	}
	if !withJava {
		tree.Commands = nil
		goHas = func(string) bool { return true }
	}
	m := merger{hand: map[string]handwritten.Command{}, goHas: goHas}
	for _, c := range hand {
		m.hand[c.Command.Command] = c
	}
	m.merge(tree, root)
	return tree, nil
}

type merger struct {
	hand  map[string]handwritten.Command
	goHas func(words string) bool
}

func (m merger) merge(into *Command, from *command.Node) {
	for _, node := range from.Sorted() {
		if node.Hidden() {
			continue
		}
		name := node.Words[len(node.Words)-1]
		c := into.child(name)
		isNew := c == nil
		if isNew {
			c = &Command{Name: name}
		}
		m.merge(c, node)
		switch {
		case node.Command != nil && (c.Runs || m.goHas(node.Command.Command)):
			m.replace(c, node)
		case node.Group.Summary != "" && !c.Runs:
			c.Description, c.NotesTitle, c.Notes = []string{node.Group.Summary}, "Notes", bullets(node.Group.Notes)
		}
		if isNew && (c.Runs || len(c.Commands) > 0) {
			into.Commands = append(into.Commands, c)
		}
	}
}

// replace makes c the command of Go, and keeps the commands below it.
func (m merger) replace(c *Command, node *command.Node) {
	from := node.Command
	hand := m.hand[from.Command]
	*c = Command{Name: c.Name, Description: []string{from.Summary}, Runs: true, Commands: c.Commands,
		Behaves: hand.Behaves, Reads: hand.Reads || from.Method == "GET", NoTUI: hand.NoTUI != ""}
	if node.Group.Summary != "" {
		c.Description = append(c.Description, node.Group.Summary)
	}
	for _, example := range from.Examples {
		c.Notes = append(c.Notes, "  "+example)
	}
	if notes := append(command.Notes(from), node.Group.Notes...); len(notes) > 0 {
		if len(c.Notes) > 0 {
			c.Notes = append(c.Notes, "")
		} else {
			c.NotesTitle = "Notes"
		}
		c.Notes = append(c.Notes, bullets(notes)...)
	}
	for code, meaning := range command.ExitCodes(from) {
		c.ExitCodes = append(c.ExitCodes, fmt.Sprintf("%d:%s", code, meaning))
	}
	switch {
	case from.Stdin == "body":
		c.Stdin = "payload"
	case from.Stdin != "":
		c.Stdin = "text"
	}
	for _, arg := range from.Args {
		if arg.Fixed == nil && !arg.Hidden {
			c.Args = append(c.Args, argOf(from, arg))
		}
	}
	if from.Confirm != "" {
		c.Args = append(c.Args, Arg{Name: "--yes", Options: []string{"--yes"}, Type: "boolean", Description: command.YesHelp})
	}
	if !from.NoOutput {
		c.Args = append(c.Args, Arg{Name: "--output", Options: []string{"-o", "--output"}, Label: "table|json", Type: "string",
			Description: command.OutputHelp, Fallback: "table", Values: []string{"table", "json"}})
	}
}

func argOf(c *index.Command, from index.Arg) Arg {
	arg := Arg{Name: from.Value(), Options: from.Options, Label: from.Value(), Description: command.Describe(c, from),
		Type: from.Type, Required: from.Required, Completes: from.Completes}
	if from.Type == "array" {
		arg.Type, arg.Repeats = from.Items, true
	}
	if len(from.Options) > 0 {
		arg.Name = from.Options[0]
		for _, option := range from.Options {
			if len(option) > len(arg.Name) {
				arg.Name = option
			}
		}
	}
	if from.Switch() {
		arg.Label = ""
	} else if from.Default != nil {
		arg.Fallback = fmt.Sprint(from.Default)
	}
	for _, value := range from.Enum {
		arg.Values = append(arg.Values, fmt.Sprint(value))
	}
	return arg
}

func bullets(notes []string) []string {
	var lines []string
	for _, note := range notes {
		lines = append(lines, "- "+note)
	}
	return lines
}

func (c *Command) child(name string) *Command {
	for _, child := range c.Commands {
		if child.Name == name {
			return child
		}
	}
	return nil
}

// Find is the command of these words, or nil.
func (c *Command) Find(words string) *Command {
	for _, word := range strings.Fields(words) {
		if c = c.child(word); c == nil {
			return nil
		}
	}
	return c
}

// Arg is the argument with this name, or nil.
func (c *Command) Arg(name string) *Arg {
	for i := range c.Args {
		if c.Args[i].Name == name {
			return &c.Args[i]
		}
	}
	return nil
}
