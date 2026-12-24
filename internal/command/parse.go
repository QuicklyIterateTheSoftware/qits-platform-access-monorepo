package command

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// Line is a parsed command line.
type Line struct {
	Node    *Node
	Help    bool
	Version bool
	JSON    bool
	Yes     bool
	// Values are what to send, by the argument's key: text, json.Number, bool
	// or a list of these. Defaults and fixed values are in it.
	Values map[string]any
	// Missing is set instead of an error when only required arguments are
	// missing and stdin is the body: with empty stdin the schema is printed.
	Missing error
}

// UsageError is printed with the usage of Node, and exits with 2.
type UsageError struct {
	Message string
	Node    *Node
	// Unknown: the words name no command.
	Unknown bool
	// Unmatched: the command is known, but a word or an option of the line is
	// not. The service may have added it since the part was read.
	Unmatched bool
}

func (e *UsageError) Error() string { return e.Message }

// Parse reads a command line. The error is a *UsageError or a *failure.Error.
func (n *Node) Parse(args []string) (*Line, error) {
	node, rest := n.resolve(args)
	line := &Line{Node: node, Values: map[string]any{}}
	p := parser{line: line, usage: func(format string, args ...any) error {
		return &UsageError{Message: fmt.Sprintf(format, args...), Node: node}
	}}
	if err := p.read(rest); err != nil {
		return nil, err
	}
	if line.Help || line.Version {
		return line, nil
	}
	if node.Command == nil {
		if len(p.unmatched) > 0 {
			return nil, &UsageError{Message: p.unmatchedMessage(), Node: node, Unknown: !isOption(p.unmatched[0].text)}
		}
		return nil, p.usage("Name a command.")
	}
	return line, p.finish()
}

type parser struct {
	line      *Line
	usage     func(string, ...any) error
	given     []string // keys, in the order given
	words     []token
	unmatched []token
	output    bool
}

func (p *parser) read(rest []token) error {
	command := p.line.Node.Command
	ownVersion := command != nil && find(command, "--version") != nil
	// Help asks for nothing else to be right.
	for _, t := range rest {
		if !t.plain {
			p.line.Help = p.line.Help || t.text == "-h" || t.text == "--help" || t.text == "-hV"
			p.line.Version = p.line.Version || t.text == "-V" || t.text == "--version" && !ownVersion
		}
	}
	if p.line.Help || p.line.Version {
		return nil
	}
	for i := 0; i < len(rest); i++ {
		t := rest[i]
		if t.plain || !isOption(t.text) {
			p.words = append(p.words, t)
			continue
		}
		name, value, attached := strings.Cut(t.text, "=")
		if strings.HasPrefix(name, "-o") && !strings.HasPrefix(name, "--") && len(t.text) > 2 {
			name, value, attached = "-o", strings.TrimPrefix(t.text[2:], "="), true
		}
		// next is the option's value: attached, or the next argument.
		next := func(label string) (string, error) {
			if attached {
				return value, nil
			}
			if i+1 == len(rest) || rest[i+1].index != t.index+1 {
				return "", p.usage("Missing required parameter for option '%s' (%s)", name, label)
			}
			if following := rest[i+1]; !following.plain && p.known(following.text) {
				return "", p.usage("Expected parameter for option '%s' but found '%s'", name, following.text)
			}
			i++
			return rest[i].text, nil
		}
		var arg *index.Arg
		if command != nil {
			arg = find(command, name)
		}
		switch {
		case arg != nil:
			if err := p.option(arg, name, value, attached, next); err != nil {
				return err
			}
		case (name == "-o" || name == "--output") && p.line.Node.hasOutput():
			format, err := next("table|json")
			if err != nil {
				return err
			}
			if p.output {
				return p.usage("option '--output' (table|json) should be specified only once")
			}
			p.output = true
			switch strings.ToLower(format) {
			case "json":
				p.line.JSON = true
			case "table", "text": // `observe` calls it text
			default:
				return failure.Usagef("--output is table or json, not '%s'.", format)
			}
		case name == "--yes" && command != nil && command.Confirm != "" && !attached:
			p.line.Yes = true
		case isAddress(name) && command != nil:
			return failure.Usagef("%s is gone: qits finds the services itself. A test sets %s instead.",
				name, platform.Variable(strings.TrimSuffix(strings.TrimPrefix(name, "--"), "-url")))
		default:
			p.unmatched = append(p.unmatched, t)
		}
	}
	if command == nil {
		p.unmatched = append(p.unmatched, p.words...)
		slices.SortFunc(p.unmatched, func(a, b token) int { return a.index - b.index })
	}
	return nil
}

func (p *parser) known(text string) bool {
	name, _, _ := strings.Cut(text, "=")
	return slices.Contains([]string{"-o", "--output", "-h", "--help", "-V", "--version"}, name) ||
		p.line.Node.Command != nil && find(p.line.Node.Command, name) != nil
}

// Negative is the option that sends false: --no-..., else the first.
func Negative(arg *index.Arg) string {
	i := slices.IndexFunc(arg.Options, func(option string) bool { return strings.HasPrefix(option, "--no-") })
	return arg.Options[max(i, 0)]
}

