package adhoc

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

// reads is the platform as the lists see it: the work of each agent by its id.
type reads struct {
	cloud   *cloud
	mu      sync.Mutex
	items   map[string][]string // of each agent
	fails   map[string]bool     // its work is not told
	holds   map[string]bool     // its work is told only later
	count   map[string]int
	busy    map[string]int // that wait for an answer now
	most    int            // at once, of the agents that are held
	cut     int            // the caller did not wait
	streams int            // so many were opened
	open    int            // and are now
	news    chan string
}

func (r *reads) do(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f()
}

func (r *reads) of(agent string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count[agent]
}

func (r *reads) opened() (now, ever int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.open, r.streams
}

// watch gives adhoc-one two items and adhoc-two three.
func watch(b *bench) *reads {
	r := &reads{cloud: b.cloud, items: map[string][]string{"agent-one": {"qits-11", "qits-12"}, "agent-two": {"qits-21", "qits-22", "qits-23"}},
		fails: map[string]bool{}, holds: map[string]bool{}, count: map[string]int{}, busy: map[string]int{}, news: make(chan string, 9)}
	b.cloud.first = r.serve
	return r
}

func (r *reads) serve(w http.ResponseWriter, q *http.Request) bool {
	if q.URL.Path == "/events/api/stream" {
		r.do(func() { r.open++; r.streams++ })
		defer r.do(func() { r.open-- })
		w.(http.Flusher).Flush()
		for {
			select {
			case one := <-r.news:
				_, _ = io.WriteString(w, "data: "+one+"\n\n")
				w.(http.Flusher).Flush()
			case <-q.Context().Done():
				return true
			}
		}
	}
	agent := q.URL.Query().Get("assigneeId")
	if rest, ok := strings.CutPrefix(q.URL.Path, "/projects/api/work/"); ok { // the agent of an item
		agent = rest
	} else if q.URL.Path != "/projects/api/work" {
		return false
	}
	r.do(func() {
		r.count[agent]++
		r.busy[agent]++
		n := 0
		for name, now := range r.busy {
			if r.holds[name] {
				n += now
			}
		}
		r.most = max(r.most, n)
	})
	defer r.do(func() { r.busy[agent]-- })
	for held := true; held; time.Sleep(time.Millisecond) {
		if q.Context().Err() != nil {
			r.do(func() { r.cut++ })
			return true
		}
		r.do(func() { held = r.holds[agent] })
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fails[agent] {
		w.WriteHeader(503)
		_, _ = io.WriteString(w, `{"message":"later"}`)
		return true
	}
	if r.items[agent] == nil {
		return false
	}
	all := []any{}
	for _, id := range r.items[agent] {
		all = append(all, map[string]any{"qualifiedId": id, "status": "IMPLEMENTING", "title": "Title of " + id})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"entities": all})
	return true
}

func eventAt(at time.Time, name string, payload map[string]any) map[string]any {
	return map[string]any{"name": name, "occurredAt": at.Format(time.RFC3339Nano), "payload": payload}
}

func (r *reads) tells(name string, payload map[string]any) {
	raw, _ := json.Marshal(eventAt(time.Now().Add(time.Second), name, payload))
	r.news <- string(raw)
}

// settled waits until the stream is open and nobody is read any more.
func (r *reads) settled(t *testing.T) {
	t.Helper()
	before, since := map[string]int{}, time.Now()
	eventually(t, "that all is read", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !maps.Equal(before, r.count) || r.cloud.reading.Load() > 0 {
			before, since = maps.Clone(r.count), time.Now()
		}
		return r.open == 1 && r.count["agent-one"] > 0 && r.count["agent-two"] > 1 && time.Since(since) > 700*time.Millisecond
	})
}

func (r *reads) hold(held bool, agents ...string) {
	r.do(func() {
		for _, agent := range agents {
			r.holds[agent] = held
		}
	})
}

// picks goes to the agent of a line in the list.
func (p *person) picks(t *testing.T, line string) {
	t.Helper()
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("Delete removes it") })
	p.forget()
	p.types(line)
}

func closes(t *testing.T, p *person, done chan error) {
	t.Helper()
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
}

