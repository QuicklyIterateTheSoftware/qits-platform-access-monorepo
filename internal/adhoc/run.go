package adhoc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/signin"
)

const (
	leastWidth, leastHeight       = 60, 15
	leastWebWidth, leastWebHeight = 20, 6
	frameTime                     = 8 * time.Millisecond
	escapeTime                    = 25 * time.Millisecond
	reloadEvery                   = time.Minute     // for the agent that is shown
	reloadSoon                    = 2 * time.Second // after an event: more may follow
	webOSCCode                    = "5113"
)

// agent is one run of an ad-hoc agent.
type agent struct {
	call   *handwritten.Call
	in     *os.File
	out    *os.File
	source source // of the agent that is shown
	keeper keeper // the lists of all agents of its workspace

	head   head
	screen *screen
	term   terminal
	input  chan []byte // for the harness
	keys   reader
	owner  bool // the mouse button was pressed on the harness

	block      string    // what the person did that keeps messages from the prompt, as the daemon says
	blockKnown bool      // it said something: an older one does not
	held       bool      // the person blocked the platform's messages, whatever is in the prompt
	heldKnown  bool      // the daemon can do that
	typedAt    time.Time // when the person's last key went to the harness

	width, height int
	web           bool // running inside a browser terminal (--web)
	detached      bool
	signalled     bool                 // one ended the terminal, not the harness
	restart       *handwritten.Restart // a newer qits, which goes on here
	goesOn        string               // the workspace whose update the qits before this one began
	goesOnUntil   time.Time
	wait          *pending // instead of the agent that the person has chosen
	crew          *crew    // the agents of the workspace, nil without one
	guard         guard
	boards        map[string]board // the branches, by source.key
	asking        bool
	images        chan pasted // see image.go
	pasting       bool        // an image is on its way
	waited        [][]byte    // typed since
	began         bool        // a paste has begun, and nothing of it came yet

	// The box below the harness, see compose.go.
	boxOpen     bool
	boxes       map[string]*draftBox // by agent
	boxNote     string               // why the message was not sent, until the next key
	gets        chan gotten
	sending     *sending
	steps       <-chan time.Time
	dialog      bool // the harness asks something, as the daemon says
	dialogKnown bool // it said something: an older one does not
	starting    bool // the harness is still starting, as the daemon says

	// The F7 image preview popup and background pitch watcher, see image_popup.go.
	imageView         imagePopup
	imageTempFiles    []string
	pitchCheck        chan pitchPollResult
	pitchPolledAt     time.Time
	pitchPollInFlight bool
	pitchBaselined    map[string]bool
	pitchSeen         map[string]map[string]int
	pitchLatest       map[string]map[string]int
	pitchUnread       map[string]bool
	pitchUnsupported  map[string]bool
}

// open is a new pseudo terminal: ours, and the harness's end of it.
func openPty(width, height int) (ours, theirs *os.File, err error) {
	ours, err = os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	number, err := unix.IoctlGetInt(int(ours.Fd()), unix.TIOCGPTN)
	if err == nil {
		err = unix.IoctlSetPointerInt(int(ours.Fd()), unix.TIOCSPTLCK, 0)
	}
	if err == nil {
		err = resizePty(ours, width, height)
	}
	if err == nil {
		theirs, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	}
	if err != nil {
		ours.Close()
	}
	return ours, theirs, err
}

func resizePty(pty *os.File, width, height int) error {
	return unix.IoctlSetWinsize(int(pty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(height), Col: uint16(width)})
}

// ownEnv is the person's environment without what an outer session of Claude
// left in it.
func ownEnv(env platform.Env) map[string]string {
	out := map[string]string{}
	for key, value := range env {
		if key != "CLAUDECODE" && key != "CLAUDE_CODE_ENTRYPOINT" && !strings.HasPrefix(key, "CLAUDE_CODE_SESSION") && key != "CLAUDE_CODE_CHILD_SESSION" {
			out[key] = value
		}
	}
	return out
}

