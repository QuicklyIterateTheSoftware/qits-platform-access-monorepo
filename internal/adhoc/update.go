package adhoc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// The update that a person asks for is the replacement of replace.go without
// its wait for idle agents (qits-5151). Other processes may hold the workspace
// meanwhile, some of an older qits. What keeps them from taking the gap between
// the two containers for the end is the lock of the start: it is held from
// before the lease ends until the new container runs.
//
// kept.Replacing would not do here: an older qits that sees it goes on with the
// replacement itself, and its next step takes the new container away. The file
// .update says the same to this version alone.

// updating says that an update began: whoever holds the workspace goes on with
// it when the terminal that asked is gone.
func (w *workspace) updating() bool {
	_, err := os.Stat(w.file(".update"))
	return err == nil
}

func (w *workspace) setUpdating(on bool) {
	if on {
		_ = private.Write(w.file(".update"), nil)
	} else {
		_ = os.Remove(w.file(".update"))
	}
}

// notUpdated forgets an update that did not happen: the lease goes on, and
// nobody is at work on it.
func (w *workspace) notUpdated() {
	if !w.updating() {
		return
	}
	if lock, err := private.TryAcquire(w.file(".start.lock")); err == nil && lock != nil {
		w.setUpdating(false)
		lock.Release()
	}
}

// update replaces the container now. began is false when the old one goes on as
// before.
func (w *workspace) update(ctx context.Context, one placed, spawn func(...string), show *pending) (began bool, err error) {
	if err := w.fetch(ctx, one.Image, show); err != nil {
		return false, err
	}
	show.says("The old container stops")
	if began, err = w.updateLocked(ctx, one.ID, spawn, show); began && err != nil && ctx.Err() == nil {
		w.setUpdating(false)
		_ = w.finish(ctx, stateExited, "it was to be updated, but the new container did not start: "+err.Error(), nil, false)
		err = failure.Failedf("The new container did not start: %v Close qits with F4 and q, then restore the agent: qits agents adhoc restore %s", err, one.Name)
	}
	return began, err
}

// fetch brings the image of that version onto this machine, while the agents
// work on.
func (w *workspace) fetch(ctx context.Context, version string, show *pending) error {
	found, err := w.engine.inspect(ctx, w.name)
	if err != nil {
		return failure.Failedf("Not updated: Docker does not answer: %v", err)
	}
	if found == nil || !found.State.Running || w.otherContainer(found) {
		return failure.Failedf("Not updated: workspace %s does not run.", w.id)
	}
	image, ok := imageAt(found.Config.Image, version)
	if !ok {
		return failure.Failedf("Not updated: the platform names no version that qits can get.")
	}
	if err := w.allowed(&spec{image: image}); err != nil {
		return failure.Failedf("Not updated: %v", err)
	}
	there, err := w.engine.hasImage(ctx, image)
	if err == nil && !there {
		show.says("Getting version " + version + ", while the agents work on")
		err = obtain(ctx, w.call.Platform, &pulled{show: show, parts: map[string]bool{}}, image)
	}
	if err != nil {
		return failure.Failedf("Not updated: version %s cannot be fetched: %v", version, err)
	}
	return nil
}

func (w *workspace) updateLocked(ctx context.Context, agent string, spawn func(...string), show *pending) (began bool, err error) {
	lock, err := w.startLock(ctx)
	if err != nil {
		return false, failure.Failedf("Not updated: cannot lock workspace %s: %v", w.id, err)
	}
	defer lock.Release()
	switch a := w.about(); {
	case a.Lease != w.lease.id: // another process was faster
		return true, nil
	case a.Ended != "":
		return false, failure.Failedf("Not updated: workspace %s ended: %s.", w.id, a.Ended)
	case ctx.Err() != nil:
		return false, ctx.Err()
	}
	w.takeOver(ctx, spawn)
	w.setUpdating(true)
	at, err := w.all.replace(ctx, agent, true)
	var refused *failure.Error
	switch code := codeOf(err); {
	case err == nil && at.Lease != w.lease.id:
	case err == nil, code == codeStillStopping: // the lease has ended: there is no way back
		at.Lease = ""
	case errors.As(err, &refused) && refused.Status >= 400 && refused.Status < 500:
		w.setUpdating(false)
		return false, refusal(refused)
	default: // it may have happened: then the holder goes on with it
		return false, failure.Failedf("It is not known whether the update began: %v", err)
	}
	show.says("The new container starts")
	if err := w.exchange(ctx, agent, at.Lease); err != nil {
		return true, err
	}
	w.setUpdating(false)
	w.setStuck(false)
	return true, nil
}

