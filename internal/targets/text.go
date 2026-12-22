package targets

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var listText = index.Command{
	Command: "targets list",
	Summary: "Every target, by name: connected (yes, no, or upgrading: its runner takes no new leases, finishes its running ones, then restarts at the new version), version, slots, login and quarantine. Slots show workspace and desk as used over reserved (with a maximum where set), then all used over the target's slot total. A reservation is a floor, not a limit: a type may use more while shared slots are free. A maximum is a limit: a type never runs more leases than its maximum.",
	Notes: []string{
		"HOST CLEANUP is the scope its runner may clean its node within, OWN or NODE (`qits targets docker gc`).",
		"MAINTENANCE says what holds a target in maintenance now and until when (until ended: until `qits targets maintenance end`), with its reason; else when its next window starts (from: its ad hoc window, next: its soonest schedule); else -.",
		"Release memory is the memory a target offers to release work, in MB: what its release leases take over what it offers (4000/8000 MB), or - when it offers none. When a target offers some, the list also says how many release leases wait for it, if any.",
	},
	Examples: []string{
		"qits targets list",
		"qits targets list -o json",
	},
	Method: "GET", Path: "/system/api/targets",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin", "qits:system"},
}

var showText = index.Command{
	Command: "targets show",
	Summary: "One target in full: its slots, reservations and maximums, its slots total with where it comes from (the operator's setting, what its memory holds, or what its runner reported) and all three figures, its login state for claude and kimi, its login command for each (the docker run that signs its credential volume in), its quarantine, its newest connection (or, while its runner upgrades, from which version to which and since when), its node and kernel OOM kill counters with its last reported memory limit, the memory it holds back for the node's own processes, its release memory (offered, leased and free MB) and the release leases that wait for it, and whether it keeps a git mirror, an artifacts mirror and an image mirror, its host cleanup scope, and its maintenance: whether a window holds it now and until when, its ad hoc window, and its recurring schedules with when each next starts.",
	Notes: []string{
		"loginCommand and kimiLoginCommand are null until a login state has arrived on the target's current connection: `qits targets sign-in` names that.",
		"A queued release lease waits for release memory on any target, not on one: the release queue is the same on every target.",
	},
	Examples: []string{
		"qits targets show --target localhost",
		"qits targets show --target localhost -o json",
	},
	Method: "GET", Path: "/system/api/targets/{id}",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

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
		{Key: "name", In: "body", Name: "name", Options: []string{"--name"}, Type: "string", Required: true, Description: "The new target's name."},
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
	Summary: "Change a target's description, slot reservations, slot maximums, node memory reserve, slots setting, node mirror, release memory or host cleanup. Only what is given is sent and changes.",
	Notes: []string{
		"A reservation is a floor, not a limit: a type may use more while shared slots are free. A maximum is the limit: a type never runs more leases than that there. The slots setting is your ceiling on the target's slots total: the total is the smaller of it and what the target's memory holds.",
		"--release-memory is the memory, in MB, the target offers to release work; the memory of every other lease there is that much smaller.",
		"`none` clears a maximum or the slots setting, puts the node memory reserve back on the global one, and stops offering release memory.",
		"The node mirror only serves reads: publishing goes straight to qits-artifacts, and a built image straight to the registry.",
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

var recalculateText = index.Command{
	Command: "targets recalculate",
	Summary: "Work a target's slots total out again now, from its memory, the operator's slots setting and what its runner reported, and print the target as `qits targets show` does. The service does this itself on the runner's hello, on a memory report that moved, on an update and at every boot; this is for when a slot type's price (its last charge there) has moved since. A total that moves is sent to the target's runner and may grant leases that were waiting.",
	Notes: []string{
		"The slots total is the smaller of the operator's setting (`qits targets update --slots`) and what the target's memory holds, else what its runner reported.",
	},
	Examples: []string{
		"qits targets recalculate --target localhost",
		"qits targets recalculate --target localhost -o json",
	},
	Method: "POST", Path: "/system/api/targets/{id}/slots/recalculate",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

var resetMirrorText = index.Command{
	Command: "targets reset-mirror",
	Summary: "Reset one of a target's node mirror caches: its runner drops the cache (the git mirror's container and its state volume, or the node's artifacts or image cache) and, while that option is on, starts it again empty, git from a fresh clone. It is always available, whether the option is on or off and whether the target is connected or not: the service records the reset and its runner applies it asynchronously, at once when it is connected, else at its next ack. While the git mirror rebuilds, leases read from githost. --mirror artifacts deletes the node's artifacts cache: the next builds there fetch everything again from qits-artifacts and the upstream mirrors. --mirror images deletes the node's image cache: the next builds there fetch every base layer again from the registry and the platform's image mirror. Turning an option off keeps its cache; this is how to drop it.",
	Notes: []string{
		"--mirror takes git or artifacts, or images; any other is refused: HTTP 400 UNKNOWN_MIRROR.",
		"`qits targets show -o json` reads mirrorResets.<mirror>.generation, the reset asked for; the runner's nodeMirror health check reports the one it applied.",
	},
	Examples: []string{
		"qits targets reset-mirror --target localhost --mirror git",
		"qits targets reset-mirror --target localhost --mirror artifacts",
		"qits targets reset-mirror --target localhost --mirror images",
		"qits targets reset-mirror --target localhost --mirror git -o json",
	},
	Method: "POST", Path: "/system/api/targets/{id}/node-mirror/reset",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "mirror", In: "body", Name: "mirror", Options: []string{"--mirror"}, Type: "string", Label: "git|artifacts|images", Required: true, Offers: []string{"git", "artifacts", "images"}, Description: "The node mirror whose cache to reset: git (its clones, cloned afresh), artifacts (the node's artifacts cache; the next builds there fetch everything again) or images (the node's image cache; the next builds there fetch every base layer again)."},
	},
}

var greenlightText = index.Command{
	Command: "targets greenlight",
	Summary: "Lift a target's quarantine. The service quarantines a target itself, after a failed health check, or when it registers.",
	Examples: []string{
		"qits targets greenlight --target localhost",
	},
	Method: "POST", Path: "/system/api/targets/{id}/greenlight",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

var healthcheckText = index.Command{
	Command: "targets healthcheck",
	Summary: "Ask a connected target for a health check now. The result arrives with a later `qits targets show`.",
	Notes: []string{
		"A disconnected target is refused: HTTP 409 TARGET_UNAVAILABLE.",
	},
	Examples: []string{
		"qits targets healthcheck --target localhost",
	},
	Method: "POST", Path: "/system/api/targets/{id}/healthcheck",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

var loginCheckText = index.Command{
	Command: "targets login-check",
	Summary: "Ask a connected target to probe its credential volume's sign-in again. The result shows in a later `qits targets show` or `qits targets list`.",
	Notes: []string{
		"A disconnected target is refused: HTTP 409 TARGET_UNAVAILABLE.",
	},
	Examples: []string{
		"qits targets login-check --target localhost",
	},
	Method: "POST", Path: "/system/api/targets/{id}/login-check",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

var deleteText = index.Command{
	Command: "targets delete",
	Summary: "Decommission a target: retire its runner and give its credentials back.",
	Notes: []string{
		"A target that still holds a lease that has not ended is refused: HTTP 409 TARGET_BUSY.",
	},
	Examples: []string{
		"qits targets delete --target localhost",
	},
	Method: "DELETE", Path: "/system/api/targets/{id}",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

var leasesText = index.Command{
	Command: "targets leases",
	Summary: "Leases, oldest first: filter by target, slot type (workspace, desk or release) or state. Each lease shows its work key and, for a release lease, the MB of release memory it takes (a QUEUED one: the MB it waits for). show reads one lease; end ends one.",
	Notes: []string{
		"qits:system reads only its own leases.",
	},
	Examples: []string{
		"qits targets leases",
		"qits targets leases --target localhost",
		"qits targets leases --type workspace --state RUNNING",
		"qits targets leases --type release",
		"qits targets leases --type release --state QUEUED",
		"qits targets leases show 3f2a9c1e-0000-4000-8000-000000000001",
		"qits targets leases end 3f2a9c1e-0000-4000-8000-000000000001 --reason 'stuck in ENDING'",
	},
	Method: "GET", Path: "/system/api/leases",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "target", In: "query", Name: "targetId", Options: []string{"--target"}, Type: "string", Label: "name|id", Completes: "targets list", Description: "Only this target's leases."},
		{Key: "type", In: "query", Name: "slotType", Options: []string{"--type"}, Type: "string", Label: "workspace|desk|release", Offers: []string{"workspace", "desk", "release"}, Description: "Only this slot type."},
		{Key: "state", In: "query", Name: "state", Options: []string{"--state"}, Type: "string", Offers: []string{"QUEUED", "GRANTED", "RUNNING", "EXITED", "FAILED", "ENDING", "ENDED"}, Description: "Only this state: QUEUED, GRANTED, RUNNING, EXITED, FAILED, ENDING or ENDED."},
	},
}

var signInText = index.Command{
	Command: "targets sign-in",
	Summary: "Sign a target's credential volume in for a harness: starts a sign-in on the target (or resumes one with --sign-in), prints its URL and code as the runner reports them, pastes a claude code typed on stdin back to it, and waits for the harness to report signed in.",
	Notes: []string{
		"It takes qits:admin, qits:admin-agent or qits:desk-admin.",
		"Already PRESENT: prints that and exits at once, nothing is started.",
		"Without --target it starts nothing: it reads GET /system/api/targets and lists each target whose login for --harness is not PRESENT, with its login state and slots, and under each the command that signs it in. With every target signed in it says so. That read is open to any credential, qits:agent included.",
		"A claude sign-in pauses at AWAITING_CODE and asks for the code on stdin. With none given (stdin closed or empty), it prints the command that resumes the same sign-in with --sign-in and --code, and exits 1: the sign-in itself keeps running on the target until it expires.",
		"--sign-in resumes a sign-in already running, whose URL or code this command already showed; --code needs --sign-in and is a usage error alone.",
		"FAILED, EXPIRED or CANCELLED fails naming the state and its detail. --timeout reached deletes the sign-in (best effort) and fails naming the last state.",
		"Without --target, the list is the answer: it exits 0 whether or not a target needs a sign-in. --sign-in and --code need --target.",
		"--output has no effect here: this command prints notices, never the service's answer.",
	},
	Examples: []string{
		"qits targets sign-in",
		"qits targets sign-in --harness kimi",
		"qits targets sign-in --target localhost",
		"qits targets sign-in --target localhost --harness kimi --timeout 2h",
		"qits targets sign-in --target localhost --sign-in <id> --code 123456",
	},
	ExitCodes: []string{
		"The harness reports PRESENT (already, or once the sign-in succeeds); or, without --target, the targets that need a sign-in were listed (or none does).",
		"The platform refused or cannot be reached, the sign-in failed, expired or was cancelled, no code was given at AWAITING_CODE, or --timeout passed (the message names the last state, or the command that resumes).",
		"Used wrongly, not signed in, or the session ended (run `qits login`).",
	},
	Args: []index.Arg{
		{Key: "target", Name: "target", Options: []string{"--target"}, Type: "string", Label: "name|id", Completes: "targets list", Description: "The target's name or id. Left out: list the targets that need a sign-in, and start nothing."},
		{Key: "harness", Name: "harness", Options: []string{"--harness"}, Type: "string", Label: "claude|kimi", Default: "claude", Offers: []string{"claude", "kimi"}, Description: "The harness to sign in, or to list the targets for."},
		{Key: "timeout", Name: "timeout", Options: []string{"--timeout"}, Type: "string", Label: "duration", Default: "10m", Description: "How long to wait: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H)."},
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

var dockerGcImagesText = index.Command{
	Command: "targets docker gc images",
	Summary: "Remove a target's unused images within its host cleanup scope. OWN removes only dangling images; NODE also removes unused tagged images nothing pins. An image in use, younger than --min-age, or named by --keep or --keep-prefix is always kept.",
	Notes: []string{
		"A DRY RUN unless given --no-dry-run. POST /system/api/targets/{id}/docker/gc/images with {dryRun, minAge?, keep, keepPrefixes}. Every call is audited, refusals and timeouts included; `qits targets docker audit` reads the rows back. A value whose key looks like a secret is ***. The runner only touches its own target's containers and volumes.",
		"Kept reasons: IN_USE, PROTECTED, PINNED, TOO_YOUNG, OUT_OF_SCOPE. Removed: DANGLING, UNPINNED.",
		"The table counts by reason; -o json prints the report, every image included.",
		"HTTP 404: no such target. HTTP 409 TARGET_OFFLINE: the target is not connected; HTTP 409 RUNNER_TOO_OLD: its runner predates host cleanup. HTTP 400: a bad option. HTTP 502 DOCKER_FAILED: the runner failed. HTTP 504 DOCKER_TIMEOUT: no answer within 615 s; this command waits up to 620 s.",
	},
	Examples: []string{
		"qits targets docker gc images --target localhost",
		"qits targets docker gc images --target localhost --min-age PT6H --keep-prefix registry.qits.wohlben.eu/qits/workspace:2026",
		"qits targets docker gc images --target localhost --no-dry-run -o json",
	},
	Method: "POST", Path: "/system/api/targets/{id}/docker/gc/images", Seconds: 620,
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:system"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "dry-run", In: "body", Name: "dryRun", Options: []string{"--dry-run", "--no-dry-run"}, Type: "boolean", Negate: true, Default: true, Description: "Report what would go and remove nothing (the default); --no-dry-run removes."},
		{Key: "min-age", In: "body", Name: "minAge", Options: []string{"--min-age"}, Type: "string", Label: "duration", Description: "An ISO-8601 duration (PT6H, P1D): an image younger than it is kept TOO_YOUNG. Left out, the runner's default."},
		{Key: "keep", In: "body", Name: "keep", Options: []string{"--keep"}, Type: "array", Items: "string", Label: "ref", Raw: true, Description: "An image reference to keep (PINNED). Repeatable."},
		{Key: "keep-prefix", In: "body", Name: "keepPrefixes", Options: []string{"--keep-prefix"}, Type: "array", Items: "string", Label: "prefix", Raw: true, Description: "A reference prefix whose images are kept (PINNED). Repeatable."},
	},
}

var dockerGcVolumesText = index.Command{
	Command: "targets docker gc volumes",
	Summary: "Remove a target's anonymous unused volumes, within its host cleanup scope: only NODE removes any. A named volume, a volume in use or one younger than --min-age is kept.",
	Notes: []string{
		"A DRY RUN unless given --no-dry-run. POST /system/api/targets/{id}/docker/gc/volumes with {dryRun, minAge?}. Every call is audited, refusals and timeouts included; `qits targets docker audit` reads the rows back. A value whose key looks like a secret is ***. The runner only touches its own target's containers and volumes.",
		"Kept reasons: IN_USE, NAMED, TOO_YOUNG, OUT_OF_SCOPE. Removed: ANONYMOUS_UNUSED.",
		"The table counts by reason; -o json prints the report, every volume included.",
		"HTTP 404: no such target. HTTP 409 TARGET_OFFLINE: the target is not connected; HTTP 409 RUNNER_TOO_OLD: its runner predates host cleanup. HTTP 400: a bad option. HTTP 502 DOCKER_FAILED: the runner failed. HTTP 504 DOCKER_TIMEOUT: no answer within 615 s; this command waits up to 620 s.",
	},
	Examples: []string{
		"qits targets docker gc volumes --target localhost",
		"qits targets docker gc volumes --target localhost --no-dry-run --min-age PT1H",
	},
	Method: "POST", Path: "/system/api/targets/{id}/docker/gc/volumes", Seconds: 620,
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:system"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "dry-run", In: "body", Name: "dryRun", Options: []string{"--dry-run", "--no-dry-run"}, Type: "boolean", Negate: true, Default: true, Description: "Report what would go and remove nothing (the default); --no-dry-run removes."},
		{Key: "min-age", In: "body", Name: "minAge", Options: []string{"--min-age"}, Type: "string", Label: "duration", Description: "An ISO-8601 duration (PT1H, P1D): a volume younger than it is kept TOO_YOUNG. Left out, the runner's default."},
	},
}

var dockerGcBuildCacheText = index.Command{
	Command: "targets docker gc build-cache",
	Summary: "Prune a target's build cache, the host's and each builder's, down to what --keep-storage-bytes and --builder-keep-storage-bytes leave. It prunes on every host cleanup scope.",
	Notes: []string{
		"A DRY RUN unless given --no-dry-run. POST /system/api/targets/{id}/docker/gc/build-cache with {dryRun, keepStorageBytes?, builderKeepStorageBytes?}. Every call is audited, refusals and timeouts included; `qits targets docker audit` reads the rows back. A value whose key looks like a secret is ***. The runner only touches its own target's containers and volumes.",
		"Left out, each size is the runner's default. A dry run reports what it would prune down to in the detail and reclaims 0 bytes.",
		"HTTP 404: no such target. HTTP 409 TARGET_OFFLINE: the target is not connected; HTTP 409 RUNNER_TOO_OLD: its runner predates host cleanup. HTTP 400: a bad option. HTTP 502 DOCKER_FAILED: the runner failed. HTTP 504 DOCKER_TIMEOUT: no answer within 615 s; this command waits up to 620 s.",
	},
	Examples: []string{
		"qits targets docker gc build-cache --target localhost",
		"qits targets docker gc build-cache --target localhost --no-dry-run --keep-storage-bytes 10737418240",
	},
	Method: "POST", Path: "/system/api/targets/{id}/docker/gc/build-cache", Seconds: 620,
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:system"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "dry-run", In: "body", Name: "dryRun", Options: []string{"--dry-run", "--no-dry-run"}, Type: "boolean", Negate: true, Default: true, Description: "Report what would go and remove nothing (the default); --no-dry-run removes."},
		{Key: "keep-storage-bytes", In: "body", Name: "keepStorageBytes", Options: []string{"--keep-storage-bytes"}, Type: "integer", Minimum: &zero, Label: "bytes", Description: "What the host's build cache is pruned down to, at least 0. Left out, the runner's default."},
		{Key: "builder-keep-storage-bytes", In: "body", Name: "builderKeepStorageBytes", Options: []string{"--builder-keep-storage-bytes"}, Type: "integer", Minimum: &zero, Label: "bytes", Description: "What each builder's cache is pruned down to, at least 0. Left out, the runner's default."},
	},
}

var workVolumesListText = index.Command{
	Command: "targets work-volumes list",
	Summary: "Every work volume, by owner then work key: its owner, work key, target (by name), volume name, and since when a purge is pending, if one is.",
	Notes: []string{
		"The TARGET column names the target when `qits targets list` can read it, and shows its id otherwise.",
	},
	Examples: []string{
		"qits targets work-volumes list",
		"qits targets work-volumes list --owner qits-workspaces",
		"qits targets work-volumes list --target localhost -o json",
	},
	Method: "GET", Path: "/system/api/work-volumes",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "owner", In: "query", Name: "ownerApp", Options: []string{"--owner"}, Type: "string", Label: "app", Offers: []string{"qits-workspaces", "qits-projects"}, Description: "Only this owner's volumes: qits-workspaces or qits-projects."},
		{Key: "target", In: "query", Name: "targetId", Options: []string{"--target"}, Type: "string", Label: "name|id", Completes: "targets list", Description: "Only the volumes on this target: its name or id."},
	},
}

