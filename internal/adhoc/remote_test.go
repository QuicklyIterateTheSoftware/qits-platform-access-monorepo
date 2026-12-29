package adhoc

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

func TestWhatATerminalSaysByItself(t *testing.T) {
	b := newBench(t, func(b *bench, _ string, s *websocket.Conn) { b.inside.read(s, "") })
	w, _ := b.up(t)
	b.cloud.do(func() { b.cloud.commands["a"] = "c1" })
	r := attachTo(t.Context(), w, "a", "c1", 80, 20)
	go func() {
		for range r.pieces() {
		}
	}()
	eventually(t, "a connection", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.socket != nil })
	// The daemon knows these as no keys.
	pass := []string{"\x1b[?62;4c", "\x1b[>41;0;0c", "\x1b[3;7R", "\x1b[0n", "\x1b]11;rgb:0000/0000/0000\x1b\\", "\x1b]10;rgb:1/1/1\x07", "\x1b[I", "\x1b[O", "\x1b[<0;3;4M", "\x1b[200~"}
	// These it would take for a text in the prompt.
	drop := []string{"\x1b[?1u", "\x1b[?0u", "\x1b[?2026;2$y", "\x1b[?997;1n", "\x1bP>|xterm\x1b\\", "\x1bP1+r5463=1\x1b\\", "\x1b[8;24;80t", "\x1b_Gi=1;OK\x1b\\"}
	// And these are keys.
	keys := []string{"a", "\r", "\x1b", "\x1b[A", "\x1b[13;2u", "\x1b[1;5C", "\x1bb", "\x1b_", "\x1b[3~", "\x1b[27;5;99~", "ä", "日本"}
	for _, text := range slices.Concat(pass, drop, keys) {
		r.write([]byte(text))
	}
	r.write(nil)
	want := slices.Concat(pass, keys)
	eventually(t, "all of it", func() bool { return len(b.inside.data()) >= len(want) })
	if got := b.inside.data(); !slices.Equal(got, want) {
		t.Errorf("\n%q\n%q", got, want)
	}
}

// A cancelled remote connection must not send its delayed redraw resize frame
// (qits-5857).
func TestCancelledRemoteSkipsRedraw(t *testing.T) {
	b := newBench(t, func(b *bench, _ string, s *websocket.Conn) { b.inside.read(s, "") })
	w, _ := b.up(t)
	b.cloud.do(func() { b.cloud.commands["a"] = "c1" })

	for range 5 {
		before := b.dials()
		ctx, cancel := context.WithCancel(t.Context())
		r := attachTo(ctx, w, "a", "c1", 80, 20)
		eventually(t, "initial resize", func() bool { return b.connectedAfter(before) })
		cancel()
		for range r.pieces() {
		}
	}
	time.Sleep(20 * time.Millisecond)

	b.inside.mu.Lock()
	defer b.inside.mu.Unlock()
	for _, frame := range b.inside.frames {
		if frame["type"] == "resize" && frame["rows"] == 20.0 {
			t.Errorf("cancelled remote sent delayed redraw resize frame: %v", frame)
		}
	}
}

// A dropped connection comes back, and a harness that starts again is followed.
func TestTheTerminalComesBack(t *testing.T) {
	var mu sync.Mutex
	seen := 0
	b := newBench(t, func(b *bench, command string, s *websocket.Conn) {
		mu.Lock()
		seen++
		now := seen
		mu.Unlock()
		tell(s, "hello "+command)
		switch now {
		case 1: // dropped
		case 2: // starts again as another command
			b.cloud.do(func() { b.cloud.commands["a"] = "c2" })
			_ = s.Close(websocket.StatusNormalClosure, "")
		default: // the agent ends
			b.cloud.do(func() { delete(b.cloud.commands, "a") })
			_ = s.Close(websocket.StatusNormalClosure, "")
		}
	})
	w, _ := b.up(t)
	b.cloud.do(func() { b.cloud.commands["a"] = "c1" })
	r := attachTo(t.Context(), w, "a", "c1", 80, 20)
	var said []string
	for p := range r.pieces() {
		switch {
		case p.fresh:
			said = append(said, "fresh")
		case p.note != nil:
			said = append(said, "note")
		case p.replay:
			said = append(said, string(p.raw))
		}
	}
	if want := []string{"fresh", "hello c1", "note", "fresh", "hello c1", "fresh", "hello c2"}; !slices.Equal(said, want) || r.failure != nil {
		t.Errorf("%q %v", said, r.failure)
	}
	// Without a container there is nothing to come back to.
	if err := w.finish(t.Context(), "", "gone", nil, false); err != nil {
		t.Fatal(err)
	}
	r = attachTo(t.Context(), w, "a", "c2", 80, 20)
	for range r.pieces() {
	}
	if !errors.Is(r.failure, errGone) {
		t.Error(r.failure)
	}
}

