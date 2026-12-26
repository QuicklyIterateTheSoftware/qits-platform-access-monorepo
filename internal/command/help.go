package command

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testcount"
)

const (
	width = 80
	// column is the widest place for an option's description to start.
	column = 28
)

const (
	OutputHelp = "table (the default) is for people. json: the service's answer, pretty-printed."
	YesHelp    = "Do not ask for the confirmation."
)

var exitCodes = []string{
	"Done.",
	"The platform refused (the message names the status), or cannot be reached.",
	"Used wrongly, not signed in, or the session ended (run `qits login`).",
}

type row struct{ left, right string }

// hasOutput: a command may have no -o.
func (n *Node) hasOutput() bool { return n.Command == nil || !n.Command.NoOutput }

// Help writes the usage, options, notes, exit codes and examples of a
// command or a group, in the form the Java CLI has.
func (n *Node) Help(w io.Writer) {
	fmt.Fprintln(w, wrap("Usage: "+n.synopsis(), width, "       "))
	var options []row
	var notes, examples []string
	if c := n.Command; c != nil {
		text(w, c.Summary)
		options, notes, examples = rows(c), Notes(c), c.Examples
	}
	text(w, n.Group.Summary)
	notes = append(notes, n.Group.Notes...)
	version := "  -V, --version"
	if n.Command != nil && find(n.Command, "--version") != nil {
		version = "  -V"
	}
	options = append(options,
		row{"  -h, --help", "Show this help message and exit."},
		row{version, "Print version information and exit."})
	if n.hasOutput() {
		options = append(options, row{"  -o, --output=table|json", OutputHelp})
	}
	slices.SortStableFunc(options, func(a, b row) int { return strings.Compare(sortName(a.left), sortName(b.left)) })
	table(w, options)
	if len(n.Children) > 0 {
		fmt.Fprintln(w, "Commands:")
		var commands []row
		for _, child := range n.Sorted() {
			if child.Hidden() {
				continue
			}
			summary := child.Group.Summary
			if child.Command != nil {
				summary = child.Command.Summary
			}
			if summary == "" {
				var names []string
				for _, below := range child.Sorted() {
					names = append(names, below.Words[len(below.Words)-1])
				}
				summary = "Commands: " + strings.Join(names, ", ") + "."
			}
			commands = append(commands, row{"  " + child.Words[len(child.Words)-1], summary})
		}
		table(w, commands)
	}
	if len(notes) > 0 {
		fmt.Fprint(w, "\nNotes:\n")
		for _, note := range notes {
			fmt.Fprintln(w, wrap("- "+note, width, ""))
		}
	}
	if n.Command != nil {
		fmt.Fprint(w, "\nExit codes:\n")
		for code, meaning := range ExitCodes(n.Command) {
			fmt.Fprintf(w, "  %d   %s\n", code, strings.ReplaceAll(wrap(meaning, width-6, ""), "\n", "\n      "))
		}
	}
	if len(examples) > 0 {
		fmt.Fprint(w, "\nExamples:\n")
		for _, example := range examples {
			fmt.Fprintln(w, "  "+example) // whole, so it can be copied
		}
	}
}

// Usage writes what a person needs after a mistake: the usage line, the names
// of the commands, and where the rest is.
func (n *Node) Usage(w io.Writer) {
	fmt.Fprintln(w, wrap("Usage: "+n.synopsis(), width, "       "))
	if len(n.Children) > 0 {
		var names []string
		for _, child := range n.Sorted() {
			if !child.Hidden() {
				names = append(names, child.Words[len(child.Words)-1])
			}
		}
		fmt.Fprintln(w, wrap("Commands: "+strings.Join(names, ", "), width, "  "))
	}
	fmt.Fprintf(w, "`%s --help` says more.\n", n.Name())
}

// OwnNotes are the command's, and what this program adds to its table.
func OwnNotes(c *index.Command) []string {
	notes := slices.Clone(c.Notes)
	if column, ok := testcount.ColumnOf(c.OperationID); ok {
		notes = append(notes, column.Note)
	}
	return notes
}

// Notes are OwnNotes, and what follows from the command's other fields.
func Notes(c *index.Command) []string {
	notes := OwnNotes(c)
	if c.Stdin == "body" {
		notes = append(notes, "Reads the body on stdin, as JSON. With nothing on stdin it sends nothing, prints the body's JSON schema and exits with 0.")
	} else if field, ok := strings.CutPrefix(c.Stdin, "body."); ok {
		notes = append(notes, "Reads the "+field+" on stdin, as text.")
	}
	if len(c.Roles) > 0 {
		notes = append(notes, "Takes one of the roles "+strings.Join(c.Roles, ", ")+".")
	}
	return notes
}