// refusal says in plain words why the platform does not update.
func refusal(refused *failure.Error) error {
	switch {
	case refused.Code == codeAgentBusy: // a service of before qits-5151
		return failure.Failedf("Not updated: this platform cannot do it yet while an agent works. It is updated by itself when every agent here is idle.")
	case refused.Code == codeDaemonCurrent:
		return failure.Failedf("Not updated: the workspace is current already, or its daemon is not connected now.")
	case refused.Status == http.StatusNotFound || refused.Status == http.StatusMethodNotAllowed: // of before qits-4990
		return failure.Failedf("Not updated: this platform cannot do it yet. Stop every agent here (qits agents adhoc stop), then restore it; its session stays.")
	}
	return failure.Failedf("Not updated: %v", refused)
}

// takeOver ends the background process of the workspace when it is of another
// qits, and starts one of this version. Only that one knows how to go on with an
// update, and to replace the new container later. The caller has the lock of the
// start, so the old one is not in the middle of anything.
func (w *workspace) takeOver(ctx context.Context, spawn func(...string)) {
	if spawn == nil {
		return
	}
	pid, err := private.Holder(w.file(".background.lock"))
	if err != nil {
		return
	}
	if pid != 0 {
		process, err := os.FindProcess(pid) // a signal to it reaches no later process of the same number
		if err != nil || !w.otherHolder(pid) {
			return
		}
		err = process.Signal(syscall.SIGTERM)
		_ = process.Release()
		if err != nil && !errors.Is(err, os.ErrProcessDone) {
			return
		}
		for until := time.Now().Add(waitEnding); time.Now().Before(until) && ctx.Err() == nil; pause(ctx, waitEnding/100) {
			if now, err := private.Holder(w.file(".background.lock")); err != nil || now != pid {
				break
			}
		}
	}
	spawn("agents", "adhoc", "hold", w.id, w.lease.id)
}

// otherHolder says that the process is `qits agents adhoc hold` for this
// workspace, and runs another file than the one that would be started now.
func (w *workspace) otherHolder(pid int) bool {
	at := fmt.Sprintf("/proc/%d/", pid)
	raw, err := os.ReadFile(at + "cmdline")
	if err != nil {
		return false
	}
	var words []string
	for word := range bytes.SplitSeq(raw, []byte{0}) {
		words = append(words, string(word))
	}
	i := slices.Index(words, "hold")
	if i < 2 || words[i-2] != "agents" || words[i-1] != "adhoc" || i+1 >= len(words) || words[i+1] != w.id {
		return false
	}
	its, err := os.Stat(at + "exe") // of the running file, also when an update has replaced it
	if err != nil {
		return false
	}
	self, err := os.Executable() // its path: an update may have put a newer qits there
	if err != nil {
		return false
	}
	now, err := os.Stat(self)
	return err == nil && !os.SameFile(its, now)
}

// pulled shows on the pending screen how far the image is. Docker says a line
// for each part, others say in words how much has come.
type pulled struct {
	show *pending

	mu    sync.Mutex
	rest  string
	parts map[string]bool // whether each is over
}

func (p *pulled) Write(raw []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	lines := strings.FieldsFunc(p.rest+string(raw), func(r rune) bool { return r == '\n' || r == '\r' })
	p.rest = ""
	if n := len(raw); n > 0 && raw[n-1] != '\n' && raw[n-1] != '\r' && len(lines) > 0 {
		p.rest, lines = lines[len(lines)-1], lines[:len(lines)-1]
	}
	for _, line := range lines {
		part, state, two := strings.Cut(strings.TrimSpace(line), ": ")
		switch {
		case two && (state == "Pulling fs layer" || state == "Waiting"):
			p.parts[part] = p.parts[part]
		case two && (state == "Pull complete" || state == "Already exists"):
			p.parts[part] = true
		case two && p.has(part): // Download complete, and the like
		case len(p.parts) == 0:
			p.show.tells(strings.TrimSpace(line))
			continue
		}
		if len(p.parts) > 0 {
			over := 0
			for _, is := range p.parts {
				if is {
					over++
				}
			}
			p.show.tells(fmt.Sprintf("%d of %d parts are here", over, len(p.parts)))
		}
	}
	return len(raw), nil
}

func (p *pulled) has(part string) bool { _, known := p.parts[part]; return known }
