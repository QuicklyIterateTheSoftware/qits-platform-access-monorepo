package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

const (
	payload     = "payload"
	payloadHint = "Call without `payload` to get the payload's schema."
	textPayload = "The value the command reads on stdin, as text: it is sent as it is, one trailing line break taken off, and never printed back."
	outputHelp  = "table (the default): aligned columns. json: the service's answer, pretty-printed."
)

// tool is one command as a tool: its name, description and schema are those
// the Java service makes of the same command.
type tool struct {
	name        string
	words       []string
	description string
	schema      json.RawMessage
	properties  []property
	takesInput  bool
	output      bool // it has -o
	reads       bool
}

// property is one argument in the schema, and how it goes on the command line.
type property struct {
	name   string
	option string // "" is a word after the options
	kind   string
	list   bool
	// opposite: the option sends the opposite of the property's value.
	opposite bool
}

// toolsOf are the tools of the tree, and a line for each command that is none.
func toolsOf(root *command.Node, hand []handwritten.Command) (tools []tool, excluded []string) {
	var walk func(*command.Node)
	walk = func(n *command.Node) {
		if n.Command != nil {
			made, why := toolOf(n, hand)
			if why == "" {
				tools = append(tools, made)
			} else {
				excluded = append(excluded, "- "+n.Name()+": "+why+".")
			}
		}
		for _, child := range n.Sorted() {
			walk(child)
		}
	}
	walk(root)
	return tools, excluded
}

// toolOf makes the tool, or says why there is none.
func toolOf(n *command.Node, hand []handwritten.Command) (tool, string) {
	c := n.Command
	t := tool{name: strings.Join(n.Words, "_"), words: n.Words, output: !c.NoOutput, takesInput: c.Stdin != "",
		reads: c.Method == "GET", description: describe(c)}
	if i := slices.IndexFunc(hand, func(h handwritten.Command) bool { return h.Command.Command == c.Command }); i >= 0 {
		if hand[i].NoMCP != "" {
			return t, hand[i].NoMCP
		}
		t.reads = hand[i].Reads
	}
	if c.Confirm != "" {
		return t, "it asks for a confirmation first"
	}
	schemas, required := map[string]any{}, []string{}
	add := func(name string, schema map[string]any) bool {
		taken := schemas[name] != nil
		schemas[name] = schema
		return !taken
	}
	for _, arg := range c.Args {
		if arg.Fixed != nil || arg.Hidden {
			continue
		}
		p := propertyOf(arg)
		t.properties = append(t.properties, p)
		if !add(p.name, schemaOf(arg, p)) {
			return t, "two of its arguments are called " + p.name
		}
		if arg.Required {
			required = append(required, p.name)
		}
	}
	if t.output && !add("output", map[string]any{"type": "string", "description": outputHelp, "default": "json"}) {
		return t, "two of its arguments are called output"
	}
	if t.takesInput {
		schema := map[string]any{"type": "object", "description": "The JSON document the command reads on stdin. " + payloadHint}
		if c.Stdin != "body" {
			schema = map[string]any{"type": "string", "description": textPayload}
			required = append(required, payload)
		}
		if !add(payload, schema) {
			return t, "two of its arguments are called payload"
		}
	}
	whole := map[string]any{"type": "object", "properties": schemas}
	if len(required) > 0 {
		whole["required"] = required
	}
	var err error
	if t.schema, err = json.Marshal(whole); err != nil {
		return t, "its schema cannot be written"
	}
	return t, ""
}

func describe(c *index.Command) string {
	parts := []string{c.Summary}
	if len(c.Examples) > 0 {
		parts = append(parts, "Examples:\n  "+strings.Join(c.Examples, "\n  "))
	}
	if notes := command.OwnNotes(c); len(notes) > 0 {
		parts = append(parts, "- "+strings.Join(notes, "\n- "))
	}
	if c.Stdin == "body" {
		parts = append(parts, payloadHint)
	}
	return strings.Join(parts, "\n\n")
}

func propertyOf(arg index.Arg) property {
	p := property{kind: arg.Type, list: arg.Type == "array" || arg.Words}
	switch {
	case arg.Negate && len(arg.Options) > 0:
		p.name, p.option, p.opposite = positive(arg)
	case len(arg.Options) > 0:
		p.option = arg.Options[0]
		p.name = strings.TrimLeft(p.option, "-")
	case arg.Label != "":
		p.name = strings.ReplaceAll(arg.Label, " ", "-")
	default: // the word the help shows
		p.name = arg.Name[strings.LastIndex(arg.Name, ".")+1:]
	}
	if arg.Type == "array" {
		p.kind = arg.Items
	}
	if len(arg.Values) > 0 { // a word may stand for the value
		p.kind = "string"
	}
	return p
}

