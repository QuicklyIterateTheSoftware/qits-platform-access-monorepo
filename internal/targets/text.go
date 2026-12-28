package targets

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var createText = index.Command{
	Command: "targets create",
	Summary: "Declare a target and print the line that installs its runner, with a one-time registration token in it.",
	Notes: []string{
		"THE INSTALL LINE IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. Run it on the target's own machine. It is good for 24 hours; after that, or when it is lost, `qits targets rotate-token` makes a new one.",
		"The line loads its script from qits-system, so the machine has to reach the private network first. One outside needs both: it joins as a node (`qits nodes invite --node <name> --outside`), and its use of the shared network is on (`qits nodes shares use`).",
		"A reservation left out is not sent. HTTP 400: --slots is below the reservations' sum, or outside 0..1024. HTTP 409 TARGET_NAME_TAKEN: the name is in use. HTTP 503: commissioning is off, or the runner plane is not configured or pins no runner version.",
	},
	Examples: []string{
		"qits targets create --name buildbox",
		"qits targets create --name buildbox --description 'The build machine under the desk' --reserved-workspace 2 --reserved-desk 1",
	},
	Method: "POST", Path: "/system/api/targets",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "name", In: "body", Name: "name", Options: []string{"--name"}, Type: "string", Required: true, Description: "The new target's name, a DNS label: a lower-case letter, then lower-case letters, digits and hyphens, at most 63 in all and no hyphen at the end."},
		{Key: "description", In: "body", Name: "description", Options: []string{"--description"}, Type: "string", Label: "text", Raw: true, Description: "Free text."},
		{Key: "reserved-workspace", In: "body", Name: "reservations.workspace", Options: []string{"--reserved-workspace"}, Type: "integer", Description: "Slots reserved for workspaces."},
		{Key: "reserved-desk", In: "body", Name: "reservations.desk", Options: []string{"--reserved-desk"}, Type: "integer", Description: "Slots reserved for the desk."},
		{Key: "slots", In: "body", Name: "slots", Options: []string{"--slots"}, Type: "integer", Description: "The slots the install line has the runner report (QITS_SYSTEM_RUNNER_SLOTS); default: the reported total, or the reservations' sum. It only seeds that report: the target's slots total follows its memory and the operator's setting (`qits targets update --slots`), and the report counts only while neither is known."},
	},
}

var rotateTokenText = index.Command{
	Command: "targets rotate-token",
	Summary: "Mint a new registration token and print the line that installs its runner with it. On a target whose runner has not registered yet, this is the first token's replacement; on a REGISTERED target, running the new line reinstalls its runner under the same target (its id is kept) and the old runner's client is decommissioned once the new one registers.",
	Notes: []string{
		"THE INSTALL LINE IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. Run it on the target's own machine. It is good for 24 hours; after that, or when it is lost, run this again.",
		"The line loads its script from qits-system, so the machine has to reach the private network first. One outside needs both: it joins as a node (`qits nodes invite --node <name> --outside`), and its use of the shared network is on (`qits nodes shares use`).",
		"With no --slots, the request carries no body and the service picks max(reported total, the reservations' sum). HTTP 400: --slots is below the reservations' sum, or outside 0..1024. HTTP 503: commissioning is off, or the runner plane is not configured or pins no runner version.",
	},
	Examples: []string{
		"qits targets rotate-token --target buildbox",
		"qits targets rotate-token --target buildbox -o json",
		"qits targets rotate-token --target buildbox --slots 8",
	},
	Method: "POST", Path: "/system/api/targets/{id}/registration-token",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "slots", In: "body", Name: "slots", Options: []string{"--slots"}, Type: "integer", Description: "The slots the new install line has the runner report (QITS_SYSTEM_RUNNER_SLOTS); default: the reported total, or the reservations' sum. It only seeds that report: the target's slots total follows its memory and the operator's setting (`qits targets update --slots`), and the report counts only while neither is known."},
	},
}

