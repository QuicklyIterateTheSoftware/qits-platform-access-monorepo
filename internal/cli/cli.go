// Package cli runs one command line.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/complete"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/update"
)

// refreshCommand is the hidden command of the background process. It is no
// word a service can claim.
const refreshCommand = "refresh-commands!"

// refreshTimeout is what a person waits for a refresh before an error.
const refreshTimeout = 4 * time.Second

// App is the program with what it takes from the world.
type App struct {
	In       io.Reader
	Terminal bool // In is one
	Out, Err io.Writer
	Width    int // of the terminal Out is; 0 when Out is none
	// Person: somebody reads Err on a screen, where a long help would push the
	// error away.
	Person   bool
	Platform *platform.Platform
	Store    *index.Store
	Version  string
	// HandWritten are the commands written in Go.
	HandWritten []handwritten.Command
	// Groups are the texts of the words above them. They go before a service's.
	Groups map[string]index.Group
	// Spawn starts this program in the background; nil starts nothing.
	Spawn func(args ...string)
	// Exec replaces this process by the program. It returns only a failure.
	Exec func(program string, args []string) error
	// Program is the file of this program, for the lists of TAB; "" has none.
	Program string
	// Refresh reads a service's spec again; nil is the Store's.
	Refresh func(ctx context.Context, service string) (index.Part, error)
}

// Run is the exit code of the command line.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 2 && args[0] == refreshCommand {
		if _, _, err := a.Store.Refresh(ctx, args[1]); err != nil {
			return a.fail(err)
		}
		return 0
	}
	if len(args) > 0 && args[0] == complete.Hidden {
		a.complete(ctx, args[1:])
		return 0
	}
	if said := update.Before(a.Platform.Env, args, update.Installed(), time.Now(), a.Spawn); said != "" {
		fmt.Fprintln(a.Err, safetext.Text(said))
	}
	tree, clashes := a.tree(a.Store.Parts())
	line, err := tree.Parse(args)
	// A command the index does not have.
	var usage *command.UsageError
	if errors.As(err, &usage) && usage.Unknown {
		limited, cancel := context.WithTimeout(ctx, refreshTimeout)
		tree, clashes = a.tree(a.Store.RefreshAll(limited))
		cancel()
		line, err = tree.Parse(args)
	} else if errors.As(err, &usage) && usage.Unmatched && usage.Node.Command != nil && !a.writtenInGo(usage.Node.Command) {
		// The command is known, so the service may have given it an option
		// since the part was read: read that one service again, once. If it
		// cannot be read, the line was wrong as it stood.
		limited, cancel := context.WithTimeout(ctx, refreshTimeout)
		part, failed := a.refresh(limited, usage.Node.Command.Service)
		cancel()
		if failed == nil {
			tree, clashes = a.tree(withPart(a.Store.Parts(), part))
			line, err = tree.Parse(args)
		}
	}
	if err != nil {
		return a.fail(err)
	}
	switch {
	case line.Help:
		// A command whose help is read may have changed: the refresh runs in
		// the background, and the help itself stays instant.
		if c := line.Node.Command; c != nil && !a.writtenInGo(c) && a.Spawn != nil && a.Store.Due(c.Service) {
			a.Spawn(refreshCommand, c.Service)
		}
		line.Node.Help(a.Out)
		return 0
	case line.Version:
		fmt.Fprintln(a.Out, a.Version)
		return 0
	}
	if a.handWritten(line) == nil {
		for _, clash := range clashes {
			if clash.Command == line.Node.Command.Command {
				fmt.Fprintln(a.Err, clash)
			}
		}
		if a.Spawn != nil && a.Store.Due(line.Node.Command.Service) {
			a.Spawn(refreshCommand, line.Node.Command.Service)
		}
	}
	if err := a.Do(ctx, line); err != nil {
		return a.fail(err)
	}
	return 0
}

// Catalog is every command that this program runs.
func (a *App) Catalog() (*catalog.Command, error) {
	tree, _ := a.tree(a.Store.Parts())
	return catalog.New(tree, a.HandWritten)
}

