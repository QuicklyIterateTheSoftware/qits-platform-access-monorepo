package adhoc

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// This file is all that knows the API of qits-workspaces for ad-hoc agents
// (qits-4755).

// placed is an ad-hoc agent and where it is.
type placed struct {
	ID         string
	Name       string           // also the assignee of its work items
	Title      string           // what the platform calls it for people, as in the landing app; "" is its name
	Shown      string           // what people see it called, `Ad hoc 1`; "" is its name
	Project    string           // slug
	Harness    string           // coding-agent harness (e.g. CLAUDE, AGY)
	Session    string           // of its harness, "" before the first one
	Workspace  string           // its label, such as ws-18
	Lease      string           // to claim; "" for a stopped workspace
	Host       string           // the machine that runs the workspace
	Running    bool             // from its start until its stop
	Command    string           // of its harness in the daemon, once it runs
	Phase      string           // on the way there
	Problem    string           // why its harness or its workspace did not start
	Activity   string           // of its harness: IDLE, BUSY, WAITING or ENDED
	Unheard    bool             // a message for it was not heard yet, though the person did not block them
	HeldBy     string           // why its daemon holds that message, such as DIALOG
	Asked      bool             // the person asked for its removal, for which it resolves its work (resolve.go)
	AskedAt    time.Time        // when; the platform's clock
	Kept       string           // why it stayed after all
	Transition *agentTransition // harness transition or handover-only decommission, nil when none
	Daemon     string           // the version of its workspace's daemon, "" when none is connected
	Image      string           // the version that a new lease of its workspace gets now
	Outdated   bool             // the daemon is connected, and older than that
	Waiting    time.Time        // since when its harness has nothing to do; zero while it works
	Created    time.Time
	Admin      bool // its token also holds qits:admin-agent; it never changes
	Work       []string
	Used       time.Time
	Pushes     []push // the newest last
	Waits      []wait
	Heard      bool   // the platform told the waits
	Awaits     string // what it waits for, in one line

	// Only of an agent that the platform placed.
	Platform  bool
	Item      string // the work item it is for
	Attention string // why it needs a person
}

// agentTransition is a harness or bearer transition, or handover-only decommission, of an agent.
type agentTransition struct {
	Status             string
	TargetHarness      string
	TargetID           string
	TargetLabel        string
	TargetKind         string
	TargetAdmin        *bool
	RequestedAt        time.Time
	RequestedBy        string
	Reason             string
	Automatic          bool
	Handover           string
	HandoverAt         time.Time
	ReplacementAgentID string
	FailureReason      string
	CompletedAt        time.Time
}

// transitionTarget is one transition target offered by the backend for an agent.
type transitionTarget struct {
	ID          string
	Label       string
	Kind        string // HARNESS or BEARER
	Description string
}

// wanted is a new agent.
type wanted struct {
	Project   string `json:"projectId"`             // its slug
	Name      string `json:"name,omitempty"`        // "" is a made-up one
	Workspace string `json:"workspaceId,omitempty"` // "" is a new one
	Work      string `json:"workId,omitempty"`
	Harness   string `json:"harness,omitempty"`
	Admin     bool   `json:"admin,omitempty"`
}

// harnessOption is one coding-agent harness offered by the backend.
type harnessOption struct {
	ID    string // wire value, such as AGY, CLAUDE
	Label string // display name from the backend, such as Antigravity
}

// quotaWindow is one active usage window for a harness.
type quotaWindow struct {
	Percent   int
	ResetsAt  time.Time // zero when the provider did not report a reset time
	ExpiresAt time.Time // ResetsAt when known, else reportedAt + window duration
}

// harnessQuota holds the active 5-hour and weekly usage windows for one harness.
type harnessQuota struct {
	FiveHour *quotaWindow // nil when unreported or expired
	Weekly   *quotaWindow // nil when unreported or expired
}

