package adhoc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// daemon is the API of the workspace's daemon, on this machine's port.
type daemon struct {
	base  string // its path, with a slash at both ends
	token string
}

func daemonOf(env map[string]string) daemon {
	return daemon{"/" + strings.Trim(env["QITS_WORKSPACE_DAEMON_API_BASE_PATH"], "/") + "/", env["QITS_WORKSPACE_DAEMON_API_TOKEN"]}
}

// loopback goes to this machine only, so no proxy of the person counts.
var loopback = &http.Client{Transport: &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 30 * time.Second}}

var errGone = errors.New("the workspace does not run")

// address is where the daemon listens now: Docker chooses the port at each
// start of the container.
func (w *workspace) address(ctx context.Context) (string, error) {
	found, err := w.engine.inspect(ctx, w.name)
	if err != nil {
		return "", err
	}
	if found == nil || !found.State.Running || w.otherContainer(found) || found.Config.Labels[labelLease] != w.lease.id {
		return "", errGone
	}
	for _, port := range found.NetworkSettings.Ports[daemonPort] {
		if port.HostIP == "127.0.0.1" {
			return "127.0.0.1:" + port.HostPort, nil
		}
	}
	return "", errors.New("the workspace has no port yet")
}

// harness is the command that the agent runs in, as the daemon knows it.
func (w *workspace) harness(ctx context.Context, agent string) (command string, running bool, err error) {
	address, err := w.address(ctx)
	if err != nil {
		return "", false, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+w.daemon.base+"agent-worktrees/"+url.PathEscape(agent), nil)
	if err != nil {
		return "", false, errors.New("the daemon has no usable address")
	}
	request.Header.Set("Authorization", "Bearer "+w.daemon.token)
	response, err := loopback.Do(request)
	if err != nil {
		return "", false, errors.New("the daemon does not answer")
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, mostAnswer))
	said, bad := answer.Parse(raw)
	switch {
	case response.StatusCode == http.StatusNotFound:
		return "", false, nil // not there yet
	case response.StatusCode != http.StatusOK || bad != nil:
		return "", false, fmt.Errorf("the daemon answered HTTP %d", response.StatusCode)
	}
	return said.Text("commandId"), said.True("harnessRunning"), nil
}

// remote is the agent's terminal in the workspace.
type remote struct {
	at      site
	agent   string
	command string
	web     bool

	out     chan piece
	mu      sync.Mutex
	socket  *websocket.Conn
	width   int
	height  int
	failure error // why it ended, when the agent did not
	sizing  sync.Mutex
}

const (
	mostFrame   = 32 << 20
	sendLimit   = 10 * time.Second
	redrawAfter = 150 * time.Millisecond
	mostShort   = 5
)

var (
	// reconnects are the waits before each new try.
	reconnects = []time.Duration{200 * time.Millisecond, time.Second, 2 * time.Second, 5 * time.Second}
	// relaunch is the time a harness that ended has to start again.
	relaunch = 5 * time.Second
	// patience is the time that Docker and the daemon have to say so.
	patience = time.Minute
	// afterDial, when set by a test, runs after dialing and before keeping the socket.
	afterDial func()
)

func attachTo(ctx context.Context, at site, agent, command string, width, height int) *remote {
	return attach(ctx, at, agent, command, width, height, false)
}

func attach(ctx context.Context, at site, agent, command string, width, height int, web bool) *remote {
	r := &remote{at: at, agent: agent, command: command, web: web, width: width, height: height, out: make(chan piece, 64)}
	go r.run(ctx)
	return r
}

func (r *remote) pieces() <-chan piece { return r.out }

// run connects, again after each drop, and to the next command after a
// relaunch. It ends with the agent, or with the workspace.
func (r *remote) run(ctx context.Context) {
	defer close(r.out)
	short := 0 // terminals in a row that ended at once
	for try := 0; ctx.Err() == nil; {
		began := time.Now()
		ended, connected, err := r.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		var refused final
		if errors.Is(err, errGone) || errors.As(err, &refused) {
			r.failure = err
			return
		}
		if connected {
			try = 0
		}
		if ended {
			if short++; time.Since(began) > relaunch {
				short = 0
			}
			if short > mostShort {
				return
			}
			next, err := r.next(ctx)
			if err != nil {
				r.failure = err
				return
			}
			if next == "" {
				return
			}
			r.command, try = next, 0
			continue
		}
		r.say(ctx, "connecting again … ")
		pause(ctx, reconnects[min(try, len(reconnects)-1)])
		try++
		// The daemon may have started again, and the harness with it.
		if command, running, err := r.at.harness(ctx, r.agent); err == nil && running && command != "" {
			r.command = command
		}
	}
}

