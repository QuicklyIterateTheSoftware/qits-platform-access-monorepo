package targets

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var createText = index.Command{
	Command: "targets create",
	Summary: "Declare a target and print the line that installs its runner, with a one-time registration token in it.",
	Notes: []string{
		"THE INSTALL LINE IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. Run it on the target's own machine. Lost, `qits targets rotate-token` makes a new one.",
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
		"THE INSTALL LINE IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. Run it on the target's own machine.",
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

var updateText = index.Command{
	Command: "targets update",
	Summary: "Change a target's name, description, slot reservations, slot maximums, node memory reserve, slots setting, node mirror, release memory or host cleanup. Only what is given is sent and changes.",
	Notes: []string{
		"A reservation is a floor, not a limit: a type may use more while shared slots are free. A maximum is the limit: a type never runs more leases than that there. The slots setting is your ceiling on the target's slots total: the total is the smaller of it and what the target's memory holds.",
		"--release-memory is the memory, in MB, the target offers to release work; the memory of every other lease there is that much smaller.",
		"`none` clears a maximum or the slots setting, puts the node memory reserve back on the global one, and stops offering release memory.",
		"The node mirror only serves reads: publishing goes straight to qits-artifacts, and a built image straight to the registry.",
		"--name renames the target. Its id stays, and with it its runner, leases, sign-ins and settings, and nothing on its machine changes. The old name is unknown from then on: a script that uses it fails. HTTP 400: the name is malformed or reserved. HTTP 409 TARGET_NAME_TAKEN: another target has it.",
		"A blank --description clears it. HTTP 409 RESERVATIONS_EXCEED_TOTAL: their sum is above the target's slots total as the update leaves it. HTTP 409 MAXIMUM_BELOW_RESERVATION: a maximum would be below that type's reservation. HTTP 400 SLOTS_EXCEED_MEMORY: the target's reported memory can never hold the maximum or the reservations; the message names the limit. HTTP 400 on --node-memory-reserve: the service could not read the size. HTTP 400 RELEASE_MEMORY_EXCEEDS_MEMORY: the release memory is above the target's memory less its node memory reserve; the message names the most it can offer.",
		"--release-memory none sends an explicit null; 0 is sent as 0. The service reads both as \"offers none\".",
		"`qits targets show` prints the slots total with where it comes from; `qits targets recalculate` works it out again at once.",
		"Turning --git-mirror on commissions the mirror's client at qits-idp first: HTTP 502 IDP_REFUSED when qits-idp refuses it, HTTP 503 COMMISSIONING_OFF when this service commissions nothing. Turning it off gives the client back.",
		"Turning --artifacts-mirror off keeps what it has already cached: `qits targets reset-mirror --mirror artifacts` deletes it.",
		"Turning --image-mirror off keeps what it has already cached: `qits targets reset-mirror --mirror images` deletes it.",
	},
	Examples: []string{
		"qits targets update --target localhost --reserved-workspace 2 --reserved-desk 1",
		"qits targets update --target localhost --description 'The build machine under the desk'",
		"qits targets update --target localhost --name build-box",
		"qits targets update --target ws-proof --max-workspace 2",
		"qits targets update --target localhost --node-memory-reserve 10g",
		"qits targets update --target localhost --slots 4",
		"qits targets update --target localhost --slots none",
		"qits targets update --target localhost --git-mirror on",
		"qits targets update --target localhost --artifacts-mirror on",
		"qits targets update --target localhost --image-mirror on",
		"qits targets update --target localhost --host-cleanup NODE",
		"qits targets update --target localhost --release-memory 8000",
		"qits targets update --target localhost --release-memory none",
	},
	Method: "PATCH", Path: "/system/api/targets/{id}",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "name", In: "body", Name: "name", Options: []string{"--name"}, Type: "string", Description: "The target's new name, a DNS label: a lower-case letter, then lower-case letters, digits and hyphens, at most 63 in all and no hyphen at the end. Left out, it is unchanged."},
		{Key: "reserved-workspace", In: "body", Name: "reservations.workspace", Options: []string{"--reserved-workspace"}, Type: "integer", Description: "Slots reserved for workspaces."},
		{Key: "reserved-desk", In: "body", Name: "reservations.desk", Options: []string{"--reserved-desk"}, Type: "integer", Description: "Slots reserved for the desk."},
		{Key: "max-workspace", In: "body", Name: "maximums.workspace", Options: []string{"--max-workspace"}, Type: "string", Label: "n|none", Description: "Maximum slots this target ever runs for workspace leases; `none` clears it, leaving no ceiling."},
		{Key: "max-desk", In: "body", Name: "maximums.desk", Options: []string{"--max-desk"}, Type: "string", Label: "n|none", Description: "Maximum slots this target ever runs for desk leases; `none` clears it, leaving no ceiling."},
		{Key: "node-memory-reserve", In: "body", Name: "nodeMemoryReserve", Options: []string{"--node-memory-reserve"}, Type: "string", Label: "size|none", Description: "Memory the placement holds back on this target for the node's own processes, instead of the global reserve (2g): for a node that also runs the platform's own services, such as the platform host. A docker size (10g, 512m; b, k, m or g, binary multiples) or a number of bytes; `none` puts it back on the global reserve."},
		{Key: "slots", In: "body", Name: "slots", Options: []string{"--slots"}, Type: "string", Label: "n|none", Description: "The operator's ceiling on this target's slots total, 0..1024: the total is the smaller of it and what the target's memory holds. `none` clears it, so the memory's figure (or, with no memory reported, the runner's own) is the total again."},
		{Key: "git-mirror", In: "body", Name: "gitMirror", Options: []string{"--git-mirror"}, Type: "string", Label: "on|off", Offers: []string{"on", "off"}, Description: "Whether this target keeps a node mirror: a read-only git mirror its runner runs beside the leases. `on` commissions the mirror's client at qits-idp; `off` gives it back. Left out, it is unchanged."},
		{Key: "artifacts-mirror", In: "body", Name: "artifactsMirror", Options: []string{"--artifacts-mirror"}, Type: "string", Label: "on|off", Offers: []string{"on", "off"}, Description: "Whether the node mirror also caches maven and npm reads for builds, workspaces and CI steps on that node. `off` keeps what is cached already. Left out, it is unchanged."},
		{Key: "image-mirror", In: "body", Name: "imageMirror", Options: []string{"--image-mirror"}, Type: "string", Label: "on|off", Offers: []string{"on", "off"}, Description: "Whether the node mirror also caches image reads for builds on that node. `off` keeps what is cached already. Left out, it is unchanged."},
		{Key: "host-cleanup", In: "body", Name: "hostCleanup", Options: []string{"--host-cleanup"}, Type: "string", Label: "OWN|NODE", Offers: []string{"OWN", "NODE"}, Description: "What this target's runner may clean on its node: OWN, the default, only dangling images and build cache; NODE also unused, unpinned tagged images and anonymous unused volumes, for a node the platform has to itself. Left out, it is unchanged."},
		{Key: "release-memory", In: "body", Name: "releaseMemory", Options: []string{"--release-memory"}, Type: "string", Label: "MB|none", Description: "The memory this target offers to release work, in MB: 8000 is about 8 GB. At most the target's memory less its node memory reserve. `none` or 0 offers none. Left out, it is unchanged."},
		{Key: "description", In: "body", Name: "description", Options: []string{"--description"}, Type: "string", Label: "text", Raw: true, Description: "Free text."},
	},
}

