package adhoc

import (
	"cmp"
	"context"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/update"
)

const (
	mostAgents = 10 // as many as there are digits
	lookEvery  = 10 * time.Second
)

// crew is all agents that the person can open, one of which the terminal
// shows. The others run on: their harnesses are in their containers, and
// qits-workspaces tells them the news. Only the loop of the agent touches it.
type crew struct {
	ctx   context.Context // of the terminals
	l     *local
	w     *workspace // the one that is shown, nil when it is not on this machine
	at    placed     // the one that is shown
	term  *remote
	leave context.CancelFunc // ends term

	all     []placed             // of every workspace, the oldest first
	agents  []placed             // of the workspace that is shown
	places  []place              // the workspaces, those of this machine first
	entered string               // the workspace whose agent was shown last
	last    map[string]string    // the agent that was shown last, by workspace
	known   map[string]time.Time // since when a hidden one waits, as of when it was hidden
	hosts   *hosts               // for the look
	records map[string]*record   // of the platform's agents
	looks   chan lookResult
	looking bool
	lookGen int
	looked  time.Time
	told    bool // a look has ended

	opens   chan opened
	try     int // the newest choice
	opening bool
	over    bool // the harness that was shown has ended

	updates  sync.WaitGroup        // of workspaces, which go on for a moment when qits closes
	drafts   map[string]*workspace // of the agents whose prompt has the person's unsent text
	touched  time.Time             // when the workspaces were last told of them
	marked   map[string]time.Time  // when the marker of each workspace was last touched, by its path
	parting  string                // the agent that is to go
	deletes  bool                  // and not only stops
	asks     *question             // before it does
	partings chan parted
	waits    chan waited          // of the removal that is under way
	left     []leftover           // of the removals that are over
	farewell string               // is said over the next agent
	gone     map[string]bool      // deleted here: a look that is under way still has them
	removed  string               // the agent that was shown and has resolved its work: the platform has removed it
	wroteAt  map[string]time.Time // when the person last wrote to each agent, outside a dialog

	keptOnce map[string]time.Time // the removal of each agent, by when it was asked for, that typing has tried to call off

	harnesses      []harnessOption      // alphabetically-sorted harnesses from the backend
	harnessesCh    chan []harnessOption // receives loaded harnesses
	harnessesAsked bool
	lastHarness    string // last harness created in this qits session

	quotas       map[string]harnessQuota      // active 5H/W usage percentages by harness ID
	quotasCh     chan map[string]harnessQuota // receives loaded quotas
	quotasAsking bool
	quotasAt     time.Time

	transitions chan transitioned // results of ad-hoc transition / cancel calls

	targetSeq     int
	targetAgentID string
	targetLoaded  bool
	targetErr     string
	targetList    []transitionTarget
	targetsCh     chan transitionTargetsResult

	// What has to be over before qits closes, see closing.go.
	holds   sync.WaitGroup // background processes that are replaced
	calls   sync.WaitGroup // stops and deletions
	cut     context.Context
	hurry   func() // ends cut: the person does not wait
	mu      sync.Mutex
	errands []*errand

	newest   string // the released qits that is newer than this one, or ""
	newests  chan string
	newestAt time.Time // when that was asked

	audio           *micServer         // lazily managed local agy mic-serve for this qits session
	audioNews       chan string        // actionable audio hints for a.head.news
	voiceEnded      chan voiceEndEvent // notifies loop when a pinned audio bridge exits remotely
	turnSite        site               // site of the currently viewed turn (guarded by mu)
	turnAgentID     string             // agent ID of the currently viewed turn (guarded by mu)
	turnTerm        *remote            // active terminal of the currently viewed turn (guarded by mu)
	turnGen         uint64             // generation of the active turn (guarded by mu)
	passiveBridge   *audioBridge       // current non-pinned turn audio bridge (guarded by mu)
	pinned          *pinnedVoice       // active pinned F8 Voice Live session, nil when idle (guarded by mu)
	audioSuperseded bool               // whether the current turn's audio bridge stopped due to 1000 "superseded" (guarded by mu)
}

// audioBridge owns a single runAudioBridgeDetailed invocation whose context is
// always a child of crew.ctx (never crew.leave()).
type audioBridge struct {
	ctx     context.Context
	cancel  context.CancelFunc
	site    site
	agentID string
	turnGen uint64
	ready   chan struct{} // closed once on first successful dialAudio
	done    chan struct{} // closed when runAudioBridgeDetailed exits
}

// pinnedVoice is an active F8 Voice Live session pinned to one AGY agent across
// F3 agent and F4 workspace switches.
type pinnedVoice struct {
	site    site
	agentID string
	command string
	label   string
	harness string
	bridge  *audioBridge
}

type voiceEndEvent struct {
	bridge  *audioBridge
	agentID string
	label   string
	reason  audioBridgeEnd
}

// lookResult is the answer to a look, tagged with the crew's look generation
// when the look began so stale snapshots are discarded after a turn.
type lookResult struct {
	all []placed
	gen int
}

// place is a workspace with agents that run.
type place struct {
	id, host string
	agents   []placed
}

// opened is the answer to a choice.
type opened struct {
	try    int
	at     placed
	site   site
	source source
	list   bool   // the person sees the agents of the workspace too
	news   string // what the heading says of it
	err    error

	restart *handwritten.Restart // instead of an agent
}

// transitioned is the outcome of a transition or cancellation requested from F3.
type transitioned struct {
	agent  placed
	target string
	cancel bool
	err    error
}

// transitionTargetsResult is the async answer to GET /workspaces/api/agents/{id}/transition/targets,
// tagged with (agentID, seq) so stale responses after closing or switching agents are discarded.
type transitionTargetsResult struct {
	agentID string
	seq     int
	targets []transitionTarget
	err     error
}

func newCrew(ctx context.Context, l *local) *crew {
	cut, hurry := context.WithCancel(context.WithoutCancel(ctx))
	var mic *micServer
	if l == nil || !l.web {
		var env platform.Env
		if l != nil && l.call != nil && l.call.Platform != nil {
			env = l.call.Platform.Env
		}
		mic = newMicServer(env)
		go func() {
			<-ctx.Done()
			mic.close()
		}()
	}
	return &crew{cut: cut, hurry: hurry, known: map[string]time.Time{}, last: map[string]string{}, drafts: map[string]*workspace{}, marked: map[string]time.Time{}, hosts: &hosts{}, records: map[string]*record{}, partings: make(chan parted, 4), waits: make(chan waited, 1), gone: map[string]bool{}, ctx: ctx, l: l, looks: make(chan lookResult, 1), opens: make(chan opened, mostAgents), harnessesCh: make(chan []harnessOption, 1), quotasCh: make(chan map[string]harnessQuota, 1), transitions: make(chan transitioned, 4), targetsCh: make(chan transitionTargetsResult, 4), newests: make(chan string, 1), audio: mic, audioNews: make(chan string, 4), voiceEnded: make(chan voiceEndEvent, 4)}
}

func (c *crew) audioHint() <-chan string {
	if c == nil {
		return nil
	}
	return c.audioNews
}

func (c *crew) reportAudioHint(hint string) {
	if c == nil || hint == "" {
		return
	}
	select {
	case c.audioNews <- hint:
	default:
	}
}

func (c *crew) closeAudio() {
	if c == nil || c.audio == nil {
		return
	}
	c.audio.close()
}

func (c *crew) voiceEndedChan() <-chan voiceEndEvent {
	if c == nil {
		return nil
	}
	return c.voiceEnded
}