func (r *remote) say(ctx context.Context, note string) { r.pass(ctx, piece{note: &note}) }

func (r *remote) pass(ctx context.Context, p piece) {
	select {
	case r.out <- p:
	case <-ctx.Done():
	}
}

// next is the command after the one that ended, or "" when the agent ended.
func (r *remote) next(ctx context.Context) (string, error) {
	var refused *failure.Error
	for began := time.Now(); ; pause(ctx, relaunch/10) {
		command, running, err := r.at.harness(ctx, r.agent)
		switch {
		case ctx.Err() != nil:
			return "", nil
		case errors.Is(err, errGone):
			return "", err
		case err == nil && running && command != "" && command != r.command:
			return command, nil
		case time.Since(began) <= relaunch:
		case err == nil, errors.As(err, &refused), time.Since(began) > patience:
			return "", nil
		default: // Docker does not answer: that is no end
			r.say(ctx, "connecting again … ")
		}
	}
}

// connect shows the terminal until the connection ends.
func (r *remote) connect(ctx context.Context) (ended, connected bool, err error) {
	dial, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	socket, err := r.at.dial(dial, r.agent, r.command)
	if err != nil {
		return false, false, err
	}
	defer socket.CloseNow()
	socket.SetReadLimit(mostFrame)
	if afterDial != nil {
		afterDial()
	}
	r.mu.Lock()
	r.socket = socket
	width, height := r.width, r.height
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.socket = nil
		r.mu.Unlock()
	}()
	// The daemon first sends what the terminal showed so far, cut off at its
	// start. A change of the size makes the harness draw it anew.
	r.size(socket, width, height-1)
	r.frame(socket, map[string]any{"type": "watchPrompt"})
	go func() {
		pause(ctx, redrawAfter)
		if ctx.Err() != nil {
			return
		}
		r.mu.Lock()
		width, height := r.width, r.height
		r.mu.Unlock()
		r.size(socket, width, height)
	}()
	r.pass(ctx, piece{fresh: true, command: r.command})
	replay := true
	for {
		kind, text, err := socket.Read(ctx)
		if err != nil {
			return websocket.CloseStatus(err) == websocket.StatusNormalClosure, true, err
		}
		if kind == websocket.MessageText {
			r.pass(ctx, piece{raw: text, replay: replay})
			replay = false
		} else if said, ok := promptBlock(text); ok {
			r.pass(ctx, said)
		}
	}
}

// promptBlock reads the daemon's frame about the prompt (qits-5324). An older
// daemon does not say whether a dialog is open (qits-5436), whether the
// person blocked the messages (qits-5759), or whether the harness is still
// starting (qits-6146).
func promptBlock(raw []byte) (piece, bool) {
	said, err := answer.Parse(raw)
	if err != nil || said.Text("type") != "prompt" {
		return piece{}, false
	}
	known := func(name string) *bool {
		if said.At(name).Null() {
			return nil
		}
		is := said.True(name)
		return &is
	}
	block := said.Text("blocked")
	return piece{block: &block, dialog: known("dialog"), held: known("notificationsBlocked"), starting: known("starting")}, true
}

// freePrompt says that the prompt is empty and no menu is open.
func (r *remote) freePrompt() {
	r.frame(r.connection(), map[string]any{"type": "freePrompt"})
}

// blockNotifications holds the platform's messages, or lets them in again.
func (r *remote) blockNotifications(block bool) {
	r.frame(r.connection(), map[string]any{"type": "blockNotifications", "block": block})
}

func (r *remote) frame(socket *websocket.Conn, message map[string]any) {
	if socket == nil { // typed while nothing was connected
		return
	}
	raw, _ := json.Marshal(message)
	ctx, cancel := context.WithTimeout(context.Background(), sendLimit)
	defer cancel()
	_ = socket.Write(ctx, websocket.MessageText, raw) // a failure ends the reading too
}