// suffix formats the active quota windows at now for display behind a harness name:
// - 5-hour window shows the remaining time until reset as H:MMh (e.g. "4:30h 42%"), falling back to "5H".
// - Weekly window shows lowercase day-of-week when reset is >12h away (e.g. "sun 97%"),
//   or local HH:MM when <=12h away (e.g. "22:30 97%"), falling back to "W".
func (q harnessQuota) suffix(now time.Time) string {
	var parts []string
	if w := q.FiveHour; w != nil && w.ExpiresAt.After(now) {
		label := "5H"
		if !w.ResetsAt.IsZero() {
			mins := max(1, int(math.Round(w.ResetsAt.Sub(now).Minutes())))
			label = fmt.Sprintf("%d:%02dh", mins/60, mins%60)
		}
		parts = append(parts, fmt.Sprintf("%s %d%%", label, w.Percent))
	}
	if w := q.Weekly; w != nil && w.ExpiresAt.After(now) {
		label := "W"
		if !w.ResetsAt.IsZero() {
			localReset := w.ResetsAt.In(now.Location())
			if w.ResetsAt.Sub(now) > 12*time.Hour {
				label = strings.ToLower(localReset.Format("Mon"))
			} else {
				label = localReset.Format("15:04")
			}
		}
		parts = append(parts, fmt.Sprintf("%s %d%%", label, w.Percent))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, " / ") + ")"
}

// title is what people see the agent called.
func (one placed) title() string { return cmp.Or(one.Title, one.Name) }

// called is the agent in a sentence. A command to type has its name.
func (one placed) called() string { return cmp.Or(one.Shown, one.Name) }

// full is called with the name: where a person removes an agent, nothing may be mistaken.
func (one placed) full() string {
	if one.called() == one.Name {
		return one.Name
	}
	return one.called() + " (" + one.Name + ")"
}

// beside is the name that commands take, where the title is another; else "".
func (one placed) beside() string { return besideTitle(one.title(), one.Name) }

// counter is how much of its work an agent has done, in front of its title: `1/3 `.
var counter = regexp.MustCompile(`^\d+/\d+ `)

// besideTitle is name, unless the title behind its counter is just that: `1/3 fox` needs no second fox. The title
// of a work item with that word in it does not name the agent. The landing app has the same rule (nameBesideTitle).
func besideTitle(title, name string) string {
	if title[len(counter.FindString(title)):] == name {
		return ""
	}
	return name
}

// titleCells is how much of a title a list shows: it may hold that of a work item.
const titleCells = 32

// short is the title as a list has room for it, whole where only it has the name.
func (one placed) short() string {
	if one.beside() == "" {
		return one.title()
	}
	return clipped(one.title(), titleCells)
}

// label is the title in a list.
func (one placed) label() string {
	if one.Admin {
		return one.short() + " (admin)"
	}
	return one.short()
}

// workspaces are the calls. An agent is its id or its name.
type workspaces interface {
	// create makes an agent and starts it.
	create(ctx context.Context, new wanted) (placed, error)
	// list has the caller's own agents, the stopped ones too.
	list(ctx context.Context) ([]placed, error)
	get(ctx context.Context, agent string) (placed, error)
	// start makes sure that the agent is to run and that its workspace has a
	// lease to claim. It may be called again at any time.
	start(ctx context.Context, agent string) (placed, error)
	// stop ends the agent's harness while it runs with that command, "" is with
	// any. again: that run is over, and the agent was started again, which goes on;
	// a service of before qits-5470 stops it. Its worktree and its session stay. An
	// agent that is gone is no failure, here and for remove.
	stop(ctx context.Context, agent, command string) (again bool, err error)
	// remove deletes the agent and its worktree. last says that the workspace
	// went with it. Without force it is refused when work would be lost.
	remove(ctx context.Context, agent string, force bool) (last bool, err error)
	// resolve is remove, but an agent that has work to lose is told to resolve
	// that, and the platform removes it then. keep calls that off.
	resolve(ctx context.Context, agent string) (gone, last bool, err error)
	keep(ctx context.Context, agent string) error
	// replace ends the lease of the agent's workspace and begins one on the
	// current image. Every agent of it goes on with its session. The answer
	// has the new lease. Without force it is refused while an agent works.
	replace(ctx context.Context, agent string, force bool) (placed, error)
	// harnesses returns the platform's available coding-agent harnesses, sorted alphabetically.
	harnesses(ctx context.Context) ([]harnessOption, error)
	// quotas returns active 5-hour and weekly usage percentages by upper-case harness ID.
	quotas(ctx context.Context) (map[string]harnessQuota, error)
	// transitionTargets returns the currently valid transition targets for the agent (by id).
	transitionTargets(ctx context.Context, agent string) ([]transitionTarget, error)
	// transition starts a transition to target (or handover-only decommission when target is "").
	transition(ctx context.Context, agent, target, reason string) (*answer.Value, error)
	// cancelTransition cancels a transition that is still in HANDOVER.
	cancelTransition(ctx context.Context, agent string) (*answer.Value, error)
}

