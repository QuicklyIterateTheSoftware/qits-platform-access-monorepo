// Package handwritten is what a command written in Go states. cmd/qits lists
// them all.
package handwritten

import (
	"context"
	"fmt"
	"io"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// What a command does when it does not just print and end.
const (
	Streaming = "streaming" // runs until it is stopped
	Terminal  = "terminal"  // takes over the terminal
	Browser   = "browser"   // opens a browser
	CI        = "ci"        // is meant for a CI step
	Local     = "local"     // means something only on the caller's machine
)

// Command wins over a generated command of the same name.
type Command struct {
	// Its name, help and arguments, parsed and shown as a generated command's.
	// It has no service, method or path.
	index.Command
	// NoMCP and NoTUI are the reasons why the MCP server or the TUI does not
	// offer it; "" offers it.
	NoMCP, NoTUI string
	// Behaves is how it runs, for the TUI: one of the words below, or "".
	Behaves string
	// Reads: it changes nothing, so a read-only MCP connection offers it.
	Reads bool
	// Run does the work. A *failure.Error decides the exit code.
	Run func(context.Context, *Call) error
}

// Call is one run, with what it takes from the world.
type Call struct {
	Line     *command.Line
	In       io.Reader
	Terminal bool // In is one
	Out, Err io.Writer
	Platform *platform.Platform
	Version  string // of this program
	Width    int    // of the terminal Out is; 0 when Out is none
	// Spawn starts this program in the background; nil starts nothing.
	Spawn func(args ...string)
}

// On says whether a switch is given.
func (c *Call) On(key string) bool {
	on, _ := c.Line.Values[key].(bool)
	return on
}

// Text is the option's or the position's text, trimmed; "" when it is not given.
func (c *Call) Text(key string) string {
	if value, ok := c.Line.Values[key]; ok {
		return strings.TrimSpace(fmt.Sprint(value))
	}
	return ""
}

// Print writes the answer as JSON with -o json; else table does.
func (c *Call) Print(v *answer.Value, table func()) error {
	if !c.Line.JSON {
		table()
	} else if v != nil {
		fmt.Fprintln(c.Out, v.JSON())
	}
	return nil
}

// Table writes rows below their headings, or says on stderr that there are none.
func (c *Call) Table(headings []string, rows [][]string) {
	if len(rows) == 0 {
		fmt.Fprintln(c.Err, "Nothing to show.")
		return
	}
	answer.Table(c.Out, c.Width, headings, rows)
}

// Fields writes a line for each pair of name and value that has a value.
func (c *Call) Fields(pairs ...string) {
	longest := 0
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			longest = max(longest, len(pairs[i]))
		}
	}
	for i := 0; i < len(pairs); i += 2 {
		if value := safetext.Line(pairs[i+1]); value != "" {
			fmt.Fprintf(c.Out, "  %-*s  %s\n", longest, pairs[i], value)
		}
	}
}
