// Package handwritten is what a command written in Go states. cmd/qits lists
// them all.
package handwritten

import (
	"context"
	"encoding/json"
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
	// A method and a path are those of its one operation: package operation.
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

// Restart is what Run returns to go on as another program, in this process and
// this terminal: a newer qits.
type Restart struct {
	Program string
	Args    []string
}

func (r *Restart) Error() string { return "goes on as " + r.Program }

// Call is one run, with what it takes from the world.
type Call struct {
	Line     *command.Line
	In       io.Reader
	Terminal bool // In is one
	Out, Err io.Writer
	Width    int // of the terminal Out is; 0 when Out is none
	Platform *platform.Platform
	Version  string // of this program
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

// Texts are the values of a list.
func (c *Call) Texts(key string) []string {
	list, _ := c.Line.Values[key].([]any)
	var out []string
	for _, one := range list {
		if text, ok := one.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// Int is the whole number of an option, else 0.
func (c *Call) Int(key string) int64 {
	number, _ := c.Line.Values[key].(json.Number)
	n, _ := number.Int64()
	return n
}

// Println writes a line to stdout.
func (c *Call) Println(words ...any) { fmt.Fprintln(c.Out, words...) }

// Printf writes to stdout.
func (c *Call) Printf(format string, args ...any) { fmt.Fprintf(c.Out, format, args...) }

// Warn writes a line to stderr.
func (c *Call) Warn(format string, args ...any) { fmt.Fprintf(c.Err, format+"\n", args...) }

// Print writes the answer as JSON with -o json; else table does.
func (c *Call) Print(v *answer.Value, table func()) error {
	if !c.Line.JSON {
		table()
	} else if v != nil {
		fmt.Fprintln(c.Out, v.JSON())
	}
	return nil
}

// WriteText writes a text somebody else wrote. A pipe or a file gets every
// byte; a terminal gets nothing that it obeys, and an ended last line.
func (c *Call) WriteText(text string) error {
	if c.Width > 0 {
		if text = safetext.Text(text); text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
	}
	_, err := io.WriteString(c.Out, text)
	return err
}

// Table writes rows below their headings, or says on stderr that there are none.
func (c *Call) Table(headings []string, rows [][]string) {
	if len(rows) == 0 {
		fmt.Fprintln(c.Err, "Nothing to show.")
		return
	}
	answer.Hidden(c.Err, answer.Table(c.Out, c.Width, headings, rows))
}