var signInText = index.Command{
	Command: "targets sign-in",
	Summary: "Sign a target's credential volume in for a harness: starts a sign-in on the target (or resumes one with --sign-in), prints its URL and code as the runner reports them, pastes a claude or agy code typed on stdin back to it, and waits for the harness to report signed in.",
	Notes: []string{
		"It takes qits:admin, qits:admin-agent or qits:desk-admin.",
		"Already PRESENT: prints that and exits at once, nothing is started. --renew and --sign-in are the exceptions.",
		"--renew signs in again although the target reads PRESENT, to renew a login before it expires. It needs --target, and goes without --sign-in. The claude login is shared, so one sign-in renews it for every target. A target whose runner is too old to renew is refused with HTTP 409.",
		"Without --target it starts nothing: it reads GET /system/api/targets and lists each target whose login for --harness is not PRESENT, with its login state and slots, and under each the command that signs it in. With every target signed in it says so. That read is open to any credential, qits:agent included.",
		"A claude or agy sign-in pauses at AWAITING_CODE and asks for the code on stdin. With none given (stdin closed or empty), it prints the command that resumes the same sign-in with --sign-in and --code, and exits 1: the sign-in itself keeps running on the target until it expires.",
		"--sign-in resumes a sign-in already running, whose URL or code this command already showed, also while the target reads PRESENT; a renewal is resumed with it too, without --renew. A sign-in that has ended takes no code: its end is the answer. --code needs --sign-in and is a usage error alone.",
		"FAILED, EXPIRED or CANCELLED fails naming the state and its detail. --timeout reached deletes the sign-in (best effort) and fails naming the last state.",
		"While it waits, a read that is not answered, is cut short or gets HTTP 5xx does not end it: it asks again until --timeout, with one note on stderr when that begins and one when it is answered again. The first reads, every other error and whatever starts the sign-in or posts the code fail at once.",
		"A restart of qits-system loses a running sign-in: the command then fails with HTTP 404 and says so. `qits targets login-check` shows whether the login is there; a new sign-in may be refused until the runner has ended the old one, at most 10 minutes after its start.",
		"Without --target, the list is the answer: it exits 0 whether or not a target needs a sign-in. --sign-in, --code and --renew need --target.",
		"--output has no effect here: this command prints notices, never the service's answer.",
	},
	Examples: []string{
		"qits targets sign-in",
		"qits targets sign-in --harness kimi",
		"qits targets sign-in --harness agy",
		"qits targets sign-in --target localhost",
		"qits targets sign-in --target localhost --harness kimi --timeout 2h",
		"qits targets sign-in --target localhost --sign-in <id> --code 123456",
		"qits targets sign-in --target ws-proof --renew",
	},
	ExitCodes: []string{
		"The harness reports PRESENT (already, or once the sign-in or the renewal succeeds); or, without --target, the targets that need a sign-in were listed (or none does).",
		"The platform refused, it could not be reached at the start or until --timeout, the sign-in failed, expired, was cancelled or was lost in a restart of qits-system, no code was given at AWAITING_CODE or it may not have arrived (the message names the command that resumes), or --timeout passed (the message names the last state).",
		"Used wrongly, not signed in, or the session ended (run `qits login`).",
	},
	Args: []index.Arg{
		{Key: "target", Name: "target", Options: []string{"--target"}, Type: "string", Label: "name|id", Completes: "targets list", Description: "The target's name or id. Left out: list the targets that need a sign-in, and start nothing."},
		{Key: "harness", Name: "harness", Options: []string{"--harness"}, Type: "string", Label: "claude|kimi|agy", Default: "claude", Offers: []string{"claude", "kimi", "agy"}, Description: "The harness to sign in, or to list the targets for."},
		{Key: "timeout", Name: "timeout", Options: []string{"--timeout"}, Type: "string", Label: "duration", Default: "10m", Description: "How long to wait: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H)."},
		{Key: "renew", Name: "renew", Options: []string{"--renew"}, Type: "boolean", Description: "Sign in again although the target is signed in, to renew the login before it expires."},
		{Key: "sign-in", Name: "sign-in", Options: []string{"--sign-in"}, Type: "string", Label: "id", Description: "Resume this sign-in instead of starting a new one."},
		{Key: "code", Name: "code", Options: []string{"--code"}, Type: "string", Description: "The code the browser showed, posted to --sign-in instead of reading one from stdin."},
	},
}

