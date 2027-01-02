package adhoc

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// site is where the harnesses of a workspace are reached.
type site interface {
	// harness is the command that the agent runs in.
	harness(ctx context.Context, agent string) (command string, running bool, err error)
	// dial connects to the terminal of the agent's command.
	dial(ctx context.Context, agent, command string) (*websocket.Conn, error)
	// dialAudio connects to the agent's multiplexed local audio bridge.
	dialAudio(ctx context.Context, agent string) (*websocket.Conn, error)
	// image puts an image where the agent can read it, and is its path.
	image(ctx context.Context, agent string, image []byte) (string, error)
	// listImages returns submitted images for the agent, newest first.
	listImages(ctx context.Context, agent string) ([]agentImageMeta, error)
	// getImage fetches the raw bytes and content type of a submitted image.
	getImage(ctx context.Context, agent, imageID string) ([]byte, string, error)
	// getPitchImage fetches the rendered PNG bytes of a pitch version for an image.
	getPitchImage(ctx context.Context, agent, imageID string, version int) ([]byte, string, error)
}

func (w *workspace) dial(ctx context.Context, _, command string) (*websocket.Conn, error) {
	address, err := w.address(ctx)
	if err != nil {
		return nil, err
	}
	socket, _, err := websocket.Dial(ctx, "ws://"+address+w.daemon.base+"terminal/commands/"+url.PathEscape(command),
		&websocket.DialOptions{HTTPClient: loopback, HTTPHeader: http.Header{"Authorization": {"Bearer " + w.daemon.token}}})
	if err != nil {
		return nil, errors.New("the daemon does not answer")
	}
	return socket, nil
}

func (w *workspace) dialAudio(ctx context.Context, agent string) (*websocket.Conn, error) {
	address, err := w.address(ctx)
	if err != nil {
		return nil, err
	}
	socket, resp, err := websocket.Dial(ctx, "ws://"+address+w.daemon.base+"audio/agent-worktrees/"+url.PathEscape(agent),
		&websocket.DialOptions{HTTPClient: loopback, HTTPHeader: http.Header{"Authorization": {"Bearer " + w.daemon.token}}})
	if err != nil {
		if resp != nil {
			if resp.StatusCode == http.StatusNotFound {
				return nil, errAudioUnsupported
			}
			if isPermanentAudioHTTPStatus(resp.StatusCode) {
				return nil, final{fmt.Errorf("the daemon answered HTTP %d", resp.StatusCode)}
			}
		}
		return nil, errors.New("the daemon does not answer")
	}
	return socket, nil
}

// away is a workspace on any machine, by way of the platform.
type away struct{ p *platform.Platform }

const agentsPath = "/workspaces/api/agents"

// harness has no name for the command: the platform finds the one that runs.
// So each start of it counts as another one.
func (a away) harness(ctx context.Context, agent string) (string, bool, error) {
	said, err := answer.Get(ctx, a.p, "workspaces", answer.Path(agentsPath+"/{}", agent))
	if err != nil {
		return "", false, err
	}
	if one := said.At("agent"); one.Object() {
		said = one
	}
	return "since " + time.Now().Format(time.RFC3339Nano), said.Text("runState") == "RUNNING" && said.Text("activity") != "ENDED", nil
}

func (a away) dial(ctx context.Context, agent, _ string) (*websocket.Conn, error) {
	socket, err := a.p.Socket(ctx, platform.Request{App: "workspaces", Path: answer.Path("/workspaces/agent/{}/terminal", agent)})
	if err != nil && !platform.Transient(err) {
		return nil, final{err}
	}
	return socket, err
}

func (a away) dialAudio(ctx context.Context, agent string) (*websocket.Conn, error) {
	socket, err := a.p.Socket(ctx, platform.Request{App: "workspaces", Path: answer.Path("/workspaces/agent/{}/audio", agent)})
	if err != nil {
		var refused *failure.Error
		if errors.As(err, &refused) {
			if refused.Status == http.StatusNotFound {
				return nil, errAudioUnsupported
			}
			if refused.Status == http.StatusRequestTimeout || refused.Status == http.StatusTooManyRequests {
				return nil, err
			}
		}
		if !platform.Transient(err) {
			return nil, final{err}
		}
		return nil, err
	}
	return socket, nil
}

