package targets

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// docker are the commands of `targets docker`. Its operations find a target
// by its name too, so nothing is looked up.
func docker() []handwritten.Command {
	return []handwritten.Command{
		{Command: dockerLogsText, Reads: true, Run: logs},
		{Command: dockerExecText, Run: exec},
		{Command: dockerVolumesText, Reads: true, Run: volumes},
		command(dockerGcImagesText, first(minAge, lists), images),
		command(dockerGcVolumesText, minAge, func(call *handwritten.Call, v *answer.Value) { report(call, v, "name") }),
		command(dockerGcBuildCacheText, nil, buildCache),
	}
}

func logs(ctx context.Context, call *handwritten.Call) error {
	target, lease, container := call.Text("target"), call.Text("lease"), call.Text("name")
	path := ""
	switch {
	case (target == "") == (lease == ""):
		return failure.Usagef("Give --target <name|id> <container>, or --lease <id>, not both or neither.")
	case target != "" && container == "":
		return failure.Usagef("Name the container or volume.")
	case target != "":
		path = answer.Path("/system/api/targets/{}/docker/containers/{}/logs", target, container)
	case container != "":
		return failure.Usagef("--lease reads its own container; it takes no container name.")
	case !resolve.IsUUID(lease):
		return failure.Usagef("Name the lease by its id, a UUID (`qits targets leases` shows it).")
	default:
		path = answer.Path("/system/api/leases/{}/logs", lease)
	}
	text, header, err := operation.Text(ctx, call, app, path+answer.Query("tail", call.Text("tail"), "since", call.Text("since")))
	if err != nil {
		return err
	}
	if err := call.WriteText(text); err != nil {
		return err
	}
	if strings.EqualFold(header.Get("X-Qits-Truncated"), "true") {
		fmt.Fprintln(call.Err, "The log was cut off at 1 MiB; --since or a smaller --tail reads less of it.")
	}
	return nil
}

// lines prints a text without what a terminal obeys, and ends its last line.
func lines(out io.Writer, text string) {
	if text = strings.TrimSuffix(safetext.Text(text), "\n"); text != "" {
		fmt.Fprintln(out, text)
	}
}

func exec(ctx context.Context, call *handwritten.Call) error {
	if argv, _ := call.Line.Values["argv"].([]any); len(argv) == 0 {
		return failure.Usagef("Name the command to run, after --: `qits targets docker exec --target <t> <name> -- <argv...>`.")
	}
	v, err := operation.Ask(ctx, call, app)
	if err != nil {
		return err
	}
	_ = call.Print(v, func() {
		_ = call.WriteText(v.Text("stdout"))
		lines(call.Err, v.Text("stderr"))
		if v.True("truncated") {
			fmt.Fprintln(call.Err, "stdout or stderr was cut off at 1 MiB.")
		}
	})
	if code := v.Int("exitCode"); code > 0 && code <= 125 {
		return &failure.Error{Exit: int(code)}
	}
	return nil
}

// sizesTimeout: docker walks every volume for their sizes.
const sizesTimeout = 150 * time.Second

func volumes(ctx context.Context, call *handwritten.Call) error {
	v, err := operation.Ask(ctx, call, app)
	if err != nil {
		return err
	}
	columns := []operation.Column{{Heading: "NAME", Path: "Name"}, {Heading: "DRIVER", Path: "Driver"},
		{Heading: "SCOPE", Path: "Scope"}, {Heading: "OWNED BY", Path: "ownedBy"}}
	if call.On("size") {
		if addSizes(ctx, call, v) {
			columns = append(columns, operation.Column{Heading: "SIZE", Path: "sizeBytes"})
		}
	}
	return call.Print(v, func() {
		for _, volume := range v.Items("") {
			if volume.Text("sizeBytes") != "" {
				volume.Set("sizeBytes", decimal(volume.Int("sizeBytes")))
			}
		}
		operation.Table(call, v.Items(""), columns...)
	})
}

