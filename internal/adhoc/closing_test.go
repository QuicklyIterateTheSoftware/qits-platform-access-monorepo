package adhoc

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// What qits says and does after the person closed it (qits-5466).

// held is a platform that keeps an answer back until the test wants it.
type held struct {
	method, end string // of the request's path
	came, goes  chan struct{}
	once        sync.Once
	then        int // the status, 0 for the usual answer
}

func holdBack(b *bench, method, end string, then int) *held {
	h := &held{method: method, end: end, came: make(chan struct{}, 100), goes: make(chan struct{}), then: then}
	b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != h.method || !strings.HasPrefix(r.URL.Path, adhocPath+"/") || !strings.HasSuffix(r.URL.Path, h.end) {
			return false
		}
		h.came <- struct{}{}
		select {
		case <-h.goes:
		case <-r.Context().Done(): // the caller does not wait any more, so it did not happen
			return true
		}
		if h.then != 0 {
			w.WriteHeader(h.then)
		}
		return h.then != 0
	}
	return h
}

func (h *held) answers() { h.once.Do(func() { close(h.goes) }) }

func (h *held) asked(t *testing.T) {
	t.Helper()
	eventually(t, "the call", func() bool { return len(h.came) > 0 })
}

// two starts adhoc-one, then shows adhoc-two in the same workspace. The first
// request decides, so prepare comes before it.
func two(t *testing.T, prepare func(b *bench)) (*bench, *person, chan error) {
	t.Helper()
	b := newBench(t, echo)
	said := &says{}
	b.call.Err, b.errs = said, nil
	prepare(b)
	b.cloud.do(func() {
		b.cloud.agents["agent-one"] = &placed{ID: "agent-one", Name: "adhoc-one", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now().Add(-time.Hour)}
		b.cloud.agents["agent-two"] = &placed{ID: "agent-two", Name: "adhoc-two", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now()}
		b.cloud.leases["lease-1"] = "QUEUED"
		b.cloud.commands["agent-one"], b.cloud.commands["agent-two"] = "command-one", "command-agent-two"
	})
	p := newPerson(t, b)
	b.line(map[string]any{"agent": "adhoc-two"})
	done := make(chan error, 1)
	go func() { done <- restore(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-agent-two") && p.sees("F3 agent 2 of 2") })
	return b, p, done
}

// says is what the terminal shows after the list; a run writes it while the
// test reads.
type says struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *says) Write(raw []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(raw)
}

func (b *bench) said() string {
	s := b.call.Err.(*says)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

func (b *bench) contains(t *testing.T, err error, wants ...string) {
	t.Helper()
	all := b.said()
	if err != nil {
		all += err.Error()
	}
	for _, want := range wants {
		if !strings.Contains(all, want) {
			t.Errorf("%q is not in: %s", want, all)
		}
	}
}

func (b *bench) lacks(t *testing.T, err error, wrongs ...string) {
	t.Helper()
	all := b.said()
	if err != nil {
		all += err.Error()
	}
	for _, wrong := range wrongs {
		if strings.Contains(all, wrong) {
			t.Errorf("%q is in: %s", wrong, all)
		}
	}
}

// answersInTheList opens the question about the agent that is shown, and
// answers it. The next key closes qits.
func answersInTheList(t *testing.T, p *person, key string) {
	t.Helper()
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("adhoc-two ◂") })
	p.types("\x1b[3~")
	eventually(t, "the question", func() bool { return p.sees("Delete adhoc-two with its checkout") && p.sees("s only stop it") })
	p.types(key)
}

const stopTwo = "qits agents adhoc stop adhoc-two"

// The platform does not answer the stop. qits says what it waits for, and a
// signal ends the wait at once.
func TestASignalEndsTheWaitAfterClosing(t *testing.T) {
	for name, one := range map[string]syscall.Signal{"Ctrl-C": syscall.SIGINT, "the end": syscall.SIGTERM, "a closed terminal": syscall.SIGHUP} {
		t.Run(name, func(t *testing.T) {
			var h *held
			b, p, done := two(t, func(b *bench) { h = holdBack(b, "POST", "/stop", 0) })
			defer h.answers()
			p.types("Q")
			h.asked(t)
			eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") })
			p.types("q")
			eventually(t, "what it waits for", func() bool {
				return strings.Contains(b.said(), "qits closes once this is done: the stop of adhoc-two. Ctrl-C closes it now.")
			})
			if len(done) > 0 {
				t.Error("it did not wait")
			}
			_ = syscall.Kill(os.Getpid(), one)
			err := result(t, done) // sooner than the call, which gets no answer before the test ends
			if err == nil || !strings.HasSuffix(err.Error(), "It is not known whether adhoc-two is stopped. The platform may still count it as running. Stop it with: "+stopTwo) {
				t.Error(err)
			}
			b.lacks(t, err, "adhoc-two is stopped. Workspace", "keeps running")
			if n := strings.Count(b.said(), "qits closes once"); n != 1 {
				t.Error("said so often:", n)
			}
		})
	}
}