var signInText = index.Command{
	Command: "targets sign-in",
	Summary: "Sign a target's credential volume in for a harness: starts a sign-in on the target (or resumes one with --sign-in), prints its URL and code as the runner reports them, pastes a claude code typed on stdin back to it, and waits for the harness to report signed in.",
	Notes: []string{
		"It takes qits:admin, qits:admin-agent or qits:desk-admin.",
		"Already PRESENT: prints that and exits at once, nothing is started. --renew and --sign-in are the exceptions.",
		"--renew signs in again although the target reads PRESENT, to renew a login before it expires. It needs --target, and goes without --sign-in. The claude login is shared, so one sign-in renews it for every target. A target whose runner is too old to renew is refused with HTTP 409.",
		"Without --target it starts nothing: it reads GET /system/api/targets and lists each target whose login for --harness is not PRESENT, with its login state and slots, and under each the command that signs it in. With every target signed in it says so. That read is open to any credential, qits:agent included.",
		"A claude sign-in pauses at AWAITING_CODE and asks for the code on stdin. With none given (stdin closed or empty), it prints the command that resumes the same sign-in with --sign-in and --code, and exits 1: the sign-in itself keeps running on the target until it expires.",
		"--sign-in resumes a sign-in already running, whose URL or code this command already showed, also while the target reads PRESENT; a renewal is resumed with it too, without --renew. A sign-in that has ended takes no code: its end is the answer. --code needs --sign-in and is a usage error alone.",
		"FAILED, EXPIRED or CANCELLED fails naming the state and its detail. --timeout reached deletes the sign-in (best effort) and fails naming the last state.",
		"Without --target, the list is the answer: it exits 0 whether or not a target needs a sign-in. --sign-in, --code and --renew need --target.",
		"--output has no effect here: this command prints notices, never the service's answer.",
	},
	Examples: []string{
		"qits targets sign-in",
		"qits targets sign-in --harness kimi",
		"qits targets sign-in --target localhost",
		"qits targets sign-in --target localhost --harness kimi --timeout 2h",
		"qits targets sign-in --target localhost --sign-in <id> --code 123456",
		"qits targets sign-in --target ws-proof --renew",
	},
	ExitCodes: []string{
		"The harness reports PRESENT (already, or once the sign-in or the renewal succeeds); or, without --target, the targets that need a sign-in were listed (or none does).",
		"The platform refused or cannot be reached, the sign-in failed, expired or was cancelled, no code was given at AWAITING_CODE, or --timeout passed (the message names the last state, or the command that resumes).",
		"Used wrongly, not signed in, or the session ended (run `qits login`).",
	},
	Args: []index.Arg{
		{Key: "target", Name: "target", Options: []string{"--target"}, Type: "string", Label: "name|id", Completes: "targets list", Description: "The target's name or id. Left out: list the targets that need a sign-in, and start nothing."},
		{Key: "harness", Name: "harness", Options: []string{"--harness"}, Type: "string", Label: "claude|kimi", Default: "claude", Offers: []string{"claude", "kimi"}, Description: "The harness to sign in, or to list the targets for."},
		{Key: "timeout", Name: "timeout", Options: []string{"--timeout"}, Type: "string", Label: "duration", Default: "10m", Description: "How long to wait: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H)."},
		{Key: "renew", Name: "renew", Options: []string{"--renew"}, Type: "boolean", Description: "Sign in again although the target is signed in, to renew the login before it expires."},
		{Key: "sign-in", Name: "sign-in", Options: []string{"--sign-in"}, Type: "string", Label: "id", Description: "Resume this sign-in instead of starting a new one."},
		{Key: "code", Name: "code", Options: []string{"--code"}, Type: "string", Description: "The code the browser showed, posted to --sign-in instead of reading one from stdin."},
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
