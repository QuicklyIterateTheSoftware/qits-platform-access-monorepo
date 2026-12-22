package adhoc

import (
	"context"
	"encoding/json"
	"errors"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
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
}

func localOf(ctx context.Context, call *handwritten.Call, s store) (*local, error) {
	l := &local{call: call, store: s, all: service{call.Platform}}
	if text := call.Text("memory"); text != "" {
		var err error
		if l.memory, err = size(text); err != nil {
			return nil, failure.Usagef("--memory: %v.", err)
		}
		if l.memory < leastMemory {
			return nil, failure.Usagef("--memory: an agent needs at least %d MB.", leastMemory>>20)
		}
	}
	if _, _, _, _, err := screenOf(call); err != nil {
		return nil, err
	}
	var err error
	l.engine, err = engineOf(ctx, call.Platform.Env)
	return l, err
}

// new starts a new agent, in the workspace that is wanted.
func (l *local) new(ctx context.Context, name string) error {
	from, err := prepare(ctx, l.call, name, l.call.Text("project"))
	if err != nil {
		return err
	}
	wanted := l.call.Text("workspace")
	switch wanted {
	case "new":
		wanted = ""
	case "":
		if wanted, err = l.running(ctx, from.slug); err != nil {
			return err
		}
		if wanted != "" {
			l.call.Warn("The agent joins workspace %s, which runs on this machine. --workspace new makes another.", wanted)
		}
	}
	at, err := l.all.create(ctx, from.project, name, wanted)
	if err != nil {
		return err
	}
	return l.open(ctx, at, from, true)
}

// running is a workspace of the project that runs here, or "".
func (l *local) running(ctx context.Context, project string) (string, error) {
	agents, err := l.all.list(ctx)
	if err != nil {
		return "", err
	}
	for _, one := range agents {
		if !one.Running || one.Project != project || one.Lease == "" {
			continue
		}
		w, err := workspaceOf(l.call.Platform, l.engine, l.store, one.Workspace, one.Lease)
		if err != nil {
			continue
		}
		found, err := l.engine.inspect(ctx, w.name)
		if err == nil && found != nil && found.State.Running && found.Config.Labels[labelLease] == one.Lease {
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
	if at, err = l.all.start(ctx, at.ID); err != nil && failureStatus(err) != 409 {
		return err
	}
	return l.open(ctx, at, from, false)
}

func failureStatus(err error) int {
	var refused *failure.Error
	if errors.As(err, &refused) {
		return refused.Status
	}
	return 0
}

const mostStarts = 10

var waitStart = 2 * time.Second

// place starts the workspace of the agent. A lease that is over gives way to a
// new one, and the last one may still be ending.
func (l *local) place(ctx context.Context, at placed) (*workspace, placed, error) {
	var last error
	for range mostStarts {
		if at.Lease != "" {
			w, err := workspaceOf(l.call.Platform, l.engine, l.store, at.Workspace, at.Lease)
			if err != nil {
				return nil, at, err
			}
			if err = w.up(ctx, l.call, at, l.memory); err == nil {
				return w, at, nil
			} else if !errors.Is(err, errAgain) {
				return nil, at, err
			}
			last = failure.Failedf("The lease of workspace %s ended at once.", at.Workspace)
		}
		pause(ctx, waitStart)
		if ctx.Err() != nil {
			return nil, at, ctx.Err()
		}
		next, err := l.all.start(ctx, at.ID)
		switch {
		case err == nil:
			at = next
		case failureStatus(err) == 409:
			last, at.Lease = err, ""
		default:
			return nil, at, err
		}
	}
	if last == nil {
		last = failure.Failedf("qits-workspaces gave workspace %s no lease.", at.Workspace)
	}
	return nil, at, last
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
			_ = l.all.remove(context.WithoutCancel(ctx), at.ID)
		} else {
			later()
		}
		if ctx.Err() != nil {
			return failure.Failedf("Stopped.")
		}
		return err
	}
	// It keeps the lease when no terminal is open any more.
	if call.Spawn != nil {
		call.Spawn("agents", "adhoc", "hold", w.id, w.lease.id)
	}
	held, release := context.WithCancel(context.WithoutCancel(ctx))
	gone := make(chan struct{})
	go func() { w.hold(held); close(gone) }()
	defer func() { release(); <-gone }()

	call.Warn("Waiting for %s in workspace %s …", at.Name, w.id)
	command, err := w.waitFor(ctx, l.all, at.ID)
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
	kept, r := l.record(at, from)
	a := &agent{call: call, in: in, out: out, save: kept, record: r, source: from, placed: true, width: width, height: height,
		input: make(chan []byte, 1024), head: head{name: at.Name, landing: from.landing}}
	a.head.render(width, height)
	shown, leave := context.WithCancel(ctx)
	defer leave()
	there := attachTo(shown, w, at.ID, command, width, height-a.head.height)
	a.term = there
	if err := a.show(shown, nil); err != nil {
		return err
	}
	leave()
	switch {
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
	if err := w.finish(ctx, stateEnded, "its last agent is stopped", nil, false); err != nil {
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
			r.Requests = before.Requests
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
	for {
		w.hold(ctx)
		a := w.about()
		if ctx.Err() != nil || a.Lease == w.lease.id || a.Ended != "" || a.Lease == "" {
			return nil
		}
		w.lease.id = a.Lease // the workspace was started again
	}
}

// titled is the agent as the picker shows it.
func titled(at placed) session {
	where := "in workspace " + at.Workspace
	if at.Host != "" {
		where += " on " + safetext.Line(at.Host)
	}
	if at.Running {
		where += ", runs"
	}
	return session{id: at.ID, title: at.Title, folder: where, used: at.Used, placed: &at}
}
