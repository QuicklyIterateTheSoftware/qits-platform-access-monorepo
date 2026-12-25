package cli

import (
	"context"
	"errors"
	"slices"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

func TestACommandThatGoesOnAsAnotherProgram(t *testing.T) {
	plain := errors.New("plain")
	for name, c := range map[string]struct{ says, exec, want error }{
		"another program": {&handwritten.Restart{Program: "/bin/new", Args: []string{"a", "b"}}, errors.New("no such file"),
			errors.New("qits is updated, but did not start again: no such file. Run: qits a b")},
		"any other failure": {plain, nil, plain},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			app := &App{Exec: func(program string, args []string) error {
				ran = append([]string{program}, args...)
				return c.exec
			}}
			err := app.runHandWritten(context.Background(), &handwritten.Command{Run: func(context.Context, *handwritten.Call) error { return c.says }}, nil)
			if err == nil || err.Error() != c.want.Error() {
				t.Error(err)
			}
			if c.exec != nil != slices.Equal(ran, []string{"/bin/new", "a", "b"}) {
				t.Error(ran)
			}
		})
	}
}
