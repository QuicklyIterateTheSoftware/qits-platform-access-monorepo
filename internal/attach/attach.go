// Package attach connects the caller's terminal to one behind a service's
// WebSocket. The service sends the terminal's text, and takes
// {"type":"data"} and {"type":"resize"}.
package attach

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"golang.org/x/term"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	detachKey   = 0x1d // Ctrl-]
	clearScreen = "\x1b[H\x1b[2J\x1b[3J"
	mostMessage = 32 << 20
	sendTimeout = 10 * time.Second
	sizePoll    = 2 * time.Second // for a terminal that sends no signal
)

// waits are those before each new connection in a row. Tests shorten them.
var waits = []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second}

// Target is the terminal on the other side.
type Target struct {
	App, Path string
	Label     string // in "attached to ..."
	Noun      string // what runs in it: "the command"
}

// how a connection or the whole run ends.
var (
	errEnded    = errors.New("ended")
	errDetached = errors.New("detached")
	errOutput   = errors.New("stdout is closed")
)

type attachment struct {
	Target
	call    *handwritten.Call
	in      *os.File // nil without a terminal: then it only prints
	raw     *term.State
	keys    chan string
	leave   context.CancelCauseFunc
	resized chan os.Signal
}

// Run is attached until the other terminal ends (true), or the person
// detaches or stops it (false). Without a terminal as stdin it only prints.
func Run(ctx context.Context, call *handwritten.Call, target Target) (ended bool, err error) {
	if err := call.Platform.Ready(ctx, target.App); err != nil { // no reason to try again
		return false, err
	}
	pipe := make(chan os.Signal, 1)
	signal.Notify(pipe, syscall.SIGPIPE) // a closed stdout must not end the program with the terminal raw
	defer signal.Stop(pipe)
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer stop()
	ctx, leave := context.WithCancelCause(ctx)
	defer leave(nil)
	a := &attachment{Target: target, call: call, keys: make(chan string, 1024), leave: leave, resized: make(chan os.Signal, 1)}
	if file, ok := call.In.(*os.File); ok && call.Terminal {
		if a.raw, err = term.MakeRaw(int(file.Fd())); err != nil {
			return false, failure.Failedf("Cannot put this terminal in raw mode: %v", err)
		}
		a.in = file
		defer a.restore()
		signal.Notify(a.resized, syscall.SIGWINCH)
		defer signal.Stop(a.resized)
		go a.read()
		a.say("attached to " + target.Label + "; Ctrl-] detaches")
	}
	switch err = a.run(ctx); {
	case errors.Is(err, errEnded):
		a.restore()
		a.say(target.Noun + "'s terminal closed: " + target.Noun + " ended")
		return true, nil
	case errors.Is(err, errOutput):
		a.restore()
		a.say("stdout is closed; detached, " + target.Noun + " keeps running")
		return false, nil
	case ctx.Err() != nil:
		a.restore()
		how := "stopped"
		if errors.Is(context.Cause(ctx), errDetached) {
			how = "detached"
		}
		a.say(how + "; " + target.Noun + " keeps running")
		return false, nil
	}
	return false, err
}

func (a *attachment) restore() {
	if a.raw != nil {
		_ = term.Restore(int(a.in.Fd()), a.raw)
		a.raw = nil
	}
}

func (a *attachment) say(text string) {
	end := "\n"
	if a.raw != nil {
		end = "\r\n"
	}
	fmt.Fprint(a.call.Err, "qits: "+safetext.Line(text)+end)
}

// run connects, and again when the connection drops.
func (a *attachment) run(ctx context.Context) error {
	again := false
	for try := 0; ; try++ {
		socket, err := a.call.Platform.Socket(ctx, platform.Request{App: a.App, Path: a.Path})
		if err == nil {
			if again && a.in != nil {
				fmt.Fprint(a.call.Out, clearScreen) // all of it comes again
			} else if again {
				a.say("attached again; all that the terminal holds comes again")
			}
			again, try = true, 0
			err = a.attached(ctx, socket)
			_ = socket.CloseNow()
		} else if !platform.Transient(err) {
			return err
		}
		switch {
		case ctx.Err() != nil, errors.Is(err, errEnded), errors.Is(err, errOutput):
			return err
		case try == len(waits):
			return failure.Failedf("%v; gave up after %d attempts. %s may still run: attach again", err, len(waits), strings.ToUpper(a.Noun[:1])+a.Noun[1:])
		}
		a.say(fmt.Sprintf("%v; attaching again in %s", err, waits[try]))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waits[try]):
		}
	}
}

