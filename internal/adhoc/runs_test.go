package adhoc

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/term"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// A stop is for the run of the agent that the person meant (qits-5470).

// elsewhere starts the agent again as another terminal does.
func (b *bench) elsewhere(agent string) {
	b.cloud.do(func() { b.cloud.agents[agent].Running, b.cloud.commands[agent] = true, "elsewhere" })
}

// shows says that qits has opened the terminal of this command.
func (b *bench) shows(command string) bool {
	b.inside.mu.Lock()
	defer b.inside.mu.Unlock()
	return slices.Contains(b.inside.dials, command)
}

func (b *bench) stops() []string {
	b.cloud.mu.Lock()
	defer b.cloud.mu.Unlock()
	return slices.Clone(b.cloud.stops)
}

func TestAStopNamesItsRun(t *testing.T) {
	const named = "command=command-agent-two"
	for name, stop := range map[string]func(b *bench, p *person, done chan error) string{
		"after the end": func(_ *bench, p *person, _ chan error) string { p.types("Q"); return named },
		"in the list":   func(_ *bench, p *person, _ chan error) string { answersInTheList(t, p, "s"); return named },
		"a command of its own": func(b *bench, p *person, done chan error) string {
			p.types("\x1d")
			if err := result(t, done); err != nil {
				t.Error(err)
			}
			b.line(map[string]any{"agent": "adhoc-two"})
			if err := stopAgent(t.Context(), b.call); err != nil {
				t.Error(err)
			}
			done <- nil
			return named
		},
		"with another command in the same terminal": func(b *bench, p *person, _ chan error) string {
			b.cloud.do(func() { b.cloud.commands["agent-two"] = "relaunched" })
			p.types("Q")
			eventually(t, "the next command", func() bool { return b.shows("relaunched") })
			answersInTheList(t, p, "s")
			return "command=relaunched"
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, p, done := two(t, func(*bench) {})
			want := stop(b, p, done)
			eventually(t, "the stop", func() bool { return len(b.stops()) > 0 })
			if len(done) == 0 {
				p.types("\x1d")
			}
			if err := result(t, done); err != nil {
				t.Error(err)
			}
			if got := b.stops(); !slices.Equal(got, []string{want}) {
				t.Error(got)
			}
			if _, runs := b.there("agent-two"); runs {
				t.Error("it runs")
			}
		})
	}
}

// The list was asked before the harness got its next command.
func TestTheListIsOlderThanTheTerminal(t *testing.T) {
	b := newBench(t, nobody)
	a := b.closer(t).a
	c := a.crew
	old := c.at
	old.Command, c.at.Command, c.agents = "before", "now", []placed{old}
	a.source.p = b.call.Platform
	a.part(t.Context(), 0)
	select {
	case one := <-c.partings:
		if one.ask == nil || one.ask.of.Command != "now" {
			t.Errorf("%+v", one)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no question")
	}
}

// seesRunning says that the list shows the agent as one that runs. It may have
// shown it as stopped before, until the look that opening it began had ended.
func (p *person) seesRunning(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	all := p.seen.String()
	_, row, shown := strings.Cut(all[strings.LastIndex(all, "stopped")+1:], name)
	return shown && strings.Contains(row, "waits for you")
}

// The stop arrives only after another terminal has started the agent again. That
// run goes on, and nothing failed. An older service still stops it.
func TestALateStopDoesNotEndTheNextRun(t *testing.T) {
	for name, nameless := range map[string]bool{"this service": false, "an older one": true} {
		for how, inTheList := range map[string]bool{"after the end": false, "in the list": true} {
			for _, closed := range []bool{true, false} {
				t.Run(name+", "+how+map[bool]string{true: ", closed before"}[closed], func(t *testing.T) {
					var h *held
					b, p, done := two(t, func(b *bench) { b.cloud.nameless, h = nameless, holdBack(b, "POST", "/stop", 0) })
					defer h.answers()
					alone(t, b, p)
					if inTheList {
						p.forget()
						answersInTheList(t, p, "s")
					} else {
						b.cloud.do(func() { b.cloud.agents["agent-one"].Running = true })
						p.forget()
						p.types("\x1bOR")
						eventually(t, "the other one", func() bool { return p.seesRunning("adhoc-one") })
						p.shuts(t, "Delete removes it")
						p.types("Q")
					}
					h.asked(t)
					if closed {
						p.types("\x1d")
						eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "the stop of adhoc-two") })
					}
					b.elsewhere("agent-two")
					h.answers()
					eventually(t, "the stop", func() bool { return len(b.stops()) == 1 })
					if !closed {
						if inTheList && !nameless {
							eventually(t, "that it goes on", func() bool { return p.sees("adhoc-two was started again, and goes on") })
						}
						time.Sleep(50 * time.Millisecond)
						if len(done) == 0 {
							p.types("\x1d")
						}
					}
					if err := result(t, done); err != nil {
						t.Error(err)
					}
					if _, runs := b.there("agent-two"); runs == nameless {
						t.Error("it runs:", runs)
					}
					b.lacks(t, nil, "fail", "not known")
					if !nameless {
						b.lacks(t, nil, "adhoc-two is stopped", "the last agent")
						if b.docker.box(b.boxName("ws-7")) == nil {
							t.Error("the container is stopped")
						}
					}
				})
			}
		}
	}
}