func TestAgentsThatDoNotStart(t *testing.T) {
	b := newBench(t, nobody)
	w, _ := b.up(t)
	all := service{b.call.Platform}
	var phases []string
	wait := func() error {
		_, err := w.waitFor(t.Context(), all, "a", func(phase string) { phases = append(phases, phase) })
		return err
	}
	at := &placed{ID: "a", Name: "adhoc-a", Workspace: "ws-7", Running: true}
	b.cloud.do(func() { b.cloud.agents["a"], b.cloud.problem = at, "the branch is gone" })
	if err := wait(); err == nil || !strings.Contains(err.Error(), "the branch is gone") {
		t.Error(err)
	}
	b.cloud.do(func() { b.cloud.problem, at.Running = "", false })
	if err := wait(); err == nil || !strings.Contains(err.Error(), "has stopped") {
		t.Error(err)
	}
	b.cloud.do(func() { at.Running = true })
	before := harnessLimit
	harnessLimit = 50 * time.Millisecond
	defer func() { harnessLimit = before }()
	if err := wait(); err == nil || !strings.Contains(err.Error(), "docker logs "+w.name) || !slices.Equal(phases, []string{"PROVISIONING"}) {
		t.Error(err, phases)
	}
	b.docker.do(func() { b.docker.boxes[w.name].running, b.docker.boxes[w.name].exit = false, 7 })
	if err := wait(); err == nil || !strings.Contains(err.Error(), "exit code 7") {
		t.Error(err)
	}
}

// person is a terminal with somebody at it.
type person struct {
	ours, theirs *os.File
	mu           sync.Mutex
	seen         strings.Builder
	now          *cvt.Emulator // what is on the terminal now
}

func newPerson(t *testing.T, b *bench) *person {
	t.Helper()
	ours, theirs, err := openPty(100, 30)
	if err != nil {
		t.Fatal(err)
	}
	p := &person{ours: ours, theirs: theirs, now: cvt.NewEmulator(100, 30)}
	t.Cleanup(func() {
		// Close wakes no reader. The line does, and once our end is closed, so
		// does that at the other end. Else each keeps an emulator of 4 MB.
		ours.Close()
		_, _ = theirs.WriteString("\n")
		theirs.Close()
	})
	t.Cleanup(func() { p.now.Close() })
	go func() { _, _ = io.Copy(io.Discard, p.now) }() // it answers questions, and waits until that is read
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, err := ours.Read(buffer)
			if err != nil {
				return
			}
			p.mu.Lock()
			p.seen.Write(buffer[:n])
			_, _ = p.now.Write(buffer[:n])
			p.mu.Unlock()
		}
	}()
	b.call.In, b.call.Out, b.call.Terminal, b.call.Width = theirs, theirs, true, 100
	return p
}

func (p *person) sees(text string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Contains(p.seen.String(), text)
}

// shows says that the text is on the terminal now. sees looks through all that
// was ever there.
func (p *person) shows(text string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Contains(p.now.String(), text)
}

// showsStopped says that the list has the agent as a stopped one now.
func (p *person) showsStopped(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.ContainsFunc(strings.Split(p.now.String(), "\n"), func(row string) bool {
		return strings.Contains(row, name) && strings.Contains(row, "stopped")
	})
}