// The refusals that the callers know.
const (
	codeStillStopping = "ADHOC_STILL_STOPPING"
	codeLeftoverWork  = "AGENT_HAS_LEFTOVER_WORK"
	codeDaemonCurrent = "ADHOC_DAEMON_CURRENT"
	codeAgentBusy     = "ADHOC_AGENT_BUSY"
	codeBusy          = "AGENT_BUSY"
	codeOtherRun      = "ADHOC_OTHER_RUN"
)

type service struct{ p *platform.Platform }

const adhocPath = "/workspaces/api/adhoc/agents"

func (s service) call(ctx context.Context, method, path string, body any) (*answer.Value, error) {
	return answer.Call(ctx, s.p, platform.Request{App: "workspaces", Method: method, Path: path}, body)
}

func placedOf(v *answer.Value, err error) (placed, error) {
	if err != nil {
		return placed{}, err
	}
	line := func(name string) string { return safetext.Line(v.Text(name)) }
	at := placed{ID: line("agentId"), Name: line("name"), Title: cmp.Or(line("sessionName"), line("displayName")), Shown: line("displayName"), Project: line("projectSlug"), Harness: strings.ToUpper(line("harness")), Session: line("sessionId"), Workspace: line("workspace.workspaceId"),
		Lease: line("workspace.leaseId"), Host: line("workspace.host"), Running: v.Text("runState") == "RUNNING", Command: line("commandId"), Phase: line("phase"), Activity: line("activity"),
		Problem: cmp.Or(line("startRefusal"), line("workspace.runtimeError"))}
	for _, name := range []string{"createdAt", "lastActivityAt"} {
		if when, err := time.Parse(time.RFC3339, v.Text(name)); err == nil {
			at.Used = when
			if name == "createdAt" {
				at.Created = when
			}
		}
	}
	at.Unheard, at.Admin = v.Text("messageUnheard") == "true" && v.Text("messageHeldReason") != "NOTIFICATIONS_BLOCKED", v.True("admin")
	at.HeldBy, at.Asked, at.Kept = line("messageHeldReason"), v.Text("removal.askedAt") != "", line("removal.keptBecause")
	at.AskedAt, _ = time.Parse(time.RFC3339, v.Text("removal.askedAt"))
	at.Transition = parseTransition(v.At("transition"))
	at.Daemon, at.Image, at.Outdated = line("workspace.daemonVersion"), line("workspace.imageVersion"), v.True("workspace.daemonOutdated")
	at.Waiting, _ = time.Parse(time.RFC3339, v.Text("waitingSince"))
	for _, item := range v.Items("workItems") {
		at.Work = append(at.Work, safetext.Line(cmp.Or(item.Text("title"), item.Text("qualifiedId"))))
	}
	if at.ID == "" || !workspaceForm.MatchString(at.Workspace) || !goodName.MatchString(at.Name) {
		return placed{}, failure.Failedf("qits-workspaces answered an ad-hoc agent that this qits cannot use.")
	}
	return at, nil
}

func (s service) create(ctx context.Context, new wanted) (placed, error) {
	return placedOf(s.call(ctx, http.MethodPost, adhocPath, new))
}

func (s service) list(ctx context.Context) ([]placed, error) {
	said, err := s.call(ctx, http.MethodGet, adhocPath, nil)
	var refused *failure.Error
	if isMissing(err) && errors.As(err, &refused) {
		return nil, &failure.Error{
			Message: fmt.Sprintf("This platform has no ad-hoc workspaces yet (%s).", refused.Message),
			Exit:    failure.Failed,
			Status:  refused.Status,
		}
	}
	if err != nil {
		return nil, err
	}
	var out []placed
	for _, one := range said.Items("agents") {
		if at, err := placedOf(one, nil); err == nil {
			out = append(out, at)
		}
	}
	return out, nil
}

func (s service) get(ctx context.Context, agent string) (placed, error) {
	return placedOf(s.call(ctx, http.MethodGet, answer.Path(adhocPath+"/{}", agent), nil))
}

func (s service) start(ctx context.Context, agent string) (placed, error) {
	return placedOf(s.call(ctx, http.MethodPost, answer.Path(adhocPath+"/{}/start", agent), nil))
}

func (s service) stop(ctx context.Context, agent, command string) (again bool, err error) {
	_, err = s.call(ctx, http.MethodPost, answer.Path(adhocPath+"/{}/stop", agent)+answer.Query("command", command), nil)
	if again = codeOf(err) == codeOtherRun; again || isGone(err) {
		return again, nil
	}
	return false, err
}