func (c *crew) voiceLabel() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pinned == nil {
		return ""
	}
	return c.pinned.label
}

func (c *crew) isPinned() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pinned != nil
}

// discussionTarget returns the agent that F7 (submitted images and future pitches)
// should target: the pinned F8 voice-discussion agent when active, otherwise the
// currently viewed agent.
func (c *crew) discussionTarget() (at site, agentID, label string, pinned bool) {
	if c == nil {
		return nil, "", "", false
	}
	c.mu.Lock()
	if c.pinned != nil {
		at, agentID, label = c.pinned.site, c.pinned.agentID, c.pinned.label
		c.mu.Unlock()
		return at, agentID, label, true
	}
	at = c.turnSite
	agentID = c.turnAgentID
	c.mu.Unlock()
	if agentID == "" {
		agentID = c.at.ID
	}
	if at == nil {
		if c.term != nil && c.term.at != nil {
			at = c.term.at
		} else if c.w != nil {
			at = c.w
		}
	}
	return at, agentID, c.at.called(), false
}

// newAudioBridgeLocked starts a new audioBridge under c.ctx. Caller holds c.mu.
func (c *crew) newAudioBridgeLocked(at site, agent string, turnGen uint64) *audioBridge {
	parent := c.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	b := &audioBridge{
		ctx:     ctx,
		cancel:  cancel,
		site:    at,
		agentID: agent,
		turnGen: turnGen,
		ready:   make(chan struct{}),
		done:    make(chan struct{}),
	}
	go func() {
		defer close(b.done)
		defer cancel()
		var readyOnce sync.Once
		onReady := func() {
			readyOnce.Do(func() { close(b.ready) })
		}
		onHint := func(hint string) {
			c.mu.Lock()
			active := c.passiveBridge == b || (c.pinned != nil && c.pinned.bridge == b)
			c.mu.Unlock()
			if active {
				c.reportAudioHint(hint)
			}
		}
		end := runAudioBridgeDetailed(ctx, at, agent, c.audio, onReady, onHint)
		c.onAudioBridgeExit(b, end)
	}()
	return b
}

func (c *crew) onAudioBridgeExit(b *audioBridge, end audioBridgeEnd) {
	c.mu.Lock()
	if c.pinned != nil && c.pinned.bridge == b {
		p := c.pinned
		c.pinned = nil
		localCancel := b.ctx.Err() != nil
		c.mu.Unlock()
		if !localCancel && c.voiceEnded != nil {
			ev := voiceEndEvent{bridge: b, agentID: p.agentID, label: p.label, reason: end}
			select {
			case c.voiceEnded <- ev:
			default:
			}
		}
		return
	}
	if c.passiveBridge == b {
		c.passiveBridge = nil
		if end == audioEndedSuperseded {
			c.audioSuperseded = true
			c.mu.Unlock()
			c.reportAudioHint(audioSupersededHint)
			return
		}
		if end == audioEndedDisconnected {
			c.mu.Unlock()
			c.reportAudioHint(audioDisconnectedHint)
			return
		}
	}
	c.mu.Unlock()
}

func (c *crew) enterTurn(at site, agentID, command, label string, term *remote, withAudio bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.turnSite = at
	c.turnAgentID = agentID
	c.turnTerm = term
	c.turnGen++
	gen := c.turnGen
	c.audioSuperseded = false
	if c.pinned != nil {
		if c.pinned.agentID == agentID {
			if at != nil {
				c.pinned.site = at
			}
			if command != "" {
				c.pinned.command = command
			}
			if label != "" {
				c.pinned.label = label
			}
		}
		c.mu.Unlock()
		return
	}
	old := c.passiveBridge
	c.passiveBridge = nil
	if withAudio && at != nil && agentID != "" && c.audio != nil {
		c.passiveBridge = c.newAudioBridgeLocked(at, agentID, gen)
	}
	c.mu.Unlock()
	if old != nil {
		old.cancel()
	}
}

func (c *crew) detachTurnAudio() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.turnSite = nil
	c.turnAgentID = ""
	c.turnTerm = nil
	c.turnGen++
	c.audioSuperseded = false
	var old *audioBridge
	if c.pinned == nil {
		old = c.passiveBridge
		c.passiveBridge = nil
	}
	c.mu.Unlock()
	if old != nil {
		old.cancel()
	}
}

func (c *crew) startPassiveAudio(gen uint64, at site, agent string) {
	if c == nil || at == nil || agent == "" || c.audio == nil {
		return
	}
	c.mu.Lock()
	if c.pinned != nil || c.turnGen != gen || c.turnAgentID != agent {
		c.mu.Unlock()
		return
	}
	old := c.passiveBridge
	c.passiveBridge = c.newAudioBridgeLocked(at, agent, gen)
	c.audioSuperseded = false
	c.mu.Unlock()
	if old != nil {
		old.cancel()
	}
}

func (c *crew) restorePassiveAudio() {
	if c == nil || c.audio == nil {
		return
	}
	c.mu.Lock()
	if c.pinned != nil || c.passiveBridge != nil || c.turnSite == nil || c.turnAgentID == "" {
		c.mu.Unlock()
		return
	}
	gen, at, agentID := c.turnGen, c.turnSite, c.turnAgentID
	c.mu.Unlock()
	c.startPassiveAudio(gen, at, agentID)
}

func (c *crew) clearPinnedIfAgent(agentID string) bool {
	if c == nil || agentID == "" {
		return false
	}
	c.mu.Lock()
	if c.pinned == nil || c.pinned.agentID != agentID {
		c.mu.Unlock()
		return false
	}
	p := c.pinned
	c.pinned = nil
	c.mu.Unlock()
	if p.bridge != nil {
		p.bridge.cancel()
	}
	return true
}

func (c *crew) refreshPinnedFrom(all []placed) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pinned == nil {
		return
	}
	for _, one := range all {
		if one.ID == c.pinned.agentID {
			if label := one.called(); label != "" {
				c.pinned.label = label
			}
			c.pinned.command = cmp.Or(one.Command, c.pinned.command)
			return
		}
	}
}

func (c *crew) updatePinnedCommand(agentID, command string) {
	if c == nil || agentID == "" || command == "" {
		return
	}
	c.mu.Lock()
	if c.pinned != nil && c.pinned.agentID == agentID {
		c.pinned.command = command
	}
	c.mu.Unlock()
}

func (c *crew) reclaimAudioIfSuperseded(agent string) bool {
	if c == nil || agent == "" || c.audio == nil {
		return false
	}
	c.mu.Lock()
	if c.pinned != nil || !c.audioSuperseded || c.turnSite == nil || c.turnAgentID != agent {
		c.mu.Unlock()
		return false
	}
	gen := c.turnGen
	at := c.turnSite
	c.audioSuperseded = false
	c.mu.Unlock()
	c.startPassiveAudio(gen, at, agent)
	return true
}

// toggleVoice handles F8 / ctrl-F8 or clicking the F8 voice tile.
func (a *agent) toggleVoice(ctx context.Context) {
	if a.web {
		a.head.news = "voice is handled by the browser in web mode "
		return
	}
	a.cancelPendingQuestion()
	a.head.closeSub()
	a.head.open = noTile
	c := a.crew
	if c == nil {
		return
	}
	if c.isPinned() {
		a.stopVoice(ctx)
		return
	}
	if a.head.pending || c.over || c.at.ID == "" {
		return
	}
	if !strings.EqualFold(c.at.Harness, "AGY") {
		a.head.news = "pinned voice is only supported for Antigravity (AGY) agents "
		return
	}
	a.startVoice(ctx)
}

