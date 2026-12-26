package adhoc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// local is what a run in a workspace needs of this machine and the platform.
type local struct {
	call   *handwritten.Call
	store  store
	engine *engine
	all    workspaces
	memory int64
	asked  extras
	wide   bool // the platform's own agents too
	refill bool // of the workspace that is opened first
}

func localOf(ctx context.Context, call *handwritten.Call, s store) (*local, error) {
	l := &local{call: call, store: s, all: service{call.Platform}, asked: extras{Docker: call.On("docker"), Kvm: call.On("kvm")}, wide: true, refill: call.On("refill")}
	if text := call.Text("memory"); text != "" {
		var err error
		if l.memory, err = size(text); err != nil {
			return nil, failure.Usagef("--memory: %v.", err)
		}
		if l.memory < leastMemory {
			return nil, failure.Usagef("--memory: an agent needs at least %d MB.", leastMemory>>20)
		}
	}
	if err := l.asked.possible(); err != nil {
		return nil, err
	}
	if _, _, _, _, err := screenOf(call); err != nil {
		return nil, err
	}
	var err error
	l.engine, err = engineOf(ctx, call.Platform.Env)
	return l, err
}

var errNoAdmin = failure.Failedf("This platform cannot start admin agents yet: it made a normal one, which qits does not open. Try again when qits-workspaces is updated.")

// new starts a new agent, in the workspace that is wanted.
func (l *local) new(ctx context.Context, name string) error {
	from, err := prepare(ctx, l.call, name, l.call.Text("project"))
	if err != nil {
		return err
	}
	item := l.call.Text("work")
	mine := false // the item is free
	if item != "" {
		found, err := answer.Get(ctx, l.call.Platform, "projects", answer.Path("/projects/api/work/{}", item))
		if err != nil {
			return err
		}
		if other := found.Text("assignee"); other != "" { // also one of this name: the agent is new, so it is another
			l.call.Warn("%s stays assigned to %s.", item, safetext.Line(other))
		} else {
			mine = true
		}
	}
	where := l.call.Text("workspace")
	switch where {
	case "new":
		where = ""
	case "":
		if where, err = l.running(ctx, from.slug); err != nil {
			return err
		}
		if where != "" {
			l.call.Warn("The agent joins workspace %s, which runs on this machine. --workspace new makes another.", where)
		}
	default:
		if where, err = l.known(ctx, where); err != nil {
			return err
		}
	}
	if where == "" { // before the platform makes a workspace that cannot start
		if _, err := l.engine.mirrored(ctx, l.call.Platform); err != nil {
			return err
		}
	} else {
		if w, err := workspaceOf(l.call.Platform, l.engine, l.store, where, ""); err == nil {
			w.syncIfRunning(ctx)
		}
	}
	at, err := l.patient(ctx, func() (placed, error) {
		return l.all.create(ctx, wanted{Project: from.slug, Name: name, Workspace: where, Work: item, Harness: strings.ToUpper(strings.TrimSpace(l.call.Text("harness"))), Admin: l.call.On("admin")})
	})
	if err != nil {
		return err
	}
	if l.call.On("admin") && !at.Admin { // a service of before qits-5065 ignores the wish
		l.forget(context.WithoutCancel(ctx), at, true)
		return errNoAdmin
	}
	from.name = at.Name
	if mine { // the tile and the notices follow the assignee
		if _, err := answer.Call(ctx, l.call.Platform, platform.Request{App: "projects", Method: http.MethodPatch, Path: answer.Path("/projects/api/work/{}", item),
			Header: http.Header{"Content-Type": {"application/merge-patch+json"}}}, map[string]any{"assigneeType": "AGENT", "assigneeId": at.ID, "expectedAssigneeId": nil}); err != nil {
			l.call.Warn("%s is not assigned to %s: %v", item, at.Name, err)
		}
	}
	return l.open(ctx, at, from, true)
}

// patient tries again while the last container of the workspace still stops.
func (l *local) patient(ctx context.Context, ask func() (placed, error)) (at placed, err error) {
	for range mostStarts {
		if at, err = ask(); codeOf(err) != codeStillStopping {
			return at, err
		}
		pause(ctx, waitStart)
		if ctx.Err() != nil {
			return at, ctx.Err()
		}
	}
	return at, err
}

func (l *local) workspace(at placed) (*workspace, error) {
	w, err := workspaceOf(l.call.Platform, l.engine, l.store, at.Workspace, at.Lease)
	if err == nil {
		w.has = l.asked
	}
	return w, err
}

