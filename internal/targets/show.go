package targets

import (
	"fmt"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

func after(between string, v *answer.Value, path string) string {
	if v.Text(path) == "" {
		return ""
	}
	return between + v.Cell(path)
}

// slots: `ws 1/2≤4, desk 0/1, total 3/8` is used/reserved≤most of each type,
// then all used of the total.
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

func releaseMemory(t *answer.Value) string {
	if !t.At("releaseMemory").Object() {
		return "-"
	}
	return fmt.Sprintf("%d/%d MB", t.Int("releaseMemory.used"), t.Int("releaseMemory.total"))
}

func updated(call *handwritten.Call, t *answer.Value) {
	fmt.Fprintf(call.Out, "Target %s: %s, %s.\n", t.Cell("name"), slots(t), t.Cell("description"))
	if _, changed := call.Line.Values["release-memory"]; changed {
		fmt.Fprintf(call.Out, "Release memory: %s.\n", releaseMemory(t))
	}
}