// The person stopped an agent that is not shown, and closed qits before the
// answer.
func TestAnotherAgentWasStartedAgainWhenQitsCloses(t *testing.T) {
	b := newBench(t, nobody)
	p := b.closer(t)
	c := p.a.crew
	one := placed{ID: "agent-one", Name: "adhoc-one", Workspace: "ws-7", Command: "before"}
	b.elsewhere("agent-one")
	c.asks = &question{of: one, w: c.w}
	c.asks.of.Running = true
	p.a.applyDeleteChoice(t.Context(), "stop")
	if err := p.closed(t.Context(), true); err != nil || len(p.bad) != 0 {
		t.Error(err, p.bad)
	}
	b.contains(t, nil, "adhoc-one was started again, and goes on.", "Detached: adhoc-two keeps running")
	b.lacks(t, nil, "adhoc-one is stopped")
}

// The stop worked and a deletion failed. Another terminal has started the agent
// again: closing qits asks for no second stop.
func TestAFailedDeletionForgetsNoStop(t *testing.T) {
	for _, works := range []bool{true, false} {
		b := newBench(t, nobody)
		if !works {
			holdBack(b, "POST", "/stop", 503).answers()
		}
		p := b.closer(t)
		c := p.a.crew
		c.looking, c.over, c.parting = true, true, c.at.ID
		c.tellEnd(t.Context(), c.at)
		c.calls.Wait()
		p.a.parted(t.Context(), parted{of: c.at, err: failure.Failedf("HTTP 503")})
		b.elsewhere("agent-two")
		err := p.closed(t.Context(), true)
		if err != nil {
			t.Error(err)
		}
		if _, runs := b.there("agent-two"); !runs {
			t.Error("the next run is stopped")
		}
		if works && (len(b.stops()) != 1 || len(p.bad) != 0) || !works && (len(p.bad) != 1 || !strings.HasPrefix(p.bad[0], "The stop of adhoc-two failed")) {
			t.Error("stops", b.stops(), "said", p.bad)
		}
	}
}

// The stop of the run before gets no answer, another terminal has started the
// agent, and the person has opened it here. Its end is told all the same.
func TestTheEndOfARunFromElsewhereIsTold(t *testing.T) {
	var n, lists atomic.Int32
	goes := make(chan struct{})
	answer := sync.OnceFunc(func() { close(goes) })
	defer answer()
	b, p, done := two(t, func(b *bench) {
		b.cloud.first = func(_ http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "agent-two/stop") && n.Add(1) == 1 {
				<-goes
			}
			if r.URL.Path == adhocPath {
				lists.Add(1)
			}
			return false
		}
	})
	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") && n.Load() == 1 })
	b.elsewhere("agent-two")
	before := lists.Load()
	p.types("\x1bOR\x1bOR") // closes the list, and asks who runs
	eventually(t, "the list", func() bool { return lists.Load() > before })
	time.Sleep(100 * time.Millisecond) // qits knows that it runs, and does not start it
	p.types("2")
	eventually(t, "the next run", func() bool { return p.sees("ready-elsewhere") })
	alone(t, b, p)
	p.types("Q")
	eventually(t, "the second stop", func() bool { return len(b.stops()) == 1 })
	answer()
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	if got := b.stops(); !slices.Equal(got, []string{"command=elsewhere", "command=command-agent-two"}) {
		t.Error(got)
	}
	b.contains(t, nil, "so its container is stopped")
}