// positive names an argument that has an option to send false, such as
// --no-dry-run. The description is that of the field, so the property has the
// field's meaning too: dry-run, where false sends false.
func positive(arg index.Arg) (name, option string, opposite bool) {
	negative := command.Negative(&arg)
	for _, option := range arg.Options {
		if option != negative && strings.HasPrefix(option, "--") {
			return strings.TrimLeft(option, "-"), option, false
		}
	}
	if name, is := strings.CutPrefix(negative, "--no-"); is {
		return name, negative, true
	}
	return arg.Name[strings.LastIndex(arg.Name, ".")+1:], negative, true
}

func schemaOf(arg index.Arg, p property) map[string]any {
	one := map[string]any{"type": p.kind}
	if len(arg.Enum) > 0 {
		one["enum"] = arg.Enum
	}
	schema := one
	if p.list {
		schema = map[string]any{"type": "array", "items": one}
	}
	if arg.Description != "" {
		schema["description"] = arg.Description
	}
	if arg.Default != nil && !p.list {
		schema["default"] = arg.Default
	}
	return schema
}

func instructions(excluded []string) string {
	text := "The qits platform's command line, served as tools: one tool per `qits` command, named by its path joined with `_`" +
		" (`qits work update` is `work_update`). Each call runs the command as you, with the bearer this connection carries:" +
		" what your credential may not do on the CLI, it may not do here. The result is what the command prints; `-o json` is" +
		" the default where a command offers it. A failed command is a result with isError set, its stderr and its exit code.\n\n" +
		"A connection whose URL carries agentReadOnly=true is read-only: it is offered only the tools that change nothing, and" +
		" a call to any other answers that the tool does not exist.\n\n"
	return text + strings.Join(append([]string{fmt.Sprintf("Not served here (%d):", len(excluded))}, excluded...), "\n")
}

// commandLine is what the arguments mean: the words, each option as
// --name=value, and the positions after --. No shell reads it. The payload is
// the command's stdin.
func (t *tool) commandLine(raw json.RawMessage) (args []string, stdin []byte, err error) {
	given := map[string]json.RawMessage{}
	if len(raw) > 0 && json.Unmarshal(raw, &given) != nil {
		return nil, nil, errors.New("The arguments are no JSON object.")
	}
	for name := range given {
		known := slices.ContainsFunc(t.properties, func(p property) bool { return p.name == name })
		if !known && !(name == "output" && t.output) && !(name == payload && t.takesInput) {
			return nil, nil, fmt.Errorf("Unknown argument '%s' for %s.", name, t.name)
		}
	}
	args = slices.Clone(t.words)
	var positions []string
	for _, p := range t.properties {
		values, err := p.values(given[p.name])
		if err != nil {
			return nil, nil, err
		}
		for _, value := range values {
			if p.opposite {
				value = strconv.FormatBool(!strings.EqualFold(value, "true"))
			}
			if p.option == "" {
				positions = append(positions, value)
			} else {
				args = append(args, p.option+"="+value)
			}
		}
	}
	if t.output {
		values, err := property{name: "output", kind: "string"}.values(given["output"])
		if err != nil {
			return nil, nil, err
		}
		args = append(args, "--output="+append(values, "json")[0])
	}
	if len(positions) > 0 {
		args = append(append(args, "--"), positions...)
	}
	stdin = bytes.TrimSpace(given[payload])
	var text string
	switch {
	case string(stdin) == "null":
		stdin = nil
	case json.Unmarshal(stdin, &text) == nil:
		stdin = []byte(text)
	}
	return args, stdin, nil
}

// values are the texts of an argument; none for null.
func (p property) values(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	list, isList := value.([]any)
	switch {
	case value == nil:
		return nil, nil
	case !isList:
		list = []any{value}
	case !p.list:
		return nil, fmt.Errorf("'%s' takes one value, not a list.", p.name)
	}
	var texts []string
	for _, value := range list {
		text := fmt.Sprint(value)
		switch value := value.(type) {
		case nil, []any, map[string]any:
			return nil, fmt.Errorf("'%s' takes a plain value.", p.name)
		case json.Number:
			if whole, err := value.Float64(); err == nil && p.kind == "integer" && whole == float64(int64(whole)) {
				if _, err := value.Int64(); err != nil { // 5.0
					text = strconv.FormatInt(int64(whole), 10)
				}
			}
		}
		if p.kind == "boolean" && !strings.EqualFold(text, "true") && !strings.EqualFold(text, "false") {
			return nil, fmt.Errorf("'%s' is true or false.", p.name)
		}
		texts = append(texts, text)
	}
	return texts, nil
}