func recordOnDisk(b *bench, name string) (r record) {
	raw, _ := os.ReadFile(filepath.Join(b.home, "state", "qits", "adhoc", "workspaces", "agents", name+".json"))
	_ = json.Unmarshal(raw, &r)
	return r
}

// Criteria 1 and 3: the platform answers nothing after the switch, and the
// heading has the numbers all the same. The stream stays the one it was.
func TestASwitchShowsWhatIsKnown(t *testing.T) {
	var r *reads
	_, p, done := two(t, func(b *bench) { r = watch(b) })
	defer closes(t, p, done)
	r.settled(t)
	if n := r.of("agent-one"); n != 1 {
		t.Error("the hidden one was read", n, "times")
	}
	for _, c := range []struct{ line, agent, name, work string }{{"1", "agent-one", "adhoc-one", "F1 2 work"}, {"2", "agent-two", "adhoc-two", "F1 3 work"}} {
		r.hold(true, "agent-one", "agent-two")
		before := r.of(c.agent)
		p.picks(t, c.line)
		eventually(t, "its work", func() bool { return p.sees(c.work) })
		if p.sees("F1 …") {
			t.Error("it did not show what is known of", c.name)
		}
		eventually(t, "that it is read again", func() bool { return r.of(c.agent) > before })
		r.hold(false, "agent-one", "agent-two")
	}
	r.settled(t)
	if now, ever := r.opened(); now != 1 || ever != 1 {
		t.Error("streams:", now, ever)
	}
}

// Criterion 2.
func TestAnEventReadsOnlyTheAgentItConcerns(t *testing.T) {
	var r *reads
	b, p, done := two(t, func(b *bench) { r = watch(b) })
	defer closes(t, p, done)
	r.settled(t)
	one, other := r.of("agent-one"), r.of("agent-two")
	r.do(func() { r.items["agent-one"] = append(r.items["agent-one"], "qits-13", "qits-14") })
	r.tells("EntityAssigned", map[string]any{"qualifiedId": "qits-13", "assignee": "adhoc-one"})
	r.tells("ReleaseRequestStateChanged", map[string]any{"releaseRequestQualifiedId": "a-rr-1", "branches": []string{"ticket/qits-11"}})
	eventually(t, "the read", func() bool { return r.of("agent-one") > one })
	r.settled(t)
	if r.of("agent-one") != one+1 || r.of("agent-two") != other {
		t.Error("reads:", r.of("agent-one")-one, r.of("agent-two")-other)
	}
	if got := recordOnDisk(b, "adhoc-one").Requests; !slices.Equal(got, []string{"a-rr-1"}) {
		t.Error("its requests:", got)
	}
	if got := recordOnDisk(b, "adhoc-two").Requests; len(got) != 0 {
		t.Error("those of the other one:", got)
	}
	r.hold(true, "agent-one")
	p.picks(t, "1")
	eventually(t, "its new work", func() bool { return p.sees("F1 4 work") })
	if p.sees("F1 2 work") || p.sees("F1 …") {
		t.Error("the heading was old")
	}
	r.hold(false, "agent-one")
}

// Criterion 4.
func TestOnlyTheWorkspaceThatIsShownIsRead(t *testing.T) {
	var r *reads
	_, p, done := two(t, func(b *bench) {
		newFleet(b) // far-1 in another workspace is for qits-9
		r = watch(b)
	})
	defer closes(t, p, done)
	r.settled(t)
	if n := r.of("qits-9") + r.of("far-2") + r.of("far-3"); n != 0 {
		t.Error("reads of other workspaces:", n)
	}
	// A read of the hidden one is under way when the person leaves.
	r.hold(true, "agent-one")
	one := r.of("agent-one")
	r.tells("EntityAssigned", map[string]any{"qualifiedId": "qits-13", "assignee": "adhoc-one"})
	eventually(t, "the read", func() bool { return r.of("agent-one") > one })
	p.types("\x1bOS")
	eventually(t, "the workspaces", func() bool { return p.sees("ws-proof ws-20") })
	p.types("2")
	eventually(t, "the agent there", func() bool { return p.sees("ready-far-1") })
	eventually(t, "the end of the read", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.cut == 1 })
	eventually(t, "a stream of its own", func() bool { now, ever := r.opened(); return now == 1 && ever == 2 })
	eventually(t, "its item", func() bool { return r.of("qits-9") > 0 })
	one, other := r.of("agent-one"), r.of("agent-two")
	r.tells("EntityAssigned", map[string]any{"qualifiedId": "qits-14", "assignee": "adhoc-one"})
	time.Sleep(reloadSoon + time.Second)
	if r.of("agent-one") != one || r.of("agent-two") != other || r.of("far-2")+r.of("far-3") != 0 {
		t.Error("the workspace before is still read")
	}
	// Its lists are gone too.
	r.hold(true, "agent-two")
	p.types("\x1bOS")
	eventually(t, "the workspaces", func() bool { return p.sees("q closes qits") })
	p.forget()
	p.types("1")
	eventually(t, "that nothing is known", func() bool { return p.sees("F1 …") })
	r.hold(false, "agent-one", "agent-two")
}

