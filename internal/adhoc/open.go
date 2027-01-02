package adhoc

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// idle is the terminal while no agent is shown.
type idle struct{}

func (idle) pieces() <-chan piece { return nil }
func (idle) write([]byte)         {}
func (idle) resize(int, int)      {}

// Attach is `qits agents attach` on an interactive terminal: opens the full
// wrapped harness TUI focused on the resolved agent without requiring local
// Docker.
func Attach(ctx context.Context, call *handwritten.Call, target string, byWork bool) error {
	in, out, width, height, err := screenOf(call)
	if err != nil {
		return err
	}
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	l := &local{call: call, store: s, all: service{call.Platform}, wide: true, directOK: true}
	if e, err := engineOf(ctx, call.Platform.Env); err == nil { // optional: local ad-hoc containers use *workspace, everything else uses away
		l.engine = e
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	shown, leave := context.WithCancel(ctx)
	defer leave()
	crew := newCrew(shown, l)
	defer crew.kept(ctx)
	all, err := l.everyone(ctx, crew.hosts)
	if err != nil {
		return err
	}
	at, all, err := l.resolveAttach(ctx, crew.hosts, all, target, byWork)
	if err != nil {
		return err
	}
	from := initialSource(call.Platform, at)
	a := &agent{call: call, in: in, out: out, source: from, width: width, height: height, term: idle{},
		head: head{name: noAgent, landing: from.landing}, crew: crew}
	a.gather(all, false)
	call.Warn("Opening %s …", at.called())
	next := crew.readyAttach(ctx, at, from)
	if next.err != nil {
		return next.err
	}
	a.turn(next)
	return l.run(ctx, shown, leave, a)
}

func (l *local) resolveAttach(ctx context.Context, hosts *hosts, all []placed, target string, byWork bool) (placed, []placed, error) {
	direct, runState, row, ok, err := l.directDetail(ctx, hosts, target)
	if err != nil {
		var refused *failure.Error
		if !byWork && errors.As(err, &refused) && refused.Status == http.StatusNotFound {
			if i := slices.IndexFunc(all, func(one placed) bool {
				return !one.Platform && one.Running && one.Name == target
			}); i >= 0 {
				return all[i], all, nil
			}
		}
		return placed{}, nil, err
	}
	if !ok {
		label := cmp.Or(direct.ID, safetext.Line(target))
		if runState != "RUNNING" {
			if runState != "" {
				return placed{}, nil, failure.Failedf("Agent %s is not running (%s): it has no terminal.", label, runState)
			}
			return placed{}, nil, failure.Failedf("Agent %s is not running: it has no terminal.", label)
		}
		if row <= 0 {
			return placed{}, nil, failure.Failedf("Agent %s has no workspace slot yet: it has no terminal.", label)
		}
		return placed{}, nil, failure.Failedf("Agent %s is not running: it has no terminal.", label)
	}
	if i := slices.IndexFunc(all, func(one placed) bool { return one.ID == direct.ID }); i >= 0 {
		if all[i].Running {
			if all[i].Harness == "" {
				all[i].Harness = direct.Harness
			}
			if all[i].Host == "" {
				all[i].Host = direct.Host
			}
			return all[i], all, nil
		}
		all[i] = direct
		return direct, all, nil
	}
	all = append(all, direct)
	return direct, all, nil
}

func initialSource(p *platform.Platform, at placed) source {
	project := at.Project
	if project == "" {
		if item := qualified.FindString(at.Item); item != "" {
			project = item[:strings.LastIndex(item, "-")]
		}
	}
	landing, _ := p.Landing()
	return source{
		p:        p,
		name:     at.Name,
		slug:     project,
		id:       at.ID,
		landing:  strings.TrimRight(landing, "/"),
		item:     at.Item,
		pushes:   at.Pushes,
		unplaced: project == "",
	}
}

// openAgents is `qits agents open`: any agent that runs, wherever that is.
func openAgents(ctx context.Context, call *handwritten.Call) error {
	web := call.On("web")
	in, out, width, height, err := screenOf(call)
	if err != nil {
		return err
	}
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	l := &local{call: call, store: s, all: service{call.Platform}, wide: true, web: web, directOK: web}
	if !web {
		if e, err := engineOf(ctx, call.Platform.Env); err == nil { // else the platform reaches this machine's too
			l.engine = e
		}
	}
	from, err := prepare(ctx, call, noAgent, call.Text("project"))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	shown, leave := context.WithCancel(ctx)
	defer leave()
	crew := newCrew(shown, l)
	defer crew.kept(ctx)
	all, err := l.everyone(ctx, crew.hosts)
	if err != nil {
		return err
	}
	wanted := call.Text("agent")
	if web && wanted != "" && !slices.ContainsFunc(all, func(one placed) bool {
		return one.Running && (one.ID == wanted || one.Name == wanted || one.Item == wanted)
	}) {
		if direct, ok, err := l.direct(ctx, crew.hosts, wanted); err != nil {
			var refused *failure.Error
			if !errors.As(err, &refused) || (refused.Status != http.StatusNotFound && refused.Status != http.StatusForbidden && refused.Status != http.StatusBadRequest) {
				return err
			}
		} else if ok {
			all = append(all, direct)
		}
	}
	a := &agent{call: call, in: in, out: out, source: from, width: width, height: height, term: idle{},
		head: head{name: noAgent, landing: from.landing, web: web}, crew: crew, web: web}
	a.gather(all, false)
	if len(crew.places) == 0 {
		if wanted != "" {
			return failure.Failedf("No agent '%s' runs that you can open. `qits agents open` lists them.", safetext.Line(wanted))
		}
		return failure.Failedf("No agent runs that you can open. `qits agents adhoc new` starts one.")
	}
	if wanted != "" {
		i := slices.IndexFunc(all, func(one placed) bool {
			return one.Running && (one.ID == wanted || one.Name == wanted || one.Item == wanted)
		})
		if i < 0 {
			return failure.Failedf("No agent '%s' runs that you can open. `qits agents open` lists them.", safetext.Line(wanted))
		}
		call.Warn("Opening %s …", all[i].called())
		next := crew.ready(ctx, nil, all[i], from, nil)
		if next.err != nil {
			return next.err
		}
		a.turn(next)
	} else {
		a.head.toggle(placeTile)
		a.head.render(width, height)
	}
	return l.run(ctx, shown, leave, a)
}
