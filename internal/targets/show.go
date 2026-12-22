package targets

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func list(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, t := range v.Items("") {
		rows = append(rows, []string{t.Cell("name"), connected(t), t.Cell("runnerVersion"), slots(t), releaseMemory(t),
			login(t), yes(t.True("quarantined")), maintenance(t), t.Cell("hostCleanup"), capabilities(t)})
	}
	call.Table([]string{"NAME", "CONNECTED", "VERSION", "SLOTS", "RELEASE MEMORY", "LOGIN", "QUARANTINED", "MAINTENANCE",
		"HOST CLEANUP", "CAPABILITIES"}, rows)
	if n := waiting(call, v.Items("")...); n > 0 {
		fmt.Fprintf(call.Out, "\n%s in the queue for release memory.\n", waits(n))
	}
}

// waiting is the number of queued release leases, or -1 when no target offers
// release memory. They wait for any target. A failed read is no failure of
// the table.
func waiting(call *handwritten.Call, targets ...*answer.Value) int64 {
	if !slices.ContainsFunc(targets, func(t *answer.Value) bool { return t.At("releaseMemory").Object() }) {
		return -1
	}
	capacity, err := answer.Get(context.Background(), call.Platform, app, "/system/api/targets/capacity?slotType=RELEASE")
	if err != nil {
		fmt.Fprintf(call.Err, "The release queue cannot be read: %s\n", safetext.Line(err.Error()))
		return -1
	}
	return capacity.Int("queued")
}

func waits(n int64) string {
	if n == 1 {
		return "1 release lease waits"
	}
	return fmt.Sprintf("%d release leases wait", n)
}

func show(call *handwritten.Call, v *answer.Value) { fields(call, v, waiting(call, v)) }

// fields is a target in full. queued -1 leaves out the release queue.
func fields(call *handwritten.Call, t *answer.Value, queued int64) {
	var rows [][2]string
	add := func(name, text string) { rows = append(rows, [2]string{name, answer.Dash(text)}) }
	field := func(name, path string) { add(name, t.Cell(path)) }
	field("id", "id")
	field("name", "name")
	field("description", "description")
	add("connected", connection(t))
	field("runner version", "runnerVersion")
	add("slots (used/reserved, ≤ maximum)", slots(t))
	add("slots total", total(t))
	field("credential volume", "credentialVolume")
	add("login", login(t))
	field("login checked", "login.checkedAt")
	field("login command", "loginCommand")
	field("kimi login command", "kimiLoginCommand")
	add("quarantined", yes(t.True("quarantined"))+after(": ", t, "quarantineReason"))
	add("registered", yes(t.True("registered"))+after(" at ", t, "registeredAt"))
	field("last seen", "lastSeenAt")
	health := "never"
	if t.Text("lastHealthCheckAt") != "" {
		health = t.Cell("lastHealthCheckAt") + map[bool]string{true: " (ok)", false: " (failed)"}[t.True("lastHealthCheckOk")]
	}
	add("last health check", health)
	add("oom kills", strings.TrimSpace("node "+t.Cell("memory.nodeOomKills")+", kernel "+t.Cell("memory.kernelOomKills")))
	if t.Text("memory.reportedAt") != "" {
		add("memory", "limit "+size(t, "memory.memoryMaxBytes", "none")+", reported "+t.Cell("memory.reportedAt"))
	}
	add("node memory reserve", size(t, "memory.nodeMemoryReserveBytes", "-"))
	if t.At("releaseMemory").Object() {
		add("release memory", fmt.Sprintf("offered %d MB, leased %d MB, free %d MB", t.Int("releaseMemory.total"),
			t.Int("releaseMemory.used"), t.Int("releaseMemory.free")))
	} else {
		add("release memory", "none")
	}
	if queued >= 0 {
		add("release queue", waits(queued)+" for release memory on any target")
	}
	add("git mirror", yes(t.True("gitMirror")))
	add("artifacts mirror", yes(t.True("artifactsMirror")))
	add("image mirror", yes(t.True("imageMirror")))
	field("host cleanup", "hostCleanup")
	rows = append(rows, maintenanceRows(t)...)
	add("runner image", cmp.Or(t.Text("runnerImage"), "- (follows the service pin)"))
	add("runner pin", t.Cell("runnerPin.version")+after(", ", t, "runnerPin.source"))
	field("runner pin image", "runnerPin.image")
	field("created", "createdAt")
	for _, name := range t.At("capabilities").Names() {
		add("capability "+name, operation.Cell(t.At("capabilities").Field(name)))
	}
	print(call, rows)
}

// print writes one field per line. Nothing is cut: a long line wraps and
// stays readable.
func print(call *handwritten.Call, rows [][2]string) {
	width := 0
	for _, row := range rows {
		width = max(width, len([]rune(row[0])))
	}
	for _, row := range rows {
		fmt.Fprintf(call.Out, "%-*s  %s\n", width, row[0], answer.Line(row[1]))
	}
}

func after(between string, v *answer.Value, path string) string {
	if v.Text(path) == "" {
		return ""
	}
	return between + v.Cell(path)
}

func yes(on bool) string {
	if on {
		return "yes"
	}
	return "no"
}

func size(v *answer.Value, path, none string) string {
	if v.Text(path) == "" {
		return none
	}
	return operation.Bytes(v.Int(path))
}

