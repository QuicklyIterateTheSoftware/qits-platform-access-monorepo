// Package index is the list of generated commands. Each release ships one,
// commands.json, made by cmd/commandindex from the services' specs. At run
// time a service's part is replaced by a newer one from the cache, which a
// background process keeps fresh.
package index

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Format is raised when an older cache can no longer be read, or when a spec
// that did not change now makes other commands.
const Format = 4

//go:embed commands.json
var shipped []byte

// Index is the shipped file.
type Index struct {
	Format   int       `json:"format"`
	MadeAt   time.Time `json:"madeAt"`
	Services []Part    `json:"services"`
}

// Part is what one service's spec says.
type Part struct {
	Service     string `json:"service"` // its host name, such as orchestrator
	SpecVersion string `json:"specVersion"`
	ETag        string `json:"etag,omitempty"`
	// MadeAt is when cmd/commandindex read the spec. A shipped part without it
	// has the date of the index, and a part read at run time has none.
	MadeAt time.Time `json:"madeAt,omitzero"`
	// Groups describe the words above the commands ("orchestrator").
	Groups   map[string]Group `json:"groups,omitempty"`
	Commands []Command        `json:"commands"`
}

type Group struct {
	Summary string   `json:"summary"`
	Notes   []string `json:"notes,omitempty"`
}

// Command is one generated command, with all that parsing, help and the
// request need. The README of qits-integrations-golib describes the fields.
type Command struct {
	Command  string   `json:"command"`
	Summary  string   `json:"summary"`
	Notes    []string `json:"notes,omitempty"`
	Examples []string `json:"examples,omitempty"`

	OperationID string   `json:"operationId,omitempty"`
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	Roles       []string `json:"roles,omitempty"`

	Args       []Arg    `json:"args,omitempty"` // positions first
	ExactlyOne []string `json:"exactlyOne,omitempty"`
	// MinFields: a body with fewer fields is refused; with 1, a call that changes nothing.
	MinFields int     `json:"minFields,omitempty"`
	Stdin     string  `json:"stdin,omitempty"`
	Confirm   string  `json:"confirm,omitempty"`
	Seconds   float64 `json:"seconds,omitempty"` // to wait for the answer

	BodyType     string `json:"bodyType,omitempty"`
	BodyRequired bool   `json:"bodyRequired,omitempty"`
	// BodySchema is there when stdin is the body, its references resolved.
	BodySchema json.RawMessage `json:"bodySchema,omitempty"`
	AnswerType string          `json:"answerType,omitempty"`
	Output     Output          `json:"output,omitzero"`

	Service string `json:"-"` // of the part

	// For commands written in Go only.
	ExitCodes []string `json:"-"` // what 0, 1, 2, ... mean, when help must differ
	NoOutput  bool     `json:"-"` // there is no -o
	Hidden    bool     `json:"-"` // left out of the help of its group
}

// Timeout is how long to wait for the answer to begin; 0 is the default.
func (c *Command) Timeout() time.Duration { return time.Duration(c.Seconds * float64(time.Second)) }

// Output says what the table shows (qits-4472).
type Output struct {
	Rows    string            `json:"rows,omitempty"`
	Columns []string          `json:"columns,omitempty"`
	Text    string            `json:"text,omitempty"`
	Warn    map[string]string `json:"warn,omitempty"`
}