// isGone: the service itself says that it has no such agent. Any other 404 is
// of something on the way, or of a wrong address. The service has no code for it.
func isGone(err error) bool {
	var refused *failure.Error
	return errors.As(err, &refused) && refused.Status == http.StatusNotFound && strings.Contains(refused.Message, "Ad-hoc agent not found")
}

// isMissing: the service does not know the call.
func isMissing(err error) bool {
	var refused *failure.Error
	return errors.As(err, &refused) && (refused.Status == http.StatusNotFound || refused.Status == http.StatusMethodNotAllowed)
}

func (s service) replace(ctx context.Context, agent string, force bool) (placed, error) {
	path := answer.Path(adhocPath+"/{}/replace", agent)
	if force {
		path += "?force=true"
	}
	return placedOf(s.call(ctx, http.MethodPost, path, nil))
}

func (s service) remove(ctx context.Context, agent string, force bool) (bool, error) {
	path := answer.Path(adhocPath+"/{}", agent)
	if force {
		path += "?force=true"
	}
	said, err := s.call(ctx, http.MethodDelete, path, nil)
	if isGone(err) { // whoever deleted it knows whether the workspace went too
		return false, nil
	}
	return err == nil && said.True("workspaceRemoved"), err
}

func parseTransition(tr *answer.Value) *agentTransition {
	if tr.Null() || tr.Text("status") == "" {
		return nil
	}
	parsed := &agentTransition{
		Status:             safetext.Line(tr.Text("status")),
		TargetHarness:      strings.ToUpper(safetext.Line(tr.Text("targetHarness"))),
		TargetID:           safetext.Line(tr.Text("targetId")),
		TargetLabel:        safetext.Line(tr.Text("targetLabel")),
		TargetKind:         safetext.Line(tr.Text("targetKind")),
		RequestedBy:        safetext.Line(tr.Text("requestedBy")),
		Reason:             safetext.Line(tr.Text("reason")),
		Automatic:          tr.True("automatic"),
		Handover:           tr.Text("handover"),
		ReplacementAgentID: safetext.Line(tr.Text("replacementAgentId")),
		FailureReason:      safetext.Line(tr.Text("failureReason")),
	}
	if !tr.At("targetAdmin").Null() {
		admin := tr.True("targetAdmin")
		parsed.TargetAdmin = &admin
	}
	parsed.RequestedAt, _ = time.Parse(time.RFC3339, tr.Text("requestedAt"))
	parsed.HandoverAt, _ = time.Parse(time.RFC3339, tr.Text("handoverAt"))
	parsed.CompletedAt, _ = time.Parse(time.RFC3339, tr.Text("completedAt"))
	return parsed
}

func (s service) transitionTargetsRaw(ctx context.Context, agent string) (*answer.Value, error) {
	return s.call(ctx, http.MethodGet, answer.Path(agentsPath+"/{}/transition/targets", agent), nil)
}

func parseTransitionTargets(said *answer.Value) []transitionTarget {
	if said == nil || said.Null() {
		return nil
	}
	var out []transitionTarget
	for _, item := range said.Items("targets") {
		id := strings.TrimSpace(safetext.Line(item.Text("id")))
		if id == "" {
			continue
		}
		label := strings.TrimSpace(safetext.Line(item.Text("label")))
		if label == "" {
			label = id
		}
		out = append(out, transitionTarget{
			ID:          id,
			Label:       label,
			Kind:        strings.ToUpper(strings.TrimSpace(safetext.Line(item.Text("kind")))),
			Description: strings.TrimSpace(safetext.Line(item.Text("description"))),
		})
	}
	return out
}

func (s service) transitionTargets(ctx context.Context, agent string) ([]transitionTarget, error) {
	said, err := s.transitionTargetsRaw(ctx, agent)
	if err != nil {
		return nil, err
	}
	return parseTransitionTargets(said), nil
}

func (s service) transition(ctx context.Context, agent, target, reason string) (*answer.Value, error) {
	body := map[string]any{}
	if target != "" {
		body["target"] = target
	}
	if reason != "" {
		body["reason"] = reason
	}
	return s.call(ctx, http.MethodPost, answer.Path(agentsPath+"/{}/transition", agent), body)
}

func (s service) cancelTransition(ctx context.Context, agent string) (*answer.Value, error) {
	return s.call(ctx, http.MethodDelete, answer.Path(agentsPath+"/{}/transition", agent), nil)
}

