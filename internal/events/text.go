package events

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

// The limits of --limit.
var one, most = 1.0, 1000.0

var eventsText = index.Command{
	Command: "events",
	Summary: "Print qits-events domain events as they happen, one JSON object per line on stdout. Use it to watch the platform: release requests (ReleaseRequestStateChanged) and the ends of their build and publish (ReleaseRequestPhaseEnded). To wait for something, do not keep this running: declare it with `qits wait` and end your turn.",
	Notes: []string{
		"Each line is the event with its payload read as JSON. Live only: the stream has no replay, so start it before the thing you wait for; events that happen while it reconnects are missed. Notes go to stderr. Stops on SIGINT or SIGTERM.",
		"--filter takes exact event names. A pattern such as Build* is refused.",
	},
	Examples: []string{
		"qits events --filter=ReleaseRequestStateChanged,ReleaseRequestPhaseEnded",
		"qits events --filter=ReleaseRequestStateChanged | jq -r '.payload'",
	},
	ExitCodes: []string{
		"Stopped by SIGINT or SIGTERM, or stdout was closed.",
		"The platform refused the stream (401, 403 or another 4xx).",
		"Used wrongly (for example a pattern in --filter), not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "filter", Name: "filter", Options: []string{"--filter"}, Type: "string", Label: "names", Default: "*", Description: "Which events, as services subscribe to them: exact event names, comma-separated (for example ReleaseRequestStateChanged,EntityTransitioned), or * for every event. No patterns."},
	},
	NoOutput: true,
}

var queryText = index.Command{
	Command: "events query",
	Summary: "Print the qits-events domain events that already happened in a window of time, oldest first, from the events log. It answers with what exists when it is called and never waits for a new event; `qits events` is the live form.",
	Notes: []string{
		"The window is --since to --until, both inclusive; --since is an hour ago and --until is now unless given. When more than --limit events fall in it, the newest --limit are kept. The text form starts with a line giving the window as two absolute instants, then prints one JSON object per event, the same line `qits events` prints, and ends with a line saying so when the answer was cut. -o json prints one object: {\"events\": [...], \"truncated\": true|false, \"window\": {\"since\": ..., \"until\": ...}}.",
		"--filter takes exact event names, as `qits events` does. A pattern such as Build* is refused.",
	},
	Examples: []string{
		"qits events query --filter=ReleaseRequestPhaseEnded --since 1d",
		"qits events query --filter=ReleaseRequestChanged --since 2026-10-01T18:00:00Z --until 2026-10-01T19:00:00Z",
		"qits events query --since 15m -o json | jq -r '.events[].name'",
	},
	ExitCodes: []string{
		"Done.",
		"The platform refused (the message names the status), or cannot be reached.",
		"Used wrongly (a pattern in --filter, a time that cannot be read, --since after --until, a --limit outside 1..1000), not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "filter", Name: "filter", Options: []string{"--filter"}, Type: "string", Label: "names", Default: "*", Description: "Which events: exact event names, comma-separated (for example ReleaseRequestStateChanged,EntityTransitioned), or * for every event. No patterns."},
		{Key: "since", Name: "since", Options: []string{"--since"}, Type: "string", Label: "time", Default: "1h", Description: "Where the window starts, inclusive: an ISO-8601 instant (2026-10-01T18:00:00Z) or a time back from now, a whole number with s, m, h or d (90s, 15m, 2h, 7d)."},
		{Key: "until", Name: "until", Options: []string{"--until"}, Type: "string", Label: "time", Description: "Where the window ends, inclusive, in the same two forms. A time after now is taken as now. Default: now."},
		{Key: "limit", Name: "limit", Options: []string{"--limit"}, Type: "integer", Default: float64(100), Minimum: &one, Maximum: &most, Description: "At most this many, 1 to 1000. When more match, the newest are kept."},
	},
}