func connected(t *answer.Value) string {
	switch t.Text("connectionState") {
	case "CONNECTED":
		return "yes"
	case "UPGRADING":
		return "upgrading"
	case "DISCONNECTED":
		return "no"
	}
	return yes(t.True("connected"))
}

func connection(t *answer.Value) string {
	if state := connected(t); state != "upgrading" {
		return state + after(" since ", t, "connectedSince")
	}
	return "upgrading" + after(" from ", t, "upgradingFrom") + after(" to ", t, "upgradingTo") +
		after(" since ", t, "upgradingSince") + " (finishes its leases first)"
}

// slots: `ws 1/2≤4, desk 0/1, total 3/8` is used/reserved with the maximum
// of each type, then all used of the total.
func slots(t *answer.Value) string {
	var used int64
	for _, name := range t.At("used").Names() {
		used += t.At("used").Int(name)
	}
	of := func(kind string) string {
		text := fmt.Sprintf("%d/%d", t.Int("used."+kind), t.Int("reservations."+kind))
		if most := t.Text("maximums." + kind); most != "" {
			text += "≤" + most
		}
		return text
	}
	return fmt.Sprintf("ws %s, desk %s, total %d/%d", of("workspace"), of("desk"), used, t.Int("slotsTotal"))
}

// total is the slots total and where it comes from.
func total(t *answer.Value) string {
	text := fmt.Sprint(t.Int("slotsTotal"))
	if s := t.At("slots"); s.Object() {
		text += fmt.Sprintf(" (%s; setting %s, by memory %s, reported %s)", strings.ToLower(s.Cell("source")), s.Cell("setting"),
			s.Cell("byMemory"), s.Cell("reported"))
	}
	return text
}

func releaseMemory(t *answer.Value) string {
	if !t.At("releaseMemory").Object() {
		return "-"
	}
	return fmt.Sprintf("%d/%d MB", t.Int("releaseMemory.used"), t.Int("releaseMemory.total"))
}

func login(t *answer.Value) string {
	return "claude:" + t.Cell("login.claude") + " kimi:" + t.Cell("login.kimi")
}

// capabilities are those that are on.
func capabilities(t *answer.Value) string {
	var on []string
	of := t.At("capabilities")
	for _, name := range of.Names() {
		if of.Field(name).True("") {
			on = append(on, answer.Line(name))
		}
	}
	slices.Sort(on)
	return answer.Dash(strings.Join(on, ", "))
}

func updated(call *handwritten.Call, t *answer.Value) {
	fmt.Fprintf(call.Out, "Target %s: %s, %s.\n", t.Cell("name"), slots(t), t.Cell("description"))
	if _, changed := call.Line.Values["release-memory"]; changed {
		fmt.Fprintf(call.Out, "Release memory: %s.\n", releaseMemory(t))
	}
}

func leases(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, l := range v.Items("") {
		memory, resolvers := "-", "-"
		if l.Text("releaseMemory") != "" {
			memory = l.Cell("releaseMemory") + " MB"
		}
		if !l.At("resolvers").Null() {
			resolvers = "default"
			if all := l.Texts("resolvers"); len(all) > 0 {
				resolvers = answer.Line(all[0])
			}
			if l.True("resolversStale") {
				resolvers += " !"
			}
		}
		rows = append(rows, []string{l.Cell("id"), l.Cell("slotType"), l.Cell("ownerApp") + "/" + l.Cell("ownerRef"),
			l.Cell("workKey"), l.Cell("state"), memory, l.Cell("detail"), resolvers, l.Cell("requestedAt")})
	}
	call.Table([]string{"ID", "TYPE", "OWNER", "WORK", "STATE", "RELEASE MEMORY", "DETAIL", "RESOLVERS", "REQUESTED"}, rows)
}

func workVolumes(call *handwritten.Call, v *answer.Value) {
	names := map[string]string{}
	// The ids are right also when the names cannot be read.
	if len(v.Items("")) > 0 {
		all, _ := answer.Get(context.Background(), call.Platform, app, "/system/api/targets")
		for _, t := range all.Items("") {
			names[t.Text("id")] = t.Text("name")
		}
	}
	var rows [][]string
	for _, w := range v.Items("") {
		id := w.Text("targetId")
		rows = append(rows, []string{w.Cell("ownerApp"), w.Cell("workKey"), answer.Dash(answer.Line(cmp.Or(names[id], id))),
			w.Cell("volumeName"), w.Cell("purgeRequestedAt")})
	}
	call.Table([]string{"OWNER", "WORK KEY", "TARGET", "VOLUME", "PURGING SINCE"}, rows)
}

func runnerImage(call *handwritten.Call, t *answer.Value) {
	said := "follows the service pin"
	if t.Text("runnerImage") != "" {
		said = "is pinned to its own runner image"
	}
	fmt.Fprintf(call.Out, "Target %s %s.\n", name(call), said)
	print(call, [][2]string{{"id", t.Cell("id")}, {"runner version", t.Cell("runnerVersion")}, {"runner image", t.Cell("runnerImage")},
		{"runner pin", t.Cell("runnerPin.version") + after(", ", t, "runnerPin.source")}, {"runner pin image", t.Cell("runnerPin.image")}})
}
