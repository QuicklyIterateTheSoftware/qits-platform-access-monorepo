package choices

import (
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
)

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
	source := o.Root.Find(arg.Completes)
	// It runs without a question, so it must change nothing, whatever a spec says.
	if source == nil || !source.Runs || !source.Reads || source.Behaves != "" {
		return nil
	}
	for _, other := range source.Args {
		if required(other) && (other.Name == arg.Name || o.Command.Arg(other.Name) == nil) {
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
	var names []string
	for _, other := range source.Args {
		if other.Name != arg.Name && other.Name != "--output" && which(other) && o.Command.Arg(other.Name) != nil {
			names = append(names, other.Name)
		}
	}
	return names
}

func required(arg catalog.Arg) bool { return arg.Required || arg.Needed }

// Line is the command line that lists the argument's values, without qits. It
// is for an argument that has a source.
func (o Of) Line(arg catalog.Arg) []string {
	source, line := o.Source(arg), strings.Fields(arg.Completes)
	var options []string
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
	if source.Arg("--output") != nil {
		line = append(line, "--output", "table")
	}
	return line
}