func (a *agent) startVoice(_ context.Context) {
	c := a.crew
	if c == nil || c.audio == nil {
		return
	}
	fallbackSite := a.imageSite()
	agentID := c.at.ID
	command := c.at.Command
	label := cmp.Or(c.at.called(), agentID)
	harness := c.at.Harness

	c.mu.Lock()
	viewSite := c.turnSite
	if viewSite == nil {
		viewSite = fallbackSite
	}
	if viewSite == nil {
		c.mu.Unlock()
		return
	}
	viewGen := c.turnGen
	var b, stale *audioBridge
	if c.passiveBridge != nil && c.passiveBridge.agentID == agentID && c.passiveBridge.turnGen == viewGen && !c.audioSuperseded && c.passiveBridge.ctx.Err() == nil {
		b = c.passiveBridge
		c.passiveBridge = nil
	} else {
		stale = c.passiveBridge
		c.passiveBridge = nil
		c.audioSuperseded = false
		b = c.newAudioBridgeLocked(viewSite, agentID, viewGen)
	}
	p := &pinnedVoice{
		site:    viewSite,
		agentID: agentID,
		command: command,
		label:   label,
		harness: harness,
		bridge:  b,
	}
	c.pinned = p
	c.mu.Unlock()

	if stale != nil {
		stale.cancel()
	}
	a.head.voiceAgent = label

	if a.imageView.open && a.imageView.agentID == agentID {
		a.imageView.pinned = true
		a.imageView.label = label
	}

	// Send /voice live\r once the audio bridge has dialed cleanly.
	select {
	case <-b.ready:
		if !c.over && c.term != nil && c.term.connected() {
			c.term.write([]byte("/voice live\r"))
		} else {
			parent := c.ctx
			if parent == nil {
				parent = context.Background()
			}
			go func(at site, agentID, command string) {
				ctrlCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), voiceControlTimeout)
				defer cancel()
				_ = sendVoiceControl(ctrlCtx, at, agentID, command, "/voice live\r")
			}(p.site, p.agentID, p.command)
		}
		return
	default:
	}

	go func(b *audioBridge) {
		select {
		case <-b.ready:
		case <-b.done:
			return
		case <-b.ctx.Done():
			return
		}
		c.mu.Lock()
		stillPinned := c.pinned != nil && c.pinned.bridge == b && b.ctx.Err() == nil
		var targetSite site
		var targetAgent, targetCmd string
		var directTerm *remote
		if stillPinned {
			targetSite = c.pinned.site
			targetAgent = c.pinned.agentID
			targetCmd = c.pinned.command
			if c.turnAgentID == targetAgent && c.turnTerm != nil && c.turnTerm.connected() {
				directTerm = c.turnTerm
			}
		}
		c.mu.Unlock()
		if !stillPinned {
			return
		}
		if directTerm != nil {
			directTerm.write([]byte("/voice live\r"))
			return
		}
		parent := c.ctx
		if parent == nil {
			parent = context.Background()
		}
		ctrlCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), voiceControlTimeout)
		defer cancel()
		_ = sendVoiceControl(ctrlCtx, targetSite, targetAgent, targetCmd, "/voice live\r")
	}(b)
}

func (a *agent) stopVoice(_ context.Context) {
	c := a.crew
	if c == nil {
		return
	}
	c.mu.Lock()
	p := c.pinned
	if p == nil {
		c.mu.Unlock()
		return
	}
	c.pinned = nil
	viewGen := c.turnGen
	viewSite := c.turnSite
	viewAgent := c.turnAgentID
	c.mu.Unlock()

	a.head.voiceAgent = ""

	// 1. Send /voice stop\r directly to the pinned agent.
	if c.at.ID == p.agentID && !c.over && c.term != nil && c.term.connected() {
		c.term.write([]byte("/voice stop\r"))
	} else {
		parent := c.ctx
		if parent == nil {
			parent = context.Background()
		}
		go func(at site, agentID, command string) {
			ctrlCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), voiceControlTimeout)
			defer cancel()
			_ = sendVoiceControl(ctrlCtx, at, agentID, command, "/voice stop\r")
		}(p.site, p.agentID, p.command)
	}

	// 2. Abort active local mic/speaker streams immediately.
	if p.bridge != nil {
		p.bridge.cancel()
	}

	// 3. Close F7 popup if it was showing the old pinned agent while viewing another agent.
	if a.imageView.open && a.imageView.pinned && a.imageView.agentID == p.agentID {
		if c.at.ID != p.agentID {
			a.closeImagePopup()
		} else {
			a.imageView.pinned = false
			a.imageView.label = ""
		}
	}

	// 4. Restore passive audio for the currently viewed agent.
	if !a.web && !c.opening && !c.over && viewSite != nil && viewAgent != "" && c.audio != nil {
		if viewAgent != p.agentID {
			c.startPassiveAudio(viewGen, viewSite, viewAgent)
		} else if p.bridge != nil {
			go func(done <-chan struct{}, gen uint64, at site, agentID string) {
				if c.ctx != nil {
					select {
					case <-done:
					case <-c.ctx.Done():
						return
					}
				} else {
					<-done
				}
				c.startPassiveAudio(gen, at, agentID)
			}(p.bridge.done, viewGen, viewSite, viewAgent)
		} else {
			c.startPassiveAudio(viewGen, viewSite, viewAgent)
		}
	}
}

func (a *agent) onVoiceEnded(ev voiceEndEvent) {
	c := a.crew
	if c == nil {
		return
	}
	a.head.voiceAgent = c.voiceLabel()

	c.mu.Lock()
	viewGen := c.turnGen
	viewSite := c.turnSite
	viewAgent := c.turnAgentID
	stillPinned := c.pinned != nil
	if !stillPinned && ev.reason == audioEndedSuperseded && viewAgent == ev.agentID {
		c.audioSuperseded = true
	}
	c.mu.Unlock()

	label := cmp.Or(ev.label, ev.agentID)
	switch ev.reason {
	case audioEndedSuperseded:
		if viewAgent == ev.agentID {
			a.head.news = "audio moved to another session — press F8 or select in F3 to reclaim "
		} else {
			a.head.news = "voice moved to another session — press F8 on " + safetext.Line(label) + " to reclaim "
		}
	case audioEndedRemoved:
		a.head.news = "pinned voice ended: " + safetext.Line(label) + " was removed "
	case audioEndedUnsupported:
		a.head.news = "voice unavailable: workspace does not support audio bridge "
	case audioEndedDisconnected:
		a.head.news = "pinned voice disconnected: " + safetext.Line(label) + " — press F8 to reconnect "
	default:
		a.head.news = "pinned voice ended: " + safetext.Line(label) + " is unavailable "
	}

	if a.imageView.open && a.imageView.pinned && a.imageView.agentID == ev.agentID {
		if c.at.ID != ev.agentID {
			a.closeImagePopup()
		} else {
			a.imageView.pinned = false
			a.imageView.label = ""
		}
	}

	if !stillPinned && !a.web && !c.opening && !c.over && viewSite != nil && viewAgent != "" && viewAgent != ev.agentID && c.audio != nil {
		c.startPassiveAudio(viewGen, viewSite, viewAgent)
	}
}

// Of the released qits.
var (
	newestQits  = update.Newest
	renewQits   = update.Renew
	newestEvery = time.Minute
)

func (c *crew) newestFound() <-chan string {
	if c == nil {
		return nil
	}
	return c.newests
}

