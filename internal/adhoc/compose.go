package adhoc

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The box (F6) sends its message into the harness's prompt as if the person had
// typed it there, also in the middle of a turn (qits-5436). Claude Code hands on
// a pasted text as one that the person may not have written, so the text is
// typed, in pieces that are too short to pass for a paste. What the person did
// paste goes on as a paste, and so does the path of an image.

const (
	mostTyped  = 512 // characters: Claude Code takes 800 at once for a paste
	typedPause = 50 * time.Millisecond
	enterPause = 300 * time.Millisecond // as the daemon waits before its Enter
	settles    = 700 * time.Millisecond // until the daemon has told of the last key
)

// imagePause is the most that the harness gets to read an image.
var imagePause = 3 * time.Second

// sending is a message on its way into the prompt.
type sending struct {
	to     *draftBox
	glyphs []glyph // to put back when it cannot go
	term   terminal
	line   *websocket.Conn // the connection that it began on
	parts  []bite
	images int  // marks on the screen before the last paste of one
	begun  bool // something of it is in the prompt
	until  time.Time
}

// bite goes to the harness at once.
type bite struct {
	text  string
	paste bool
	image bool // the path of one, pasted too
	enter bool
}

// typing cuts the message into parts.
func typing(b *draftBox) (out []bite) {
	text, pasted := []rune{}, false
	flush := func() {
		if pasted && len(text) > 0 {
			out = append(out, bite{text: string(text), paste: true})
		} else {
			for one := range slices.Chunk(text, mostTyped) {
				out = append(out, bite{text: string(one)})
			}
		}
		text = nil
	}
	for _, g := range b.message() {
		if g.pasted != pasted {
			flush()
			pasted = g.pasted
		}
		switch {
		case g.image != nil:
			flush()
			out = append(out, bite{text: g.image.path, paste: true, image: true})
		case g.text == "\t" && !pasted: // the harness would take the key
			text = append(text, []rune("    ")...)
		default:
			text = append(text, []rune(g.text)...)
		}
	}
	// The space closes the list of files that an @ opens, which would take the
	// Enter, and keeps a \ from breaking the line.
	if pasted {
		flush()
		pasted = false
	}
	text = append(text, ' ')
	flush()
	return append(out, bite{enter: true})
}

// box is that of the agent that is shown, nil without one.
func (a *agent) box() *draftBox {
	if !a.boxOpen || a.crew == nil || a.crew.at.ID == "" {
		return nil
	}
	b := a.boxes[a.crew.at.ID]
	if b == nil {
		if a.boxes == nil {
			a.boxes = map[string]*draftBox{}
		}
		b = &draftBox{}
		a.boxes[a.crew.at.ID] = b
	}
	return b
}

// compose takes a key for the box.
func (a *agent) compose(ctx context.Context, b *draftBox, t token) {
	if !b.pasting && t.key == "" && automatic.Match(t.raw) { // the terminal's own word
		if !a.head.pending {
			a.keyed(ctx, t.raw)
		}
		return
	}
	if t.key == "released" {
		return
	}
	a.boxNote = ""
	switch b.key(t.raw, boxWidth(a.width)) {
	case sends:
		a.post(b)
	case picks:
		if !a.web {
			a.attach(ctx, b)
		}
	case scrolls:
		if !a.head.pending {
			a.send(t.raw)
		}
	}
}

// refuses says why no message can go into the prompt now, or "".
func (a *agent) refuses() string {
	c := a.crew
	switch to, ok := a.term.(*remote); {
	case c.over:
		return "not sent: the agent has ended"
	case a.wait != nil || !ok:
		return "not sent: the agent is not ready yet"
	case !to.connected() || !a.blockKnown:
		return "not sent: not connected to the agent"
	case !a.dialogKnown:
		return "not sent: the workspace is too old for messages from here, F12 updates it"
	case a.starting:
		return "not sent: the agent is still starting, wait a moment or type in the prompt above"
	case a.dialog:
		return "not sent: the agent asks something above, answer that first"
	case a.block == "MENU":
		return "not sent: a menu may be open above; if none is, unblock it under F12"
	case a.block != "":
		return "not sent: there is unsent text in the prompt above; if there is none, unblock it under F12"
	}
	return ""
}

// post sends the message, once the daemon has told what the person's last key
// in the prompt did.
func (a *agent) post(b *draftBox) {
	message := b.message()
	if len(message) == 0 {
		return
	}
	text := strings.TrimSpace(b.text())
	switch {
	case a.sending != nil:
		a.boxNote = "the message before is still on its way"
	case slices.ContainsFunc(b.images(), func(one *picked) bool { return one.path == "" }):
		a.boxNote = "the image is still on its way"
	case a.pasting:
		a.boxNote = "an image is on its way into the prompt above"
	case message[0].image == nil && (text[0] == '/' || text[0] == '!'):
		a.boxNote = "commands with / or ! go into the prompt above"
	case leaves(text):
		a.boxNote = "that would end the agent: write it into the prompt above"
	default:
		if a.boxNote = a.refuses(); a.boxNote != "" && time.Since(a.typedAt) >= settles {
			return
		}
		a.boxNote = ""
		a.sending = &sending{to: b, glyphs: b.glyphs, term: a.term, parts: typing(b)}
		a.guard = guard{}
		b.clear()
		a.step(max(0, settles-time.Since(a.typedAt)))
	}
}