// ExitCodes say what 0, 1, 2, ... mean.
func ExitCodes(c *index.Command) []string {
	if c.ExitCodes != nil {
		return c.ExitCodes
	}
	return exitCodes
}

func text(w io.Writer, line string) {
	if line != "" {
		fmt.Fprintln(w, wrap(line, width, ""))
	}
}

// sortName: positions first, then options by their long name.
func sortName(left string) string {
	if _, long, ok := strings.Cut(left, "--"); ok {
		return long
	}
	return ""
}

func rows(c *index.Command) []row {
	var out []row
	for _, arg := range c.Args {
		if arg.Fixed != nil || arg.Hidden {
			continue
		}
		description := Describe(c, arg)
		if len(arg.Options) == 0 {
			out = append(out, row{"      " + arg.Value(), description})
			continue
		}
		left := "      " + strings.Join(arg.Options, ", ")
		if !arg.Switch() {
			left += "=" + arg.Value()
		}
		out = append(out, row{left, description})
	}
	if c.Confirm != "" {
		out = append(out, row{"      --yes", YesHelp})
	}
	return out
}

// Describe is the argument's description with its values and default.
func Describe(c *index.Command, arg index.Arg) string {
	description := arg.Description
	if values := enum(arg); values != "" {
		description = strings.TrimSpace(description + " One of: " + values + ".")
	}
	if arg.Default != nil && !arg.Switch() {
		description = strings.TrimSpace(fmt.Sprintf("%s Default: %v.", description, stated(arg.Default)))
	}
	if slices.Contains(c.ExactlyOne, arg.Key) {
		description = strings.TrimSpace(description + " Exactly one of the options " + strings.Join(labels(c), " and ") + ".")
	}
	return description
}

func enum(arg index.Arg) string {
	var values []string
	for _, value := range arg.Enum {
		values = append(values, fmt.Sprint(value))
	}
	return strings.Join(values, ", ")
}

func labels(c *index.Command) []string {
	var out []string
	for _, arg := range c.Args {
		if slices.Contains(c.ExactlyOne, arg.Key) {
			out = append(out, arg.Shown())
		}
	}
	return out
}

func (n *Node) synopsis() string {
	parts := []string{n.Name(), "[-hV]"}
	if c := n.Command; c != nil {
		var switches, options, words []string
		for _, arg := range c.Args {
			switch {
			case arg.Fixed != nil || arg.Hidden:
			case arg.Switch():
				switches = append(switches, "["+strings.Join(arg.Options, "|")+"]")
			case len(arg.Options) > 0:
				option := arg.Options[0] + "=" + arg.Value()
				if !arg.Required {
					option = "[" + option + "]"
				}
				if arg.Position > 0 {
					option = "(" + option + " | <" + strings.TrimPrefix(arg.Options[0], "--") + ">)"
				}
				options = append(options, option)
			default:
				word := arg.Value()
				if arg.Words || arg.Raw && arg.Type == "array" {
					word += "..."
				}
				if !arg.Required {
					word = "[" + word + "]"
				}
				words = append(words, word)
			}
		}
		if c.Confirm != "" {
			switches = append(switches, "[--yes]")
		}
		parts = append(append(parts, switches...), options...)
		if n.hasOutput() {
			parts = append(parts, "[-o=table|json]")
		}
		parts = append(parts, words...)
	} else {
		parts = append(parts, "[-o=table|json]")
	}
	if len(n.Children) > 0 {
		parts = append(parts, "[COMMAND]")
	}
	return strings.Join(parts, " ")
}

// table aligns the right side; a left side that is too long has its own line.
func table(w io.Writer, rows []row) {
	start := 0
	for _, r := range rows {
		start = max(start, len(r.left)+2)
	}
	start = min(start, column)
	for _, r := range rows {
		if r.right == "" {
			fmt.Fprintln(w, r.left)
			continue
		}
		left := r.left + strings.Repeat(" ", max(0, start-len(r.left)))
		if len(r.left)+2 > start {
			left = r.left + "\n" + strings.Repeat(" ", start)
		}
		wrapped := wrap(r.right, width-start-1, "  ")
		fmt.Fprintln(w, left+strings.ReplaceAll(wrapped, "\n", "\n"+strings.Repeat(" ", start)))
	}
}

// wrap breaks the text between words; later lines begin with indent.
func wrap(text string, width int, indent string) string {
	var out strings.Builder
	length := 0
	for i, word := range strings.Fields(text) {
		size := len([]rune(word))
		switch {
		case i == 0:
		case length+1+size > width:
			out.WriteString("\n" + indent)
			length = len(indent)
		default:
			out.WriteByte(' ')
			length++
		}
		out.WriteString(word)
		length += size
	}
	return out.String()
}
