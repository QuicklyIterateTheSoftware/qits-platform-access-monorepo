package adhoc

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

// fleet are the platform's agents: a terminal by way of the proxy for each.
type fleet struct {
	mu    sync.Mutex
	typed map[string]string
	sizes []map[string]any
	dials []string
}

func newFleet(b *bench) *fleet {
	f := &fleet{typed: map[string]string{}}
	row := func(id string, workspace int, more map[string]any) map[string]any {
		out := map[string]any{"agentId": id, "workspaceRowId": workspace, "runState": "RUNNING", "phase": "READY", "activity": "BUSY", "state": "ACTIVE",
			"createdAt": "2026-12-23T10:00:00Z", "wrapperBranch": "ticket/qits-9", "branches": []any{map[string]string{"branch": "other/thing"}}}
		for key, value := range more {
			out[key] = value
		}
		b.cloud.commands[id] = "runs"
		return out
	}
	b.cloud.placed = []any{ // the newest first, as the platform does
		row("far-1", 20, map[string]any{"entityId": "qits-9", "entityTitle": "The ninth"}),
		row("far-2", 21, map[string]any{"name": "developer", "attention": map[string]any{"code": "OVERDUE", "reason": "waits for too long"}}),
		row("far-3", 21, map[string]any{"name": "tester", "activity": "IDLE", "waitingOn": "a release", "waits": []any{map[string]any{"subjectKind": "RELEASE_REQUEST", "subjectQualifiedId": "qx-rr-3", "subjectState": "FOLDED", "label": "qx-rr-3 is out"}}}),
		row("starting", 22, map[string]any{"phase": "QUEUED"}),
		row("adhoc", 23, map[string]any{"kind": "ADHOC"}),
		row("gone", 24, map[string]any{"runState": "STOPPED"}),
	}
	b.cloud.proxied = func(agent string, w http.ResponseWriter, r *http.Request) {
		if agent == "far-2" {
			w.WriteHeader(403)
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		f.mu.Lock()
		f.dials = append(f.dials, agent)
		f.mu.Unlock()
		tell(socket, "ready-"+agent+"\r\n❯ ")
		for {
			frame, err := frameOf(r, socket)
			if err != nil {
				return
			}
			f.mu.Lock()
			if text, ok := frame["data"].(string); ok {
				f.typed[agent] += text
				tell(socket, text)
			} else {
				f.sizes = append(f.sizes, frame)
			}
			over := strings.HasSuffix(f.typed[agent], "\x03\x03")
			f.mu.Unlock()
			if over {
				b.cloud.do(func() { delete(b.cloud.commands, agent) })
				_ = socket.Close(websocket.StatusNormalClosure, "")
				return
			}
		}
	}
	return f
}

func (f *fleet) got(agent string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.typed[agent]
}

func (f *fleet) dialled(agent string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.dials, agent)
}

func TestAgentsOnOtherMachines(t *testing.T) {
	b := newBench(t, echo)
	f := newFleet(b)
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent here", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F4 ") })

	p.types("\x1bOS")
	eventually(t, "the workspaces", func() bool {
		return p.sees("ws-7 ◂") && p.sees("ws-proof ws-20") && p.sees("ws-proof ws-21") && p.sees("qits-9 The ninth") && p.sees("needs you")
	})
	if p.sees("ws-22") || p.sees("ws-23") || p.sees("ws-24") {
		t.Error("an agent without a terminal is listed")
	}
	p.types("2")
	eventually(t, "the agent there", func() bool { return p.sees("ready-far-1") && p.sees("F4 ws-proof") })
	p.types("hello")
	eventually(t, "its keys", func() bool { return strings.Contains(f.got("far-1"), "hello") })
	p.types("\x1bOP")
	eventually(t, "its item", func() bool { return p.sees("IMPLEMENTING") })
	f.mu.Lock()
	if len(f.sizes) == 0 || f.sizes[0]["viewer"] != "terminal" {
		t.Error(f.sizes)
	}
	f.mu.Unlock()

	p.types("\x1bOP") // while it is open, no key gets to the agent
	time.Sleep(50 * time.Millisecond)

	// One Ctrl-C interrupts. The second one asks, the third one ends it.
	p.types("\x03")
	eventually(t, "the interrupt", func() bool { return strings.Count(f.got("far-1"), "\x03") == 1 })
	p.types("\x03")
	eventually(t, "the question", func() bool { return p.sees("Ctrl-C again to do so") })
	if n := strings.Count(f.got("far-1"), "\x03"); n != 1 {
		t.Error("it got through", n)
	}
	p.types("\x03")
	eventually(t, "the end", func() bool { return p.sees("qits-9 has ended") })

	// qits stays open. The agent here was never touched.
	p.types("1")
	eventually(t, "the agent here again", func() bool { return b.dials() > 1 })
	time.Sleep(50 * time.Millisecond)
	p.types("\x1bOS")
	time.Sleep(50 * time.Millisecond)
	p.types("q")
	if err := <-done; err != nil || !strings.Contains(b.errs.String(), "adhoc-one keeps running") {
		t.Error(err, b.errs)
	}
	b.cloud.do(func() {
		if !b.cloud.agents["agent-adhoc-one"].Running {
			t.Error("the agent here is stopped")
		}
	})
}

