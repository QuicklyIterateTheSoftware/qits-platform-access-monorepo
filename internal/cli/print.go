package cli

import (
	"io"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// Pretty is one JSON value in the layout of -o json, for commands written in Go.
func Pretty(raw []byte) (string, error) {
	v, err := answer.Parse(raw)
	if err != nil {
		return "", err
	}
	return v.JSON(), nil
}

// Show writes a value for people as the output says, for commands written in
// Go. width is the terminal's, 0 for none.
func Show(out, errs io.Writer, width int, o index.Output, value any) {
	(&App{Out: out, Err: errs, Width: width}).show(o, value)
}
