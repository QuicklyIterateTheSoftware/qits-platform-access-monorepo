// Package catalog is every command this program runs, whoever answers it:
// a generated command or one written in Go. The TUI and `qits help skill` show it.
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

// texts describe the program ("") and the groups that no service describes.
//
//go:embed texts.json
var texts []byte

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
	// Only for TAB and the TUI: see index.Arg.
	Within   string   `json:"-"`
	Where    string   `json:"-"`
	Offers   []string `json:"-"`
	Path     bool     `json:"-"`
	Position int      `json:"-"`
	Rest     bool     `json:"-"` // the position takes all words that follow
	Negate   bool     `json:"-"`
}

// Switch says whether the option takes no value.
func (a Arg) Switch() bool { return a.Type == "boolean" && len(a.Options) > 0 }

// New is the tree of all commands of root. hand are those written in Go.
func New(root *command.Node, hand []handwritten.Command) (*Command, error) {
	m := merger{hand: map[string]handwritten.Command{}, lent: map[string]index.Arg{}}
	if err := json.Unmarshal(texts, &m.texts); err != nil {
		return nil, fmt.Errorf("the texts of the groups cannot be read: %w", err)
	}
	for _, c := range hand {
		m.hand[c.Command.Command] = c
		for _, arg := range c.Args {
			if arg.Completes != "" {
				for _, option := range arg.Options {
					m.lent[group(c.Command.Command)+option] = arg
				}
			}
		}
	}
	top := m.texts[""]
	tree := &Command{Name: "qits", Description: top.Description, NotesTitle: top.NotesTitle, Notes: top.Notes, ExitCodes: top.ExitCodes}
	m.merge(tree, root)
	return tree, nil
}

type merger struct {
	hand  map[string]handwritten.Command
	texts map[string]Command // by the words of the group
	// lent are options with values, by group and name. A generated command of
	// the group whose spec names no source for the option has the same values.
	lent map[string]index.Arg
}

// group is the first word of a command, and a space.
func group(command string) string {
	first, _, _ := strings.Cut(command, " ")
	return first + " "
}

func (m merger) merge(into *Command, from *command.Node) {
	for _, node := range from.Sorted() {
		if node.Hidden() {
			continue
		}
		c := &Command{Name: node.Words[len(node.Words)-1]}
		m.merge(c, node)
		if node.Command != nil {
			m.replace(c, node)
		} else if text, has := m.texts[strings.Join(node.Words, " ")]; node.Group.Summary != "" {
			c.Description, c.NotesTitle, c.Notes = []string{node.Group.Summary}, "Notes", bullets(node.Group.Notes)
		} else if has {
			c.Description, c.NotesTitle, c.Notes = text.Description, text.NotesTitle, text.Notes
		} else {
			c.Description = []string{"Commands: " + strings.Join(c.names(), ", ") + "."}
		}
		if c.Runs || len(c.Commands) > 0 {
			into.Commands = append(into.Commands, c)
		}
	}
}

// replace makes c the command of the node, and keeps the commands below it.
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
		if _, written := m.hand[from.Command]; !written {
			if arg.Completes == "" && len(arg.Enum) == 0 && len(arg.Options) > 0 {
				lent := m.lent[group(from.Command)+arg.Options[0]]
				// Where is not lent so a command's narrow row filter cannot bleed into others.
				arg.Completes, arg.Column, arg.Within = lent.Completes, lent.Column, lent.Within
			}
			scopeAgentArg(from.Command, &arg)
		}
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
		Type: from.Type, Required: from.Required, Needed: from.Needed,
		Completes: from.Completes, Column: from.Column, Within: from.Within, Where: from.Where, Offers: from.Offers, Path: from.Path,
		Position: from.Position, Rest: from.Words || from.Raw && from.Type == "array", Negate: from.Negate}
	if from.Type == "array" {
		arg.Type, arg.Repeats = from.Items, true
	}
	if len(from.Values) > 0 { // a word may stand for the value
		arg.Type, arg.Offers = "string", append(from.ValueWords(), from.Offers...)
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

// historicalAgentCommands read removed and obsolete agents as well as active
// ones, so their completion keeps the unfiltered `agents list`.
var historicalAgentCommands = map[string]bool{
	"agents show":     true,
	"agents sessions": true,
	"agents usage":    true,
}

// runningAgentCommands refuse non-RUNNING agents, so their completion narrows
// `agents list --state ACTIVE` further to rows with RUN STATE=RUNNING.
var runningAgentCommands = map[string]bool{
	"agents interrupt": true,
}

// scopeAgentArg scopes generated `agents *` commands to ACTIVE (and RUNNING
// where required) in Go so live OpenAPI spec refreshes cannot revert them to
// bare `agents list`.
func scopeAgentArg(cmd string, arg *index.Arg) {
	if !strings.HasPrefix(cmd, "agents ") || historicalAgentCommands[cmd] {
		return
	}
	if arg.Completes == "agents list" {
		arg.Completes = "agents list --state ACTIVE"
	}
	if runningAgentCommands[cmd] && strings.HasPrefix(arg.Completes, "agents list") && arg.Where == "" {
		arg.Where = "RUN STATE=RUNNING"
	}
}

func bullets(notes []string) []string {
	var lines []string
	for _, note := range notes {
		lines = append(lines, "- "+note)
	}
	return lines
}

func (c *Command) names() []string {
	var names []string
	for _, child := range c.Commands {
		names = append(names, child.Name)
	}
	return names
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
