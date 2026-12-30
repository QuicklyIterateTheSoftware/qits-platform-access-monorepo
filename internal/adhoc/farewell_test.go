package adhoc

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// parting starts two agents in one workspace and shows the second one.
func parting(t *testing.T, prepare ...func(*bench)) (*bench, *person, chan error) {
	b := newBench(t, echo)
	for _, one := range prepare { // before the first request
		one(b)
	}
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("2 new agent") })
	p.types("2")
	eventually(t, "the second agent", func() bool { return p.sees("ready-command-agent-made-up") && p.sees("F3 agent 2 of 2") })
	return b, p, done
}

func (p *person) forget() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen.Reset()
}

func (b *bench) there(agent string) (there, runs bool) {
	b.cloud.do(func() {
		if at := b.cloud.agents[agent]; at != nil {
			there, runs = true, at.Running
		}
	})
	return there, runs
}

func TestDeleteInTheList(t *testing.T) {
	b, p, done := parting(t)
	b.cloud.do(func() {
		b.cloud.leftover = true
		b.cloud.items = map[string]string{"qits-2": "VERIFIED", "qits-3": "DONE", "qits-4": "IMPLEMENTED"}
		b.cloud.agents["agent-adhoc-one"].Shown = "Ad hoc 1"
	})
	p.types("\x1bOR")
	eventually(t, "the title in the list", func() bool { return p.sees("1 Ad hoc 1") })
	p.shuts(t, "Delete removes it")
	ask := func(up int) {
		p.forget()
		p.types("\x1bOR" + strings.Repeat("\x1b[A", up) + "\x1b[3~")
	}
	// Another one than that which is shown. Esc keeps it, and no key gets
	// past the submenu.
	ask(1)
	eventually(t, "the delete submenu", func() bool {
		return p.reads("Remove Ad hoc 1 (adhoc-one)") && p.reads("qits-1 (IMPLEMENTING)") && p.reads("qits-4 (IMPLEMENTED)") && p.sees("▸ Remove") && p.sees("Stop only")
	})
	if p.sees("qits-2 (") || p.sees("qits-3 (") {
		t.Error("finished work is named")
	}
	p.types("zz")
	p.shuts(t, "▸ Remove")
	if there, runs := b.there("agent-adhoc-one"); !there || !runs || strings.Contains(strings.Join(b.inside.data(), ""), "zz") {
		t.Error(there, runs, b.inside.data())
	}
	p.shuts(t, "choose action")
	p.shuts(t, "Delete removes it")

	// Work that would be lost offers resolve first, and never force-removes on Enter.
	ask(1)
	eventually(t, "the delete submenu again", func() bool { return p.reads("Remove Ad hoc 1 (adhoc-one)") && p.sees("▸ Remove") })
	p.types("\r")
	eventually(t, "the refusal submenu", func() bool {
		return p.reads("Ad hoc 1 (adhoc-one) is not removed: it has work that is not pushed") && p.sees("▸ Resolve work, then remove") && p.sees("Force remove (lose work)")
	})
	p.types("\r") // attempts resolve, which this older fake refuses -> safe Cancel default
	eventually(t, "the non-resolvable refusal submenu", func() bool {
		return p.sees("▸ Cancel") && p.sees("Force remove (lose work)")
	})
	p.types("\r") // default is Cancel, not Force remove
	time.Sleep(50 * time.Millisecond)
	if there, _ := b.there("agent-adhoc-one"); !there {
		t.Error("Enter lost the work")
	}
	b.cloud.do(func() {
		if len(b.cloud.patched) > 0 {
			t.Error("the platform unassigns the items, not qits:", b.cloud.patched)
		}
	})
	// Re-open Delete -> Remove -> refused -> pick Force remove (lose work).
	p.forget()
	p.types("\r") // Delete › is still selected in level-1 actions
	eventually(t, "the delete submenu for force", func() bool { return p.sees("▸ Remove") })
	p.forget()
	p.types("\r")
	eventually(t, "the refusal submenu again", func() bool { return p.sees("▸ Resolve work, then remove") && p.sees("Force remove (lose work)") })
	p.types("\x1b[B\r") // Resolve work, then remove -> Force remove (lose work)
	eventually(t, "that it is gone", func() bool { there, _ := b.there("agent-adhoc-one"); return !there && p.sees("Ad hoc 1 is removed") })
	b.cloud.do(func() {
		if len(b.cloud.patched) > 0 {
			t.Error("the platform unassigns the items, not qits:", b.cloud.patched)
		}
	})
	p.shuts(t, "Delete removes it")
	p.types("still here")
	eventually(t, "the keys of the other", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "still here") })

	// The last one takes the workspace along, and qits closes.
	b.cloud.do(func() { b.cloud.leftover = false })
	ask(0)
	eventually(t, "the last delete submenu", func() bool { return p.reads("and workspace ws-7") && p.sees("▸ Remove") })
	p.types("\r")
	if err := <-done; err != nil || !strings.Contains(b.errs.String(), "No agent runs any more") {
		t.Error(err, b.errs)
	}
	if b.docker.box(b.boxName("ws-7")) != nil {
		t.Error("the container stays")
	}
}