// Criterion 5.
func TestAFailedReadOfAHiddenAgent(t *testing.T) {
	var r *reads
	_, p, done := two(t, func(b *bench) { r = watch(b) })
	defer closes(t, p, done)
	r.settled(t)
	r.do(func() { r.fails["agent-one"] = true })
	one := r.of("agent-one")
	p.forget()
	r.tells("EntityTransitioned", map[string]any{"entities": []any{map[string]string{"qualifiedId": "qits-11"}}})
	eventually(t, "the read", func() bool { return r.of("agent-one") > one })
	time.Sleep(1500 * time.Millisecond)
	if n := r.of("agent-one"); n != one+1 {
		t.Error("it is asked again and again:", n-one)
	}
	p.types("\x1bOP") // paints the heading anew
	eventually(t, "the heading", func() bool { return p.sees("Title of qits-21") })
	if p.sees("not reachable") {
		t.Error("the heading speaks of another agent")
	}
	p.types("\x1bOP")
	p.picks(t, "1")
	eventually(t, "the work before", func() bool { return p.sees("F1 2 work") })
	eventually(t, "that it fails, now that it is shown", func() bool { return p.sees("not reachable") })
	if p.sees("F1 …") {
		t.Error("the lists are lost")
	}
}

// A few at a time, and those that do not run not at all.
func TestTheFirstReadsOfAWorkspace(t *testing.T) {
	var r *reads
	names := []string{"agent-one", "agent-a", "agent-b", "agent-c", "agent-d"}
	b, p, done := two(t, func(b *bench) {
		r = watch(b)
		r.hold(true, names...)
	})
	defer closes(t, p, done)
	b.cloud.do(func() {
		for _, name := range append(slices.Clone(names[1:]), "agent-off") {
			b.cloud.agents[name] = &placed{ID: name, Name: "adhoc-" + strings.TrimPrefix(name, "agent-"), Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: name != "agent-off", Created: time.Now().Add(time.Hour)}
			b.cloud.commands[name] = "command-" + name
		}
	})
	p.types("\x1bOR") // looks
	eventually(t, "the list", func() bool { return p.sees("adhoc-off") })
	eventually(t, "the first ones", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.most == hiddenAtOnce })
	time.Sleep(700 * time.Millisecond)
	r.hold(false, names...)
	eventually(t, "all of them", func() bool {
		return !slices.ContainsFunc(names, func(name string) bool { return r.of(name) == 0 })
	})
	r.do(func() {
		if r.most != hiddenAtOnce || r.count["agent-off"] != 0 {
			t.Error(r.most, "at once;", r.count)
		}
	})
}