func (a *agent) step(in time.Duration) { a.steps = time.After(in) }

// stepped takes the message one part further.
func (a *agent) stepped() {
	s := a.sending
	a.steps = nil
	if s == nil {
		return
	}
	if s.term != a.term { // the person went to another agent meanwhile
		a.back(s, "")
		return
	}
	next := s.parts[0]
	var line *websocket.Conn
	if to, ok := s.term.(*remote); ok {
		line = to.connection()
	}
	switch {
	case s.begun && (line == nil || line != s.line || !a.blockKnown || !a.dialogKnown): // nobody knows what is open there now
		a.back(s, "the connection was lost: a part of the message may be in the prompt above")
		return
	case s.begun && a.starting && next.enter:
		a.sending = nil
		a.boxNote = "the agent is still starting: your message is in its prompt, press Enter there"
		return
	case s.begun && a.starting:
		a.back(s, "the agent is still starting: a part of the message is in its prompt")
		return
	case s.begun && a.dialog && next.enter:
		a.sending = nil
		a.boxNote = "the agent asks something: your message is in its prompt, press Enter there afterwards"
		return
	case s.begun && a.dialog: // the text would answer it
		a.back(s, "the agent asks something: a part of the message is in its prompt")
		return
	case !s.begun:
		if why := a.refuses(); why != "" {
			a.back(s, why)
			return
		}
		s.begun, s.line = true, line
	}
	a.typedAt = time.Now() // so that the heading does not call the message unsent text
	if !s.until.IsZero() && time.Now().Before(s.until) && a.screen.count("[Image #") <= s.images {
		a.step(typedPause)
		return
	}
	s.until = time.Time{}
	s.parts = s.parts[1:]
	switch {
	case next.enter:
		a.put([]byte("\r"))
		a.sending = nil
		return
	case next.paste:
		if next.image {
			s.images, s.until = a.screen.count("[Image #"), time.Now().Add(imagePause)
		}
		for _, raw := range [][]byte{pasteStart, []byte(next.text), pasteEnd} {
			a.put(raw)
		}
	default:
		a.put([]byte(next.text))
	}
	if s.parts[0].enter {
		a.step(enterPause)
	} else {
		a.step(typedPause)
	}
}

// back puts the message into its box again, before what was written since.
func (a *agent) back(s *sending, why string) {
	a.sending, a.boxNote = nil, why
	at := len(s.glyphs)
	if len(s.to.glyphs) > 0 {
		s.glyphs = append(s.glyphs, glyph{text: "\n"})
		at = len(s.glyphs) + s.to.at
	}
	s.to.glyphs, s.to.at = append(s.glyphs, s.to.glyphs...), at
	if s.begun && why == "" {
		a.boxNote = "a part of the message is in the prompt of the other agent"
	}
}

// gotten is an image for a box.
type gotten struct {
	to  *draftBox
	one *picked
	err error
	at  string
}

// attach brings the clipboard's image to the agent. Its mark is there at once.
func (a *agent) attach(ctx context.Context, b *draftBox) {
	if a.web {
		return
	}
	to, ok := a.term.(*remote)
	if !ok || a.wait != nil {
		a.boxNote = "no image: the agent is not ready yet"
		return
	}
	if a.gets == nil {
		a.gets = make(chan gotten, 16)
	}
	b.w = a.crew.w
	go func(out chan<- gotten, one gotten, where site, agent string) {
		ctx, cancel := context.WithTimeout(ctx, imageLimit)
		defer cancel()
		image, err := clipboardImage(ctx, a.call.Platform.Env)
		if err == nil {
			one.at, err = where.image(ctx, agent, image)
		}
		if err == nil && !goodPath.MatchString(one.at) {
			err = errors.New("the workspace answered no usable path")
		}
		one.err = err
		select {
		case out <- one:
		case <-ctx.Done():
		}
	}(a.gets, gotten{to: b, one: b.picture()}, to.at, a.crew.at.ID)
}

// got takes the image, or takes its mark away.
func (a *agent) got(one gotten) {
	if one.err != nil {
		one.to.drop(one.one)
		a.boxNote = "no image: " + safetext.Line(one.err.Error())
		return
	}
	one.one.path = one.at
	pictured()
}

// count is how often the harness shows the text.
func (s *screen) count(text string) (n int) {
	for y := range s.Height() {
		var line strings.Builder
		for x := range s.Width() {
			if cell := s.CellAt(x, y); cell != nil {
				line.WriteString(cell.Content)
			}
		}
		n += strings.Count(line.String(), text)
	}
	return n
}

// pictured is called when an image is in its box. A test waits for it.
var pictured = func() {}