// askNewest asks whether a newer qits is released. Without an answer the last
// one stays.
func (c *crew) askNewest(ctx context.Context) {
	if c == nil || c.l == nil || c.l.call == nil || c.l.web || time.Since(c.newestAt) < newestEvery {
		return
	}
	c.newestAt = time.Now()
	go func(call *handwritten.Call) {
		if version, err := newestQits(ctx, call); err == nil {
			select {
			case c.newests <- version:
			case <-ctx.Done():
			}
		}
	}(c.l.call)
}

func (c *crew) harnessesLoaded() <-chan []harnessOption {
	if c == nil {
		return nil
	}
	return c.harnessesCh
}

func (c *crew) quotasLoaded() <-chan map[string]harnessQuota {
	if c == nil {
		return nil
	}
	return c.quotasCh
}

func (c *crew) transitioned() <-chan transitioned {
	if c == nil {
		return nil
	}
	return c.transitions
}

func (c *crew) transitionTargetsLoaded() <-chan transitionTargetsResult {
	if c == nil {
		return nil
	}
	return c.targetsCh
}

// loadHarnesses asks the backend for the available coding-agent harnesses once.
func (c *crew) loadHarnesses(ctx context.Context) {
	if c == nil || c.harnessesAsked || c.l == nil || c.l.all == nil {
		return
	}
	c.harnessesAsked = true
	go func() {
		list, err := c.l.all.harnesses(ctx)
		if err != nil || len(list) == 0 {
			return
		}
		select {
		case c.harnessesCh <- list:
		default:
		}
	}()
}

// loadQuotas fetches active provider quotas from qits-workspaces.
func (c *crew) loadQuotas(ctx context.Context, force bool) {
	if c == nil || c.quotasAsking || c.l == nil || c.l.all == nil {
		return
	}
	if !force && !c.quotasAt.IsZero() && time.Since(c.quotasAt) < lookEvery {
		return
	}
	c.quotasAsking, c.quotasAt = true, time.Now()
	go func() {
		got, err := c.l.all.quotas(ctx)
		if err != nil {
			got = nil
		}
		select {
		case c.quotasCh <- got:
		default:
		}
	}()
}

// harnessOptions returns the available harnesses formatted with active quota
// reset/usage suffixes, optionally omitting one harness ID (e.g. an agent's current harness).
func (c *crew) harnessOptions(exclude string) []harnessOption {
	if c == nil {
		return nil
	}
	now := time.Now()
	var out []harnessOption
	for _, opt := range c.harnesses {
		if exclude != "" && strings.EqualFold(opt.ID, exclude) {
			continue
		}
		label := opt.Label
		if q, ok := c.quotas[opt.ID]; ok {
			label += q.suffix(now)
		}
		out = append(out, harnessOption{ID: opt.ID, Label: label})
	}
	return out
}

func (c *crew) harnessLabel(id string) string {
	for _, opt := range c.harnesses {
		if strings.EqualFold(opt.ID, id) {
			return opt.Label
		}
	}
	return id
}

// defaultHarnessIndex picks the initially highlighted harness in the `new agent` submenu:
// 1. the last harness created during this qits session,
// 2. else the first harness type already in use (reconnected agents in this workspace, then all agents),
// 3. else the first option in the list (alphabetical).
func (c *crew) defaultHarnessIndex(options []harnessOption) int {
	find := func(id string) int {
		if id == "" {
			return -1
		}
		return slices.IndexFunc(options, func(o harnessOption) bool { return strings.EqualFold(o.ID, id) })
	}
	if i := find(c.lastHarness); i >= 0 {
		return i
	}
	for _, one := range c.agents {
		if i := find(one.Harness); i >= 0 {
			return i
		}
	}
	if i := find(c.at.Harness); i >= 0 {
		return i
	}
	for _, one := range c.all {
		if i := find(one.Harness); i >= 0 {
			return i
		}
	}
	return 0
}

func (c *crew) found() <-chan lookResult {
	if c == nil {
		return nil
	}
	return c.looks
}

func (c *crew) opened() <-chan opened {
	if c == nil {
		return nil
	}
	return c.opens
}

func (c *crew) parted() <-chan parted {
	if c == nil {
		return nil
	}
	return c.partings
}

func (c *crew) waiting() <-chan waited {
	if c == nil {
		return nil
	}
	return c.waits
}

// outlives says that qits stays open when the agent that is shown ends: it is
// not on this machine, or the workspace goes on with others.
func (c *crew) outlives() bool {
	if c == nil {
		return false
	}
	return c.w == nil || c.parting == c.at.ID && c.deletes || c.term.failure == nil && c.others()
}

// others says whether another agent of the workspace runs.
func (c *crew) others() bool {
	return slices.ContainsFunc(c.agents, func(one placed) bool { return one.ID != c.at.ID && one.Running })
}

// look asks who is there and what they do.
func (c *crew) look(ctx context.Context) {
	if c == nil || c.looking {
		return
	}
	c.looking, c.looked = true, time.Now()
	gen := c.lookGen
	gone := c.gone[c.at.ID]
	go func(before []placed, current placed, gone bool) {
		all, err := c.l.everyone(ctx, c.hosts)
		if err != nil {
			c.looks <- lookResult{all: before, gen: gen}
			return
		}
		if c.l.directOK && current.ID != "" && !gone && !slices.ContainsFunc(all, func(one placed) bool { return one.ID == current.ID }) {
			if direct, ok, err := c.l.direct(ctx, c.hosts, current.ID); err == nil && ok {
				all = append(all, direct)
			}
		}
		c.looks <- lookResult{all: all, gen: gen}
	}(c.all, c.at, gone)
}

// siteOf finds the agent's workspace: on this machine, or anywhere else by way
// of the platform. now is the workspace that was shown.
func (c *crew) siteOf(ctx context.Context, now *workspace, at placed) site {
	if now != nil && at.Workspace == now.id && at.Lease == now.lease.id {
		return now
	}
	if !at.Platform && c.l.engine != nil && at.Lease != "" {
		if w, err := c.l.workspace(at); err == nil {
			if found, err := w.engine.inspect(ctx, w.name); err == nil && w.runs(found) {
				return w
			}
		}
	}
	return away{c.l.call.Platform}
}

// ready makes sure that the agent runs, and tells show how far it is. One
// without an id is new. now is the workspace that was shown: the loop has gone
// on by now.
func (c *crew) ready(ctx context.Context, now *workspace, want placed, from source, show *pending) opened {
	fail := func(err error) opened { return opened{err: err} }
	at := want
	if want.Platform {
		show.says("Asking the platform for its work")
		from, err := c.l.sourceOf(ctx, want, from)
		return opened{at: want, site: away{c.l.call.Platform}, source: from, err: err}
	}
	var err error
	if want.ID == "" {
		now.syncIfRunning(ctx)
		show.says("The platform registers it")
		if at, err = c.l.all.create(ctx, wanted{Project: from.slug, Workspace: want.Workspace, Harness: want.Harness, Admin: want.Admin}); err == nil {
			if want.Admin && !at.Admin { // a service of before qits-5065
				c.l.forget(context.WithoutCancel(ctx), at, true, false)
				return fail(errNoAdmin)
			}
			show.made(at)
		}
	} else if !want.Running || want.Command == "" {
		now.syncIfRunning(ctx)
		show.says("The platform starts it")
		if at, err = c.l.all.start(ctx, want.ID); err == nil { // also when the person has gone to another one since
			c.forgets(want.ID, at.Command)
		}
	}
	if err != nil {
		return fail(err)
	}
	where := c.siteOf(ctx, now, at)
	w, here := where.(*workspace)
	if !here && now != nil && at.Workspace == now.id {
		return fail(failure.Failedf("Workspace %s starts anew. Try again in a moment, or close qits with F4 and q, and restore the agent.", now.id))
	}
	if here && at.Command == "" {
		if at.Command, err = c.comes(ctx, w, at.ID, show); err != nil {
			return fail(err)
		}
	}
	from, err = c.l.sourceOf(ctx, at, from)
	return opened{at: at, site: where, source: from, err: err}
}

