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
	"unicode/utf8"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// daemon is the API of the workspace's daemon, on this machine's port.
type daemon struct {
	base  string // its path, with a slash at both ends
	token string
}

func daemonOf(s *spec) daemon {
	return daemon{"/" + strings.Trim(s.env["QITS_WORKSPACE_DAEMON_API_BASE_PATH"], "/") + "/", s.env["QITS_WORKSPACE_DAEMON_API_TOKEN"]}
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
	if found == nil || !found.State.Running || found.Config.Labels[labelLease] != w.lease.id {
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
	w       *workspace
	agent   string
	command string

	out     chan piece
	mu      sync.Mutex
	socket  *websocket.Conn
	width   int
	height  int
	cut     []byte // the first bytes of a character that has not come whole
	failure error  // why it ended, when the agent did not
}

const (
	mostFrame   = 32 << 20
	sendLimit   = 10 * time.Second
	redrawAfter = 150 * time.Millisecond
)

var (
	// reconnects are the waits before each new try.
	reconnects = []time.Duration{200 * time.Millisecond, time.Second, 2 * time.Second, 5 * time.Second}
	// relaunch is the time a harness that ended has to start again.
	relaunch = 5 * time.Second
)

func attachTo(ctx context.Context, w *workspace, agent, command string, width, height int) *remote {
	r := &remote{w: w, agent: agent, command: command, width: width, height: height, out: make(chan piece, 64)}
	go r.run(ctx)
	return r
}

func (r *remote) pieces() <-chan piece { return r.out }

// run connects, again after each drop, and to the next command after a
// relaunch. It ends with the agent, or with the workspace.
func (r *remote) run(ctx context.Context) {
	defer close(r.out)
	for try := 0; ctx.Err() == nil; {
		ended, connected, err := r.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errGone) {
			r.failure = errGone
			return
		}
		if connected {
			try = 0
		}
		if ended {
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
		if command, running, err := r.w.harness(ctx, r.agent); err == nil && running && command != "" {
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
	for until := time.Now().Add(relaunch); ; pause(ctx, relaunch/10) {
		command, running, err := r.w.harness(ctx, r.agent)
		switch {
		case ctx.Err() != nil:
			return "", nil
		case errors.Is(err, errGone):
			return "", err
		case err == nil && running && command != "" && command != r.command:
			return command, nil
		case time.Now().After(until):
			return "", nil
		}
	}
}

// connect shows the terminal until the connection ends.
func (r *remote) connect(ctx context.Context) (ended, connected bool, err error) {
	address, err := r.w.address(ctx)
	if err != nil {
		return false, false, err
	}
	dial, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(dial, "ws://"+address+r.w.daemon.base+"terminal/commands/"+url.PathEscape(r.command),
		&websocket.DialOptions{HTTPClient: loopback, HTTPHeader: http.Header{"Authorization": {"Bearer " + r.w.daemon.token}}})
	if err != nil {
		return false, false, errors.New("the daemon does not answer")
	}
	defer socket.CloseNow()
	socket.SetReadLimit(mostFrame)
	r.mu.Lock()
	r.socket, r.cut = socket, nil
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
	go func() {
		pause(ctx, redrawAfter)
		r.mu.Lock()
		width, height := r.width, r.height
		r.mu.Unlock()
		r.size(socket, width, height)
	}()
	r.pass(ctx, piece{fresh: true})
	replay := true
	for {
		kind, text, err := socket.Read(ctx)
		if err != nil {
			return websocket.CloseStatus(err) == websocket.StatusNormalClosure, true, err
		}
		if kind == websocket.MessageText {
			r.pass(ctx, piece{raw: text, replay: replay})
			replay = false
		}
	}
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

func (r *remote) size(socket *websocket.Conn, width, height int) {
	r.frame(socket, map[string]any{"type": "resize", "cols": width, "rows": max(1, height)})
}

func (r *remote) resize(width, height int) {
	r.mu.Lock()
	r.width, r.height = width, height
	socket := r.socket
	r.mu.Unlock()
	r.size(socket, width, height)
}

// write sends one token. The daemon tells the person's keys from what a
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
	if raw[0] != 0x1b { // a text; its last character may have come in part
		raw, r.cut = append(r.cut, raw...), nil
	}
	for i := 1; i < utf8.UTFMax && i <= len(raw); i++ {
		if start := len(raw) - i; utf8.RuneStart(raw[start]) {
			if !utf8.FullRune(raw[start:]) {
				raw, r.cut = raw[:start], append([]byte(nil), raw[start:]...)
			}
			break
		}
	}
	socket := r.socket
	r.mu.Unlock()
	if len(raw) > 0 {
		r.frame(socket, map[string]any{"type": "data", "data": string(raw)})
	}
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
func (w *workspace) waitFor(ctx context.Context, all workspaces, agent string) (string, error) {
	asked := time.Now()
	for until := asked.Add(harnessLimit); ; pause(ctx, waitHarness) {
		command, running, err := w.harness(ctx, agent)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, errGone) {
			return "", failure.Failedf("Workspace %s ended: %s.", w.id, w.ending())
		}
		if err == nil && running && command != "" {
			return command, nil
		}
		if time.Since(asked) > waitLook {
			asked = time.Now()
			if at, err := find(ctx, all, agent); err == nil && at.Problem != "" {
				return "", failure.Failedf("The agent does not start: %s", at.Problem)
			}
		}
		if time.Now().After(until) {
			return "", failure.Failedf("The agent did not start within %d minutes. `docker logs %s` says more.", int(harnessLimit.Minutes()), w.name)
		}
	}
}

var (
	harnessLimit = 15 * time.Minute // the first start clones the repositories
	waitHarness  = time.Second
)

// ending is why the workspace's container is gone.
func (w *workspace) ending() string {
	for range 20 { // the process that ends it writes this down last
		if a := w.about(); a.Lease == w.lease.id && a.Ended != "" {
			return a.Ended
		}
		time.Sleep(waitLook / 10)
	}
	return "its container is gone"
}