var maintenanceStartText = index.Command{
	Command: "targets maintenance start",
	Summary: "Put a target in maintenance: set its ad hoc window, now or from --starts-at, until --until or until `qits targets maintenance end`. While it holds, the target is granted no new lease; its running leases finish (drain), or with --end-leases are ended when the window starts. A target has one ad hoc window: starting another replaces it.",
	Notes: []string{
		"--until and --starts-at take an instant (2026-12-17T18:00:00Z, or with an offset) or a duration (2h, 90m, 1d, 1h30m, PT2H). A duration in --until counts from --starts-at when given, else from now.",
		"Without --end-leases no leases field is sent, which the service reads as DRAIN.",
		"HTTP 400: a malformed time, an --until not after the start and now, or a reason over 1024 characters.",
	},
	Examples: []string{
		"qits targets maintenance start --target lab --until 2h --reason 'kernel upgrade'",
		"qits targets maintenance start --target lab --starts-at 2026-12-18T22:00:00Z --until 4h",
		"qits targets maintenance start --target lab --end-leases",
	},
	Method: "POST", Path: "/system/api/targets/{id}/maintenance", BodyRequired: true,
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk", "qits:desk-admin", "qits:system"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "until", In: "body", Name: "until", Options: []string{"--until"}, Type: "string", Label: "instant|duration", Description: "When the window ends by itself: an instant, or a duration such as 2h. Left out, it holds until `qits targets maintenance end`."},
		{Key: "starts-at", In: "body", Name: "startsAt", Options: []string{"--starts-at"}, Type: "string", Label: "instant|duration", Description: "When the window starts: an instant, or a duration from now such as 30m. Left out, now."},
		{Key: "reason", In: "body", Name: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Description: "Why, at most 1024 characters; shown to whoever reads the target."},
		{Key: "end-leases", In: "body", Name: "leases", Options: []string{"--end-leases"}, Type: "boolean", Description: "End the target's running leases when the window starts (leases END), rather than letting them finish (DRAIN, the default)."},
	},
}