// addSizes gives each volume its sizeBytes and links. Sizes that cannot be
// read are no failure: stderr says why, and the volumes stay as they are.
func addSizes(ctx context.Context, call *handwritten.Call, volumes *answer.Value) bool {
	measured, err := answer.Call(ctx, call.Platform, platform.Request{App: app, Method: http.MethodGet, Timeout: sizesTimeout,
		Path: answer.Path("/system/api/targets/{}/docker/volume-sizes", call.Text("target"))}, nil)
	if err != nil {
		why := safetext.Line(err.Error())
		var refused *failure.Error
		if errors.As(err, &refused) {
			why = cmp.Or(map[int]string{
				http.StatusForbidden:      "your roles may list volumes but not read their sizes (HTTP 403).",
				http.StatusBadGateway:     "the runner's answer was not docker's (HTTP 502 DOCKER_FAILED).",
				http.StatusGatewayTimeout: "the runner did not answer in time (HTTP 504).",
				http.StatusNotFound:       "the service has no volume sizes for this target (HTTP 404).",
			}[refused.Status], why)
		}
		fmt.Fprintln(call.Err, "Sizes unavailable: "+why)
		return false
	}
	if measured.True("truncated") {
		shows := "a dash."
		if call.Line.JSON {
			shows = "null."
		}
		fmt.Fprintln(call.Err, "docker's size answer was cut off: a volume it did not list shows "+shows)
	}
	sizes := map[string]*answer.Value{}
	for _, one := range measured.Items("volumes") {
		sizes[one.Text("name")] = one
	}
	for _, volume := range volumes.Items("") {
		if !volume.Object() {
			continue
		}
		for _, field := range []string{"sizeBytes", "links"} {
			if of := sizes[volume.Text("Name")].At(field); of.Null() {
				volume.Set(field, nil)
			} else {
				volume.Set(field, of)
			}
		}
	}
	return true
}

// decimal is a size as docker writes it: 1.234GB.
func decimal(bytes int64) string {
	n, unit := float64(bytes), 0
	units := []string{"B", "kB", "MB", "GB", "TB", "PB", "EB"}
	for ; n >= 1000 && unit < len(units)-1; unit++ {
		n /= 1000
	}
	return fmt.Sprintf("%.4g%s", n, units[unit])
}

func minAge(_ context.Context, call *handwritten.Call) error {
	if _, ok := call.Line.Values["min-age"]; !ok {
		return nil
	}
	text := call.Text("min-age")
	if _, ok := operation.ISO(text); !ok {
		return failure.Usagef("--min-age must be an ISO-8601 duration such as PT6H or P1D, not '%s'.", text)
	}
	call.Line.Values["min-age"] = text
	return nil
}

// lists sends an empty list for one that is not given.
func lists(_ context.Context, call *handwritten.Call) error {
	for _, key := range []string{"keep", "keep-prefix"} {
		if call.Line.Values[key] == nil {
			call.Line.Values[key] = []any{}
		}
	}
	return nil
}

func images(call *handwritten.Call, v *answer.Value) {
	report(call, v, "id")
	if dry(v) {
		var size int64
		for _, image := range v.Items("removed") {
			size += image.Int("sizeBytes")
		}
		fmt.Fprintln(call.Out, "would reclaim: "+operation.Bytes(size))
	} else {
		fmt.Fprintln(call.Out, "reclaimed: "+operation.Bytes(v.Int("bytesReclaimed")))
	}
}

func dry(v *answer.Value) bool { return !v.False("dryRun") }

func header(call *handwritten.Call, v *answer.Value) {
	fmt.Fprintf(call.Out, "scope: %s\n", v.Cell("scope"))
	if dry(v) {
		fmt.Fprintln(call.Out, "dry run: yes (nothing removed; --no-dry-run removes)")
	} else {
		fmt.Fprintln(call.Out, "dry run: no")
	}
}

// report counts what was removed, kept and failed, by reason, and names each
// failure.
func report(call *handwritten.Call, v *answer.Value, id string) {
	header(call, v)
	fmt.Fprintf(call.Out, "examined: %d\n", v.Int("examined"))
	var rows [][]string
	for _, action := range []string{"removed", "kept", "failed"} {
		counts := map[string]int64{}
		if given := v.At(action + "ByReason"); given.Object() {
			for _, reason := range given.Names() {
				counts[answer.Line(reason)] = given.Field(reason).Int("")
			}
		} else {
			for _, one := range v.Items(action) {
				counts[one.Cell("reason")]++
			}
		}
		for _, reason := range slices.Sorted(maps.Keys(counts)) {
			rows = append(rows, []string{action, reason, fmt.Sprint(counts[reason])})
		}
	}
	if len(rows) > 0 {
		call.Table([]string{"ACTION", "REASON", "COUNT"}, rows)
	}
	for _, one := range v.Items("failed") {
		fmt.Fprintf(call.Out, "failed: %s: %s\n", one.Cell(id), one.Cell("error"))
	}
}

func buildCache(call *handwritten.Call, v *answer.Value) {
	header(call, v)
	var rows [][]string
	add := func(name string, cache *answer.Value) {
		detail := cache.Cell("detail")
		if cache.Text("error") != "" {
			detail = "failed: " + cache.Cell("error")
		}
		rows = append(rows, []string{name, operation.Bytes(cache.Int("reclaimedBytes")), detail})
	}
	add("host", v.At("host"))
	for _, builder := range v.Items("builders") {
		add(builder.Cell("container"), builder)
	}
	call.Table([]string{"CACHE", "RECLAIMED", "DETAIL"}, rows)
}
