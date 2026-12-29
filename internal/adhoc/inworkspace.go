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
	fresh := where == ""
	if fresh { // before the platform makes a workspace that cannot start
		if _, err := l.engine.mirrored(ctx, l.call.Platform); err != nil {
			return err
		}
	} else {
		if w, err := workspaceOf(l.call.Platform, l.engine, l.store, where, ""); err == nil {
			w.resolveLegacy(ctx)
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
		l.forget(context.WithoutCancel(ctx), at, true, fresh)
		return errNoAdmin
	}
	from.name = at.Name
	if mine { // the tile and the notices follow the assignee
		if _, err := answer.Call(ctx, l.call.Platform, platform.Request{App: "projects", Method: http.MethodPatch, Path: answer.Path("/projects/api/work/{}", item),
			Header: http.Header{"Content-Type": {"application/merge-patch+json"}}}, map[string]any{"assigneeType": "AGENT", "assigneeId": at.ID, "expectedAssigneeId": nil}); err != nil {
			l.call.Warn("%s is not assigned to %s: %v", item, at.called(), err)
		}
	}
	return l.open(ctx, at, from, true, fresh)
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

func (l *local) newWorkspace(at placed) (*workspace, error) {
	w, err := workspaceScoped(l.call.Platform, l.engine, l.store, at.Workspace, at.Lease)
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
	w.resolveLegacy(ctx)
	if err := w.checkLegacyAmbiguous(ctx, ""); err != nil {
		return "", err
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
	w.resolveLegacy(ctx)
	if err := w.checkLegacyAmbiguous(ctx, ""); err != nil {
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
		return failure.Failedf("The files of %s are in workspace %s on %s. Restore it there.", at.called(), at.Workspace, where)
	}
	w.syncIfRunning(ctx)
	if at, err = l.patient(ctx, func() (placed, error) { return l.all.start(ctx, at.ID) }); err != nil {
		return err
	}
	return l.open(ctx, at, from, false, false)
}

const mostStarts = 30

var waitStart = 2 * time.Second

// place starts the workspace of the agent. A lease that is over gives way to a
// new one.
func (l *local) place(ctx context.Context, at placed, fresh bool) (*workspace, placed, error) {
	for range 3 {
		if at.Lease != "" {
			var w *workspace
			var err error
			if fresh {
				w, err = l.newWorkspace(at)
			} else {
				w, err = l.workspace(at)
			}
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
func (l *local) open(ctx context.Context, at placed, from source, made, fresh bool) error {
	call := l.call
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	later := func() { call.Warn("Restore this agent with: qits agents adhoc restore %s", at.Name) }
	w, at, err := l.place(ctx, at, fresh)
	if err != nil {
		if made { // it never ran
			l.forget(context.WithoutCancel(ctx), at, false, fresh)
		} else {
			later()
		}
		if ctx.Err() != nil {
			return failure.Failedf("Stopped.")
		}
		return err
	}
	shown, leave := context.WithCancel(ctx)
	defer leave()
	crew := newCrew(shown, l)
	defer crew.kept(ctx)
	crew.keeps(w) // it keeps the lease when no terminal is open any more
	held, release := context.WithCancel(context.WithoutCancel(ctx))
	gone := make(chan struct{})
	holder := *w
	holder.replaces(call, l.all)
	go func() { holder.holdOn(held); close(gone) }()
	defer func() { release(); <-gone }()

	call.Warn("Waiting for %s in workspace %s …", at.called(), w.id)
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
	a := &agent{call: call, in: in, out: out, source: from, width: width, height: height, head: head{landing: from.landing, number: 1}, crew: crew}
	if made && at.Harness != "" {
		crew.lastHarness = at.Harness
	}
	crew.entered = at.Workspace // its background process is started above
	if call.On("update") {
		a.goesOn, a.goesOnUntil = w.id, time.Now().Add(goOnWithin)
	}
	a.turn(opened{at: at, site: w, source: from})
	return l.run(ctx, shown, leave, a)
}

// keepsHold starts the background process of the workspace, in place of one of
// another qits: that one would go on in its old way for as long as the container
// runs. The old one may take seconds to end, so nobody waits, but qits must not
// close in between: wait is for that. When the context ends, the new one starts
// at once, and itself waits for the old one.
func keepsHold(ctx context.Context, w *workspace, spawn func(...string)) (wait func()) {
	if spawn == nil {
		return func() {}
	}
	done := make(chan struct{})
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

// forget removes a new agent that never ran. One that may have begun by itself,
// in a workspace that runs, takes force.
func (l *local) forget(ctx context.Context, at placed, force, fresh bool) {
	last, err := l.all.remove(ctx, at.ID, force)
	if err != nil {
		l.call.Warn("%s never ran and is still there: %v", at.called(), err)
		return
	}
	if !last {
		return
	}
	var w *workspace
	if fresh {
		w, err = l.newWorkspace(at)
	} else {
		w, err = l.workspace(at)
	}
	if err == nil {
		clear := func(ctx context.Context) (bool, error) { return w.clearOf(ctx, at.Lease, 0) }
		if _, err := w.clearSoon(ctx, clear, func(what string) { l.call.Warn("%s never ran and is removed. %s", at.called(), what) }); err != nil {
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
		call.Warn("%s does not run.", at.called())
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
	if call.On("force") && call.On("resolve") {
		return failure.Usagef("--resolve keeps the work and --force loses it: take one of them.")
	}
	var last bool
	if call.On("resolve") {
		var gone bool
		if gone, last, err = l.all.resolve(ctx, at.ID); err == nil && !gone {
			call.Warn("%s was told what is not pushed. It pushes or discards that, and the platform removes it once it is idle and nothing is left. "+
				"If something is left, it stays, and `qits agents adhoc list` says why. A message to it calls the removal off.", at.full())
			return nil
		}
	} else {
		last, err = l.all.remove(ctx, at.ID, call.On("force"))
	}
	if code := codeOf(err); code == codeLeftoverWork || resolvable(at, code) {
		what := "Restore it and push the work"
		if resolvable(at, code) {
			what = "Add --resolve to have the agent push or discard it, and be removed then"
		}
		return failure.Failedf("%s has work that is nowhere else, or its workspace cannot be asked: %v\n%s, or add --force to lose it.", at.full(), err, what)
	}
	if err != nil {
		return err
	}
	w, err := l.workspace(at)
	if err != nil {
		return err
	}
	if !last {
		call.Warn("%s is removed. Workspace %s stays for its other agents.", at.full(), at.Workspace)
		return nil
	}
	cleared, err := w.clearSoon(ctx, w.clearOwned, func(what string) { call.Warn("%s is removed. %s", at.full(), what) })
	if err != nil {
		return failure.Failedf("%s is removed, but this machine still has something of it. %v", at.full(), err)
	}
	if cleared {
		call.Warn("%s was the last agent of workspace %s: both are removed, with the container and its files on this machine.", at.full(), at.Workspace)
		return nil
	}
	doubt := ""
	waiting(func() { doubt = w.inDoubt(ctx) }, func() { call.Warn("%s is removed. Waiting for Docker.", at.full()) })
	call.Warn("%s was the last agent of workspace %s: both are removed.%s", at.full(), at.Workspace, doubt)
	return nil
}

// localAgent is the agent that the command names.
func localAgent(ctx context.Context, call *handwritten.Call) (*local, placed, error) {
	l := &local{call: call, all: service{call.Platform}}
	var err error
	if l.store, err = storeOf(call.Platform.Env); err != nil {
		return nil, placed{}, err
	}
	clearRemoved(ctx, call)
	at, err := l.all.get(ctx, call.Text("agent"))
	if err != nil {
		return nil, at, err
	}
	asking, end := context.WithTimeout(ctx, clearLimit)
	defer end()
	waiting(func() { l.engine, err = engineOf(asking, call.Platform.Env) }, func() { call.Warn("Waiting for Docker.") })
	return l, at, err
}

// stopped says that the person ended the agent. The container goes with the
// last one.
func (l *local) stopped(ctx context.Context, w *workspace, at placed) error {
	defer l.call.Warn("Restore this agent with: qits agents adhoc restore %s", at.Name)
	if _, err := l.all.stop(ctx, at.ID, at.Command); err != nil { // empties says when it runs again
		return failure.Failedf("The agent ended, but qits-workspaces did not take it: %v", err)
	}
	return l.empties(ctx, w, at, func(what string, do func()) bool {
		waiting(do, func() { l.call.Warn("Waiting for %s.", what) })
		return true
	})
}

// empties stops the container of an agent that is stopped, when no other one
// runs in it. The platform has said so right before; on any doubt the container
// goes on. step does one thing, and says whether it waited for its end.
func (l *local) empties(ctx context.Context, w *workspace, at placed, step func(what string, do func()) bool) error {
	asking, end := context.WithTimeout(ctx, closing)
	defer end()
	var all []placed
	var err error
	unknown := at.called() + " is stopped. Whether another agent runs in workspace " + w.id + " is not known, so its container goes on"
	if !step("the list of the agents that run", func() { all, err = l.all.list(asking) }) {
		return failure.Failedf("%s.", unknown)
	}
	if err != nil {
		return failure.Failedf("%s: %v", unknown, err)
	}
	all = slices.DeleteFunc(all, func(one placed) bool { return one.Workspace != at.Workspace || !one.Running })
	switch {
	case slices.ContainsFunc(all, func(one placed) bool { return one.ID == at.ID }): // somebody has started it again since
		l.call.Warn("%s runs again, so workspace %s goes on.", at.called(), w.id)
		return nil
	case len(all) > 0:
		l.call.Warn("%s is stopped. Workspace %s goes on with its other agents.", at.called(), w.id)
		return nil
	}
	var left *inspected
	var unseen error
	ending, stop := w.limited(ctx) // another process may have the workspace
	defer stop()
	if !step("the end of the container of workspace "+w.id, func() {
		if err = w.finish(ending, stateExited, "its last agent is stopped", nil, false); err == nil { // its background process goes on with it
			left, unseen = w.engine.inspect(ctx, w.name)
		}
	}) || unseen != nil || left != nil && left.State.Running { // finish does not say what Docker refused
		return failure.Failedf("%s is stopped. It is not known whether the container of workspace %s is stopped too.", at.called(), w.id)
	}
	if err != nil {
		return failure.Failedf("%s is stopped, but maybe not the container of workspace %s: %v", at.called(), w.id, err)
	}
	l.call.Warn("%s was the last agent of workspace %s, so its container is stopped. Its files stay on this machine.", at.called(), w.id)
	return nil
}

// leftBehind says that this machine still has the files of a workspace that is
// gone, unless it may delete them: its last agent was removed elsewhere. late
// is that of clearSoon.
func (l *local) leftBehind(ctx context.Context, w *workspace, late func(what string)) error {
	all, err := l.all.list(ctx)
	if err != nil || slices.ContainsFunc(all, func(one placed) bool { return one.Workspace == w.id }) {
		return nil
	}
	if here, err := w.here(ctx); err != nil || !here {
		return nil
	}
	if cleared, err := w.clearSoon(ctx, w.clearRemoved, late); cleared || err != nil {
		return err
	}
	return failure.Failedf("Its workspace %s was removed elsewhere. This deletes its files here: %s", w.id, w.volumesByHand(ctx))
}

// volumesByHand is the command that deletes the files of the workspace.
func (w *workspace) volumesByHand(ctx context.Context) string {
	command := "docker volume rm " + w.filesVolume() + " " + w.homeVolume()
	if hand := w.byHand(ctx); hand != "" { // the volume only names them
		command += " && " + hand
	}
	return command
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
	w.resolveLegacy(ctx)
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
	return session{title, where, at}
}
