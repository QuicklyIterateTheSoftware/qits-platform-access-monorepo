package cli

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// harnessNames are the names of the harnesses for people, as the web app says them.
var harnessNames = map[string]string{"CLAUDE": "Claude Code", "AGY": "Antigravity"}

func harnessName(harness string) string {
	if name := harnessNames[harness]; name != "" {
		return name
	}
	return safetext.Line(harness)
}

// nextWorker is what stands below the table of `qits work queue` (qits-5618): the
// harnesses of new workers, which worker comes next and when, who is passed
// over, and the quotas. A service can name one plain field as its text, and this is put together.
// It is "" for every other operation, and for a service from before.
func nextWorker(operation string, value any) string {
	if operation != "getWorkQueue" {
		return ""
	}
	queue := answer.Of(value)
	var lines []string
	if harnesses := queue.Texts("settings.harnesses"); len(harnesses) > 0 {
		turns := ""
		if len(harnesses) > 1 {
			turns = ", in turn"
		}
		lines = append(lines, "Harness of new workers"+turns+": "+safetext.Line(strings.Join(harnesses, ", ")))
	}
	if next := queue.At("nextWorker"); !next.Null() {
		if said := comes(queue, next); said != "" {
			lines = append(lines, "Next worker: "+said)
		}
		for _, passed := range next.Items("passedOver") {
			lines = append(lines, "Passed over: "+harnessName(passed.Text("harness"))+", "+safetext.Line(passed.Text("reason")))
		}
	}
	for _, worker := range queue.Items("workers") {
		status := safetext.Line(worker.Text("transitionStatus"))
		target := safetext.Line(cmp.Or(worker.Text("transitionTargetLabel"), worker.Text("transitionTarget")))
		if status == "" && target == "" {
			continue
		}
		name := safetext.Line(worker.Text("name"))
		if name == "" {
			name = safetext.Line(worker.Text("id"))
		}
		harness := safetext.Line(worker.Text("harness"))
		detail := harness
		if target != "" {
			if detail != "" {
				detail += " -> " + target
			} else {
				detail = target
			}
		}
		if status != "" {
			if detail != "" {
				detail += ", " + status
			} else {
				detail = status
			}
		}
		lines = append(lines, fmt.Sprintf("Transitioning: %s (%s)", name, detail))
	}
	lines = append(lines, quotas(queue, time.Now())...)
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// comes says which worker comes and when, or why none does; "" before the
// queue's first pass, when that is not known.
func comes(queue, next *answer.Value) string {
	harness, why := next.Text("harness"), safetext.Line(next.Text("reason"))
	name, left := harnessName(harness), next.Int("itemsLeft")
	switch {
	case queue.Text("mode") == "OFF":
		return "none by itself, because the queue is off"
	case harness == "" && why == "":
		return ""
	case harness == "":
		return "none. " + why
	case why != "":
		return name + ", but not yet. " + why
	case left == 1:
		return name + ", after 1 more item is finished"
	case left > 1:
		return fmt.Sprintf("%s, after %d more items are finished", name, left)
	case queue.Int("waiting") > 0:
		return name + ", within half a minute"
	default:
		return name + ", as soon as there is an item"
	}
}
