// Package maintenance is the commands of `qits maintenance` and
// `qits userflows` that qits-maintenance's spec cannot describe yet.
package maintenance

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func get(ctx context.Context, call *handwritten.Call, path string) (*answer.Value, error) {
	return answer.Get(ctx, call.Platform, "maintenance", path)
}

func sbomReread(ctx context.Context, call *handwritten.Call) error {
	ecosystem, name, version := call.Text("ecosystem"), call.Text("name"), call.Text("version")
	said, err := answer.Call(ctx, call.Platform, platform.Request{App: "maintenance", Method: http.MethodPost, Path: "/maintenance/api/artifacts/ingest"},
		map[string]string{"ecosystem": ecosystem, "name": name, "version": version})
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		fmt.Fprintf(call.Out, "Queued an SBOM read of %s %s (%s): job %s\n", name, version, ecosystem, safetext.Line(said.Text("id")))
		fmt.Fprintln(call.Out, "It is read asynchronously; run `qits maintenance sbom versions` again to see the result.")
	})
}

func artifacts(ctx context.Context, call *handwritten.Call) error {
	if call.Text("project") != "" {
		return failure.Usagef("artifacts lists every project's artifacts: leave --project out, or narrow it with --repository.")
	}
	said, err := get(ctx, call, "/maintenance/api/artifacts")
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		wanted := call.Text("repository")
		var rows [][]string
		for _, a := range said.Elements() {
			if wanted == "" || wanted == a.Text("repository") {
				rows = append(rows, []string{a.Cell("name"), a.Cell("ecosystem"), a.Cell("repository"), a.Cell("version"), a.Cell("latest"),
					a.Cell("occurredAt"), a.Cell("sbomStatus"), fmt.Sprint(a.Int("dependentCount")), fmt.Sprint(a.Int("behindCount"))})
			}
		}
		switch {
		case len(rows) > 0:
			call.Table([]string{"NAME", "ECOSYSTEM", "REPOSITORY", "VERSION", "LATEST", "RELEASED", "SBOM", "DEPENDENTS", "BEHIND"}, rows)
		case wanted == "":
			fmt.Fprintln(call.Out, "No artifact is released.")
		default:
			fmt.Fprintf(call.Out, "No artifact of %s is released.\n", wanted)
		}
	})
}

func adoptionLatest(ctx context.Context, call *handwritten.Call) error {
	if call.Text("repository") != "" {
		return failure.Usagef("latest lists every library: leave --repository out, or follow one release with `qits maintenance adoption release <repository> <version>`.")
	}
	id, of := "", ""
	if wanted := call.Text("project"); wanted != "" {
		project, err := resolve.Project(ctx, call.Platform, wanted)
		if err != nil {
			return err
		}
		id, of = project.Text("id"), " of project "+resolve.Label(project)
	}
	said, err := get(ctx, call, "/maintenance/api/adoption/latest"+answer.Query("project", id))
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		var rows [][]string
		for _, r := range said.Items("repositories") {
			rows = append(rows, []string{r.Cell("repository"), r.Cell("version"), fmt.Sprint(r.Int("adopted")), fmt.Sprint(r.Int("adopters"))})
		}
		if len(rows) == 0 {
			fmt.Fprintf(call.Out, "No released library%s is consumed by another repository.\n", of)
			return
		}
		call.Table([]string{"REPOSITORY", "VERSION", "ADOPTED", "ADOPTERS"}, rows)
	})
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