// final is a refusal that another try does not change.
type final struct{ error }

// everyone has the agents that the person can open: their own, which run
// anywhere, and those of the platform that run. Of agents only the platform
// tells the machine, one workspace at a time.
func (l *local) everyone(ctx context.Context, hosts *hosts) ([]placed, error) {
	all, err := l.unsorted(ctx, hosts)
	slices.SortStableFunc(all, func(a, b placed) int { // the oldest first
		if n := a.Created.Compare(b.Created); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return all, err
}

func (l *local) unsorted(ctx context.Context, hosts *hosts) ([]placed, error) {
	all, err := l.all.list(ctx)
	if err != nil && !l.wide {
		return nil, err
	}
	if !l.wide {
		return all, nil
	}
	said, failed := answer.Get(ctx, l.call.Platform, "workspaces", agentsPath+"?state=ACTIVE")
	if failed != nil {
		if l.directOK {
			return all, cmp.Or(refusedOrMissing(err), refusedOnly(failed))
		}
		return all, cmp.Or(err, refusedOnly(failed))
	}
	for _, one := range said.Items("agents") {
		// The list of the person's own agents does not have their branches.
		if i := slices.IndexFunc(all, func(own placed) bool { return own.ID == one.Text("agentId") }); i >= 0 {
			all[i].Pushes, all[i].Waits, all[i].Heard, all[i].Awaits = pushesOf(one), waitsOf(one), true, safetext.Line(one.Text("waitingOn"))
			if all[i].Harness == "" {
				all[i].Harness = strings.ToUpper(safetext.Line(one.Text("harness")))
			}
			continue
		}
		if at, ok := platformAgent(one); ok {
			at.Host = hosts.of(ctx, l.call.Platform, at.Workspace)
			all = append(all, at)
		}
	}
	return all, nil
}

// refusedOnly forgets a refusal: the person has their own agents then.
func refusedOnly(err error) error {
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == http.StatusForbidden {
		return nil
	}
	return err
}

// refusedOrMissing forgets a refusal or missing ad-hoc endpoint when direct
// agent lookup is enabled.
func refusedOrMissing(err error) error {
	if refusedOnly(err) == nil || isMissing(err) {
		return nil
	}
	return err
}

// platformAgent is an agent that the platform placed and that has a terminal.
func platformAgent(v *answer.Value) (placed, bool) {
	line := func(name string) string { return safetext.Line(v.Text(name)) }
	row := v.Int("workspaceRowId")
	// An agent has no entityId when it was dispatched while qits-projects was away. Then it goes by its
	// branch, and Item stays empty: a branch is no proof of the item.
	at := placed{ID: line("agentId"), Name: cmp.Or(line("entityId"), line("name"), line("wrapperBranch"), "agent"), Item: line("entityId"), Project: line("projectSlug"), Harness: strings.ToUpper(line("harness")), Platform: true, Session: line("sessionId"),
		Workspace: "ws-" + strconv.FormatInt(row, 10), Running: true, Command: "runs", Activity: line("activity"), Attention: attention(v.At("attention")),
		Awaits: line("waitingOn"), Unheard: v.True("messageUnheard")}
	if v.Text("kind") == "ADHOC" || v.Text("runState") != "RUNNING" || v.Text("phase") != "READY" || row <= 0 || at.ID == "" {
		return at, false
	}
	if title := line("entityTitle"); title != "" {
		at.Work = []string{title}
	}
	at.Created, _ = time.Parse(time.RFC3339, v.Text("createdAt"))
	at.Waiting, _ = time.Parse(time.RFC3339, v.Text("waitingSince"))
	at.Transition = parseTransition(v.At("transition"))
	at.Pushes, at.Waits, at.Heard = pushesOf(v), waitsOf(v), true
	return at, true
}

// direct reads one running agent by id when the list omitted it (for example
// while its phase is still STARTING, or when the caller cannot list all agents).
func (l *local) direct(ctx context.Context, hosts *hosts, id string) (placed, bool, error) {
	at, _, _, ok, err := l.directDetail(ctx, hosts, id)
	return at, ok, err
}

// directDetail reads one agent by id or work item and also reports its raw
// runState and workspaceRowId so callers can produce clear refusal messages.
func (l *local) directDetail(ctx context.Context, hosts *hosts, id string) (placed, string, int64, bool, error) {
	said, err := answer.Get(ctx, l.call.Platform, "workspaces", answer.Path(agentsPath+"/{}", id))
	if err != nil {
		return placed{}, "", 0, false, err
	}
	at, runState, row, ok := directAgentDetail(said)
	if !ok {
		return at, runState, row, false, nil
	}
	if at.Host == "" {
		at.Host = hosts.of(ctx, l.call.Platform, at.Workspace)
	}
	return at, runState, row, true, nil
}

// directAgent accepts any running agent placed in a workspace, regardless of
// phase (including STARTING) or kind (including ADHOC).
func directAgent(v *answer.Value) (placed, bool) {
	at, _, _, ok := directAgentDetail(v)
	return at, ok
}

func directAgentDetail(v *answer.Value) (at placed, runState string, row int64, ok bool) {
	if one := v.At("agent"); one.Object() {
		v = one
	}
	line := func(name string) string { return safetext.Line(v.Text(name)) }
	row = v.Int("workspaceRowId")
	runState = line("runState")
	adhoc := v.Text("kind") == "ADHOC" || v.True("adhoc")
	at = placed{
		ID:        line("agentId"),
		Name:      cmp.Or(line("entityId"), line("name"), line("wrapperBranch"), "agent"),
		Title:     cmp.Or(line("sessionName"), line("displayName")),
		Shown:     line("displayName"),
		Item:      line("entityId"),
		Project:   line("projectSlug"),
		Harness:   strings.ToUpper(line("harness")),
		Admin:     v.True("admin"),
		Platform:  !adhoc,
		Session:   line("sessionId"),
		Workspace: "ws-" + strconv.FormatInt(row, 10),
		Host:      line("host"),
		Running:   runState == "RUNNING",
		Command:   "runs",
		Activity:  line("activity"),
		Attention: attention(v.At("attention")),
		Awaits:    line("waitingOn"),
		Unheard:   v.True("messageUnheard"),
	}
	if runState != "RUNNING" || row <= 0 || at.ID == "" {
		return at, runState, row, false
	}
	if title := line("entityTitle"); title != "" {
		at.Work = []string{title}
	}
	at.Created, _ = time.Parse(time.RFC3339, v.Text("createdAt"))
	at.Waiting, _ = time.Parse(time.RFC3339, v.Text("waitingSince"))
	at.Transition = parseTransition(v.At("transition"))
	at.Pushes, at.Waits, at.Heard = pushesOf(v), waitsOf(v), true
	return at, runState, row, true
}

// attention is why the agent needs a person, or "".
func attention(v *answer.Value) string {
	if v.Null() {
		return ""
	}
	if !v.Object() {
		return safetext.Line(v.String())
	}
	return safetext.Line(cmp.Or(v.Text("detail"), v.Text("message"), v.Text("reason"), v.Text("code"), "needs a person"))
}

// hosts remembers which machine has a workspace. Only one look at a time uses
// it.
type hosts struct {
	at    map[string]string // workspace to the name of its machine, "" when that is not known
	since time.Time
}

const hostsLast = 2 * time.Minute // a workspace seldom moves

func (h *hosts) of(ctx context.Context, p *platform.Platform, workspace string) string {
	if h.at == nil || time.Since(h.since) > hostsLast {
		h.at, h.since = map[string]string{}, time.Now()
	}
	if name, known := h.at[workspace]; known {
		return name
	}
	said, err := answer.Get(ctx, p, "workspaces", answer.Path("/workspaces/api/workspaces/{}", strings.TrimPrefix(workspace, "ws-")))
	if err != nil {
		return ""
	}
	h.at[workspace] = safetext.Line(said.Text("workspace.targetName"))
	return h.at[workspace]
}