// complete answers the script of `qits completions`, or makes a list for it.
// Whatever goes wrong, it says nothing: a person is typing.
func (a *App) complete(ctx context.Context, args []string) {
	quiet := &platform.Platform{Env: a.Platform.Env, Err: io.Discard, Now: a.Platform.Now}
	lists := &complete.Lists{Platform: quiet, Dir: a.Platform.Env.CacheFolders("completions")[0], Program: a.Program}
	tree, _ := a.tree(a.Store.Parts())
	if len(args) > 2 && args[0] == "list" || len(args) > 3 && args[0] == "list-where" {
		column, where, commandArgs := args[1], "", args[2:]
		if args[0] == "list-where" {
			where, commandArgs = args[2], args[3:]
		}
		lists.Fill(ctx, commandArgs, column, where, func(ctx context.Context, table *bytes.Buffer) error {
			line, err := tree.Parse(commandArgs)
			if err != nil {
				return err
			}
			run := App{In: strings.NewReader(""), Out: table, Err: io.Discard, Platform: quiet, Store: a.Store, Version: a.Version, HandWritten: a.HandWritten}
			return run.Do(ctx, line)
		})
		return
	}
	root, err := catalog.New(tree, a.HandWritten)
	if err != nil {
		return
	}
	complete.Shell(a.Out, args, complete.Finder{Tree: tree, Root: root, List: lists.Get}.Find)
}

// Do runs the command of a line. Explain reads its error.
func (a *App) Do(ctx context.Context, line *command.Line) error {
	if c := a.handWritten(line); c != nil {
		return a.runHandWritten(ctx, c, line)
	}
	if err := a.call(ctx, line); err != nil {
		return a.outOfStep(ctx, line.Node.Command, err)
	}
	return nil
}

func (a *App) handWritten(line *command.Line) *handwritten.Command {
	for i, c := range a.HandWritten {
		if c.Command.Command == line.Node.Command.Command {
			return &a.HandWritten[i]
		}
	}
	return nil
}

// writtenInGo says whether a command is one written in Go: its service's spec
// has nothing to say about it.
func (a *App) writtenInGo(c *index.Command) bool {
	return slices.ContainsFunc(a.HandWritten, func(h handwritten.Command) bool { return h.Command.Command == c.Command })
}

// refresh reads a service's spec again.
func (a *App) refresh(ctx context.Context, service string) (index.Part, error) {
	if a.Refresh != nil {
		return a.Refresh(ctx, service)
	}
	part, _, err := a.Store.Refresh(ctx, service)
	return part, err
}

// withPart puts a part just read in place of its service's, since the cache
// that holds it may be none.
func withPart(parts []index.Part, part index.Part) []index.Part {
	if i := slices.IndexFunc(parts, func(p index.Part) bool { return p.Service == part.Service }); i >= 0 {
		parts[i] = part
		return parts
	}
	return append(parts, part)
}

func (a *App) tree(parts []index.Part) (*command.Node, []index.Clash) {
	commands, clashes := index.Commands(parts, a.Store.Shipped)
	for _, c := range a.HandWritten {
		commands = append(commands, c.Command) // the last of a name wins
	}
	return command.NewTree(commands, append([]index.Part{{Groups: a.Groups}}, parts...)), clashes
}

func (a *App) runHandWritten(ctx context.Context, c *handwritten.Command, line *command.Line) error {
	if c.Confirm != "" && !line.Yes {
		if err := a.confirm(&c.Command); err != nil {
			return err
		}
	}
	err := c.Run(ctx, &handwritten.Call{Line: line, In: a.In, Terminal: a.Terminal, Out: a.Out, Err: a.Err,
		Width: a.Width, Platform: a.Platform, Version: a.Version, Spawn: a.Spawn})
	var next *handwritten.Restart
	if !errors.As(err, &next) {
		return err
	}
	if a.Exec != nil {
		err = a.Exec(next.Program, next.Args)
	}
	return failure.Failedf("qits is updated, but did not start again: %v. Run: qits %s", err, strings.Join(next.Args, " "))
}

