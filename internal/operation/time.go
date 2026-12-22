package operation

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// Now is the time of the call's clock.
func Now(call *handwritten.Call) time.Time {
	if call.Platform.Now != nil {
		return call.Platform.Now()
	}
	return time.Now()
}

var (
	iso   = regexp.MustCompile(`(?i)^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+(?:\.\d{1,9})?)S)?)?$`)
	parts = regexp.MustCompile(`(?i)^(?:\s*\d+[dhms])+$`)
	part  = regexp.MustCompile(`(?i)(\d+)([dhms])`)
)

// ISO reads an ISO-8601 duration of days and less: PT6H, P1D.
func ISO(text string) (time.Duration, bool) {
	found := iso.FindStringSubmatch(text)
	if found == nil || found[1]+found[2]+found[3]+found[4] == "" {
		return 0, false
	}
	short := ""
	for i, unit := range []string{"h", "h", "m", "s"} {
		value := found[i+1]
		if i == 0 && value != "" {
			days, err := strconv.Atoi(value)
			if err != nil || days > 100_000 {
				return 0, false
			}
			value = strconv.Itoa(24 * days)
		}
		if value != "" {
			short += value + unit
		}
	}
	d, err := time.ParseDuration(short)
	return d, err == nil
}

// Duration reads 30m, 2h, 1h30m or 1d, or an ISO-8601 duration.
func Duration(text string) (time.Duration, bool) {
	if d, ok := ISO(text); ok {
		return d, true
	}
	if !parts.MatchString(text) {
		return 0, false
	}
	var total time.Duration
	for _, found := range part.FindAllStringSubmatch(text, -1) {
		unit := map[string]time.Duration{"d": 24 * time.Hour, "h": time.Hour, "m": time.Minute, "s": time.Second}[strings.ToLower(found[2])]
		amount, err := strconv.ParseInt(found[1], 10, 64)
		if err != nil || amount > int64((1<<62-total)/unit) {
			return 0, false
		}
		total += time.Duration(amount) * unit
	}
	return total, true
}

// Instant is the time as the services write it: in UTC, with no more digits
// than it needs, in threes.
func Instant(t time.Time) string {
	for _, layout := range []string{"2006-01-02T15:04:05Z", "2006-01-02T15:04:05.000Z", "2006-01-02T15:04:05.000000Z"} {
		text := t.UTC().Format(layout)
		if same, err := time.Parse(time.RFC3339Nano, text); err == nil && same.Equal(t) {
			return text
		}
	}
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

// Bytes is a size for people.
func Bytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d B", n)
}