// comes waits until the agent's harness runs, and shows what the container does
// for it.
func (c *crew) comes(ctx context.Context, w *workspace, agent string, show *pending) (string, error) {
	show.says("The workspace prepares it")
	shows, end := show.watch(ctx, w, agent)
	defer end()
	return w.waitFor(ctx, c.l.all, agent, func(phase string) {
		if phase == "STARTING" { // it begins with the agent's checkout
			shows.reach(stageCheckout)
		}
	})
}

// readyAttach connects to an already-running agent for `qits agents attach`,
// using a local Docker workspace when present and away otherwise, without ever
// starting a stopped agent.
func (c *crew) readyAttach(ctx context.Context, at placed, from source) opened {
	if at.Platform {
		from, err := c.l.sourceOf(ctx, at, from)
		return opened{at: at, site: away{c.l.call.Platform}, source: from, err: err}
	}
	where := c.siteOf(ctx, nil, at)
	if w, here := where.(*workspace); here && at.Command == "" {
		var err error
		if at.Command, err = c.comes(ctx, w, at.ID, nil); err != nil {
			return opened{err: err}
		}
	} else if !here && at.Command == "" {
		at.Command = "runs"
	}
	from, err := c.l.sourceOf(ctx, at, from)
	return opened{at: at, site: where, source: from, err: err}
}

// sourceOf is what the heading reads for the agent. before is that of another.
func (l *local) sourceOf(ctx context.Context, at placed, before source) (source, error) {
	project := at.Project
	if item := qualified.FindString(at.Item); item != "" {
		project = item[:strings.LastIndex(item, "-")]
	}
	unplaced := project == ""
	if unplaced {
		project = before.slug
	}
	from := before
	if project != "" && project != before.slug {
		var err error
		if from, err = prepare(ctx, l.call, at.Name, project); err != nil {
			return from, err
		}
	}
	from.name, from.item, from.pushes, from.unplaced = at.Name, at.Item, at.Pushes, unplaced
	return from, nil
}

// moved is the agent in the workspace's next lease, when its container gave
// way to one with a new daemon (qits-4990). The process that replaced it holds
// the lock until the new container runs.
func (c *crew) moved(ctx context.Context, w *workspace, at placed, show *pending) (placed, *workspace, error) {
	lock, err := w.startLock(ctx)
	if err != nil {
		return at, nil, err
	}
	a := w.about()
	lock.Release()
	if a.Lease == "" || a.Lease == w.lease.id || a.Ended != "" {
		return at, nil, failure.Failedf("Workspace %s ended: %s.", w.id, cmp.Or(a.Ended, "its container is gone"))
	}
	at.Lease = a.Lease
	next, err := c.l.workspace(at)
	if err != nil {
		return at, nil, err
	}
	e := *next.engine // its secrets grow while the loop may read them
	e.secrets = slices.Clone(e.secrets)
	next.engine, next.has = &e, w.has
	quiet := *c.l.call
	quiet.Err = io.Discard // the screen is the harness's
	if err := next.up(ctx, &quiet, 0); err != nil {
		return at, nil, err
	}
	if at.Command, err = c.comes(ctx, next, at.ID, show); err != nil {
		return at, nil, err
	}
	return at, next, nil
}

// turn shows this agent, which runs. The loop begins anew after it.
func (a *agent) turn(next opened) {
	a.closeImagePopup()
	c, at := a.crew, next.at
	if c.leave != nil {
		c.leave()
	}
	c.w, _ = next.site.(*workspace)
	for id, w := range c.drafts { // they went with the container
		if c.w != nil && w.id == c.w.id && w.lease.id != c.w.lease.id {
			delete(c.drafts, id)
		}
	}
	a.source = next.source
	a.source.id = at.ID
	a.keeper.enter(c.ctx, at.Workspace)
	one := a.keeper.agents[at.ID]
	if one == nil {
		one = a.keeper.add(c, at, a.source)
	}
	one.source, one.soon = a.source, time.Now()
	if c.w != nil && c.entered != at.Workspace {
		c.keeps(c.w)
	}
	before := a.head
	delete(a.pitchUnsupported, at.ID)
	a.head = head{name: at.Name, title: at.Title, admin: at.Admin, web: a.web, landing: a.source.landing, login: a.head.login, number: max(1, a.head.number), news: cmp.Or(next.news, c.farewell), lists: one.lists, loaded: one.loaded, voiceAgent: c.voiceLabel(), pitchNew: a.hasUnreadPitch()}
	c.farewell = ""
	a.owner, a.guard = false, guard{}
	a.pasting, a.waited, a.began = false, nil, false
	c.forgets(at.ID, at.Command) // it may have been started elsewhere
	c.at, c.opening, c.over, c.entered, a.wait = at, false, false, at.Workspace, nil
	c.last[at.Workspace] = at.ID
	delete(c.known, at.ID)
	c.lookGen++
	if at.ID != "" && !c.gone[at.ID] {
		c.all = slices.Clone(c.all)
		if i := slices.IndexFunc(c.all, func(one placed) bool { return one.ID == at.ID }); i >= 0 {
			c.all[i] = at
		} else {
			c.all = append(c.all, at)
		}
	}
	a.gather(c.all, false)
	if one.loaded {
		a.layBranches()
	}
	if before.pending && before.open != noTile { // the person is about to choose another one
		a.head.open, a.head.selected = before.open, before.selected
	} else if next.list && len(c.agents) > 1 {
		a.head.toggle(agentTile)
		a.head.selected = max(0, a.head.number-1)
	}
	a.head.render(a.width, a.height)
	a.emitOSC("agent", at.ID)
	var ctx context.Context
	ctx, c.leave = context.WithCancel(c.ctx)
	c.term = attach(ctx, next.site, at.ID, at.Command, a.width, max(1, a.height-a.head.height-a.footHeight()), a.web)
	a.term = c.term
	c.enterTurn(next.site, at.ID, at.Command, at.called(), c.term, !a.web)
	a.head.voiceAgent = c.voiceLabel()
}

// ended says so, and shows where else to go.
func (a *agent) ended(ctx context.Context) {
	a.closeImagePopup()
	c := a.crew
	c.over = true
	c.clearPinnedIfAgent(c.at.ID)
	c.detachTurnAudio()
	a.head.voiceAgent = c.voiceLabel()
	delete(c.drafts, c.at.ID)
	if c.parting == c.at.ID { // the person has ended it in the list
		return
	}
	if c.w != nil && c.removed != c.at.ID {
		c.tellEnd(ctx, c.at)
	}
	a.head.news = c.at.called() + " has ended "
	if c.removed == c.at.ID {
		a.head.news = ""
	}
	if c.term.failure != nil && c.removed != c.at.ID {
		a.head.news = safetext.Line(c.term.failure.Error()) + " "
	}
	a.head.open = placeTile
	if c.w != nil {
		a.head.open = agentTile
	}
}