// The agent was stopped, started again and left for another one before it
// opened. Then the answer to the stop says nothing any more.
func TestALateStopOfAnAgentThatWasLeft(t *testing.T) {
	stopped, started := make(chan struct{}), make(chan struct{})
	var stops, starts, looks atomic.Int32
	b, p, done := two(t, func(b *bench) {
		b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
			switch {
			case strings.HasSuffix(r.URL.Path, "agent-two/stop"):
				b.cloud.do(func() { b.cloud.agents["agent-two"].Running = false; delete(b.cloud.commands, "agent-two") })
				stops.Add(1)
				<-stopped
				_, _ = w.Write([]byte("{}"))
				return true
			case strings.HasSuffix(r.URL.Path, "agent-two/start"):
				if starts.Add(1) == 2 { // restore asks for the first
					<-started
				}
			case r.Method == http.MethodGet && r.URL.Path == adhocPath+"/agent-two" && starts.Load() == 2:
				looks.Add(1)
			}
			return false
		}
	})
	stop, start := sync.OnceFunc(func() { close(stopped) }), sync.OnceFunc(func() { close(started) })
	defer start()
	defer stop()
	answersInTheList(t, p, "s")
	eventually(t, "the stop", func() bool { return stops.Load() == 1 })
	p.types("1")
	eventually(t, "the other one", func() bool { return p.sees("F3 agent 1 of 2") })
	p.forget()
	p.types("\x1bOR")
	eventually(t, "that it is stopped", func() bool { return p.sees("stopped") })
	b.cloud.do(func() { b.cloud.silent = true }) // so qits asks for the harness once it has the answer to the start
	p.types("2")
	eventually(t, "the start", func() bool { return starts.Load() == 2 })
	p.forget()
	p.types("\x1bOR1")
	eventually(t, "the other one again", func() bool { return p.sees("F3 agent 1 of 2") && p.sees("ready-command-one") })
	start()
	eventually(t, "that qits knows that it runs", func() bool { return looks.Load() > 0 })
	p.types("\x1d")
	eventually(t, "what it waits for", func() bool { return strings.Contains(b.said(), "the stop of adhoc-two") })
	stop()
	if err := result(t, done); err != nil {
		t.Error(err)
	}
	b.contains(t, nil, "Detached: adhoc-one keeps running")
	b.lacks(t, nil, "adhoc-two is stopped")
}