var loginCheckText = index.Command{
	Command: "targets login-check",
	Summary: "Check the logins of the targets now: each target's runner reads its claude, kimi and agy login again. Without --target it asks every target that is connected and can run a workspace or a desk. It waits for the new results and prints one line per target.",
	Notes: []string{
		"RESULT says what came of it. CHECKED: the target reported a new login state. NO ANSWER: none came within --timeout, or the runner could not read the login; the other targets are printed all the same. SKIPPED: the target was not asked, and DETAIL says why: disconnected, not registered, or release-only.",
		"Release-only: a target without a slot for a workspace or a desk needs no login. With --target it is checked too.",
		"For each login that is ABSENT the command that signs it in stands below the table.",
		"With --target, a disconnected target is refused: HTTP 409 TARGET_UNAVAILABLE.",
		"While it waits, a read that is not answered, is cut short or gets HTTP 5xx does not end it: it asks again until --timeout, with one note on stderr when that begins and one when it is answered again. If that lasts until --timeout, it prints what it knows, and the targets it still waited for have the result NO ANSWER. The first read and every other error fail at once.",
		"-o json is a list in both forms, one object per target: id, name, result (CHECKED, NO_ANSWER or SKIPPED), detail, and login as in `qits targets list`, which is null unless the result is CHECKED.",
	},
	Examples: []string{
		"qits targets login-check",
		"qits targets login-check --target localhost",
		"qits targets login-check --timeout 3m -o json",
	},
	ExitCodes: []string{
		"Every target that was asked reported a new login state, also when a login is ABSENT; or there was none to ask.",
		"The platform refused or could not be reached at the start, or a target that was asked has the result NO ANSWER, also because the platform could not be reached until --timeout.",
		"Used wrongly, not signed in, or the session ended (run `qits login`).",
	},
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "target", Name: "target", Options: []string{"--target"}, Type: "string", Label: "name|id", Completes: "targets list", Description: "The target's name or id. Left out: every target that is connected and can run a workspace or a desk."},
		{Key: "timeout", Name: "timeout", Options: []string{"--timeout"}, Type: "string", Label: "duration", Default: "1m", Description: "How long to wait for the results: 90s, 3m or ISO-8601 (PT2M)."},
	},
}

var dockerLogsText = index.Command{
	Command: "targets docker logs",
	Summary: "A container's log: either --target and its name, or --lease and the lease ends up on its own container.",
	Notes: []string{
		"It takes qits:admin, qits:admin-agent or qits:desk-admin. Every call is audited, refusals and timeouts included; `qits targets docker audit` reads the rows back. A value whose key looks like a secret is ***. The runner only touches its own target's containers and volumes.",
		"--tail defaults to 200 and is capped at 5000 by the service; the output is capped at 1 MiB, and a notice on stderr says so when the service cut it.",
		"--lease reads the lease's own container, resolved by its target and the qits.system.runner.lease label; HTTP 404: no such lease, it is on no target, or its container is gone. HTTP 409 TARGET_UNAVAILABLE: its target is not connected.",
		"-o json has no effect here: the log is always printed as text.",
	},
	Examples: []string{
		"qits targets docker logs --target localhost qits-system-runner-work-ws-1-a1b2c3d4",
		"qits targets docker logs --target localhost qits-system-runner-work-ws-1-a1b2c3d4 --tail 50",
		"qits targets docker logs --lease 3f2a9c1e-0000-4000-8000-000000000001",
	},
	Args: []index.Arg{
		{Key: "name", Name: "name", Position: 1, Type: "string", Completes: "targets docker ps", Description: "The container's name; required with --target, and not given with --lease."},
		{Key: "target", Name: "target", Options: []string{"--target"}, Type: "string", Label: "name|id", Completes: "targets list", Description: "The target's name or id; needs the container's name too."},
		{Key: "lease", Name: "lease", Options: []string{"--lease"}, Type: "string", Label: "id", Completes: "targets leases", Description: "A lease's id: reads its own container's log, on its target."},
		{Key: "tail", Name: "tail", Options: []string{"--tail"}, Type: "integer", Description: "The newest lines to read."},
		{Key: "since", Name: "since", Options: []string{"--since"}, Type: "string", Label: "s", Description: "Only lines at or after this time."},
	},
}