func TestOpenAnyAgent(t *testing.T) {
	b := newBench(t, echo)
	f := newFleet(b)
	open := func(name string) (*person, chan error) {
		p := newPerson(t, b)
		b.line(map[string]any{"agent": name, "project": "qits"})
		done := make(chan error, 1)
		go func() { done <- openAgents(t.Context(), b.call) }()
		return p, done
	}
	// The list first. An agent that refuses this person says so.
	p, done := open("")
	eventually(t, "the list", func() bool { return p.sees("ws-proof ws-21") && p.sees("q closes qits") })
	p.types("2")
	eventually(t, "the refusal", func() bool { return p.sees("403") })
	p.types("\x1b")
	time.Sleep(100 * time.Millisecond)
	p.types("\x1bOR")
	eventually(t, "the agents there", func() bool { return p.sees("tester") && p.sees("waits for too long") })
	if p.sees("new agent") {
		t.Error("only the platform starts agents there")
	}
	p.types("2")
	eventually(t, "the other agent", func() bool { return f.dialled("far-3") && p.sees("ready-far-3") })
	p.types("\x1d")
	if err := <-done; err != nil || !strings.Contains(b.errs.String(), "All agents go on working") {
		t.Error(err, b.errs)
	}

	p, done = open("qits-9")
	eventually(t, "the agent of the item", func() bool { return p.sees("ready-far-1") })
	p.types("/ex\r")
	eventually(t, "the question", func() bool { return p.sees("Enter again to do so") })
	if got := f.got("far-1"); !strings.HasSuffix(got, "/ex") {
		t.Errorf("%q", got)
	}
	p.types("\r")
	eventually(t, "the answer", func() bool { return strings.HasSuffix(f.got("far-1"), "/ex\r") })
	p.types("\x1d")
	if err := <-done; err != nil {
		t.Error(err)
	}
	if _, done = open("qits-404"); true {
		if err := <-done; err == nil || !strings.Contains(err.Error(), "No agent 'qits-404' runs") {
			t.Error(err)
		}
	}
	b.cloud.do(func() { b.cloud.placed = nil }) // refused
	if _, done = open(""); true {
		if err := <-done; err == nil || !strings.Contains(err.Error(), "No agent runs") {
			t.Error(err)
		}
	}
}

func frameOf(r *http.Request, socket *websocket.Conn) (frame map[string]any, err error) {
	_, raw, err := socket.Read(r.Context())
	if err == nil {
		err = json.Unmarshal(raw, &frame)
	}
	return frame, err
}

func TestNewsThatDoesNotFitGetsALine(t *testing.T) {
	h := head{name: "adhoc-one", number: 1, news: "a message that is much too long for the room beside all the tiles"}
	if out := h.render(80, 30); len(out) != 2 || h.height != 2 || !strings.Contains(out[1], "beside all the tiles") {
		t.Errorf("%q", out)
	}
	if out := h.render(200, 30); len(out) != 1 || !strings.Contains(out[0], "beside all the tiles") {
		t.Errorf("%q", out)
	}
}

func TestTheNumbersOfAnOpenListStay(t *testing.T) {
	one := func(id, host string) placed {
		return placed{ID: id, Name: id, Workspace: "ws-" + id, Host: host, Running: true, Platform: true, Command: "runs"}
	}
	a := &agent{crew: &crew{known: map[string]time.Time{}, last: map[string]string{}}}
	said := func() (out []string) {
		for _, e := range a.head.places {
			out = append(out, e.id+" "+e.status)
		}
		return out
	}
	a.gather([]placed{one("b", "m"), one("c", "z")}, true)
	a.head.open = placeTile
	a.gather([]placed{one("a", "a"), one("c", "z")}, true)
	if got := said(); !slices.Equal(got, []string{"1 m ws-b ended", "2 z ws-c waits", "3 a ws-a waits"}) {
		t.Error(got)
	}
	a.enter(t.Context(), 0) // nobody is there any more
	if a.head.open != placeTile {
		t.Error("it went to a workspace that is gone")
	}
	a.head.open = noTile
	a.gather(a.crew.all, true)
	if got := said(); !slices.Equal(got, []string{"1 a ws-a waits", "2 z ws-c waits"}) {
		t.Error(got)
	}
}