// shuts presses Esc, and waits until the text is gone. A lone \x1b and a key
// right after it would be one: this is Esc as the kitty protocol has it.
func (p *person) shuts(t *testing.T, text string) {
	t.Helper()
	p.types("\x1b[27u")
	eventually(t, "that it is closed: "+text, func() bool { return !p.shows(text) })
}

func (p *person) types(text string) { _, _ = p.ours.WriteString(text) }

// echo is a harness that shows what is typed, and ends with /exit.
func echo(b *bench, command string, s *websocket.Conn) {
	tell(s, "\x1b[?2004h\x1b[c\x07ready-"+command)
	if b.inside.read(s, "Q") {
		b.cloud.do(func() {
			maps.DeleteFunc(b.cloud.commands, func(_, one string) bool { return one == command })
		})
		_ = s.Close(websocket.StatusNormalClosure, "")
	}
}

func (b *bench) line(values map[string]any) { b.call.Line = &command.Line{Values: values} }

func TestARunInAWorkspace(t *testing.T) {
	b := newBench(t, echo)
	var p *person
	var spawned [][]string
	b.call.Spawn = func(args ...string) { spawned = append(spawned, args) }
	run := func(f func() error) chan error {
		p = newPerson(t, b) // the last run still reads the keys of its own
		done := make(chan error, 1)
		go func() { done <- f() }()
		return done
	}
	begins := func(name string) chan error {
		b.line(map[string]any{"name": name, "project": "qits"})
		return run(func() error { return start(t.Context(), b.call) })
	}
	opens := func(name string) chan error {
		b.line(map[string]any{"agent": name})
		return run(func() error { return restore(t.Context(), b.call) })
	}

	one := begins("adhoc-one")
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	eventually(t, "the heading", func() bool { return p.sees("qits-1") || p.sees("adhoc-one") })
	p.types("hi")
	eventually(t, "the keys", func() bool { return has(b.inside.data(), "h") })
	// The question in the replay is old: this terminal must not answer it.
	if p.sees("\x1b[c") || p.sees("\x07") {
		t.Error("a question of the replay got through")
	}
	if err := resizePty(p.ours, 120, 40); err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGWINCH)
	eventually(t, "the new size", func() bool {
		b.inside.mu.Lock()
		defer b.inside.mu.Unlock()
		return slices.ContainsFunc(b.inside.frames, func(f map[string]any) bool { return f["cols"] == 120.0 })
	})
	p.types("\x1d") // detach
	if err := result(t, one); err != nil {
		t.Error(err)
	}
	box := b.docker.box(b.boxName("ws-7"))
	if box == nil || !box.running || !strings.Contains(b.errs.String(), "adhoc-one keeps running") {
		t.Error("detached is not stopped:", b.errs)
	}
	if len(spawned) != 1 || !slices.Equal(spawned[0], []string{"agents", "adhoc", "hold", "ws-7", "lease-1"}) {
		t.Error(spawned)
	}

	// A second one joins the workspace that runs.
	two := begins("adhoc-two")
	eventually(t, "the second agent, which knows of the first", func() bool { return p.sees("ready-command-agent-adhoc-two") && p.sees("F3 agent 2 of 2") })
	if b.docker.box(b.boxName("ws-7")) != box || b.docker.started != 2 { // the probe and the container
		t.Error("another container")
	}
	p.types("Q")
	eventually(t, "that it has ended", func() bool { return p.sees("adhoc-two has ended") })
	p.types("q")
	if err := result(t, two); err != nil {
		t.Error(err)
	}
	if !strings.Contains(b.errs.String(), "goes on with its other agents") || !box.running {
		t.Error(b.errs)
	}

	// The first one again, and it is the last.
	before := b.dials()
	three := opens("adhoc-one")
	eventually(t, "the first agent again", func() bool { return b.connectedAfter(before) })
	p.types("Q")
	if err := result(t, three); err != nil {
		t.Error(err)
	}
	if b.docker.box(b.boxName("ws-7")) != nil || b.cloud.state("lease-1") != stateExited || !strings.Contains(b.errs.String(), "last agent of workspace ws-7") {
		t.Error("the container stays:", b.errs)
	}

	// Its container comes back for a new lease, with the files.
	four := opens("adhoc-one")
	eventually(t, "a new container", func() bool { return b.cloud.state("lease-2") == stateRunning })
	eventually(t, "the terminal", func() bool { b.inside.mu.Lock(); defer b.inside.mu.Unlock(); return len(b.inside.dials) > before+1 })
	// The platform ends it.
	b.cloud.do(func() { b.cloud.leases["lease-2"] = stateEnding })
	if err := result(t, four); err == nil || !strings.Contains(err.Error(), "the platform stopped it") {
		t.Error(err)
	}
	if strings.Contains(b.errs.String(), secret) || strings.Contains(b.errs.String(), "access-one") {
		t.Error("a secret was said")
	}
}