// known is the label of a workspace that this machine has.
func (l *local) known(ctx context.Context, id string) (string, error) {
	w, err := workspaceOf(l.call.Platform, l.engine, l.store, id, "")
	if err != nil {
		return "", failure.Usagef("'%s' is no workspace: it looks like ws-18.", safetext.Line(id))
	}
	if here, err := w.here(ctx); err != nil {
		return "", err
	} else if !here {
		return "", failure.Failedf("This machine does not have the files of workspace %s.", id)
	}
	if has := w.about().extras; !has.covers(l.asked) {
		found, err := l.engine.inspect(ctx, w.name)
		if err == nil && found != nil && found.State.Running {
			return "", w.lacks(l.asked)
		}
	} else if has.Docker && !l.asked.Docker {
		l.call.Warn("Workspace %s was made with --docker: the agent can use this machine's Docker too.", id)
	}
	return id, nil
}

// running is a workspace of the project that runs here, with what is asked
// for, or "".
func (l *local) running(ctx context.Context, project string) (string, error) {
	agents, err := l.all.list(ctx)
	if err != nil {
		return "", err
	}
	for _, one := range agents {
		if !one.Running || one.Project != project || one.Lease == "" {
			continue
		}
		w, err := l.workspace(one)
		if err != nil {
			continue
		}
		found, err := l.engine.inspect(ctx, w.name)
		if err == nil && found != nil && found.State.Running && found.Config.Labels[labelLease] == one.Lease && w.about().fits(l.asked) {
			return one.Workspace, nil
		}
	}
	return "", nil
}

// restore opens an agent again.
func (l *local) restore(ctx context.Context, at placed) error {
	from, err := prepare(ctx, l.call, at.Name, at.Project)
	if err != nil {
		return err
	}
	w, err := l.workspace(at)
	if err != nil {
		return err
	}
	here, err := w.here(ctx)
	if err != nil {
		return err
	}
	if !here && at.Session != "" { // it ran, but not here
		where := "another machine"
		if at.Host != "" {
			where = at.Host
		}
		return failure.Failedf("The files of %s are in workspace %s on %s. Restore it there.", at.Name, at.Workspace, where)
	}
	w.syncIfRunning(ctx)
	if at, err = l.patient(ctx, func() (placed, error) { return l.all.start(ctx, at.ID) }); err != nil {
		return err
	}
	return l.open(ctx, at, from, false)
}

const mostStarts = 30

var waitStart = 2 * time.Second

// place starts the workspace of the agent. A lease that is over gives way to a
// new one.
func (l *local) place(ctx context.Context, at placed) (*workspace, placed, error) {
	for range 3 {
		if at.Lease != "" {
			w, err := l.workspace(at)
			if err != nil {
				return nil, at, err
			}
			w.refill = l.refill
			if err = w.up(ctx, l.call, l.memory); !errors.Is(err, errAgain) {
				return w, at, err
			}
		}
		pause(ctx, waitStart)
		next, err := l.patient(ctx, func() (placed, error) { return l.all.start(ctx, at.ID) })
		if err != nil {
			return nil, at, err
		}
		at = next
	}
	return nil, at, failure.Failedf("Workspace %s has no lease that lasts. Try again.", at.Workspace)
}

// open shows the agent's terminal below the heading.
func (l *local) open(ctx context.Context, at placed, from source, made bool) error {
	call := l.call
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	later := func() { call.Warn("Restore this agent with: qits agents adhoc restore %s", at.Name) }
	w, at, err := l.place(ctx, at)
	if err != nil {
		if made { // it never ran
			l.forget(context.WithoutCancel(ctx), at, false)
		} else {
			later()
		}
		if ctx.Err() != nil {
			return failure.Failedf("Stopped.")
		}
		return err
	}
	// It keeps the lease when no terminal is open any more.
	defer keepsHold(ctx, w, call.Spawn)()
	held, release := context.WithCancel(context.WithoutCancel(ctx))
	gone := make(chan struct{})
	holder := *w
	holder.replaces(call, l.all)
	go func() { holder.holdOn(held); close(gone) }()
	defer func() { release(); <-gone }()

	call.Warn("Waiting for %s in workspace %s …", at.Name, w.id)
	shows := progressOn(call.Err)
	watched, seen := context.WithCancel(ctx)
	still := make(chan struct{})
	go func() { w.showStart(watched, shows, at.ID); close(still) }()
	command, err := w.waitFor(ctx, l.all, at.ID, func(phase string) {
		if phase == "STARTING" { // it begins with the agent's checkout
			shows.reach(stageCheckout)
		}
	})
	if err == nil {
		shows.reach(stageOpen)
	}
	shows.close()
	seen()
	<-still
	if err != nil {
		later()
		if ctx.Err() != nil {
			return failure.Failedf("Stopped waiting. The agent keeps running.")
		}
		return err
	}
	in, out, width, height, err := screenOf(call)
	if err != nil {
		return err
	}
	at.Command = command
	shown, leave := context.WithCancel(ctx)
	defer leave()
	a := &agent{call: call, in: in, out: out, source: from, placed: true, width: width, height: height, head: head{landing: from.landing, number: 1}, crew: newCrew(shown, l)}
	if made && at.Harness != "" {
		a.crew.lastHarness = at.Harness
	}
	defer a.crew.holds.Wait()
	a.crew.entered = at.Workspace // its background process is started above
	if call.On("update") {
		a.goesOn, a.goesOnUntil = w.id, time.Now().Add(goOnWithin)
	}
	a.turn(opened{at: at, site: w, source: from})
	if err := a.show(shown, nil); err != nil {
		return err
	}
	leave()
	return l.closed(ctx, a)
}

