package adhoc

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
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
		b.cloud.runs["agent-one"], b.cloud.runs["agent-two"] = 1, 1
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

// The platform does not answer the stop. qits says what it waits for, and Ctrl-C
// ends the wait at once.
func TestCtrlCEndsTheWaitAfterClosing(t *testing.T) {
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
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	err := result(t, done) // sooner than the call, which gets no answer before the test ends
	if err == nil || !strings.HasSuffix(err.Error(), "It is not known whether adhoc-two is stopped. The platform may still count it as running. Stop it with: "+stopTwo) {
		t.Error(err)
	}
	b.lacks(t, err, "adhoc-two is stopped. Workspace", "keeps running")
	if n := strings.Count(b.said(), "qits closes once"); n != 1 {
		t.Error("said so often:", n)
	}
}

// A closed terminal and the end of the session let the calls go on, whether they
// come before qits closes or while it waits, and also the second time.
func TestOtherSignalsLetTheCallsGoOn(t *testing.T) {
	for name, one := range map[string]syscall.Signal{"the end": syscall.SIGTERM, "a closed terminal": syscall.SIGHUP} {
		for _, closed := range []bool{true, false} {
			t.Run(fmt.Sprint(name, ", closed before ", closed), func(t *testing.T) {
				var h *held
				b, p, done := two(t, func(b *bench) { h = holdBack(b, "DELETE", "agent-two", 0) })
				defer h.answers()
				answersInTheList(t, p, "y")
				h.asked(t)
				if closed {
					p.types("\x1d")
					eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "the deletion of adhoc-two") })
				}
				for range 2 {
					_ = syscall.Kill(os.Getpid(), one)
					time.Sleep(50 * time.Millisecond)
				}
				if len(done) > 0 {
					t.Error("it did not wait")
				}
				h.answers()
				if err := result(t, done); err != nil {
					t.Error(err)
				}
				b.contains(t, nil, "adhoc-two is deleted.")
				b.lacks(t, nil, "not known")
				if there, _ := b.there("agent-two"); there {
					t.Error("it is not deleted")
				}
			})
		}
	}
}

// The terminal and what reads the messages are gone. Only a program of its own
// can show it: Go ends one that writes to a closed pipe as its stderr.
func TestAGoneOutputDoesNotEndTheCalls(t *testing.T) {
	if os.Getenv("GONE_OUTPUT") == "" {
		program := exec.Command(os.Args[0], "-test.run=^TestAGoneOutputDoesNotEndTheCalls$")
		program.Env = append(os.Environ(), "GONE_OUTPUT=yes")
		read, write, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		read.Close()
		defer write.Close()
		program.Stderr = write
		if out, err := program.Output(); err != nil || !strings.Contains(string(out), "PASS") {
			t.Errorf("%v %s", err, out)
		}
		return
	}
	var h *held
	b, p, done := two(t, func(b *bench) {
		h = holdBack(b, "POST", "/stop", 0)
		b.call.Err = afterwards{b}
	})
	defer h.answers()
	p.types("Q")
	h.asked(t)
	p.types("q")
	time.Sleep(1200 * time.Millisecond) // it says what it waits for
	_ = syscall.Kill(os.Getpid(), syscall.SIGHUP)
	h.answers()
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	if _, runs := b.there("agent-two"); runs {
		t.Error("it is not stopped")
	}
}

// afterwards writes to stderr what is said once the agent has ended.
type afterwards struct{ b *bench }

func (a afterwards) Write(raw []byte) (int, error) {
	if !strings.Contains(string(raw), "qits closes once") && !strings.Contains(string(raw), "adhoc-two is stopped") {
		return len(raw), nil
	}
	return os.Stderr.Write(raw)
}

// alone stops the other agent, and waits until the list of adhoc-two shows it.
func alone(t *testing.T, b *bench, p *person) {
	t.Helper()
	b.cloud.do(func() { b.cloud.agents["agent-one"].Running = false })
	p.forget()
	p.types("\x1bOR") // asks who runs
	eventually(t, "that the other one is stopped", func() bool { return p.sees("stopped") })
	p.types("\x1b")
	time.Sleep(50 * time.Millisecond) // else both keys are one
}

