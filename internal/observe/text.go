package observe

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

// The limits of the options.
var one, most, twoMonths, fiveWeeks = 1.0, 1000.0, 720.0, 35.0

var observeText = index.Command{
	Command: "observe",
	Summary: "Print what qits-observability takes in (logs, spans with their events, metrics) as it arrives. Use it to watch a service's errors or to follow one trace live. The service applies the filters and sends only the records that match.",
	Notes: []string{
		"Each --filter is one group of conditions, separated by spaces, that must all hold. A record that fits any group is printed. Live only: records that arrive while it reconnects are missed. Notes go to stderr. Stops on SIGINT or SIGTERM.",
		"Conditions: F=V equal and F^=V starts with (both match case: status=ERROR, not status=error), F~V contains (any case), F? present, !F absent, level>=V severity at or above V (TRACE, DEBUG, INFO, WARN, ERROR, FATAL or 1-24).",
		"Fields: kind service trace span level body name status event attr.<key> resource.<key>. attr.<key> is the record's own attribute, resource.<key> its resource's. Quote a value that holds spaces: body~\"connection refused\".",
		"Subcommands read what the buffer holds now and do not wait: query searches it with these filters, sources lists its buckets, and errors, slow-spans and metrics sum up one bucket. issues reads the stored error issues, which outlive the buffer, and memory each service's container memory peak, limit and OOM kills over the last days.",
		"A span's exception is an event of the span: event=exception finds it. attr.exception.type? matches logs only.",
		"F=V and F^=V match case: status=ERROR, not status=error. F~V ignores case.",
		"level takes >= only (level>=WARN), and only logs have a level.",
		"--filter '*' streams every record, which can be a lot.",
		"The stream and the subcommands take qits:admin, qits:admin-agent, qits:desk-admin or qits:agent, but for issues dismiss, which qits:agent may not.",
	},
	Examples: []string{
		"qits observe --filter 'kind=log level>=ERROR' --filter 'kind=span event=exception'",
		"qits observe --filter 'service^=qits-ci kind=log body~\"connection refused\"'",
		"qits observe --filter 'trace=4bf92f3577b34da6a3ce929d0e0e4736'",
		"qits observe --filter 'kind=log level>=WARN' -o json | jq -r .record.body",
		"qits observe --filter 'service=qits-ci-daemon'",
		"qits observe --filter 'service=qits-ci-daemon resource.qits.ci.run_id=5f2c0a9e-1b7d-4c2e-9a41-3d8e6f0b2c17'",
	},
	ExitCodes: []string{
		"Stopped by SIGINT or SIGTERM, or stdout was closed.",
		"The platform refused the socket (401, 403 or another 4xx).",
		"A --filter cannot be read or the service refused the filters, not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "filter", Name: "filter", Options: []string{"--filter"}, Type: "array", Items: "string", Label: "conditions", Raw: true, Required: true, Description: "One group of conditions, for example 'kind=log level>=ERROR'. Give it again for another group. '*' streams every record."},
	},
}

var queryText = index.Command{
	Command: "observe query",
	Summary: "Print the logs, spans and metrics qits-observability still holds for a window of time, oldest first, filtered as `qits observe` filters. It answers with what the service holds when it is called and never waits for a new record; `qits observe` is the live form.",
	Notes: []string{
		"The window is --since to --until, both inclusive; --since is an hour ago and --until is now unless given. A record is in the window by its own time: a log's time, a span's start. A metric keeps only its latest point, so a metric is found only when that point is in the window. When more than --limit records match, the newest --limit are kept.",
		"The service keeps a bounded buffer, not a history. When the window starts before the oldest record it still holds, a note on stderr says so: an empty answer there is not proof that nothing happened.",
		"The text form starts with a line giving the window as two absolute instants, then prints one line per record, the line `qits observe` prints, and ends with a line saying so when the answer was cut. -o json prints one object: {\"records\": [...], \"truncated\": true|false, \"window\": {\"since\": ..., \"until\": ...}}, each record the frame the live stream sends.",
		"--filter takes the conditions and fields `qits observe` takes; see `qits observe --help`.",
		"--source takes a key as the service's telemetry sources list it (_service/<name>, a repository or a workspace). Without it every source is searched.",
	},
	Examples: []string{
		"qits observe query --filter 'kind=log level>=ERROR' --since 2h",
		"qits observe query --filter 'trace=4bf92f3577b34da6a3ce929d0e0e4736' --since 1d --limit 1000",
		"qits observe query --filter 'kind=span status=ERROR' --source _service/qits-ci -o json",
	},
	ExitCodes: []string{
		"Done.",
		"The platform refused (the message names the status), or cannot be reached.",
		"Used wrongly (a --filter that cannot be read or that the service refused, a time that cannot be read, --since after --until, a --limit outside 1..1000), not signed in, or the session ended.",
	},
	Method: "POST", Path: "/observability/api/telemetry/records/search",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "filter", Name: "filter", Options: []string{"--filter"}, Type: "array", Items: "string", Label: "conditions", Required: true, Raw: true, Description: "One group of conditions, for example 'kind=log level>=ERROR'. Give it again for another group. '*' matches every record."},
		{Key: "source", In: "body", Name: "source", Options: []string{"--source"}, Type: "string", Label: "key", Completes: "observe sources", Description: "Only this source's records: a key such as _service/qits-ci. Default: every source."},
		{Key: "since", Name: "since", Options: []string{"--since"}, Type: "string", Label: "time", Default: "1h", Description: "Where the window starts, inclusive: an ISO-8601 instant (2026-10-01T18:00:00Z) or a time back from now, a whole number with s, m, h or d (90s, 15m, 2h, 7d)."},
		{Key: "until", Name: "until", Options: []string{"--until"}, Type: "string", Label: "time", Description: "Where the window ends, inclusive, in the same two forms. A time after now is taken as now. Default: now."},
		{Key: "limit", In: "body", Name: "limit", Options: []string{"--limit"}, Type: "integer", Default: float64(100), Minimum: &one, Maximum: &most, Description: "At most this many, 1 to 1000. When more match, the newest are kept."},
	},
}