func (a *App) call(ctx context.Context, line *command.Line) error {
	c := line.Node.Command
	request, err := line.Request(a.In, a.Terminal)
	if errors.Is(err, command.ErrNoBody) {
		return a.schema(line)
	}
	if err != nil {
		return err
	}
	if c.Confirm != "" && !line.Yes {
		if err := a.confirm(c); err != nil {
			return err
		}
	}
	response, err := a.Platform.Do(ctx, request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return a.print(line, request, response)
}

// print writes the answer to stdout, and what is said about it to stderr.
func (a *App) print(line *command.Line, request platform.Request, response *http.Response) error {
	c := line.Node.Command
	if c.AnswerType != "" && !strings.HasSuffix(c.AnswerType, "json") {
		if err := a.copyText(response.Body); err != nil {
			return failure.Failedf("The answer of %s ended early: %v", response.Request.URL, err)
		}
		return nil
	}
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return failure.Failedf("The answer of %s ended early: %v", response.Request.URL, err)
	}
	if len(raw) == 0 { // a 204, or a 202 that only says "queued"
		a.done(line, response.StatusCode)
		return notHeld(line, nil)
	}
	parsed, err := answer.Parse(raw)
	if err != nil {
		return failure.Failedf("%s %s answered with a body that is not JSON.", request.Method, response.Request.URL)
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	_ = decoder.Decode(&value) // Parse has read it
	if line.JSON || len(c.Output.Columns) == 0 && c.Output.Text == "" {
		fmt.Fprintln(a.Out, parsed.JSON())
	} else {
		a.show(c.Output, c.OperationID, value)
	}
	for _, path := range slices.Sorted(maps.Keys(c.Output.Warn)) {
		if at(value, path) == true {
			fmt.Fprintln(a.Err, c.Output.Warn[path])
		}
	}
	return notHeld(line, value)
}

// done tells a person that a call without an answer worked. A script has the
// exit code.
func (a *App) done(line *command.Line, status int) {
	switch {
	case a.Width == 0 || line.JSON:
	case status == http.StatusAccepted:
		fmt.Fprintln(a.Err, "Accepted.")
	default:
		fmt.Fprintln(a.Err, "Done.")
	}
}

// schema says what the body holds, in place of a call.
func (a *App) schema(line *command.Line) error {
	c := line.Node.Command
	if !line.JSON {
		var schema struct{ Required []string }
		_ = json.Unmarshal(c.BodySchema, &schema)
		required := "nothing"
		if len(schema.Required) > 0 {
			required = strings.Join(schema.Required, ", ")
		}
		fmt.Fprintf(a.Err, "Nothing on stdin, so nothing was sent. Pipe in a JSON document of this schema to send it.\n"+
			"Required: %s.\nFrom the service's OpenAPI document: %s %s, %s.\n\n", required, c.Method, c.Path, c.BodyType)
	}
	parsed, err := answer.Parse(c.BodySchema)
	if err != nil {
		return failure.Failedf("cannot print the schema as JSON")
	}
	fmt.Fprintln(a.Out, parsed.JSON())
	return nil
}

// confirm asks on stderr, so stdout stays the answer's. The yes may come from a
// pipe, unless stdin is the command's own.
func (a *App) confirm(c *index.Command) error {
	if c.Stdin != "" {
		return failure.Usagef("%s Pass --yes to confirm. Nothing was sent.", c.Confirm)
	}
	fmt.Fprintf(a.Err, "%s Type yes to go on: ", c.Confirm)
	said, _ := bufio.NewReader(a.In).ReadString('\n')
	if !strings.EqualFold(strings.TrimSpace(said), "yes") {
		return failure.Failedf("Nothing was sent. Without a terminal, pass --yes.")
	}
	return nil
}

// outOfStep tells a missing item from a command the service no longer has:
// after a 404 or 405 it reads the service's spec again.
func (a *App) outOfStep(ctx context.Context, c *index.Command, err error) error {
	var refused *failure.Error
	if !errors.As(err, &refused) || refused.Status != http.StatusNotFound && refused.Status != http.StatusMethodNotAllowed {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	part, failed := a.refresh(ctx, c.Service)
	if failed != nil {
		return err
	}
	i := slices.IndexFunc(part.Commands, func(now index.Command) bool { return now.Command == c.Command })
	switch {
	case i < 0:
		return failure.Failedf("The service %s does not offer `qits %s`: its API has no %s %s for it.",
			c.Service, c.Command, c.Method, c.Path)
	case part.Commands[i].Method != c.Method || part.Commands[i].Path != c.Path:
		return failure.Failedf("The service %s changed `qits %s`. qits has read the new form: run the command again.",
			c.Service, c.Command)
	}
	return err
}

// fail prints the error, with the help when the line was wrong. A person gets
// the help only when they named no command.
func (a *App) fail(err error) int {
	message, exit := Explain(err)
	var usage *command.UsageError
	wrong := errors.As(err, &usage)
	last := wrong && a.Person && usage.Node.Command == nil && !usage.Unknown
	if last {
		usage.Node.Help(a.Err)
		message = "\n" + message
	}
	if message != "" {
		fmt.Fprintln(a.Err, message)
	}
	switch {
	case last || !wrong:
	case a.Person:
		usage.Node.Usage(a.Err)
	default:
		usage.Node.Help(a.Err)
	}
	return exit
}

// Explain is what to print for an error, and the exit code.
func Explain(err error) (message string, exit int) {
	exit = failure.Failed
	var usage *command.UsageError
	var refused *failure.Error
	switch {
	case errors.As(err, &usage):
		exit = failure.Usage
	case errors.As(err, &refused):
		exit = refused.Exit
	}
	return safetext.Text(err.Error()), exit
}