// The first stop fails, and the one that the person asks for in the list works.
func TestAStopThatWorksAtTheSecondTry(t *testing.T) {
	for _, last := range []bool{true, false} {
		t.Run(fmt.Sprint("the last agent ", last), func(t *testing.T) {
			var n atomic.Int32
			b, p, done := two(t, func(b *bench) {
				b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
					if !strings.HasSuffix(r.URL.Path, "agent-two/stop") || n.Add(1) > 1 {
						return false
					}
					w.WriteHeader(503)
					return true
				}
			})
			p.types("Q")
			eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") && n.Load() == 1 })
			if last {
				b.cloud.do(func() { b.cloud.agents["agent-one"].Running = false })
			}
			p.types("\x1b[B")
			time.Sleep(50 * time.Millisecond)
			p.types("\x1b[3~")
			eventually(t, "the question", func() bool { return p.sees("Delete adhoc-two with") && p.sees("s only stop it") })
			p.types("s")
			eventually(t, "the stop", func() bool { _, runs := b.there("agent-two"); return !runs })
			time.Sleep(50 * time.Millisecond)
			if len(done) == 0 {
				p.types("q\x1d")
			}
			if err := result(t, done); err != nil {
				t.Error(err)
			}
			b.lacks(t, nil, "failed", "keeps running")
			if last {
				b.contains(t, nil, "so its container is stopped")
			}
			if stopped := b.docker.box("qits-adhoc-ws-7") == nil; stopped != last || n.Load() != 2 {
				t.Error("the container is stopped:", stopped, "stops:", n.Load())
			}
		})
	}
}

// The service says that the agent is gone. A 404 of anything else says nothing.
func TestAnAgentThatIsGone(t *testing.T) {
	b := newBench(t, nobody)
	all := b.local(t).all
	if _, err := all.stop(t.Context(), "gone", ""); err != nil {
		t.Error(err)
	}
	if last, err := all.remove(t.Context(), "gone", false); last || err != nil {
		t.Error(last, err)
	}
	b.cloud.first = func(w http.ResponseWriter, _ *http.Request) bool {
		http.NotFound(w, nil)
		return true
	}
	if _, err := all.stop(t.Context(), "gone", ""); err == nil {
		t.Error("a stop that nobody took")
	}
	if _, err := all.remove(t.Context(), "gone", false); err == nil {
		t.Error("a deletion that nobody took")
	}
}

// The first stop is answered only after the agent was started again.
func TestALateStopSaysNothingOfTheNextRun(t *testing.T) {
	for name, inTheList := range map[string]bool{"of the end": false, "in the list": true} {
		t.Run(name, func(t *testing.T) {
			var n atomic.Int32
			goes := make(chan struct{})
			var once sync.Once
			late := func() { once.Do(func() { close(goes) }) }
			defer late()
			b, p, done := two(t, func(b *bench) {
				b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
					if !strings.HasSuffix(r.URL.Path, "agent-two/stop") || n.Add(1) > 1 {
						return false
					}
					b.cloud.do(func() { b.cloud.agents["agent-two"].Running = false; delete(b.cloud.commands, "agent-two") })
					<-goes
					_, _ = w.Write([]byte("{}"))
					return true
				}
			})
			if inTheList {
				alone(t, b, p)
				p.forget()
				answersInTheList(t, p, "s")
				eventually(t, "the stop", func() bool { return n.Load() == 1 })
				p.types("1") // starts it, so that adhoc-two is not the one that is shown
				eventually(t, "the other one", func() bool { return p.sees("F3 agent 1 of 2") })
				p.forget()
				p.types("\x1bOR")
				eventually(t, "that it is stopped", func() bool { return p.sees("stopped") })
			} else {
				p.types("Q")
				eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") && n.Load() == 1 })
				p.types("\x1bOR") // closes the list
				time.Sleep(50 * time.Millisecond)
				p.types("\x1bOR") // asks who runs
				eventually(t, "that it is stopped", func() bool { return p.sees("stopped") })
			}
			before := b.dials()
			p.types("2")
			eventually(t, "the next run", func() bool { return b.dials() > before })
			eventually(t, "its heading", func() bool { return p.sees("F3 agent 2 of 2") })
			b.cloud.do(func() { b.cloud.agents["agent-one"].Running = false })
			late()
			time.Sleep(100 * time.Millisecond)
			if len(done) > 0 {
				t.Fatal("qits closed", <-done)
			}
			if inTheList {
				p.types("\x1d")
				if err := result(t, done); err != nil {
					t.Error(err)
				}
				b.contains(t, nil, "Detached: adhoc-two keeps running")
				if _, runs := b.there("agent-two"); !runs || n.Load() != 1 {
					t.Error("it is stopped", n.Load())
				}
				return
			}
			alone(t, b, p)
			p.types("Q")
			if err := result(t, done); err != nil {
				t.Error(err)
			}
			if _, runs := b.there("agent-two"); runs || n.Load() != 2 {
				t.Error("it is not stopped, stops:", n.Load())
			}
			b.contains(t, nil, "so its container is stopped")
		})
	}
}

