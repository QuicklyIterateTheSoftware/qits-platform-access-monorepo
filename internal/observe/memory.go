package observe

import (
	"context"
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
)

// tenDays is what --days is without the option.
const tenDays = 10

// memory reads the daily table, or with --limits the decisions of
// qits-maintenance.
func memory(ctx context.Context, call *handwritten.Call) error {
	service, repository := call.Text("service"), call.Text("repository")
	_, days := call.Line.Values["days"]
	switch {
	case !call.On("limits") && repository != "":
		return failure.Usagef("--repository narrows --limits; give --limits too, or --service for the daily table.")
	case call.On("limits") && days:
		return failure.Usagef("--days does not apply to --limits: the memory-limit rule always judges ten days.")
	case call.On("limits"):
		v, err := answer.Get(ctx, call.Platform, "maintenance", "/maintenance/api/memory-limits"+answer.Query("repository", repository))
		if err != nil {
			return err
		}
		if service != "" {
			v.Keep("decisions", func(d *answer.Value) bool { return d.Text("application") == service })
		}
		return call.Print(v, func() { limits(call, v) })
	case !days:
		call.Line.Values["days"] = tenDays
	}
	v, err := operation.Ask(ctx, call, app)
	if err != nil {
		return err
	}
	return call.Print(v, func() { daily(call, v, service != "") })
}

// usage is one row: of a service, a version or a day.
func usage(name string, v *answer.Value) []string {
	limit, peak := bytes(v, "limitBytes", "none"), bytes(v, "workingSetPeakBytes", "unknown")
	share := "-"
	if most := v.Int("limitBytes"); most > 0 && peak != "unknown" {
		share = fmt.Sprintf("%.0f%%", 100*float64(v.Int("workingSetPeakBytes"))/float64(most))
	}
	return []string{name, limit, peak, share, bytes(v, "peakBytes", "-"), fmt.Sprint(v.Int("oomKills")), fmt.Sprint(v.Int("limitHits"))}
}

func bytes(v *answer.Value, path, none string) string {
	if v.Text(path) == "" {
		return none
	}
	if n := v.Int(path); n < 0 {
		return "-" + operation.Bytes(-n)
	}
	return operation.Bytes(v.Int(path))
}

func daily(call *handwritten.Call, v *answer.Value, detail bool) {
	table := func(first string, name func(*answer.Value) string, list []*answer.Value) {
		var rows [][]string
		for _, one := range list {
			rows = append(rows, usage(name(one), one))
		}
		call.Table([]string{first, "LIMIT", "PEAK ANON", "OF LIMIT", "CGROUP PEAK", "OOM KILLS", "LIMIT HITS"}, rows)
	}
	field := func(path string) func(*answer.Value) string {
		return func(v *answer.Value) string { return v.Cell(path) }
	}
	fmt.Fprintf(call.Out, "Container memory %s to %s (UTC):\n", v.Cell("from"), v.Cell("until"))
	table("SERVICE", field("service"), v.Items("services"))
	if detail {
		for _, s := range v.Items("services") {
			fmt.Fprintln(call.Out)
			table("VERSION", field("version"), s.Items("versions"))
			fmt.Fprintln(call.Out)
			table("DAY", field("day"), s.Items("daily"))
		}
	}
	fmt.Fprintln(call.Out, "\nPEAK ANON is the process's own memory; OF LIMIT is judged on it. The cgroup peak and the limit hits include the page cache.")
}

func limits(call *handwritten.Call, v *answer.Value) {
	fmt.Fprintf(call.Out, "Memory limits, judged on %s to %s (UTC), evaluated %s:\n", v.Cell("window.from"), v.Cell("window.until"), v.Cell("evaluatedAt"))
	var rows [][]string
	for _, d := range v.Items("decisions") {
		var why []string
		for _, field := range []string{"explanation", "heldBecause", "problem"} {
			if d.Text(field) != "" {
				why = append(why, d.Cell(field))
			}
		}
		rows = append(rows, []string{d.Cell("application"), d.Cell("repository"), d.Cell("current"), bytes(d, "workingSetPeakBytes", "-"),
			bytes(d, "headroomBytes", "-"), fmt.Sprint(d.Int("oomKills")), d.Cell("proposed"), d.Cell("reason"), answer.Dash(strings.Join(why, "; "))})
	}
	call.Table([]string{"APPLICATION", "REPOSITORY", "LIMIT", "PEAK ANON", "HEADROOM", "OOM KILLS", "PROPOSED", "REASON", "WHY"}, rows)
	if b := v.At("budget"); b.Object() {
		fmt.Fprintf(call.Out, "\nBudget: declared limits %s, %s after the raises, of %s (%d%% of the node's %s); no single limit above %s.\n",
			bytes(b, "declaredBytes", "-"), bytes(b, "afterRaisesBytes", "-"), bytes(b, "budgetBytes", "-"), b.Int("percent"),
			bytes(b, "nodeBytes", "-"), bytes(b, "maxLimitBytes", "-"))
	}
	for _, u := range v.Items("unclaimed") {
		fmt.Fprintf(call.Out, "Measured but declared by no deployment file: %s (limit %s, last seen %s).\n", u.Cell("service"), bytes(u, "limitBytes", "-"), u.Cell("lastDay"))
	}
}