var maintenanceEndText = index.Command{
	Command: "targets maintenance end",
	Summary: "End a target's ad hoc maintenance window now, whether it is active or still to start. Its schedules stay: `qits targets maintenance schedule remove` removes one.",
	Notes: []string{
		"A target with no ad hoc window is answered the same, and nothing changes.",
	},
	Examples: []string{
		"qits targets maintenance end --target lab",
	},
	Method: "DELETE", Path: "/system/api/targets/{id}/maintenance",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

var maintenanceScheduleAddText = index.Command{
	Command: "targets maintenance schedule add",
	Summary: "Add a recurring maintenance window to a target: on --days (every day when left out), from --start to --end, local time in --zone. An --end at or before --start ends the next day (22:00 to 06:00 runs over midnight); equal to --start is a whole day.",
	Notes: []string{
		"--days takes MON..SUN or the whole names, any case, comma-separated.",
		"HTTP 400: an unknown zone, or a target that holds 32 schedules already.",
		"-o json prints the schedule as the service answers it.",
	},
	Examples: []string{
		"qits targets maintenance schedule add --target lab --days SAT,SUN --start 22:00 --end 06:00 --zone Europe/Berlin --reason 'nightly backups'",
		"qits targets maintenance schedule add --target lab --start 03:00 --end 04:00 --zone UTC",
	},
	Method: "POST", Path: "/system/api/targets/{id}/maintenance/schedules",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk", "qits:desk-admin", "qits:system"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "days", In: "body", Name: "days", Options: []string{"--days"}, Type: "array", Items: "string", Label: "day", Offers: []string{"MON", "TUE", "WED", "THU", "FRI", "SAT", "SUN"}, Description: "The days a window starts on: MON, TUE, WED, THU, FRI, SAT, SUN. Left out, every day."},
		{Key: "start", In: "body", Name: "start", Options: []string{"--start"}, Type: "string", Label: "HH:mm", Required: true, Description: "When each window starts, local time in --zone."},
		{Key: "end", In: "body", Name: "end", Options: []string{"--end"}, Type: "string", Label: "HH:mm", Required: true, Description: "When each window ends, local time in --zone."},
		{Key: "zone", In: "body", Name: "zone", Options: []string{"--zone"}, Type: "string", Label: "IANA zone", Required: true, Description: "The time zone the times are read in, such as Europe/Berlin or UTC."},
		{Key: "reason", In: "body", Name: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Description: "Why, at most 1024 characters."},
	},
}