var errorsText = index.Command{
	Command: "observe errors",
	Summary: "Recent errors in one bucket, grouped by trace: spans with an error status, their exception events with stack traces, and ERROR logs. Start here when a failure needs explaining; follow a trace with `qits observe query --filter 'trace=<id>'`.",
	Notes: []string{
		"The table shows each trace, its service, how many error spans and logs it has, and the first message; -o json has every span, event and log in full.",
	},
	Examples: []string{
		"qits observe errors --source _service/qits-ci --since-minutes 30",
		"qits observe errors --repository-id <repo> --workspace-id <workspace> -o json",
	},
	ExitCodes: []string{
		"Done.",
		"The platform refused (for example a --limit above 1000, HTTP 400), or cannot be reached.",
		"Used wrongly (for example no bucket named), not signed in, or the session ended.",
	},
	Method: "GET", Path: "/observability/api/telemetry/errors",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "source", In: "query", Name: "source", Options: []string{"--source"}, Type: "string", Label: "key", Completes: "observe sources", Description: "The bucket: a key as `qits observe sources` lists it, such as _service/qits-ci. Wins over --repository-id and --workspace-id."},
		{Key: "repository-id", In: "query", Name: "repositoryId", Options: []string{"--repository-id"}, Type: "string", Label: "id", Description: "With --workspace-id, the bucket of one workspace: its repository's id."},
		{Key: "workspace-id", In: "query", Name: "workspaceId", Options: []string{"--workspace-id"}, Type: "string", Label: "id", Description: "With --repository-id, the bucket of one workspace: its id."},
		{Key: "service", In: "query", Name: "service", Options: []string{"--service"}, Type: "string", Label: "name", Description: "Only records of this service.name."},
		{Key: "since-minutes", In: "query", Name: "sinceMinutes", Options: []string{"--since-minutes"}, Type: "integer", Description: "Only errors received in the last n minutes. Default: everything buffered."},
		{Key: "limit", In: "query", Name: "limit", Options: []string{"--limit"}, Type: "integer", Description: "At most n traces, 1 to 1000. Default: 200."},
	},
}

