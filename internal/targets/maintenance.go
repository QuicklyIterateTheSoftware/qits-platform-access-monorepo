package targets

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
)

// window makes instants of --starts-at and --until. A duration counts from
// now, for --until from the start.
func window(_ context.Context, call *handwritten.Call) error {
	from := operation.Now(call)
	for _, key := range []string{"starts-at", "until"} {
		if _, ok := call.Line.Values[key]; !ok {
			continue
		}
		text := call.Text(key)
		at, err := time.Parse(time.RFC3339Nano, strings.ToUpper(text))
		if d, ok := operation.Duration(text); ok {
			if d <= 0 {
				return failure.Usagef("--%s must be a duration longer than zero, not '%s'.", key, text)
			}
			at, err = from.Add(d), nil
		}
		if err != nil {
			return failure.Usagef("--%s must be an instant such as 2026-12-17T18:00:00Z, or a duration such as 2h, 90m, 1d or 1h30m, not '%s'.", key, text)
		}
		call.Line.Values[key] = operation.Instant(at)
		from = at
	}
	if call.On("end-leases") {
		call.Line.Values["end-leases"] = "END"
	} else {
		delete(call.Line.Values, "end-leases")
	}
	return nil
}

var (
	week      = []string{"MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY", "SUNDAY"}
	timeOfDay = regexp.MustCompile(`^([01]?\d|2[0-3]):[0-5]\d$`)
)

// schedule checks the days and times of a recurring window.
func schedule(_ context.Context, call *handwritten.Call) error {
	if given, _ := call.Line.Values["days"].([]any); given != nil {
		days := []any{}
		for _, one := range given {
			text := strings.ToUpper(fmt.Sprint(one))
			i := slices.IndexFunc(week, func(day string) bool { return day == text || day[:3] == text })
			if i < 0 {
				return failure.Usagef("--days takes MON, TUE, WED, THU, FRI, SAT or SUN (or the whole name), not '%s'.", one)
			}
			if !slices.Contains(days, any(week[i])) {
				days = append(days, week[i])
			}
		}
		call.Line.Values["days"] = days
		if len(days) == 0 {
			delete(call.Line.Values, "days")
		}
	}
	for _, key := range []string{"start", "end"} {
		text := call.Text(key)
		if !timeOfDay.MatchString(text) {
			return failure.Usagef("--%s must be a time of day as HH:mm, such as 22:00, not '%s'.", key, text)
		}
		if len(text) == 4 {
			text = "0" + text
		}
		call.Line.Values[key] = text
	}
	return nil
}

func started(call *handwritten.Call, t *answer.Value) {
	verb := "goes into maintenance at " + t.Cell("maintenanceWindow.startsAt")
	if t.True("maintenance.active") {
		verb = "is in maintenance"
	}
	until := "`qits targets maintenance end`"
	if t.Text("maintenanceWindow.until") != "" {
		until = t.Cell("maintenanceWindow.until")
	}
	running := "finish"
	if t.Text("maintenanceWindow.leases") == "END" {
		running = "are ended"
	}
	fmt.Fprintf(call.Out, "Target %s %s, until %s. It gets no new lease; its running leases %s.\n", name(call), verb, until, running)
}

func ended(call *handwritten.Call, t *answer.Value) {
	still := "It is out of maintenance."
	if t.True("maintenance.active") {
		still = "A scheduled window still holds it" + after(", until ", t, "maintenance.until") + "."
	}
	fmt.Fprintf(call.Out, "Ended the maintenance window of target %s. %s\n", name(call), still)
}

func schedules(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, s := range v.Items("") {
		rows = append(rows, []string{s.Cell("id"), days(s), s.Cell("start"), s.Cell("end"), s.Cell("zone"), s.Cell("nextStartsAt"),
			s.Cell("reason"), s.Cell("createdBy")})
	}
	call.Table([]string{"ID", "DAYS", "START", "END", "ZONE", "NEXT START", "REASON", "CREATED BY"}, rows)
}

func days(s *answer.Value) string {
	given := s.Texts("days")
	if len(given) == 0 || len(given) == 7 {
		return "every day"
	}
	for i, day := range given {
		if day = answer.Line(day); len(day) > 3 {
			day = day[:1] + strings.ToLower(day[1:3])
		}
		given[i] = day
	}
	return strings.Join(given, ",")
}

func scheduled(s *answer.Value) string {
	return days(s) + " " + s.Cell("start") + "-" + s.Cell("end") + " " + s.Cell("zone") + ", next " + s.Cell("nextStartsAt")
}

// maintenance is the column of the list: the window that holds the target,
// else the next one.
func maintenance(t *answer.Value) string {
	if t.True("maintenance.active") {
		text := "until ended"
		if t.Text("maintenance.until") != "" {
			text = "until " + t.Cell("maintenance.until")
		}
		if t.Text("maintenance.kind") == "SCHEDULED" {
			text = "scheduled " + text
		}
		if t.Text("maintenance.reason") != "" {
			text += " (" + answer.Cut(t.Cell("maintenance.reason"), 30) + ")"
		}
		return text
	}
	next, at := "-", time.Time{}
	sooner := func(word string, v *answer.Value, path string) {
		starts, err := time.Parse(time.RFC3339Nano, v.Text(path))
		if err == nil && (at.IsZero() || starts.Before(at)) {
			next, at = word+" "+v.Cell(path), starts
		}
	}
	for _, s := range t.Items("maintenanceSchedules") {
		sooner("next", s, "nextStartsAt")
	}
	sooner("from", t.At("maintenanceWindow"), "startsAt")
	return next
}

func maintenanceRows(t *answer.Value) [][2]string {
	now, window := t.At("maintenance"), t.At("maintenanceWindow")
	text := "no"
	if now.True("active") {
		text = "yes, " + strings.ReplaceAll(strings.ToLower(now.Cell("kind")), "_", " ") + after(" since ", now, "startedAt") +
			describe(now, "startedBy")
	}
	rows := [][2]string{{"maintenance", text}, {"maintenance window", "none"}}
	if window.Object() {
		rows[1][1] = "from " + window.Cell("startsAt") + describe(window, "setBy")
	}
	for _, s := range t.Items("maintenanceSchedules") {
		rows = append(rows, [2]string{"maintenance schedule", scheduled(s) + after(": ", s, "reason") + " (" + s.Cell("id") + ")"})
	}
	return rows
}

// describe is how a window ends, and who set it and why.
func describe(w *answer.Value, by string) string {
	until := ", until ended"
	if w.Text("until") != "" {
		until = ", until " + w.Cell("until")
	}
	return until + strings.ToLower(after(", leases ", w, "leases")) + after(", set by ", w, by) + after(": ", w, "reason")
}