func (b *bench) local(t *testing.T) *local {
	t.Helper()
	l := &local{call: b.call, all: service{b.call.Platform}}
	var err error
	if l.store, err = storeOf(b.call.Platform.Env); err != nil {
		t.Fatal(err)
	}
	if l.engine, err = engineOf(t.Context(), b.call.Platform.Env); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestALeaseThatIsStillEnding(t *testing.T) {
	b := newBench(t, echo)
	p := newPerson(t, b)
	b.cloud.do(func() {
		b.cloud.agents["a"] = &placed{ID: "a", Name: "adhoc-a", Project: "qits", Workspace: "ws-7", Lease: "old"}
		b.cloud.leases["old"] = stateEnding
	})
	l := b.local(t)
	b.line(map[string]any{})
	done := make(chan error, 1)
	go func() {
		at, _ := l.all.get(t.Context(), "a")
		from, err := prepare(t.Context(), b.call, "adhoc-a", "qits")
		if err == nil {
			err = l.open(t.Context(), at, from, false, false)
		}
		done <- err
	}()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-a") })
	p.types("\x1d")
	if err := <-done; err != nil {
		t.Error(err)
	}
	if b.cloud.state("old") != stateEnded {
		t.Error("the old lease:", b.cloud.state("old"))
	}
}

func TestAnAgentForAnItem(t *testing.T) {
	b := newBench(t, echo)
	open := func(values map[string]any) error {
		t.Helper()
		p := newPerson(t, b)
		b.line(values)
		done := make(chan error, 1)
		dials := len(b.inside.dials)
		go func() { done <- start(t.Context(), b.call) }()
		eventually(t, "a terminal", func() bool {
			b.inside.mu.Lock()
			defer b.inside.mu.Unlock()
			return len(b.inside.dials) > dials || len(done) > 0
		})
		p.types("\x1d")
		return <-done
	}
	b.cloud.stopping = 2 // the workspace's last container
	if err := open(map[string]any{"project": "qits", "work": "qits-5"}); err != nil {
		t.Error(err)
	}
	if !slices.Equal(b.cloud.patched, []string{`application/merge-patch+json {"assigneeId":"agent-made-up","assigneeType":"AGENT","expectedAssigneeId":null}`}) {
		t.Error(b.cloud.patched)
	}
	b.cloud.do(func() { b.cloud.assignee = "two" }) // a user, or an earlier agent, of the new one's name
	if err := open(map[string]any{"project": "qits", "work": "qits-5", "name": "two", "workspace": "ws-7"}); err != nil {
		t.Error(err)
	}
	if len(b.cloud.patched) != 1 || !strings.Contains(b.errs.String(), "qits-5 stays assigned to two") {
		t.Error("an item is taken from another", b.errs)
	}
	if err := open(map[string]any{"project": "qits", "workspace": "ws-99"}); err == nil || !strings.Contains(err.Error(), "does not have the files") {
		t.Error(err)
	}
	if err := open(map[string]any{"project": "qits", "workspace": "../x"}); err == nil || !strings.Contains(err.Error(), "looks like ws-18") {
		t.Error(err)
	}
}

func TestStopAndRemove(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() {
		for _, name := range []string{"one", "two"} {
			b.cloud.agents["id-"+name] = &placed{ID: "id-" + name, Name: name, Project: "qits", Workspace: "ws-7", Lease: "l1", Running: true}
		}
		b.cloud.agents["id-one"].Shown = "Ad hoc 1"
	})
	w, gone := b.up(t)
	do := func(f func(context.Context, *handwritten.Call) error, name string, force bool) error {
		b.line(map[string]any{"agent": name, "force": force})
		return f(t.Context(), b.call)
	}
	if err := do(stopAgent, "one", false); err != nil || !strings.Contains(b.errs.String(), "goes on with its other agents") {
		t.Error(err, b.errs)
	}
	if err := do(stopAgent, "one", false); err != nil || !strings.Contains(b.errs.String(), "Ad hoc 1 does not run") {
		t.Error(err, b.errs)
	}
	if err := do(stopAgent, "two", false); err != nil || b.docker.box(w.name) != nil {
		t.Fatal(err, "the container stays")
	}
	<-gone
	b.cloud.do(func() { b.cloud.leftover = true })
	if err := do(removeAgent, "one", false); err == nil || !strings.Contains(err.Error(), "Ad hoc 1 (one) has work") || !strings.Contains(err.Error(), "2 commits are not pushed") || !strings.Contains(err.Error(), "--force") {
		t.Error(err)
	}
	if err := do(removeAgent, "one", true); err != nil || b.docker.volumes[w.filesVolume()] == nil || !strings.Contains(b.errs.String(), "Ad hoc 1 (one) is removed.") {
		t.Error(err, "the files of the other agent are gone")
	}
	if err := do(removeAgent, "two", true); err != nil || len(b.docker.volumes) != 0 || w.about().Lease != "" {
		t.Error(err, b.docker.volumes)
	}
	if err := do(removeAgent, "two", true); err == nil {
		t.Error("nobody is there")
	}
}