var maintenanceScheduleListText = index.Command{
	Command: "targets maintenance schedule list",
	Summary: "A target's recurring maintenance windows, oldest first: each one's id, days, start, end, zone, next start, reason and who added it.",
	Examples: []string{
		"qits targets maintenance schedule list --target lab",
		"qits targets maintenance schedule list --target lab -o json",
	},
	Method: "GET", Path: "/system/api/targets/{id}/maintenance/schedules",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

var maintenanceScheduleRemoveText = index.Command{
	Command: "targets maintenance schedule remove",
	Summary: "Remove one of a target's recurring maintenance windows. A window of it that holds the target now ends with it.",
	Notes: []string{
		"`qits targets maintenance schedule list` shows each schedule's id. HTTP 404: no such schedule on that target.",
	},
	Examples: []string{
		"qits targets maintenance schedule remove --target lab --schedule 3f2a9c1e-0000-4000-8000-000000000003",
	},
	Method: "DELETE", Path: "/system/api/targets/{id}/maintenance/schedules/{scheduleId}",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "schedule", In: "path", Name: "scheduleId", Options: []string{"--schedule"}, Type: "string", Label: "id", Required: true, Completes: "targets maintenance schedule list", Description: "The schedule's id."},
	},
}

var runnerImageSetText = index.Command{
	Command: "targets runner-image set",
	Summary: "Pin a target's runner to an image of its own. Its runner is drained and told to upgrade to it when it runs another version. Setting the image the target already has changes nothing.",
	Notes: []string{
		"`qits targets runner-image clear` returns the target to the service pin.",
	},
	Examples: []string{
		"qits targets runner-image set --target lab --image <registry>/qits/qits-system-runner:<tag>",
		"qits targets runner-image set --target lab --image <registry>/qits/qits-system-runner:<tag> -o json",
	},
	Method: "PUT", Path: "/system/api/targets/{id}/runner-image",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
		{Key: "image", In: "body", Name: "runnerImage", Options: []string{"--image"}, Type: "string", Label: "ref", Required: true, Description: "The runner image: <registry>/qits/qits-system-runner:<tag>, a tag of the service pin's repository."},
	},
}

