// Package targets has the commands of `qits targets` that qits-system's spec
// cannot state yet.
package targets

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const app = "system"

var zero = 0.0

// Commands are all of this package.
func Commands() []handwritten.Command {
	return append([]handwritten.Command{
		command(listText, nil, list),
		command(showText, byName, show),
		secret(createText, nil, "declared"),
		secret(rotateTokenText, byName, "rotated the registration token of"),
		command(updateText, first(change, byName), updated),
		command(recalculateText, byName, func(call *handwritten.Call, v *answer.Value) { fields(call, v, -1) }),
		command(resetMirrorText, first(lower("mirror"), byName), says("Asked target %s to reset the mirror. Its runner does it when it is connected.")),
		command(greenlightText, byName, func(call *handwritten.Call, v *answer.Value) {
			outcome := "out of quarantine"
			if v.True("quarantined") {
				outcome = "still quarantined"
			}
			fmt.Fprintf(call.Out, "Target %s is %s.\n", name(call), outcome)
		}),
		command(healthcheckText, byName, says("Queued a health check on target %s.")),
		command(loginCheckText, byName, says("Asked target %s to check its sign-in.")),
		command(deleteText, byName, says("Deleted target %s.")),
		command(leasesText, byName, leases),
		command(workVolumesListText, byName, workVolumes),
		command(maintenanceStartText, first(window, byName), started),
		command(maintenanceEndText, byName, ended),
		command(maintenanceScheduleAddText, first(schedule, byName), func(call *handwritten.Call, v *answer.Value) {
			fmt.Fprintf(call.Out, "Added the maintenance schedule %s to target %s: %s.\n", v.Cell("id"), name(call), scheduled(v))
		}),
		command(maintenanceScheduleListText, byName, schedules),
		command(maintenanceScheduleRemoveText, byName, says("Removed the maintenance schedule from target %s.")),
		command(runnerImageSetText, byName, runnerImage),
		command(runnerImageClearText, byName, runnerImage),
		signIn,
	}, docker()...)
}

func command(text index.Command, before operation.Before, show operation.Show) handwritten.Command {
	return operation.Command(app, text, before, show)
}

// first runs the checks that need no call before the lookup.
func first(checks ...operation.Before) operation.Before {
	return func(ctx context.Context, call *handwritten.Call) error {
		for _, check := range checks {
			if err := check(ctx, call); err != nil {
				return err
			}
		}
		return nil
	}
}

// given keeps what the person typed for --target, for what is said later.
const given = "target as given"

// byName puts the id in the place of the target's name.
func byName(ctx context.Context, call *handwritten.Call) error {
	wanted := call.Text("target")
	if wanted == "" {
		return nil // optional, or refused before
	}
	id, err := resolve.Target(ctx, call.Platform, wanted)
	call.Line.Values[given], call.Line.Values["target"] = wanted, id
	return err
}

func name(call *handwritten.Call) string { return safetext.Line(call.Text(given)) }

// says prints a sentence about the target.
func says(sentence string) operation.Show {
	return func(call *handwritten.Call, _ *answer.Value) { fmt.Fprintf(call.Out, sentence+"\n", name(call)) }
}

func lower(key string) operation.Before {
	return func(_ context.Context, call *handwritten.Call) error {
		call.Line.Values[key] = strings.ToLower(call.Text(key))
		return nil
	}
}

// secret is a command whose answer holds a one-time token. The install line
// that carries it goes to stdout alone, and no message quotes the answer.
func secret(text index.Command, before operation.Before, did string) handwritten.Command {
	c := command(text, before, nil)
	c.NoMCP = "it prints a one-time token"
	c.Run = func(ctx context.Context, call *handwritten.Call) error {
		if before != nil {
			if err := before(ctx, call); err != nil {
				return err
			}
		}
		v, err := operation.Ask(ctx, call, app)
		if err != nil {
			return err
		}
		named := safetext.Line(v.Text("target.name"))
		if named == "" {
			named = name(call) + safetext.Line(call.Text("name"))
		}
		described := named
		line := safetext.Line(v.Text("installLine"))
		if id := v.Cell("target.id"); id != "-" {
			described = named + " (" + id + ")"
		}
		if strings.TrimSpace(line) == "" {
			return failure.Failedf("The service %s target %s, but its answer carries no install line.", did, described)
		}
		return call.Print(v, func() {
			fmt.Fprintln(call.Out, line)
			fmt.Fprintf(call.Err, "Install line for target %s: shown only this once. Run it on the target's own machine; it installs the runner,"+
				" which registers with it once. Lost, `qits targets rotate-token --target %s` makes a new one.\n", described, named)
		})
	}
	return c
}

// change turns the values of `targets update` into those of the body.
func change(_ context.Context, call *handwritten.Call) error {
	values := call.Line.Values
	for _, key := range []string{"max-workspace", "max-desk"} {
		if err := number(call, key, -1, "a whole number >= 0, or `none`"); err != nil {
			return err
		}
	}
	if strings.EqualFold(call.Text("node-memory-reserve"), "none") {
		values["node-memory-reserve"] = nil
	}
	if err := number(call, "slots", 1024, "a whole number from 0 to 1024, or `none`"); err != nil {
		return err
	}
	for _, key := range []string{"git-mirror", "artifacts-mirror", "image-mirror"} {
		if _, ok := values[key]; !ok {
			continue
		}
		switch text := call.Text(key); strings.ToLower(text) {
		case "on", "true":
			values[key] = true
		case "off", "false":
			values[key] = false
		default:
			return failure.Usagef("--%s must be on, off, true or false, not '%s'.", key, text)
		}
	}
	if err := number(call, "release-memory", -1, "a whole number of MB, 0 or more, or `none`"); err != nil {
		return err
	}
	if scope, ok := values["host-cleanup"]; ok {
		values["host-cleanup"] = strings.ToUpper(call.Text("host-cleanup"))
		if values["host-cleanup"] != "OWN" && values["host-cleanup"] != "NODE" {
			return failure.Usagef("--host-cleanup must be OWN or NODE, not '%s'.", scope)
		}
	}
	if len(values) == 1 {
		var options []string
		for _, arg := range call.Line.Node.Command.Args[1:] {
			options = append(options, arg.Shown())
		}
		last := len(options) - 1
		return failure.Usagef("Nothing to change: give %s or %s.", strings.Join(options[:last], ", "), options[last])
	}
	return nil
}

// number makes the option's text a number, and `none` null. most -1 is no
// upper limit.
func number(call *handwritten.Call, key string, most int, is string) error {
	if _, ok := call.Line.Values[key]; !ok {
		return nil
	}
	text := call.Text(key)
	if strings.EqualFold(text, "none") {
		call.Line.Values[key] = nil
		return nil
	}
	n, err := strconv.ParseInt(text, 10, 32)
	if err != nil || n < 0 || most >= 0 && n > int64(most) {
		return failure.Usagef("--%s must be %s, not '%s'.", key, is, text)
	}
	call.Line.Values[key] = n
	return nil
}