// The person has only looked at the agent again, so the stop is still of this run.
func TestAStopIsKeptWhenTheAgentIsShownAgain(t *testing.T) {
	var h *held
	b, p, done := two(t, func(b *bench) { h = holdBack(b, "POST", "/stop", 0) })
	defer h.answers()
	answersInTheList(t, p, "s")
	h.asked(t)
	p.types("1")
	eventually(t, "the other one", func() bool { return p.sees("F3 agent 1 of 2") })
	p.forget()
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("adhoc-one ◂") })
	p.types("2")
	eventually(t, "the agent again", func() bool { return p.sees("F3 agent 2 of 2") })
	p.types("\x1d")
	eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "the stop of adhoc-two") })
	h.answers()
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "adhoc-two is stopped. Workspace ws-7 goes on with its other agents.")
	b.lacks(t, nil, "keeps running")
}

// Docker refuses, so the container runs on.
func TestAContainerThatDockerDoesNotStop(t *testing.T) {
	b, p, done := two(t, func(*bench) {})
	alone(t, b, p)
	b.docker.do(func() {
		b.docker.refuse["POST /containers/"], b.docker.refuse["DELETE /containers/"] = "busy", "busy"
	})
	p.types("Q")
	err := result(t, done)
	b.contains(t, err, "It is not known whether the container of workspace ws-7 is stopped too.")
	b.lacks(t, err, "so its container is stopped")
	if err == nil {
		t.Error("no failure")
	}
}

// The person quits the last agent. That stop is awaited in the same way.
func TestASignalEndsTheWaitForTheLastAgent(t *testing.T) {
	var h *held
	b, p, done := two(t, func(b *bench) { h = holdBack(b, "POST", "/stop", 0) })
	defer h.answers()
	alone(t, b, p)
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
	over := make(chan error, 1)
	go func() { c.calls.Wait(); over <- nil }()
	_ = result(t, over)
	if left := c.under(); len(left) != 1 || left[0].over || !strings.HasPrefix(left[0].bad(), "It is not known whether adhoc-a is stopped.") {
		t.Error(left)
	}
}

