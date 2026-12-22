// Package maintenance is the commands of `qits maintenance` and
// `qits userflows` that qits-maintenance's spec cannot describe yet.
package maintenance

import (
	"context"
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func get(ctx context.Context, call *handwritten.Call, path string) (*answer.Value, error) {
	return answer.Get(ctx, call.Platform, "maintenance", path)
}

func trace(ctx context.Context, call *handwritten.Call) error {
	consumer, interaction := call.Text("consumer"), call.Text("interaction")
	said, err := get(ctx, call, "/maintenance/api/userflows/traces"+answer.Query("consumer", consumer, "interaction", interaction))
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		line := func(depth int, parts ...string) {
			fmt.Fprintln(call.Out, strings.Repeat("  ", depth)+safetext.Line(strings.Join(parts, "  ")))
		}
		traces := said.Items("traces")
		if len(traces) == 0 {
			if interaction != "" {
				interaction = " " + interaction
			}
			line(0, consumer+" has no traced UI interaction"+interaction+".")
		}
		for i, t := range traces {
			if i > 0 {
				line(0)
			}
			head := []string{t.Text("interaction")}
			if routes := t.Texts("routes"); len(routes) > 0 {
				head = append(head, "("+strings.Join(routes, ", ")+")")
			}
			line(0, head...)
			for _, c := range t.Items("calls") {
				showCall(line, c, 1, "", "")
			}
		}
		if reasons := said.Texts("unresolved"); len(reasons) > 0 {
			line(0)
			for _, reason := range reasons {
				line(0, "unresolved: "+reason)
			}
		}
	})
}

// showCall prints a call, what it publishes, who reacts, and its own calls.
func showCall(line func(int, ...string), c *answer.Value, depth int, before, reacts string) {
	parts := []string{before + c.Text("method") + " " + c.Text("provider") + " " + c.Text("operationId")}
	add := func(when bool, text string) {
		if when {
			parts = append(parts, text)
		}
	}
	add(reacts != "", "["+reacts+" reacts]")
	add(c.Text("via") != "", "via "+c.Text("via"))
	add(!c.True("eventsRecorded"), "events not recorded")
	add(c.True("cycle"), "(cycle)")
	add(c.Text("unresolved") != "", "unresolved: "+c.Text("unresolved"))
	line(depth, parts...)
	for _, e := range c.Items("publishes") {
		event := []string{"publishes " + e.Text("event")}
		if e.True("cycle") {
			event = append(event, "(cycle)")
		}
		line(depth+1, event...)
		for _, r := range e.Items("reactions") {
			showCall(line, r, depth+2, "-> ", r.Text("consumer"))
		}
	}
	for _, inner := range c.Items("calls") {
		showCall(line, inner, depth+1, "calls ", "")
	}
}