// The person quits the last agent. That stop is awaited in the same way.
func TestASignalEndsTheWaitForTheLastAgent(t *testing.T) {
	var h *held
	b, p, done := two(t, func(b *bench) { h = holdBack(b, "POST", "/stop", 0) })
	defer h.answers()
	b.cloud.do(func() { b.cloud.agents["agent-one"].Running = false })
	p.forget()
	p.types("\x1bOR") // asks who runs
	eventually(t, "that the other one is stopped", func() bool { return p.sees("stopped") })
	p.types("\x1b")
	time.Sleep(50 * time.Millisecond) // else both keys are one
	p.types("Q")
	h.asked(t)
	eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "the stop of adhoc-two") })
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	err := result(t, done)
	b.contains(t, err, "It is not known whether adhoc-two is stopped")
	b.lacks(t, err, "was the last agent")
}

func TestAFailedStopIsNotSaidToBeDone(t *testing.T) {
	var h *held
	b, p, done := two(t, func(b *bench) { h = holdBack(b, "POST", "/stop", 503); h.answers() })
	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") })
	p.types("q")
	err := result(t, done)
	b.contains(t, err, "The stop of adhoc-two failed", "HTTP 503", "may still count it as running", stopTwo)
	b.lacks(t, err, "adhoc-two is stopped", "keeps running")
}

// The stop failed, but the platform has seen the end by itself since.
func TestAFailedStopThatHappened(t *testing.T) {
	b, p, done := two(t, func(b *bench) {
		b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/stop") {
				return false
			}
			b.cloud.do(func() { b.cloud.agents["agent-two"].Running = false })
			w.WriteHeader(503)
			return true
		}
	})
	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") })
	p.types("q")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "adhoc-two is stopped. Workspace ws-7 goes on with its other agents.")
}

// The person says yes in the list and closes qits before the platform answers.
func TestAnAnswerInTheListOutlivesQits(t *testing.T) {
	for name, c := range map[string]struct {
		key, method, end string
		status           int
		leftover         bool
		wants, lacks     []string
		there, runs      bool
	}{
		"stop":        {"s", "POST", "/stop", 0, false, []string{"adhoc-two is stopped. Workspace ws-7 goes on with its other agents."}, []string{"keeps running"}, true, false},
		"failed stop": {"s", "POST", "/stop", 503, false, []string{"The stop of adhoc-two failed", stopTwo}, []string{"adhoc-two is stopped", "keeps running"}, true, true},
		"delete":      {"y", "DELETE", "agent-two", 0, false, []string{"adhoc-two is deleted.", "All agents go on working"}, []string{"keeps running", "restore"}, false, false},
		"refused":     {"y", "DELETE", "agent-two", 0, true, []string{"adhoc-two is not deleted: it has work that is not pushed.", "qits agents adhoc remove adhoc-two --force", "adhoc-two keeps running"}, []string{"is deleted."}, true, true},
		"failed":      {"y", "DELETE", "agent-two", 503, false, []string{"The deletion of adhoc-two failed", "adhoc-two keeps running"}, []string{"is deleted"}, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			var h *held
			b, p, done := two(t, func(b *bench) { h = holdBack(b, c.method, c.end, c.status); b.cloud.leftover = c.leftover })
			defer h.answers()
			answersInTheList(t, p, c.key)
			h.asked(t)
			p.types("\x1d")
			eventually(t, "that the list is gone", func() bool { return strings.Contains(b.said(), "qits closes once this is done") })
			h.answers()
			err := result(t, done)
			b.contains(t, err, c.wants...)
			b.lacks(t, err, c.lacks...)
			if failed := c.status != 0 || c.leftover; failed != (err != nil) {
				t.Error("the end:", err)
			}
			if there, runs := b.there("agent-two"); there != c.there || runs != c.runs {
				t.Error("there, runs:", there, runs)
			}
			if len(h.came) != 1 {
				t.Error("calls:", len(h.came))
			}
		})
	}
}

// The last agent is deleted while qits closes: nothing of its workspace stays.
func TestTheLastDeletionOutlivesQits(t *testing.T) {
	var h *held
	b, p, done := two(t, func(b *bench) { h = holdBack(b, "DELETE", "agent-two", 0) })
	defer h.answers()
	b.cloud.do(func() { delete(b.cloud.agents, "agent-one") })
	p.types("\x1bOR") // asks who runs
	eventually(t, "that it is the only one", func() bool { return p.sees("1 adhoc-two ◂") })
	p.types("\x1b")
	time.Sleep(50 * time.Millisecond) // else both keys are one
	p.forget()
	answersInTheList(t, p, "y")
	h.asked(t)
	p.types("\x1d")
	eventually(t, "that the list is gone", func() bool { return strings.Contains(b.said(), "the deletion of adhoc-two") })
	h.answers()
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "adhoc-two is deleted.", "Closed. No agent runs any more.")
	if b.docker.box("qits-adhoc-ws-7") != nil {
		t.Error("the container stays")
	}
	b.docker.do(func() {
		if len(b.docker.volumes) != 0 {
			t.Error("volumes stay", len(b.docker.volumes))
		}
	})
}