// The window closes just after the agent has ended: its terminal cannot be given
// back, or the signal comes before qits closes. It is stopped all the same.
func TestTheWindowClosesRightAfterTheEnd(t *testing.T) {
	for name, gone := range map[string]bool{"the terminal is gone": true, "a signal": false} {
		t.Run(name, func(t *testing.T) {
			ends := make(chan struct{})
			b := newBench(t, func(b *bench, command string, s *websocket.Conn) {
				tell(s, "\x1b[?2004hready-"+command)
				if b.inside.read(s, "Q") {
					<-ends
					b.cloud.do(func() { delete(b.cloud.commands, "agent-two") })
					_ = s.Close(websocket.StatusNormalClosure, "")
				}
			})
			end := sync.OnceFunc(func() { close(ends) })
			defer end()
			b.call.Err, b.errs = &says{}, nil
			p, l := newPerson(t, b), b.local(t)
			b.line(map[string]any{})
			b.cloud.do(func() {
				b.cloud.agents["agent-two"] = &placed{ID: "agent-two", Name: "adhoc-two", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: true}
				b.cloud.commands["agent-two"] = "command-two"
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
			caller, hangup := context.WithCancel(t.Context())
			defer hangup()
			a := &agent{call: b.call, in: p.theirs, out: p.theirs, width: 100, height: 30, head: head{number: 1}, crew: newCrew(caller, l)}
			a.crew.entered = at.Workspace
			a.turn(opened{at: at, site: w, source: from})
			over := make(chan error, 1)
			go func() {
				over <- l.run(caller, t.Context(), func() { // when its terminal is over
					if !gone {
						hangup()
					}
				}, a)
			}()
			eventually(t, "the agent", func() bool { return p.sees("ready-command-two") })
			p.types("Q")
			if gone {
				eventually(t, "the end of the harness", func() bool { return slices.Contains(b.inside.data(), "Q") })
				_ = p.ours.Close() // it closes only when nobody reads from it any more
				eventually(t, "the hangup", func() bool { return !term.IsTerminal(int(p.theirs.Fd())) })
			}
			end()
			if err := result(t, over); gone != (err != nil && strings.Contains(err.Error(), "Cannot give this terminal back")) {
				t.Error(err)
			}
			if _, runs := b.there("agent-two"); runs || b.docker.box(b.boxName("ws-7")) != nil {
				t.Error("it is not stopped:", runs)
			}
		})
	}
}

// Another process has the workspace while qits closes. That wait has a limit.
// It is short only where nothing but the lock is missing: what the platform and
// Docker have to answer takes as long as it takes (qits-5548).
func TestALockThatIsHeldWhenQitsCloses(t *testing.T) {
	held := func(t *testing.T, w *workspace) {
		t.Helper()
		lock, err := private.Acquire(w.file(".start.lock"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(lock.Release)
	}
	t.Run("stop", func(t *testing.T) {
		before, usual := lockLimit, failsAfter
		lockLimit, failsAfter = 300*time.Millisecond, 2*time.Minute // the start alone asks Docker many times
		defer func() { lockLimit, failsAfter = before, usual }()
		b, p, done := two(t, func(*bench) {})
		alone(t, b, p)
		held(t, b.workspace(t, "ws-7", "lease-1"))
		p.types("Q")
		err := result(t, done)
		b.contains(t, err, "adhoc-two is stopped, but maybe not the container of workspace ws-7")
		if err == nil || b.docker.box(b.boxName("ws-7")) == nil {
			t.Error("the container is stopped", err)
		}
	})
	t.Run("delete", func(t *testing.T) {
		before := closing
		closing = 300 * time.Millisecond // from the moment that qits closes
		defer func() { closing = before }()
		b := newBench(t, nobody)
		p := b.closer(t)
		b.cloud.do(func() { delete(b.cloud.agents, "agent-one") })
		c := p.a.crew
		if err := c.w.up(t.Context(), b.call, 0); err != nil {
			t.Fatal(err)
		}
		held(t, c.w)
		ctx, closes := context.WithCancel(t.Context())
		defer closes()
		c.asks = &question{of: c.at, w: c.w}
		p.a.applyDeleteChoice(ctx, "remove")
		eventually(t, "that only the lock is missing", func() bool {
			all := c.under()
			return len(all) == 1 && all[0].step == clearing && all[0].hand != ""
		})
		closes()
		done := make(chan error, 1)
		go func() { done <- p.closed(ctx, true) }()
		if err := result(t, done); err != nil {
			t.Error(err)
		}
		want := "still has something of its workspace: the container " + c.w.name + ", the volumes " + c.w.filesVolume() + " and " + c.w.homeVolume() + ", and the directory " + c.w.dir() + ". When the container is gone, this deletes the directory: docker run --rm "
		if said := strings.Join(p.bad, "\n"); !strings.Contains(said, want) {
			t.Errorf("%q is not in: %s", want, said)
		}
		if b.docker.box(b.boxName("ws-7")) == nil {
			t.Error("the container is stopped")
		}
	})
}

// The last agent is deleted here after somebody deleted it elsewhere. Its files
// are here, and the person hears how to delete them.
func TestTheLastAgentWasDeletedElsewhere(t *testing.T) {
	b, p, done := two(t, func(*bench) {})
	b.cloud.do(func() { delete(b.cloud.agents, "agent-one") })
	p.types("\x1bOR")
	eventually(t, "that it is the only one", func() bool { return p.sees("1 adhoc-two ◂") })
	p.shuts(t, "Delete removes it")
	p.forget()
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("adhoc-two ◂") })
	p.types("\x1b[3~")
	eventually(t, "the delete submenu", func() bool { return p.reads("and workspace ws-7 with it") && p.sees("▸ Remove") })
	b.cloud.do(func() { delete(b.cloud.agents, "agent-two") })
	p.types("\r")
	err := result(t, done) // nobody is left to show
	name := b.boxName("ws-7")
	b.contains(t, err, "adhoc-two is removed, but this machine still has something of it. Its workspace ws-7 was removed elsewhere. This deletes its files here: docker volume rm "+name+"-files "+name+"-home && docker run --rm ")
}

// Docker does not answer while qits looks whether the harness goes on. That is
// no /exit, but it has a limit.
func TestDockerThatDoesNotAnswerIsNoEnd(t *testing.T) {
	for _, answers := range []bool{true, false} {
		t.Run(map[bool]string{true: "it answers again", false: "never"}[answers], func(t *testing.T) {
			before := patience
			defer func() { patience = before }()
			b, p, done := two(t, func(*bench) {})
			if !answers {
				patience = 3 * relaunch
			}
			b.docker.do(func() { b.docker.refuse["GET /containers/"] = "busy" })
			b.cloud.do(func() { b.cloud.commands["agent-two"] = "relaunched" })
			p.types("Q")
			if !answers {
				eventually(t, "the end", func() bool { return p.sees("adhoc-two has ended") })
				p.types("\x1d")
				_ = result(t, done)
				return
			}
			eventually(t, "that qits waits", func() bool { return p.sees("connecting again") })
			if len(b.stops()) != 0 || p.sees("has ended") {
				t.Error("it is stopped")
			}
			b.docker.do(func() { delete(b.docker.refuse, "GET /containers/") })
			eventually(t, "the agent", func() bool { return b.shows("relaunched") })
			p.types("\x1d")
			if err := result(t, done); err != nil {
				t.Error(err)
			}
			b.contains(t, nil, "Detached: adhoc-two keeps running")
		})
	}
}

// While the workspace gets a new container, the platform has ended the run that
// was shown. A stop with its command would be refused until the next one runs.
func TestAStopWhileTheWorkspaceStartsAnew(t *testing.T) {
	var anew atomic.Bool
	named := make(chan string, 1)
	b, p, done := two(t, func(b *bench) {
		b.cloud.first = func(_ http.ResponseWriter, r *http.Request) bool {
			if anew.Load() && strings.HasSuffix(r.URL.Path, "agent-two/stop") {
				select {
				case named <- r.URL.Query().Get("command"):
				default:
				}
			}
			return false
		}
	})
	b.cloud.do(func() { b.cloud.agents["agent-one"].Running = false })
	lock, err := private.Acquire(b.workspace(t, "ws-7", "lease-1").file(".start.lock")) // of who replaces it
	if err != nil {
		t.Fatal(err)
	}
	b.docker.do(func() { delete(b.docker.boxes, b.boxName("ws-7")) })
	b.inside.mu.Lock()
	for _, s := range b.inside.open {
		_ = s.CloseNow()
	}
	b.inside.mu.Unlock()
	eventually(t, "the new start", func() bool { return p.sees("starts anew") })
	anew.Store(true)
	p.forget()
	answersInTheList(t, p, "s")
	select {
	case command := <-named:
		if command != "" {
			t.Errorf("the stop is for the run that is over: %s", command)
		}
	case <-time.After(10 * time.Second):
		t.Error("no stop")
	}
	lock.Release()
	p.types("\x1d")
	_ = result(t, done)
}

// Docker has no time left to stop the container: it is not said to have ended,
// else its background process would no longer watch it.
func TestAnEndWithoutTheTimeForIt(t *testing.T) {
	b, p, done := two(t, func(*bench) {})
	w := b.workspace(t, "ws-7", "lease-1")
	ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	b.docker.mu.Lock()
	err := w.finish(ctx, stateExited, "its last agent is stopped", nil, false)
	b.docker.mu.Unlock()
	if ended := w.about().Ended; err == nil || ended != "" {
		t.Errorf("%v, ended: %q", err, ended)
	}
	p.types("\x1d")
	_ = result(t, done)
}