var dockerExecText = index.Command{
	Command: "targets docker exec",
	Summary: "docker exec in one of the runner's containers: no TTY, no stdin.",
	Notes: []string{
		"Every call is audited, refusals and timeouts included; `qits targets docker audit` reads the rows back. A value whose key looks like a secret is ***. The runner only touches its own target's containers and volumes.",
		"--timeout defaults to 30 and is capped at 120 by the service; stdout and stderr are capped at 1 MiB each, each with its own truncation notice on stderr.",
		"This command ends with the exit code of the command in the container, when that is 0 to 125. A higher one is a shell's own: then it ends with 0, and -o json shows the code.",
		"HTTP 403 DOCKER_REFUSED: the runner's own process container.",
	},
	Examples: []string{
		"qits targets docker exec --target localhost qits-system-runner-work-ws-1-a1b2c3d4 -- ls -la",
		"qits targets docker exec --target localhost qits-system-runner-work-ws-1-a1b2c3d4 --timeout 60 -- cat /etc/hostname",
	},
	ExitCodes: []string{
		"The command ran and ended with 0, or with a code above 125.",
		"The platform refused (the message names the status), or cannot be reached; or the command ended with 1.",
		"Used wrongly, not signed in, or the session ended (run `qits login`); or the command ended with 2.",
	},
	Method: "POST", Path: "/system/api/targets/{id}/docker/containers/{name}/exec",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "name", In: "path", Name: "name", Position: 1, Type: "string", Required: true, Completes: "targets docker ps", Description: "The container's name."},
		{Key: "argv", In: "body", Name: "argv", Position: 2, Type: "array", Items: "string", Raw: true, Description: "The command and its arguments, after --; no shell is put in front."},
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "timeout", In: "body", Name: "timeoutSeconds", Options: []string{"--timeout"}, Type: "integer", Label: "seconds", Description: "How long it may run; default 30, at most 120."},
	},
}

var dockerVolumesText = index.Command{
	Command: "targets docker volumes",
	Summary: "The target runner's own volumes (docker volume ls): those carrying its owner label, and those a container it owns mounts.",
	Notes: []string{
		"Every call is audited, refusals and timeouts included; `qits targets docker audit` reads the rows back. A value whose key looks like a secret is ***. The runner only touches its own target's containers and volumes.",
		"OWNED BY says why the runner counts a volume as its own: label (it carries the runner's owner label) or mirror (the target's node mirror holds it). A dash: the service did not say.",
		"--size adds a SIZE column from docker system df -v, in docker's decimal units (1.5GB). A dash: docker did not measure that volume, or did not list it. Measuring walks every volume, so it can take a while: the service waits up to 135 s for the runner, and this command up to 150 s.",
		"When the sizes cannot be read (HTTP 403, 502 DOCKER_FAILED, 504 because the runner did not answer in time, or no answer within 150 s), the listing is printed without them and one line on stderr says why. -o json with --size adds sizeBytes and links to each row.",
	},
	Examples: []string{
		"qits targets docker volumes --target localhost",
		"qits targets docker volumes --target localhost --size",
	},
	Method: "GET", Path: "/system/api/targets/{id}/docker/volumes",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "size", Name: "size", Options: []string{"--size"}, Type: "boolean", Description: "Also read each volume's size (docker system df -v), which can take up to 150 s."},
	},
}

// Groups describe the words above the commands.
