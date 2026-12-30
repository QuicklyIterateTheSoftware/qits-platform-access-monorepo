package nodes

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // a machine or an image need not have the time zones

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

var addSchedule = operation.Command(platform.Nodes, index.Command{
	Command: "nodes maintenance schedule add",
	Summary: "Add a recurring maintenance window to a node: on --days, or every day, from --start to --end in --zone. It begins and ends by itself.",
	Notes: []string{
		"An --end at or before --start is on the next day, so 22:00 to 06:00 goes over midnight. Equal is a whole day.",
		"When the hours include now, it begins at once.",
		"--days takes MON to SUN or the whole names, in any case.",
		"**With --containers stop every container there is stopped at each start, the desk and the workspaces too,** and starts again at its end. It names those that run now and asks first; --yes does not ask.",
		pause,
	},
	Examples: []string{
		`qits nodes maintenance schedule add --node buildbox --days SAT,SUN --start 22:00 --end 06:00 --zone Europe/Berlin --reason "backups"`,
		"qits nodes maintenance schedule add --node buildbox --start 03:00 --end 04:00 --zone UTC",
	},
	Method: "POST", Path: windows + "/schedules", BodyType: "application/json", BodyRequired: true, AnswerType: "application/json",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	Args: []index.Arg{
		ofNode,
		{Key: "days", In: "body", Name: "days", Options: []string{"--days"}, Type: "array", Items: "string",
			Enum:        []any{"MON", "TUE", "WED", "THU", "FRI", "SAT", "SUN", "MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY", "SUNDAY"},
			Description: "The days on which it starts, in any case, also by their first three letters. Left out or empty: every day."},
		{Key: "start", In: "body", Name: "start", Options: []string{"--start"}, Type: "string", Required: true, Description: "When it starts, HH:MM in the local time of the zone."},
		{Key: "end", In: "body", Name: "end", Options: []string{"--end"}, Type: "string", Required: true, Description: "When it ends, likewise. At or before start it ends on the next day, so 22:00 to 06:00 goes over midnight; equal is a whole day."},
		{Key: "zone", In: "body", Name: "zone", Options: []string{"--zone"}, Type: "string", Required: true, Description: "The time zone by its name in the IANA database, such as Europe/Berlin."},
		{Key: "reason", In: "body", Name: "reason", Options: []string{"--reason"}, Type: "string", Description: "Why, for people."},
		{Key: "containers", In: "body", Name: "containers", Options: []string{"--containers"}, Type: "string", Enum: []any{"keep", "stop"}, Description: "What becomes of the containers that run when it starts. Left out, it is keep."},
		{Key: "yes", Options: []string{"--yes"}, Type: "boolean", Description: "Do not ask before a window that stops containers."},
	},
}, beforeAdd, func(call *handwritten.Call, v *answer.Value) {
	for _, path := range []string{"id", "days", "start", "end", "zone", "containers", "reason", "holds", "nextStartsAt", "createdBy"} {
		call.Printf("%-12s  %s\n", path, operation.Cell(v.At(path)))
	}
})

// beforeAdd asks before a window that stops containers, with its first time.
func beforeAdd(ctx context.Context, call *handwritten.Call) error {
	const later = "The window stops whatever runs there each time it starts."
	now := operation.Now(call)
	from, until, ok := first(call.Texts("days"), call.Text("start"), call.Text("end"), call.Text("zone"), now)
	if !ok { // the service says what is wrong, or knows more than this program
		return askToStop(ctx, call, false, later)
	}
	const form = "Mon 2006-01-02 15:04"
	zone := answer.Line(call.Text("zone"))
	if !from.After(now) {
		return askToStop(ctx, call, true, fmt.Sprintf("Its hours include now: it stops them AT ONCE, until %s (%s). %s", until.Format(form), zone, later))
	}
	return askToStop(ctx, call, false, fmt.Sprintf("The first time is from %s to %s (%s). %s", from.Format(form), until.Format(form), zone, later))
}

// first is the window that holds at a time, or else the next one, by the rules of nodes-control (its contract, section 14.13).
func first(days []string, start, end, zone string, at time.Time) (from, until time.Time, _ bool) {
	begins, ok1 := clock(start)
	ends, ok2 := clock(end)
	in, err := time.LoadLocation(zone)
	if !ok1 || !ok2 || err != nil || zone == "" || zone == "Local" {
		return from, until, false
	}
	if ends <= begins {
		ends += 24 * time.Hour
	}
	y, m, d := at.In(in).Date()
	for offset := -1; offset <= 8; offset++ {
		day := time.Date(y, m, d+offset, 0, 0, 0, 0, time.UTC)
		if len(days) > 0 && !slices.ContainsFunc(days, func(name string) bool {
			whole := day.Weekday().String()
			return strings.EqualFold(name, whole) || strings.EqualFold(name, whole[:3])
		}) {
			continue
		}
		from, until = local(day.Add(begins), in), local(day.Add(ends), in)
		if from.Before(until) && until.After(at) {
			return from, until, true
		}
	}
	return from, until, false
}

// local is when the clocks of a zone show what wall shows in UTC. When they are put forward over it, it is that moment.
func local(wall time.Time, zone *time.Location) time.Time {
	at := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, zone)
	_, offset := at.Zone()
	begins, ends := at.ZoneBounds()
	switch shown := at.Unix() + int64(offset); {
	case shown < wall.Unix():
		return ends
	case shown > wall.Unix():
		return begins
	}
	return at
}

var clockForm = regexp.MustCompile(`^([01]?[0-9]|2[0-3]):([0-5][0-9])(?::([0-5][0-9]))?$`)

// clock reads HH:MM or HH:MM:SS, since midnight.
func clock(text string) (since time.Duration, _ bool) {
	found := clockForm.FindStringSubmatch(text)
	if found == nil {
		return 0, false
	}
	for i, unit := range []time.Duration{time.Hour, time.Minute, time.Second} {
		n, _ := strconv.Atoi(found[i+1]) // no seconds are 0
		since += time.Duration(n) * unit
	}
	return since, true
}