func TestDeleteTheOneThatIsShown(t *testing.T) {
	b, p, done := parting(t)
	before := b.dials()
	p.forget()
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.shows("2 made-up ◂") })
	p.types("\x1b[3~")
	eventually(t, "the delete submenu", func() bool { return p.reads("Remove made-up with its checkout") && p.sees("▸ Remove") })
	p.types("\r")
	eventually(t, "the other agent", func() bool {
		b.inside.mu.Lock()
		defer b.inside.mu.Unlock()
		return len(b.inside.dials) > before && slices.Contains(b.inside.dials[before:], "command-agent-adhoc-one")
	})
	eventually(t, "its heading", func() bool { return p.sees("F3 agent 1 ") })
	p.forget()
	_ = resizePty(p.ours, 130, 30) // draws all of it again
	_ = syscall.Kill(os.Getpid(), syscall.SIGWINCH)
	eventually(t, "what happened", func() bool { return p.sees("adhoc-one") && p.sees("made-up is removed") })
	p.types("\x1d")
	if err := <-done; err != nil || !strings.Contains(b.errs.String(), "adhoc-one keeps running") {
		t.Error(err, b.errs)
	}
}

// Quitting Claude shows the others, as stopping in the list does. After the
// last one qits closes.
func TestQuittingOneOfSeveral(t *testing.T) {
	b, p, done := parting(t)
	p.forget()
	p.types("Q")
	eventually(t, "the list", func() bool { return p.sees("made-up has ended") && p.sees("Delete removes it") })
	eventually(t, "that it is stopped", func() bool { there, runs := b.there("agent-made-up"); return there && !runs })
	before := b.dials()
	p.types("1")
	eventually(t, "the other agent", func() bool { return b.dials() > before })
	p.forget()
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.shows("1 adhoc-one ◂") && p.shows("stopped") })
	p.types("\x1b[3~")
	eventually(t, "the delete submenu", func() bool { return p.sees("▸ Remove") && p.sees("Stop only") })
	b.cloud.do(func() { delete(b.cloud.commands, "agent-adhoc-one") })
	p.types("\x1b[B\r") // down to Stop only, Enter
	eventually(t, "that it is stopped too", func() bool { there, runs := b.there("agent-adhoc-one"); return there && !runs })
	if err := result(t, done); err != nil {
		t.Error(err)
	}
}

func TestOnlyTheOwnAgentsHereCanBeDeleted(t *testing.T) {
	a := &agent{crew: newCrew(t.Context(), nil)}
	a.crew.at = placed{ID: "x", Workspace: "ws-1"}
	a.gather([]placed{{ID: "x", Name: "qits-9", Workspace: "ws-1", Platform: true, Running: true}}, true)
	if a.part(t.Context(), 0); a.crew.parting != "" || !strings.Contains(a.head.news, "ends its own agents") {
		t.Error(a.head.news)
	}
	a.gather([]placed{{ID: "x", Name: "adhoc-x", Workspace: "ws-1", Host: "laptop", Running: true}}, true)
	if a.part(t.Context(), 0); a.crew.parting != "" || !strings.Contains(a.head.news, "only be removed on laptop") {
		t.Error(a.head.news)
	}
}

// A draft keeps its workspace from being replaced, also while an agent of
// another workspace is shown. It counts until it is sent or its agent goes.
func TestADraftCountsBehindAnotherAgent(t *testing.T) {
	quick(t)
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	a := &agent{crew: newCrew(t.Context(), nil), input: make(chan []byte, 8)}
	a.crew.w, a.crew.at = w, placed{ID: "x", Workspace: "ws-7"}
	a.draft([]byte("half"))
	a.crew.w, a.crew.at = nil, placed{ID: "far", Workspace: "ws-9", Platform: true}
	a.draft([]byte("text")) // the platform's own
	eventually(t, "the marker", w.typing)
	if err := os.Remove(w.file(".typing")); err != nil {
		t.Fatal(err)
	}
	a.crew.touched = time.Time{}
	clear(a.crew.marked)
	a.tellDrafts()
	eventually(t, "the marker of the draft", w.typing)
	if len(a.crew.drafts) != 1 {
		t.Error("the draft is forgotten", a.crew.drafts)
	}
	a.crew.parting = "x"
	a.crew.agents = []placed{{ID: "x"}, {ID: "y", Running: true}}
	a.crew.looking = true
	a.parted(t.Context(), parted{of: placed{ID: "x", Workspace: "ws-7"}, stopped: true, errand: &errand{}})
	_ = os.Remove(w.file(".typing"))
	a.crew.touched = time.Time{}
	clear(a.crew.marked)
	if a.tellDrafts(); len(a.crew.marked) != 0 {
		t.Error("the agent is stopped, its draft still counts")
	}
}

