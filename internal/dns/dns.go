// Package dns is `qits dns`.
package dns

import (
	"context"
	"fmt"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
)

// Commands are all of this package.
func Commands() []handwritten.Command {
	return []handwritten.Command{
		operation.Command("dns", recordsText, nil, func(call *handwritten.Call, v *answer.Value) {
			var shown []*answer.Value
			for _, r := range v.Items("") {
				if wanted := call.Text("application"); wanted == "" || r.Text("application") == wanted {
					shown = append(shown, r)
				}
			}
			operation.Table(call, shown, []operation.Column{{Heading: "NAME", Path: "name"}, {Heading: "EXPOSURE", Path: "exposure"},
				{Heading: "ENV", Path: "environment"}, {Heading: "APPLICATION", Path: "application"}, {Heading: "TARGET", Path: "target"},
				{Heading: "SOURCE", Path: "source"}, {Heading: "ZONE", Path: "answers.zone"}, {Heading: "TUNNEL", Path: "answers.tunnel"},
				{Heading: "OVERLAY", Path: "answers.overlay"}}...)
		}),
		{Command: shadowText, Reads: true, Run: shadow},
	}
}

// shadow prints the report. With --check a change that is not expected ends
// it with 3.
func shadow(ctx context.Context, call *handwritten.Call) error {
	v, err := answer.Get(ctx, call.Platform, "dns", shadowText.Path)
	if err != nil {
		return err
	}
	var rows [][]string
	unexpected := 0
	for _, action := range []string{"create", "set", "delete"} {
		for _, change := range v.Items("zone." + action) {
			if change.Cell("expected") == "-" {
				unexpected++
			}
			rows = append(rows, []string{action, change.Cell("name"), change.Cell("type"), operation.Cell(change.At("values")),
				change.Cell("exposure"), change.Cell("expected")})
		}
	}
	_ = call.Print(v, func() {
		fmt.Fprintf(call.Out, "zone mode  %s\nzone pass  %s\n\n", v.Cell("zoneMode"), v.Cell("at"))
		if len(rows) > 0 {
			call.Table([]string{"ZONE", "NAME", "TYPE", "VALUES", "EXPOSURE", "EXPECTED"}, rows)
			fmt.Fprintln(call.Out)
		}
		fmt.Fprintf(call.Out, "Changes of the zone: %d. Not expected: %d.\n", len(rows), unexpected)
	})
	if call.On("check") && unexpected > 0 {
		return &failure.Error{Exit: 3}
	}
	return nil
}