// screenOf is the person's terminal and its size.
func screenOf(call *handwritten.Call) (in, out *os.File, width, height int, err error) {
	in, inOK := call.In.(*os.File)
	out, outOK := call.Out.(*os.File)
	if !inOK || !outOK || !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
		return nil, nil, 0, 0, failure.Usagef("An ad-hoc agent needs an interactive terminal.")
	}
	minW, minH := leastWidth, leastHeight
	if call.Line != nil && call.On("web") {
		minW, minH = leastWebWidth, leastWebHeight
	}
	width, height, err = term.GetSize(int(out.Fd()))
	if err != nil || width < minW || height < minH {
		return nil, nil, 0, 0, failure.Usagef("An ad-hoc agent needs a terminal of at least %dx%d.", minW, minH)
	}
	return in, out, width, height, nil
}

// show takes over the person's terminal until the harness ends, the person
// detaches, or a signal comes.
func (a *agent) show(ctx context.Context) error {
	defer a.cleanupImageTemps()
	before, err := term.MakeRaw(int(a.in.Fd()))
	if err != nil {
		return failure.Failedf("Cannot put this terminal in raw mode: %v", err)
	}
	fmt.Fprint(a.out, enter)
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	ctx, cancel := context.WithCancel(ctx)
	a.renew()
	a.loop(ctx)
	a.signalled = ctx.Err() != nil
	cancel()
	stop()
	a.clearImageGraphics()
	a.screen.left(a.out)
	a.screen.Close()
	if err := term.Restore(int(a.in.Fd()), before); err != nil {
		return failure.Failedf("Cannot give this terminal back: %v", err)
	}
	return nil
}

// renew begins an empty screen for the harness.
func (a *agent) renew() {
	a.block, a.blockKnown = "", false // of the terminal before
	a.held, a.heldKnown = false, false
	a.dialog, a.dialogKnown, a.starting = false, false, false
	a.layBlock()
	next, to := newScreen(a.width, max(1, a.height-a.head.height-a.footHeight())), a.term
	if a.screen != nil {
		a.screen.quiet(a.out)
		a.screen.Close()
		next.lines = a.screen.lines
	}
	a.screen = next
	go func() { // what the emulator answers itself
		buffer := make([]byte, 4096)
		for {
			n, err := next.Read(buffer)
			if n > 0 {
				to.write(append([]byte(nil), buffer[:n]...))
			}
			if err != nil {
				return
			}
		}
	}()
}

