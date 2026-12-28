package observe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/stream"
)

// longest is the most bytes of one record.
const longest = 8 << 20

// pongLimit is the time for the answer to a ping. A test in which the other
// side has to answer gives it more (qits-5548).
var pongLimit = func() time.Duration { return stream.Idle * 2 / 3 }

func live(ctx context.Context, call *handwritten.Call) error {
	groups, err := filters(call)
	if err != nil {
		return err
	}
	subscribe, err := json.Marshal(map[string]any{"subscribe": groups})
	if err != nil {
		return failure.Failedf("cannot write the filters")
	}
	// Without a credential it fails at once, not in the loop.
	if err := call.Platform.Ready(ctx, app); err != nil {
		return err
	}
	r := reader{call: call}
	return stream.Run(ctx, call, "observe", "records", func(ctx context.Context, s *stream.Stream) error {
		socket, err := call.Platform.Socket(ctx, platform.Request{App: app, Path: "/observability/stream"})
		if err != nil {
			return err
		}
		defer socket.CloseNow()
		socket.SetReadLimit(longest)
		if err := socket.Write(ctx, websocket.MessageText, subscribe); err != nil {
			return failure.Failedf("cannot send the filters (%v)", err)
		}
		s.Connected("the observability service")
		return r.read(ctx, s, socket)
	})
}

type reader struct {
	call    *handwritten.Call
	dropped int64
}

// read prints records until the connection ends.
func (r *reader) read(ctx context.Context, s *stream.Stream, socket *websocket.Conn) error {
	var pings sync.WaitGroup
	defer pings.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	silent := make(chan struct{})
	pings.Go(func() {
		// An answered ping proves a quiet connection alive, and keeps what
		// is on the way from closing it.
		for ctx.Err() == nil {
			select {
			case <-time.After(stream.Idle / 3):
			case <-ctx.Done():
				return
			}
			limited, done := context.WithTimeout(ctx, pongLimit())
			err := socket.Ping(limited)
			if err != nil && limited.Err() != nil && ctx.Err() == nil {
				close(silent)
				cancel()
			}
			done()
		}
	})
	first := true
	for {
		kind, raw, err := socket.Read(ctx)
		if err != nil {
			select {
			case <-silent:
				return stream.Silent("socket")
			default:
			}
			var closed websocket.CloseError
			if errors.As(err, &closed) {
				return failure.Failedf("the server closed the socket (code %d%s)", closed.Code, before(": ", safetext.Line(closed.Reason)))
			}
			return failure.Failedf("the socket dropped (%v)", err)
		}
		s.Alive()
		if kind != websocket.MessageText {
			continue
		}
		frame, err := answer.Parse(raw)
		switch {
		case err != nil || !frame.Object():
			s.Say("the server sent a frame that is not a JSON object; it is skipped")
		case frame.Text("dropped") != "":
			r.dropped += frame.Int("dropped")
			s.Say(fmt.Sprintf("the server dropped %d records, because this side did not read them fast enough (%d in all)", frame.Int("dropped"), r.dropped))
		case frame.At("error") != nil && first:
			// The filters are all this side sends, so an error before the
			// first record answers them.
			return failure.Usagef("The observability service refused the filters: %s", strings.TrimSpace(safetext.Line(frame.Text("error"))))
		case frame.At("error") != nil:
			s.Say("the server says: " + safetext.Line(frame.Text("error")))
		case frame.At("record") != nil: // else a notice this version does not know
			first = false
			line := frame.Line()
			if !r.call.Line.JSON {
				line = recordLine(frame)
			}
			if err := s.Print(line); err != nil {
				return err
			}
		}
	}
}

func before(sign, text string) string {
	if text == "" {
		return ""
	}
	return sign + text
}