// keepsHold starts the background process of the workspace, in place of one of
// another qits: that one would go on in its old way for as long as the container
// runs. The old one may take seconds to end, so nobody waits, but qits must not
// close in between: wait is for that.
func keepsHold(ctx context.Context, w *workspace, spawn func(...string)) (wait func()) {
	if spawn == nil {
		return func() {}
	}
	ctx, done := context.WithoutCancel(ctx), make(chan struct{})
	go func() {
		defer close(done)
		lock, err := private.TryAcquire(w.file(".start.lock"))
		if err != nil || lock == nil { // somebody replaces the container, and the process too
			spawn("agents", "adhoc", "hold", w.id, w.lease.id)
			return
		}
		defer lock.Release()
		w.takeOver(ctx, spawn)
	}()
	return func() { <-done }
}

// closed says how it goes on after the last terminal that was shown.
func (l *local) closed(ctx context.Context, a *agent) error {
	call, at, there := l.call, a.crew.at, a.crew.term
	over := make(chan struct{})
	go func() { a.crew.updates.Wait(); close(over) }()
	select {
	case <-over:
	case <-time.After(time.Second):
		call.Warn("The update of the workspace has begun. qits closes once the new container runs.")
		<-over
	}
	if a.restart != nil {
		return a.restart
	}
	later := func() { call.Warn("Restore this agent with: qits agents adhoc restore %s", at.Name) }
	w := a.crew.w
	switch {
	case at.ID == "" || a.wait != nil || w == nil && (a.detached || ctx.Err() != nil):
		if len(a.crew.places) == 0 {
			call.Warn("Closed. No agent runs any more.")
			return nil
		}
		call.Warn("Closed. All agents go on working. `qits agents open` shows them again.")
		return nil
	case a.crew.over && w != nil && a.crew.others():
		call.Warn("%s is stopped. Workspace %s goes on with its other agents.", at.Name, w.id)
		later()
		return nil
	case a.detached || ctx.Err() != nil:
		call.Warn("Detached: %s keeps running in workspace %s.", at.Name, w.id)
		later()
		return nil
	case there.failure != nil:
		later()
		return failure.Failedf("Workspace %s ended: %s.", w.id, w.ending())
	}
	return l.stopped(context.WithoutCancel(ctx), w, at)
}

// forget deletes a new agent that never ran. One that may have begun by itself,
// in a workspace that runs, takes force.
func (l *local) forget(ctx context.Context, at placed, force bool) {
	last, err := l.all.remove(ctx, at.ID, force)
	if err != nil {
		l.call.Warn("%s never ran and is still there: %v", at.Name, err)
		return
	}
	if w, err := l.workspace(at); err == nil && last {
		if err := w.clear(ctx); err != nil {
			l.call.Warn("%v", err)
		}
	}
}

// stopAgent is `qits agents adhoc stop`.
func stopAgent(ctx context.Context, call *handwritten.Call) error {
	l, at, err := localAgent(ctx, call)
	if err != nil {
		return err
	}
	w, err := l.workspace(at)
	if err != nil {
		return err
	}
	if !at.Running {
		call.Warn("%s does not run.", at.Name)
		return nil
	}
	return l.stopped(ctx, w, at)
}