// loop is the only one that touches the agent.
func (a *agent) loop(ctx context.Context) {
	typed := make(chan []byte, 64)
	go func() {
		for {
			buffer := make([]byte, 4096)
			n, err := a.in.Read(buffer)
			if err != nil {
				return // the terminal is gone: SIGHUP comes too
			}
			select {
			case typed <- buffer[:n]:
			case <-ctx.Done():
				return
			}
		}
	}()
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	// All of this is for the agent that is shown.
	var (
		mine   context.Context
		leave  context.CancelFunc
		output <-chan piece
		moves  = make(chan moved, mostAgents)
		boards chan told
	)
	begin := func() {
		mine, leave = context.WithCancel(ctx)
		output, a.input = a.term.pieces(), make(chan []byte, 1024)
		boards, a.asking = make(chan told, 1), false
		go func(to terminal, input <-chan []byte) {
			for raw := range input {
				to.write(raw)
			}
		}(a.term, a.input)
	}
	begin()
	defer func() { leave(); a.keeper.leave(); close(a.input) }()
	// settle follows a choice: the agent before is not shown any more.
	settle := func() {
		var to terminal = idle{}
		if a.wait != nil {
			to = a.wait
		} else if a.crew == nil || a.crew.at.ID != "" {
			return
		}
		if a.term != to {
			a.closeImagePopup()
			leave()
			close(a.input)
			a.term = to
			a.renew()
			begin()
			a.draw()
		}
	}
	a.crew.look(ctx)
	a.crew.loadHarnesses(ctx)
	a.crew.loadQuotas(ctx, false)
	a.crew.askNewest(ctx)
	a.pitchPolledAt = time.Now()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	var frame, escape <-chan time.Time
	paint := func() {
		if frame == nil {
			frame = time.After(frameTime)
		}
	}
	paint()
	for {
		a.tend()
		select {
		case <-ctx.Done():
			return
		case piece, ok := <-output:
			if !ok {
				c := a.crew
				if ctx.Err() != nil || c == nil || c.ctx.Err() != nil { // the terminal hangs on that of the crew, which may end first
					return
				}
				output = nil
				if c.w != nil && c.parting != c.at.ID && errors.Is(c.term.failure, errGone) {
					// The container may have given way to one with a new daemon.
					a.head.note = "the workspace starts anew … "
					go func(w *workspace, at placed) {
						at, next, err := c.moved(ctx, w, at, nil)
						moves <- moved{at, w, next, err == nil}
					}(c.w, c.at)
					c.at.Command = "" // the platform has ended that run: a stop is for the next one
					paint()
					continue
				}
				if !c.outlives() {
					c.over = c.over || c.term.failure == nil // whatever comes for the terminal now
					return
				}
				a.ended(ctx) // the person can go to another one
				c.look(ctx)
				paint()
				continue
			}
			if piece.fresh {
				if a.crew != nil {
					a.crew.at.Command = piece.command
					a.crew.updatePinnedCommand(a.crew.at.ID, piece.command)
				}
				a.head.note = ""
				a.block, a.blockKnown, a.dialog, a.dialogKnown, a.starting = "", false, false, false, false // the daemon tells it anew
				a.held, a.heldKnown = false, false
				a.layBlock()
				a.renew()
			}
			if piece.note != nil {
				a.head.note = *piece.note
			}
			if piece.block != nil {
				a.block, a.blockKnown = *piece.block, true
				if a.dialogKnown = piece.dialog != nil; a.dialogKnown {
					a.dialog = *piece.dialog
				}
				a.starting = piece.starting != nil && *piece.starting
				a.heldKnown = piece.held != nil
				a.held = a.heldKnown && *piece.held
				a.layBlock()
				paint()
				continue
			}
			a.screen.replay = piece.replay
			_, _ = a.screen.Write(piece.raw)
			a.screen.flush(a.out)
			paint()
		case next := <-moves:
			if next.from != a.crew.w || next.at.ID != a.crew.at.ID {
				continue // the person has gone to another one since
			}
			if !next.ok {
				return // it ended
			}
			leave()
			close(a.input)
			a.turn(opened{at: next.at, site: next.w, source: a.source})
			begin()
			a.crew.look(ctx)
			paint()
		case found := <-a.crew.found():
			a.crew.looking = false
			if found.gen != a.crew.lookGen {
				a.crew.look(ctx)
				continue
			}
			a.crew.told = true
			a.draw() // a new agent may have its name by now
			a.gather(found.all, true)
			if a.goesOn != "" {
				a.goOn(ctx)
				settle()
			}
			paint()
		case newest := <-a.crew.newestFound():
			a.crew.newest = newest
			a.gather(a.crew.all, false)
			paint()
		case hint := <-a.crew.audioHint():
			a.head.news = safetext.Line(hint) + " "
			paint()
		case ev := <-a.crew.voiceEndedChan():
			a.onVoiceEnded(ev)
			paint()
		case harnesses := <-a.crew.harnessesLoaded():
			a.crew.harnesses = harnesses
			a.gather(a.crew.all, false)
			paint()
		case quotas := <-a.crew.quotasLoaded():
			a.crew.quotasAsking = false
			if quotas != nil {
				a.crew.quotas = quotas
				a.refreshSubmenu()
				paint()
			}
		case res := <-a.crew.transitionTargetsLoaded():
			a.onTransitionTargets(res)
			paint()
		case tr := <-a.crew.transitioned():
			switch {
			case tr.err != nil:
				a.head.news = safetext.Line(tr.err.Error()) + " "
			case tr.cancel:
				a.head.news = "transition cancelled for " + tr.agent.called() + " "
			default:
				a.head.news = tr.agent.called() + " transitions to " + tr.target + " (handover) "
			}
			a.crew.look(ctx)
			paint()
		case next := <-a.crew.opened():
			if next.restart != nil {
				if next.try == a.crew.try {
					a.restart = next.restart
					return
				}
				a.head.news = "the new qits is installed: F12 goes on with the update "
				paint()
				continue
			}
			if next.try != a.crew.try { // the person has chosen another one since
				continue
			}
			if next.err != nil {
				a.refused(next.err)
				a.draw()
			} else {
				leave()
				close(a.input)
				a.turn(next)
				begin()
			}
			a.crew.look(ctx)
			paint()
		case next := <-a.crew.parted():
			if a.parted(ctx, next) {
				return
			}
			settle()
			paint()
		case next := <-a.crew.waiting():
			if a.crew.parting == next.agent { // else its end was faster
				a.head.news = next.text
				paint()
			}
		case one := <-a.images:
			a.pasted(one)
			paint()
		case res := <-a.imageView.listed:
			a.onImagesListed(ctx, res)
			paint()
		case res := <-a.imageView.fetched:
			a.onImageFetched(res)
			paint()
		case res := <-a.imageView.pitchFetched:
			a.onPitchImageFetched(res)
			paint()
		case res := <-a.pitchCheck:
			a.onPitchesPolled(ctx, res)
			paint()
		case one := <-a.gets:
			a.got(one)
			paint()
		case <-a.steps:
			a.stepped()
			paint()
		case raw := <-typed:
			if a.crew != nil && !a.crew.opening && !a.pasting {
				a.head.news = ""
			}
			a.press(ctx, a.keys.feed(raw))
			if a.detached {
				return
			}
			settle()
			escape = nil
			if len(a.keys.held) > 0 {
				escape = time.After(escapeTime)
			}
			paint()
		case <-escape:
			escape = nil
			a.press(ctx, a.keys.flush())
			settle()
			paint()
		case <-resized:
			paint()
		case <-frame:
			frame = nil
			if a.screen.held() {
				paint()
				continue
			}
			a.paint()
		case got := <-a.keeper.answers:
			a.answered(got)
			paint()
		case next := <-boards:
			if next.key == "" {
				a.asking = false
				continue
			}
			if a.boards == nil {
				a.boards = map[string]board{}
			}
			if next.board.err != nil { // the numbers before are better than none
				next.board.at = a.boards[next.key].at
			}
			a.boards[next.key] = next.board
			a.layBranches()
			paint()
		case err := <-a.keeper.connected:
			if one := a.shown(); one != nil {
				a.head.offline = err != nil
				if err == nil { // the lists may be older than the connection
					one.soon = time.Now()
				}
				paint()
			}
		case e := <-a.keeper.events:
			for _, one := range a.keeper.agents {
				one.hears(e)
			}
		case <-tick.C:
			if a.wait != nil {
				a.draw()
				paint()
			} else {
				a.askBranches(mine, boards)
			}
			if a.crew != nil && time.Since(a.crew.looked) > lookEvery {
				a.crew.look(ctx)
			}
			a.maybePollPitches(ctx)
			if !a.web {
				var k kept
				if a.crew != nil && a.crew.w != nil {
					k = a.crew.w.about()
				}
				harness := ""
				if a.crew != nil {
					harness = a.crew.at.Harness
				}
				if note := harnessLoginNote(a.call.Platform.Env, harness, k.Login, k.AgyLogin); note != a.head.login {
					a.head.login = note
					paint()
				}
			}
			a.tellDrafts()
			if a.layBlock() {
				paint()
			}
		}
	}
}