func (s service) harnesses(ctx context.Context) ([]harnessOption, error) {
	said, err := answer.Get(ctx, s.p, "projects", "/projects/api/agent-capabilities")
	if err != nil {
		return nil, err
	}
	var out []harnessOption
	seen := map[string]bool{}
	for _, item := range said.Items("harnesses") {
		id := strings.ToUpper(strings.TrimSpace(safetext.Line(item.Text("harness"))))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		label := strings.TrimSpace(safetext.Line(item.Text("displayName")))
		if label == "" {
			label = id
		}
		out = append(out, harnessOption{ID: id, Label: label})
	}
	slices.SortFunc(out, func(a, b harnessOption) int {
		if d := strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (s service) quotas(ctx context.Context) (map[string]harnessQuota, error) {
	said, err := s.call(ctx, http.MethodGet, "/workspaces/api/quotas", nil)
	if err != nil {
		return nil, err
	}
	return parseQuotas(said, time.Now()), nil
}

// parseQuotas reads GET /workspaces/api/quotas at now, ignoring expired windows
// and preferring each harness's active group reported in harnesses[].
func parseQuotas(said *answer.Value, now time.Time) map[string]harnessQuota {
	if said == nil || said.Null() {
		return nil
	}
	preferred := map[string]string{}
	for _, h := range said.Items("harnesses") {
		id := strings.ToUpper(strings.TrimSpace(safetext.Line(h.Text("harness"))))
		if id == "" {
			continue
		}
		preferred[id] = strings.ToLower(strings.TrimSpace(safetext.Line(h.Text("group"))))
	}
	type row struct {
		group string
		win   quotaWindow
	}
	byKey := map[string]map[string][]row{} // harness -> window -> active rows
	for _, item := range said.Items("quotas") {
		harness := strings.ToUpper(strings.TrimSpace(safetext.Line(item.Text("harness"))))
		window := strings.ToUpper(strings.TrimSpace(safetext.Line(item.Text("window"))))
		if harness == "" || (window != "FIVE_HOUR" && window != "WEEKLY") {
			continue
		}
		var duration time.Duration
		if window == "FIVE_HOUR" {
			duration = 5 * time.Hour
		} else {
			duration = 7 * 24 * time.Hour
		}
		var resetsAt, expiresAt time.Time
		if resetText := strings.TrimSpace(item.Text("resetsAt")); resetText != "" {
			if parsed, err := time.Parse(time.RFC3339, resetText); err == nil {
				resetsAt, expiresAt = parsed, parsed
			}
		} else if reportedText := strings.TrimSpace(item.Text("reportedAt")); reportedText != "" {
			if reportedAt, err := time.Parse(time.RFC3339, reportedText); err == nil {
				expiresAt = reportedAt.Add(duration)
			}
		}
		if !expiresAt.After(now) {
			continue
		}
		pctFloat, err := strconv.ParseFloat(strings.TrimSpace(item.Text("usedPercent")), 64)
		if err != nil {
			continue
		}
		pct := max(0, min(100, int(math.Round(pctFloat))))
		group := strings.ToLower(strings.TrimSpace(safetext.Line(item.Text("group"))))
		if byKey[harness] == nil {
			byKey[harness] = map[string][]row{}
		}
		byKey[harness][window] = append(byKey[harness][window], row{
			group: group,
			win:   quotaWindow{Percent: pct, ResetsAt: resetsAt, ExpiresAt: expiresAt},
		})
	}
	pick := func(harness string, rows []row) *quotaWindow {
		if len(rows) == 0 {
			return nil
		}
		wantGroup, hasPref := preferred[harness]
		if hasPref {
			for _, r := range rows {
				if r.group == wantGroup {
					w := r.win
					return &w
				}
			}
		}
		// Fall back to ungrouped row if present, else highest active usage.
		for _, r := range rows {
			if r.group == "" {
				w := r.win
				return &w
			}
		}
		best := rows[0].win
		for _, r := range rows[1:] {
			if r.win.Percent > best.Percent {
				best = r.win
			}
		}
		return &best
	}
	out := make(map[string]harnessQuota, len(byKey))
	for harness, windows := range byKey {
		q := harnessQuota{
			FiveHour: pick(harness, windows["FIVE_HOUR"]),
			Weekly:   pick(harness, windows["WEEKLY"]),
		}
		if q.FiveHour != nil || q.Weekly != nil {
			out[harness] = q
		}
	}
	return out
}