var slowSpansText = index.Command{
	Command: "observe slow-spans",
	Summary: "Spans in one bucket that took at least --threshold-ms, slowest first: duration, service, span name, status and trace.",
	Notes: []string{
		"-o json has each span's attributes and events too.",
	},
	Examples: []string{
		"qits observe slow-spans --source _service/qits-ci --threshold-ms 1000",
		"qits observe slow-spans --repository-id <repo> --workspace-id <workspace> --since-minutes 10",
	},
	ExitCodes: []string{
		"Done.",
		"The platform refused (for example a --limit above 1000, HTTP 400), or cannot be reached.",
		"Used wrongly (for example no bucket named), not signed in, or the session ended.",
	},
	Method: "GET", Path: "/observability/api/telemetry/slow-spans",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "source", In: "query", Name: "source", Options: []string{"--source"}, Type: "string", Label: "key", Completes: "observe sources", Description: "The bucket: a key as `qits observe sources` lists it, such as _service/qits-ci. Wins over --repository-id and --workspace-id."},
		{Key: "repository-id", In: "query", Name: "repositoryId", Options: []string{"--repository-id"}, Type: "string", Label: "id", Description: "With --workspace-id, the bucket of one workspace: its repository's id."},
		{Key: "workspace-id", In: "query", Name: "workspaceId", Options: []string{"--workspace-id"}, Type: "string", Label: "id", Description: "With --repository-id, the bucket of one workspace: its id."},
		{Key: "service", In: "query", Name: "service", Options: []string{"--service"}, Type: "string", Label: "name", Description: "Only records of this service.name."},
		{Key: "threshold-ms", In: "query", Name: "thresholdMs", Options: []string{"--threshold-ms"}, Type: "integer", Label: "ms", Default: float64(500), Description: "The shortest duration to list, in milliseconds."},
		{Key: "since-minutes", In: "query", Name: "sinceMinutes", Options: []string{"--since-minutes"}, Type: "integer", Description: "Only spans received in the last n minutes. Default: everything buffered."},
		{Key: "limit", In: "query", Name: "limit", Options: []string{"--limit"}, Type: "integer", Description: "At most n spans, 1 to 1000. Default: 200."},
	},
}

var metricsText = index.Command{
	Command: "observe metrics",
	Summary: "The latest value of every metric series in one bucket: name, type, value, unit, service and the series' attributes. Gauges, counters and histograms alike, with no maths over time. TYPE is GAUGE, COUNTER, UP_DOWN_COUNTER, HISTOGRAM or EXPONENTIAL_HISTOGRAM and, for the sums and histograms, the temporality (CUMULATIVE or DELTA) follows it; -o json has the histogram fields too (count, sum, min, max, bounds, counts).",
	Notes: []string{
		"With --history it prints the values the buffer holds over time instead: every point of the series of --name, oldest first, one block per series. --attr narrows to the series with that attribute (repeatable, all must match).",
	},
	Examples: []string{
		"qits observe metrics --source _service/qits-ci",
		"qits observe metrics --source _service/qits-ci --name http.server.active_requests -o json",
		"qits observe metrics --source _service/qits-ci --history --name http.server.request.duration --attr http.route=/invoices",
	},
	ExitCodes: []string{
		"Done.",
		"The platform refused (the message names the status), or cannot be reached.",
		"Used wrongly (for example no bucket named, or --history without --name), not signed in, or the session ended.",
	},
	Method: "GET", Path: "/observability/api/telemetry/metrics",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "source", In: "query", Name: "source", Options: []string{"--source"}, Type: "string", Label: "key", Completes: "observe sources", Description: "The bucket: a key as `qits observe sources` lists it, such as _service/qits-ci. Wins over --repository-id and --workspace-id."},
		{Key: "repository-id", In: "query", Name: "repositoryId", Options: []string{"--repository-id"}, Type: "string", Label: "id", Description: "With --workspace-id, the bucket of one workspace: its repository's id."},
		{Key: "workspace-id", In: "query", Name: "workspaceId", Options: []string{"--workspace-id"}, Type: "string", Label: "id", Description: "With --repository-id, the bucket of one workspace: its id."},
		{Key: "service", In: "query", Name: "service", Options: []string{"--service"}, Type: "string", Label: "name", Description: "Only records of this service.name."},
		{Key: "name", In: "query", Name: "name", Options: []string{"--name"}, Type: "string", Label: "metric", Description: "Only the series of this metric, by its exact name. Required with --history."},
		{Key: "history", Name: "history", Options: []string{"--history"}, Type: "boolean", Description: "Print the points of the series over time instead of the latest value."},
		{Key: "attr", In: "query", Name: "attr", Options: []string{"--attr"}, Type: "array", Items: "string", Label: "key=value", Raw: true, Description: "With --history, only series whose attribute key has this value. Repeatable."},
	},
}