// moved is the agent in the next lease of its workspace.
type moved struct {
	at      placed
	from, w *workspace
	ok      bool
}

// footHeight is what the box takes below the harness.
func (a *agent) footHeight() int {
	if a.screen == nil {
		return 0
	}
	return len(a.screen.foot)
}

func (a *agent) paint() {
	width, height, err := term.GetSize(int(a.out.Fd()))
	if err != nil || width < 2 || height < 4 {
		return
	}
	a.head.boxOpen = a.box() != nil
	a.head.imageOpen = a.imageView.open
	a.head.voiceAgent = a.crew.voiceLabel()
	a.head.pitchNew = a.hasUnreadPitch()
	lines := a.head.render(width, height)
	a.screen.foot, a.screen.caret = nil, nil
	if b := a.box(); b != nil {
		foot, x, y := b.render(width, height, a.boxNote)
		if len(lines)+len(foot) < height {
			a.screen.foot, a.screen.caret = foot, &[2]int{x, y}
		}
	}
	if h := max(1, height-len(lines)-len(a.screen.foot)); width != a.screen.Width() || h != a.screen.Height() {
		a.screen.Resize(width, h)
		a.draw() // the pending screen fits the size before
		a.term.resize(width, h)
	}
	resized := width != a.width || height != a.height
	if resized {
		a.width, a.height, a.screen.lines = width, height, nil
		if a.imageView.nativeDrawn && a.imageView.nativeProtocol == protoKitty {
			a.imageView.deleteKitty = true
			a.imageView.nativeDrawn = false
		}
		fmt.Fprint(a.out, "\x1b[2J")
	}
	if a.imageView.open {
		a.paintImagePopup(lines, width, height, resized)
		return
	}
	if a.imageView.deleteKitty || a.imageView.needsClear {
		var pre strings.Builder
		pre.WriteString("\x1b[?2026h")
		if a.imageView.deleteKitty {
			pre.WriteString(kittyDeleteSequence())
			a.imageView.deleteKitty = false
		}
		if a.imageView.needsClear {
			pre.WriteString("\x1b[2J")
			a.screen.lines = nil
			a.imageView.needsClear = false
		}
		pre.WriteString("\x1b[?2026l")
		fmt.Fprint(a.out, pre.String())
	}
	a.screen.paint(a.out, lines, a.head.open != noTile)
}