func (p *parser) option(arg *index.Arg, name, value string, attached bool, next func(string) (string, error)) error {
	if arg.Switch() {
		on := true
		if attached {
			var err error
			if on, err = strconv.ParseBool(strings.ToLower(value)); err != nil {
				return p.usage("Invalid value for option '%s': '%s' is not a boolean", name, value)
			}
		}
		if arg.Negate && name == Negative(arg) {
			on = !on
		}
		return p.set(arg, on)
	}
	text, err := next(arg.Value())
	if err != nil {
		return err
	}
	return p.text(arg, "option '"+name+"'", text)
}

// listed is a text in the spelling of the values the spec lists, whatever its
// case. Another value is refused here, as the Java CLI does.
func (p *parser) listed(arg *index.Arg, where, text string) (any, error) {
	var names []string
	for _, value := range arg.Enum {
		if name, ok := value.(string); ok {
			if strings.EqualFold(name, strings.TrimSpace(text)) {
				return name, nil
			}
			names = append(names, name)
		}
	}
	if len(names) == 0 || strings.TrimSpace(text) == "" { // blank is as if it was not given
		return text, nil
	}
	return nil, p.usage("Invalid value for %s: expected one of [%s] (case-insensitive) but was '%s'", where, strings.Join(names, ", "), text)
}

// text converts and stores a value. where names it in a message.
func (p *parser) text(arg *index.Arg, where, text string) error {
	one := func(kind, text string) (any, error) {
		switch kind {
		case "integer":
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				return nil, p.usage("Invalid value for %s: '%s' is not an int", where, text)
			}
			return p.inRange(arg, strconv.FormatInt(n, 10)) // 007 is no JSON
		case "number":
			// A JSON number: no NaN, no hexadecimal.
			if !json.Valid([]byte(text)) || strings.Trim(text, "+-.0123456789eE") != "" {
				return nil, p.usage("Invalid value for %s: '%s' is not a number", where, text)
			}
			return p.inRange(arg, text)
		case "boolean":
			on, err := strconv.ParseBool(strings.ToLower(text))
			if err != nil {
				return nil, p.usage("Invalid value for %s: '%s' is not a boolean", where, text)
			}
			return on, nil
		}
		return p.listed(arg, where, text)
	}
	if arg.Type != "array" {
		value, err := one(arg.Type, text)
		if len(arg.Values) > 0 {
			value, err = word(arg, text, one)
		}
		if err != nil {
			return err
		}
		return p.set(arg, value)
	}
	list, _ := p.line.Values[arg.Key].([]any)
	if list == nil {
		list = []any{}
	}
	parts := strings.Split(text, ",")
	if arg.Raw {
		parts = []string{text}
	}
	for _, part := range parts {
		if !arg.Raw {
			if part = strings.TrimSpace(part); part == "" {
				continue
			}
		}
		value, err := one(arg.Items, part)
		if err != nil {
			return err
		}
		list = append(list, value)
	}
	p.line.Values[arg.Key] = list
	if !slices.Contains(p.given, arg.Key) {
		p.given = append(p.given, arg.Key)
	}
	return nil
}

// word is the value of an argument that has Values. A blank text is as if it
// was not given. plainly reads one that is none of the words.
func word(arg *index.Arg, text string, plainly func(kind, text string) (any, error)) (any, error) {
	if sends, ok := arg.Word(text); ok {
		return stated(sends), nil
	}
	trimmed, others := strings.TrimSpace(text), arg.ValueWords()
	if trimmed == "" {
		return text, nil
	}
	is := ""
	switch arg.Type {
	case "boolean":
		if strings.EqualFold(trimmed, "true") || strings.EqualFold(trimmed, "false") {
			return strings.EqualFold(trimmed, "true"), nil
		}
		is = strings.Join(append(others, "true"), ", ") + " or false"
	case "integer", "number":
		value, err := plainly(arg.Type, trimmed)
		if err == nil {
			return value, nil
		}
		is = map[string]string{"integer": "a whole number", "number": "a number"}[arg.Type]
		if arg.Minimum != nil {
			is += " from " + plain(*arg.Minimum)
		}
		if arg.Maximum != nil {
			is += " to " + plain(*arg.Maximum)
		}
		is += ", or `" + strings.Join(others, "`, `") + "`"
	default:
		return plainly(arg.Type, text)
	}
	return nil, failure.Usagef("%s must be %s, not '%s'.", arg.Shown(), is, text)
}

func (p *parser) inRange(arg *index.Arg, text string) (any, error) {
	n, _ := strconv.ParseFloat(text, 64)
	if arg.Minimum != nil && n < *arg.Minimum {
		return nil, failure.Usagef("%s is at least %s, not %s.", arg.Shown(), plain(*arg.Minimum), text)
	}
	if arg.Maximum != nil && n > *arg.Maximum {
		return nil, failure.Usagef("%s is at most %s, not %s.", arg.Shown(), plain(*arg.Maximum), text)
	}
	return json.Number(text), nil
}

