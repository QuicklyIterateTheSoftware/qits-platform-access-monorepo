// Package operation makes a command of one call that its service's spec
// cannot state yet: the line names something the service knows by its id
// only, or a value needs a change on the way.
package operation

import (
	"context"
	"io"
	"net/http"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// Before changes the line's values before the request is made from them.
type Before func(context.Context, *handwritten.Call) error

// Show prints the answer for people. It is nil when there was none.
type Show func(*handwritten.Call, *answer.Value)

// Command is the command c: a call of the app, made from the method, the path
// and the arguments that c states, as a generated command's is.
func Command(app string, c index.Command, before Before, show Show) handwritten.Command {
	return handwritten.Command{Command: c, Reads: c.Method == http.MethodGet,
		Run: func(ctx context.Context, call *handwritten.Call) error {
			if before != nil {
				if err := before(ctx, call); err != nil {
					return err
				}
			}
			v, err := Ask(ctx, call, app)
			if err != nil {
				return err
			}
			if v.Null() {
				v = nil
			}
			return call.Print(v, func() { show(call, v) })
		}}
}

// Ask sends the request of the line to the app.
func Ask(ctx context.Context, call *handwritten.Call, app string) (*answer.Value, error) {
	r, err := call.Line.Request(call.In, call.Terminal)
	if err != nil {
		return nil, err
	}
	r.App = app
	return answer.Call(ctx, call.Platform, r, nil)
}

// Text reads a path of the app that answers a text.
func Text(ctx context.Context, call *handwritten.Call, app, path string) (string, http.Header, error) {
	response, err := call.Platform.Do(ctx, platform.Request{App: app, Method: http.MethodGet, Path: path,
		Header: http.Header{"Accept": {"text/plain"}}})
	if err != nil {
		return "", nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return "", nil, failure.Failedf("The answer of %s ended early: %v", response.Request.URL, err)
	}
	return string(raw), response.Header, nil
}

// Column is a heading and where a row has its value.
type Column struct{ Heading, Path string }

// Table shows the items, one a row.
func Table(call *handwritten.Call, items []*answer.Value, columns ...Column) {
	var headings []string
	var rows [][]string
	for _, c := range columns {
		headings = append(headings, c.Heading)
	}
	for _, item := range items {
		var row []string
		for _, c := range columns {
			row = append(row, Cell(item.At(c.Path)))
		}
		rows = append(rows, row)
	}
	call.Table(headings, rows)
}

// Cell is a value on one line: yes and no, a list's texts, else its text.
func Cell(v *answer.Value) string {
	if list := v.Items(""); len(list) > 0 {
		text := ""
		for i, item := range list {
			if i > 0 {
				text += ", "
			}
			text += Cell(item)
		}
		return text
	}
	switch text := v.String(); {
	case v.True("") && text == "true":
		return "yes"
	case v.False(""):
		return "no"
	case v.Object():
		return answer.Line(v.Line())
	default:
		return answer.Dash(answer.Line(text))
	}
}