// listKeys are the keys of the lists about the agent that is shown. With Ctrl they
// did something of their own once.
var listKeys = map[string]int{"f1": workTile, "ctrl-f1": workTile, "f2": requestTile, "ctrl-f2": requestTile, "f5": waitTile, "ctrl-f5": waitTile, "f12": systemTile}

// press takes the tokens of the person: a few are for the heading.
func (a *agent) press(ctx context.Context, tokens []token) {
	for _, t := range tokens {
		if a.imageView.open {
			a.imageKey(ctx, t)
			continue
		}
		switch {
		case t.mouse != nil:
			a.mouse(ctx, *t.mouse)
		case a.head.pending && listKeys[t.key] != noTile: // nothing is known yet
		case listKeys[t.key] != noTile && (listKeys[t.key] < waitTile || a.head.number > 0):
			a.cancelPendingQuestion()
			a.head.toggle(listKeys[t.key])
			if a.head.open == systemTile { // what it says may be old
				a.crew.look(ctx)
				a.crew.askNewest(ctx)
			}
		case t.key == "f3" && a.crew != nil:
			a.cancelPendingQuestion()
			a.showCrew(ctx)
		case t.key == "f4" && a.crew != nil:
			a.cancelPendingQuestion()
			a.showPlaces(ctx)
		case t.key == "f6" && a.crew != nil:
			a.toggleBox()
		case (t.key == "f7" || t.key == "ctrl-f7") && a.crew != nil:
			a.triggerImages(ctx)
		case t.key == "f8" || t.key == "ctrl-f8":
			a.toggleVoice(ctx)
		case !a.web && (t.key == "ctrl-]" || (a.head.open == agentTile || a.head.open == placeTile) && isKey(t.raw, 'q')): // many keyboards have no key for ]
			a.detached = true
			return
		case a.web && t.key == "ctrl-]": // disabled in --web mode: closing the browser dialog/tab detaches
		case t.key == "ctrl-z": // no shell is there to wake it again
		case t.key == "escape" && a.head.sub2 != nil: // steps back from level-2 submenu to level-1
			if a.head.sub2Kind == sub2Delete {
				a.cancelPendingQuestion()
			}
			a.head.closeSub2()
		case t.key == "escape" && a.head.sub1 != nil: // closes the first-level submenu back to the list
			a.cancelPendingQuestion()
			a.head.closeSub()
		case t.key == "escape" && a.head.open != noTile: // it closes the list, and does not interrupt the harness
			a.cancelPendingQuestion()
			a.head.open = noTile
		case a.head.open != noTile && bytes.Equal(t.raw, pasteStart):
			a.cancelPendingQuestion()
			a.head.closeSub()
			a.head.open = noTile
			if a.box() != nil {
				a.compose(ctx, a.box(), t)
			} else if !a.head.pending {
				a.keyed(ctx, t.raw)
			}
		case a.head.open != noTile:
			a.choose(ctx, t)
		case a.box() != nil:
			a.compose(ctx, a.box(), t)
		case a.head.pending: // nobody is there to take it
		case isShiftFKeyRelease(t.raw): // suppress Kitty release events for translated Shift+F1..F12
		case unmodifiedFKeys[t.key] != nil:
			a.keyed(ctx, unmodifiedFKeys[t.key])
		case a.guards(t):
		default:
			a.keyed(ctx, t.raw)
		}
	}
}

