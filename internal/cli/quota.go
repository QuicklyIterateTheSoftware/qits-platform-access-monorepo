package cli

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The names of an Antigravity limit's group, and of the windows, for people.
var (
	groupNames  = map[string]string{"gemini": "Gemini models", "3p": "other models"}
	windowNames = map[string]string{"FIVE_HOUR": "5 hours", "WEEKLY": "weekly"}
)

// quotas are the lines of `qits work queue` on how much of each provider's
// usage limits is used (qits-5724): none from a service from before.
func quotas(queue *answer.Value, now time.Time) (lines []string) {
	if !queue.At("quotas").IsList() {
		return nil
	}
	known := map[string]bool{}
	for _, quota := range queue.Items("quotas") {
		harness := quota.Text("harness")
		known[harness] = true
		lines = append(lines, "Quota of "+harnessName(harness)+said(quota, now))
	}
	for _, harness := range queue.Texts("settings.harnesses") {
		if !known[harness] {
			lines = append(lines, "Quota of "+harnessName(harness)+": not known yet")
		}
	}
	return lines
}

func said(quota *answer.Value, now time.Time) string {
	text := ""
	if group := quota.Text("group"); group != "" {
		text = " (" + named(groupNames, group) + ")"
	}
	text += ": " + named(windowNames, quota.Text("window")) + " "
	reset, resets := instant(quota, "resetsAt")
	if resets && !now.Before(reset) {
		text += "not used since the reset at " + minute(reset) + " UTC"
	} else {
		used, _ := strconv.ParseFloat(quota.Text("usedPercent"), 64)
		text += fmt.Sprintf("%d%% used", int(math.Floor(used)))
		if resets {
			text += ", resets " + minute(reset) + " UTC"
		}
		if at, ok := instant(quota, "reportedAt"); ok {
			text += ", as of " + ago(now.Sub(at))
		}
	}
	if quota.False("counts") {
		text += ". Its workers do not use these models"
	}
	if held, ok := instant(quota, "heldUntil"); ok && now.Before(held) {
		until := held.UTC().Format("15:04")
		if held.UTC().Format(time.DateOnly) != now.UTC().Format(time.DateOnly) {
			until = minute(held)
		}
		text += ". Held back until " + until + " UTC"
	}
	return text
}

func named(names map[string]string, key string) string {
	if name := names[key]; name != "" {
		return name
	}
	return safetext.Line(key)
}

func instant(v *answer.Value, field string) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339, v.Text(field))
	return at, err == nil
}

func minute(at time.Time) string { return at.UTC().Format("2006-01-02 15:04") }

func ago(d time.Duration) string {
	count := func(n int, unit string) string {
		if n != 1 {
			unit += "s"
		}
		return fmt.Sprintf("%d %s ago", n, unit)
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return count(int(d/time.Minute), "minute")
	case d < 48*time.Hour:
		return count(int(d/time.Hour), "hour")
	}
	return count(int(d/(24*time.Hour)), "day")
}