var runnerImageClearText = index.Command{
	Command: "targets runner-image clear",
	Summary: "Clear a target's own runner image: it follows the service pin again. A connected runner on another version than the service pin is drained and told to upgrade to it. Clearing a target that has no image of its own changes nothing and answers the same.",
	Examples: []string{
		"qits targets runner-image clear --target lab",
		"qits targets runner-image clear --target lab -o json",
	},
	Method: "DELETE", Path: "/system/api/targets/{id}/runner-image",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "target", In: "path", Name: "id", Options: []string{"--target"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target's name or id."},
	},
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"targets docker gc": {Summary: "Free a target's disk: remove its unused images, its unused volumes or prune its build cache, as far as the target's host cleanup scope allows (OWN: dangling images and build cache only; NODE: also unused, unpinned tagged images and anonymous unused volumes; `qits targets update --host-cleanup OWN|NODE`).", Notes: []string{
		"Every command is a DRY RUN unless given --no-dry-run: it reports what would go and removes nothing.",
	}},
	"targets maintenance": {Summary: "A target's maintenance windows. While a window holds a target, it is granted no new lease; its running leases finish (drain, the default) or are ended when the window starts (--end-leases). `start` and `end` set and end the target's one ad hoc window, now or from a time, until a time or until ended; `schedule add|list|remove` are its recurring windows (days of the week, a start and an end in a time zone), which always drain.", Notes: []string{
		"`qits targets list` and `qits targets show` say which window holds a target, until when, and when its schedules next start.",
	}},
	"targets maintenance schedule": {Summary: "A target's recurring maintenance windows: on the given days of the week, from a start to an end time in a time zone. A scheduled window always drains: running leases finish, and nothing new is granted while it holds."},
	"targets runner-image": {Summary: "Pin one target's runner to an image of its own, instead of the version the service pins for every target. `set` names the image; `clear` returns the target to the service pin. A connected runner on another version is drained (no new leases) and told to upgrade to the image before the command answers; a target with no runner connected takes it at its runner's next hello. The effective pin is shown by `qits targets show` as `runner pin`: its version, its image and its source, TARGET for the target's own image and SERVICE for the service pin.", Notes: []string{
		"The image must be a tag of the service pin's repository, <registry>/qits/qits-system-runner:<tag>.",
	}},
}