func (a *agent) toggleBox() {
	a.cancelPendingQuestion()
	a.head.closeSub()
	a.head.open = noTile
	a.boxOpen, a.boxNote = !a.boxOpen, ""
	a.head.boxOpen = a.box() != nil
}

func (a *agent) send(raw []byte) { a.input <- raw }

// draft keeps whether the prompt holds text that the person has not sent: the
// daemon is not replaced under it. Enter sends it, Ctrl-C clears it. Any key
// tells the workspace's holder at once, Enter too: a prompt recalled with ↑
// and sent begins a turn that qits-workspaces may not know of yet.
func (a *agent) draft(raw []byte) {
	if a.crew == nil || a.crew.w == nil || len(raw) == 0 {
		return
	}
	a.crew.typed(a.crew.w)
	switch text := string(raw); {
	case text == "\r" || text == "\x03":
		delete(a.crew.drafts, a.crew.at.ID)
	case raw[0] >= ' ' && raw[0] != 0x7f, strings.HasPrefix(text, "\x1b[200~"): // a text, or one pasted
		a.crew.drafts[a.crew.at.ID] = a.crew.w
	}
}

// tellDrafts says to the holder of each workspace, again and again, that a
// prompt in it has the person's text: also when another agent is shown.
func (a *agent) tellDrafts() {
	if c := a.crew; c != nil && len(c.drafts)+len(a.boxes) > 0 && time.Since(c.touched) >= touchEvery {
		c.touched = time.Now()
		for _, b := range a.boxes {
			if b.w != nil && len(b.images()) > 0 { // they would go with the container
				c.typed(b.w)
			}
		}
		for _, w := range c.drafts {
			c.typed(w)
		}
	}
}

// choose takes a key for the list.
func (a *agent) choose(ctx context.Context, t token) {
	if a.head.sub2 != nil {
		switch t.key {
		case "up":
			a.head.move(-1)
		case "down":
			a.head.move(1)
		case "home":
			a.head.move(-1 << 20)
		case "end":
			a.head.move(1 << 20)
		case "left":
			if a.head.sub2Kind == sub2Delete {
				a.cancelPendingQuestion()
			}
			a.head.closeSub2()
		case "enter":
			switch a.head.sub2Kind {
			case sub2Transition:
				a.pickTransitionTarget(ctx, a.head.sub2.selected)
			case sub2Delete:
				a.pickDeleteAction(ctx, a.head.sub2.selected)
			}
		}
		return
	}
	if a.head.sub1 != nil {
		switch t.key {
		case "up":
			a.head.move(-1)
		case "down":
			a.head.move(1)
		case "home":
			a.head.move(-1 << 20)
		case "end":
			a.head.move(1 << 20)
		case "left":
			a.cancelPendingQuestion()
			a.head.closeSub()
		case "right":
			if a.head.subKind == subActions {
				if cur, ok := a.head.sub1.current(); ok && (cur.id == "transition" || cur.id == "delete") {
					a.pickAgentAction(ctx, a.head.sub1.selected)
				}
			}
		case "enter":
			switch a.head.subKind {
			case subHarness:
				a.pickHarness(ctx, a.head.sub1.selected)
			case subActions:
				a.pickAgentAction(ctx, a.head.sub1.selected)
			case subUpdate:
				a.pickUpdateAction(ctx, a.head.sub1.selected)
			}
		}
		return
	}
	if a.head.open == agentTile {
		if n := digit(t.raw); n > 0 {
			a.pick(ctx, n-1)
			return
		}
		if t.key == "right" {
			if a.head.selected < len(a.crew.agents) {
				a.openAgentMenu(a.head.selected)
				return
			}
			if a.head.selected < len(a.head.crew) && len(a.crew.harnesses) > 0 {
				a.openHarnessMenu(a.head.selected)
				return
			}
		}
		if t.key == "delete" {
			a.part(ctx, a.head.selected)
			return
		}
	}
	if a.head.open == systemTile && t.key == "right" && a.head.selected == 1 {
		a.act(1)
		return
	}
	if a.head.open == placeTile {
		if n := digit(t.raw); n > 0 {
			a.enter(ctx, n-1)
			return
		}
	}
	switch t.key {
	case "up":
		a.head.move(-1)
	case "down":
		a.head.move(1)
	case "page-up":
		a.head.move(-10)
	case "page-down":
		a.head.move(10)
	case "home":
		a.head.move(-1 << 20)
	case "end":
		a.head.move(1 << 20)
	case "enter":
		if a.head.open == agentTile {
			a.pick(ctx, a.head.selected)
			return
		}
		if a.head.open == placeTile {
			a.enter(ctx, a.head.selected)
			return
		}
		if a.head.open == systemTile {
			a.act(a.head.selected)
			return
		}
		a.browse(a.head.selected)
	case "":
		if list := a.head.entries(); string(t.raw) == " " && a.head.selected < len(list) && list[a.head.selected].named() {
			if b := a.box(); b != nil {
				b.insert(list[a.head.selected].id + " ")
			} else {
				id := []byte(list[a.head.selected].id + " ")
				a.send(id)
				a.wrote(id)
			}
			a.head.open = noTile // the person goes on typing there
		}
	}
}