// attached copies both ways until the connection ends.
func (a *attachment) attached(ctx context.Context, socket *websocket.Conn) error {
	socket.SetReadLimit(mostMessage)
	for len(a.keys) > 0 { // typed while nothing was connected
		<-a.keys
	}
	// Cancelling a read or a write closes the socket at once, so they do not
	// get the context that a person ends.
	reading, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	send := func(message map[string]any) error {
		raw, _ := json.Marshal(message)
		limited, cancel := context.WithTimeout(reading, sendTimeout)
		defer cancel()
		if err := socket.Write(limited, websocket.MessageText, raw); err != nil {
			return fmt.Errorf("cannot write to the socket (%w)", err)
		}
		return nil
	}
	width, height := 0, 0
	resize := func() error {
		w, h, err := term.GetSize(int(a.in.Fd()))
		if err != nil || w <= 0 || h <= 0 {
			w, h = 100, 30
		}
		if w == width && h == height {
			return nil
		}
		width, height = w, h
		return send(map[string]any{"type": "resize", "cols": w, "rows": h, "viewer": "terminal"})
	}
	var poll <-chan time.Time
	if a.in != nil {
		if err := resize(); err != nil {
			return err
		}
		ticker := time.NewTicker(sizePoll)
		defer ticker.Stop()
		poll = ticker.C
	}
	over := make(chan error, 1)
	go func() { over <- a.copy(reading, socket) }()
	for {
		var err error
		select {
		case err = <-over:
			return err
		case <-ctx.Done():
			if errors.Is(context.Cause(ctx), errDetached) {
				for len(a.keys) > 0 { // typed before the key that detaches
					if send(map[string]any{"type": "data", "data": <-a.keys}) != nil {
						break
					}
				}
			}
			_ = socket.Close(websocket.StatusNormalClosure, "detached")
			return ctx.Err()
		case text := <-a.keys:
			err = send(map[string]any{"type": "data", "data": text})
		case <-poll:
			err = resize()
		case <-a.resized:
			err = resize()
		}
		if err != nil {
			return err
		}
	}
}

// copy prints what comes, until the connection ends.
func (a *attachment) copy(ctx context.Context, socket *websocket.Conn) error {
	for {
		kind, text, err := socket.Read(ctx)
		var closed websocket.CloseError
		switch {
		case errors.As(err, &closed) && closed.Code == websocket.StatusNormalClosure:
			return errEnded
		case errors.As(err, &closed):
			reason := ""
			if closed.Reason != "" {
				reason = ": " + closed.Reason
			}
			return fmt.Errorf("the socket closed (code %d%s)", closed.Code, reason)
		case err != nil:
			return fmt.Errorf("the socket dropped (%w)", err)
		case kind != websocket.MessageText:
			continue
		}
		if _, err := a.call.Out.Write(text); err != nil {
			return errOutput
		}
	}
}

// read passes on what the person types, up to the key that detaches.
func (a *attachment) read() {
	buffer := make([]byte, 4096)
	held := 0 // the bytes of a character that has not come whole
	for {
		n, err := a.in.Read(buffer[held:])
		if err != nil && (n == 0 || !errors.Is(err, io.EOF)) {
			return
		}
		typed, _, detach := bytes.Cut(buffer[:held+n], []byte{detachKey})
		whole := len(typed)
		if !detach {
			for i := 1; i < utf8.UTFMax && i <= len(typed); i++ {
				if start := len(typed) - i; utf8.RuneStart(typed[start]) {
					if !utf8.FullRune(typed[start:]) {
						whole = start
					}
					break
				}
			}
		}
		if whole > 0 {
			a.keys <- string(typed[:whole])
		}
		if detach {
			a.leave(errDetached)
			return
		}
		held = copy(buffer, typed[whole:])
	}
}