// The container is stopped only when the platform has just said, in the list of
// the person's own agents, that nobody runs in it. The list of the platform's
// agents says nothing of that, whatever its answer.
func TestTheContainerIsStoppedOnlyOnProof(t *testing.T) {
	for _, own := range []int{200, 503} {
		for _, others := range []int{200, 503} {
			for _, runs := range []bool{true, false} {
				t.Run(fmt.Sprint("own ", own, " platform ", others, " another runs ", runs), func(t *testing.T) {
					var closes, stopped atomic.Bool
					b, p, done := two(t, func(b *bench) {
						b.cloud.placed = []any{}
						b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
							status := map[string]int{adhocPath: own, agentsPath: others}[r.URL.Path]
							if !closes.Load() || r.Method != "GET" || status != 503 {
								return false
							}
							w.WriteHeader(503)
							return true
						}
					})
					p.types("Q")
					eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") })
					eventually(t, "the stop", func() bool { _, runs := b.there("agent-two"); return !runs })
					ended := b.docker.ended
					b.docker.do(func() {
						b.docker.ended = func() {
							stopped.Store(true)
							b.cloud.do(func() {
								calls := slices.DeleteFunc(slices.Clone(b.cloud.calls), func(one string) bool { return !strings.Contains(one, "/agents") }) // else of the process that holds the workspace
								if last := calls[len(calls)-1]; last != "GET "+adhocPath {
									t.Error("asked before the stop:", last)
								}
							})
							ended()
						}
					})
					b.cloud.do(func() { b.cloud.agents["agent-one"].Running = runs })
					closes.Store(true)
					p.types("q")
					err := result(t, done)
					if want := own == 200 && !runs; stopped.Load() != want || (b.docker.box("qits-adhoc-ws-7") == nil) != want {
						t.Error("the container is stopped:", stopped.Load())
					}
					switch {
					case own != 200:
						b.contains(t, err, "adhoc-two is stopped. Whether another agent runs in workspace ws-7 is not known, so its container goes on: ")
						if err == nil {
							t.Error("no failure")
						}
					case err != nil:
						t.Error(err)
					case runs:
						b.contains(t, err, "adhoc-two is stopped. Workspace ws-7 goes on with its other agents.")
					default:
						b.contains(t, err, "adhoc-two was the last agent of workspace ws-7")
					}
				})
			}
			t.Run(fmt.Sprint("detached, own ", own, " platform ", others), func(t *testing.T) {
				var closes atomic.Bool
				b, p, done := two(t, func(b *bench) {
					b.cloud.placed = []any{}
					b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
						status := map[string]int{adhocPath: own, agentsPath: others}[r.URL.Path]
						if closes.Load() && status == 503 {
							w.WriteHeader(503)
						}
						return closes.Load() && status == 503
					}
				})
				closes.Store(true)
				p.types("\x1d")
				if err := result(t, done); err != nil {
					t.Error(err)
				}
				b.contains(t, nil, "Detached: adhoc-two keeps running in workspace ws-7.")
				b.lacks(t, nil, "deleted", "stopped")
				if _, runs := b.there("agent-two"); !runs || b.docker.box("qits-adhoc-ws-7") == nil {
					t.Error("it is stopped")
				}
			})
		}
	}
}

// The person ends the wait for the list: then nobody knows who runs.
func TestASignalEndsTheWaitForTheList(t *testing.T) {
	var closes atomic.Bool
	b, p, done := two(t, func(b *bench) {
		b.cloud.first = func(_ http.ResponseWriter, r *http.Request) bool {
			if !closes.Load() || r.URL.Path != adhocPath {
				return false
			}
			<-r.Context().Done()
			return true
		}
	})
	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") })
	b.cloud.do(func() { b.cloud.agents["agent-one"].Running = false })
	closes.Store(true)
	p.types("q")
	eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "the list of the agents that run. Ctrl-C") })
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	err := result(t, done)
	b.contains(t, err, "is not known, so its container goes on.")
	if err == nil || b.docker.box("qits-adhoc-ws-7") == nil {
		t.Error("the container is stopped", err)
	}
}

// Another terminal has started the agent again since it ended in this one.
func TestTheEndedAgentRunsAgain(t *testing.T) {
	b, p, done := two(t, func(*bench) {})
	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") })
	eventually(t, "the stop", func() bool { _, runs := b.there("agent-two"); return !runs })
	b.cloud.do(func() { b.cloud.agents["agent-one"].Running, b.cloud.agents["agent-two"].Running = false, true })
	p.types("q")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "adhoc-two runs again, so workspace ws-7 goes on.")
	if b.docker.box("qits-adhoc-ws-7") == nil {
		t.Error("the container is stopped")
	}
}