// removeAgent is `qits agents adhoc remove`.
func removeAgent(ctx context.Context, call *handwritten.Call) error {
	l, at, err := localAgent(ctx, call)
	if err != nil {
		return err
	}
	last, err := l.all.remove(ctx, at.ID, call.On("force"))
	if codeOf(err) == codeLeftoverWork {
		return failure.Failedf("%s has work that is nowhere else, or its workspace cannot be asked: %v\nRestore it and push the work, or add --force to lose it.", at.Name, err)
	}
	if err != nil {
		return err
	}
	w, err := l.workspace(at)
	if err != nil {
		return err
	}
	if !last {
		call.Warn("%s is removed. Workspace %s stays for its other agents.", at.Name, at.Workspace)
		return nil
	}
	if err := w.clear(ctx); err != nil {
		return failure.Failedf("%s is removed, but this machine still has something of it. %v", at.Name, err)
	}
	call.Warn("%s was the last agent of workspace %s: both are removed, with the container and its files on this machine.", at.Name, at.Workspace)
	return nil
}

// localAgent is the agent that the command names.
func localAgent(ctx context.Context, call *handwritten.Call) (*local, placed, error) {
	l := &local{call: call, all: service{call.Platform}}
	var err error
	if l.store, err = storeOf(call.Platform.Env); err != nil {
		return nil, placed{}, err
	}
	at, err := l.all.get(ctx, call.Text("agent"))
	if err != nil {
		return nil, at, err
	}
	l.engine, err = engineOf(ctx, call.Platform.Env)
	return l, at, err
}

// stopped says that the person ended the agent. The container goes with the
// last one.
func (l *local) stopped(ctx context.Context, w *workspace, at placed) error {
	defer l.call.Warn("Restore this agent with: qits agents adhoc restore %s", at.Name)
	if err := l.all.stop(ctx, at.ID); err != nil {
		return failure.Failedf("The agent ended, but qits-workspaces did not take it: %v", err)
	}
	agents, err := l.all.list(ctx)
	if err != nil {
		return failure.Failedf("The agent ended. Whether another one runs in workspace %s is not known, so it goes on: %v", w.id, err)
	}
	if slices.ContainsFunc(agents, func(one placed) bool { return one.Workspace == at.Workspace && one.ID != at.ID && one.Running }) {
		l.call.Warn("%s is stopped. Workspace %s goes on with its other agents.", at.Name, w.id)
		return nil
	}
	if err := w.finish(ctx, stateExited, "its last agent is stopped", nil, false); err != nil {
		return err
	}
	l.call.Warn("%s was the last agent of workspace %s, so its container is stopped. Its files stay on this machine.", at.Name, w.id)
	return nil
}

// record is what the heading has to know from an earlier run.
func (l *local) record(at placed, from source) (save func(), r *record) {
	folder := store(filepath.Join(string(l.store), "workspaces", "agents"))
	r = &record{Name: at.Name, Project: from.slug, Seen: time.Now()}
	if err := private.Folder(string(folder)); err != nil {
		return func() {}, r
	}
	if raw, _, err := private.Read(folder.file(at.Name, ".json")); err == nil {
		var before record
		if json.Unmarshal(raw, &before) == nil {
			r.Requests = slices.DeleteFunc(before.Requests, func(id string) bool { return !qualified.MatchString(id) })
			if !before.Seen.IsZero() {
				r.Seen = before.Seen
			}
		}
	}
	return func() { _ = folder.write(r) }, r
}

// holdLease is `qits agents adhoc hold`: the process that goes on when the
// last terminal of a workspace is closed.
func holdLease(ctx context.Context, call *handwritten.Call) error {
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	e, err := engineOf(ctx, call.Platform.Env)
	if err != nil {
		return err
	}
	w, err := workspaceOf(call.Platform, e, s, call.Text("workspace"), call.Text("lease"))
	if err != nil {
		return err
	}
	var lock *private.Lock
	for range 3 { // one that is about to end may hold it still
		if lock, err = private.TryAcquire(w.file(".background.lock")); err != nil {
			return failure.Failedf("Cannot lock workspace %s: %v", w.id, err)
		}
		if lock != nil {
			break
		}
		pause(ctx, waitLook)
	}
	if lock == nil { // another one waits already; it follows each new lease
		return nil
	}
	defer lock.Release()
	w.replaces(call, service{call.Platform})
	w.holdOn(ctx) // it follows each new start of the workspace
	return nil
}

// titled is the agent as the picker shows it.
func titled(at placed) session {
	where := "workspace " + at.Workspace
	if at.Host != "" {
		where += " on " + at.Host
	}
	title := "stopped"
	if at.Running {
		title = "runs"
	}
	if at.Admin {
		title = "admin agent · " + title
	}
	if len(at.Work) > 0 {
		title += " · " + strings.Join(at.Work, " · ")
	}
	return session{id: at.ID, title: title, folder: where, used: at.Used, placed: &at}
}