func plain(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func (p *parser) set(arg *index.Arg, value any) error {
	if slices.Contains(p.given, arg.Key) {
		value := ""
		if !arg.Switch() {
			value = " (" + arg.Value() + ")"
		}
		return p.usage("option '%s'%s should be specified only once", arg.Shown(), value)
	}
	p.given = append(p.given, arg.Key)
	p.line.Values[arg.Key] = value
	return nil
}

// finish places the words, adds the defaults and checks what is missing.
func (p *parser) finish() error {
	command := p.line.Node.Command
	place := 0
	for i := range command.Args {
		arg := &command.Args[i]
		// One given as an option leaves its place to the next.
		if arg.Position == 0 || slices.Contains(p.given, arg.Key) || len(p.words) == 0 {
			continue
		}
		text := p.words[0].text
		p.words = p.words[1:]
		if arg.Words {
			for _, word := range p.words {
				text += " " + word.text
			}
			p.words = nil
		}
		if err := p.text(arg, fmt.Sprintf("positional parameter at index %d (%s)", place, arg.Value()), text); err != nil {
			return err
		}
		place++
		for arg.Raw && arg.Type == "array" && len(p.words) > 0 {
			if err := p.text(arg, arg.Value(), p.words[0].text); err != nil {
				return err
			}
			p.words = p.words[1:]
		}
	}
	p.unmatched = append(p.unmatched, p.words...)
	slices.SortFunc(p.unmatched, func(a, b token) int { return a.index - b.index })

	missing := p.missing()
	if missing != nil && (command.Stdin != "body" || len(p.unmatched) > 0) {
		return missing
	}
	p.line.Missing = missing
	if len(p.unmatched) > 0 {
		return &UsageError{Message: p.unmatchedMessage(), Node: p.line.Node, Unmatched: true}
	}
	for i := range command.Args {
		arg := &command.Args[i]
		value, given := p.line.Values[arg.Key]
		text, isText := value.(string)
		list, isList := value.([]any)
		// With a default, a blank value is more likely an unset shell variable: `--sha="$SHA"` must not
		// approve whatever is there.
		_, standsIn := arg.Default.(string)
		if given && (arg.Required || arg.Filled || standsIn) && (isText && strings.TrimSpace(text) == "" || isList && len(list) == 0) {
			return failure.Usagef("%s needs a value.", arg.Shown())
		}
		if given && isText && !arg.Raw && !arg.Blank && strings.TrimSpace(text) == "" { // as in the Java CLI, a blank option is none
			delete(p.line.Values, arg.Key)
			p.given = slices.DeleteFunc(p.given, func(key string) bool { return key == arg.Key })
			given = false
		}
		switch {
		case arg.Fixed != nil:
			p.line.Values[arg.Key] = stated(arg.Fixed)
		case !given && arg.Default != nil:
			p.line.Values[arg.Key] = stated(arg.Default)
		}
	}
	if given := slices.DeleteFunc(slices.Clone(command.ExactlyOne), func(key string) bool {
		return !slices.Contains(p.given, key)
	}); len(command.ExactlyOne) > 0 && len(given) != 1 {
		var labels []string
		for _, arg := range command.Args {
			if slices.Contains(command.ExactlyOne, arg.Key) {
				labels = append(labels, arg.Shown())
			}
		}
		return failure.Usagef("Give exactly one of %s. Nothing was sent.", strings.Join(labels, " and "))
	}
	return nil
}

// stated is a value of the spec as Values holds it.
func stated(v any) any {
	if n, ok := v.(float64); ok {
		return json.Number(plain(n))
	}
	return v
}

func (p *parser) missing() error {
	var options, words []string
	for _, arg := range p.line.Node.Command.Args {
		if !arg.Required || slices.Contains(p.given, arg.Key) {
			continue
		}
		if len(arg.Options) > 0 {
			options = append(options, "'"+arg.Options[0]+"="+arg.Value()+"'")
		} else {
			words = append(words, "'"+arg.Value()+"'")
		}
	}
	what := "options and parameters"
	switch {
	case len(options)+len(words) == 0:
		return nil
	case len(words) == 0:
		what = "option"
	case len(options) == 0:
		what = "parameter"
	}
	all := append(options, words...)
	if len(all) > 1 && !strings.HasSuffix(what, "s") {
		what += "s"
	}
	return p.usage("Missing required %s: %s", what, strings.Join(all, ", "))
}

func (p *parser) unmatchedMessage() string {
	var quoted []string
	for _, t := range p.unmatched {
		quoted = append(quoted, "'"+t.text+"'")
	}
	first, many := p.unmatched[0], ""
	if len(quoted) > 1 {
		many = "s"
	}
	if isOption(first.text) {
		return "Unknown option" + many + ": " + strings.Join(quoted, ", ")
	}
	place := " at index "
	if many != "" {
		place = "s from index "
	}
	return "Unmatched argument" + place + strconv.Itoa(first.index) + ": " + strings.Join(quoted, ", ")
}