// An agent by way of the platform has ended, and the platform does not know yet.
// That is nothing that the person can mend.
func TestAnAgentOfThePlatformHasEnded(t *testing.T) {
	b := newBench(t, nobody)
	b.call.Err, b.errs = &says{}, nil
	newFleet(b)
	p := newPerson(t, b)
	b.line(map[string]any{"agent": "qits-9", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- openAgents(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-far-1") })
	p.types("\x03")
	time.Sleep(50 * time.Millisecond)
	p.types("\x03")
	eventually(t, "the question", func() bool { return p.sees("Ctrl-C again to do so") })
	p.types("\x03")
	eventually(t, "that it has ended", func() bool { return p.sees("has ended") })
	p.types("q")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "Closed. All agents go on working.")
	b.lacks(t, nil, "not known", "adhoc stop")
}

// A signal reaches the terminal and its caller one after the other. Whichever is
// the first, it is no /exit: the agent goes on (qits-5466).
func TestASignalIsNoExit(t *testing.T) {
	for name, showFirst := range map[string]bool{"the terminal first": true, "its caller first": false} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, echo)
			b.call.Err, b.errs = &says{}, nil
			p, l := newPerson(t, b), b.local(t)
			b.line(map[string]any{})
			b.cloud.do(func() {
				for i, name := range []string{"one", "two"} {
					b.cloud.agents["agent-"+name] = &placed{ID: "agent-" + name, Name: "adhoc-" + name, Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now().Add(time.Duration(i) * time.Second)}
					b.cloud.commands["agent-"+name] = "command-" + name
				}
			})
			w := b.workspace(t, "ws-7", "lease-1")
			if err := w.up(t.Context(), b.call, 0); err != nil {
				t.Fatal(err)
			}
			at, err := l.all.get(t.Context(), "agent-two")
			if err != nil {
				t.Fatal(err)
			}
			from, err := prepare(t.Context(), b.call, at.Name, at.Project)
			if err != nil {
				t.Fatal(err)
			}
			caller, ends := context.WithCancel(t.Context())
			defer ends()
			a := &agent{call: b.call, in: p.theirs, out: p.theirs, width: 100, height: 30, head: head{number: 1}, crew: newCrew(caller, l)}
			a.crew.entered = at.Workspace
			a.turn(opened{at: at, site: w, source: from})
			over := make(chan error, 1)
			go func() { over <- l.run(caller, t.Context(), func() {}, a) }()
			eventually(t, "the agent", func() bool { return p.sees("ready-command-two") && p.sees("F3 agent 2 of 2") })
			if showFirst {
				_ = syscall.Kill(os.Getpid(), syscall.SIGHUP) // caller hears of it only with its own handler
			} else {
				ends()
			}
			if err := result(t, over); err != nil {
				t.Error(err)
			}
			b.contains(t, nil, "Detached: adhoc-two keeps running")
			if _, runs := b.there("agent-two"); !runs {
				t.Error("the agent is stopped")
			}
		})
	}
}

// closer is qits after the terminal of adhoc-two, in a workspace without a
// container.
func (b *bench) closer(t *testing.T) *closer {
	b.call.Err = &says{}
	b.cloud.do(func() {
		b.cloud.agents["agent-two"] = &placed{ID: "agent-two", Name: "adhoc-two", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: true}
		b.cloud.agents["agent-one"] = &placed{ID: "agent-one", Name: "adhoc-one", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: true}
	})
	l := b.local(t)
	c := newCrew(t.Context(), l)
	c.w, c.term = b.workspace(t, "ws-7", "lease-1"), &remote{}
	c.at = placed{ID: "agent-two", Name: "adhoc-two", Workspace: "ws-7"}
	return &closer{local: l, a: &agent{call: b.call, crew: c}, came: make(chan os.Signal, 1)}
}

// The harness ended while the person was deleting its agent, and the deletion
// failed: the platform hears of the end after all.
func TestAFailedDeletionOfAnEndedAgent(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	p.a.crew.over = true
	p.a.crew.goesOn(t.Context(), p.a.crew.at, deleting, func(context.Context, *errand) error {
		p.a.crew.partings <- parted{of: p.a.crew.at, err: errGone}
		return nil
	})
	if err := p.closed(t.Context(), true); err != nil {
		t.Error(err)
	}
	if _, runs := b.there("agent-two"); runs {
		t.Error("the platform thinks that it runs")
	}
	b.contains(t, nil, "adhoc-two is stopped. Workspace ws-7 goes on with its other agents.")
	if len(p.bad) != 1 || !strings.HasPrefix(p.bad[0], "The deletion of adhoc-two failed") {
		t.Error(p.bad)
	}
}

// Nobody writes down why the container is gone. qits says that it looks.
func TestASignalEndsTheLookForTheReason(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	p.a.crew.term = &remote{failure: errGone}
	over := make(chan error, 1)
	go func() { over <- p.closed(t.Context(), false) }()
	eventually(t, "what it waits for", func() bool {
		return strings.Contains(b.said(), "qits closes once this is done: finding out why workspace ws-7 ended. Ctrl-C closes it now.")
	})
	p.came <- syscall.SIGINT
	if err := result(t, over); err == nil || err.Error() != "Workspace ws-7 ended: its container is gone." {
		t.Error(err)
	}
	if _, runs := b.there("agent-two"); !runs {
		t.Error("the agent is stopped")
	}
}