// size says too that this is a terminal: its size goes before a browser's.
// In --web mode the viewer is a browser tab, so it omits "viewer":"terminal".
func (r *remote) size(socket *websocket.Conn, width, height int) {
	msg := map[string]any{"type": "resize", "cols": width, "rows": max(1, height)}
	if !r.web {
		msg["viewer"] = "terminal"
	}
	r.frame(socket, msg)
}

// resize does not wait for the network: the box resizes while the person types.
func (r *remote) resize(width, height int) {
	r.mu.Lock()
	r.width, r.height = width, height
	r.mu.Unlock()
	go func() {
		r.sizing.Lock() // so that the last one to go has the last size
		defer r.sizing.Unlock()
		r.mu.Lock()
		width, height, socket := r.width, r.height, r.socket
		r.mu.Unlock()
		r.size(socket, width, height)
	}()
}

func (r *remote) connected() bool { return r.connection() != nil }

// connection is the one of now, nil without one.
func (r *remote) connection() *websocket.Conn {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.socket
}

// write sends one token, of whole characters. The daemon tells the person's keys from what a
// terminal says by itself, but only in the forms that it knows and in a
// message of their own: the others would count as a text in the prompt, for
// which the platform's notices wait.
func (r *remote) write(raw []byte) {
	if len(raw) == 0 {
		return
	}
	if automatic.Match(raw) && !knownReport.Match(raw) {
		return
	}
	r.mu.Lock()
	socket := r.socket
	r.mu.Unlock()
	r.frame(socket, map[string]any{"type": "data", "data": string(raw)})
}

// knownReport are the answers of a terminal that the daemon knows:
// TerminalReportPattern in qits-workspace-godaemon.
var knownReport = regexp.MustCompile(`^(?:\x1b\[[IO]|\x1b\[<\d+;\d+;\d+[Mm]|\x1b\[\d+;\d+;\d+M|\x1b\[M[\s\S]{3}` +
	`|\x1b\[\?[0-9;]*c|\x1b\[>[0-9;]*c|\x1b\[[0-9;]*[Rn]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[20[01]~)$`)

// automatic is all that a terminal says by itself: device attributes, its
// version, modes, colours, its size, the state of the kitty keyboard.
var automatic = regexp.MustCompile(`^(?:\x1b[P\]_^X][\s\S]+|\x1b\[[?>=<][0-9;:]*[ -/]*[@-~]|\x1b\[[0-9;]*\$?[yRnct]|\x1b\[[IO])$`)

// waitFor waits until the agent's harness runs, and says what is wrong when
// it does not come up.
func (w *workspace) waitFor(ctx context.Context, all workspaces, agent string, phase func(string)) (string, error) {
	said := ""
	for until := time.Now().Add(harnessLimit); ; pause(ctx, waitHarness) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if _, err := w.address(ctx); errors.Is(err, errGone) {
			return "", failure.Failedf("Workspace %s ended: %s.", w.id, w.ending(ctx))
		}
		at, err := all.get(ctx, agent)
		switch {
		case err != nil: // it may be the network
		case at.Command != "":
			return at.Command, nil
		case at.Problem != "":
			return "", failure.Failedf("The agent does not start: %s", at.Problem)
		case !at.Running:
			return "", failure.Failedf("The agent has stopped. `docker logs %s` may say more.", w.name)
		case at.Phase != said:
			said = at.Phase
			phase(said)
		}
		if time.Now().After(until) {
			if err != nil {
				return "", err
			}
			return "", failure.Failedf("The agent did not start within %d minutes. `docker logs %s` says more.", int(harnessLimit.Minutes()), w.name)
		}
	}
}

var (
	harnessLimit = 15 * time.Minute // the first start clones the repositories
	waitHarness  = time.Second
	waitEnding   = 10 * time.Second
)

// ending is why the workspace's container is gone, as far as it is known when
// the context ends.
func (w *workspace) ending(ctx context.Context) string {
	// The process that ends it writes this down last.
	for until := time.Now().Add(waitEnding); time.Now().Before(until); pause(ctx, waitLook/10) {
		if a := w.about(); a.Lease == w.lease.id && a.Ended != "" {
			return a.Ended
		}
		if ctx.Err() != nil {
			break
		}
	}
	return "its container is gone"
}