// The question is about the workspace where Delete was pressed. When the
// terminal shows another one by the time of the answer, that one stays.
func TestDeleteHitsItsOwnWorkspace(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() {
		b.cloud.agents["x"] = &placed{ID: "x", Name: "adhoc-x", Project: "qits", Workspace: "ws-7", Lease: "l1", Running: true, Created: time.Now()}
	})
	own, other := b.workspace(t, "ws-7", "l1"), b.workspace(t, "ws-8", "l2")
	for _, w := range []*workspace{own, other} {
		if err := w.up(t.Context(), b.call, 0); err != nil {
			t.Fatal(err)
		}
	}
	l := &local{call: b.call, engine: own.engine, all: service{b.call.Platform}}
	a := &agent{call: b.call, crew: newCrew(t.Context(), l), source: source{p: b.call.Platform, slug: "qits"}}
	c := a.crew
	c.looking = true
	c.w, c.at = own, placed{ID: "x", Workspace: "ws-7"}
	c.agents = []placed{{ID: "x", Name: "adhoc-x", Workspace: "ws-7", Running: true}}
	c.opening = true
	if a.part(t.Context(), 0); c.parting != "" {
		t.Fatal("asks while the terminal is about to show another one")
	}
	c.opening = false
	a.part(t.Context(), 0)
	c.w, c.at, a.source = other, placed{ID: "z", Workspace: "ws-8"}, source{}
	a.parted(t.Context(), <-c.partings)
	a.applyDeleteChoice(t.Context(), "remove")
	if out := <-c.partings; out.err != nil || out.left != nil || !out.last {
		t.Fatalf("%+v", out)
	}
	if b.docker.box(own.name) != nil {
		t.Error("the container of the deleted agent stays")
	}
	if box := b.docker.box(other.name); box == nil || !box.running {
		t.Error("the other workspace is cleared")
	}
}

// Opening a newly created agent puts it in the crew list at once so F3 and
// Delete targets it immediately, and a stale in-flight look from before turn
// is discarded and triggers a fresh look instead of dropping the new agent.
func TestDeleteRightAfterTurnWithStaleLook(t *testing.T) {
	b := newBench(t, echo)
	var (
		holdPreLook  atomic.Bool
		preLookHeld  = make(chan struct{}, 1)
		releasePre   = make(chan struct{})
		holdFresh    atomic.Bool
		freshStarted = make(chan struct{}, 1)
		releaseFresh = make(chan struct{})
	)
	b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodGet || r.URL.Path != adhocPath {
			return false
		}
		if holdPreLook.CompareAndSwap(true, false) {
			var stale []any
			b.cloud.do(func() {
				for _, at := range b.cloud.agents {
					stale = append(stale, b.cloud.view(at))
				}
			})
			select {
			case preLookHeld <- struct{}{}:
			default:
			}
			select {
			case <-releasePre:
			case <-r.Context().Done():
				return true
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"agents": stale})
			return true
		}
		if holdFresh.CompareAndSwap(true, false) {
			select {
			case freshStarted <- struct{}{}:
			default:
			}
			select {
			case <-releaseFresh:
			case <-r.Context().Done():
				return true
			}
		}
		return false
	}
	defer func() {
		select {
		case <-releasePre:
		default:
			close(releasePre)
		}
		select {
		case <-releaseFresh:
		default:
			close(releaseFresh)
		}
	}()

	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })

	// Wait for the initial look to finish so c.looking is false before we hold the pre-creation look.
	b.cloud.do(func() { b.cloud.agents["agent-adhoc-one"].Shown = "Ad hoc 1" })
	p.types("\x1bOR")
	eventually(t, "initial look finished", func() bool { return p.sees("1 Ad hoc 1") })
	p.shuts(t, "Delete removes it")

	// Hold the next look (started by F3 before creating the second agent).
	holdPreLook.Store(true)
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("2 new agent") })
	select {
	case <-preLookHeld:
	case <-time.After(5 * time.Second):
		t.Fatal("pre-creation look did not start")
	}

	// Create and turn to the second agent while the pre-creation look is still in flight.
	p.types("2")
	eventually(t, "the second agent", func() bool { return p.sees("ready-command-agent-made-up") && p.sees("F3 agent 2 of 2") })

	// F3 + Delete immediately after turn, before any look returns.
	p.forget()
	p.deletes(0)
	eventually(t, "the delete submenu before any look returns", func() bool {
		return p.reads("Remove made-up with its checkout") && p.sees("▸ Remove")
	})
	p.shuts(t, "▸ Remove")
	p.shuts(t, "choose action")
	p.shuts(t, "Delete removes it")

	// Let the stale pre-creation look (missing agent-made-up) finish.
	// It must be discarded and immediately trigger a fresh look without dropping agent-made-up.
	holdFresh.Store(true)
	close(releasePre)
	select {
	case <-freshStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("discarded stale look did not trigger a fresh look")
	}

	// Even while the fresh look is still in flight, agent-made-up must still be deletable.
	p.forget()
	p.deletes(0)
	eventually(t, "the delete submenu after stale look returned", func() bool {
		return p.reads("Remove made-up with its checkout") && p.sees("▸ Remove")
	})
	close(releaseFresh)
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Error(err)
	}
}
