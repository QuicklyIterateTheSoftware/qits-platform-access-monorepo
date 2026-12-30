package adhoc

import (
	"cmp"
	"context"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// transitionAgent is `qits agents adhoc transition`: starts a harness transition
// or handover-only decommission, or cancels one that is still in HANDOVER.
func transitionAgent(ctx context.Context, call *handwritten.Call) error {
	agent := call.Text("agent")
	harness := strings.ToUpper(strings.TrimSpace(call.Text("harness")))
	reason := strings.TrimSpace(call.Text("reason"))
	cancel := call.On("cancel")

	if cancel && (harness != "" || reason != "") {
		return failure.Usagef("--cancel cannot be combined with --harness or --reason.")
	}

	svc := service{call.Platform}
	if cancel {
		v, err := svc.cancelTransition(ctx, agent)
		if err != nil {
			return err
		}
		return call.Print(v, func() {
			name := safetext.Line(cmp.Or(v.Text("name"), agent))
			call.Println("Transition cancelled for", name+".")
		})
	}

	v, err := svc.transition(ctx, agent, harness, reason)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		name := safetext.Line(cmp.Or(v.Text("name"), agent))
		status := safetext.Line(cmp.Or(v.Text("transition.status"), "HANDOVER"))
		target := strings.ToUpper(safetext.Line(cmp.Or(v.Text("transition.targetHarness"), harness)))
		if target != "" {
			call.Println("Transitioning", name, "to", target, "("+status+").")
		} else {
			call.Println("Starting handover-only decommission for", name, "("+status+").")
		}
	})
}