// Each agent has its own newest event. One that starts while the stream runs
// gets from the log what it missed.
func TestEachAgentKnowsWhatItMissed(t *testing.T) {
	var r *reads
	ago := func(minutes int) time.Time { return time.Now().Add(-time.Duration(minutes) * time.Minute) }
	b, p, done := two(t, func(b *bench) {
		r = watch(b)
		r.items["agent-late"] = []string{"qits-31"}
		folder := filepath.Join(b.home, "state", "qits", "adhoc", "workspaces", "agents")
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, seen := range map[string]time.Time{"adhoc-one": ago(60), "adhoc-two": ago(10), "adhoc-late": ago(60)} {
			raw, _ := json.Marshal(record{Name: name, Project: "qits", Seen: seen})
			if err := os.WriteFile(filepath.Join(folder, name+".json"), raw, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		b.cloud.do(func() {
			for i, item := range []string{"qits-31", "qits-21", "qits-11"} { // the newest first
				b.cloud.events = append(b.cloud.events, eventAt(ago(30+i), "ReleaseRequestStateChanged", map[string]any{"releaseRequestQualifiedId": "a-rr-" + item[5:], "branches": []string{"ticket/" + item}}))
			}
		})
	})
	defer closes(t, p, done)
	requests := func(name string) string { return strings.Join(recordOnDisk(b, name).Requests, " ") }
	eventually(t, "the request of the hidden one", func() bool { return requests("adhoc-one") == "a-rr-11" })
	r.settled(t)
	if got := requests("adhoc-two") + requests("adhoc-late"); got != "" || r.of("agent-late") != 0 {
		t.Error(got, r.of("agent-late"))
	}
	b.cloud.do(func() {
		b.cloud.agents["agent-late"] = &placed{ID: "agent-late", Name: "adhoc-late", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now().Add(time.Hour)}
		b.cloud.commands["agent-late"] = "command-late"
	})
	p.types("\x1bOR") // looks
	eventually(t, "the request of the one that came late", func() bool { return requests("adhoc-late") == "a-rr-31" })
	if _, ever := r.opened(); ever != 1 {
		t.Error("streams:", ever)
	}
}

func TestWhenTheListsAreReadAgain(t *testing.T) {
	now := time.Now()
	for i, c := range []struct {
		one           tended
		shown, hidden time.Time
	}{
		{tended{}, time.Time{}, time.Time{}},
		{tended{read: now, spread: time.Second}, now.Add(reloadEvery), now.Add(hiddenEvery + time.Second)},
		{tended{read: now, soon: now.Add(1)}, now.Add(1), now.Add(1)},
		{tended{read: now, fails: 1}, now.Add(reloadEvery), now.Add(reloadEvery)},
		{tended{read: now, fails: 2}, now.Add(reloadEvery), now.Add(2 * reloadEvery)},
		{tended{read: now, fails: 99}, now.Add(reloadEvery), now.Add(hiddenEvery)},
	} {
		if shown, hidden := c.one.next(true), c.one.next(false); !shown.Equal(c.shown) || !hidden.Equal(c.hidden) {
			t.Error(i, shown.Sub(now), hidden.Sub(now))
		}
	}
}

// What comes before the lists is judged with them, and the record of one that
// is behind waits for the log.
func TestAnEventBeforeTheLists(t *testing.T) {
	now, saved := time.Now(), 0
	of := func(n int) event {
		payload, err := answer.Parse(fmt.Appendf(nil, `{"releaseRequestQualifiedId":"a-rr-%d","branches":["ticket/qits-1"]}`, n))
		if err != nil {
			t.Fatal(err)
		}
		return event{"ReleaseRequestStateChanged", now.Add(time.Duration(n) * time.Second), payload}
	}
	one := &tended{at: placed{ID: "x"}, record: &record{Seen: now}, save: func() { saved++ }, behind: true}
	a := &agent{keeper: keeper{agents: map[string]*tended{"x": one}}}
	one.hears(of(0)) // seen before
	one.hears(of(3))
	got := answered{of: one, lists: lists{work: []entry{{id: "qits-1"}}}}
	a.answered(got)
	if !slices.Equal(one.record.Requests, []string{"a-rr-3"}) || !one.record.Seen.Equal(now) || one.soon.IsZero() || saved != 1 {
		t.Errorf("%+v %+v", one, one.record)
	}
	got.missed, got.caught = []event{of(2), of(3)}, true
	a.answered(got)
	if !slices.Equal(one.record.Requests, []string{"a-rr-3", "a-rr-2"}) || !one.record.Seen.Equal(now.Add(3*time.Second)) || one.behind {
		t.Errorf("%+v %+v", one, one.record)
	}
	// The answer for one that is gone is dropped.
	a.keeper.agents = map[string]*tended{"x": {at: placed{ID: "x"}}}
	got.lists.work = nil
	if a.answered(got); len(one.lists.work) != 1 || a.keeper.agents["x"].loaded {
		t.Error("a late answer counts")
	}
}