// unheard says that a message cannot reach the agent, although it has nothing
// to do: the workspace never types into a prompt that may hold the person's own
// text, or into a menu.
func (one placed) unheard() bool {
	return one.Unheard && one.Running && !one.Waiting.IsZero() && time.Since(one.Waiting) > 15*time.Second
}

// gather puts the agents into the heading. now says that it is their state now.
func (a *agent) gather(all []placed, now bool) {
	c := a.crew
	all = slices.DeleteFunc(slices.Clone(all), func(one placed) bool { return c.gone[one.ID] })
	for _, one := range c.all {
		if now && one.leaving() && !c.gone[one.ID] && !slices.ContainsFunc(all, func(o placed) bool { return o.ID == one.ID }) {
			a.head.news = one.called() + " has resolved its work and is removed "
			if one.ID == c.at.ID {
				c.removed = one.ID
			}
		}
	}
	c.all = all
	c.refreshPinnedFrom(all)
	a.head.voiceAgent = c.voiceLabel()
	a.arrange()
	all = slices.DeleteFunc(slices.Clone(all), func(one placed) bool { return one.Workspace != c.at.Workspace })
	c.agents = all
	for _, one := range all {
		if one.ID == c.at.ID {
			if c.at.Harness == "" && one.Harness != "" {
				c.at.Harness = one.Harness
			}
			if now {
				a.source.pushes = one.Pushes
				a.layBranches()
			}
		}
	}
	a.head.crew, a.head.calls, a.head.agents = nil, false, len(all)
	a.head.waits, a.head.heard, a.head.system = nil, false, nil
	if a.head.removal = ""; c.at.ID != "" && c.removed == c.at.ID {
		a.head.removal = c.at.called() + " is removed "
	}
	for i, one := range all {
		e := entry{id: numbered(i) + " " + one.label(), status: "starting", text: strings.Join(one.Work, " · ")}
		switch {
		case one.Problem != "":
			e.status, e.text, e.alarm = "does not start", one.Problem, true
		case !one.Running:
			e.status = "stopped"
		case one.Attention != "":
			e.status, e.text, e.alarm = "needs you", one.Attention, true
		case one.Activity == "BUSY":
			e.status = "working"
		case one.Awaits != "":
			e.status, e.text = "waits", one.Awaits
		case one.Command != "":
			e.status = "waits for you"
		}
		if one.unheard() && one.Problem == "" {
			e.status, e.alarm = "a message waits", true
		}
		switch {
		case one.Transition != nil && one.Transition.Status == "HANDOVER":
			note := "handover before removal"
			if target := cmp.Or(one.Transition.TargetLabel, c.harnessLabel(one.Transition.TargetHarness)); target != "" {
				note = "transitioning to " + target + " (handover)"
			}
			e.text = joined(note, e.text)
		case one.Transition != nil && one.Transition.Status == "REPLACING":
			note := "replacing"
			if target := cmp.Or(one.Transition.TargetLabel, c.harnessLabel(one.Transition.TargetHarness)); target != "" {
				note = "replacing with " + target
			}
			e.text = joined(note, e.text)
		case one.leaving():
			e.text = joined("is removed once nothing is left to push", e.text)
		case one.Kept != "":
			e.text = joined("stays: "+one.Kept, e.text)
		case one.Transition != nil && one.Transition.Status == "FAILED" && one.Transition.FailureReason != "":
			e.text = joined("transition failed: "+one.Transition.FailureReason, e.text)
		}
		if one.ID == c.at.ID {
			a.head.number, a.head.unheard = i+1, one.unheard()
			a.head.title = one.Title
			a.head.removal = removalNote(one, c.tried(one))
			a.head.old, a.head.brief, a.head.stuck = "", "", false
			a.layWaits(one)
			a.laySystem(one)
			if one.Outdated {
				a.head.stuck = c.w != nil && c.w.stuck()
				a.head.old, a.head.brief = outdated(one, c.w != nil, a.head.stuck)
			}
			e.id += " ◂"
		} else if since, known := c.known[one.ID]; !known {
			if now {
				c.known[one.ID] = one.Waiting
			}
		} else if one.Running && !one.Waiting.IsZero() && !one.Waiting.Equal(since) {
			a.head.calls = true
			if !e.alarm { // what needs the person stays
				e.status, e.ended = "new answer", true
			}
		}
		e.text = joined(one.beside(), e.text)
		a.head.crew = append(a.head.crew, e)
	}
	if n := len(all); n > 0 && n < mostAgents && c.w != nil {
		more := ""
		if len(c.harnesses) > 0 {
			more = " ›"
		}
		a.head.crew = append(a.head.crew,
			entry{id: numbered(n) + " new agent" + more, text: "starts one with a checkout of its own"},
			entry{id: numbered(n+1) + " new agent (admin)" + more, text: "starts one that may also do admin work, such as creating a project"})
	}
	if now {
		a.calledOffSince()
	}
	a.refreshSubmenu()
}

// joined is what there is of the texts.
func joined(texts ...string) string {
	return strings.Join(slices.DeleteFunc(texts, func(text string) bool { return text == "" }), " · ")
}

// outdated says that the daemon of the agent's workspace is older than the
// image, and how it is replaced (qits-4990); brief is for a narrow terminal.
// Only on its own machine can the person do it.
func outdated(one placed, here, stuck bool) (text, brief string) {
	text = "daemon is outdated"
	if one.Daemon != "" {
		text = "daemon " + one.Daemon + " is outdated"
	}
	if one.Image != "" {
		text += " (current " + one.Image + ")"
	}
	switch {
	case stuck:
		return text + ": it is not replaced by itself. F12 updates it, or says why not", "daemon outdated, not replaced by itself: F12 updates it"
	case here:
		return text + ": it is replaced when every agent here is idle, or now with F12", "daemon outdated: F12 updates it"
	}
	return text + ": it is replaced when every agent here is idle", "daemon outdated: replaced when all are idle"
}

// numbered is the key of an agent: 0 is the tenth.
func numbered(i int) string {
	if i >= mostAgents {
		return "·"
	}
	return strconv.Itoa((i + 1) % mostAgents)
}

// digit is the number that a key stands for, 10 for 0; or 0 when it is none.
func digit(raw []byte) int {
	text := string(raw)
	if code, ok := strings.CutPrefix(text, "\x1b["); ok { // the kitty protocol
		n, _ := strconv.Atoi(strings.TrimSuffix(code, "u"))
		text = string(rune(n))
	}
	if len(text) != 1 || text[0] < '0' || text[0] > '9' {
		return 0
	}
	if text == "0" {
		return mostAgents
	}
	return int(text[0] - '0')
}

// showCrew opens the list of the agents, or closes it.
func (a *agent) showCrew(ctx context.Context) {
	a.head.toggle(agentTile)
	if a.head.open == agentTile {
		a.head.selected = max(0, a.head.number-1)
		a.crew.look(ctx)
		a.crew.loadHarnesses(ctx)
		a.crew.loadQuotas(ctx, true)
	}
}

// machine is how a person calls it.
func machine(host string) string {
	if host != "" && host == hostname() {
		return "this machine"
	}
	return host
}

