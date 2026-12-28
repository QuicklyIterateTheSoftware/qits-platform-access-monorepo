package targets

import (
	"context"
	"fmt"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/stream"
)

// outage is the time in which the polls of one command are not answered.
type outage struct {
	call  *handwritten.Call
	since time.Time
	last  error // of the last poll; nil: it was answered
}

// polled takes what a poll came to. nil: the command goes on, with an answer
// when last is nil. Its own deadline ends it, so there is no other limit here.
func (o *outage) polled(ctx context.Context, err error) error {
	if err != nil && (ctx.Err() != nil || !platform.Transient(err)) {
		return err
	}
	now, name := operation.Now(o.call), o.call.Line.Node.Command.Command
	switch {
	case err != nil && o.last == nil:
		o.since = now
		stream.Note(o.call, name, fmt.Sprintf("asking again until --timeout (%s) is over: %v", o.call.Text("timeout"), err))
	case err == nil && o.last != nil:
		stream.Note(o.call, name, fmt.Sprintf("answered again after %s", now.Sub(o.since).Round(time.Second)))
	}
	o.last = err
	return nil
}