// An agent that was dispatched while qits-projects was away has no entityId.
func TestAnAgentWithoutAnItem(t *testing.T) {
	b := newBench(t, nobody)
	newFleet(b)
	b.cloud.placed = []any{map[string]any{"agentId": "far-4", "workspaceRowId": 20, "runState": "RUNNING", "phase": "READY", "workId": "u-u-i-d", "entityId": nil,
		"entityTitle": nil, "wrapperBranch": "ticket/qits-9", "createdAt": "2026-12-23T10:00:00Z",
		"branches": []any{map[string]string{"repositoryName": "service-a", "branch": "ticket/loose"}},
		"waits":    []any{map[string]any{"subjectKind": "RELEASE_REQUEST", "subjectQualifiedId": "qx-rr-3", "label": "qx-rr-3 is out"}}}}
	l := b.local(t)
	l.wide = true
	all, err := l.everyone(t.Context(), &hosts{})
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	at := all[0]
	if at.Name != "ticket/qits-9" || at.Item != "" || at.Project != "" || at.Host != "ws-proof" {
		t.Errorf("%+v", at)
	}
	// The heading is of the project before, and takes nothing of that one for the agent's.
	from, err := l.sourceOf(t.Context(), at, source{p: b.call.Platform, slug: "qits", project: "p", landing: "https://q.eu"})
	if err != nil || !from.unplaced || from.pushed("service-a", "ticket/loose") {
		t.Errorf("%+v %v", from, err)
	}
	a := &agent{source: from, boards: map[string]board{}, head: head{landing: "https://q.eu"}}
	b.cloud.do(func() { b.cloud.calls = nil })
	a.counted(t.Context())
	a.layWaits(at)
	if len(a.head.branches) != 0 || !strings.Contains(a.head.branchNote, "not known") || len(b.cloud.calls) != 0 {
		t.Error(a.head.branches, a.head.branchNote, b.cloud.calls)
	}
	if one := a.head.waits[0]; one.id != "qx-rr-3" || one.page != "" {
		t.Errorf("%+v", one)
	}
	// Nor is it opened as the agent of the item.
	newPerson(t, b)
	b.line(map[string]any{"agent": "qits-9", "project": "qits"})
	if err := openAgents(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "No agent 'qits-9' runs") {
		t.Error(err)
	}
}

// A project's agent has its own project, whatever was shown before.
func TestTheProjectOfAnAgent(t *testing.T) {
	b := newBench(t, nobody)
	l := b.local(t)
	for _, c := range []struct {
		row, project string
		unplaced     bool
	}{
		{`{"name":"developer","projectSlug":"qits"}`, "qits", false},
		{`{"entityId":"qits-9"}`, "qits", false},
		{`{"wrapperBranch":"ticket/qits-9"}`, "other", true},
	} {
		row, _ := answer.Parse([]byte(c.row))
		at, _ := platformAgent(row)
		from, err := l.sourceOf(t.Context(), at, source{slug: "other", project: "p"})
		if err != nil || from.slug != c.project || from.unplaced != c.unplaced {
			t.Errorf("%s: %+v %v", c.row, from, err)
		}
	}
}

// A qits-workspaces of before qits-4911 does not name the machine: the list says so.
func TestAMachineWithoutAName(t *testing.T) {
	b := newBench(t, nobody)
	newFleet(b)
	b.cloud.machine = ""
	l := b.local(t)
	l.wide = true
	h := &hosts{}
	all, err := l.everyone(t.Context(), h)
	if err != nil || len(all) != 3 || all[0].Host != "" {
		t.Fatal(all, err)
	}
	a := &agent{crew: newCrew(t.Context(), l)}
	a.gather(all, false)
	if len(a.head.places) != 2 || !strings.Contains(a.head.places[0].id, "? ws-20") {
		t.Errorf("%+v", a.head.places)
	}
	b.cloud.do(func() {
		if slices.ContainsFunc(b.cloud.calls, func(call string) bool { return strings.Contains(call, "/system/") }) {
			t.Error(b.cloud.calls)
		}
	})
}