// arrange puts the workspaces into the heading.
func (a *agent) arrange() {
	c, before := a.crew, a.crew.places
	c.places, a.head.places, a.head.alarm, a.head.place = nil, nil, false, machine(c.at.Host)
	for _, one := range c.all {
		if !one.Running {
			continue
		}
		i := slices.IndexFunc(c.places, func(p place) bool { return p.id == one.Workspace })
		if i < 0 {
			i = len(c.places)
			c.places = append(c.places, place{id: one.Workspace, host: one.Host})
		}
		c.places[i].agents = append(c.places[i].agents, one)
		if one.ID == c.at.ID {
			a.head.place = machine(one.Host)
		}
	}
	slices.SortStableFunc(c.places, func(a, b place) int { // the person's own come first
		if a.agents[0].Platform != b.agents[0].Platform {
			if b.agents[0].Platform {
				return -1
			}
			return 1
		}
		return strings.Compare(a.host, b.host)
	})
	if a.head.open == placeTile { // no number may move under the person's finger
		var kept []place
		for _, p := range before {
			i := slices.IndexFunc(c.places, func(now place) bool { return now.id == p.id })
			if i < 0 {
				p.agents = nil
			} else {
				p = c.places[i]
				c.places = slices.Delete(c.places, i, i+1)
			}
			kept = append(kept, p)
		}
		c.places = append(kept, c.places...)
	}
	for i, p := range c.places {
		e := entry{id: numbered(i) + " " + cmp.Or(machine(p.host), "?") + " " + p.id, status: "waits"}
		if len(p.agents) == 0 {
			e.status, e.ended = "ended", true
		}
		var who []string
		for _, one := range p.agents {
			switch {
			case one.Attention != "" || one.unheard():
				e.status, e.alarm = "needs you", true
			case one.Activity == "BUSY" && !e.alarm:
				e.status = "working"
			}
			text := strings.TrimSpace(one.label() + " " + one.beside())
			if one.Platform && len(one.Work) > 0 {
				text += " " + one.Work[0]
			}
			who = append(who, text)
		}
		e.text = strings.Join(who, " · ")
		if p.id == c.at.Workspace {
			e.id += " ◂"
		} else if e.alarm {
			a.head.alarm = true
		}
		a.head.places = append(a.head.places, e)
	}
}

// showPlaces opens the list of the workspaces, or closes it.
func (a *agent) showPlaces(ctx context.Context) {
	a.head.toggle(placeTile)
	if a.head.open == placeTile {
		a.head.selected = max(0, slices.IndexFunc(a.crew.places, func(p place) bool { return p.id == a.crew.at.Workspace }))
		a.crew.look(ctx)
	}
}

// enter goes to a workspace: to the agent that was shown there last, or to one
// that needs the person, or to the first.
func (a *agent) enter(ctx context.Context, line int) {
	c := a.crew
	if line >= len(c.places) || len(c.places[line].agents) == 0 {
		return
	}
	p := c.places[line]
	i := slices.IndexFunc(p.agents, func(one placed) bool { return one.ID == c.last[p.id] })
	if i < 0 {
		i = slices.IndexFunc(p.agents, func(one placed) bool { return one.Attention != "" })
	}
	a.open(ctx, p.agents[max(0, i)], "", p.id != c.at.Workspace)
}

// pick shows the agent of a line in the list, and starts it if it does not run.
// Picking `new agent`, or the one for an admin agent below it, opens the harness
// submenu to its right when harnesses are known.
func (a *agent) pick(ctx context.Context, line int) {
	c := a.crew
	if line >= len(a.head.crew) {
		return
	}
	if line < len(c.agents) {
		a.head.closeSub()
		a.open(ctx, c.agents[line], "", false)
		return
	}
	if len(c.harnesses) > 0 {
		a.openHarnessMenu(line)
		return
	}
	a.open(ctx, placed{Workspace: c.at.Workspace, Admin: line > len(c.agents)}, "", false)
}

func harnessSubItems(opts []harnessOption) []subItem {
	out := make([]subItem, len(opts))
	for i, opt := range opts {
		out[i] = subItem{id: opt.ID, label: opt.Label}
	}
	return out
}

func (a *agent) openHarnessMenu(line int) {
	c := a.crew
	if c == nil || len(c.harnesses) == 0 {
		return
	}
	a.cancelPendingQuestion()
	opts := c.harnessOptions("")
	a.head.selected = line
	a.head.subKind = subHarness
	a.head.sub2Kind = sub2None
	a.head.subAdmin = line > len(c.agents)
	a.head.subAgentID = ""
	a.head.sub1 = &subPane{
		anchor:   line,
		selected: c.defaultHarnessIndex(opts),
		items:    harnessSubItems(opts),
		hint:     " ↑↓ choose harness · Enter or click starts it · ← or Esc back ",
	}
	a.head.sub2 = nil
}

func (a *agent) pickHarness(ctx context.Context, idx int) {
	c := a.crew
	if c == nil || a.head.sub1 == nil || idx < 0 || idx >= len(a.head.sub1.items) {
		return
	}
	chosen := a.head.sub1.items[idx]
	if chosen.info {
		return
	}
	c.lastHarness = chosen.id
	admin := a.head.subAdmin
	a.head.closeSub()
	want := placed{Workspace: c.at.Workspace, Admin: admin, Harness: chosen.id}
	a.open(ctx, want, "", false)
}

// actionsFor builds the F3 right-arrow submenu actions for an agent.
// Backend-driven transitions are offered for both ad-hoc and platform agents,
// while ad-hoc deletion stays restricted to ad-hoc agents.
func (c *crew) actionsFor(one placed) []subItem {
	var actions []subItem
	switch {
	case one.Transition != nil && one.Transition.Status == "HANDOVER":
		actions = append(actions, subItem{id: "cancel-transition", label: "Cancel transition"})
	case one.Running && !one.leaving() && (one.Transition == nil || one.Transition.Status != "REPLACING"):
		actions = append(actions, subItem{id: "transition", label: "Transition ›"})
	}
	if !one.Platform {
		actions = append(actions, subItem{id: "delete", label: "Delete ›"})
	}
	return actions
}

func (a *agent) openAgentMenu(line int) {
	c := a.crew
	if c == nil || line < 0 || line >= len(c.agents) {
		return
	}
	one := c.agents[line]
	actions := c.actionsFor(one)
	if len(actions) == 0 {
		return
	}
	a.cancelPendingQuestion()
	a.head.selected = line
	a.head.subKind = subActions
	a.head.sub2Kind = sub2None
	a.head.subAgentID = one.ID
	a.head.sub1 = &subPane{
		anchor:   line,
		selected: 0,
		items:    actions,
		hint:     " ↑↓ choose action · → or Enter opens it · ← or Esc back ",
	}
	a.head.sub2 = nil
}

func (a *agent) anchoredAgent() (int, placed, bool) {
	c := a.crew
	if c == nil {
		return -1, placed{}, false
	}
	if a.head.subAgentID != "" {
		if idx := slices.IndexFunc(c.agents, func(one placed) bool { return one.ID == a.head.subAgentID }); idx >= 0 {
			return idx, c.agents[idx], true
		}
		return -1, placed{}, false
	}
	if a.head.sub1 != nil && a.head.sub1.anchor >= 0 && a.head.sub1.anchor < len(c.agents) {
		return a.head.sub1.anchor, c.agents[a.head.sub1.anchor], true
	}
	return -1, placed{}, false
}

func (c *crew) transitionSubItems(targets []transitionTarget) []subItem {
	now := time.Now()
	out := make([]subItem, 0, len(targets))
	for _, t := range targets {
		label := t.Label
		if t.Kind == "HARNESS" {
			if h, ok := strings.CutPrefix(t.ID, "harness:"); ok {
				if q, found := c.quotas[strings.ToUpper(h)]; found {
					label += q.suffix(now)
				}
			}
		}
		out = append(out, subItem{
			id:        t.ID,
			label:     label,
			baseLabel: t.Label,
			desc:      t.Description,
		})
	}
	return out
}

