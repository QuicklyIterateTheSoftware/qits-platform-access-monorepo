package catalog

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Skill is the help of all commands as a SKILL.md for an agent. root's own
// notes are the platform rules.
func Skill(root *Command) string {
	var md strings.Builder
	fmt.Fprintf(&md, "---\nname: %s\ndescription: \"%s\"\n---\n\n# %s\n\n", root.Name,
		strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(root.Description[0]), root.Name)
	paragraphs(&md, root.Description[1:])
	notes(&md, root, "## ")
	exitCodes(&md, root, "## ")
	sections(&md, root, root.Name)
	return strings.TrimRight(md.String(), "\n") + "\n"
}

func sections(md *strings.Builder, parent *Command, path string) {
	for _, c := range parent.Commands {
		name := path + " " + c.Name
		fmt.Fprintf(md, "## %s\n\n", name)
		paragraphs(md, c.Description)
		// A group's options are those it hands to its commands, which show them.
		if len(c.Commands) == 0 || slices.ContainsFunc(c.Args, func(a Arg) bool { return !a.Inherited }) {
			arguments(md, c, name)
		}
		notes(md, c, "### ")
		exitCodes(md, c, "### ")
		sections(md, c, name)
	}
}

func paragraphs(md *strings.Builder, texts []string) {
	for _, text := range texts {
		md.WriteString(text + "\n\n")
	}
}

// arguments writes the synopsis and the table of what the command takes.
func arguments(md *strings.Builder, c *Command, name string) {
	var positions, options []Arg
	for _, arg := range c.Args {
		if len(arg.Options) == 0 {
			positions = append(positions, arg)
		} else {
			options = append(options, arg)
		}
	}
	slices.SortStableFunc(options, func(a, b Arg) int {
		if a.Required != b.Required {
			if a.Required {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.TrimLeft(a.Name, "-"), strings.TrimLeft(b.Name, "-"))
	})
	usage, rows := name, ""
	for _, arg := range append(slices.Clone(options), positions...) {
		one := arg.Name
		if len(arg.Options) > 0 {
			one = arg.withValue(arg.Name)
		}
		if !arg.Required {
			one = "[" + one + "]"
		}
		usage += " " + one
	}
	for _, arg := range append(positions, options...) {
		left, right := arg.Name, arg.Description
		if len(arg.Options) > 0 {
			left = arg.withValue(strings.Join(arg.Options, ", "))
			if arg.Required {
				right = "Required. " + right
			}
		}
		escape := strings.NewReplacer("|", `\|`)
		rows += "| `" + escape.Replace(left) + "` | " + escape.Replace(right) + " |\n"
	}
	fmt.Fprintf(md, "```\n%s\n```\n\n", usage)
	if rows != "" {
		md.WriteString("| Name | What it does |\n|---|---|\n" + rows + "\n")
	}
}

func (a Arg) withValue(option string) string {
	if a.Label != "" {
		option += " " + a.Label
	}
	if a.Repeats {
		option += "..."
	}
	return option
}

func notes(md *strings.Builder, c *Command, heading string) {
	if strings.TrimSpace(strings.Join(c.Notes, "")) == "" {
		return
	}
	md.WriteString(heading + cmp.Or(c.NotesTitle, "Examples") + "\n\n")
	// Examples are code blocks, other lines text, with a blank line between.
	inCode, open := false, false
	end := func() {
		if inCode {
			md.WriteString("```\n")
		}
		if open {
			md.WriteString("\n")
		}
		inCode, open = false, false
	}
	for _, line := range c.Notes {
		text, example := strings.CutPrefix(line, "  ")
		if strings.TrimSpace(line) == "" {
			end()
			continue
		}
		if example != inCode {
			end()
			if example {
				md.WriteString("```\n")
			}
			inCode = example
		}
		md.WriteString(text + "\n")
		open = true
	}
	end()
}

func exitCodes(md *strings.Builder, c *Command, heading string) {
	if len(c.ExitCodes) == 0 {
		return
	}
	md.WriteString(heading + "Exit codes\n\n")
	for _, line := range c.ExitCodes {
		code, meaning, _ := strings.Cut(line, ":")
		fmt.Fprintf(md, "- `%s` %s\n", code, meaning)
	}
	md.WriteString("\n")
}