func (a *agent) browse(entry int) {
	if list := a.head.entries(); entry < len(list) && a.head.opens(list[entry]) {
		if a.web {
			a.emitOSC("open", list[entry].page)
			return
		}
		go signin.Browse(a.call.Platform.Env, list[entry].page)
	}
}

// emitOSC writes a private OSC 5113 control message directly to the terminal
// for the browser wrapper (open;<url>, agent;<agentId>).
func (a *agent) emitOSC(verb, value string) {
	if !a.web || a.out == nil || value == "" || !harmless(value) {
		return
	}
	_, _ = fmt.Fprintf(a.out, "\x1b]%s;%s;%s\x1b\\", webOSCCode, verb, value)
}

func (a *agent) mouse(ctx context.Context, m mouse) {
	above, below := m.row <= a.head.height, false
	last := m.row // of the harness
	if a.footHeight() > 0 {
		last = a.head.height + a.screen.Height()
		below = m.row > last
	}
	switch {
	case m.press():
		a.owner = !above && !below
	case m.wheel() != 0 && above:
		a.head.scroll(m.wheel())
		a.head.move(m.wheel())
		return
	}
	switch {
	case m.press() && above:
		if spot, ok := a.head.at(m); ok && m.button&3 == 0 {
			if spot.menu && spot.tile == placeTile {
				a.cancelPendingQuestion()
				a.showPlaces(ctx)
			} else if spot.tile == placeTile {
				a.cancelPendingQuestion()
				a.enter(ctx, spot.entry)
			} else if spot.menu && spot.tile == agentTile {
				a.cancelPendingQuestion()
				a.showCrew(ctx)
			} else if spot.sub {
				if spot.subLevel == 2 {
					switch a.head.sub2Kind {
					case sub2Transition:
						a.pickTransitionTarget(ctx, spot.entry)
					case sub2Delete:
						a.pickDeleteAction(ctx, spot.entry)
					}
				} else {
					switch a.head.subKind {
					case subHarness:
						a.pickHarness(ctx, spot.entry)
					case subActions:
						a.pickAgentAction(ctx, spot.entry)
					case subUpdate:
						a.pickUpdateAction(ctx, spot.entry)
					}
				}
			} else if spot.tile == agentTile {
				a.cancelPendingQuestion()
				a.pick(ctx, spot.entry)
			} else if spot.menu && spot.tile == messageTile {
				if a.crew != nil {
					a.toggleBox()
				}
			} else if spot.menu && spot.tile == imageTile {
				if a.crew != nil {
					a.triggerImages(ctx)
				}
			} else if spot.menu && spot.tile == voiceTile {
				a.toggleVoice(ctx)
			} else if spot.menu {
				a.cancelPendingQuestion()
				a.head.toggle(spot.tile)
			} else if spot.tile == systemTile {
				a.act(spot.entry)
			} else {
				a.browse(spot.entry)
			}
		}
	case m.wheel() == 0 && !a.owner && (m.released || m.button&3 != 3): // it began in the heading
	case (above || below) && !a.owner:
	case a.screen.mouse(m):
		m.row = max(1, min(m.row, last)-a.head.height)
		a.send(m.bytes())
	}
}