func (a *agent) openTransitionMenu(ctx context.Context) {
	c := a.crew
	if c == nil || a.head.sub1 == nil {
		return
	}
	_, one, ok := a.anchoredAgent()
	if !ok {
		a.head.closeSub()
		return
	}
	a.cancelPendingQuestion()
	c.targetSeq++
	seq := c.targetSeq
	c.targetAgentID = one.ID
	c.targetLoaded = false
	c.targetErr = ""
	c.targetList = nil
	a.head.sub2Kind = sub2Transition
	a.head.sub2 = &subPane{
		anchor:   a.head.sub1.selected,
		selected: 0,
		items:    []subItem{{label: "Loading targets …", info: true}},
		hint:     " ← or Esc back ",
	}
	if c.l == nil || c.l.all == nil {
		return
	}
	agentID := one.ID
	go func() {
		targets, err := c.l.all.transitionTargets(ctx, agentID)
		select {
		case c.targetsCh <- transitionTargetsResult{agentID: agentID, seq: seq, targets: targets, err: err}:
		case <-ctx.Done():
		}
	}()
}

func (a *agent) onTransitionTargets(res transitionTargetsResult) {
	c := a.crew
	if c == nil || a.head.sub2 == nil || a.head.sub2Kind != sub2Transition {
		return
	}
	if res.seq != c.targetSeq || res.agentID != c.targetAgentID || a.head.subAgentID != res.agentID {
		return
	}
	c.targetLoaded = true
	if res.err != nil {
		c.targetErr = safetext.Line(res.err.Error())
		c.targetList = nil
		a.head.sub2.items = []subItem{{label: c.targetErr, info: true, warn: true}}
		a.head.sub2.selected = 0
		a.head.sub2.hint = " ← or Esc back "
		return
	}
	c.targetErr = ""
	c.targetList = res.targets
	if len(res.targets) == 0 {
		a.head.sub2.items = []subItem{{label: "No transition targets available", info: true}}
		a.head.sub2.selected = 0
		a.head.sub2.hint = " ← or Esc back "
		return
	}
	a.head.sub2.items = c.transitionSubItems(res.targets)
	a.head.sub2.selected = 0
	a.head.sub2.hint = " ↑↓ choose target · Enter or click transitions it · ← or Esc back "
	a.head.sub2.clamp()
}

func (a *agent) pickAgentAction(ctx context.Context, idx int) {
	if a.head.sub1 == nil || idx < 0 || idx >= len(a.head.sub1.items) {
		return
	}
	item := a.head.sub1.items[idx]
	if item.info {
		return
	}
	a.head.sub1.selected = idx
	line, one, ok := a.anchoredAgent()
	if !ok {
		a.head.closeSub()
		return
	}
	switch item.id {
	case "transition":
		a.openTransitionMenu(ctx)
	case "cancel-transition":
		a.cancelPendingQuestion()
		a.head.closeSub()
		a.cancelAgentTransition(ctx, one)
	case "delete":
		a.part(ctx, line)
	}
}

func (a *agent) pickTransitionTarget(ctx context.Context, idx int) {
	if a.head.sub2 == nil || idx < 0 || idx >= len(a.head.sub2.items) {
		return
	}
	chosen := a.head.sub2.items[idx]
	if chosen.info {
		return
	}
	_, one, ok := a.anchoredAgent()
	if !ok {
		a.head.closeSub()
		return
	}
	a.head.closeSub()
	a.head.open = noTile // let the person watch the handover turn
	a.startAgentTransition(ctx, one, chosen.id, cmp.Or(chosen.baseLabel, chosen.label))
}

func (a *agent) startAgentTransition(ctx context.Context, one placed, targetID, targetLabel string) {
	c := a.crew
	if c == nil || c.l == nil || c.l.all == nil {
		return
	}
	targetName := cmp.Or(safetext.Line(targetLabel), targetID)
	a.head.news = "transitioning " + one.called() + " to " + targetName + " … "
	go func() {
		_, err := c.l.all.transition(ctx, one.ID, targetID, "")
		c.transitions <- transitioned{agent: one, target: targetName, err: err}
	}()
}

func (a *agent) cancelAgentTransition(ctx context.Context, one placed) {
	c := a.crew
	if c == nil || c.l == nil || c.l.all == nil {
		return
	}
	a.head.news = "cancelling transition for " + one.called() + " … "
	go func() {
		_, err := c.l.all.cancelTransition(ctx, one.ID)
		c.transitions <- transitioned{agent: one, cancel: true, err: err}
	}()
}

// cancelPendingQuestion clears any open confirmation submenu's backing question
// so parting or update state is never left behind when the person steps back.
func (a *agent) cancelPendingQuestion() {
	if a.crew == nil || a.crew.asks == nil {
		return
	}
	if !a.crew.asks.update {
		a.crew.parting = ""
	}
	a.crew.asks = nil
}

// refreshSubmenu updates any open submenu labels when harnesses, quotas, or
// agents change in the background.
func (a *agent) refreshSubmenu() {
	c := a.crew
	if c == nil || a.head.sub1 == nil {
		return
	}
	switch a.head.subKind {
	case subHarness:
		if a.head.sub1.anchor >= len(a.head.crew) || len(c.harnesses) == 0 {
			a.head.closeSub()
			return
		}
		a.head.sub1.items = harnessSubItems(c.harnessOptions(""))
		a.head.sub1.clamp()
	case subActions:
		idx, one, ok := a.anchoredAgent()
		if !ok {
			a.cancelPendingQuestion()
			a.head.closeSub()
			return
		}
		a.head.selected = idx
		a.head.sub1.anchor = idx
		actions := c.actionsFor(one)
		if len(actions) == 0 {
			a.cancelPendingQuestion()
			a.head.closeSub()
			return
		}
		var prevID string
		if cur, ok := a.head.sub1.current(); ok {
			prevID = cur.id
		}
		a.head.sub1.items = actions
		if prevID != "" {
			if found := slices.IndexFunc(actions, func(it subItem) bool { return it.id == prevID }); found >= 0 {
				a.head.sub1.selected = found
			}
		}
		a.head.sub1.clamp()
		if a.head.sub2 != nil && a.head.sub2Kind == sub2Transition {
			trIdx := slices.IndexFunc(actions, func(it subItem) bool { return it.id == "transition" })
			if trIdx < 0 {
				a.head.closeSub2()
				return
			}
			a.head.sub2.anchor = trIdx
			if c.targetLoaded && c.targetAgentID == one.ID && c.targetErr == "" && len(c.targetList) > 0 {
				var prevTargetID string
				if cur, ok := a.head.sub2.current(); ok {
					prevTargetID = cur.id
				}
				a.head.sub2.items = c.transitionSubItems(c.targetList)
				if prevTargetID != "" {
					if found := slices.IndexFunc(a.head.sub2.items, func(it subItem) bool { return it.id == prevTargetID }); found >= 0 {
						a.head.sub2.selected = found
					}
				}
				a.head.sub2.clamp()
			}
		} else if a.head.sub2 != nil && a.head.sub2Kind == sub2Delete {
			delIdx := slices.IndexFunc(actions, func(it subItem) bool { return it.id == "delete" })
			if delIdx >= 0 {
				a.head.sub2.anchor = delIdx
				a.head.sub1.selected = delIdx
			}
		}
	case subUpdate:
		if a.head.open != systemTile {
			a.cancelPendingQuestion()
			a.head.closeSub()
		}
	}
}
