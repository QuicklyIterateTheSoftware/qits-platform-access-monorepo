package releases

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

// requestOrOpen may be left out when --repository has one open request.
var requestOrOpen = index.Arg{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Filled: true,
	Completes: "release-request list", Description: "The request: its id as list shows it (qits-ci-service-rr-12), in any case, its uuid or the start of the uuid. Default, with --repository: the repository's one open request."}

// Commands are the ones that stay written in Go; docs/commands.md says why.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "release-request comments",
			Summary: "A release request's review threads: comments on the request, each thread either on the request as a whole or anchored to lines of one file. An unresolved thread holds the request's approval back (HTTP 409 THREADS_UNRESOLVED on approve).",
			Notes: []string{
				"Bare, it lists the threads that have comments you have not read yet, with those comments; --include-read lists every thread with every comment. Listing marks every comment it shows as read for you, so the next bare call shows only what is new since. create starts a thread or replies to one, update edits your own comment, resolve and unresolve close and reopen a thread.",
				"Each thread prints its id, whether it is open or resolved, and its anchor (path:start-end, with (outdated) when the lines have changed since), then each comment's author, time, an (edited) mark when it was edited, and its body. -o json prints the service's answer.",
				"Listing is not a pure read: every comment it shows is marked read for you, at the revision it shows. An edit makes the comment unread again.",
				"Without --repository, --request is needed; with --repository and no --request it takes the repository's one open request.",
				"The threads live on qits-release (https://release.qits.<QITS_DOMAIN>/release/api).",
			},
			Examples: []string{
				"qits release-request --project qits comments --request qits-ci-service-rr-12",
				"qits release-request --project qits --repository qits-ci-service comments --include-read",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example a request it does not know, HTTP 404, or no --request when the repository has more than one open request, HTTP 409), or cannot be reached.",
				"Used wrongly (for example neither --repository nor --request), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				requestOrOpen,
				{Key: "include-read", Options: []string{"--include-read"}, Type: "boolean",
					Description: "List every thread with every comment, read or not. Default: only the threads with comments you have not read, and only those comments."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   comments,
	},
	{
		Command: index.Command{
			Command: "release-request comments create",
			Summary: "Start a review thread on a release request, or reply to one with --thread.",
			Notes: []string{
				"Reads the payload, a JSON object such as {\"body\":\"...\"}, on stdin and sends it to POST /release/api/repositories/{repoId}/release-requests/{requestId}/threads (a new thread) or to .../threads/{threadId}/comments (a reply). The body is Markdown, and an @name in it tells that principal. You are its author.",
				"--anchor ties a new thread to lines of a file in the request's change; it adds {\"anchor\":{\"path\",\"lineStart\",\"lineEnd\"}} to the payload. Without it the thread is on the request as a whole.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/release/q/openapi) with the required fields named, and exits with 0.",
				"The last one prints the schema: nothing is sent.",
				"--anchor is path:line or path:start:end, lines counted from 1; it only starts a thread, so it cannot go with --thread.",
				"-o json prints the service's answer; the table names the thread and the comment.",
			},
			Examples: []string{
				"echo '{\"body\":\"Why is the timeout 30s here?\"}' | qits release-request --project qits comments create --request qits-ci-service-rr-12 --anchor src/main/App.java:40:44",
				"echo '{\"body\":\"Fixed in the next push.\"}' | qits release-request --project qits comments create --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001",
				"qits release-request comments create </dev/null",
			},
			ExitCodes: []string{
				"The thread is started or the reply filed, or nothing was put in and the schema is printed.",
				"The platform refused (for example your roles, HTTP 403, a request or thread it does not know, HTTP 404, or a payload it does not take, HTTP 400), cannot be reached, or its OpenAPI document does not describe the payload.",
				"Used wrongly (for example a payload that is not a JSON object, --anchor with --thread, or an anchor that is not path:start[:end]), not signed in, or the session ended.",
			},
			Stdin:    "body",
			BodyType: "application/json",
			Args: []index.Arg{
				{Key: "thread", Options: []string{"--thread"}, Type: "string", Label: "thread", Filled: true,
					Description: "Reply to this thread (its id) instead of starting a new one."},
				{Key: "anchor", Options: []string{"--anchor"}, Type: "string", Label: "path:start[:end]",
					Description: "Anchor the new thread to these lines of a file: path:line or path:start:end. Only without --thread. Default: the request as a whole."},
				requestOrOpen,
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: commentsCreate,
	},
	{
		Command: index.Command{
			Command: "release-request step",
			Summary: "Show one release step with every field: its place in the queue and what it waits for, its state, how many tests it ran, exit code and failure, its request, repository, worktree, job and commit, the target and memory, its times and how long it usually takes.",
			Notes: []string{
				"`tests` is how many tests the step ran: `1812 / ~4019, 2 failed` while it runs, where ~4019 is a guess from an earlier run, and `4021 tests, 2 failed` once it ended. The service counts them from the log about every 10 seconds, and names the first 20 that failed. --follow prints each new count between the log lines. The line is missing when nothing was counted.",
				"A FAILED step also shows the last lines of its log, enough to see why. --logs prints the whole log instead. --follow prints the log as it is written, until the step ends; a step that waits is followed from its start. Terminal control characters are taken out of every line.",
				"While the step runs, its log comes from its container, page after page. Once the container is gone, the log kept when the step ended is read instead: every step that ended, cancelled ones too, keeps its whole log up to 8 MiB; past that its head, its error lines and its end, a line marking each cut. A step from before qits-4008 keeps only the end of a failed one. --follow prints the kept log once the container is gone, under a line that says so, from after the lines it already printed where it can tell.",
				"The exit code says whether the read worked, not whether the step passed. Read its state.",
				"-o json prints the service's answer; with --logs it adds `log`: the whole text and where it came from (LEASE or STORED).",
				"--follow runs until the step ends or you stop it (Ctrl-C), and the MCP service refuses it: a tool call cannot stream. Use --logs there.",
				"When the platform does not answer --follow, or answers HTTP 5xx, it asks again every 2 seconds, for up to 5 minutes, and then goes on where the log stopped: no line is lost or printed twice. A note on stderr says when that begins, and one when it is over. After 5 minutes without a full answer it gives up. Any other refusal ends it at once.",
			},
			Examples: []string{
				"qits release-request --project qits step 104",
				"qits release-request --project qits step 104 --logs",
				"qits release-request --project qits step 104 --follow",
				"qits release-request --project qits step 104 -o json | jq -r .step.state",
			},
			ExitCodes: []string{
				"Done, whatever the step's state. With --follow: the step ended, or the command was stopped.",
				"The platform refused (for example no such step in the project, HTTP 404), or cannot be reached. With --follow: also when it asked again for 5 minutes in vain.",
				"Used wrongly (for example a step id that is no number, or --follow with -o json), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "step-id", Position: 1, Type: "string", Label: "step id", Required: true, Completes: "release-request steps",
					Description: "The step: its id, as `steps` shows it."},
				{Key: "logs", Options: []string{"--logs"}, Type: "boolean",
					Description: "Also print the step's whole log."},
				{Key: "follow", Options: []string{"--follow"}, Type: "boolean",
					Description: "Print the step's log as it is written, until the step ends. Not with -o json."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   step,
	},
	{
		Command: index.Command{
			Command: "release-request report",
			Summary: "Show a release request's test report: its numbers, the change against the newest released version, and the tests that failed. --test prints one test whole, with its message, stack trace and output; --coverage the changed lines no test ran; --contracts the contracts the request changes.",
			Notes: []string{
				"The report is the newest one a build of the request stored. OUTDATED says that it was made from another commit than the request's current one.",
				"Failed tests are those that failed or ended with an error, each with the first line of its message. --tests lists every test, the failed ones first.",
				"--test takes a position, as the lists show it, or a text: the exact name of one test, else a part of the suite or name of one, in any case. When several tests fit, it lists them with their positions and exits with 1. A newer report counts its tests anew.",
				"When the build failed though no test did, the report says so, with the step that failed and how to read its log.",
				"The report ends with a line on the changed lines and one on the contracts. A line that cannot be read within 5 seconds is missing, and stderr says why. --coverage and --contracts wait for the whole answer; the service may take 10 seconds.",
				"--coverage names each file with the lines the request changed and no test ran, against the last release. Only files the build measured count. Generated files stand apart. The line numbers are those of the report's commit. \"At least\" says that some files could not be compared; they are named with the reason.",
				"--contracts compares the pacts the repository commits (pacts/*.json) and the provider states of its golden masters with the last release: what is removed, changed and new, by name. It needs no build.",
				"Terminal control characters are taken out of every line.",
				"The tests of an ended request are pruned after a while; the numbers stay.",
				"-o json prints the service's answer: the numbers, with --tests the list, with --test the one test, with --coverage or --contracts that read. For the failed tests as JSON: --status failed -o json.",
				"Without --repository, --request is needed; with --repository and no --request it takes the repository's one open request.",
			},
			Examples: []string{
				"qits release-request --project qits report --request qits-ci-service-rr-12",
				"qits release-request --project qits --repository qits-ci-service report",
				"qits release-request --project qits report --request qits-ci-service-rr-12 --test 3",
				"qits release-request --project qits report --request qits-ci-service-rr-12 --test TestTick",
				"qits release-request --project qits report --request qits-ci-service-rr-12 --coverage",
				"qits release-request --project qits report --request qits-ci-service-rr-12 --contracts",
				"qits release-request --project qits report --request qits-ci-service-rr-12 --tests --status skipped",
				"qits release-request --project qits report --request qits-ci-service-rr-12 --text clock -o json",
			},
			ExitCodes: []string{
				"Done, whether tests failed or not, and also when the request has no report or its tests were pruned.",
				"--test found no test or several, the platform refused (for example a request it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example neither --repository nor --request, or --test with --tests, or --coverage with --contracts), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				requestOrOpen,
				{Key: "test", Options: []string{"--test"}, Type: "string", Label: "position or text", Filled: true,
					Description: "Print this one test whole: its position, its name, or a part of its suite or name."},
				{Key: "tests", Options: []string{"--tests"}, Type: "boolean",
					Description: "List every test in place of the report."},
				{Key: "status", Options: []string{"--status"}, Type: "string", Enum: []any{"failed", "skipped", "passed"},
					Description: "List only the tests that failed (or ended with an error), were skipped or passed. It works without --tests."},
				{Key: "text", Options: []string{"--text"}, Type: "string", Label: "text",
					Description: "List only the tests with this text in their suite or name, in any case. It works without --tests."},
				{Key: "coverage", Options: []string{"--coverage"}, Type: "boolean",
					Description: "Print the changed lines no test ran in place of the report."},
				{Key: "contracts", Options: []string{"--contracts"}, Type: "boolean",
					Description: "Print the pacts and provider states the request changes in place of the report."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   report,
	},
	{
		Command: index.Command{
			Command: "signing-keys export",
			Summary: "Write the Android signing key to <dir>: qits-android-signing.p12 (a PKCS#12 keystore, alias qits-release) and qits-android-signing.password. Both are created readable by you alone (mode 0600), and an existing file is never overwritten.",
			Notes: []string{
				"The key is handed only to a person with qits:admin or an admin agent (qits:admin-agent) who names its fingerprint: type it back when asked, or pass it with --confirm. Every export is recorded with the name of who made it. The delivery desk and ordinary agents are refused.",
				"--out is created when it is missing.",
				"The paths written are printed.",
			},
			Examples: []string{
				"qits signing-keys export --out ~/keys",
				"qits signing-keys export --out ~/keys --confirm 17:AF:43:...",
			},
			ExitCodes: []string{
				"Both files were written.",
				"No key is stored, the fingerprint did not match, a file exists already, the platform refused or --out could not be written.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			NoOutput: true,
			Args: []index.Arg{
				{Key: "out", Options: []string{"--out"}, Type: "string", Label: "dir", Required: true, Path: true,
					Description: "Where the two files are written, created when missing."},
				{Key: "confirm", Options: []string{"--confirm"}, Type: "string", Label: "sha256",
					Description: "The stored key's fingerprint, as `qits signing-keys show` prints it. Without it you are asked to type it."},
			},
		},
		NoMCP:   "it writes secrets to files of the caller's machine",
		Behaves: handwritten.Local,
		Run:     export,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"signing-keys": {
		Summary: "The platform's Android signing key. show names the stored key by its fingerprint, generate makes it once, export writes it to a local directory. The key is never replaced.",
	},
}
