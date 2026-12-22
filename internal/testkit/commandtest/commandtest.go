// Package commandtest runs commands written in Go without the program.
package commandtest

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// Outcome is what a command did.
type Outcome struct {
	Out, Err string
	Exit     int
}

// Text is a buffer that may be read while a command writes to it.
type Text struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (t *Text) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.Write(p)
}

func (t *Text) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.String()
}

// Width of the terminal that the next runs believe to write to; 0 is a pipe.
var Width int

// Run runs one line of words.
func Run(commands []handwritten.Command, env map[string]string, stdin string, args ...string) Outcome {
	var out, errs Text
	exit := RunTo(context.Background(), commands, env, stdin, &out, &errs, args...)
	return Outcome{out.String(), errs.String(), exit}
}

// RunTo runs one line of words until it ends or the context does.
func RunTo(ctx context.Context, commands []handwritten.Command, env map[string]string, stdin string, out, errs *Text, args ...string) int {
	var all []index.Command
	for _, c := range commands {
		all = append(all, c.Command)
	}
	line, err := command.NewTree(all, nil).Parse(args)
	if err == nil {
		for _, c := range commands {
			if c.Command.Command == line.Node.Command.Command {
				err = c.Run(ctx, &handwritten.Call{Line: line, In: strings.NewReader(stdin), Out: out, Err: errs, Width: Width,
					Platform: &platform.Platform{Env: env, Err: errs}})
			}
		}
	}
	var refused *failure.Error
	switch {
	case err == nil:
		return 0
	case errors.As(err, &refused):
		_, _ = errs.Write([]byte(refused.Message))
		return refused.Exit
	}
	_, _ = errs.Write([]byte(err.Error()))
	return failure.Usage
}