func TestAnAgentOfAnotherMachine(t *testing.T) {
	b := newBench(t, nobody)
	newPerson(t, b)
	b.cloud.agents["a"] = &placed{ID: "a", Name: "adhoc-a", Project: "qits", Workspace: "ws-3", Session: "s", Host: "the-laptop"}
	b.line(map[string]any{"agent": "adhoc-a"})
	if err := restore(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "in workspace ws-3 on the-laptop") {
		t.Error(err)
	}
	if len(b.cloud.leases) != 0 {
		t.Error("it asked for a lease that nobody claims")
	}
}

func TestANewAgentThatNeverRan(t *testing.T) {
	b := newBench(t, nobody)
	newPerson(t, b)
	b.docker.refuse["POST /containers/create"] = "no space left"
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	if err := start(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Error(err)
	}
	if len(b.cloud.agents) != 0 || len(b.docker.volumes) != 0 {
		t.Error("something of it stays")
	}
}

func TestHowItIsCalled(t *testing.T) {
	b := newBench(t, nobody)
	for _, c := range []struct {
		values map[string]any
		want   string
	}{
		{map[string]any{"name": "Bad"}, "no name for an agent"},
		{map[string]any{"memory": "much"}, "--memory"},
		{map[string]any{"memory": "100m"}, "at least 512 MB"},
		{map[string]any{}, "interactive terminal"},
	} {
		b.line(c.values)
		if err := start(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Error(c.values, err)
		}
	}
	// A platform without the API.
	b.call.Platform.Env["QITS_WORKSPACES_URL"] = b.inside.URL
	if _, err := (service{b.call.Platform}).list(t.Context()); err == nil {
		t.Error("401 is an error")
	}
}

func TestTheProcessThatHolds(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	b.line(map[string]any{"workspace": "ws-7", "lease": "l1"})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 2)
	go func() { done <- holdLease(ctx, b.call) }()
	eventually(t, "a report", func() bool { return b.cloud.state("l1") == stateRunning })
	if err := holdLease(ctx, b.call); err != nil { // the second one is not needed
		t.Error(err)
	}
	// The workspace starts again with another lease, and it follows.
	if err := w.finish(t.Context(), stateEnded, "stopped", nil, false); err != nil {
		t.Error(err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
	for _, bad := range []map[string]any{{"workspace": "../x", "lease": "l"}} {
		b.line(bad)
		if err := holdLease(ctx, b.call); err == nil {
			t.Error(bad)
		}
	}
}
