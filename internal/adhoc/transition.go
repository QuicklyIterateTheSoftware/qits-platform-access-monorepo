package adhoc

import (
	"cmp"
	"context"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// transitionAgent is `qits agents adhoc transition`: lists valid transition
// targets, starts a harness or bearer transition (or handover-only
// decommission), or cancels one that is still in HANDOVER.
func transitionAgent(ctx context.Context, call *handwritten.Call) error {
	agent := call.Text("agent")
	target := strings.TrimSpace(call.Text("target"))
	harness := strings.TrimSpace(call.Text("harness"))
	reason := strings.TrimSpace(call.Text("reason"))
	cancel := call.On("cancel")
	listTargets := call.On("list-targets")

	if listTargets && (target != "" || harness != "" || reason != "" || cancel) {
		return failure.Usagef("--list-targets cannot be combined with --target, --harness, --reason or --cancel.")
	}
	if cancel && (target != "" || harness != "" || reason != "") {
		return failure.Usagef("--cancel cannot be combined with --target, --harness, --reason or --list-targets.")
	}
	if target != "" && harness != "" {
		return failure.Usagef("--target and --harness cannot both be set.")
	}
	if target == "" && harness != "" {
		target = "harness:" + strings.ToUpper(harness)
	}

	svc := service{call.Platform}
	at, err := svc.get(ctx, agent)
	if err != nil {
		return err
	}

	if listTargets {
		v, err := svc.transitionTargetsRaw(ctx, at.ID)
		if err != nil {
			return err
		}
		return call.Print(v, func() {
			targets := parseTransitionTargets(v)
			if len(targets) == 0 {
				call.Println("No transition targets available.")
				return
			}
			rows := make([][]string, 0, len(targets))
			for _, t := range targets {
				rows = append(rows, []string{
					answer.Line(t.ID),
					answer.Line(t.Label),
					answer.Line(t.Kind),
					answer.Dash(answer.Line(t.Description)),
				})
			}
			call.Table([]string{"ID", "LABEL", "KIND", "DESCRIPTION"}, rows)
		})
	}

	if cancel {
		v, err := svc.cancelTransition(ctx, at.ID)
		if err != nil {
			return err
		}
		return call.Print(v, func() {
			name := safetext.Line(cmp.Or(v.Text("name"), at.Name, agent))
			call.Println("Transition cancelled for", name+".")
		})
	}

	v, err := svc.transition(ctx, at.ID, target, reason)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		name := safetext.Line(cmp.Or(v.Text("name"), at.Name, agent))
		status := safetext.Line(cmp.Or(v.Text("transition.status"), "HANDOVER"))
		shown := safetext.Line(cmp.Or(v.Text("transition.targetLabel"), v.Text("transition.targetHarness"), target))
		if shown != "" {
			call.Println("Transitioning", name, "to", shown, "("+status+").")
		} else {
			call.Println("Starting handover-only decommission for", name, "("+status+").")
		}
	})
}
