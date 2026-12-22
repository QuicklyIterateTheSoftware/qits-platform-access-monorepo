package operation

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// Window is the time a search looks at, both ends included, and how much it
// prints: --since, --until and --limit.
type Window struct {
	Since, Until time.Time
	Limit        int
}

var back = regexp.MustCompile(`^\d{1,9}[smhd]$`)

// WindowOf reads the options. A time after now is now.
func WindowOf(call *handwritten.Call) (Window, error) {
	limit, _ := strconv.Atoi(call.Text("limit")) // the parser checked it
	// The events log keeps no finer time.
	now := Now(call).Truncate(time.Microsecond)
	w := Window{Until: now, Limit: limit}
	read := func(option string) (time.Time, error) {
		text := call.Text(option)
		if back.MatchString(text) {
			d, ok := Duration(text)
			if ok {
				return now.Add(-d), nil
			}
		} else if at, err := time.Parse(time.RFC3339Nano, strings.ToUpper(text)); err == nil {
			return at, nil
		}
		return now, failure.Usagef("--%s: '%s' is neither an ISO-8601 instant (2026-10-01T18:00:00Z) nor a time back from now (90s, 15m, 2h, 7d).", option, text)
	}
	var err error
	if w.Since, err = read("since"); err != nil {
		return w, err
	}
	if call.Text("until") != "" {
		if w.Until, err = read("until"); err != nil {
			return w, err
		}
		if w.Until.After(now) {
			w.Until = now
		}
	}
	if w.Since.After(w.Until) {
		return w, failure.Usagef("--since (%s) is after --until (%s): the window holds nothing. Give a --since before the --until.",
			Instant(w.Since), Instant(w.Until))
	}
	return w, nil
}

// Print writes what was found: with -o json one object on one line, whose
// list has the name; else the window, a line for each, and whether there are
// more.
func (w Window) Print(call *handwritten.Call, name string, found []*answer.Value, truncated bool, line func(*answer.Value) string) {
	since, until := Instant(w.Since), Instant(w.Until)
	if call.Line.JSON {
		all := answer.Of(map[string]any{})
		all.Set(name, answer.List(found))
		all.Set("truncated", truncated)
		all.Set("window", map[string]string{"since": since, "until": until})
		fmt.Fprintln(call.Out, all.Line())
		return
	}
	fmt.Fprintf(call.Out, "window: %s .. %s\n", since, until)
	for _, one := range found {
		fmt.Fprintln(call.Out, line(one))
	}
	if truncated {
		fmt.Fprintf(call.Out, "… truncated: %d shown, more in the window\n", len(found))
	}
}

// At sends the line to another path of the app than its command states.
func At(call *handwritten.Call, path string) {
	node := *call.Line.Node
	command := *node.Command
	command.Path = path
	node.Command = &command
	call.Line.Node = &node
}