// Arg is one parameter or body field.
type Arg struct {
	Key         string   `json:"key"`  // as in the spec: limit, body.reason
	In          string   `json:"in"`   // path, query, header, cookie or body
	Name        string   `json:"name"` // the parameter, or the field's path
	Options     []string `json:"options,omitempty"`
	Position    int      `json:"position,omitempty"`
	Type        string   `json:"type"`            // string, integer, number, boolean or array
	Items       string   `json:"items,omitempty"` // the type of an array's items
	Description string   `json:"description,omitempty"`
	Enum        []any    `json:"enum,omitempty"`
	Minimum     *float64 `json:"minimum,omitempty"`
	Maximum     *float64 `json:"maximum,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Default     any      `json:"default,omitempty"`
	Fixed       any      `json:"fixed,omitempty"`
	Negate      bool     `json:"negate,omitempty"`
	Words       bool     `json:"words,omitempty"`
	Label       string   `json:"label,omitempty"` // names a position in help and MCP
	Completes   string   `json:"completes,omitempty"`
	// Column is the heading of the values in the table of Completes; "" is the first.
	Column string `json:"column,omitempty"`
	// Words the caller may give in place of a value, and what each sends.
	Values map[string]any `json:"values,omitempty"`
	Blank  bool           `json:"blank,omitempty"` // a blank text is sent, else it is none
	Hidden bool           `json:"-"`               // left out of help; written in Go only
	// Raw takes the value as it is: a comma ends no item of a list, a blank text
	// is a text, and a list that is a position takes all words. Written in Go only.
	Raw bool `json:"-"`
	// Filled: a blank value is refused, not taken as none. Written in Go only.
	Filled bool `json:"-"`

	// What TAB and the TUI offer. Written in Go only, beside Completes.
	// Within is the option of Completes whose value begins each of the values,
	// with a dash behind it: qits-12 is in --project qits.
	Within string `json:"-"`
	// Where keeps only rows of Completes' table whose column matches a value,
	// in the form "COLUMN=VALUE" (case-insensitive). Written in Go only.
	Where string `json:"-"`
	// Offers are the usual values. Unlike Enum it refuses no other.
	Offers []string `json:"-"`
	// Path is a file or a folder of this machine.
	Path bool `json:"-"`
	// Needed: not required, but without it the command lists nothing.
	Needed bool `json:"-"`
}

// Switch says whether the option takes no value.
func (a Arg) Switch() bool { return a.Type == "boolean" && len(a.Values) == 0 }

// ValueWords are those of Values: what sends true first, then false, then null.
func (a Arg) ValueWords() []string {
	return slices.SortedFunc(maps.Keys(a.Values), func(x, y string) int {
		return cmp.Or(strings.Compare(fmt.Sprint(a.Values[y]), fmt.Sprint(a.Values[x])), strings.Compare(x, y))
	})
}

// Word is what a text of Values sends, whatever its case.
func (a Arg) Word(text string) (sends any, ok bool) {
	for word, sends := range a.Values {
		if strings.EqualFold(word, strings.TrimSpace(text)) {
			return sends, true
		}
	}
	return nil, false
}

// Shipped is the index of this release.
func Shipped() (Index, error) { return Parse(shipped) }

func Parse(raw []byte) (Index, error) {
	var idx Index
	if err := json.Unmarshal(raw, &idx); err != nil {
		return idx, err
	}
	if idx.Format != Format {
		return idx, fmt.Errorf("the index has format %d, not %d", idx.Format, Format)
	}
	return idx, nil
}

// Clash is a command that two services claim.
type Clash struct{ Command, Keeps, Refused string }

func (c Clash) String() string {
	return fmt.Sprintf("The services %s and %s both offer `qits %s`; %s keeps it.", c.Keeps, c.Refused, c.Command, c.Keeps)
}

// Commands are the commands of all parts, each once and with its service. Of
// two services that claim one command, its owner in the earlier index keeps
// it, else the first by name.
func Commands(parts []Part, earlier Index) ([]Command, []Clash) {
	owner := map[string]string{}
	for _, part := range earlier.Services {
		for _, c := range part.Commands {
			if owner[c.Command] == "" {
				owner[c.Command] = part.Service
			}
		}
	}
	parts = slices.Clone(parts)
	slices.SortFunc(parts, func(a, b Part) int { return strings.Compare(a.Service, b.Service) })
	claimed := map[string][]Command{}
	var names []string
	for _, part := range parts {
		for _, c := range part.Commands {
			c.Service = part.Service
			if claimed[c.Command] == nil {
				names = append(names, c.Command)
			}
			claimed[c.Command] = append(claimed[c.Command], c)
		}
	}
	slices.Sort(names)
	var commands []Command
	var clashes []Clash
	for _, name := range names {
		all := claimed[name]
		keeps := max(0, slices.IndexFunc(all, func(c Command) bool { return c.Service == owner[name] }))
		commands = append(commands, all[keeps])
		for i, c := range all {
			if i != keeps {
				clashes = append(clashes, Clash{name, all[keeps].Service, c.Service})
			}
		}
	}
	return commands, clashes
}

// Check says what is malformed in an index, for the test of the committed
// file and before one is written.
func Check(idx Index) []string {
	var wrong []string
	add := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }
	if idx.MadeAt.IsZero() {
		add("madeAt is missing")
	}
	services, commands := map[string]bool{}, map[string]bool{}
	for _, part := range idx.Services {
		if part.Service == "" || part.SpecVersion == "" || services[part.Service] {
			add("service %q has no name, no spec version, or is there twice", part.Service)
		}
		services[part.Service] = true
		for _, c := range part.Commands {
			if c.Command == "" || commands[c.Command] {
				add("command %q has no name or is there twice", c.Command)
			}
			commands[c.Command] = true
			if c.Summary == "" || c.Method == "" || !strings.HasPrefix(c.Path, "/") {
				add("%s: no summary, method or path", c.Command)
			}
			if c.Stdin == "body" && !json.Valid(c.BodySchema) {
				add("%s: stdin is the body, and there is no schema", c.Command)
			}
			for _, arg := range c.Args {
				if arg.Fixed == nil && len(arg.Options) == 0 && arg.Position == 0 {
					add("%s: %s has neither option nor position", c.Command, arg.Key)
				}
				if arg.In == "path" && !strings.Contains(c.Path, "{"+arg.Name+"}") {
					add("%s: %s is not in the path", c.Command, arg.Key)
				}
			}
			for _, key := range c.ExactlyOne {
				if !slices.ContainsFunc(c.Args, func(a Arg) bool { return a.Key == key }) {
					add("%s: exactlyOne names %s, which is no argument", c.Command, key)
				}
			}
		}
	}
	return wrong
}

// SplitCompletes splits a Completes string at the first option token, so fixed
// option flags (such as "--state ACTIVE") stay separate from the command path.
func SplitCompletes(completes string) (command string, fixed []string) {
	fields := strings.Fields(completes)
	for i, word := range fields {
		if strings.HasPrefix(word, "-") {
			return strings.Join(fields[:i], " "), fields[i:]
		}
	}
	return strings.Join(fields, " "), nil
}

// CheckCompletes removes each `completes` that cannot list values, and says
// why. A command may name one of another service, so only the whole index can
// be checked. handWritten are the commands outside the index.
func CheckCompletes(parts []Part, handWritten []string) []string {
	commands := map[string]Command{}
	for _, part := range parts {
		for _, c := range part.Commands {
			commands[c.Command] = c
		}
	}
	var wrong []string
	for _, part := range parts {
		for _, c := range part.Commands {
			for i := range c.Args {
				arg := &c.Args[i]
				if arg.Completes == "" {
					continue
				}
				cmdName, fixed := SplitCompletes(arg.Completes)
				if slices.Contains(handWritten, cmdName) {
					continue
				}
				target, ok := commands[cmdName]
				why := "is no command"
				if ok {
					why = target.cannotList(c, arg.Column, fixed)
				}
				if why != "" {
					wrong = append(wrong, fmt.Sprintf("%s: %s completes `%s`, which %s", c.Command, arg.Key, arg.Completes, why))
					arg.Completes, arg.Column = "", ""
				}
			}
		}
	}
	return wrong
}

// cannotList is why the command cannot list values for an option of `of`, or
// "". Options both have or fixed flags in Completes are passed on.
func (c Command) cannotList(of Command, column string, fixed []string) string {
	if c.Method != "GET" {
		return "does not read"
	}
	if len(c.Output.Columns) == 0 {
		return "has no columns"
	}
	if column != "" && !slices.ContainsFunc(c.Output.Columns, func(path string) bool { return columnHeading(path) == column }) {
		return fmt.Sprintf("has no column %q", column)
	}
	for _, arg := range c.Args {
		shared := slices.ContainsFunc(of.Args, func(a Arg) bool {
			return slices.ContainsFunc(a.Options, func(option string) bool { return slices.Contains(arg.Options, option) })
		})
		supplied := slices.ContainsFunc(fixed, func(token string) bool {
			if !strings.HasPrefix(token, "-") {
				return false
			}
			name, _, _ := strings.Cut(token, "=")
			return slices.Contains(arg.Options, name)
		})
		if arg.Required && !shared && !supplied {
			return "needs " + arg.Shown()
		}
	}
	return ""
}

// columnHeading is the table heading a client makes from an output column path
// (matching internal/cli.heading).
func columnHeading(path string) string {
	var out strings.Builder
	before := ' '
	for _, r := range path {
		if r == '.' {
			r = ' '
		} else if unicode.IsUpper(r) && !unicode.IsUpper(before) && before != ' ' {
			out.WriteByte(' ')
		}
		out.WriteRune(unicode.ToUpper(r))
		before = r
	}
	return out.String()
}

// Shown is the option's name, else what stands at the position: <slug>.
func (a Arg) Shown() string {
	if len(a.Options) > 0 {
		return a.Options[0]
	}
	return a.Value()
}

// Value is the placeholder for the argument's value: <run-id>.
func (a Arg) Value() string {
	name := a.Name[strings.LastIndex(a.Name, ".")+1:]
	switch {
	case a.Label != "":
		name = a.Label
	case len(a.Values) > 0:
		words := strings.Join(a.ValueWords(), "|")
		if a.Type != "boolean" {
			one := a
			one.Values = nil
			words = strings.Trim(one.Value(), "<>") + "|" + words
		}
		name = words
	case a.Type == "integer" || a.Type == "number":
		return "<n>"
	case len(a.Options) > 0:
		name = strings.TrimPrefix(a.Options[0], "--")
	}
	if a.Type == "array" && !a.Raw {
		return "<" + name + ">[,<" + name + ">...]"
	}
	return "<" + name + ">"
}
