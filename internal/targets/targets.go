// Package targets has the commands of `qits targets` that qits-system's spec
// cannot state yet.
package targets

import (
	"context"
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const app = "system"

// Commands are all of this package.
func Commands() []handwritten.Command {
	return append([]handwritten.Command{
		secret(createText, "declared"),
		secret(rotateTokenText, "rotated the registration token of"),
		signIn,
		{Command: loginCheckText, Run: runLoginCheck},
	}, docker()...)
}

func command(text index.Command, before operation.Before, show operation.Show) handwritten.Command {
	return operation.Command(app, text, before, show)
}

// secret is a command whose answer holds a one-time token. The install line
// that carries it goes to stdout alone, and no message quotes the answer.
func secret(text index.Command, did string) handwritten.Command {
	c := command(text, nil, nil)
	c.NoMCP = "it prints a one-time token"
	c.Run = func(ctx context.Context, call *handwritten.Call) error {
		v, err := operation.Ask(ctx, call, app)
		if err != nil {
			return err
		}
		named := safetext.Line(v.Text("target.name"))
		if named == "" {
			named = safetext.Line(call.Text("target") + call.Text("name"))
		}
		described := named
		line := safetext.Line(v.Text("installLine"))
		if id := v.Cell("target.id"); id != "-" {
			described = named + " (" + id + ")"
		}
		if strings.TrimSpace(line) == "" {
			return failure.Failedf("The service %s target %s, but its answer carries no install line.", did, described)
		}
		return call.Print(v, func() {
			fmt.Fprintln(call.Out, line)
			fmt.Fprintf(call.Err, "Install line for target %s: shown only this once. Run it on the target's own machine; it installs the runner,"+
				" which registers with it once. The machine has to reach the private network first: one outside joins as a node (`qits nodes invite --node %s --outside`), and its use of the shared network has to be on (`qits nodes shares use --node %s`). The line is good for 24 hours. After that, or when it is lost, `qits targets rotate-token --target %s` makes a new one.\n", described, named, named, named)
		})
	}
	return c
}
