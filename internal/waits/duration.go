package waits

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

var (
	shortForm = regexp.MustCompile(`^(\d+[dhms])+$`)
	shortPart = regexp.MustCompile(`(\d+)([dhms])`)
	isoForm   = regexp.MustCompile(`(?i)^P(?:([-+]?\d+)D)?(?:T(?:([-+]?\d+)H)?(?:([-+]?\d+)M)?(?:([-+]?\d+)(?:[.,](\d{1,9}))?S)?)?$`)
)

// iso is a duration as the service takes it (PT2H), from 30m, 2h, 1h30m, 1d or
// ISO-8601; "" when none is given. option names it in a refusal.
func iso(given, option string) (string, error) {
	if given == "" {
		return "", nil
	}
	unreadable := failure.Usagef("%s '%s' is not a duration. Write 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H).", option, given)
	var parts [][2]string
	if lower := strings.ToLower(given); shortForm.MatchString(lower) {
		for _, part := range shortPart.FindAllStringSubmatch(lower, -1) {
			parts = append(parts, [2]string{part[1], part[2]})
		}
	} else if found := isoForm.FindStringSubmatch(given); found != nil && !strings.HasSuffix(strings.ToUpper(given), "T") {
		for i, unit := range []string{"d", "h", "m", "s"} {
			if found[i+1] != "" {
				parts = append(parts, [2]string{found[i+1], unit})
			}
		}
		if found[5] != "" { // a part of a second has the sign of its seconds
			nanos := found[5] + strings.Repeat("0", 9-len(found[5]))
			if strings.HasPrefix(found[4], "-") {
				nanos = "-" + nanos
			}
			parts = append(parts, [2]string{nanos, "ns"})
		}
	}
	if len(parts) == 0 {
		return "", unreadable
	}
	var total time.Duration
	for _, part := range parts {
		n, err := strconv.ParseInt(part[0], 10, 64)
		unit := map[string]time.Duration{"d": 24 * time.Hour, "h": time.Hour, "m": time.Minute, "s": time.Second, "ns": 1}[part[1]]
		more := time.Duration(n) * unit
		if err != nil || more/unit != time.Duration(n) || (more > 0) == (total > 0) && more != 0 && (total+more > 0) != (more > 0) {
			return "", unreadable
		}
		total += more
	}
	if total <= 0 {
		return "", failure.Usagef("%s must be longer than nothing, not '%s'.", option, given)
	}
	return isoText(total), nil
}

// isoText is a positive duration as Java writes it: PT25H30M.
func isoText(d time.Duration) string {
	out, seconds := "PT", d%time.Minute
	if d >= time.Hour {
		out += fmt.Sprintf("%dH", d/time.Hour)
	}
	if minutes := d % time.Hour / time.Minute; minutes > 0 {
		out += fmt.Sprintf("%dM", minutes)
	}
	if seconds > 0 {
		out += strconv.FormatInt(int64(seconds/time.Second), 10)
		if nanos := seconds % time.Second; nanos > 0 {
			out += "." + strings.TrimRight(fmt.Sprintf("%09d", nanos), "0")
		}
		out += "S"
	}
	return out
}

// longest is the most any wait may run.
const longest = 24 * time.Hour

var instant = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d(:\d\d(\.\d{1,9})?)?(Z|[-+]\d\d(:\d\d)?)$`)

// until is the time from now to the instant as a duration, rounded up, so that
// the timer never fires early.
func until(given string, now time.Time) (string, error) {
	at, err := parseInstant(given)
	if err != nil {
		return "", failure.Usagef("--until '%s' is not an instant. Write ISO-8601 with a zone: 2026-11-18T03:05:00Z or 2026-11-18T04:05:00+01:00.", given)
	}
	left, is := at.Sub(now), now.UTC().Format(time.RFC3339Nano)
	if left <= 0 {
		return "", failure.Usagef("--until %s is not in the future: it is %s now.", given, is)
	}
	if left > longest {
		return "", failure.Usagef("--until %s is more than 24h away (it is %s now): the most any wait may run is 24h.", given, is)
	}
	if rest := left % time.Second; rest > 0 {
		left += time.Second - rest
	}
	return isoText(left), nil
}

// parseInstant also takes a time without seconds, and an offset without
// minutes.
func parseInstant(given string) (time.Time, error) {
	given = strings.ToUpper(given)
	if !instant.MatchString(given) {
		return time.Time{}, fmt.Errorf("no instant")
	}
	for _, layout := range []string{"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05Z07", "2006-01-02T15:04Z07:00", "2006-01-02T15:04Z07"} {
		if at, err := time.Parse(layout, given); err == nil {
			return at, nil
		}
	}
	return time.Time{}, fmt.Errorf("no instant")
}