// Half an update would leave the workspace without a container.
func TestASignalDoesNotEndAnUpdate(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	p.a.crew.updates.Add(1)
	over := make(chan error, 1)
	go func() { over <- p.closed(t.Context(), true) }()
	eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "Ctrl-C does not end this wait.") })
	p.came <- syscall.SIGINT
	time.Sleep(50 * time.Millisecond)
	if len(over) > 0 {
		t.Error("it did not wait")
	}
	p.a.crew.updates.Done()
	if err := result(t, over); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "adhoc-two keeps running")
}

// The list shows that a stop failed. The end of qits does not say it again.
func TestAFailureThatTheListHasShown(t *testing.T) {
	b := newBench(t, nobody)
	h := holdBack(b, "POST", "/stop", 503)
	defer h.answers()
	p := b.closer(t)
	c := p.a.crew
	c.looking = true
	c.asks = &question{of: c.at, w: c.w}
	c.asks.of.Running = true
	p.a.reply(t.Context(), token{raw: []byte("s")})
	h.asked(t)
	c.mu.Lock() // so it cannot be kept yet
	h.answers()
	select {
	case <-c.partings:
		c.mu.Unlock()
		t.Fatal("the list shows it before it is kept")
	case <-time.After(100 * time.Millisecond):
	}
	c.mu.Unlock()
	p.a.parted(t.Context(), <-c.partings)
	if err := p.closed(t.Context(), true); err != nil || len(p.bad) != 0 {
		t.Error(err, p.bad)
	}
}

// The stop of the end failed, and then the person deleted the agent.
func TestAFailedStopOfADeletedAgent(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	c := p.a.crew
	c.goesOn(t.Context(), c.at, stopping, func(context.Context, *errand) error { return failure.Failedf("HTTP 503") })
	c.goesOn(t.Context(), c.at, deleting, func(context.Context, *errand) error {
		c.partings <- parted{of: c.at}
		return nil
	})
	if err := p.closed(t.Context(), true); err != nil || len(p.bad) != 0 {
		t.Error(err, p.bad)
	}
	b.contains(t, nil, "adhoc-two is deleted.")
}

// The person has chosen an agent that did not start, or not yet. Closing qits is
// no end of it.
func TestAnAgentThatIsOnItsWay(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	p.a.crew.over, p.a.wait, p.a.crew.places = true, &pending{}, []place{{id: "ws-7"}}
	if err := p.closed(t.Context(), true); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "Closed. All agents go on working.")
	if _, runs := b.there("agent-two"); !runs {
		t.Error("it is stopped")
	}
}

// qits waits before it goes on as a new version. Ctrl-C ends it, and so does the
// end of the terminal; nothing starts then.
func TestASignalBeforeARestart(t *testing.T) {
	for name, ctrlC := range map[string]bool{"Ctrl-C": true, "a closed terminal": false} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			h := holdBack(b, "POST", "/stop", 0)
			defer h.answers()
			p := b.closer(t)
			p.a.crew.tellEnd(t.Context(), p.a.crew.at)
			p.a.restart = &handwritten.Restart{Program: "new"}
			h.asked(t)
			ctx, ends := context.WithCancel(t.Context())
			defer ends()
			if ctrlC {
				p.came <- syscall.SIGINT
			} else {
				ends()
				h.answers()
			}
			if err := p.closed(ctx, false); err != nil || p.a.restart != nil {
				t.Error(err, p.a.restart)
			}
			if ctrlC != (len(p.bad) == 1 && strings.HasPrefix(p.bad[0], "It is not known whether adhoc-two is stopped.")) {
				t.Error(p.bad)
			}
		})
	}
}

// The agent was started again, and the answer to the stop before that comes only
// when qits closes.
func TestALateStopWhenQitsCloses(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	c := p.a.crew
	late := c.begins(c.at, stopping)
	c.forgets(c.at.ID, "")
	c.finishes(late, nil)
	c.partings <- parted{of: c.at, errand: late, stopped: true}
	if err := p.closed(t.Context(), true); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "Detached: adhoc-two keeps running")
	if _, runs := b.there("agent-two"); !runs {
		t.Error("it is stopped")
	}
}
