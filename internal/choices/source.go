package choices

import (
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// Split splits a Completes string at the first option token:
// "agents list --state ACTIVE" -> "agents list", ["--state", "ACTIVE"].
func Split(completes string) (command string, fixed []string) {
	return index.SplitCompletes(completes)
}

// Command is the command path of a Completes string, without any fixed flags.
func Command(completes string) string {
	command, _ := Split(completes)
	return command
}

// Of is a command, and the values its arguments have so far, by their names.
type Of struct {
	Root, Command *catalog.Command
	Values        map[string]string
}

// Source is the command that lists the argument's values. It is nil when
// there is none, or when it requires what the command does not take.
func (o Of) Source(arg catalog.Arg) *catalog.Command {
	if arg.Completes == "" {
		return nil
	}
	command, fixed := Split(arg.Completes)
	source := o.Root.Find(command)
	// It runs without a question, so it must change nothing, whatever a spec says.
	if source == nil || !source.Runs || !source.Reads || source.Behaves != "" {
		return nil
	}
	for _, other := range source.Args {
		if required(other) && !hasFixed(other, fixed) && (other.Name == arg.Name || o.Command.Arg(other.Name) == nil) {
			return nil
		}
	}
	return source
}

// Needs are the arguments the source requires.
func (o Of) Needs(arg catalog.Arg) []string { return o.shared(arg, required) }

// Shared are the arguments of the source that the command has too: their
// values are passed on.
func (o Of) Shared(arg catalog.Arg) []string {
	return o.shared(arg, func(catalog.Arg) bool { return true })
}

func (o Of) shared(arg catalog.Arg, which func(catalog.Arg) bool) []string {
	source := o.Source(arg)
	if source == nil {
		return nil
	}
	_, fixed := Split(arg.Completes)
	var names []string
	for _, other := range source.Args {
		if other.Name != arg.Name && other.Name != "--output" && !hasFixed(other, fixed) && which(other) && o.Command.Arg(other.Name) != nil {
			names = append(names, other.Name)
		}
	}
	return names
}

func required(arg catalog.Arg) bool { return arg.Required || arg.Needed }

func hasFixed(arg catalog.Arg, fixed []string) bool {
	for _, token := range fixed {
		if !strings.HasPrefix(token, "-") {
			continue
		}
		name, _, _ := strings.Cut(token, "=")
		if slices.Contains(arg.Options, name) {
			return true
		}
	}
	return false
}

// Line is the command line that lists the argument's values, without qits. It
// is for an argument that has a source.
func (o Of) Line(arg catalog.Arg) []string {
	source := o.Source(arg)
	command, fixed := Split(arg.Completes)
	line := strings.Fields(command)
	options := slices.Clone(fixed)
	for _, name := range o.Shared(arg) {
		value, of := o.Values[name], source.Arg(name)
		switch {
		case strings.TrimSpace(value) == "":
		case len(of.Options) == 0:
			line = append(line, value)
		case of.Switch():
			options = append(options, name)
		default:
			options = append(options, name, value)
		}
	}
	line = append(line, options...)
	if out := source.Arg("--output"); out != nil && !hasFixed(*out, fixed) {
		line = append(line, "--output", "table")
	}
	return line
}
