package adhoc

import (
	"context"
	"os/signal"
	"slices"
	"syscall"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// idle is the terminal while no agent is shown.
type idle struct{}

func (idle) pieces() <-chan piece { return nil }
func (idle) write([]byte)         {}
func (idle) resize(int, int)      {}

// openAgents is `qits agents open`: any agent that runs, wherever that is.
func openAgents(ctx context.Context, call *handwritten.Call) error {
	in, out, width, height, err := screenOf(call)
	if err != nil {
		return err
	}
	s, err := storeOf(call.Platform.Env)
	if err != nil {
		return err
	}
	l := &local{call: call, store: s, all: service{call.Platform}, wide: true}
	if e, err := engineOf(ctx, call.Platform.Env); err == nil { // else the platform reaches this machine's too
		l.engine = e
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
	defer crew.holds.Wait()
	all, err := l.everyone(ctx, crew.hosts)
	if err != nil {
		return err
	}
	a := &agent{call: call, in: in, out: out, source: from, placed: true, width: width, height: height, term: idle{},
		save: func() {}, record: &record{}, head: head{name: noAgent, landing: from.landing}, crew: crew}
	a.gather(all, false)
	if len(crew.places) == 0 {
		return failure.Failedf("No agent runs that you can open. `qits agents adhoc new` starts one.")
	}
	if wanted := call.Text("agent"); wanted != "" {
		i := slices.IndexFunc(all, func(one placed) bool {
			return one.Running && (one.ID == wanted || one.Name == wanted || one.Item == wanted)
		})
		if i < 0 {
			return failure.Failedf("No agent '%s' runs that you can open. `qits agents open` lists them.", safetext.Line(wanted))
		}
		call.Warn("Opening %s …", all[i].Name)
		next := crew.ready(ctx, nil, all[i], from, nil)
		if next.err != nil {
			return next.err
		}
		a.turn(next)
	} else {
		a.head.toggle(placeTile)
		a.head.render(width, height)
	}
	if err := a.show(shown, nil); err != nil {
		return err
	}
	leave()
	return l.closed(ctx, a)
}