var memoryText = index.Command{
	Command: "observe memory",
	Summary: "Container memory per service, from the daily memory table qits-observability keeps for 35 days: the limit in force, the peak anon memory over the last --days days (container.memory.anon, the process's own memory) and how much of the limit that is, the cgroup peak (container.memory.peak, which includes the page cache) and its day, the OOM kills and how often the limit was hit (memory.events max, which counts page cache reclaim too). Days kept before the table recorded anon memory show it as unknown. Every service container is read, Java and Go alike.",
	Notes: []string{
		"With --service, also that service's deployed versions (peak anon, cgroup peak, limit, kills and hits each) and its days. Reads GET /observability/api/memory; -o json prints the service's answer.",
	},
	Examples: []string{
		"qits observe memory",
		"qits observe memory --days 3",
		"qits observe memory --service qits-workspaces-goservice",
		"qits observe memory --service qits-workspaces-goservice -o json",
		"qits observe memory --limits",
		"qits observe memory --limits --repository qits-artifacts-goservice",
		"qits observe memory --limits --service qits-containers -o json",
	},
	ExitCodes: []string{
		"Done.",
		"The platform refused (the message names the status), or cannot be reached.",
		"Used wrongly (for example --days outside 1 to 35, or --repository without --limits), not signed in, or the session ended.",
	},
	Method: "GET", Path: "/observability/api/memory",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "days", In: "query", Name: "days", Options: []string{"--days"}, Type: "integer", Minimum: &one, Maximum: &fiveWeeks, Description: "How many UTC days back, today included: 1 to 35. Default: 10."},
		{Key: "service", In: "query", Name: "service", Options: []string{"--service"}, Type: "string", Label: "name", Description: "Only this service (its service.name, such as qits-workspaces-goservice), with its versions and days."},
		{Key: "limits", Name: "limits", Options: []string{"--limits"}, Type: "boolean", Description: "Instead of the daily table, qits-maintenance's memory-limit decision per deployed application: the declared limit, the ten-day working-set peak the rule judges, the headroom, and the decision (raise, lower, keep, held) with its reason. The rule's window is always ten days, so --days does not apply. --service narrows it to one application."},
		{Key: "repository", Name: "repository", Options: []string{"--repository"}, Type: "string", Label: "name", Description: "With --limits, only the applications this repository deploys, such as qits-artifacts-goservice."},
	},
}

var issuesShowText = index.Command{
	Command: "observe issues show",
	Summary: "One error issue in full: state, service, first and last version, code location, first and last seen, occurrences, regressions, who dismissed it, the hourly counts, the sample stack trace, and the tickets of --project made from it.",
	Notes: []string{
		"-o json prints {\"issue\": ..., \"tickets\": [...]}.",
		"Make a ticket from an issue by naming its fingerprint as errorIssue in the ticket's payload:",
		"One issue may have many tickets, for example a new one after a regression; show lists them all.",
		"When the tickets cannot be read, the issue is still shown, with a line saying so.",
	},
	Examples: []string{
		"qits observe issues show 0123456789abcdef0123456789abcdef",
		"qits observe issues show 0123456789abcdef0123456789abcdef --hours 24 -o json",
	},
	ExitCodes: []string{
		"Done.",
		"The platform refused (for example an unknown fingerprint, HTTP 404), or cannot be reached.",
		"Used wrongly (for example a fingerprint that is not 32 hex characters), not signed in, or the session ended.",
	},
	Method: "GET", Path: "/observability/api/error-issues/{fingerprint}",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "fingerprint", In: "path", Name: "fingerprint", Position: 1, Type: "string", Required: true, Completes: "observe issues list", Description: "The issue's fingerprint, 32 hex characters."},
		{Key: "hours", In: "query", Name: "hours", Options: []string{"--hours"}, Type: "integer", Minimum: &one, Maximum: &twoMonths, Description: "The hourly counts of the last n hours, 1 to 720. Default: 168."},
		{Key: "project", Name: "project", Options: []string{"--project"}, Type: "string", Completes: "projects list", Default: "qits", Description: "The project whose tickets made from the issue are shown: its id or its slug."},
	},
}

var rulesListText = index.Command{
	Command: "observe rules list",
	Summary: "The metric rules of every deployed repository, the ones that are not OK first: state, since when, repository, rule, the value, the warn and crit thresholds and the description. A last column says when a rule is warming up (its window is not covered yet), carries a note, or has an error.",
	Notes: []string{
		"The repository id and rule id are what show takes.",
	},
	Examples: []string{
		"qits observe rules list",
		"qits observe rules list --project qits --state CRIT",
		"qits observe rules list --repository-id <repo> -o json",
	},
	ExitCodes: []string{
		"Done.",
		"The platform refused (the message names the status), or cannot be reached.",
		"Used wrongly (for example a --state that is none of the five), not signed in, or the session ended.",
	},
	Method: "GET", Path: "/observability/api/rules",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "project", In: "query", Name: "project", Options: []string{"--project"}, Type: "string", Completes: "projects list", Description: "Only the rules of this project: its id or its slug."},
		{Key: "repository-id", In: "query", Name: "repositoryId", Options: []string{"--repository-id"}, Type: "string", Label: "id", Description: "Only the rules of this repository (its id)."},
		{Key: "state", In: "query", Name: "state", Options: []string{"--state"}, Type: "string", Enum: []any{"OK", "WARN", "CRIT", "NO_DATA", "INVALID"}, Description: "Only rules in this state."},
	},
}
