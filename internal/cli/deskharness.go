package cli

import (
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// deskHarnesses is what stands below the fields of `qits projects desk harness`
// (qits-5878, qits-5888): each harness the desk can run, any configured model
// or effort override, whether it is refused (not signed in), and whether its
// provider quota is currently used up and when it resets. It is "" for every
// other operation, and for a service from before harnesses.
func deskHarnesses(operation string, value any) string {
	return deskHarnessesAt(operation, value, time.Now())
}

func deskHarnessesAt(operation string, value any, now time.Time) string {
	if operation != "chooseFrontDeskHarness" {
		return ""
	}
	root := answer.Of(value)
	if !root.At("harnesses").IsList() {
		return ""
	}
	var lines []string
	for _, h := range root.Items("harnesses") {
		name := safetext.Line(h.Text("displayName"))
		if name == "" {
			name = harnessName(h.Text("harness"))
		}
		if name == "" {
			continue
		}
		var notes []string
		if model := safetext.Line(h.Text("model")); model != "" {
			notes = append(notes, "model "+model)
		}
		if effort := safetext.Line(h.Text("effort")); effort != "" {
			notes = append(notes, "effort "+effort)
		}
		if h.False("usable") {
			if why := safetext.Line(h.Text("refusal")); why != "" {
				notes = append(notes, why)
			} else {
				notes = append(notes, "cannot be used now")
			}
		}
		if q := deskQuotaUsedUp(h.At("quotaUsedUp"), now); q != "" {
			notes = append(notes, q)
		}
		if len(notes) > 0 {
			lines = append(lines, name+": "+strings.Join(notes, "; "))
		} else {
			lines = append(lines, name)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Harnesses:\n" + strings.Join(lines, "\n") + "\n"
}

var deskQuotaWindowNames = map[string]string{
	"FIVE_HOUR": "5-hour limit",
	"WEEKLY":    "weekly limit",
}

func deskQuotaUsedUp(usedUp *answer.Value, now time.Time) string {
	if usedUp == nil || usedUp.Null() {
		return ""
	}
	reset, resets := instant(usedUp, "resetsAt")
	if resets && !now.Before(reset) {
		return ""
	}
	base := "quota used up"
	if w := deskQuotaWindowNames[usedUp.Text("window")]; w != "" {
		base += " (" + w + ")"
	}
	if resets {
		return base + ", resets " + minute(reset) + " UTC"
	}
	return base + ", reset time not known"
}