func TestASignalEndsTheWaitForADeletion(t *testing.T) {
	var h *held
	b, p, done := two(t, func(b *bench) { h = holdBack(b, "DELETE", "agent-two", 0) })
	defer h.answers()
	answersInTheList(t, p, "y")
	h.asked(t)
	p.types("\x1d")
	eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "the deletion of adhoc-two") })
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	err := result(t, done)
	b.contains(t, err, "It is not known whether adhoc-two is deleted", "qits agents adhoc list")
	b.lacks(t, err, "keeps running")
}

// The other agent stops just before the person closes qits: nobody runs any
// more, and the container goes.
func TestTheOtherAgentStoppedMeanwhile(t *testing.T) {
	stops := make(chan struct{}, 1)
	b, p, done := two(t, func(b *bench) {
		b.cloud.first = func(_ http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "agent-two/stop") {
				stops <- struct{}{}
			}
			return false
		}
	})
	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") })
	eventually(t, "the stop", func() bool { return len(stops) > 0 })
	b.cloud.do(func() { b.cloud.agents["agent-one"].Running = false })
	p.types("q")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "adhoc-two was the last agent of workspace ws-7, so its container is stopped.")
	b.lacks(t, nil, "keeps running", "goes on with its other agents")
	if b.docker.box("qits-adhoc-ws-7") != nil || b.cloud.state("lease-1") != stateExited {
		t.Error("the container stays")
	}
}

// Somebody stops the agent that is shown, and its terminal does not know yet.
func TestTheShownAgentStoppedMeanwhile(t *testing.T) {
	b, p, done := two(t, func(*bench) {})
	b.cloud.do(func() { b.cloud.agents["agent-two"].Running = false })
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "adhoc-two is stopped. Workspace ws-7 goes on with its other agents.")
	b.lacks(t, nil, "keeps running")
}

// The old background process takes its time to end. A signal does not leave the
// workspace without one: the new one starts at once.
func TestASignalHurriesTheNewHolder(t *testing.T) {
	b := newBench(t, nobody)
	b.call.Err = &says{}
	w := b.workspace(t, "ws-7", "lease-1")
	old := holder(t, otherQits(t), w.file(".background.lock"), "agents", "adhoc", "hold", "ws-7", "lease-1", "deaf")
	spawned := make(chan string, 9)
	b.call.Spawn = func(words ...string) { spawned <- strings.Join(words, " ") }
	before := waitEnding
	waitEnding = time.Hour // the test ends sooner only with the signal
	defer func() { waitEnding = before }()
	c := newCrew(t.Context(), b.local(t))
	c.keeps(w)
	p := &closer{local: c.l, a: &agent{call: b.call, crew: c}, came: make(chan os.Signal, 1)}
	settled := make(chan error, 1)
	go func() { p.settle(); settled <- nil }()
	eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "the new background process of workspace ws-7") })
	if len(spawned) > 0 {
		t.Error("the old one runs, and a new one starts")
	}
	p.came <- syscall.SIGINT
	_ = result(t, settled)
	if len(spawned) != 1 || <-spawned != "agents adhoc hold ws-7 lease-1" || len(p.bad) != 0 {
		t.Error("started:", len(spawned), p.bad)
	}
	if pid, err := private.Holder(w.file(".background.lock")); err != nil || pid != old.Process.Pid {
		t.Error(pid, err)
	}
}

// A call that never ends has a limit after closing, and its end says nothing of
// what happened.
func TestAStopHasALimitAfterClosing(t *testing.T) {
	before := closing
	closing = 50 * time.Millisecond
	defer func() { closing = before }()
	b := newBench(t, nobody)
	h := holdBack(b, "POST", "/stop", 0)
	defer h.answers()
	ctx, closes := context.WithCancel(t.Context())
	c := newCrew(ctx, b.local(t))
	c.tellEnd(ctx, placed{ID: "a", Name: "adhoc-a"})
	h.asked(t)
	closes()
	over := done(c.calls.Wait)
	eventually(t, "the limit", func() bool {
		select {
		case <-over:
			return true
		default:
			return false
		}
	})
	if left := c.under(); !slices.Equal([]string{left[0].unknown()}, []string{errand{placed{Name: "adhoc-a"}, stopping}.unknown()}) || len(c.stops) != 0 {
		t.Error(left, c.stops)
	}
}
