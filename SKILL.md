---
name: qits
description: "Use for any work on the qits platform from a terminal: signing in, projects and repositories, work items of every archetype (epics, tickets, features, tasks, issues) and their comment threads, ideas, UI pitches and what the UI builder reads, release requests, domain events, live telemetry, waiting on the platform, workspaces and their agents, execution targets and their leases, Git pushes to the platform's git host, and publishing release artifacts from a CI step."
---

# qits

Each command calls each platform service at its own host, with the session of `qits login`, except `qits artifacts publish`, which runs in a CI step container with no person and never touches that session. `qits <command> --help` shows a command's options, examples and exit codes.

A workspace is the token home: on a runner node, or an admin or editor workspace placed directly on qits-containers, with QITS_TOKEN set every command sends that token as it is, to the public vhosts https://<app>.qits.<QITS_DOMAIN>. It wins over the session, nothing is minted or written to disk, and a 401 means the token was deleted with the workspace's container. QITS_URL_<APP> still overrides an address. With QITS_TOKEN unset, QITS_TOKEN_FILE may name a file holding the token instead (how a release step is handed it); a file that cannot be read or is empty is an error.

## Platform rules

- Sign in once with `qits login`, and keep `qits session-daemon` running so the session stays fresh.
- Release only through a release request: `qits release-request create`, or `join` to add a branch to an open one. A push releases nothing.
- Push only branches under refs/heads/external/, after `qits git-login`. Git gets the token from `qits git-credential`. The git host is a private app: on a workstation Git reaches it through the companion `qits network-access up` runs.
- On a workstation, npm, Maven, Go and Docker get the platform's registries from `qits registry-login --configure`: npm, Maven and Go a token kept fresh by `qits session-daemon` (Go's GOPROXY and GONOSUMDB in its go env file, the token in ~/.netrc), Docker its helper `qits docker-credential`. Do not write registry tokens by hand. For scratch files, such as a private login for one build, drop --configure: `qits registry-login --maven-settings <file>` (or --npmrc, --netrc, --go-env, --docker-config) writes the token once into those files and records nothing. --configure with scratch paths would leave the real files stale.
- In a CI step, Go is published like npm and Maven: `qits artifacts publish go --name <path below qits.<QITS_DOMAIN>/> --if-changed` publishes a module as v0.YYYYMMDD.HMMSS.
- qits never prints a token. The two exceptions are `qits git-credential get`, which Git runs, and `qits docker-credential get`, which Docker runs. Two commands print a secret meant for one person: `qits users invite` (a register token) and `qits users register` (the new password, once).
- To wait for something on the platform, declare it with `qits wait` and end your turn: you get a new turn when it happens. Never poll for it in a background loop.
- A command that says `Not signed in` or `Session ended` exits with 2: run `qits login`.
- For how to develop on the platform, run `qits help guide`: it prints the platform's current guide for where it runs (a workstation, or an agent, desk or refinement room inside). It leads with `guide-hash: <hash>` when the service sends one; `--hash-only` prints just that line, to check cheaply whether the guide changed.

## Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits login

Sign in through the browser and store the session. Run it first, and again when a command says `Not signed in` or `Session ended`.

The session goes to $XDG_CONFIG_HOME/qits/t.json (default ~/.config/qits/t.json). The page shows a code: paste it at `Paste the code:`. The codes of one sign-in last 5 minutes.

```
qits login [--idp-url <url>] [--no-browser]
```

| Name | What it does |
|---|---|
| `--idp-url <url>` | The idp's public base URL. Default: QITS_IDP_URL, else https://idp.qits.<QITS_DOMAIN>/idp; with neither, the command refuses. |
| `--no-browser` | Only print the sign-in address; do not start a browser. |

### Examples

```
qits login
qits login --idp-url https://idp.qits.<QITS_DOMAIN>/idp
qits login --no-browser
```

Over SSH, use --no-browser and open the printed address on a machine with a browser.

### Exit codes

- `0` Signed in; the session is stored.
- `1` The sign-in did not complete.
- `2` Used wrongly, or no platform is named (no --idp-url, QITS_IDP_URL or QITS_DOMAIN).

## qits session-daemon

Keep the session from `qits login` fresh for as long as this runs. Start it once per workstation and leave it running.

It refreshes the access token shortly before it expires and writes the new pair to $XDG_CONFIG_HOME/qits/t.json. It logs one line per event to stderr, and stops on SIGTERM or SIGINT.

```
qits session-daemon [--margin <seconds>]
```

| Name | What it does |
|---|---|
| `--margin <seconds>` | Refresh this many seconds before the access token expires, 0 to 300. Default: 30. |

### Examples

```
qits session-daemon &
systemctl --user enable --now qits-session-daemon
```

- `qits registry-login --configure --install-daemon` installs and starts the systemd user unit; the README has it too. Only one daemon runs at a time; a second one exits with 1.
- When the session ends (revoked or expired), it says so, keeps running, and carries on after the next `qits login`.
- Without it, a command refreshes an access token that is about to expire before it calls the platform.
- After `qits registry-login --configure` it also writes each new token into the registry blocks of ~/.npmrc and ~/.m2/settings.xml, and refreshes at least 5 minutes before expiry.
- While `qits network-access up` has the companion set up, it keeps Git's proxy for the git host (http.<git host>.proxy in your --global Git config) pointing at the companion: at its start, when access.json changes, and each time the companion is healthy again; after `network-access down` it removes the line. Only where `qits git-login --configure` set Git up for the git host.

### Exit codes

- `0` Stopped by SIGTERM or SIGINT.
- `1` Another qits session-daemon is running.
- `2` --margin is not between 0 and 300.

## qits checkout-daemon

Hold a local checkout at what a repository released, and keep it there. It follows the releases, never the tips of the branches: the root ends detached at the release tag, and every submodule detached at the gitlink that release recorded. That tree is the estate somebody reviewed and released, which is not the same thing as `latest`.

It brings the checkout to the newest release at the start, then waits on the live event stream for a release request of the repository to be finalized (ReleaseRequestStateChanged to FINALIZED), never for the tag alone. After every connect it reads the newest one back, so a release finalized while it was stopped or reconnecting is not missed, and a release older than the one it holds never moves it back. Notes go to stderr, and every release it moves the checkout to is one line on stdout. Stops on SIGINT or SIGTERM.

```
qits checkout-daemon [--events-url <url>] [--once] [--path <dir>] [--repository <name>] [--submodules]
```

| Name | What it does |
|---|---|
| `--events-url <url>` | The events service's base URL, without /events. Default: QITS_EVENTS_URL, else the session's idp address with `idp` swapped for `events`. |
| `--once` | Bring the checkout to the newest release and exit; do not open the stream. |
| `--path <dir>` | The checkout to hold. Default: the directory the command runs in. |
| `--repository <name>` | Whose releases to follow. Default: the repository the checkout's origin names. |
| `--submodules` | Hold the submodules at the gitlinks the release recorded. --no-submodules holds the root alone. Default: true. |

### Examples

```
qits checkout-daemon --path /workspace
qits checkout-daemon --path /workspace --once
qits checkout-daemon --path /srv/qits --repository qits-qits --no-submodules
```

- A checkout with local changes is never touched: it is somebody's work. It says so and keeps watching; with --once that is exit code 1. It never stashes, resets or merges.
- Git authentication stays the credential helper's: run `qits git-login` on a workstation; in a container the image's helper answers. No token is ever put in a URL.
- With QITS_PLATFORM set and no QITS_TOKEN it refuses at the start, before any git work.
- --repository is needed when the origin addresses the repository by its id (/git/<repository id>), which is the git host's internal storage scheme and names nothing.

### Exit codes

- `0` Stopped by SIGINT or SIGTERM, --once is done, or stdout was closed.
- `1` The platform refused the stream (401, 403 or another 4xx), or with --once the checkout has local changes or a git command failed.
- `2` Used wrongly (the origin names no repository and --repository was not given), Git has no credential for the origin's host, not signed in, the session ended, or QITS_PLATFORM is set without QITS_TOKEN.

## qits checkout

A workstation clone of a wrapper, every submodule on its own main: `sync` fast-forwards it to origin/main. A checkout that follows releases is `qits checkout-daemon`'s.

## qits checkout sync

Bring a workstation clone of a wrapper up to date: the root and every submodule, nested ones (a service's webui) included, fast-forwarded on its own main to origin/main, and every submodule .gitmodules newly declares initialised and put on main, tracking origin/main.

Pure git: no sign-in, no platform. Each repository is fetched from its own origin with whatever credential helper git has, and moved only by `git merge --ff-only`. A repository that is detached, on another branch, has tracked changes, has commits origin/main lacks, or whose fast-forward git refuses is left exactly as it was and named with the reason. Untracked files never block.

stdout has one line per repository that moved (`<path> +<n> commits`), then the new ones (`<path> new`), then the skipped ones (`<path> skipped: <reason>`), then a summary line. A repository already at origin/main prints nothing of its own.

```
qits checkout sync [--path <dir>]
```

| Name | What it does |
|---|---|
| `--path <dir>` | The clone to sync. Default: the directory the command runs in. |

### Examples

```
qits checkout sync
qits checkout sync --path ~/src/qits-qits
```

- It never resets, stashes, switches over local work, stages a path or recurses through git (--recurse-submodules, submodule.recurse): a moved gitlink in a parent's index is the expected drift `ignore = all` hides, and the bumps own it.
- A submodule whose .git file points at a gitdir that is not there (left by a move of the tree) is skipped and not descended into; the line says how to repair it.
- It refuses a project agent container's checkout, a root detached at a release tag or one a `qits checkout-daemon` holds: that checkout follows releases, and the daemon keeps it.

### Exit codes

- `0` Every repository is at origin/main, moved there, or new.
- `1` A repository was skipped or a fetch or fast-forward failed; every other one was still synced.
- `2` Used wrongly: the path is not in a Git repository, or it is a checkout that follows releases (a project agent container's).

## qits worktree

An item's worktrees, for a project's long-running agent: take assigns the item to you and makes its worktrees, create and remove add or drop one, finish removes them all once the work is pushed, released and resolved, show prints them, and drop-artifact deletes a stale version from the item's own Maven repository.

Each worktree is <checkout parent>/worktrees/<qualified id>/<repository> on ticket/<qualified id> (epic/<qualified id> for an epic), made through the clone it belongs to: the checkout for the wrapper, the submodule .gitmodules names for any other repository. The checkout's working tree is never written.

Off when QITS_WORKTREE_COMMANDS is false, 0, off or no: then every command here refuses with exit 2. The delivery desk and its refinement rooms run with it off.

### Examples

```
qits worktree take qits-123
qits worktree create qits-123 --repo qits-ci-service
qits worktree show qits-123
qits worktree finish qits-123
```

- The checkout is --checkout, else QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>.
- qits work update and qits work status never touch a worktree: these commands are the only ones that do.

## qits worktree take

Take an item: assign it to you (the same write as qits work update with {"assignee": <your name>}), then make its worktrees and its own Maven repository.

The worktrees are the wrapper's, plus one for each repository the item names: its repository field, every repository its branch is already delivered in (a release request), and each --repo. A worktree that is already there on the item's branch is reused, so taking an item twice is harmless.

stdout has one line per step: the assignment, each worktree with its path, and the Maven flags the item's builds take. A worktree that cannot be made is named with the reason and the others are still made.

```
qits worktree take [--checkout <dir>] [--repo <repository>...] <item>
```

| Name | What it does |
|---|---|
| `<item>` | The item: its qualified id, like qits-123. |
| `--checkout <dir>` | The wrapper clone the worktrees are made from. Default: QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>. |
| `--repo <repository>...` | Another repository to make a worktree of, by name. Repeatable. |

### Examples

```
qits worktree take qits-123
qits worktree take qits-123 --repo qits-ci-service --repo qits-ci-frontend
```

- Your name is what GET /workspaces/api/agents/me answers, so take is for a project's long-running agent.
- An item somebody else holds is refused before anything is made.
- A new branch starts at origin/main, fetched first; a branch that is on origin already is tracked, and a local one is checked out as it is.

### Exit codes

- `0` The item is yours and every worktree is there.
- `1` The platform refused or cannot be reached, somebody else holds the item, or a worktree could not be made (every other one was still made).
- `2` Used wrongly (an item that is not a ticket or an epic, a caller GET /workspaces/api/agents/me does not know, no checkout), or turned off by QITS_WORKTREE_COMMANDS.

## qits worktree create

Make an item's worktrees without taking it: the same worktrees and Maven repository as take, for an item you hold already or a repository it needs later. With --repo, only those repositories (and the wrapper's, when it is not there yet).

stdout has one line per worktree and one for the Maven flags.

```
qits worktree create [--checkout <dir>] [--repo <repository>...] <item>
```

| Name | What it does |
|---|---|
| `<item>` | The item: its qualified id, like qits-123. |
| `--checkout <dir>` | The wrapper clone the worktrees are made from. Default: QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>. |
| `--repo <repository>...` | Only this repository (and the wrapper), by name. Repeatable. |

### Examples

```
qits worktree create qits-123
qits worktree create qits-123 --repo qits-projects-service
```

### Exit codes

- `0` Every worktree is there.
- `1` The platform refused or cannot be reached, or a worktree could not be made (every other one was still made).
- `2` Used wrongly (an item that is not a ticket or an epic, no checkout), or turned off by QITS_WORKTREE_COMMANDS.

## qits worktree remove

Remove an item's worktrees, each through the clone that made it (git worktree remove), which refuses one with changes. With --repo, only those; without, every worktree the item has. The branches stay, and so does the item's Maven repository.

Local only: it asks the platform nothing. finish is the one that checks pushes and releases.

```
qits worktree remove [--checkout <dir>] [--repo <repository>...] <item>
```

| Name | What it does |
|---|---|
| `<item>` | The item: its qualified id, like qits-123. |
| `--checkout <dir>` | The wrapper clone the worktrees are made from. Default: QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>. |
| `--repo <repository>...` | Only this repository's worktree, by name. Repeatable. |

### Examples

```
qits worktree remove qits-123 --repo qits-ci-service
qits worktree remove qits-123
```

### Exit codes

- `0` Every named worktree is gone.
- `1` A worktree could not be removed (git refused it, for example over changes); every other one was still removed.
- `2` Used wrongly (an item that is not a qualified id, no checkout), or turned off by QITS_WORKTREE_COMMANDS.

## qits worktree finish

Finish an item: remove every worktree it has and its Maven repository, once nothing would be lost and the work is done.

It refuses, removing nothing, while a worktree has uncommitted changes or untracked files, while a worktree has commits the platform does not hold (on the branch, or in the release request that carried it once the release deleted the branch), while the item is not VERIFIED, DONE or DROPPED, or while a repository its branch is delivered in is not LIVE. A DROPPED item skips the delivery check, never the other two.

Each repository is judged by the branch's latest delivery there. One whose latest request was withdrawn or moved the branch on counts as done when nothing of the branch is off that repository's main: the worktree has no commit main lacks, and the branch on the git host is gone or holds none (its work went out another way).

stdout has one line per worktree removed; a refusal names every reason on stderr.

```
qits worktree finish [--checkout <dir>] <item>
```

| Name | What it does |
|---|---|
| `<item>` | The item: its qualified id, like qits-123. |
| `--checkout <dir>` | The wrapper clone the worktrees are made from. Default: QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>. |

### Examples

```
qits worktree finish qits-123
```

- What is pushed is asked of the platform (GET /githost/api/repositories/{id}/commits), never of the worktree's remote-tracking refs, which may lag the git host.
- There is no --force: commit, wait for the push, or drop the item.

### Exit codes

- `0` Every worktree is gone, or the item had none.
- `1` Refused (the reasons are named, nothing was removed), the platform refused or cannot be reached, or a worktree could not be removed.
- `2` Used wrongly (an item that is not a ticket or an epic, no checkout), or turned off by QITS_WORKTREE_COMMANDS.

## qits worktree show

Print an item's worktrees, one line each with its path, its branch and its commit, and the Maven flags its builds take. Local only: it asks the platform nothing.

```
qits worktree show [--checkout <dir>] <item>
```

| Name | What it does |
|---|---|
| `<item>` | The item: its qualified id, like qits-123. |
| `--checkout <dir>` | The wrapper clone the worktrees are made from. Default: QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>. |

### Examples

```
qits worktree show qits-123
```

### Exit codes

- `0` Done.
- `2` Used wrongly (an item that is not a qualified id, no checkout), or turned off by QITS_WORKTREE_COMMANDS.

## qits worktree drop-artifact

Delete a stale artifact from an item's own Maven repository: one version, or every version of it when the coordinate names none, so the next build resolves it again. The shared Maven repository is never touched.

```
qits worktree drop-artifact [--checkout <dir>] <item> <coordinate>
```

| Name | What it does |
|---|---|
| `<item>` | The item: its qualified id, like qits-123. |
| `<coordinate>` | <groupId>:<artifactId>[:<version>], as Maven names it. |
| `--checkout <dir>` | The wrapper clone the worktrees are made from. Default: QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER>. |

### Examples

```
qits worktree drop-artifact qits-123 eu.wohlben.qits:qits-coding-agents:2026.1130.222625
qits worktree drop-artifact qits-123 eu.wohlben.qits:qits-coding-agents
```

### Exit codes

- `0` Deleted, or it was not there.
- `1` It could not be deleted.
- `2` Used wrongly (an item that is not a qualified id, a coordinate that is not <groupId>:<artifactId>[:<version>]), or turned off by QITS_WORKTREE_COMMANDS.

## qits projects

The platform's projects: list shows them, delivery shows one's delivery desk, desk talks to one's front desk, agents talks to one's named agents, refinements lists one's refinement rooms, reconcile reads one's project.yml again and re-asserts its domain, agent-capabilities shows what the agent harnesses can do, agent-sessions lists the agent sessions one's desk container ran. Other commands take a project's id, slug or name as --project.

## qits projects list

List the projects: slug, name and id.

```
qits projects list [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects list
qits projects list -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits projects delivery

A project's delivery desk: whether its front desk holds the delivery rights, whether it may move a REFINED item to READY_FOR_DEV itself, and the approvals it may give. The desk runs only when a person prompts it.

The project's wrapper declares it in .config/qits/project.yml under front_desk.delivery. A setting it does not declare prints as the default, marked (default).

```
qits projects delivery [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects delivery --project qits
qits projects delivery --project qits -o json
```

- -o json prints the project's delivery object as the service sent it, null when it sent none.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.

## qits projects desk

A project's front desk: prompt types a turn into its kept front desk session, answer shows that session's last answer, triggers shows the messages its desk triggers sent it.

The session is the one the project's front desk keeps running in its agent container. It runs only when a person prompts it; nothing prompts it on a schedule. It is not a session a person started from the desk panel.

### Notes

- prompt and answer take qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403). triggers is a plain read, open to qits:agent too.

## qits projects desk prompt

Type a turn into the project's front desk session. The words after the options are joined with spaces into the turn's text.

Sends POST /projects/api/projects/{projectId}/front-desk/prompt. When the session is idle the turn is typed at once (delivered). While it is busy or waiting on a permission prompt, the turn waits in the desk's queue and is typed in order once the session is idle (queued, with its position). Either way it prints the command id; `qits projects desk answer` shows what the desk answered.

```
qits projects desk prompt [--output table|json] [--project <project>] [--projects-url <url>] [<text>]
```

| Name | What it does |
|---|---|
| `<text>` | The turn's text (required). The words are joined with spaces. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects desk prompt --project qits What is in flight right now?
qits projects desk prompt --project qits -o json Summarise the open release requests
qits projects desk prompt --project qits Run one pass of the delivery loop.
```

- Takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403).
- The turn goes to the session the front desk keeps. While the turn runs the session is busy, and a later turn waits in the queue until it is idle again.
- A delivery pass runs only when prompted, as in the last example; nothing starts one on a schedule (qits-1597).
- -o json prints the service's answer: commandId, state, delivered, queued, position.

### Exit codes

- `0` The desk took the turn: delivered, or queued.
- `1` The platform refused (for example your roles, HTTP 403, a project it does not know, HTTP 404, a front desk that is not running, HTTP 409, a full queue, HTTP 429, or no projects daemon to reach the desk, HTTP 503), or cannot be reached.
- `2` Used wrongly (for example no --project, one the platform does not know, or no text), not signed in, or the session ended.

## qits projects desk answer

Show the last answer of the project's front desk session: its text, when it was given, the command and session it came from, and the session's state.

Reads GET /projects/api/projects/{projectId}/front-desk/last-answer. A desk that has not answered yet says so and exits with 0.

```
qits projects desk answer [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects desk answer --project qits
qits projects desk answer --project qits -o json
```

- Takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403), although it changes nothing.
- The last answer is the session's, whatever turn it answered: a prompt of yours or somebody else's.
- -o json prints the service's answer: commandId, sessionId, state, text, at.

### Exit codes

- `0` Done, also when the desk has not answered yet.
- `1` The platform refused (for example your roles, HTTP 403, a project it does not know, HTTP 404, or no projects daemon to reach the desk, HTTP 503), or cannot be reached.
- `2` Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.

## qits projects desk triggers

The messages the project's desk triggers sent its front desk: one row per window, newest first by when it opened.

Reads GET /projects/api/projects/{projectId}/desk-triggers. A window is OPEN (still collecting), OWED (closed, not yet delivered), SENT (typed into the desk, its turn not yet in the desk's transcript), QUEUED (behind a running turn), DELIVERED (the transcript shows its turn, at CONFIRMED), UNDELIVERED (typed and given a lone Enter, never taken: ISSUE names the issue filed for it), FAILED (never to be delivered) or REDUNDANT (nothing left to say).

```
qits projects desk triggers [--limit <n>] [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--limit <n>` | At most this many messages, the newest. 1 to 100. Default: 20. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects desk triggers --project qits
qits projects desk triggers --project qits --limit 50
qits projects desk triggers --project qits -o json
```

- Open to qits:agent as well as a person or admin agent: it reads but does not write.
- --limit is 1 to 100; the service defaults to 20 when it is not given.
- The table shows one row per message: when it opened, its state, how many lines it collected, their sources, how many deliveries were tried, when the desk's daemon accepted it, when the desk's transcript confirmed its turn and the issue an undelivered one raised. -o json prints the service's answer in full, each message's events included.

### Exit codes

- `0` Done, also when there are no messages.
- `1` The platform refused (for example a --limit outside 1..100, HTTP 400, or a project it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.

## qits projects agents

A project's named agents: list shows them, prompt types a turn into one's kept session, answer shows that session's last answer.

A named agent is a kept Claude session in the project's desk container (qits-2154): `desk` is the front desk, `ui-builder` the UI builder's agent. Each runs only when prompted and stops when idle; prompting one starts the desk container when it is stopped.

### Notes

- Every subcommand takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403), list and answer included, although neither writes.

## qits projects agents list

List the project's named agents: their surface, state, session and terminal command id.

Sends GET /projects/api/projects/{projectId}/agents. state is one of STOPPED, STARTING, IDLE, BUSY or FAILED; the desk is listed first.

```
qits projects agents list [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects agents list --project qits
qits projects agents list --project qits -o json
```

- -o json prints the service's answer: agents[].{name,surface,state,sessionId,commandId}.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits projects agents prompt

Type a turn into a named agent's kept session. The words after the options are joined with spaces into the turn's text.

Sends POST /projects/api/projects/{projectId}/agents/{name}/prompt. When the agent's session is idle the turn is typed at once (delivered). While it is busy, the turn waits in the agent's own queue and is typed once it is idle (queued, with its position). When the desk container is stopped, prompting it starts the container; the turn then waits and is delivered once the agent's session first comes up. Either way it prints the command id; `qits projects agents answer` shows what the agent answered.

A named agent is a kept Claude session in the project's desk container (qits-2154): `desk` is the front desk, `ui-builder` the UI builder's agent.

```
qits projects agents prompt [--name <name>] [--output table|json] [--project <project>] [--projects-url <url>] [<text>]
```

| Name | What it does |
|---|---|
| `<text>` | The turn's text (required). The words are joined with spaces. |
| `--name <name>` | The named agent (required): desk, ui-builder, or another the project declares. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects agents prompt --project qits --name ui-builder Pitch a calmer header.
qits projects agents prompt --project qits --name ui-builder -o json Mock the empty state.
```

- Takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403).
- The turn goes to the named agent's own session, beside the desk's; prompting it never disturbs the front desk's session or queue.
- -o json prints the service's answer: commandId, state, delivered, queued, position.

### Exit codes

- `0` The agent took the turn: delivered, queued, or the desk container is starting and the turn waits.
- `1` The platform refused (for example your roles, HTTP 403, a project it does not know, or an agent the project does not name, HTTP 404, a prompt already waiting or the agent not running, HTTP 409, a full inbox, HTTP 429, or no projects daemon to reach the desk container, HTTP 503), or cannot be reached.
- `2` Used wrongly (for example no --project, one the platform does not know, no --name, or no text), not signed in, or the session ended.

## qits projects agents answer

Show a named agent's last answer: its text, when it was given, the command and session it came from, and the session's state.

Sends GET /projects/api/projects/{projectId}/agents/{name}/last-answer. An agent that has not answered yet says so and exits with 0.

```
qits projects agents answer [--name <name>] [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--name <name>` | The named agent (required): desk, ui-builder, or another the project declares. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects agents answer --project qits --name ui-builder
qits projects agents answer --project qits --name ui-builder -o json
```

- Takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403), although it changes nothing.
- The last answer is that agent's own session's, whatever turn it answered: a prompt of yours or somebody else's.
- -o json prints the service's answer: commandId, sessionId, state, text, at.

### Exit codes

- `0` Done, also when the agent has not answered yet.
- `1` The platform refused (for example your roles, HTTP 403, a project it does not know, or an agent the project does not name, HTTP 404, or no projects daemon to reach the desk container, HTTP 503), or cannot be reached.
- `2` Used wrongly (for example no --project, one the platform does not know, or no --name), not signed in, or the session ended.

## qits projects refinements

List a project's open refinement rooms, as the Refinement page does: id, item, label, the room's status and its desk session's status.

Sends GET /projects/api/projects/{id}/refinements. `qits work --entity <item> refinement` acts on one room.

```
qits projects refinements [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects refinements --project qits
qits projects refinements --project qits -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.

## qits projects agent-capabilities

Show what each agent harness can do, as the agent containers last reported it: its version, its models, whether it is signed in, and who reported it when.

Sends GET /projects/api/agent-capabilities.

```
qits projects agent-capabilities [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects agent-capabilities
qits projects agent-capabilities -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits projects agent-sessions

List the agent sessions a project's desk container ran, as the refinement room shows them: each session, the sub-agents it spawned and the sessions forked from it, with the key it ran under (a work item's id, or front-desk), its message count and when it began.

Sends GET /projects/container/{projectId}/agent-sessions, which qits-projects passes on to the project's desk daemon. The table reads the tree depth first; PARENT is the session a fork or a sub-agent came from.

```
qits projects agent-sessions [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects agent-sessions --project qits
qits projects agent-sessions --project qits -o json
```

- -o json prints the daemon's answer: sessions[].{sessionId,firstRecordedAt,forkedFromSessionId,messageCount,newestCommandId,sessionKey,subagents[],children[]}, children holding the forks in the same shape.
- A message count the daemon has not taken yet prints as a dash: it is filled in when the run ends.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.

## qits projects reconcile

Reconcile a project's own configuration: read its wrapper's .config/qits/project.yml again and store any value that moved, and assert its dns record again through the registrar. Prints the dns outcome and its detail.

Sends POST /projects/api/projects/{id}/reconcile. Reading project.yml is best effort and is not in the answer. A failed dns assertion is still exit 0: the outcome says FAILED and why.

The repository rows are not touched here: `qits repositories reconcile` brings them in line with the wrapper, and asks the githost.

```
qits projects reconcile [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits projects reconcile --project qits
qits projects reconcile --project qits -o json
```

- -o json prints the service's answer: {domain, domainDetail}, domain one of REGISTERED, NOT_CONFIGURED (the project stores no dns record) or FAILED.
- A plain agent may not run it: the service answers 403.

### Exit codes

- `0` The reconcile ran; the DOMAIN column says how the dns half went.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --project, or one the platform does not know), not signed in, or the session ended.

## qits repositories

The repositories of one project: list shows them, create stands a new one up, archive retires one, delete removes an archived one (or one with no history) for good, reconcile brings the rows in line with the wrapper. Release requests take a repository's id or name as --repository.

reconcile here is the repository rows alone; the project's own configuration (project.yml) and its dns record are `qits projects reconcile`.

branches, commits, commit-changes, commit-diff and commit-subjects read one repository's git history; each takes the repository as --repository <id or name>.

Every repository read and write (list, create, delete, reconcile, archive, unarchive, restore, the history reads, backup reset, remote-login and every lookup of --repository) asks the githost (qits-githost-goservice). The project itself is still looked up on the projects service.

archive runs safety pre-checks, renames the repository to archived_<name> in the catalog (and its GitHub backup twin, when it has one), opens a wrapper release request to remove the submodule when declared, and with --purge also removes its published packages from qits-artifacts. unarchive strips archived_ and restores it in the catalog without touching the wrapper. restore brings back a repository that is gone from the git host, from its GitHub backup twin, straight into the archive as archived_<name>.

To retire a repository, archive it. delete refuses a repository that has history and is not archived (HTTP 409, archive-first), and on an archived one it destroys the history for good.

remote-login attaches this terminal to a repository's backup-remote sign-in, where git asks for the credentials the project's backups push with.

The backups push to GitHub through qits-egress-goservice with the project's token, the setting QITS_EGRESS_SECRET_PROJECT_<SLUG>_GITHUB_BACKUP. When it is missing or rejected, list prints a prefilled link to GitHub's fine-grained token form for the backup organisation and the qits deployments settings set command that stores it.

loc lists every repository's lines of code per language, as the githost counts them at its main branch's tip.

backup reset makes a repository's backup twin ours when its main shares no history with ours (a forge's seed commit).

A repository's name says the role it plays to a reader, but it decides nothing (owner ruling 2026-11-03): state the kind with create's --archetype, or declare it in the repository's own .config/qits/repository.yml (repository.archetype), which the wrapper reconcile applies. With neither, the repository simply has no archetype yet.

## qits repositories list

List the project's repositories: name, archetype, component and id. --project may come before or after list. Reads GET /githost/api/projects/{id}/repositories.

With --all instead of --project it lists every project's repositories, as the platform's Repositories page does: name, archetype, whether its wrapper declares it, project id and id (GET /githost/api/repository-records).

Archived repositories are hidden unless --archived is given, which includes them alongside live ones and adds an ARCHIVED column to the table.

The githost follows the projects service's rows: a repository made a moment ago shows up within about a minute.

When a repository's last backup says the project's GitHub backup token is missing or rejected (AUTH_REQUIRED, or the egress answering 502 for a secret it does not hold), the table is followed by GitHub's fine-grained token form prefilled for the backup organisation (https://github.com/settings/personal-access-tokens/new?name=qits-backup-<org>&description=...&target_name=<org>&contents=write&administration=write&expires_in=365) and the command that stores it: qits deployments settings set --application qits-egress-goservice --environment dev --key QITS_EGRESS_SECRET_PROJECT_<SLUG>_GITHUB_BACKUP --secret. Select All repositories on the form, and redeploy qits-egress-goservice after storing the token.

```
qits repositories list [--all] [--archived] [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--all` | Every project's repositories, not one project's. |
| `--archived` | Include archived repositories alongside live ones. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits repositories --project qits list
qits repositories list --project qits --archived
qits repositories list --project qits -o json
qits repositories list --all
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories create

Create a repository in the project: a blank one on the platform's git host, seeded with the repository template, and mounted in the project's wrapper.

The NAME says what kind of component it is to a reader; it decides nothing. State the kind with --archetype, or leave it to the repository's own .config/qits/repository.yml (repository.archetype), which a wrapper reconcile applies. With neither, the repository has no archetype until one is declared. Name the repository <component>[-<modifier>]-<role> all the same, so a reader still sees the role.

--component places the wrapper entry at components/<component>/<name>. Without it the wrapper's own layout decides.

```
qits repositories create [--archetype <archetype>] [--component <component>] [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] <name>
```

| Name | What it does |
|---|---|
| `<name>` | The repository's name. Its role suffix tells a reader what kind of component it is, but decides nothing: state the kind with --archetype. It is also what ../<name>.git resolves to. |
| `--archetype <archetype>` | The kind of component this is: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or IMAGE, any case. Default: none: the repository has no archetype until this, or its .config/qits/repository.yml, declares one. |
| `--component <component>` | The technical component to mount the entry under: components/<component>/<name>. Default: the wrapper's own layout decides. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits repositories --project qits create qits-docs-app --component qits-docs --archetype app
qits repositories create qits-payments-service --project qits --component qits-payments --archetype service
qits repositories --project qits create qits-docs-app -o json
```

- --archetype: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or IMAGE, any case. Anything else is left for the service to refuse.
- Creating a repository needs the role qits:admin or qits:agent.
- The command prints what the service answered: the name, the archetype (if any was declared), the component, the id, and the wrapper path the entry was written at.

### Exit codes

- `0` The repository exists and the wrapper names it.
- `1` The platform refused (the message names the status and what to do next), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories delete

Delete a repository for good: its row and its bare repository on the platform's git host. Its history is destroyed and cannot be brought back from the git host.

Delete is not how a repository is retired. To retire a repository, archive it (`qits repositories archive`): its history stays, and unarchive brings it back.

The githost deletes only an archived repository or one with no history. A repository that has history and is not archived is refused (HTTP 409, archive-first), and so is one the wrapper still declares (HTTP 409, still-declared); the service's own sentence is printed. Deleting an archived repository destroys its history for good.

Sends DELETE /githost/api/repositories/{id}.

```
qits repositories delete [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits delete --repository archived_qits-old-service
```

- Needs qits:admin; anybody else gets HTTP 403.

### Exit codes

- `0` The repository is gone.
- `1` The platform refused (for example your roles, HTTP 403, a repository it does not know, HTTP 404, one with history that is not archived, HTTP 409 archive-first, or one the wrapper still declares, HTTP 409 still-declared), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories reconcile

Bring the project's repository rows in line with what its wrapper declares on main, as the Repositories page's Reconcile does: an entry with no row gets one, a row's archetype and component follow the repository's own declaration.

Sends POST /githost/api/projects/{id}/repositories/reconcile and prints each wrapper entry with what was done to it.

It asks the githost and touches only the repository rows. The project's own configuration (project.yml) and its dns record are `qits projects reconcile`, which asks the projects service.

```
qits repositories reconcile [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits repositories --project qits reconcile
qits repositories reconcile --project qits -o json
```

### Exit codes

- `0` The rows follow the wrapper.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories archive

Archive a repository in the catalog: rename it to archived_<name> and hide it from default lists.

Runs safety pre-checks first: wrapper and agent-config repositories cannot be archived, no active deployments, active CI runs, open release requests or live pact or artifact-pin dependents may exist, and archived_<name> must be free. When checks pass, renames any GitHub backup twin to archived_<name>, atomically marks the repository archived and renames it to archived_<name> in the catalog, and opens a wrapper release request on archive/<name> to remove the submodule entry when declared.

Published packages are kept by default. Pass --purge to also purge the repository's published packages from qits-artifacts (irreversible).

Idempotent (outcome unchanged) when already archived and --purge is not set.

POST /githost/api/repositories/{id}/archive.

```
qits repositories archive [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--purge] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--purge` | Also purge the repository's published packages from qits-artifacts (irreversible). Packages are kept by default. |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits archive --repository qits-ci-service
qits repositories --project qits archive --repository qits-ci-service --purge
```

- Needs qits:admin, qits:admin-agent, qits:desk-admin, or qits:desk bound to its own project; qits:agent alone is refused (HTTP 403).

### Exit codes

- `0` The repository is archived (outcome archived) or was already archived (outcome unchanged).
- `1` The platform refused (for example a safety pre-check blocker such as active deployments, active CI runs, open release requests, live dependents, target name taken, or --purge on an already-archived repository, HTTP 409), or cannot be reached (HTTP 502 or 503).
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories unarchive

Take a repository out of the archive: strip the archived_ prefix, rename any GitHub backup twin back, and restore it in the catalog so it appears in default lists again.

Does not modify the project wrapper; re-add the submodule there if needed. Idempotent (outcome unchanged) when the repository is not archived.

POST /githost/api/repositories/{id}/unarchive.

```
qits repositories unarchive [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits unarchive --repository archived_qits-ci-service
```

- Needs qits:admin, qits:admin-agent, qits:desk-admin, or qits:desk bound to its own project; qits:agent alone is refused (HTTP 403).

### Exit codes

- `0` The repository is active again (outcome unarchived) or was already active (outcome unchanged).
- `1` The platform refused (for example the restored name is invalid or already taken, HTTP 409), or cannot be reached (HTTP 502).
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories restore

Bring back a repository that is gone from the platform's git host, from its GitHub backup twin, straight into the archive: the repository comes back as archived_<name>, archived in the catalog, and its twin is renamed to archived_<name>.

--name is the repository's original name, without archived_. Without --url the githost finds the twin by that name; --url names the twin when it lives elsewhere. Take it out of the archive afterwards with unarchive, if it is to live again.

A live repository with that name is refused (HTTP 409, still-present): archive that one instead. A name with no twin is refused (HTTP 404, no-twin). Restoring again answers the archived_<name> repository already there.

POST /githost/api/projects/{id}/repositories/restore.

```
qits repositories restore [--archetype <archetype>] [--component <component>] [--githost-url <url>] [--name <name>] [--output table|json] [--project <project>] [--projects-url <url>] [--url <url>]
```

| Name | What it does |
|---|---|
| `--archetype <archetype>` | The kind of component it is: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or IMAGE, any case. Default: none. |
| `--component <component>` | The technical component the repository belongs to. Default: none. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--name <name>` | The repository's original name (required), without archived_. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--url <url>` | The backup twin's url. Default: the githost finds the twin by --name. |

### Examples

```
qits repositories --project qits restore --name qits-maintenance-service
qits repositories --project qits restore --name qits-old-service --url https://github.com/example-org/qits-old-service.git --component qits-old --archetype service
```

- Needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent alone is refused (HTTP 403).

### Exit codes

- `0` The repository is restored into the archive, or was already restored.
- `1` The platform refused (for example your roles, HTTP 403, no backup twin, HTTP 404 no-twin, a live repository with that name, HTTP 409 still-present, or a refused --url, HTTP 400), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories branches

List a repository's branches: each with its parent, how far it is ahead of and behind that parent, and whether it can be cleaned up (fully merged, nothing depends on it).

Reads GET /githost/api/repositories/{id}/branches. CLEANUP shows - for every branch until the githost asks qits-workspaces what holds a branch.

```
qits repositories branches [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits branches --repository qits-ci-service
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories commits

List the commits on a branch that are not on its parent, newest first, each with the files it changed.

Reads GET /githost/api/repositories/{id}/commits?branch=<branch>. The table shows hash, date, author, file count and subject; -o json adds the full message, the files and the parents. The githost sends at most 1000 commits, and says so on stderr when it cut the list.

```
qits repositories commits [--branch <branch>] [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--branch <branch>` | The branch whose commits to list (required). |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits commits --repository qits-ci-service --branch ticket/x
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories commit-changes

List the files one commit changed against its first parent, or against --parent: path, old path for a rename, and change type.

Reads GET /githost/api/repositories/{id}/commits/{hash}/changes. Use commit-diff for one file's diff. The githost sends at most 2000 files, and says so on stderr when it cut the list.

```
qits repositories commit-changes [--commit <hash>] [--githost-url <url>] [--output table|json] [--parent <hash>] [--project <project>] [--projects-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--commit <hash>` | The commit (required): its full or short hash. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--parent <hash>` | The commit to compare against. Default: the commit's first parent. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits commit-changes --repository qits-ci-service --commit 1a2b3c4
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories commit-diff

Print the unified diff of one file in one commit, against the same base as commit-changes. A binary file or a pure rename has an empty diff.

Reads GET /githost/api/repositories/{id}/commits/{hash}/diff?path=<path>. A diff over 1 MiB comes without its text, and a line on stderr says so.

```
qits repositories commit-diff [--commit <hash>] [--githost-url <url>] [--output table|json] [--parent <hash>] [--path <path>] [--project <project>] [--projects-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--commit <hash>` | The commit (required): its full or short hash. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--parent <hash>` | The commit to compare against. Default: the commit's first parent. |
| `--path <path>` | The file (required): its path in the repository. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits commit-diff --repository qits-ci-service --commit 1a2b3c4 --path README.md
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories commit-subjects

Count how many of a branch's newest commits fit one of qits-githost's accepted commit-message variants, and list the ones that fit none of them.

The variants: MERGE (any merge commit), BUMP (bump(<group>): N dependencies), RELEASE (release(<version>): ...), PLATFORM (chore(platform): ...), and SUBJECT (term(<project>-<n>[, <project>-<n>]): message, for example feat(qits-1337): add the export). qits-githost refuses a new commit that fits none of them, on every repository; a commit made before the rule took effect may still show as non-complying.

Reads GET /githost/api/repositories/{id}/commit-subjects.

```
qits repositories commit-subjects [--branch <branch>] [--githost-url <url>] [--limit <n>] [--output table|json] [--project <project>] [--projects-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--branch <branch>` | The branch to read. Default: the repository's main branch. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--limit <n>` | How many of the newest commits to read. Default 100, at most 1000. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits commit-subjects --repository qits-ci-service
qits repositories --project qits commit-subjects --repository qits-ci-service --branch ticket/x --limit 20
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories remote-login

Attach this terminal to a repository's backup-remote sign-in: the server runs an interactive git push to the backup remote, and git's username and password prompts come here. What you answer fills the credential store every backup of the project pushes with, so one sign-in fixes every repository whose last backup says AUTH_REQUIRED.

Without --repository it is the project repository (the one whose .gitmodules names the others), as the project page's Backups panel uses: what the sign-in authenticates is the host, not the repository. The repository needs a backup remote.

Ctrl-] detaches; the sign-in waits about a minute for you to attach again (run the same command), and the server replays what the terminal held. Every other key goes to git. A dropped connection attaches again after 0.5, 1, 2, 4 and 4 s.

When the sign-in ends (git exits, or the server refuses in the terminal, for example because a push is already running), it asks for every backup of the project to run again (POST /githost/api/projects/{id}/repositories/backup-sync), waits 3 s and prints each repository's last backup as the githost's repository list holds it. The pushes run in the background, so a result still says AUTH_REQUIRED until its push has run: ask again with `qits repositories list -o json`.

With stdin not a terminal it only streams what the terminal prints: nothing is typed.

WS /githost/api/repositories/{id}/remote-login. Needs qits:admin or qits:admin-agent; qits:agent alone is refused, and so is qits:desk-admin: the socket runs an interactive push to the forge, and the delivery desk never pushes (epic qits-1621).

```
qits repositories remote-login [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository whose backup remote to sign in to: its id or name. Default: the project repository. |

### Examples

```
qits repositories remote-login --project qits
qits repositories remote-login --project qits --repository qits-ci-service
```

- git asks for a username and a password: give a scoped personal access token, not the account's password. Nothing is echoed at the password prompt.
- Not an MCP tool: it needs a terminal and runs until the sign-in ends.

### Exit codes

- `0` The sign-in ended and the backups were asked to run again, you detached (Ctrl-]), or it was stopped (SIGINT, SIGTERM). A 0 does not say the sign-in worked: the backups say that.
- `1` The platform refused (the socket or the backups), the repository has no backup remote, or the connection dropped and five attempts to attach again failed.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories backup

A repository's backup twin, the copy on the forge the project's backups push to: reset makes the twin's main ours when it shares no history with ours (a forge's seed commit).

## qits repositories backup reset

Reset a repository's backup twin whose main shares no history with ours, such as a forge's seed commit (a README the forge created): ordinary backups are refused on such a twin, and this makes its main ours.

The service probes the twin's main and decides. A twin with no main, at ours or behind ours is fast-forwarded, with no force (kind FAST_FORWARD). A twin whose main shares no commit with ours has its main replaced by ours (kind UNRELATED_RESET); only main is ever forced. A twin that is ahead of ours or diverged from a common base holds work the platform does not have: it is refused (HTTP 409, naming both shas) and nothing is pushed.

The reset is recorded with who decided it and --reason.

POST /githost/api/repositories/{id}/backup-reset.

```
qits repositories backup reset [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--reason <text>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--reason <text>` | Why the twin's main may be replaced (required). It is recorded with the reset. |
| `--repository <repository>` | The repository (required): its id or name. |

### Examples

```
qits repositories --project qits backup reset --repository qits-ci-service --reason "The forge seeded the twin with a README commit."
qits repositories backup reset --project qits --repository qits-ci-service --reason "Seed commit" -o json
```

- Only a person (qits:admin, signed in as a person) or the project's own delivery desk may reset a twin: the decision is that the forge's copy of main may be discarded. Agents, CI and another project's desk are refused (HTTP 403).
- The table prints the repository, the kind, the twin's main before and after, who decided and the reason. -o json prints the service's answer.

### Exit codes

- `0` The twin's main is ours now: fast-forwarded, or reset from unrelated history.
- `1` The platform refused (for example your roles, HTTP 403, a repository it does not know, HTTP 404, or a twin that is ahead, diverged, moved meanwhile or missing, HTTP 409), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits repositories loc

List the lines of code of every repository at its main branch's tip, one row per repository and language: the language, its category (CODE, DATA, DOCS ...), and its lines in main sources and in tests. A repository not counted yet has one row with no language.

STATUS is COUNTED, STALE (counted at an older commit; a new count is on its way) or PENDING (not counted yet). Reads GET /githost/api/loc, and GET /githost/api/repository-records for the repositories' names.

```
qits repositories loc [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits repositories loc
qits repositories loc -o json
```

- Lists every project's repositories; it takes no --project.
- -o json is the githost's answer as it came, by repository id.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits work

Work items of every archetype - epics, tickets, features, tasks and issues - and their comment threads. list shows a project's items, details shows one with its comments and children, create files one, update edits its fields, replace writes its whole state, transition reshapes it into another archetype, status moves it along its lifecycle, block and unblock flag that its phase cannot go on, delete removes it, dispatch puts an agent on it, and comment writes to its thread.

An epic's or a ticket's dossier (dossier), its refinement room itself (refinement: open, show, discard) and the HTML designs of a refinement (design) are here too.

An item can need other items: "needs" names each one and the status it must reach, such as qits-1897 at VERIFIED. An item whose needs are not all met is not dispatched from REFINED or READY_FOR_DEV. create and update write the whole list, like tags.

A write reads its payload, a JSON document, on stdin. With nothing on stdin (a terminal, or empty) it sends nothing and prints its usage and the payload's JSON schema instead, served by the service for that archetype.

Every archetype has a lifecycle: REPORTED, REFINED, READY_FOR_DEV, IMPLEMENTING, IMPLEMENTED, VERIFYING, VERIFIED, DONE, and DROPPED for work a decision was taken not to do, with an outcome saying why (status names them). Features and tasks walk the same nine words as epics and tickets. A SKIP transition lets READY_FOR_DEV move straight to IMPLEMENTED, bypassing IMPLEMENTING, and IMPLEMENTED move straight to VERIFIED, bypassing VERIFYING. IMPLEMENTING only moves forward or drops; it never moves back. REFINED to READY_FOR_DEV needs a person - a person's own `qits` CLI sign-in, or the browser; an agent credential is refused. `status` names the moves open from where an item stands.

### Notes

- --entity, --output and --projects-url may come before or after the command.
- --entity is the item's qualified id (qits-100) or its id, sent to the service as it is; the service resolves either. So is every id inside a payload (parent, membership.parent, supersededBy, and needs[].item, as in {"needs":[{"item":"qits-90","status":"VERIFIED"}]}).
- Reading takes qits:admin or qits:agent; so does writing, except an epic's status move, which takes qits:admin. An agent writes only in its own project.
- REFINED to READY_FOR_DEV takes a person signed in with their own `qits` CLI or the browser; an agent credential is refused (HTTP 409, or HTTP 403 for an epic).
- An issue is one thing the delivery desk cannot resolve. Only the desk creates one; a person resolves it (see create and status). Open ones: qits work list --project <project> --archetype ISSUE --status OPEN. Comment with qits work comment create.

## qits work list

A project's work items, every archetype, in the service's order: id (qualified), archetype, status, title and when it last changed. BLOCKED appears when a ticket is: yes for an explicit block, waiting when the only reason is an agent session sitting idle, and - when it is not blocked. NEEDS appears when some item needs another item that is not at its status yet, naming each as <id>@<status> (qits-1897@VERIFIED), and - for an item whose needs are all met. TAGS appears when some item carries one, as its display text (RESERVED_FOR_HUMAN shows as reserved for human), and - for an item with none. ASSIGNEE appears when some item has one, and - for an item with none. A DROPPED item shows its outcome beside the status: DROPPED (DUPLICATE).

Each filter narrows the list; without one it shows everything.

A project's long-running agent finds its work with --unassigned --by-priority (what it could take next, in the backlog order) and --assigned-to-me (what it holds). Both may leave out --project: --assigned-to-me always, --unassigned when GET /workspaces/api/agents/me knows the caller; the project is then the agent's own.

```
qits work list [--archetype <archetype>] [--assigned-to-me] [--assignee <text>] [--by-priority] [--entity <entity>] [--limit <n>] [--outcome <outcome>] [--output table|json] [--parent <entity>] [--project <project>] [--projects-url <url>] [--status <status>] [--tag <tag>] [--unassigned] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `--archetype <archetype>` | Only items of this archetype: EPIC, TICKET, FEATURE, TASK or ISSUE. |
| `--assigned-to-me` | Only the items you hold: assigned to your name and not yet at an end. For a project's long-running agent: the name and the default project come from GET /workspaces/api/agents/me. Not with --assignee or --unassigned. |
| `--assignee <text>` | Only items assigned to this name, such as a project's long-running agent's (developer). Not with --unassigned or --assigned-to-me. |
| `--by-priority` | The backlog order: bugs first, then priority (highest first), then oldest. |
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `--limit <n>` | At most this many items, 1 to 200. |
| `--outcome <outcome>` | Only DROPPED items dropped with this outcome: DUPLICATE, RESOLVED_ELSEWHERE, SUPERSEDED, OBSOLETE, INVALID or WONT_DO. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--parent <entity>` | Only the children of this item: its id or its qualified id. |
| `--project <project>` | The project: its id or its slug. Required, except with --assigned-to-me, and with --unassigned for a project's long-running agent: then the agent's own project. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--status <status>` | Only items in this status, such as REFINED or OPEN. |
| `--tag <tag>` | Only items carrying this tag: reserved-for-human (RESERVED_FOR_HUMAN). |
| `--unassigned` | Only work you could take: an unassigned epic or ticket in a status an agent can move, not blocked, not reserved for a human, every need met. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces, which --assigned-to-me and --unassigned ask who the caller is. Default: QITS_WORKSPACES_URL, else the session's idp address with `idp` swapped for `workspaces`. |

### Examples

```
qits work list --project qits
qits work list --project qits --archetype epic --status REFINED
qits work list --project qits --parent qits-120 -o json
qits work list --project qits --status DROPPED --outcome duplicate
qits work list --project qits --tag reserved-for-human
qits work list --project qits --assignee developer
qits work list --unassigned --by-priority --limit 10
qits work list --assigned-to-me
```

- --archetype, --status and --outcome are case-insensitive. --parent lists the children of one item. --tag takes the tag's display form (reserved-for-human) or its enum name (RESERVED_FOR_HUMAN), either case.
- --assigned-to-me asks GET /workspaces/api/agents/me for the agent's name and project, then lists the items assigned to that name that are not at an end. It is for a project's long-running agent; any other caller gets exit 2.
- --assigned-to-me, --assignee and --unassigned exclude each other.

### Exit codes

- `0` Done.
- `1` The platform refused (for example an unknown archetype or status, HTTP 400, or a project it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --project, two filters that exclude each other, a --limit outside 1..200, or --assigned-to-me for a caller that is no project's long-running agent), not signed in, or the session ended.

## qits work details

One work item: its fields, its description, its comment thread, its children, and what it closes: the items naming it as their supersededBy (dropped as its duplicate, resolved by it, or superseded by it). A DROPPED item shows its outcome beside the status, and its supersededBy as duplicate of, resolved by or superseded by. needs names, one a line, each item it needs that is not at its status yet, with where that item stands now (qits-1897 at VERIFIED (now REFINED)), and needs met the ones that are.

```
qits work details [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 details
qits work details --entity 45a14f8e-f550-45bb-a117-6b34d8c472e3 -o json
```

- -o json prints one object: the item as the service answers it, its comments, its children and supersedes, the items it closes. Control characters are written as escapes.

### Exit codes

- `0` Done.
- `1` The platform refused (for example an item it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work create

File a new work item of an archetype.

Reads the payload, a JSON object, on stdin, sets its "archetype" from --archetype, and sends it to POST /projects/api/work. A root item names its "project" (id or slug), a child its "parent" (qualified id or id). The item starts REPORTED if its archetype has a lifecycle, and an issue OPEN. The command prints the new item, its qualified id first.

With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the payload's JSON schema, served by the service at GET /projects/api/work/archetypes/{archetype}/schemas/create, and exits with 0.

```
qits work create [--archetype <archetype>] [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--archetype <archetype>` | The new item's archetype (required): EPIC, TICKET, FEATURE, TASK or ISSUE. Case-insensitive. |
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work create --archetype ticket </dev/null
echo '{"project":"qits","title":"The log view stops at 64 KiB","ticketType":"BUG","impetus":"A long run's log is cut."}' | qits work create --archetype ticket
jq -n --rawfile d plan.md '{parent:"qits-120",title:"Retry",description:$d}' | qits work create --archetype feature -o json
```

```
echo '{"project":"qits","title":"CI retry refused","description":"qits-ci refuses the retry. A person must lift the lease."}' | qits work create --archetype issue
```

- The first one prints the schema: nothing is sent.
- An issue takes qits:desk or qits:desk-admin; everyone else, qits:admin included, is answered HTTP 403. Its description holds at most 280 characters (HTTP 400). It may name one related item in "relatedTo" (qualified id or id).

### Exit codes

- `0` The item is filed, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a payload it does not take, HTTP 400, your roles or another project, HTTP 403, or an archetype it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --archetype, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work update

Edit a work item's fields.

Reads a JSON merge patch on stdin and sends it unchanged to PATCH /projects/api/work/{entity} as application/merge-patch+json: a property left out stays as it is, null clears it. Status and archetype are not edited here; see status and transition.

With nothing on stdin (a terminal, or empty) it sends nothing, looks the item up for its archetype, prints this usage and the patch's JSON schema for that archetype, served by the service at GET /projects/api/work/archetypes/{archetype}/schemas/update, and exits with 0.

```
qits work update [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 update </dev/null
echo '{"title":"The log view stops at 64 KiB"}' | qits work --entity qits-100 update
echo '{"assignee":null}' | qits work update --entity qits-100 -o json
echo '{"needs":[{"item":"qits-90","status":"VERIFIED"}]}' | qits work --entity qits-100 update
```

- needs is the whole list: it replaces what the item needed, and [] or null clears it.

### Exit codes

- `0` The item is edited, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a patch it does not take, HTTP 400, your roles or another project, HTTP 403, or an item it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity, or a patch that is not a JSON object), not signed in, or the session ended.

## qits work replace

Write a work item's whole state, as the work item page's Reshape does.

Reads the item's full state, a JSON object with its archetype, on stdin and sends it unchanged to PUT /projects/api/work/{entity}. A property left out is cleared, so read the item with details -o json first and send it back changed. The archetype in the body may differ from the item's: that reshapes it.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi) with the required fields named, and exits with 0. For a few fields, use update.

```
qits work replace [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 replace </dev/null
jq '.title = "The log view stops at 64 KiB"' item.json | qits work --entity qits-100 replace
```

### Exit codes

- `0` The item is written, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a state it does not take, HTTP 400, your roles or another project, HTTP 403, or an item it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work transition

Reshape a work item into another archetype (a ticket into an epic, a feature into a task, ...), keeping its id, its number and its thread.

The door is full-state: what the request leaves out is cleared. So the command starts from the item as it stands (title, description, status, outcome, ticketType, impetus, assignee, supersededBy, repositoryId, implementingAt, implementedAt, and membership {parent, position} if it has a parent), merges the JSON object on stdin over it as a merge patch (null clears), sets "archetype", and drops every property the target archetype's schema has no slot for, naming them on stderr. It sends the result to POST /projects/api/work/transition, keyed by --entity as it was given.

With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the target's JSON schema, served at GET /projects/api/work/archetypes/{archetype}/schemas/transition, names the required properties the item does not carry yet and the ones that would be dropped, and exits with 0.

With --map it restates several items at once: the payload is the whole request, {"<entity>": <full state>, ...}, sent unchanged. Each key is a qualified id or an id, and each state names its "archetype" and every property the item is to keep, because a property left out is cleared. The service judges the map as one post-state and writes all of it or nothing, so a move with no legal order (a feature becomes an epic while its tasks become features under it) is one call. Nothing is created or deleted: every id must already exist. A status change to or from READY_FOR_DEV, or into started work or REFINED, is refused here; use status. --map takes no --entity and no --archetype.

```
qits work transition [--archetype <archetype>] [--entity <entity>] [--map] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--archetype <archetype>` | The archetype to turn the item into (required without --map): EPIC, TICKET, FEATURE or TASK. Case-insensitive. |
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `--map` | Send the payload as it is: a map of entity to full state, for several items at once. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 transition --archetype epic </dev/null
echo '{}' | qits work --entity qits-100 transition --archetype epic
echo '{"membership":{"parent":"qits-120"}}' | qits work --entity qits-100 transition --archetype feature
jq -n '{"qits-101":{archetype:"EPIC",title:"Export",status:"REPORTED"},"qits-102":{archetype:"FEATURE",title:"CSV",status:"REPORTED",membership:{parent:"qits-101"}}}' | qits work transition --map
```

- {} carries the item over as it stands. membership.parent and supersededBy take a qualified id or an id. needs is no part of this door, as tags are not: write it with update, as in echo '{"needs":[{"item":"qits-90","status":"VERIFIED"}]}' | qits work --entity qits-100 update.
- --map with nothing on stdin prints the request's schema from the service's OpenAPI document.

### Exit codes

- `0` The items are reshaped, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a state it does not take, HTTP 400, your roles or another project, HTTP 403, an item or archetype it does not know, HTTP 404, or a conflict, HTTP 409), or cannot be reached.
- `2` Used wrongly (for example no --entity or --archetype, --map with either, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work status

Move a work item along its lifecycle: REPORTED, REFINED, READY_FOR_DEV, IMPLEMENTING, IMPLEMENTED, VERIFYING, VERIFIED, DONE, or DROPPED. Epics, tickets, features and tasks walk it by hand. A SKIP transition lets READY_FOR_DEV move straight to IMPLEMENTED, bypassing IMPLEMENTING, and IMPLEMENTED move straight to VERIFIED, bypassing VERIFYING. IMPLEMENTING only moves forward or drops; it never moves back. REFINED to READY_FOR_DEV needs a person - a person's own `qits` CLI sign-in, or the browser; an agent credential is refused.

Reads {"target":"<STATUS>"} on stdin and sends it unchanged to POST /projects/api/work/{entity}/status. The service refuses a move its lifecycle does not allow (HTTP 409).

A move into DROPPED says why in "outcome": DUPLICATE (another item asks for the same thing), RESOLVED_ELSEWHERE (another item's change already resolved it), SUPERSEDED (a successor replaced it), OBSOLETE (the subject went away by itself), INVALID (it never was a problem) or WONT_DO (a decision was taken not to do it; scratch and probe items too). The first three name that other item in "supersededBy" (qualified id or id); the last three take none; any other move takes neither. Each breach is HTTP 400. Do not drop an item merely because it is hard or stale: block it instead. DROPPED moves back only to REPORTED, which clears both.

With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the payload's schema, whose target enum is the moves open from the item's current status as the service's archetype registry (GET /projects/api/work/archetypes) states them, and exits with 0.

An issue has its own lifecycle: OPEN, then RESOLVED or OBSOLETE, and both are final. A person (qits:admin, signed in) moves it to RESOLVED with the answer in an optional "reason"; the delivery desk does too, with a one-line "reason" saying why: answered, or made redundant by other work (HTTP 400 without one). Anyone else gets HTTP 403. The delivery desk or a person moves it to OBSOLETE, with a one-line "reason" (HTTP 400 without one). The reason lands on its thread. An issue is never dispatched and is not reshaped by transition.

An epic or a feature whose children are all DONE or DROPPED can be closed straight to DONE by a person or the delivery desk (a CLOSE move).

```
qits work status [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 status </dev/null
echo '{"target":"REFINED"}' | qits work --entity qits-100 status
echo '{"target":"DROPPED","outcome":"DUPLICATE","supersededBy":"qits-90"}' | qits work --entity qits-100 status
echo '{"target":"DROPPED","outcome":"OBSOLETE"}' | qits work --entity qits-100 status
echo '{"target":"RESOLVED","reason":"Lease lifted."}' | qits work --entity qits-100 status
echo '{"target":"OBSOLETE","reason":"The lease ended."}' | qits work --entity qits-100 status
```

- An epic's status move takes qits:admin; an agent is answered HTTP 403.
- REFINED to READY_FOR_DEV takes a person signed in with their own `qits` CLI or the browser; an agent credential is refused (HTTP 409, or HTTP 403 for an epic).

### Exit codes

- `0` The item moved, or nothing was put in and the legal targets are printed.
- `1` The platform refused (for example a drop without its outcome or reference, HTTP 400, a move the lifecycle does not allow, HTTP 409, your roles or another project, HTTP 403, or an item it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity, an item on a service whose registry has not yet given its archetype a lifecycle, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work block

Block a ticket or an epic: say that the phase its status started cannot go on, and why. Use it when you stop and cannot take the work further.

Sends {"blocked":true,"reason":"..."} to POST /projects/api/work/{entity}/blocked. The status does not move: it is the phase to resume, and the next status move clears the block. The reason lands on the item's comment thread, so write what is in the way concretely enough for somebody else to act on it.

```
qits work block [--entity <entity>] [--output table|json] [--projects-url <url>] [--reason <text>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--reason <text>` | What is in the way (required). It lands on the item's thread. |

### Examples

```
qits work --entity qits-100 block --reason 'The database team must confirm the new limit.'
```

- A feature or a task runs no phase of its own: block its epic. An item that is VERIFIED, DONE or DROPPED cannot be blocked (HTTP 409).

### Exit codes

- `0` The item is blocked.
- `1` The platform refused (for example a feature, a task or a status that starts no phase, HTTP 409, your roles or another project, HTTP 403, or an item it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity or no --reason), not signed in, or the session ended.

## qits work unblock

Unblock a ticket or an epic: say that what was in the way is gone and its phase can go on. Do it as soon as you know, whoever blocked it.

Sends {"blocked":false} to POST /projects/api/work/{entity}/blocked, with the reason when one is given. No status moves.

```
qits work unblock [--entity <entity>] [--output table|json] [--projects-url <url>] [--reason <text>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--reason <text>` | Why it can go on again. Optional. |

### Examples

```
qits work --entity qits-100 unblock
qits work --entity qits-100 unblock --reason 'The limit is confirmed.' -o json
```

### Exit codes

- `0` The item is unblocked.
- `1` The platform refused (for example your roles or another project, HTTP 403, or an item it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work delete

Delete a work item, its children and their comment threads. The audit log keeps them.

Sends DELETE /projects/api/work/{entity}. An agent may delete a feature or a task of its own project while the epic is REPORTED; deleting an epic or a ticket takes qits:admin.

```
qits work delete [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-104 delete
```

### Exit codes

- `0` The item is gone.
- `1` The platform refused (for example an epic or a ticket for an agent, or another project, HTTP 403, an item it does not know, HTTP 404, or an epic past REPORTED, HTTP 409), or cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work dispatch

Put an agent on an epic or a ticket: the Dispatch and Run the next phase buttons of the item's page.

--mode FLOW runs the phase the item's status starts and every phase after it, until a status starts none. --mode PHASE runs that one phase, then stops. A machine at REFINED waits for a person to move it to READY_FOR_DEV, unless the project's delivery desk may start refined items (qits projects delivery shows whether it may).

Sends {"mode":"FLOW"} or {"mode":"PHASE"}, with "rule" when --rule is given, to POST /projects/api/work/{entity}/dispatch, and prints the item, the mode, the phase started, the agent's branch and the assignee.

```
qits work dispatch [--entity <entity>] [--mode <mode>] [--output table|json] [--projects-url <url>] [--rule <rule>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `--mode <mode>` | FLOW (every phase from here on) or PHASE (the next one only); required. Case-insensitive. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--rule <rule>` | The delivery desk's rule the press is made under (backlog-order, start-refined). Optional; the service ignores it for anyone but the desk. |

### Examples

```
qits work --entity qits-100 dispatch --mode flow
qits work dispatch --entity qits-100 --mode PHASE -o json
qits work --entity qits-100 dispatch --mode FLOW --rule backlog-order
```

- Pressing takes qits:admin, or the project's delivery desk, which names the rule it presses under; a plain agent is answered HTTP 403.
- The service refuses a status that starts no phase, a feature or a task, a blocked item, an item at REFINED or READY_FOR_DEV whose needs are not all met, or a project with no wrapper (HTTP 409), and the command prints its sentence as it came.

### Exit codes

- `0` The agent is dispatched.
- `1` The platform refused (for example a mode it does not know, HTTP 400, your roles, HTTP 403, an item it does not know, HTTP 404, or an item no phase can start from, HTTP 409), or cannot be reached.
- `2` Used wrongly (for example no --entity, or a --mode that is neither FLOW nor PHASE), not signed in, or the session ended.

## qits work comment

The comment thread of a work entity: create adds a comment, update edits one, delete removes one.

create and update read a JSON document on stdin and send it as it is. With nothing on stdin they send nothing and print the payload's JSON schema, with its required fields named.

### Notes

- The author is the signed-in caller (an agent's comment is its agent's), and an edit leaves it as it is. Only a comment's author may edit it (HTTP 403 otherwise).
- Deleting a comment takes qits:admin.

## qits work comment create

Add a comment to a work entity's thread.

Reads the payload, a JSON object such as {"body":"..."}, on stdin and sends it unchanged to POST /projects/api/work/{entity}/comments. The body is Markdown. You are its author. The command prints the comment once filed.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi) with the required fields named, and exits with 0.

```
qits work comment create [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
echo '{"body":"I can reproduce it."}' | qits work --entity qits-100 comment create
jq -n --rawfile b note.md '{body: $b}' | qits work comment create --entity qits-100 -o json
qits work --entity qits-100 comment create </dev/null
```

- The last one prints the schema: nothing is sent.
- -o json prints the service's answer; the table prints the comment's id, author and time.

### Exit codes

- `0` The comment is filed, or nothing was put in and the schema is printed.
- `1` The platform refused (for example your roles or another project's entity, HTTP 403, an entity it does not know, HTTP 404, or a payload it does not take, HTTP 400), cannot be reached, or its OpenAPI document does not describe the payload.
- `2` Used wrongly (for example a payload that is not a JSON object, or no --entity), not signed in, or the session ended.

## qits work comment update

Edit a comment on a work entity's thread.

Reads a JSON merge patch, such as {"body":"..."}, on stdin and sends it unchanged to PATCH /projects/api/work/{entity}/comments/{commentId} as application/merge-patch+json. The path names the entity and the comment together, so the service answers a comment that is not on the entity's thread with HTTP 404. The author stays who it was. Only the comment's author may edit it; anybody else gets HTTP 403.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the patch's JSON schema from the service's OpenAPI document (/projects/q/openapi) with the required fields named, and exits with 0.

```
qits work comment update [--comment <comment>] [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--comment <comment>` | The comment to edit (required unless nothing is put in): its id. |
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
echo '{"body":"Fixed in 2026.929.1."}' | qits work --entity qits-100 comment update --comment 8de195f1-631d-420a-893e-7baca2229be4
qits work --entity qits-100 comment update </dev/null
```

- --comment is the comment's full id, as `create` printed it.
- -o json prints the service's answer; the table prints the comment's id, author and time.

### Exit codes

- `0` The comment is edited, or nothing was put in and the schema is printed.
- `1` The platform refused (for example your roles, HTTP 403, an entity it does not know or a comment that is not on its thread, HTTP 404, or a patch it does not take, HTTP 400), cannot be reached, or its OpenAPI document does not describe the patch.
- `2` Used wrongly (for example a patch that is not a JSON object, or no --entity or --comment), not signed in, or the session ended.

## qits work comment delete

Delete a comment from a work entity's thread, as the comment's Delete button does.

Sends DELETE /projects/api/work/{entity}/comments/{commentId}. The path names the entity and the comment together, so the service answers a comment that is not on the entity's thread with HTTP 404.

```
qits work comment delete [--comment <comment>] [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--comment <comment>` | The comment to delete (required): its id. |
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 comment delete --comment 8de195f1-631d-420a-893e-7baca2229be4
```

- Needs qits:admin; anybody else gets HTTP 403.

### Exit codes

- `0` The comment is gone.
- `1` The platform refused (for example your roles, HTTP 403, or an entity it does not know or a comment that is not on its thread, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity or --comment), not signed in, or the session ended.

## qits work dossier

The dossier of an epic or a ticket: Markdown pages in reading order, for what the item's own description cannot hold. list shows the pages, get reads one, put adds or rewrites one, move reorders, delete removes one, and inline puts a sketch or a design into an epic's dossier.

The item's description is the short form: an epic's is the pitch, a ticket's is what refinement concluded. The dossier is what the implementer builds from, a page per part: what changes and how it works, with paths, names, exact values, examples and figures.

### Notes

- --page is a page's slug (as list shows it) or its id.
- Nobody accepts a write: a page is live the moment it lands. An epic's dossier is writable while the epic is REPORTED; a ticket's at every status.
- Reading and writing take qits:admin or qits:agent; an agent writes only in its own project.

## qits work dossier list

List the pages of an epic's or a ticket's dossier in reading order: position, slug, title, version and when it last changed. Read this before you add a page, so the new page does not repeat one that is there.

Reads GET /projects/api/work/{entity}/dossier. -o json includes each page's Markdown body.

```
qits work dossier list [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 dossier list
qits work dossier list --entity qits-100 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example an item it does not know or one with no dossier, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work dossier get

Read one dossier page in full: its title, its Markdown body and its version.

Reads GET /projects/api/work/{entity}/dossier/{page}. Read a page before you rewrite it: put needs the version this answers, and a page is somebody's prose.

```
qits work dossier get [--entity <entity>] [--output table|json] [--page <page>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--page <page>` | The page (required): its slug or its id. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 dossier get --page data-flow
qits work dossier get --entity qits-100 --page data-flow -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example no such item or no such page, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity or no --page), not signed in, or the session ended.

## qits work dossier put

Add a page to an epic's or a ticket's dossier, or rewrite one.

Without --page it adds a page at the end: the payload is {"title":"...","body":"..."}, sent to POST /projects/api/work/{entity}/dossier. The slug is made from the title and never changes.

With --page it rewrites that page: the payload is {"title"?:"...","body"?:"...","version":<n>}, sent to PUT /projects/api/work/{entity}/dossier/{page}. A property left out keeps its value. version is the one get gave you; when somebody wrote to the page after you read it, the service refuses (HTTP 409). Read the page again, fold your change into it and write again; never write without a version.

The body is Markdown. Write what changes and how it works: paths, names, commands, exact values. To show a sketch or a design on an epic's page, get its Markdown line from inline; never write a figure URL by hand. A ticket's dossier has no figures.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0.

```
qits work dossier put [--entity <entity>] [--output table|json] [--page <page>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--page <page>` | The page to rewrite: its slug or its id. Leave it out to add a page. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
jq -n --rawfile b plan.md '{title:"Data flow", body:$b}' | qits work --entity qits-100 dossier put
jq -n --rawfile b plan.md '{body:$b, version:3}' | qits work --entity qits-100 dossier put --page data-flow
qits work --entity qits-100 dossier put --page data-flow </dev/null
```

### Exit codes

- `0` The page is written, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a blank title or no version, HTTP 400, another project, HTTP 403, no such item or page, HTTP 404, or a stale version or an epic past REPORTED, HTTP 409), or cannot be reached.
- `2` Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work dossier move

Move a dossier page to a position in the reading order, counted from 0. The pages between its old and new place shift to close the gap.

Sends {"position":<n>} to POST /projects/api/work/{entity}/dossier/{page}/move. Reading order is the only structure a dossier has: there is no nesting, and a page's own headings are its second level.

```
qits work dossier move [--entity <entity>] [--output table|json] [--page <page>] [--position <n>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--page <page>` | The page to move (required): its slug or its id. |
| `--position <n>` | Where it goes (required), counted from 0. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 dossier move --page data-flow --position 0
```

### Exit codes

- `0` The page is moved.
- `1` The platform refused (for example another project, HTTP 403, no such item or page, HTTP 404, or an epic past REPORTED, HTTP 409), or cannot be reached.
- `2` Used wrongly (for example no --entity, --page or --position), not signed in, or the session ended.

## qits work dossier delete

Delete a dossier page. The pages after it close the gap.

Sends DELETE /projects/api/work/{entity}/dossier/{page}. Deleting somebody's page is not a way to disagree with it: rewrite the part that is wrong, and delete only what you added and no longer mean. On an epic, a figure no other page shows goes with it.

```
qits work dossier delete [--entity <entity>] [--output table|json] [--page <page>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--page <page>` | The page to delete (required): its slug or its id. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 dossier delete --page old-notes
```

### Exit codes

- `0` The page is gone.
- `1` The platform refused (for example another project, HTTP 403, no such item or page, HTTP 404, or an epic past REPORTED, HTTP 409), or cannot be reached.
- `2` Used wrongly (for example no --entity or no --page), not signed in, or the session ended.

## qits work dossier inline

Copy a sketch or a design of an epic's refinement into the epic's dossier, and print the exact Markdown line to paste into a page.

Sends {"sourceId":"...","kind":"IMAGE|DESIGN"} to POST /projects/api/work/{entity}/dossier-assets. IMAGE is a sketch from the refinement's Sketch tab, DESIGN a design (`qits work design list`). The line renders as a picture or as a framed document. The copy keeps rendering after the refinement is gone, and inlining the same figure again gives the same line, not a second copy.

Never write a figure URL by hand: it ends up naming something that does not exist or belongs to another epic, and the page shows it broken.

```
qits work dossier inline [--entity <entity>] [--kind <kind>] [--output table|json] [--projects-url <url>] [--source <id>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `--kind <kind>` | IMAGE for a sketch, DESIGN for a design (required). Case-insensitive. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--source <id>` | The sketch's or the design's id (required). |

### Examples

```
qits work --entity qits-100 dossier inline --source 6f1c0e2a-... --kind design
```

- The table prints the Markdown line alone; -o json prints the figure's id, kind, label and URL too.

### Exit codes

- `0` The figure is in the dossier and its line is printed.
- `1` The platform refused (for example another project, HTTP 403, or an item that is not an epic or no such figure in its refinement, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity, --source or --kind), not signed in, or the session ended.

## qits work refinement

An epic's or a ticket's refinement room: the workspace with its own container and its own refining/<slug> branch where the item's scope is worked out, and where its designs live. open opens the room and brings its container up, show shows it, discard tears it down.

start and stop start and stop the agent session in the room. prompt is the room's unsent prompt (show, save, discard), images the images it carries (list, add, replace, delete).

An item has at most one room, opened only while the item is at REPORTED and never for a feature or a task. The move from REPORTED to REFINED is the gate on the plan; the room stays until it is discarded or the item reaches a final status.

### Notes

- --entity is the epic or the ticket, not the room. The room's own id is in show's ID column.
- show takes qits:admin, qits:admin-agent, qits:desk-admin or qits:agent. open and discard take qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403).
- Every command but open finds the room through GET /projects/api/work/{entity}/refinement first; an item with no room is exit 1.

## qits work refinement open

Open an epic's or a ticket's refinement room and bring its container up, as the Refine button does. An item that already has a room gets that room back, and its container is brought up again: a stopped one is woken, a running one is left running.

Sends POST /projects/api/work/{entity}/refinement, then POST /projects/api/refinements/{id}/ensure-container with the room's id. The container comes up in the background; the technical process it prints narrates that. Shows the room's id, its item, its label and its status, which is PROVISIONING while the container comes up.

```
qits work refinement open [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement open
qits work --entity qits-100 refinement open -o json
```

### Exit codes

- `0` The room is open and its container is coming up.
- `1` The platform refused (for example your roles, HTTP 403, an item it does not know, HTTP 404, an item that cannot be refined now, such as one not at REPORTED, a feature or a task, HTTP 409, or a branch the git host would not cut, HTTP 502), or the platform cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work refinement show

Show an epic's or a ticket's refinement room: its id, its item, its label and its status, such as PROVISIONING, RUNNING or STOPPED. An item with no room says so and exits with 0.

Reads GET /projects/api/work/{entity}/refinement; it never opens a room.

```
qits work refinement show [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement show
qits work --entity qits-100 refinement show -o json
```

### Exit codes

- `0` Done, also when the item has no room.
- `1` The platform refused (for example an item it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work refinement discard

Discard an epic's or a ticket's refinement room. This deletes the room's container, its refining/<slug> branch, and its designs, prompt draft and prompt images with it; none of it can be brought back. The work item itself is untouched, and a later open starts a fresh room.

Reads GET /projects/api/work/{entity}/refinement for the room, then sends POST /projects/api/refinements/{id}/discard.

```
qits work refinement discard [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement discard
qits work --entity qits-100 refinement discard -o json
```

### Exit codes

- `0` The room is discarded.
- `1` The platform refused (for example your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work refinement start

Start the agent session in an epic's or a ticket's refinement room, as the room's Start button does. A session that already runs is kept.

Sends POST /projects/api/refinements/{id}/ensure. Shows the room with its status and its desk status.

```
qits work refinement start [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement start
qits work --entity qits-100 refinement start -o json
```

### Exit codes

- `0` The session is starting or runs.
- `1` The platform refused (for example your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work refinement stop

Stop the agent session in an epic's or a ticket's refinement room, as the room's Stop button does. The room, its branch and its designs stay.

Sends POST /projects/api/refinements/{id}/stop. Shows the room with its status and its desk status.

```
qits work refinement stop [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement stop
```

### Exit codes

- `0` The session is stopped.
- `1` The platform refused (for example your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work refinement prompt

The unsent prompt of an epic's or a ticket's refinement room, kept between visits: show reads it, save writes it, discard removes it.

## qits work refinement prompt show

Show the room's unsent prompt: its version, when it changed, and its content, the editor's document as JSON text.

Sends GET /projects/api/refinements/{id}/prompt-draft.

```
qits work refinement prompt show [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement prompt show
qits work --entity qits-100 refinement prompt show -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work refinement prompt save

Save the room's unsent prompt.

Reads the payload, {"content":"..."} with the editor's document as JSON text, on stdin and sends it unchanged to PUT /projects/api/refinements/{id}/prompt-draft.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0.

```
qits work refinement prompt save [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
echo '{"content":"{\"type\":\"doc\",\"content\":[]}"}' | qits work --entity qits-100 refinement prompt save
qits work --entity qits-100 refinement prompt save </dev/null
```

### Exit codes

- `0` The prompt is saved, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a payload it does not take, HTTP 400, your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work refinement prompt discard

Discard the room's unsent prompt.

Sends DELETE /projects/api/refinements/{id}/prompt-draft.

```
qits work refinement prompt discard [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement prompt discard
```

### Exit codes

- `0` The prompt is gone.
- `1` The platform refused (for example your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work refinement images

The images the unsent prompt of an epic's or a ticket's refinement room carries, pasted or sketched: list shows them, add adds one, replace rewrites one, delete removes one.

## qits work refinement images list

List the room's prompt images: id, label, source (PASTE or SKETCH), type, whether the prompt uses it, and when it was added. -o json carries each image's bytes as base64.

Sends GET /projects/api/refinements/{id}/prompt-attachments.

```
qits work refinement images list [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement images list
qits work --entity qits-100 refinement images list -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work refinement images add

Add an image to the room's prompt.

Reads the payload, {"label":"...","source":"PASTE","dataBase64":"..."}, on stdin and sends it unchanged to POST /projects/api/refinements/{id}/prompt-attachments. source is PASTE or SKETCH; dataBase64 is the image's bytes.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0.

```
qits work refinement images add [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
jq -n --arg d "$(base64 -w0 shot.png)" '{label:"Screenshot", source:"PASTE", dataBase64:$d}' | qits work --entity qits-100 refinement images add
qits work --entity qits-100 refinement images add </dev/null
```

### Exit codes

- `0` The image is added, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a payload it does not take, HTTP 400, your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work refinement images replace

Replace one image of the room's prompt, as a sketch's Save does.

Reads the payload, {"label":"...","source":"SKETCH","dataBase64":"..."}, on stdin and sends it unchanged to PUT /projects/api/refinements/{id}/prompt-attachments/{attachmentId}.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0.

```
qits work refinement images replace [--entity <entity>] [--image <image>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `--image <image>` | The image to replace (required unless nothing is put in): its id. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
jq -n --arg d "$(base64 -w0 flow.png)" '{label:"Data flow", source:"SKETCH", dataBase64:$d}' | qits work --entity qits-100 refinement images replace --image 3f0c...
qits work --entity qits-100 refinement images replace </dev/null
```

### Exit codes

- `0` The image is replaced, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a payload it does not take, HTTP 400, your roles, HTTP 403, or no such item, room or image, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity or --image, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work refinement images delete

Delete one image of the room's prompt.

Sends DELETE /projects/api/refinements/{id}/prompt-attachments/{attachmentId}.

```
qits work refinement images delete [--entity <entity>] [--image <image>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `--image <image>` | The image to delete (required): its id. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 refinement images delete --image 3f0c...
```

### Exit codes

- `0` The image is gone.
- `1` The platform refused (for example your roles, HTTP 403, or no such item, room or image, HTTP 404), the item has no room, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity or --image), not signed in, or the session ended.

## qits work design

The HTML designs of an epic's or a ticket's refinement: the documents a person sees in the Design tab. list shows them, get reads one with its document, put adds or rewrites one, delete removes one.

There is no draft: a design is live the moment it is written, and a person may rename or delete it. The gate on the plan is the item's move from REPORTED to REFINED.

### Notes

- --entity is the epic or the ticket, not the refinement. An item with no open refinement has no designs.
- Reading takes qits:admin or qits:agent. Writing takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403).

## qits work design list

List the designs of an epic's or a ticket's refinement, oldest first, without their documents: id, title, version, size, whether a dossier page shows it, and when it changed.

Reads GET /projects/api/work/{entity}/refinement for the refinement, then GET /projects/api/refinements/{id}/designs. Read a design with get before you rewrite it.

```
qits work design list [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 design list
qits work --entity qits-100 design list -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example an item it does not know, HTTP 404), the item has no open refinement, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits work design get

Read one design in full: its title, its version and the whole HTML document, styles inline and no scripts. Send the same shape back when you rewrite it, with this version.

Reads GET /projects/api/work/{entity}/refinement for the refinement, then GET /projects/api/refinements/{id}/designs/{designId}.

```
qits work design get [--design <design>] [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--design <design>` | The design's id (required). |
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 design get --design 6f1c0e2a-...
qits work --entity qits-100 design get --design 6f1c0e2a-... -o json | jq -r .html
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example no such item or design, HTTP 404), the item has no open refinement, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity or no --design), not signed in, or the session ended.

## qits work design put

Add a design to an epic's or a ticket's refinement, or rewrite one.

Without --design it adds one: the payload is {"title":"...","html":"..."}, sent to POST /projects/api/refinements/{id}/designs. With --design it rewrites that design in place: the payload is {"title":"...","html"?:"...","version":<n>}, sent to PUT /projects/api/refinements/{id}/designs/{designId}; the title is required, and leaving html out only renames it.

html is a COMPLETE HTML document with inline styles and no scripts, the shape get answers. version is the one get gave you. When somebody wrote to the design after you read it, the service refuses (HTTP 409): read it again, fold your change in and write again; never write without a version.

The refinement comes from GET /projects/api/work/{entity}/refinement. With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0.

```
qits work design put [--design <design>] [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--design <design>` | The design to rewrite: its id. Leave it out to add a design. |
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
jq -n --rawfile h board.html '{title:"Board", html:$h}' | qits work --entity qits-100 design put
jq -n --rawfile h board.html '{title:"Board", html:$h, version:2}' | qits work --entity qits-100 design put --design 6f1c0e2a-...
qits work --entity qits-100 design put </dev/null
```

### Exit codes

- `0` The design is written, or nothing was put in and the schema is printed.
- `1` The platform refused (for example no title, html or version, HTTP 400, your roles, HTTP 403, no such item or design, HTTP 404, or a stale version, HTTP 409), the item has no open refinement, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.

## qits work design delete

Delete one design of an epic's or a ticket's refinement, as the Design tab's Delete does. It cannot be brought back.

Reads GET /projects/api/work/{entity}/refinement for the refinement, then sends DELETE /projects/api/refinements/{id}/designs/{designId}.

```
qits work design delete [--design <design>] [--entity <entity>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--design <design>` | The design's id (required). |
| `--entity <entity>` | The work entity: its id or its qualified id (qits-100), passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits work --entity qits-100 design delete --design 6f1c0e2a-...
```

### Exit codes

- `0` The design is gone.
- `1` The platform refused (for example your roles, HTTP 403, or no such item or design, HTTP 404), the item has no open refinement, or the platform cannot be reached.
- `2` Used wrongly (for example no --entity or no --design), not signed in, or the session ended.

## qits ideas

A project's ideas: short, titled notes that an epic or a ticket names as its inspiration ("inspiredBy"). list shows a project's ideas, details shows one with the work it inspired and the ideas it enables, create writes one, update edits it, archive and unarchive hide it from the list and bring it back, rank moves it above or below another, and spawn files an epic or a ticket from it.

An idea is not a work item: it has no lifecycle you move, no comment thread, no children and no delete. Its status is derived from the work naming it: PLANNED (no counted work names it), QUEUED (some does, not all DONE) or DONE (every counted item DONE); DROPPED work is not counted. One idea may name another of its project as "enabledBy".

A write reads its payload, a JSON document, on stdin. With nothing on stdin (a terminal, or empty) it sends nothing and prints its usage and the payload's JSON schema instead, from the service's OpenAPI document.

### Notes

- --entity, --output and --projects-url may come before or after the command.
- --entity is the idea's logical id (<project slug>-i-<n>, such as qits-i-12), as list and create print it, or its UUID.
- Reading takes qits:admin or qits:agent. Writing (create, update, archive, unarchive, rank, spawn) takes the project's delivery desk, in its own project, or an admin.
- An agent does not write ideas: it files a ticket or an epic with qits work create, and asks the desk with an @desk comment to file or link an idea.

## qits ideas list

A project's ideas in rank order: the highest priority first, the unranked after them, and oldest first among equals. Each row is the logical id (such as qits-i-12), status, whether archived, priority (empty when unranked), title and when it last changed. The archived ones are left out unless --archived is given, which adds them beside the rest.

```
qits ideas list [--archived] [--entity <idea>] [--output table|json] [--project <project>] [--projects-url <url>] [--status <status>]
```

| Name | What it does |
|---|---|
| `--archived` | Show the archived ideas too, beside the others. |
| `--entity <idea>` | The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project (required): its id or its slug. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--status <status>` | Only ideas at this status: PLANNED, QUEUED or DONE. |

### Examples

```
qits ideas list --project qits
qits ideas list --project qits --archived --status planned -o json
```

- --status is PLANNED, QUEUED or DONE, case-insensitive.

### Exit codes

- `0` Done.
- `1` The platform refused (for example a status it does not know, HTTP 400, or a project it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --project), not signed in, or the session ended.

## qits ideas details

One idea: its title, status, whether it is archived and why, the idea enabling it, its description, the ideas it enables, and the work it inspired (every work item naming it as inspiredBy, DROPPED ones included, with their status). When the idea enabling it is archived, a hint line says so.

```
qits ideas details [--entity <idea>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <idea>` | The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits ideas details --entity qits-i-12
qits ideas --entity qits-i-12 details -o json
```

- -o json prints the service's answer: the idea with inspired, enables and enabledByIdea. Control characters are written as escapes.

### Exit codes

- `0` Done.
- `1` The platform refused (for example an idea it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits ideas create

Write a new idea of a project.

Reads the payload, a JSON object such as {"project":"qits","title":"..."}, on stdin and sends it unchanged to POST /projects/api/ideas. "project" is the project's id or slug. The title is one line (no line break, at most one '.', fewer than 20 whitespace characters); the description at most 3 paragraphs and 600 characters; "enabledBy" names one idea of the same project that is not itself enabled by another. The idea starts PLANNED. The command prints it, its logical id first.

With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi), and exits with 0.

```
qits ideas create [--entity <idea>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <idea>` | The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits ideas create </dev/null
echo '{"project":"qits","title":"Faster builds"}' | qits ideas create
jq -n --rawfile d idea.md '{project:"qits",title:"Share the build cache",description:$d}' | qits ideas create -o json
```

- The first one prints the schema: nothing is sent.

### Exit codes

- `0` The idea is written, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a title, description or enabledBy breaking its rule, HTTP 400, an agent, or the desk in another project, HTTP 403, or a project it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example a payload that is not a JSON object), not signed in, or the session ended.

## qits ideas update

Edit an idea's title, description, enabledBy or priority.

Reads a JSON merge patch on stdin and sends it unchanged to PATCH /projects/api/ideas/{idea} as application/merge-patch+json: a property left out stays as it is, null clears description, enabledBy or priority. The rules are the create's; a priority is an integer, and an archived or DONE idea takes none (HTTP 409). To move an idea among the others, rank is simpler. The status is derived and the archive has its own commands.

With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the patch's JSON schema from the service's OpenAPI document (/projects/q/openapi), and exits with 0.

```
qits ideas update [--entity <idea>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <idea>` | The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits ideas update </dev/null
echo '{"title":"Share the build cache across runners"}' | qits ideas --entity qits-i-12 update
echo '{"enabledBy":null}' | qits ideas update --entity qits-i-12
```

### Exit codes

- `0` The idea is edited, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a patch it does not take, HTTP 400, an agent, or the desk in another project, HTTP 403, or an idea it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity, or a patch that is not a JSON object), not signed in, or the session ended.

## qits ideas archive

Archive an idea: hide it from the list, and say why. Ideas are never deleted.

Sends {"reason":"..."} to POST /projects/api/ideas/{idea}/archive. Allowed at every status, and the status does not change. Archiving an archived idea states the reason again.

```
qits ideas archive [--entity <idea>] [--output table|json] [--projects-url <url>] [--reason <text>]
```

| Name | What it does |
|---|---|
| `--entity <idea>` | The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--reason <text>` | Why the idea is archived (required). |

### Examples

```
qits ideas --entity qits-i-12 archive --reason 'Folded into the cache epic.'
```

### Exit codes

- `0` The idea is archived.
- `1` The platform refused (for example an agent, or the desk in another project, HTTP 403, or an idea it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity or no --reason), not signed in, or the session ended.

## qits ideas unarchive

Take an idea out of the archive, so the list shows it again.

Sends POST /projects/api/ideas/{idea}/unarchive, which clears the archive and its reason. An idea that is not archived is answered as it is.

```
qits ideas unarchive [--entity <idea>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--entity <idea>` | The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits ideas --entity qits-i-12 unarchive
```

### Exit codes

- `0` The idea is not archived.
- `1` The platform refused (for example an agent, or the desk in another project, HTTP 403, or an idea it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --entity), not signed in, or the session ended.

## qits ideas rank

Move an idea in its project's rank order: directly above or directly below another.

Sends {"above":"<idea>"} or {"below":"<idea>"} to PUT /projects/api/ideas/{idea}/priority, and prints each idea whose priority the move wrote, highest first: its logical id and its new priority. list then answers in the new order.

Only rankable ideas move or anchor a move: not archived and not DONE. Give exactly one of --above and --below.

```
qits ideas rank [--above <idea>] [--below <idea>] [--entity <idea>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--above <idea>` | The idea this one then sits directly above: its logical id or its UUID. |
| `--below <idea>` | The idea this one then sits directly below: its logical id or its UUID. |
| `--entity <idea>` | The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits ideas --entity qits-i-12 rank --above qits-i-7
qits ideas rank --entity qits-i-12 --below qits-i-7 -o json
```

- -o json prints the service's answer: {"items":[{"id","qualifiedId","priority"},...]}.

### Exit codes

- `0` The idea is moved.
- `1` The platform refused (for example an anchor that is the idea itself, unknown, of another project, archived or DONE, HTTP 400, an agent, or the desk in another project, HTTP 403, an idea it does not know, HTTP 404, or an idea that is archived or DONE, HTTP 409), or cannot be reached.
- `2` Used wrongly (for example no --entity, or not exactly one of --above and --below), not signed in, or the session ended.

## qits ideas spawn

File an epic or a ticket inspired by an idea.

Reads the idea, and starts the new item from it: "project" its project, "title" its title, "description" its description when it has one, and "inspiredBy" its id. The JSON object on stdin is merged over that as a merge patch (null removes a property), "archetype" is set from --archetype, and the result goes to POST /projects/api/work, the door `qits work create` sends to. The command prints the new item, its qualified id first. A ticket also needs its "ticketType" and "impetus" on stdin.

With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage, what the idea fills in, the required properties still missing, and the archetype's create schema served at GET /projects/api/work/archetypes/{archetype}/schemas/create, and exits with 0. Pipe in {} to file the item as the idea fills it.

```
qits ideas spawn [--archetype <archetype>] [--entity <idea>] [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--archetype <archetype>` | The new item's archetype (required): EPIC or TICKET. Case-insensitive. |
| `--entity <idea>` | The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits ideas --entity qits-i-12 spawn --archetype epic </dev/null
echo '{}' | qits ideas --entity qits-i-12 spawn --archetype epic
echo '{"ticketType":"IMPROVEMENT","impetus":"Builds wait on downloads."}' | qits ideas spawn --entity qits-i-12 --archetype ticket
```

- The first one prints the schema: nothing is sent.

### Exit codes

- `0` The item is filed, or nothing was put in and the schema is printed.
- `1` The platform refused (for example an idea it does not know, HTTP 404, a payload it does not take, HTTP 400, or an agent, or the desk in another project, HTTP 403), or cannot be reached.
- `2` Used wrongly (for example no --entity, an --archetype that is neither EPIC nor TICKET, or a payload that is not a JSON object), not signed in, or the session ended.

## qits pitches

A project's pitches: mock HTML snapshots a named agent (such as ui-builder) draws over one of the UI builder's screenshots, kept per agent with every version. list shows a project's pitches, show one with its versions or one version's HTML, create pitches a new one, add-version adds a version to one, and archive hides one from the list.

A pitch names the repository, route and screenshot of the freeze it was drawn over, its kind (DATA, NO_DATA, PENDING or ERROR), viewport (PHONE, TABLET or DESKTOP), color scheme (LIGHT, DARK, or none) and the freeze's manifest version. Versions are never rewritten: each change is a new one.

A write reads its payload, a JSON document, on stdin. With nothing on stdin (a terminal, or empty) it sends nothing and prints its usage and the payload's JSON schema instead, from the service's OpenAPI document.

### Notes

- --pitch, --output and --projects-url may come before or after the command.
- --pitch is the pitch's id, as list and create print it.
- Reading takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:agent or qits:system, in the pitch's project.
- Only a named agent creates a pitch, in its own project, and only the pitch's agent adds a version; everybody else is refused (HTTP 403), an admin included. The pitch's agent, qits:admin or qits:desk-admin may archive it.
- The HTML is not cleaned by the service: show it only in a sandboxed frame with no scripts.

## qits pitches list

A project's pitches, the most recently changed first, without their HTML. Each row is the id, the agent, the repository, the route, the screenshot, the latest version, whether archived, the title and when it last changed. The archived ones are left out unless --archived is given, which adds them beside the rest.

Reads GET /projects/api/pitches?project=<project>, with each other option as a filter of the same name.

```
qits pitches list [--agent <agent>] [--archived] [--output table|json] [--pitch <pitch>] [--project <project>] [--projects-url <url>] [--repository <repository>] [--route <route>] [--screenshot <file>]
```

| Name | What it does |
|---|---|
| `--agent <agent>` | Only this named agent's pitches, such as ui-builder. |
| `--archived` | Show the archived pitches too, beside the others. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--pitch <pitch>` | The pitch: its id, passed to the service as it is. |
| `--project <project>` | The project (required): its id or its slug. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | Only the pitches over this repository's screenshots: its id or its name. |
| `--route <route>` | Only the pitches over this route, as the freeze names it (for example /work). |
| `--screenshot <file>` | Only the pitches over this screenshot: its file in the freeze's manifest. |

### Examples

```
qits pitches list --project qits
qits pitches list --project qits --agent ui-builder --repository qits-landing-app --route /work
qits pitches list --project qits --screenshot work/board-desktop-dark.html --archived -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example a project or repository it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --project), not signed in, or the session ended.

## qits pitches show

One pitch. Without --number: its fields and its versions (number, size, note, when), without their HTML, from GET /projects/api/pitches/{pitch}. With --number: that version's HTML alone, from GET /projects/api/pitches/{pitch}/versions/{n}, so it can go straight to a file; -o json then prints the version's number, html, htmlBytes, note and createdAt.

```
qits pitches show [--number <n|latest>] [--output table|json] [--pitch <pitch>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--number <n\|latest>` | Print the HTML of the version with this number instead of the pitch: a number from 1, or latest. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--pitch <pitch>` | The pitch: its id, passed to the service as it is. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits pitches show --pitch 6f1c0e2a-...
qits pitches show --pitch 6f1c0e2a-... --number latest > pitch.html
qits pitches --pitch 6f1c0e2a-... show --number 1 -o json | jq -r .note
```

- --number is a version's number, from 1, or latest.

### Exit codes

- `0` Done.
- `1` The platform refused (for example a pitch or version it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --pitch, or a --number that is neither a number nor latest), not signed in, or the session ended.

## qits pitches create

Pitch a new mock of one of the UI builder's screenshots, as its first version.

Reads the payload, a JSON object, on stdin and sends it unchanged to POST /projects/api/pitches: {"project", "repository", "route", "screenshot", "kind", "viewport", "colorScheme"?, "manifestVersion", "title", "note"?, "html", "versionNote"?}. "project" is the project's id or slug and "repository" the repository's id or name; "route", "screenshot" (the file in the freeze's manifest), "kind", "viewport", "colorScheme" and "manifestVersion" are the freeze's. "html" is a complete HTML document with inline styles and no scripts; "versionNote" says what version 1 is. The command prints the pitch, its id first.

Only a named agent may create a pitch, in its own project; it becomes the pitch's owner.

With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi), and exits with 0.

```
qits pitches create [--output table|json] [--pitch <pitch>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--pitch <pitch>` | The pitch: its id, passed to the service as it is. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits pitches create </dev/null
jq -n --rawfile h board.html '{project:"qits", repository:"qits-landing-app", route:"/work", screenshot:"work/board-desktop-dark.html", kind:"DATA", viewport:"DESKTOP", colorScheme:"DARK", manifestVersion:"2026.1113.1", title:"A darker board header", html:$h}' | qits pitches create
```

- The first one prints the schema: nothing is sent.

### Exit codes

- `0` The pitch is written, or nothing was put in and the schema is printed.
- `1` The platform refused (for example a field it does not take or an empty html, HTTP 400, a caller that is not a named agent of the project, HTTP 403, a project or repository it does not know, HTTP 404, or html too large, HTTP 413), or cannot be reached.
- `2` Used wrongly (for example a payload that is not a JSON object), not signed in, or the session ended.

## qits pitches add-version

Add a version to a pitch: the next number after its latest. Earlier versions stay as they are.

Reads the payload, {"html":"...","note"?:"..."}, on stdin and sends it unchanged to POST /projects/api/pitches/{pitch}/versions. "html" is a complete HTML document with inline styles and no scripts; "note" says what changed. The command prints the new version without its HTML.

Only the pitch's own agent may add a version, and an archived pitch takes none.

With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi), and exits with 0.

```
qits pitches add-version [--output table|json] [--pitch <pitch>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--pitch <pitch>` | The pitch: its id, passed to the service as it is. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits pitches add-version --pitch 6f1c0e2a-... </dev/null
jq -n --rawfile h board.html '{html:$h, note:"Saved views under the filters"}' | qits pitches add-version --pitch 6f1c0e2a-...
```

### Exit codes

- `0` The version is written, or nothing was put in and the schema is printed.
- `1` The platform refused (for example an empty html, HTTP 400, a caller that is not the pitch's agent, HTTP 403, a pitch it does not know, HTTP 404, an archived pitch, HTTP 409, or html too large, HTTP 413), or cannot be reached.
- `2` Used wrongly (for example no --pitch, or a payload that is not a JSON object), not signed in, or the session ended.

## qits pitches archive

Archive a pitch: hide it from the list. Nothing is deleted, and archiving an archived pitch changes nothing.

Sends POST /projects/api/pitches/{pitch}/archive and prints the pitch. The pitch's agent, qits:admin or qits:desk-admin may archive it.

```
qits pitches archive [--output table|json] [--pitch <pitch>] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--pitch <pitch>` | The pitch: its id, passed to the service as it is. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |

### Examples

```
qits pitches archive --pitch 6f1c0e2a-...
```

### Exit codes

- `0` The pitch is archived.
- `1` The platform refused (for example a caller that is neither the pitch's agent nor an admin, HTTP 403, or a pitch it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --pitch), not signed in, or the session ended.

## qits ui-builder

The reads for the project's ui-builder named agent (qits-2156): what the UI builder page shows, read from the same place. routes prints a frontend's frozen routes (its manifest.json), freeze one screenshot's entry in it or its frozen HTML, golden-masters a service's recorded provider states or one recorded response, and entities a service's entity map.

Everything comes from qits-artifacts' docs store, repository docs, under /artifacts/docs/docs: a frontend's release publishes @routes/<application> and a service's @contracts/<application>. Which site belongs to a repository is read from the git.repository.name its newest version records, as the page does. Without --bundle-version each command reads that newest version.

### Notes

- --output, --bundle-version and --artifacts-url may come before or after the command.
- Reads only. The command sends the caller's own credential, as the UI builder page sends the person's.
- A repository, screenshot, provider, state or operation the bundle does not have is exit 1, with one line naming it.

## qits ui-builder routes

A frontend repository's frozen routes: the manifest.json of the @routes/<application> site whose newest version was released from the repository. It holds the routes, every freeze (a screenshot's frozen HTML, its route, kind, viewport, color scheme and the provider states it recorded), the freezes by route, and the color schemes and outcomes.

Reads GET /artifacts/docs/docs, then GET /artifacts/docs/docs/{site} of each @routes/ site until one names the repository, then GET /artifacts/docs/docs/{site}/-/{version}/manifest.json. The table shows the site, the version, and one line per freeze; -o json prints the site, the version and the manifest as it was published.

```
qits ui-builder routes [--artifacts-url <url>] [--bundle-version <version>] [--output table|json] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--artifacts-url <url>` | qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else https://registry.qits.<domain>. |
| `--bundle-version <version>` | Read this version of the bundle instead of its newest: a version the site published, such as 2026.1113.154308. |
| `-o, --output table\|json` | table (the default): a readable summary. json: the published document as it was read. |
| `--repository <repository>` | The frontend repository (required), by name, such as qits-landing-app. |

### Examples

```
qits ui-builder routes --repository qits-landing-app
qits ui-builder routes --repository qits-landing-app --bundle-version 2026.1113.154308 -o json
```

### Exit codes

- `0` Done.
- `1` No routes bundle names the repository, the version holds no manifest, or the platform refused or cannot be reached.
- `2` Used wrongly (for example no --repository), not signed in, or the session ended.

## qits ui-builder freeze

One screenshot of a frontend's frozen routes: its entry in the manifest.json of the repository's @routes/<application> site (file, name, route, the provider states it recorded, triggers, kind, viewport, color scheme, data marks, connectivity), or with --html its frozen HTML.

Finds the site and reads the manifest as routes does, then, with --html, GET /artifacts/docs/docs/{site}/-/{version}/{file}. The HTML is printed as it was published, so it can go straight to a file; -o has no effect on it.

```
qits ui-builder freeze [--artifacts-url <url>] [--bundle-version <version>] [--html] [--output table|json] [--repository <repository>] [--screenshot <file>]
```

| Name | What it does |
|---|---|
| `--artifacts-url <url>` | qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else https://registry.qits.<domain>. |
| `--bundle-version <version>` | Read this version of the bundle instead of its newest: a version the site published, such as 2026.1113.154308. |
| `--html` | Print the freeze's frozen HTML instead of its entry. |
| `-o, --output table\|json` | table (the default): a readable summary. json: the published document as it was read. |
| `--repository <repository>` | The frontend repository (required), by name, such as qits-landing-app. |
| `--screenshot <file>` | The screenshot (required): the freeze's file in the manifest. |

### Examples

```
qits ui-builder freeze --repository qits-landing-app --screenshot src/app/routes/work/work.page.browser.spec.ts/board-desktop.html
qits ui-builder freeze --repository qits-landing-app --screenshot src/app/routes/work/work.page.browser.spec.ts/board-desktop.html --html > board.html
```

- --screenshot is a freeze's file as routes lists it.

### Exit codes

- `0` Done.
- `1` No routes bundle names the repository, its manifest has no such screenshot, or the platform refused or cannot be reached.
- `2` Used wrongly (for example no --screenshot), not signed in, or the session ended.

## qits ui-builder golden-masters

A service's golden masters: the golden-masters/index.json of its @contracts/<application> site (formatVersion, provider, and each provider state with its slug, params and recorded operations). With --state, that state alone; with --state and --operation, the response the state recorded for that operation.

Reads GET /artifacts/docs/docs, then (when no @contracts/<provider> site is listed) GET /artifacts/docs/docs/{site} of each @contracts/ site until one names the provider as its repository, then GET /artifacts/docs/docs/{site}/-/{version}/golden-masters/index.json and, for a recorded response, golden-masters/<file> as the index names it. A recorded response is JSON in both forms.

```
qits ui-builder golden-masters [--artifacts-url <url>] [--bundle-version <version>] [--operation <operationId>] [--output table|json] [--provider <application>] [--state <slug>]
```

| Name | What it does |
|---|---|
| `--artifacts-url <url>` | qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else https://registry.qits.<domain>. |
| `--bundle-version <version>` | Read this version of the bundle instead of its newest: a version the site published, such as 2026.1113.154308. |
| `--operation <operationId>` | With --state: print the response the state recorded for this operation. |
| `-o, --output table\|json` | table (the default): a readable summary. json: the published document as it was read. |
| `--provider <application>` | The service (required): its application, such as qits-projects, or its repository, such as qits-projects-service. |
| `--state <slug>` | Only this provider state: its slug, or its name. |

### Examples

```
qits ui-builder golden-masters --provider qits-projects
qits ui-builder golden-masters --provider qits-projects-service --state a-project-exists
qits ui-builder golden-masters --provider qits-projects --state a-project-exists --operation listProjects
```

- --provider is the application (qits-projects) or the repository (qits-projects-service), as a freeze's records name it.
- --state is a state's slug or its name.

### Exit codes

- `0` Done.
- `1` No contracts bundle for the provider, the index has no such state or the state no such operation, it recorded no response file, or the platform refused or cannot be reached.
- `2` Used wrongly (for example --operation without --state), not signed in, or the session ended.

## qits ui-builder entities

A service's entity map: the entities.json of its @contracts/<application> site (formatVersion, application, and each persisted entity with its table, its marking (domain, technical or projection), the DTOs it is exposed through and the operations that return or take them).

Finds the site as golden-masters does, then reads GET /artifacts/docs/docs/{site}/-/{version}/entities.json. The table shows one line per entity; -o json prints the map as it was published.

```
qits ui-builder entities [--artifacts-url <url>] [--bundle-version <version>] [--output table|json] [--provider <application>]
```

| Name | What it does |
|---|---|
| `--artifacts-url <url>` | qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else https://registry.qits.<domain>. |
| `--bundle-version <version>` | Read this version of the bundle instead of its newest: a version the site published, such as 2026.1113.154308. |
| `-o, --output table\|json` | table (the default): a readable summary. json: the published document as it was read. |
| `--provider <application>` | The service (required): its application, such as qits-projects, or its repository, such as qits-projects-service. |

### Examples

```
qits ui-builder entities --provider qits-projects
qits ui-builder entities --provider qits-projects-service -o json
```

### Exit codes

- `0` Done.
- `1` No contracts bundle for the provider, its version publishes no entity map, or the platform refused or cannot be reached.
- `2` Used wrongly (for example no --provider), not signed in, or the session ended.

## qits release-request

Release requests: the one way to release a repository. list shows them (of the whole project, or of one repository), create asks for a branch to be released, join adds a branch to an open request, move takes one branch off it onto the request queued after it, withdraw ends a request that must not ship, approve lets the fold a request is on go ahead, decline sends it back, regenerate runs one release output again, override lifts the upstream-in-flight gate for one upstream request that is itself still building, and rerun fires one pipeline phase again: QA or PUBLISH re-fire that phase's CI run, DEPLOY redeploys the already-released version, and hold-deploy holds the request's deploy for a person's approval once it releases. relocate moves a request to another node when the one it runs on is full. dependencies shows the dependency bumps a fold carries: every version between the old one and the new one, each with the release request that shipped it and the tickets it names. builds shows the request's history by fold: every commit it folded onto, each with its build verdict, its release, its phases and its build attempts. parity shows the CLI/landing parity report of the request's fold: the operations one app makes and the other does not, and what the fold adds or closes compared with the newest release. comments lists a request's review threads and writes to them.

steps lists the steps of the project's requests in the order the platform runs them: what runs now, what runs next, what waits and why, then the ended ones. step shows one step with its exit code and its log (--logs, or --follow while it runs), cancel-step stops one, and rerun-step runs one again.

A request folds main and its branches into one commit, and the builds of that commit are its gate. States: PENDING (waiting for its builds), READY, RELEASED (the tag is cut, waiting on its remaining gates), FINALIZED (the tag is merged into main, done), REJECTED (a gating build was red), FAILED (the release itself failed), CONFLICTED (the branches do not merge), WITHDRAWN, OBSOLETE (a later request for the repository superseded this one before it finished).

create, join, withdraw, approve and decline print the request's quality gates as the platform sends them: one row per gate (kind, position, state, detail), and, under a gate that is waiting on something specific, one indented line per check it is waiting for (such as the upstream request an upstream-in-flight gate names). An older platform with no qualityGates[] yet gets the deprecated gates table instead (kind, state, reason).

### Notes

- A REJECTED or CONFLICTED request comes back by itself when one of its branches gets a new push. Fix the branch and push; do not open a new request.
- When a red step was the platform's fault and not the code's (a flaked container, a registry that was down), run it again with `rerun-step <step id>`: it builds the same commit again. `steps --request <id> --state FAILED` finds the request's red steps, and `step <step id>` shows why one failed. Do not open a new request, and do not withdraw this one. A FAILED request that has not released (its release commit or tag failed) tries the release again at the same fold with `rerun --phase PUBLISH`, or `rerun-step` on its failed `checkout/release commit` step; the platform also retries it by itself.
- When one branch alone holds a shared request back (it conflicts, its check is red, it is not ready), move it with `move`: do not force-push it back to main, and do not hold the others. An agent whose own branch blocks a shared request moves it itself.
- `withdraw` is only for a request that must not ship: the change is wrong, or nobody wants it any more. WITHDRAWN is final.
- approve and decline judge one fold: the request's merged sha. A push that folds the request again leaves the decision behind, and the new fold waits for a decision of its own.
- decline is not withdraw. A declined request goes REJECTED and comes back with the next push to one of its branches; WITHDRAWN is final.
- A release request carries a list of approval requirements, each naming the roles that may satisfy it: person, agent (an agent of the request's own project) or agent@<project slug>. approve and decline print them, with whether each is satisfied and by whom, before reading the request and again after deciding. A person holding qits:admin may satisfy a requirement admitting person; an agent may satisfy one admitting agent or agent@<its project>, including a requirement on the very request it asked for, unless that requirement excludes the request's own authors. Asserted identity headers, service clients and qits:system are refused (HTTP 403) either way.
- --project and --repository may come before or after the command. list, approve and decline work without --repository; approve and decline find the request in the project.

## qits release-request list

List release requests: of the whole project, or of one repository with --repository.

Without --repository it shows every repository's requests, as the landing app does: the open ones and the last 10 FINALIZED, with a REPOSITORY and an APPROVAL column.

Both come in the order the platform runs them, kept as the service answers: the requests with a running step, then the next ones in the scheduler's order, then the waiting ones, then the ended ones, newest first. The QUEUE column says which: RUNNING, NEXT #n, WAITING or FINISHED; ENDS is the predicted end (~), from how long the same steps usually take.

NODE is where an open request runs: the node holding its work volume, and the release memory its container holds (1000->6000 MB while it waits for more). NOW is the step it runs and since when, or what it waits for: MEMORY on a node, NODE, BUILDER, PREPARER, TURN, STEP, REQUEST, GATE, UPSTREAM, APPROVAL, BUILD, RELEASE, DEPLOY, PUSH or RETRY, with the reason. -o json has it all as placement.

With --repository it shows that repository's open requests only. Open means every state but FINALIZED, WITHDRAWN and OBSOLETE.

--state asks for other ones in both forms. The ID column shows the request's id, <repository>-rr-<n>, which `join` and `withdraw` take. -o json also has its uuid (id); the commands take that too.

The FREEZE column is the soft feature freeze: counted branches of the threshold in force (1/3), 3/3 frozen once the request takes no more new branches, off when the threshold is 0, and queued for the request that waits behind a frozen one. A dash means the platform sent no freeze.

--last lists each repository's last release request instead, one per repository, as the Components page shows it: its open request, else its newest released one. With --repository it shows that repository's alone. It takes no --state.

```
qits release-request list [--githost-url <url>] [--last] [--limit <n>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--state <STATE|all>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--last` | Each repository's last release request: its open one, else its newest released one. |
| `--limit <n>` | Show at most this many requests, the first in the list's order. Default: all that came back. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--state <STATE\|all>` | Only this state (PENDING, READY, RELEASED, FINALIZED, REJECTED, FAILED, CONFLICTED, WITHDRAWN, OBSOLETE), or all for every request. Default: the open ones (and, for the whole project, the last 10 FINALIZED). |

### Examples

```
qits release-request --project qits list
qits release-request --project qits list --state all --limit 20
qits release-request --project qits --repository qits-ci-service list
qits release-request --project qits --repository qits-ci-service list --state all -o json
qits release-request --project qits list --last
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits release-request create

Ask for a branch to be released once its builds are green.

The platform puts the branch where it belongs: in the repository's active request (opened if there is none), or, while that request is frozen, in the one request queued behind it. The first line printed says where the branch went; the request follows.

The soft feature freeze: an active request is frozen once it holds as many counted branches as the threshold. Counted are branches that name a work item (epics, tasks, tickets of any type, bug fixes included); main, maintenance/* and release/* never count. The threshold is the repository's .config/qits/release-requests.yml feature_freeze, else the project's .config/qits/project.yml release_requests.feature_freeze, else 3; 0 turns the freeze off.

```
qits release-request create --branch <branch> [--githost-url <url>] [--output table|json] [--priority <priority>] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--branch <branch>` | Required. The branch to release. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--priority <priority>` | LOWEST, LOW, MEDIUM, HIGH, HIGHER or BLOCKING. Default: the platform's (MEDIUM). |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits --repository qits-ci-service create --branch feature/log-view
qits release-request --project qits --repository qits-ci-service create --branch main --priority HIGH
```

- While the active request is frozen, ANY new branch (a feature, a bug fix, a maintenance bump) goes into the request queued behind it, opened if there is none. The queued request folds nothing and runs no gate until the active one has released or been withdrawn.
- To put a branch into the frozen request anyway, name it: `join --request <its id>`.
- A branch that is already on a request that has not released answers that request; it opens no second one. Check the id that comes back.
- On a project wrapper the answer can be a request somebody else opened. A red gate holds every branch on it.
- There is no summary to give: the request lists its items, one per branch somebody named, with the work item the branch names, and the people who asked for it.
- To add another branch to a request you have, use `join`.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits release-request join

Add a branch to an open release request.

The platform folds the request again with the branch and, if that makes a new commit, builds that commit. The first line printed says where the branch went; the request that came back follows.

Naming the request is how a branch gets past the soft feature freeze: a frozen request takes any branch you join to it by name, and the request marks that source as an explicit join. `create` would have queued it behind the frozen request instead.

```
qits release-request join --branch <branch> --request <id> [--githost-url <url>] [--output table|json] [--priority <priority>] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--branch <branch>` | Required. The branch to add. |
| `--request <id>` | Required. The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--priority <priority>` | LOWEST, LOW, MEDIUM, HIGH, HIGHER or BLOCKING. Default: MEDIUM for a new branch; a branch already on the request keeps its priority. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits --repository qits-ci-service join --request qits-ci-service-rr-12 --branch feature/log-search
qits release-request --project qits --repository qits-ci-service join --request qits-ci-service-rr-12 --branch feature/log-search --priority BLOCKING
```

- Safe to repeat: a branch already on a request that has not released adds nothing and answers that request. With --priority it states that priority again; without, the branch keeps its priority.
- HTTP 409 refuses a RELEASED, FINALIZED, WITHDRAWN or OBSOLETE request: it takes no more branches, and the message names the next request. Join that one, or use `create`.
- HTTP 409 also refuses an approved request: a new branch would refold it and lapse the approval. The message names the request queued behind it.
- HTTP 409 also refuses a branch that is already a source of another open release request of the repository: a branch is a source of one open request at a time. The message names that request.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example a --request that fits no request, or more than one), not signed in, or the session ended.

## qits release-request move

Move one branch off an open release request, onto the request queued after it.

For a source that alone holds a shared request back: it conflicts with the others, its check is red, or it is not ready. The request folds again without it and goes back to PENDING; the branch joins the request queued after this one (opened queued behind it if there is none), keeping its priority, author and feature stamp, and releases from there once this request has released or been withdrawn.

This replaces force-pushing the branch back to main, withdrawing every other branch with it, or holding them all. The branch's owner is told, and both requests list the move with who made it and why.

The first line printed says where the branch went; the request that now holds it follows. -o json prints both requests (from, to).

```
qits release-request move --branch <branch> --reason <text> --request <id> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--branch <branch>` | Required. The branch to move. |
| `--reason <text>` | Required. Why it moves, in a sentence: both requests list it, and the branch's owner reads it. |
| `--request <id>` | Required. The request the branch is on: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits --repository qits-ci-service move --request qits-ci-service-rr-12 --branch ticket/qits-1660 --reason "It conflicts with ticket/qits-1658."
```

- Who may: qits:admin and qits:admin-agent, and the project's delivery desk, any branch; an agent only its own branch, one its token may push (HTTP 403 for another's).
- Refused (HTTP 409): a request that is RELEASED, FINALIZED, WITHDRAWN or OBSOLETE; a request that is itself queued; the default branch and a released tag, which every request folds; and the request's only branch, which `withdraw` is for.
- A branch that is not on the request is HTTP 404.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example a --request that fits no request, or more than one, or an empty --reason), not signed in, or the session ended.

## qits release-request withdraw

Withdraw an open release request, so it does not ship.

WITHDRAWN is final: the request is not built or released again, and its branches are free. The next `create` for one of them opens a new request. It prints the request that came back.

```
qits release-request withdraw --request <id> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--reason <text>] [--release-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--request <id>` | Required. The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--reason <text>` | Why it must not ship, in a sentence. The request shows it as its detail. Default: the platform writes who withdrew it. |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits --repository qits-ci-service withdraw --request qits-ci-service-rr-12
qits release-request --project qits --repository qits-ci-service withdraw --request qits-ci-service-rr-12 --reason "The log view moves to qits-observability"
```

- Only for a request that must not ship. A gating build that was red because of the platform, not the code, runs again with `rerun-step <step id>`. A FAILED request that has not released tries its release again with `rerun --phase PUBLISH`. A REJECTED or CONFLICTED request comes back by itself when one of its branches gets a new push.
- Without --reason the platform writes who withdrew it.
- A RELEASED, FINALIZED, WITHDRAWN or OBSOLETE request cannot be withdrawn (HTTP 409).

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example a --request that fits no request, or more than one), not signed in, or the session ended.

## qits release-request approve

Approve the fold a release request is on, so it may release once its gates are green.

The approval is given at one fold, the request's merged sha. With --kind sha, the default, it holds for that fold only: a push that folds the request again leaves it behind, and the new fold needs an approval of its own. With --kind request it carries to every later fold of the same request; the build and every other gate still run again on each fold. It prints the request's approval requirements, with their admitted roles and whether each is satisfied, and by whom, of which kind, and whether carried from an earlier fold, before the decision and again after, then the request that came back.

```
qits release-request approve --request <id> [--githost-url <url>] [--kind sha|request] [--note <text>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--sha <merged sha>]
```

| Name | What it does |
|---|---|
| `--request <id>` | Required. The request: its id as list shows it (qits-ci-service-rr-221), in any case, or its whole uuid. It is found in the project, so --repository is not needed. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--kind sha\|request` | What the approval holds for. sha: this fold only; the request folds again and the approval lapses. request: this fold and every later fold of the request. In any case. Default: the platform's (sha). |
| `--note <text>` | Why, in a sentence, for the record. A decline's note becomes the request's detail, the first thing whoever answers the decline reads. Default: none. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--sha <merged sha>` | The fold you judged: the request's merged sha, as the landing app or -o json shows it. This is the strict form: the platform refuses the decision (HTTP 409) if the request is on another fold by then. Without it the command judges whatever fold the request is on at the moment it is read. |

### Examples

```
qits release-request --project qits approve --request qits-ci-service-rr-221 --sha 3f9c2e1a7b8d4c6e5f0a1b2c3d4e5f6a7b8c9d0e
qits release-request --project qits approve --request qits-ci-service-rr-221 --note "Read the diff: the pin moves to the export release."
qits release-request --project qits approve --request qits-ci-service-rr-221 --sha 3f9c2e1a7b8d4c6e5f0a1b2c3d4e5f6a7b8c9d0e --kind request
```

- Give --sha to approve exactly the fold you read. Without it the command approves whatever fold the request is on when it reads it.
- --kind request approves what the request will become, not only what you read: a later join, dependency bump or automation commit releases on it without anybody reading that fold. Give it only when that is what you mean.
- A person holding qits:admin may satisfy a requirement that admits person. An agent may satisfy a requirement that admits agent or agent@<its project>, including one on the very request it asked for, unless that requirement excludes the request's own authors. Asserted identity headers, service clients and qits:system are refused (HTTP 403) either way; the message names each open requirement and the roles it admits.
- HTTP 409 means the request is on another fold than the one sent (the message names the one it is on now), has no fold, has concluded or is being released, or every requirement at the fold is already satisfied. Read it again and judge the fold it is on.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status and says why), cannot be reached, or the request has no fold yet, so there is nothing to approve.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits release-request decline

Decline the fold a release request is on, so it does not release.

A decline holds for the fold it names only; there is no --kind. The request goes REJECTED and comes back by itself when one of its branches gets a new push, which makes a new fold to judge. It is not withdraw: WITHDRAWN is final. It prints the request's approval requirements, with their admitted roles and whether each is satisfied, before the decision and again after, then the request that came back.

```
qits release-request decline --request <id> [--githost-url <url>] [--note <text>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--sha <merged sha>]
```

| Name | What it does |
|---|---|
| `--request <id>` | Required. The request: its id as list shows it (qits-ci-service-rr-221), in any case, or its whole uuid. It is found in the project, so --repository is not needed. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--note <text>` | Why, in a sentence, for the record. A decline's note becomes the request's detail, the first thing whoever answers the decline reads. Default: none. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--sha <merged sha>` | The fold you judged: the request's merged sha, as the landing app or -o json shows it. This is the strict form: the platform refuses the decision (HTTP 409) if the request is on another fold by then. Without it the command judges whatever fold the request is on at the moment it is read. |

### Examples

```
qits release-request --project qits decline --request qits-ci-service-rr-221 --sha 3f9c2e1a7b8d4c6e5f0a1b2c3d4e5f6a7b8c9d0e --note "The README promises an approval policy nobody has signed off yet."
```

- Give --sha to decline exactly the fold you read. Without it the command declines whatever fold the request is on when it reads it.
- To stop a request for good, use `withdraw` instead.
- A person holding qits:admin may satisfy a requirement that admits person. An agent may satisfy a requirement that admits agent or agent@<its project>, including one on the very request it asked for, unless that requirement excludes the request's own authors. Asserted identity headers, service clients and qits:system are refused (HTTP 403) either way; the message names each requirement it concerns and the roles it admits.
- HTTP 409 means the request is on another fold than the one sent (the message names the one it is on now), has no fold, has concluded or is being released, or its fold has no approval requirement at all. Read it again and judge the fold it is on.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status and says why), cannot be reached, or the request has no fold yet, so there is nothing to decline.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits release-request regenerate

Generate one release output again on an open release request: the entity diagram, the screenshot baselines, a CLI's tapes, the dependency bump, the estate pins, or the golden recordings (maven or npm).

QA checks the entity diagram, the screenshot baselines and a CLI's tapes and fails when they are stale; it does not regenerate them. This command asks for the run. The automation commits the output to maintenance/automations/<kind>/<request id>, the request folds again with it, and QA then runs again. It prints the automation job's id; `qits release-request steps --request <id>` lists the steps it runs.

```
qits release-request regenerate --kind <kind> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>]
```

| Name | What it does |
|---|---|
| `--kind <kind>` | Required. What to generate: entity-diagram, entity-exposure, screenshot-baselines, cli-tapes, dependency-bump, estate-pins, golden-recordings-maven or golden-recordings-npm. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request. |

### Examples

```
qits release-request --project qits --repository qits-landing-app regenerate --kind screenshot-baselines
qits release-request --project qits --repository qits-projects-service regenerate --request qits-projects-service-rr-12 --kind entity-diagram
qits release-request --project qits --repository qits-platform-access-monorepo regenerate --kind cli-tapes
```

- Without --request it takes the repository's one open request. A REJECTED request is open: a red QA is the usual reason to regenerate.
- 409 means a run of this kind is already active for the request, the request is not open or has no fold, or bumping is off. 404 means the platform knows no such kind or request. 503 means qits-maintenance cannot be reached; nothing ran. 504 means it was asked and did not answer in time; whether it ran is unknown, so check `qits maintenance automations --request <id>` before pressing again.
- `qits maintenance automations --request <id>` shows each kind's state, and `qits maintenance bump <job id>` how the job went.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --request when the repository has no open request or more than one), not signed in, or the session ended.

## qits release-request override

Lift the upstream-in-flight gate (epic qits-897) for one upstream request that is still building, so this request's QA may start without waiting for it.

The gate holds a fold while an open request upstream of this one, in another repository of the same project, is still building its own QA, publishing or releasing. Override tells the platform to stop waiting on exactly the named upstream request; any other upstream request the gate still names keeps holding the fold. It prints the request that came back.

Only a person's own CLI sign-in counts for this decision. An agent, a workspace credential or a service client is refused (HTTP 403), in the door's own words.

```
qits release-request override --request <id> --upstream <id> [--githost-url <url>] [--note <text>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--request <id>` | Required. The held request: its id as list shows it (qits-ci-frontend-rr-12), its uuid, or the start of the uuid. |
| `--upstream <id>` | Required. The upstream request the gate is waiting for: its id (qits-ci-service-rr-7), in any case, or its whole uuid. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--note <text>` | Why, in a sentence, for the record. Default: none. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits --repository qits-ci-frontend override --request qits-ci-frontend-rr-12 --upstream qits-ci-service-rr-7
qits release-request --project qits --repository qits-ci-frontend override --request qits-ci-frontend-rr-12 --upstream qits-ci-service-rr-7 --note "qits-ci-service-rr-7 is a doc-only change; safe to go ahead."
```

- --upstream is the upstream request exactly as the gate's check names it: its id (qits-ci-service-rr-7) or its whole uuid.
- HTTP 409 means the held request is not pending a verdict of its own to override (it has already got one, or it is not open), or the override is moot because the named upstream request is not building any more. Read the request again.
- HTTP 404 means no such held request or no such upstream request.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example a --request that fits no request, or more than one), not signed in, or the session ended.

## qits release-request rerun

Rerun one phase of a release request's pipeline.

QA and PUBLISH re-fire that phase's CI run. DEPLOY redeploys the request's already-released version, the remedy for a deployment that got rolled back.

PUBLISH on a FAILED request that has not released (its release commit or tag failed, for example after a platform fault) tries the release again at the same fold: no new request, and no withdraw. Running `rerun-step` on its failed `checkout/release commit` step does the same. The request goes back to READY; no version is stamped twice. The platform also retries such a request by itself.

Otherwise the request's own state does not change here: the result of the rerun arrives later, on the event bus, the same way the first run did. This command only asks for it and prints the request as it stands now, which still shows the previous run's outcome.

```
qits release-request rerun --phase <phase> --request <id> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--phase <phase>` | Required. The phase to rerun: QA, PUBLISH or DEPLOY, in any case. |
| `--request <id>` | Required. The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits --repository qits-ci-service rerun --request qits-ci-service-rr-12 --phase QA
qits release-request --project qits --repository qits-ci-service rerun --request qits-ci-service-rr-12 --phase deploy
```

- --phase is QA, PUBLISH or DEPLOY, in any case; the platform refuses anything else (HTTP 400).
- 404 means the platform knows no such release request.
- 409 means the platform, or qits-ci for a QA or PUBLISH rerun, refuses to run that phase now; the message says why.
- 503 means qits-ci cannot be reached, or this repository is not set up with it; nothing ran.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example a --request that fits no request, or more than one, or a --phase that is none of QA, PUBLISH or DEPLOY), not signed in, or the session ended.

## qits release-request hold-deploy

Hold a release request's deploy for a person's approval, or release the hold with --off.

A held request is tagged and published as ever when it releases, but its deployment request at qits-deployments waits until somebody approves it there: `qits deployments requests approve --request <deployment request id>`. The hold is read when the request releases, so it may be switched while the request is PENDING, READY, REJECTED or CONFLICTED. Nothing is folded again and no state moves.

--reason says why, in one line of at most 120 characters. It is stored with the switch, and qits-deployments quotes it in the issue it files for the held deploy.

The first line says whether the deploy is now held; the request follows, its `deploy hold` row naming who switched it last, when, and why.

```
qits release-request hold-deploy [--githost-url <url>] [--off] [--output table|json] [--project <project>] [--projects-url <url>] [--reason <text>] [--release-url <url>] [--repository <repository>] [--request <id>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--off` | Release the hold instead: the request deploys as soon as it releases. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--reason <text>` | Why, in one line of at most 120 characters. qits-deployments quotes it in the issue it files for the held deploy. Default: no reason. |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request. |

### Examples

```
qits release-request --project qits --repository qits-ci-service hold-deploy
qits release-request --project qits --repository qits-ci-service hold-deploy --reason "The owner tries the new login first."
qits release-request --project qits --repository qits-ci-service hold-deploy --request qits-ci-service-rr-12 --off
```

- Without --request it takes the repository's one open request.
- Asking for the hold the request already has changes nothing, unless --reason gives a new reason: then that reason is recorded.
- Every person and every agent may switch it.
- HTTP 409 means the request is no longer PENDING, READY, REJECTED or CONFLICTED: it has released, or it is done for. HTTP 404 means no such request. HTTP 400 means the reason spans lines or holds more than 120 characters.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.

## qits release-request relocate

Move a release request to another node, then say where it goes.

A request's work volume ties every step of it to one node. When that node is full and another has room, the request moves: its volume is made again on the node named with --target, else on the node with the most room, its branches are checked out again there, and its steps run from the first one whose output the volume held. A publish that passed and an image already pushed are not done again.

A step that runs is never stopped. While one runs the platform refuses the move (HTTP 409); with --force the move is made once that step ended, and no other step starts before.

A node is given no more requests than it builds at once, and a move goes only to a node with a free place. When the node named with --target holds as many requests as it builds at once, the platform refuses the move (HTTP 409); with --force the request goes there anyway, which only a person's own sign-in may ask (HTTP 403 for an agent). If the node fills up before the move is made, the request waits in the queue at its place, holding no node, for the next free place anywhere.

A request also moves by itself when it waited a minute for memory or a builder on its node while another node has room and a free place for its next step. This command is for moving it sooner, or to a node of your choice.

```
qits release-request relocate --request <id> [--force] [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--target <node>]
```

| Name | What it does |
|---|---|
| `--request <id>` | Required. The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. |
| `--force` | While a step runs, move once it ended instead of refusing. With --target, also move to that node when it holds as many requests as it builds at once (a person's sign-in only). |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--target <node>` | The node to move to: its name or id. Default: the node with the most room and a free place. |

### Examples

```
qits release-request --project qits --repository qits-ci-service relocate --request qits-ci-service-rr-12
qits release-request --project qits --repository qits-ci-service relocate --request qits-ci-service-rr-12 --target qits-laptop --force
```

- --target is a node's name, as `qits targets list` shows it, or its id.
- HTTP 409 means a step runs (ask again with --force), the request has ended or holds no volume on a node yet, it is on that node already, no other node has room and a free place, or the node named is full (ask again with --force). HTTP 400 means no node has that name. HTTP 404 means no such request.

### Exit codes

- `0` The move is asked; the first line says from where to where, and whether it waits for a step.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example a --request that fits no request), not signed in, or the session ended.

## qits release-request dependencies

Show the dependency bumps a release request's fold carries: for each dependency it bumped, every version between the old one and the new one, with the release request that shipped that version and the tickets it names.

Without --request it takes the repository's one open request.

A dependency tracked by its own repository, but with no release of it recorded between the fold's commits, prints one row with a dash for version, release request and tickets. A version whose ticket thread has not been read yet prints (unread) instead of its tickets.

```
qits release-request dependencies [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request. |

### Examples

```
qits release-request --project qits --repository qits-ci-service dependencies
qits release-request --project qits --repository qits-ci-service dependencies --request qits-ci-service-rr-12 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.

## qits release-request builds

Show a release request's history by fold: every commit the request folded onto, the current fold first and the earlier ones newest first. A row per fold: its commit, when it folded, its build verdict, its release (version and stage), its phases (QA, PUBLISH and DEPLOY as they stand or ended at that fold) and how many build attempts it had. Under it, each fold's build attempts: one per move of a worktree, with its steps counted by state and the first one that did not succeed.

The request's own read shows the current fold alone; this is where the earlier folds stay readable, such as the fold whose release failed before main moved (qits-3929).

Without --request it takes the repository's one open request. -o json prints the service's answer, every step of every attempt included.

```
qits release-request builds [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request. |

### Examples

```
qits release-request --project qits --repository qits-ci-service builds
qits release-request --project qits --repository qits-ci-service builds --request qits-ci-service-rr-12 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.

## qits release-request parity

Show the CLI/landing parity report of a release request's fold (qits-3721): every operation one of the two mirrored apps (qits-platform-access-monorepo and qits-landing-app) makes and the other does not, each unmatched or ignored (with the exclusion's reason), with the commit and tickets that introduced it.

It also says what the fold adds or closes compared with the repository's newest release. The report is information only: parity never fails a release request.

A fold whose `check pact parity` step has not run, or a repository that mirrors no other app, has no report yet. Without --request it takes the repository's one open request. `qits parity list` shows each app's parity at its newest release, and its ticket and ignore actions.

```
qits release-request parity [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request. |

### Examples

```
qits release-request --project qits --repository qits-landing-app parity
qits release-request --project qits --repository qits-platform-access-monorepo parity --request qits-platform-access-monorepo-rr-75 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.

## qits release-request comments

A release request's review threads: comments on the request, each thread either on the request as a whole or anchored to lines of one file. An unresolved thread holds the request's approval back (HTTP 409 THREADS_UNRESOLVED on approve).

Bare, it lists the threads that have comments you have not read yet, with those comments; --include-read lists every thread with every comment. Listing marks every comment it shows as read for you, so the next bare call shows only what is new since. create starts a thread or replies to one, update edits your own comment, resolve and unresolve close and reopen a thread.

Each thread prints its id, whether it is open or resolved, and its anchor (path:start-end, with (outdated) when the lines have changed since), then each comment's author, time, an (edited) mark when it was edited, and its body. -o json prints the service's answer.

```
qits release-request comments [--githost-url <url>] [--include-read] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--include-read` | List every thread with every comment, read or not. Default: only the threads with comments you have not read, and only those comments. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), in any case, or its uuid (with --repository also the start of the uuid). Default, with --repository: the repository's one open request. |

### Examples

```
qits release-request --project qits comments --request qits-ci-service-rr-12
qits release-request --project qits --repository qits-ci-service comments --include-read
```

- Listing is not a pure read: every comment it shows is marked read for you, at the revision it shows. An edit makes the comment unread again.
- Without --repository, --request is needed; with --repository and no --request it takes the repository's one open request.
- The threads live on qits-release (https://release.qits.<QITS_DOMAIN>/release/api).

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example neither --repository nor --request, no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.

## qits release-request comments create

Start a review thread on a release request, or reply to one with --thread.

Reads the payload, a JSON object such as {"body":"..."}, on stdin and sends it to POST /release/api/repositories/{repoId}/release-requests/{requestId}/threads (a new thread) or to .../threads/{threadId}/comments (a reply). The body is Markdown, and an @name in it tells that principal. You are its author.

--anchor ties a new thread to lines of a file in the request's change; it adds {"anchor":{"path","lineStart","lineEnd"}} to the payload. Without it the thread is on the request as a whole.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/release/q/openapi) with the required fields named, and exits with 0.

```
qits release-request comments create [--anchor <path:start[:end]>] [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>] [--thread <thread>]
```

| Name | What it does |
|---|---|
| `--anchor <path:start[:end]>` | Anchor the new thread to these lines of a file: path:line or path:start:end. Only without --thread. Default: the request as a whole. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), in any case, or its uuid (with --repository also the start of the uuid). Default, with --repository: the repository's one open request. |
| `--thread <thread>` | Reply to this thread (its id) instead of starting a new one. |

### Examples

```
echo '{"body":"Why is the timeout 30s here?"}' | qits release-request --project qits comments create --request qits-ci-service-rr-12 --anchor src/main/App.java:40:44
echo '{"body":"Fixed in the next push."}' | qits release-request --project qits comments create --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001
qits release-request comments create </dev/null
```

- The last one prints the schema: nothing is sent.
- --anchor is path:line or path:start:end, lines counted from 1; it only starts a thread, so it cannot go with --thread.
- -o json prints the service's answer; the table names the thread and the comment.

### Exit codes

- `0` The thread is started or the reply filed, or nothing was put in and the schema is printed.
- `1` The platform refused (for example your roles, HTTP 403, a request or thread it does not know, HTTP 404, or a payload it does not take, HTTP 400), cannot be reached, or its OpenAPI document does not describe the payload.
- `2` Used wrongly (for example a payload that is not a JSON object, --anchor with --thread, or an anchor that is not path:start[:end]), not signed in, or the session ended.

## qits release-request comments update

Edit one of your comments in a release request's review thread.

Reads the payload, a JSON object such as {"body":"..."}, on stdin and sends it unchanged to PATCH /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/comments/{commentId}. Only the comment's author may edit it; anybody else gets HTTP 403. The edit counts as a new revision, which the others see as unread.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/release/q/openapi) with the required fields named, and exits with 0.

```
qits release-request comments update [--comment <comment>] [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>] [--thread <thread>]
```

| Name | What it does |
|---|---|
| `--comment <comment>` | The comment to edit (required unless nothing is put in): its id. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), in any case, or its uuid (with --repository also the start of the uuid). Default, with --repository: the repository's one open request. |
| `--thread <thread>` | The thread the comment is in (required unless nothing is put in): its id. |

### Examples

```
echo '{"body":"Why is the timeout 60s here?"}' | qits release-request --project qits comments update --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001 --comment 0193a1b2-0000-7000-8000-000000000002
```

- --thread and --comment are the full ids, as `comments --include-read -o json` shows them.

### Exit codes

- `0` The comment is edited, or nothing was put in and the schema is printed.
- `1` The platform refused (for example not your comment, HTTP 403, a thread or comment it does not know, HTTP 404, or a payload it does not take, HTTP 400), cannot be reached, or its OpenAPI document does not describe the payload.
- `2` Used wrongly (for example a payload that is not a JSON object, or no --thread or --comment), not signed in, or the session ended.

## qits release-request comments resolve

Resolve a review thread of a release request, so it no longer holds the approval back.

Sends PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/resolved with {"resolved":true} and prints the thread that comes back.

```
qits release-request comments resolve --thread <thread> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>]
```

| Name | What it does |
|---|---|
| `--thread <thread>` | Required. The thread: its id. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), in any case, or its uuid (with --repository also the start of the uuid). Default, with --repository: the repository's one open request. |

### Examples

```
qits release-request --project qits comments resolve --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001
```

- A person, the request's project desk, or whoever started the thread may resolve it; anybody else gets HTTP 403.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits release-request comments unresolve

Reopen a resolved review thread of a release request; it holds the approval back again.

Sends PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/resolved with {"resolved":false} and prints the thread that comes back.

```
qits release-request comments unresolve --thread <thread> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>]
```

| Name | What it does |
|---|---|
| `--thread <thread>` | Required. The thread: its id. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | The request: its id as list shows it (qits-ci-service-rr-12), in any case, or its uuid (with --repository also the start of the uuid). Default, with --repository: the repository's one open request. |

### Examples

```
qits release-request --project qits comments unresolve --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001
```

- A person, the request's project desk, or whoever started the thread may reopen it; anybody else gets HTTP 403.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits release-request steps

List the steps of the project's release requests in the order the platform runs them: what runs now, what runs next, what waits, then the ended ones, newest first.

Every repository of the project by default; --repository, --request and --state narrow it. Live steps are always all listed; --limit caps the ended ones.

Columns: QUEUE (RUNNING; NEXT #n, its place in the scheduler's order, which waits for a target or release memory; WAITING, which waits for something else; STOPPED, which waits on a request that does not move by itself, REJECTED for one; FINISHED), the step's ID (what `step`, `cancel-step` and `rerun-step` take), its REQUEST and REPOSITORY, STEP (phase/step), STATE (with the attempt after a retry: FAILED #2), EXIT (the exit code), TARGET (where it runs), MEMORY MB (release memory held now / asked for), SINCE (when it started, or was queued), TOOK (so far, while it runs; after the slash how long it usually takes), ENDS (when it ended, or ~ the predicted end) and REASON (what it waits for; why it failed).

The last line counts the steps of each group the filters match.

```
qits release-request steps [--githost-url <url>] [--limit <n>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--request <id>] [--state <STATE,...>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--limit <n>` | At most this many ended steps, the newest, from 1 to 500. Live steps are always all listed. Default: the service's, 50. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |
| `--request <id>` | Only the steps of this release request: its id as list shows it (qits-ci-service-rr-12), or its uuid. |
| `--state <STATE,...>` | Only these groups or step states, comma separated: RUNNING, NEXT, WAITING, STOPPED, FINISHED, LIVE, or QUEUED, LEASED, FAILED and the other step states. Default: every live step and the newest ended ones. |

### Examples

```
qits release-request --project qits steps
qits release-request --project qits steps --state LIVE
qits release-request --project qits steps --state NEXT,WAITING
qits release-request --project qits --repository qits-ci-service steps --state FAILED --limit 5
qits release-request --project qits steps --request qits-ci-service-rr-12 -o json
```

- --state takes groups (RUNNING, NEXT, WAITING, STOPPED, FINISHED, and LIVE for the first three) or step states (QUEUED, STARTING, LEASED, RUNNING, ENDING, SUCCEEDED, FAILED, SKIPPED, SUPERSEDED, OWED), comma separated.
- The order is the service's, kept as it came: nothing here sorts the rows again.
- `qits release-request --project <p> step <id> --logs` shows a step's log; --follow follows a running one.

### Exit codes

- `0` Done.
- `1` The platform refused (for example a --state it does not know, HTTP 400), or cannot be reached.
- `2` Used wrongly (for example a --limit outside 1 to 500), not signed in, or the session ended.

## qits release-request step

Show one release step with every field: its place in the queue and what it waits for, its state, exit code and failure, its request, repository, worktree and commit, the target and memory, its times and how long it usually takes.

A FAILED step also shows the last lines of its log, enough to see why. --logs prints the whole log instead. --follow prints the log as it is written, until the step ends; a step that waits is followed from its start. Terminal control characters are taken out of every line.

While the step runs, its log comes from its container, page after page. Once the container is gone, the log kept when the step ended is read instead: every step that ended, cancelled ones too, keeps its whole log up to 8 MiB; past that its head, its error lines and its end, a line marking each cut. A step from before qits-4008 keeps only the end of a failed one. --follow prints the kept log once the container is gone, under a line that says so, from after the lines it already printed where it can tell.

```
qits release-request step [--follow] [--githost-url <url>] [--logs] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] <step id>
```

| Name | What it does |
|---|---|
| `<step id>` | The step: its id, as `steps` shows it. |
| `--follow` | Print the step's log as it is written, until the step ends. Not with -o json. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--logs` | Also print the step's whole log. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits step 104
qits release-request --project qits step 104 --logs
qits release-request --project qits step 104 --follow
qits release-request --project qits step 104 -o json | jq -r .step.state
```

- The exit code says whether the read worked, not whether the step passed. Read its state.
- -o json prints the service's answer; with --logs it adds `log`: the whole text and where it came from (LEASE or STORED).
- --follow runs until the step ends or you stop it (Ctrl-C), and the MCP service refuses it: a tool call cannot stream. Use --logs there.

### Exit codes

- `0` Done, whatever the step's state. With --follow: the step ended, or the command was stopped.
- `1` The platform refused (for example no such step in the project, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example a step id that is no number, or --follow with -o json), not signed in, or the session ended.

## qits release-request cancel-step

Stop a release step that is queued or running, then show it.

Its lease or command ends, the step FAILS with the failure CANCELLED and your name and --reason in its detail, and the rest of its pipeline is skipped, as for any failed step. The fold's build turns red; `rerun-step` starts it again.

```
qits release-request cancel-step [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--reason <text>] [--release-url <url>] [--repository <repository>] <step id>
```

| Name | What it does |
|---|---|
| `<step id>` | The step to stop: its id, as `steps` shows it. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--reason <text>` | Why it is stopped, kept in the step's detail. Default: only who stopped it. |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits cancel-step 104
qits release-request --project qits cancel-step 104 --reason "superseded by a fix"
```

- A step that has ended answers HTTP 409, and so does a publish step (staging or publishing artifacts, an automation's publish): it may have pushed part of its output, so it is left to finish.
- HTTP 503 means the request's checkout was busy for longer than 15 seconds. Ask again.
- -o json prints the step as the service answers it after the cancel.

### Exit codes

- `0` The step is cancelled; it is printed.
- `1` The platform refused: the step has ended or is a publish step (HTTP 409), the checkout is busy (HTTP 503), there is no such step (HTTP 404), or your roles do not allow it (HTTP 403). Or it cannot be reached.
- `2` Used wrongly (for example a step id that is no number), not signed in, or the session ended.

## qits release-request rerun-step

Run a release step again, at the same commit, then show it.

A step never runs alone, since the steps before it make what it reads: the pipeline that holds it runs again, and every dependency step whose key files did not change is skipped. A fold's step runs the QA phase again (scope QA), an automation's step its automation (AUTOMATION), a release's step its publish phase (PUBLISH), a source branch's step that branch's pipeline (SOURCE). The first line names the scope.

For a red step that was the platform's fault, not the code's: a flaked container, a registry that was down, a target that ran out of memory. To fix the code, push the branch instead: the request folds again and builds the new commit.

On a FAILED request that has not released, its failed `checkout/release commit` step tries the release again at the same fold, as `rerun --phase PUBLISH` does: the request goes back to READY, and no version is stamped twice.

```
qits release-request rerun-step [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] <step id>
```

| Name | What it does |
|---|---|
| `<step id>` | The step to run again: its id, as `steps` shows it. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits release-request --project qits rerun-step 104
qits release-request --project qits steps --request qits-ci-service-rr-12 --state FAILED
```

- HTTP 409 means the step's pipeline still runs, the step is of an older move of its worktree, or the request is queued or has ended.
- The rerun's steps are new steps: `steps --request <id>` lists them.

### Exit codes

- `0` The pipeline runs again; the step is printed.
- `1` The platform refused: its pipeline still runs, the step is of an older move, or the request is queued or ended (HTTP 409), there is no such step (HTTP 404), or your roles do not allow it (HTTP 403). Or it cannot be reached.
- `2` Used wrongly (for example a step id that is no number), not signed in, or the session ended.

## qits parity

CLI/landing feature parity: the operations one of the two mirrored apps (qits-platform-access-monorepo and qits-landing-app) makes and the other does not, from each app's parity report at its newest release. list shows them, ticket files a ticket to add the operation to the app that lacks it or to remove it from the app that makes it, and ignore excludes it from the parity check with a reason.

Parity is reported, never a gate: a release request's own report is `qits release-request parity`.

### Notes

- An entry is named by --provider, --operation and --made-by, as list shows them.
- ticket is open to people and agents. ignore is for a person holding qits:admin: it commits the exclusion to the lacking app's .config/qits/release.yml on a maintenance branch and puts that on the app's release request; any other caller is refused (HTTP 403).
- Asking again for an action already done answers what the first call did, and does nothing.
- --project, --output and the *-url options may come before or after the command.

## qits parity list

List the project's parity: for each mirrored app, its report at its newest release, with the operations it makes that the other app does not.

A row per entry: its status (unmatched, or ignored with the exclusion's reason), the operation, the app that makes it and the one that lacks it, the commit and tickets that introduced it (a dash when they could not be traced), and the actions already taken on it (add or remove with their ticket, ignore with its release request; pending while it runs).

--repository shows one app only; --unmatched leaves the ignored entries out. -o json prints the service's answer whole.

Sends GET /release/api/projects/{projectId}/parity.

```
qits parity list [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>] [--repository <repository>] [--unmatched]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--repository <repository>` | Only this app: its repository name or id. Applied here, not to the json form. |
| `--unmatched` | Only the unmatched entries; the ignored ones are left out. Not applied to the json form. |

### Examples

```
qits parity --project qits list
qits parity --project qits list --repository qits-landing-app --unmatched
qits parity --project qits list -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits parity ticket

File a ticket for an unmatched parity entry, through qits-projects, in the project: --kind add asks to make the operation in the app that lacks it, --kind remove asks to stop making it in the app that makes it. The ticket names the commit and tickets that introduced the interaction.

It prints the ticket's qualified id. Asking again answers the ticket the first call filed, and files nothing.

Sends POST /release/api/projects/{projectId}/parity/tickets.

```
qits parity ticket --kind add|remove --made-by <repository> --operation <operationId> --provider <service> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>]
```

| Name | What it does |
|---|---|
| `--kind add\|remove` | Required. add: make the operation in the app that lacks it. remove: stop making it in the app that makes it. |
| `--made-by <repository>` | Required. The app that makes the operation, by repository name, as list's MADE BY shows it. |
| `--operation <operationId>` | Required. The operation's operationId, as list shows it (getMemoryReport). |
| `--provider <service>` | Required. The provider service of the operation, as list shows it (qits-observability-goservice). |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |

### Examples

```
qits parity --project qits ticket --kind add --provider qits-observability-goservice --operation getMemoryReport --made-by qits-landing-app
qits parity --project qits ticket --kind remove --provider qits-artifacts-goservice --operation getApk --made-by qits-platform-access-monorepo -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example no such unmatched entry, HTTP 404, or the same action still running, HTTP 409), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits parity ignore

Ignore an unmatched parity entry, with a reason: the platform commits the exclusion to the release config (.config/qits/release.yml, contracts.mirror.excluded) of the app that lacks the operation, on the maintenance branch maintenance/automations/parity-ignore/<provider>/<operationId>, and puts that branch on the app's release request. The entry reads ignored once that request releases.

Only a person holding qits:admin may ignore an entry: any other caller, every agent included, is refused with HTTP 403. An agent files a ticket instead, or asks a person.

Asking again answers the ignore the first call made. An entry already ignored is HTTP 409.

Sends POST /release/api/projects/{projectId}/parity/ignores.

```
qits parity ignore --made-by <repository> --operation <operationId> --provider <service> --reason <text> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--release-url <url>]
```

| Name | What it does |
|---|---|
| `--made-by <repository>` | Required. The app that makes the operation, by repository name, as list's MADE BY shows it. |
| `--operation <operationId>` | Required. The operation's operationId, as list shows it (getMemoryReport). |
| `--provider <service>` | Required. The provider service of the operation, as list shows it (qits-observability-goservice). |
| `--reason <text>` | Required. Why the other app does not make the operation: written into the exclusion, at most 500 characters. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects` (https://idp.qits.<QITS_DOMAIN>/idp gives https://projects.qits.<QITS_DOMAIN>). |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |

### Examples

```
qits parity --project qits ignore --provider qits-observability-goservice --operation getMemoryReport --made-by qits-landing-app --reason "the CLI shows no memory report yet"
```

### Exit codes

- `0` Done.
- `1` The platform refused (HTTP 403 for anyone but a person holding qits:admin, HTTP 404 for no such unmatched entry, HTTP 409 when it is already ignored or the same ignore still runs), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits database

A repository's database, read from its compiled code: `qits database diagram` writes the diagram of its entities under docs/database/, one Mermaid file per persistence unit.

## qits database diagram

Write the entity diagram of a maven repository's JPA mapping: one Markdown file with a Mermaid erDiagram per persistence unit it declares, read from its compiled classes.

Compile first: the classes come from every reactor module's target/classes and the libraries from each module's target/qits-classpath.txt, which `dependency:build-classpath -Dmdep.outputFile=target/qits-classpath.txt -DincludeScope=runtime` writes. One line per file on stdout: `written docs/database/ci.md`, `unchanged ...` or `deleted ...`.

```
qits database diagram [--check] [--out <dir>] [--root <dir>]
```

| Name | What it does |
|---|---|
| `--check` | Write and delete nothing; exit 1 when a file would change. Lines say `would write` and `would delete`. |
| `--out <dir>` | Where the files go. Default: docs/database under --root. |
| `--root <dir>` | The repository: the directory of its root pom.xml. Default: the working directory. |

### Examples

```
./mvnw -q -Dmaven.test.skip=true test-compile dependency:build-classpath -Dmdep.outputFile=target/qits-classpath.txt -DincludeScope=runtime
qits database diagram
qits database diagram --root . --out docs/database --check
```

- test-compile rather than compile: dependency:build-classpath resolves the test scope too, and in a reactor where one module depends on another's test jar that resolution fails at compile. -Dmaven.test.skip=true still compiles no test. The scope flag is -DincludeScope: the plugin reads no -Dmdep.includeScope, and with it the file lists every scope, the test jars too.
- A unit is an unprofiled quarkus.hibernate-orm.<unit>.packages key (quarkus.hibernate-orm.packages is <default>, written to default.md) in a reactor module's own application.properties or META-INF/microprofile-config.properties, never a library's. A profiled key or a ${...} value is ignored, with a warning on stderr.
- A unit draws every @Entity in its packages and their sub-packages, compiled here or in a library jar; each table names its origin, the reactor module or the library's artifactId. An entity of the repository that no unit lists is drawn in a file named after its Java package.
- Names are Hibernate's under Quarkus' defaults: JPA's implicit naming, and every name as the mapping spells it, unless the unit's physical-naming-strategy key names CamelCaseToUnderscoresNamingStrategy (then snake_case). A construct the diagram does not draw (@OneToOne, @ManyToMany, @EmbeddedId, @Inheritance, @SecondaryTable, @Formula and others) is listed under it as `Not drawn`, never refused.
- Deletes only the *.md files under --out that start with the generator's header and were not written this time. A file without the header is never touched.
- The files hold no version, time or absolute path: two runs over the same classes write the same bytes.
- Reads local files only: it needs no sign-in and calls no service.

### Exit codes

- `0` Done, or nothing to draw (`no JPA entities found`).
- `1` With --check: a file would be written or deleted. Otherwise: a file could not be read or written.
- `2` Used wrongly: --root is not a directory, or nothing is compiled under it (`compile first: no target/classes under <root>`).

## qits contracts

A repository's contracts, read from its own files: `qits contracts coverage` names every operation of its OpenAPI document that no golden master records.

## qits contracts coverage

Name every operation of a service's exported OpenAPI document that no golden master records: the platform's rule is at least one golden master per operation.

An operation is covered when a call in the golden-master index has its operationId, or its method and a path that is one of the document's server urls followed by the operation's path. A {name} in either stands for one non-empty segment; the call's query and one trailing slash are ignored. Prints one `uncovered:` line per operation that is not, in document order, then `golden-master coverage: <covered>/<total> operations covered`.

```
qits contracts coverage [--index <file>] [--no-golden-masters] [--openapi <file>] [--out <file>]
```

| Name | What it does |
|---|---|
| `--index <file>` | The golden-master index, relative to the working directory. Default: golden-masters/index.json. |
| `--no-golden-masters` | The repository declares no golden masters: every operation is uncovered, and no index is read. |
| `--openapi <file>` | The service's exported OpenAPI document, relative to the working directory. Default: docs/openapi.yml. |
| `--out <file>` | Also write the uncovered operations here as TSV, replacing the file. |

### Examples

```
qits contracts coverage
qits contracts coverage --out .qits-ci/uncovered-operations.tsv
qits contracts coverage --no-golden-masters
```

- An operation is named by its operationId, or `METHOD /path` (the document's path template) when it has none.
- --out writes one line per uncovered operation, `<name>\t<METHOD>\t<path>`, and an empty file when every operation is covered. The golden-master-coverage release report reads it through QITS_CI_UNCOVERED_OPERATIONS.
- The document is YAML, or JSON when its name ends in .json; only OpenAPI 3 is read. Only formatVersion 1 of the index is read.
- Reads local files only: it needs no sign-in and calls no service.

### Exit codes

- `0` Every operation is covered, or the document declares none.
- `1` An input is missing (`no exported OpenAPI at <path>`, `no golden-master index at <path>`) or does not parse, or --out could not be written. --out is then not written at all.
- `2` Used wrongly.
- `3` At least one operation has no golden master; each is named on stdout.

## qits deployments

The deployer, qits-deployments. `settings` reads and writes the values it hands each application in each environment. `database` moves an application's database to another server or name, and lists every move. `requests` approves a deployment request held for a person's approval. `rollback` puts one application back on a version that served before. `redeploy` deploys one application again at the version it is serving, so changed settings reach it. `retire` removes one application that nothing replaces. `decommission` then deletes the packages it published, for good; `decommissions` lists those runs. `resolver-drift` shows which private services resolve through other DNS servers than a deployment would hand them now; `resolver-drift align` moves the ones a rolling update can move. `applications` lists every application in every environment, and `list` one environment's deployments.

## qits deployments settings

The settings qits-deployments hands an application in an environment: one value per key, plain or secret. A change reaches the application on its next deployment; `preview` shows what that deployment would change.

A secret's value is never shown: the service does not send it back, and the table prints ******** in its place.

### Notes

- --output and --deployments-url may come before or after the command.
- Reading (list, preview) takes qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent. Writing (set, delete) takes qits:admin or qits:system.

## qits deployments settings list

List an application's settings, of every environment or of the one --environment names.

A secret's value shows as ********; -o json gives the service's answer, where it is null.

```
qits deployments settings list --application <application> [--deployments-url <url>] [--environment <environment>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it: qits-ci. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `--environment <environment>` | Only this environment's settings: dev. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments settings list --application qits-ci
qits deployments settings list --application qits-ci --environment dev -o json
```

- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments settings set

Store one setting of an application in an environment. The value is read on stdin, never from a flag, so it stays out of the shell's history; one trailing line break is taken off.

--secret stores it as a secret: no answer sends its value back again. It prints the stored row with the value shown as ********, whether secret or not: the command never repeats what it was given.

```
qits deployments settings set --application <application> --environment <environment> --key <KEY> [--deployments-url <url>] [--output table|json] [--secret]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it: qits-ci. |
| `--environment <environment>` | Required. The environment: dev. |
| `--key <KEY>` | Required. The setting's key: API_TOKEN. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--secret` | Store the value as a secret, never sent back by any answer. |

### Examples

```
echo 'https://hooks.example.org' | qits deployments settings set --application qits-ci --environment dev --key WEBHOOK_URL
qits deployments settings set --application qits-ci --environment dev --key API_TOKEN --secret < token.txt
```

- A terminal on stdin, or nothing on it, is refused with exit 2 and nothing is sent.
- The new value reaches the application on its next deployment: `qits deployments settings preview` shows what that would change.
- Takes qits:admin or qits:system.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments settings delete

Delete one setting of an application in an environment. The application loses it on its next deployment.

```
qits deployments settings delete --application <application> --environment <environment> --key <KEY> [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it: qits-ci. |
| `--environment <environment>` | Required. The environment: dev. |
| `--key <KEY>` | Required. The setting's key: WEBHOOK_URL. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments settings delete --application qits-ci --environment dev --key WEBHOOK_URL
```

- 404 (exit 1) means no such setting is stored.
- Takes qits:admin or qits:system.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments settings preview

Show what the next deployment of an application in an environment would change in its settings, against what the running deployment was given.

One line each: `+ KEY=value` added, `- KEY=value` removed, `~ KEY from -> to` changed, `= KEY=value` kept (with --include-extras), a secret's value as ********; then how many are unchanged.

When anything differs, a last line names the command that applies it now, without a new release: `qits deployments redeploy`.

```
qits deployments settings preview --application <application> --environment <environment> [--deployments-url <url>] [--include-extras] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it: qits-ci. |
| `--environment <environment>` | Required. The environment: dev. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `--include-extras` | Also list the values the running deployment has that no setting holds, which the next deployment keeps (`= KEY=value`). |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments settings preview --application qits-ci --environment dev
qits deployments settings preview --application qits-ci --environment dev --include-extras
```

- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments database

An application's database, moved by qits-deployments to the other postgres server (public or private) or to another name, and the record of every move: a deployment's and an operator's.

A move stops the application's service for its whole duration: it is a redeploy of the live version that copies the database, compares both sides' per-table row counts, and only then switches. The source is kept, closed, until its drop-after time.

### Notes

- --output and --deployments-url may come before or after the command.
- Every door but `abort` takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent; qits:system is refused, move included. `abort` refuses qits:agent too (HTTP 403).

## qits deployments database move

Move one database of an application to the other postgres server or to another name. It prints the queued move: its id, its state, source -> target, and the service's note when the target overrides the application's spec.

POST /deployments/api/database-moves with {application, resource?, server?, database?} (HTTP 202 {move, note}). A member left out defaults to what the live version's spec resolves.

THE APPLICATION'S SERVICE IS STOPPED FOR THE WHOLE MOVE: the move is a redeploy of its live version, whose provisioning copies the database, compares both sides' per-table counts and only then switches. Anything short of a match is undone, the source untouched. `move-status` follows it.

A target that differs from the spec is moved back by the next deployment of the application, which provisions what its spec resolves to: change the spec to keep it.

```
qits deployments database move --application <application> [--database <name>] [--deployments-url <url>] [--output table|json] [--resource <name>] [--server public|private]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it: qits-ci. |
| `--database <name>` | The database name to move it to. Default: the one the spec resolves. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--resource <name>` | Which of its databases, by the resource name its spec gives it: db. Required when it holds more than one. |
| `--server public\|private` | The server to move it to. Default: the one the spec resolves. |

### Examples

```
qits deployments database move --application qits-ci --server private
qits deployments database move --application qits-ci --resource db --database qits_ci_new
```

- --resource is required when the application holds more than one database.
- HTTP 400: a malformed name or an unknown server, or no --resource where several databases are held. HTTP 404: no such application, or it holds no such database. HTTP 409: refused (already there, the deployer's own database, a target another application holds, nothing serving to redeploy) or deferred (the target server is not deployed in the environment). Each is exit 1, and nothing was stopped.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments database moves

List the database moves, newest first (at most 200): of one application, or of every one. A deployment's own moves are listed with an operator's.

GET /deployments/api/database-moves[?application=]. Columns: ID, APPLICATION, RESOURCE, SOURCE, TARGET (server/database), STATE, STARTED, FINISHED, DROP AFTER (when the kept source copy is dropped).

```
qits deployments database moves [--application <application>] [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <application>` | Only this application's moves: qits-ci. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments database moves
qits deployments database moves --application qits-ci -o json
```

- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments database move-status

One database move in full: where from and where to, its state, who asked, what the spec resolves to, the kept source copy and when it is dropped, the reason it stopped when it did, and both sides' per-table row counts once they were read.

GET /deployments/api/database-moves/{id}. States: QUEUED, STOPPING, EXTRACTING, INGESTING, VERIFIED, SWITCHING, then MOVED, ABORTED or REFUSED (detail says why).

```
qits deployments database move-status --id <id> [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--id <id>` | Required. The move's id, as `move` and `moves` print it. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments database move-status --id 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f
qits deployments database move-status --id 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f -o json
```

- In the counts, a table both sides counted differently is marked with !; a dash is a side not read yet.
- HTTP 404 (exit 1): no move of that id.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments database abort

Stop a running database move before its switch: the extract or ingest container is stopped, the move ends ABORTED, and the application's service is scaled back up on the source. Prints the move as it stood when the abort was asked, the same way `move-status` does: the service answers before undoing the running step, so the state printed here is still the one the move was in (EXTRACTING or INGESTING); run `move-status` once it is done to see it ABORTED.

POST /deployments/api/database-moves/{id}/abort with no body (HTTP 202, the same move shape `move-status` reads).

```
qits deployments database abort --id <id> [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--id <id>` | Required. The move's id, as `move` and `moves` print it. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments database abort --id 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f
```

- HTTP 404: no move of that id. HTTP 409: the move is QUEUED, already finished, or at SWITCHING or later; there is nothing left to stop.
- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused (HTTP 403).

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments requests

Deployment requests at qits-deployments: what a release asks to deploy, and the gate it waits behind. `approve` lets one held for a person's approval deploy; `decline` refuses it for good.

### Notes

- --output and --deployments-url may come before or after the command.

## qits deployments requests approve

Approve a deployment request held for a person's approval, so its deployment is queued and runs. It prints the request's gate (MET once approved, with who approved it and when) and the deployment it queued.

POST /deployments/api/deployment-requests/{id}/approve with no body (HTTP 200 {deploymentRequest, deployment}). A request is held when its release request held its deploy: `qits release-request hold-deploy`.

```
qits deployments requests approve --request <id> [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--request <id>` | Required. The deployment request's id, as qits-deployments names it. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments requests approve --request 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f
```

- HTTP 404: no deployment request of that id. HTTP 409: the request is not held, its gate already settled, or its version is no longer the application's newest release (approving it would be a rollback). Each is exit 1, and nothing was queued.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments requests decline

Decline a deployment request held for a person's decision, so it will not deploy. The decision is final: nothing un-declines it. The release request this version belongs to ends WITHDRAWN; to ship the work again, push a branch made from the release's tag and open a new release request. It prints the request's gate (UNMET once declined, with who declined it, when, and the note in the detail if one was given).

POST /deployments/api/deployment-requests/{id}/decline with an optional JSON body ({note}) (HTTP 200 {deploymentRequest, deployment: null}).

```
qits deployments requests decline --request <id> [--deployments-url <url>] [--note <text>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--request <id>` | Required. The deployment request's id, as qits-deployments names it. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `--note <text>` | Why it is declined. Appears in the gate detail, after the person's name. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments requests decline --request 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f --note "the change is wrong"
```

- HTTP 404: no deployment request of that id. HTTP 409: the request is not held, its gate already settled, or a deployment request of the same release request was already approved. Each is exit 1, and nothing was declined.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments rollback

Put one application in one environment back on an earlier version that already served there. No build: the deployer queues a deployment of that version, and the serving one stays until the new one passes its health check, so a rollback that fails changes nothing. Only that application moves, never the rest of its release. It prints the versions it moves between and the deployment it replaces.

POST /deployments/api/applications/{applicationId}/rollback with {version, reason} (HTTP 202 {applicationId, applicationName, environmentId, fromVersion, toVersion, deploymentId}). The application id is <environmentId>:<name>, the id the deployer lists each application by (GET /deployments/api/applications).

```
qits deployments rollback --application <applicationId> --reason <text> --version <version> [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <applicationId>` | Required. The application's id, <environmentId>:<name>, as the deployer lists it. |
| `--reason <text>` | Required. Why, in at most 500 characters. The deployer writes it to its audit log and its rollback event. |
| `--version <version>` | Required. The version to put back. It must have served this application in this environment before, and must not be the one serving now. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): one line. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments rollback --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-ci --version 2026.1120.90000 --reason "the newer version answers 500"
```

- HTTP 400: no version or reason, or a reason over 500 characters. HTTP 404: the id names no environment, or nothing was ever deployed for it. HTTP 409: the version never served there or is the one serving now (the answer names the versions that did serve), it updates stop-first or declares no deployment at that version, it is the deployer itself, a deployment or a database move of it is still in flight, or nothing of it is ACTIVE. HTTP 502: the git host could not be read. Each is exit 1, and nothing was queued.
- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments redeploy

Deploy one application in one environment again at the version it is serving, with its current settings: how a `qits deployments settings set` reaches a running application without a new release. No build: the deployer queues an ordinary deployment of that version, and only that application moves, never the rest of its release. It prints the version and the deployment it queued.

POST /deployments/api/applications/{applicationId}/redeploy (HTTP 202 {applicationId, applicationName, environmentId, deploymentId, version}). With --environment the id is looked up in GET /deployments/api/applications first.

```
qits deployments redeploy --application <application> [--deployments-url <url>] [--environment <environment>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it (qits-ci) together with --environment, or its id alone, <environmentId>:<name>. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `--environment <environment>` | The environment's name: dev. Leave it out when --application is the id. |
| `-o, --output table\|json` | table (the default): one line. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments redeploy --application qits-ci --environment dev
qits deployments redeploy --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-ci
```

- HTTP 400: not an application id. HTTP 404: the id names no environment, or nothing was ever deployed for it. HTTP 409: a deployment or a database move of it is still in flight, nothing of it is ACTIVE, or it is the deployer itself. Each is exit 1, and nothing was queued.
- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments retire

Remove one application in one environment that nothing replaces. The deployer removes its swarm service, its catalogue row, its settings and its idp client (unless a setting still names that client), and marks its deployments DECOMMISSIONED. It keeps its databases and volumes. A rollback does not undo it: only a new release of its repository deploys the application again, and its settings are gone. It prints the service it removes.

POST /deployments/api/applications/{applicationId}/retire (HTTP 202 {applicationId, applicationName, environmentId, serviceName, deploymentId, previousStatus}). The deployer does the work after it answers; `qits deployments` listings show the result. With --environment the id is looked up in GET /deployments/api/applications first.

```
qits deployments retire --application <application> [--deployments-url <url>] [--environment <environment>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it (qits-stt) together with --environment, or its id alone, <environmentId>:<name>. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `--environment <environment>` | The environment's name: dev. Leave it out when --application is the id. |
| `-o, --output table\|json` | table (the default): one line. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments retire --application qits-stt --environment dev
qits deployments retire --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-stt
```

- Calling it again on a retired application finishes what was left.
- HTTP 400: not an application id. HTTP 404: nothing was ever deployed for it, or its environment is gone. HTTP 409: a deployment of it is still in flight, or it is the deployer itself. Each is exit 1, and nothing was queued.
- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments decommission

Retire what is left of one application in one environment and DELETE FOR GOOD the packages its repositories published: images, maven, npm and the other artifacts in qits-artifacts. Nothing restores them. The deployer marks its deployments DECOMMISSIONED and purges the artifacts of every repository its release ledger knows, plus each --repository. It prints what it deleted.

POST /deployments/api/applications/{applicationId}/decommission with {"repositories": [...]} (HTTP 200 {applicationId, applicationName, environmentId, currentDeploymentId, previousStatus, decommissionedIds, removedArtifacts}). With --environment the id is looked up in GET /deployments/api/applications first; after `retire` that listing no longer has the application, so give its id. `qits deployments decommissions` shows every run.

```
qits deployments decommission --application <application> [--deployments-url <url>] [--environment <environment>] [--output table|json] [--repository <repository>...]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it (qits-stt) together with --environment, or its id alone, <environmentId>:<name>. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `--environment <environment>` | The environment's name: dev. Leave it out when --application is the id. |
| `-o, --output table\|json` | table (the default): one line and the deleted artifacts. json: the service's answer, pretty-printed. |
| `--repository <repository>...` | A repository whose published artifacts are the application's too, by name. Repeat it for more. The repositories the release ledger knows are purged without it. |

### Examples

```
qits deployments decommission --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-stt --repository qits-stt-service
qits deployments decommission --application qits-stt --environment dev
```

- The deleted packages are gone for good. Run it only for an application nothing will deploy again.
- Calling it again retries a purge that failed; it deletes nothing a first run already deleted.
- HTTP 400: not an application id, or not a repository name. HTTP 404: nothing was ever deployed for it. HTTP 409: it is still deployed, or a deployment of it is in flight. HTTP 502: retired, but qits-artifacts could not purge; call it again. Each is exit 1.
- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments decommissions

List every decommission run of one application in one environment, oldest first: who ran it, the repositories it purged, and the artifacts it deleted, or why the purge failed.

GET /deployments/api/applications/{applicationId}/decommissions (HTTP 200 {decommissions: [{id, applicationName, environmentId, actor, decommissionedAt, repositories, purgeOutcome, removed, failureDetail}]}). With --environment the id is looked up in GET /deployments/api/applications first; after `retire` that listing no longer has the application, so give its id.

```
qits deployments decommissions --application <application> [--deployments-url <url>] [--environment <environment>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <application>` | Required. The application, as qits-deployments names it (qits-stt) together with --environment, or its id alone, <environmentId>:<name>. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `--environment <environment>` | The environment's name: dev. Leave it out when --application is the id. |
| `-o, --output table\|json` | table (the default): one row per run. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments decommissions --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-stt
```

- An application with no run on record lists none. HTTP 400: not an application id.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments resolver-drift

Show which private services resolve through other DNS servers than a deployment would hand them now: the resolver applications the deployer prefers, the --dns list it hands out, and per service its live list and what its next deployment does. The last lines count the services per verdict.

Verdicts: match (nothing to do), rolling (the next deployment moves the resolvers by a rolling update), recreate (the next deployment recreates the service), none (no --dns at all: a resolver such as qits-dns, or created while no resolver was found), unreadable (the inspect failed), unknown (no list to compare with; `why` says why).

Sends GET /deployments/api/resolver-drift. A container gets its resolvers when it is created or updated, so a changed resolver setting reaches each service only with its own next deployment; this shows which still wait for it. `align` moves the rolling ones now.

### Examples

```
qits deployments resolver-drift
qits deployments resolver-drift -o json
```

- HTTP 503: this deployer hands out no resolvers (it does not run on swarm).
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments resolver-drift align

Move every private service the drift report marks rolling onto the wanted resolver list now, by a rolling update, instead of waiting for each one's next deployment. Services with another verdict are left as they are: a recreate still waits for its own deployment.

Sends POST /deployments/api/resolver-drift/align (HTTP 202). The move is queued on the deploy worker, so the answer is the report as it stood before the move, printed like `qits deployments resolver-drift`: the services marked rolling are the ones it moves. Run `qits deployments resolver-drift` again later to see them match.

```
qits deployments resolver-drift align [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): the report, a table and a count per verdict. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments resolver-drift align
qits deployments resolver-drift align -o json
```

- HTTP 503: this deployer hands out no resolvers (it does not run on swarm); nothing was queued.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system; qits:agent is refused.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments applications

List every application the deployer deploys, one row per environment it is in: its name, the environment's name and id, the repository it is built from, the branch an environment build follows, and when it was first deployed there.

GET /deployments/api/applications (HTTP 200 {applications: [{id, repoId, name, environmentId, environmentName, availableOnEnv, branch, healthPath, createdAt}]}). An application's id is <environmentId>:<name>, what `rollback`, `decommission` and `decommissions` take; the environment id is what `qits deployments list --environment` takes.

```
qits deployments applications [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): one row per application and environment. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments applications
qits deployments applications -o json
```

- An application in no environment shows - there.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits deployments list

List one environment's deployments: each application's deployments with their version, status, start and finish, and the detail of a failure.

GET /deployments/api/deployments?environmentId=<id> (HTTP 200 {deployments: [{id, applicationId, applicationName, version, commitSha, runId, status, containerName, detail, createdAt, finishedAt, retiredSettings}]}). `qits deployments applications` shows each environment's id.

```
qits deployments list --environment <environmentId> [--deployments-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--environment <environmentId>` | Required. The environment's id, as `qits deployments applications` shows it. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): one row per deployment. json: the service's answer, pretty-printed. |

### Examples

```
qits deployments list --environment 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f
qits deployments list --environment 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f -o json
```

- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits egress

Outbound access through qits-egress. grants reads the routes a repository has declared it needs; forward carries this machine's outbound connections to the egress proxy.

## qits egress grants

The outbound routes a repository has declared it needs, in its own .config/qits/egress.yml, read off the version qits-deployments has deployed. This only reads what was declared; it never grants or changes one.

### Notes

- --output and --deployments-url may come before or after the command.

## qits egress grants list

List every repository's declared egress grants: each route's principal, name, target, the secret it is injected with, how it is injected, its methods and the version it was declared at.

A repository the deployer could not read the declaration of (a bad egress.yml, a version it has not deployed) shows under Refused instead, with the reason.

```
qits egress grants list [--application <application>] [--deployments-url <url>] [--output table|json] [--principal <principal>]
```

| Name | What it does |
|---|---|
| `--application <application>` | Shorthand for --principal application:<application>. |
| `--deployments-url <url>` | The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, else the session's idp address with `idp` swapped for `deployments`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--principal <principal>` | Only this principal's routes, an exact match: application:qits-ci, or project:<project id>. |

### Examples

```
qits egress grants list
qits egress grants list --principal application:qits-ci
qits egress grants list --principal project:00000000-0000-4000-8000-000000000001
qits egress grants list --application qits-ci
qits egress grants list -o json
```

- --principal filters the table on an exact match; --application is shorthand for --principal application:<application>. The service always answers every repository.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits egress forward

Listen on a local address and carry every connection to qits-egress's proxy, at its own host, over a WebSocket of its own. Point a tool's HTTPS_PROXY and HTTP_PROXY at the listener: the proxy decides what may go out, and names this credential as the caller.

Each connection's upgrade carries this home's bearer (QITS_TOKEN in a workspace, else the session). A refused upgrade (401, 403) closes that connection and prints one line on stderr; the listener goes on. It dials through no proxy but the network-access companion, and that only on a workstation. Notes go to stderr. Runs until SIGINT or SIGTERM.

```
qits egress forward [--listen <host:port>] [--url <wss url>]
```

| Name | What it does |
|---|---|
| `--listen <host:port>` | The local address to listen on. Default: 127.0.0.1:3128. Port 0 takes a free one, named on stderr. |
| `--url <wss url>` | The forward door. Default: wss://egress.qits.<QITS_DOMAIN>/egress/api/forward, from QITS_EGRESS_URL or the session's idp address with `idp` swapped for `egress`. |

### Examples

```
qits egress forward
qits egress forward --listen 127.0.0.1:3128
curl -x http://127.0.0.1:3128 https://example.com
```

- Any qits bearer may open a forward; what goes through it is decided per request by the proxy.

### Exit codes

- `0` Stopped by SIGINT or SIGTERM.
- `1` The listening address cannot be taken.
- `2` --listen or --url cannot be read, not signed in, or the session ended.

## qits maintenance

Jobs of qits-maintenance: bump shows how one job went, bumps lists every owed version bump and where it stands, sbom lists an artifact's released versions and their SBOM ingestion, artifacts lists every released artifact at its newest version, and adoption shows how far the libraries' releases got adopted.

### Notes

- --project, --repository, --output and --maintenance-url may come before or after the command.

## qits maintenance bump

Show one qits-maintenance job: its mode, status, the sentence about how it went, and the commit it left.

```
qits maintenance bump [--maintenance-url <url>] [--output table|json] [--project <project>] [--repository <repository>] <id>
```

| Name | What it does |
|---|---|
| `<id>` | The job's id, as the request printed it. |
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `-o, --output table\|json` | table (the default): one line per field. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits maintenance bump 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f
```

- Run it again to follow a job: REQUESTED and RUNNING are not finished.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits maintenance bumps

List the owed version bumps: every repository owed a bump, whether a release request carries it (IN FLIGHT), it waits on other owed repositories (WAITING), or it waits for room (OWED), and what its bump moves.

GET /maintenance/api/bumps/standing (HTTP 200, {outcome, summary, capacity, free, owed, held, standing:[{repository, reason, blockedBy, changes}]}). The first line is the dispatcher's own sentence; -o json is the whole answer.

```
qits maintenance bumps [--maintenance-url <url>] [--output table|json] [--project <project>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `-o, --output table\|json` | table (the default): one line per field. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits maintenance bumps
qits maintenance bumps -o json
```

- A row's CHANGES names its first change and how many more there are.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits maintenance sbom

One artifact's released versions and whether qits-maintenance has read each one's SBOM. `versions` lists them; `reread` queues a fresh read of one.

## qits maintenance sbom versions

List one artifact's released versions, newest first, and whether qits-maintenance has read each one's SBOM.

```
qits maintenance sbom versions --ecosystem <maven|npm|docker|daemon> --name <name> [--maintenance-url <url>] [--output table|json] [--project <project>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--ecosystem <maven\|npm\|docker\|daemon>` | Required. The package ecosystem. |
| `--name <name>` | Required. The artifact's name, as the ecosystem spells it (eu.wohlben.qits:qits-eventstream). |
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `-o, --output table\|json` | table (the default): one line per field. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits maintenance sbom versions --ecosystem maven --name eu.wohlben.qits:qits-eventstream
```

- Empty means the platform has never seen a released version of this artifact.
- STATUS is PENDING, INGESTED, MISSING or FAILED; `sbom reread` queues a fresh read of a FAILED or MISSING one.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits maintenance sbom reread

Queue a fresh read of one released version's SBOM.

The read happens asynchronously: this only queues it and prints the job's id. Run `qits maintenance sbom versions` again, once it has had time to run, to see the result.

```
qits maintenance sbom reread --ecosystem <maven|npm|docker|daemon> --name <name> --version <version> [--maintenance-url <url>] [--output table|json] [--project <project>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--ecosystem <maven\|npm\|docker\|daemon>` | Required. The package ecosystem. |
| `--name <name>` | Required. The artifact's name, as the ecosystem spells it (eu.wohlben.qits:qits-eventstream). |
| `--version <version>` | Required. The released version to read again. |
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `-o, --output table\|json` | table (the default): one line per field. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits maintenance sbom reread --ecosystem maven --name eu.wohlben.qits:qits-eventstream --version 2026.811.1
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits maintenance artifacts

List the released artifacts: every package, image and daemon the platform's repositories publish, at its newest released version, with the repository that releases it, when, how far its SBOM got, how many repositories pin it and how many of those are behind.

GET /maintenance/api/artifacts (HTTP 200, a list of {ecosystem, name, repository, version, latest, occurredAt, sbomStatus, dependentCount, behindCount}). With --repository the table keeps that repository's artifacts only; -o json is the whole answer. `qits maintenance sbom versions` lists one artifact's older versions.

```
qits maintenance artifacts [--maintenance-url <url>] [--output table|json] [--project <project>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `-o, --output table\|json` | table (the default): one line per field. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits maintenance artifacts
qits maintenance artifacts --repository qits-eventstream-javalib
qits maintenance artifacts -o json
```

- SBOM is PENDING, INGESTED, MISSING or FAILED.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits maintenance adoption

How far the libraries' releases got adopted. `latest` lists each library's newest release and how many downstream repositories adopted it; `release` follows one release through every downstream repository.

## qits maintenance adoption latest

List each library's newest release and how far it got: how many of the repositories downstream of it adopted it, of how many there are.

GET /maintenance/api/adoption/latest (HTTP 200, {repositories:[{repository, catalogId, version, adopted, adopters}]}). --project narrows it to that project's libraries; -o json is the whole answer.

```
qits maintenance adoption latest [--maintenance-url <url>] [--output table|json] [--project <project>] [--repository <repository>]
```

| Name | What it does |
|---|---|
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `-o, --output table\|json` | table (the default): one line per field. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits maintenance adoption latest
qits maintenance adoption latest --project qits
qits maintenance adoption latest -o json
```

- A library no repository consumes is not listed.
- `qits maintenance adoption release <repository> <version>` shows who has not adopted it yet.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits maintenance adoption release

Follow one release through every repository downstream of it: whether each one adopted it, how far downstream it is, which repositories it reaches it through, and the version of it that adopted the release.

GET /maintenance/api/adoption/by-release (HTTP 200, {repository, catalogId, version, packages:[{ecosystem, name}], adopters:[{repository, catalogId, repositoryStatus, archetype, depth, via, state, adoptedVersion, adoptedAt}]}). -o json is the whole answer.

```
qits maintenance adoption release [--maintenance-url <url>] [--output table|json] [--project <project>] [--repository <repository>] <repository> <version>
```

| Name | What it does |
|---|---|
| `<repository>` | The repository that released it, by name (qits-eventstream-javalib). |
| `<version>` | The released version. |
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `-o, --output table\|json` | table (the default): one line per field. json: the service's answer, pretty-printed. |
| `--project <project>` | The project: its id, slug or name. |
| `--repository <repository>` | The repository: its id or name. |

### Examples

```
qits maintenance adoption release qits-eventstream-javalib 2026.1217.120000
qits maintenance adoption release qits-ui-components-jslib 2026.1216.90000 -o json
```

- STATE is ADOPTED or PENDING. DEPTH 1 consumes the release itself; deeper ones reach it through the repositories VIA names.
- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits userflows

What a repository's UI sets off on the platform: trace shows, for each UI interaction, the calls it makes, the calls behind them and the domain event names they publish.

### Notes

- --output and --maintenance-url may come before or after the command.

## qits userflows trace

A trace is what one UI interaction of a repository sets off on the platform, as an indented tree: each call the interaction makes, the calls the provider makes in turn to answer it, and each domain event the provider publishes, with the calls that react to it. The calls and the reactions come from the consumer pacts deployed now, where each interaction names what triggered it (a UI interaction, a door being answered, an event); the event names come from each provider's golden masters, which record what every door publishes while it answers.

```
qits userflows trace --consumer <repository> [--interaction <slug>] [--maintenance-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--consumer <repository>` | Required. The repository whose UI interactions are traced, by name: qits-landing-app. |
| `--interaction <slug>` | One UI interaction, by its slug: transition-work-status. Without it, all of them. |
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `-o, --output table\|json` | table (the default): one indented tree per interaction. json: the service's answer, pretty-printed. |

### Examples

```
qits userflows trace --consumer qits-landing-app --interaction transition-work-status
qits userflows trace --consumer qits-landing-app -o json
```

- A line is METHOD PROVIDER OPERATION. `calls` marks a call the provider above makes, `publishes` an event it publishes, and `->` a call that reacts to that event, with the reacting repository in brackets.
- `events not recorded`: the provider's golden masters do not record what it publishes, so the trace cannot say whether it publishes anything.
- `(cycle)`: the call or event is already on the path above and is not followed again.
- `via <repository>`: a library makes the call on the service's behalf.
- `unresolved: <reason>`: a pact or golden master could not be read and the trace stops there. Reasons that belong to no single call are listed after the trees.
- Without --interaction every UI interaction of the repository is traced. A repository the platform does not know has none.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits orchestrator

The technical processes of qits-orchestrator, such as garbage collection, the manifest scan and the SBOM check: list them with their steps, list one kind's past and current executions, start one (or a dry rehearsal where the kind offers it), and show one with its steps and what each step asked and was answered.

### Notes

- Reading takes qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent. Starting takes the same roles, but a commissioned agent (qits:agent alone) may start only the kinds open to one.
- --output and --orchestrator-url may come before or after the command.

## qits orchestrator processes

List every technical process the orchestrator knows: its kind, its name, whether it offers a dry rehearsal, and how many steps it has. -o json adds each one's description and its steps with their targets and dependencies.

```
qits orchestrator processes [--orchestrator-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--orchestrator-url <url>` | The orchestrator service's base URL, without /orchestrator. Default: QITS_ORCHESTRATOR_URL, else the session's idp address with `idp` swapped for `orchestrator`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits orchestrator processes
qits orchestrator processes -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits orchestrator runs

List one kind's executions, newest first: id, status, what started it (a person or the schedule), whether it was a dry rehearsal, when it started and ended, and its summary.

```
qits orchestrator runs --kind <kind> [--limit <n>] [--orchestrator-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--kind <kind>` | Required. The process's kind, as the processes listing names it: gc, scan, sbom-check. |
| `--limit <n>` | At most this many, newest first. Default: the service's, 20. |
| `--orchestrator-url <url>` | The orchestrator service's base URL, without /orchestrator. Default: QITS_ORCHESTRATOR_URL, else the session's idp address with `idp` swapped for `orchestrator`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits orchestrator runs --kind scan
qits orchestrator runs --kind gc --limit 5 -o json
```

- Without --limit the service answers its default, 20. An unknown kind is HTTP 404.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits orchestrator start

Start an execution of one process now, beside its schedule, and print its id. With --dry-run it rehearses: every step asks its target what it would do and changes nothing, for the kinds that offer that.

```
qits orchestrator start --kind <kind> [--dry-run] [--orchestrator-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--kind <kind>` | Required. The process's kind, as the processes listing names it: gc, scan, sbom-check. |
| `--dry-run` | Rehearse: plan every step and change nothing. Only for a kind that offers it. |
| `--orchestrator-url <url>` | The orchestrator service's base URL, without /orchestrator. Default: QITS_ORCHESTRATOR_URL, else the session's idp address with `idp` swapped for `orchestrator`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits orchestrator start --kind scan
qits orchestrator start --kind gc --dry-run
```

- Refusals: 400 a dry rehearsal of a kind without one, 403 a kind not open to the caller (a commissioned agent may not start scan or sbom-check), 404 an unknown kind, 409 one of that kind is still active.
- Follow it with `qits orchestrator run --id <id>` until its status is no longer RUNNING.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits orchestrator run

Show one execution: its status, trigger and summary, and each of its steps with its status, target, HTTP status and summary. With --step, that one step whole, with the request it sent and the response it got.

```
qits orchestrator run --id <run id> [--bodies] [--orchestrator-url <url>] [--output table|json] [--step <step id>]
```

| Name | What it does |
|---|---|
| `--id <run id>` | Required. The execution's id, as starting it printed it or the runs listing shows it. |
| `--bodies` | Include every step's request body and response. |
| `--orchestrator-url <url>` | The orchestrator service's base URL, without /orchestrator. Default: QITS_ORCHESTRATOR_URL, else the session's idp address with `idp` swapped for `orchestrator`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--step <step id>` | One step of it, by its id (internal.follow, artifacts.plan). |

### Examples

```
qits orchestrator run --id 00000000-0000-4000-8000-000000000001
qits orchestrator run --id 00000000-0000-4000-8000-000000000001 --bodies
qits orchestrator run --id 00000000-0000-4000-8000-000000000001 --step internal.follow
```

- Without --bodies the steps' request bodies and responses are left out (their size stays, as responseBytes); a gc execution's answers can be large. --step always has them.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits users

The people who sign in to the platform, on the idp: invite mints a register token, register spends one on a new username and shows the generated password once, list shows the users and their roles, subjects shows each user's subject id (what a toggle's user rule names), and delete removes one.

invite, list and delete need qits:admin; subjects needs qits:admin or the delivery desk; register needs only the token, and no sign-in.

### Notes

- --output and --idp-url may come before or after the command.

## qits users invite

Mint a register token for one new user, and print it.

The token registers one user, once, with the platform's bootstrap roles. It is printed alone on stdout and nowhere else: hand it to the person privately, and they run `qits users register`. Lost, it is simply never spent; mint another. Needs qits:admin.

```
qits users invite [--idp-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--idp-url <url>` | The idp's base URL, with /idp. Default: the session's idp; inside the platform https://idp.qits.<QITS_DOMAIN>/idp; for register with no session, QITS_IDP_URL, else the address `qits login` uses. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits users invite
qits users invite -o json
```

- -o json prints the idp's answer: the token's id, the token and when it was minted.
- Not served by the qits MCP server: the token would land in a transcript.

### Exit codes

- `0` Done.
- `1` The idp refused (HTTP 403: the caller is not qits:admin), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits users register

Spend a register token on a new username, and print the password the idp generated for it.

THE PASSWORD IS SHOWN ONLY THIS ONCE: it is printed alone on stdout, never written to a file or a log, and nobody can show it again. Store it before you do anything else. Needs no sign-in: the token is the credential. A refused username leaves the token unspent.

```
qits users register --token <token> [--idp-url <url>] [--output table|json] <username>
```

| Name | What it does |
|---|---|
| `<username>` | The new user's name. |
| `--token <token>` | Required. The register token `qits users invite` printed. This call spends it. |
| `--idp-url <url>` | The idp's base URL, with /idp. Default: the session's idp; inside the platform https://idp.qits.<QITS_DOMAIN>/idp; for register with no session, QITS_IDP_URL, else the address `qits login` uses. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits users register --token <token> jan
qits users register --token <token> jan -o json
```

- -o json prints {"username": ..., "password": ...} and nothing of the session the idp opens.
- Then sign in with `qits login`.
- Not served by the qits MCP server: the password would land in a transcript.

### Exit codes

- `0` Done.
- `1` The idp refused the token (unknown or spent) or the username (taken, or not a valid one), or cannot be reached.
- `2` Used wrongly.

## qits users list

List the users: name, when each registered, and their roles. Needs qits:admin.

```
qits users list [--idp-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--idp-url <url>` | The idp's base URL, with /idp. Default: the session's idp; inside the platform https://idp.qits.<QITS_DOMAIN>/idp; for register with no session, QITS_IDP_URL, else the address `qits login` uses. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits users list
qits users list -o json
```

### Exit codes

- `0` Done.
- `1` The idp refused (HTTP 403: the caller is not qits:admin), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits users subjects

List each user's subject id beside their name: the id a toggle's user rule names (`qits toggles set-rules`). People only; an agent's subject is its tok-... id. Needs qits:admin or the delivery desk.

```
qits users subjects [--idp-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--idp-url <url>` | The idp's base URL, with /idp. Default: the session's idp; inside the platform https://idp.qits.<QITS_DOMAIN>/idp; for register with no session, QITS_IDP_URL, else the address `qits login` uses. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits users subjects
qits users subjects -o json
```

### Exit codes

- `0` Done.
- `1` The idp refused (HTTP 403: the caller is neither qits:admin nor the delivery desk), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits users delete

Delete a user: their sign-ins and sessions go with them. Needs qits:admin, and nobody can delete themselves.

```
qits users delete [--idp-url <url>] [--output table|json] <username>
```

| Name | What it does |
|---|---|
| `<username>` | The user to delete. |
| `--idp-url <url>` | The idp's base URL, with /idp. Default: the session's idp; inside the platform https://idp.qits.<QITS_DOMAIN>/idp; for register with no session, QITS_IDP_URL, else the address `qits login` uses. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits users delete jan
```

### Exit codes

- `0` Done.
- `1` The idp refused: no such user (404), it is you (409), the caller is not qits:admin (403), or it cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits remembered-devices

Your remembered browsers at the idp: the browsers that sign back in without a password. list shows them, and revoke forgets one and ends every session it opened.

Only your own: the idp answers a person signed in with `qits login` (or a browser), and refuses any other credential, an agent's QITS_TOKEN among them, with 403.

### Notes

- --output and --idp-url may come before or after the command.

## qits remembered-devices list

List your remembered browsers: each one's id, its label (the browser it was remembered from), when it last signed in, when it expires, and which one this is.

CURRENT marks the browser the calling session was opened through; a CLI session has none.

```
qits remembered-devices list [--idp-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--idp-url <url>` | The idp's base URL, with /idp. Default: the session's idp; inside the platform https://idp.qits.<QITS_DOMAIN>/idp. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits remembered-devices list
qits remembered-devices list -o json
```

- -o json prints the idp's answer, with createdAt and absoluteExpiresAt too.
- Revoke one with `qits remembered-devices revoke --device <id>`.

### Exit codes

- `0` Done.
- `1` The idp refused (HTTP 403: the credential is not a person's `qits login` session), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits remembered-devices revoke

Forget one remembered browser: it signs in with a password again, and every session it opened ends now.

```
qits remembered-devices revoke --device <id> [--idp-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--device <id>` | Required. The device to forget: its id, from `qits remembered-devices list`. |
| `--idp-url <url>` | The idp's base URL, with /idp. Default: the session's idp; inside the platform https://idp.qits.<QITS_DOMAIN>/idp. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits remembered-devices revoke --device 6f1c2d3e-4a5b-4c6d-8e7f-0a1b2c3d4e5f
```

- The id is the ID column of `qits remembered-devices list`.

### Exit codes

- `0` Done.
- `1` The idp refused: no such device of yours (404), the credential is not a person's `qits login` session (403), or it cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits service-clients

The idp's service clients: one per platform service that declares idp:client. list shows each one's id, when it was created and when its secret was last rotated. Never a secret.

Reading needs qits:admin, qits:agent, qits:system, qits:admin-agent or qits:desk-admin.

### Notes

- --output and --idp-url may come before or after the command.

## qits service-clients list

List the idp's service clients, sorted by id: each one's id, when it was created, and when its secret was last rotated (- for never).

```
qits service-clients list [--idp-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--idp-url <url>` | The idp's base URL, with /idp. Default: the session's idp; inside the platform https://idp.qits.<QITS_DOMAIN>/idp. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits service-clients list
qits service-clients list -o json
```

- -o json prints the idp's answer, in the idp's order.

### Exit codes

- `0` Done.
- `1` The idp refused (HTTP 403: the caller holds none of the reading roles), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits signing-keys

The platform's Android signing key. show names the stored key by its fingerprint, generate makes it once, export writes it to a local directory. The key is never replaced.

## qits signing-keys show

Show the Android signing key the platform holds: its certificate fingerprint, whether it was generated or imported, when and by whom. Never the key itself.

```
qits signing-keys show [--output table|json] [--release-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default) or json: the service's answer. |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |

### Examples

```
qits signing-keys show
qits signing-keys show -o json
```

- Without a stored key it says so and exits 1.

### Exit codes

- `0` Done.
- `1` No key is stored, or the platform refused.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits signing-keys generate

Generate the platform's Android signing key, once: RSA 4096, a certificate valid 50 years, sealed at rest in qits-release. A key that is stored is never replaced.

Only a person's admin sign-in may do this; an agent's token is refused.

```
qits signing-keys generate [--release-url <url>] [--yes]
```

| Name | What it does |
|---|---|
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |
| `--yes` | Do not ask for the confirmation. |

### Examples

```
qits signing-keys generate
qits signing-keys generate --yes
```

- Without --yes it asks for a yes first; the answer comes from standard input.
- It prints the new key's fingerprint.

### Exit codes

- `0` The key was generated.
- `1` A key is stored already, the service has no sealing key, the platform refused, or the confirmation was not a yes.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits signing-keys export

Write the Android signing key to <dir>: qits-android-signing.p12 (a PKCS#12 keystore, alias qits-release) and qits-android-signing.password. Both are created readable by you alone (mode 0600), and an existing file is never overwritten.

The key is handed only to a person who names its fingerprint: type it back when asked, or pass it with --confirm. Every export is recorded with your name. An agent's token is refused.

```
qits signing-keys export --out <dir> [--confirm <sha256>] [--release-url <url>]
```

| Name | What it does |
|---|---|
| `--out <dir>` | Required. Where the two files are written, created when missing. |
| `--confirm <sha256>` | The stored key's fingerprint, as `qits signing-keys show` prints it. Without it you are asked to type it. |
| `--release-url <url>` | The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp gives https://release.qits.<QITS_DOMAIN>). |

### Examples

```
qits signing-keys export --out ~/keys
qits signing-keys export --out ~/keys --confirm 17:AF:43:...
```

- --out is created when it is missing.
- The paths written are printed.

### Exit codes

- `0` Both files were written.
- `1` No key is stored, the fingerprint did not match, a file exists already, the platform refused or --out could not be written.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits events

Print qits-events domain events as they happen, one JSON object per line on stdout. Use it to watch the platform: release requests (ReleaseRequestStateChanged) and their steps (ReleaseRequestStepChanged). To wait for something, do not keep this running: declare it with `qits wait` and end your turn.

Each line is the event with its payload read as JSON. Live only: the stream has no replay, so start it before the thing you wait for; events that happen while it reconnects are missed. Notes go to stderr. Stops on SIGINT or SIGTERM.

```
qits events [--events-url <url>] [--filter <names>]
```

| Name | What it does |
|---|---|
| `--events-url <url>` | The events service's base URL, without /events. Default: QITS_EVENTS_URL, else the session's idp address with `idp` swapped for `events`. |
| `--filter <names>` | Which events, as services subscribe to them: exact event names, comma-separated (for example ReleaseRequestStateChanged,EntityTransitioned), or * for every event. No patterns. Default: *. |

### Examples

```
qits events --filter=ReleaseRequestStateChanged,ReleaseRequestStepChanged
qits events --filter=ReleaseRequestStateChanged | jq -r '.payload'
```

--filter takes exact event names. A pattern such as Build* is refused.

### Exit codes

- `0` Stopped by SIGINT or SIGTERM, or stdout was closed.
- `1` The platform refused the stream (401, 403 or another 4xx).
- `2` Used wrongly (for example a pattern in --filter), not signed in, or the session ended.

## qits events query

Print the qits-events domain events that already happened in a window of time, oldest first, from the events log. It answers with what exists when it is called and never waits for a new event; `qits events` is the live form.

The window is --since to --until, both inclusive; --since is an hour ago and --until is now unless given. When more than --limit events fall in it, the newest --limit are kept. The text form starts with a line giving the window as two absolute instants, then prints one JSON object per event, the same line `qits events` prints, and ends with a line saying so when the answer was cut. -o json prints one object: {"events": [...], "truncated": true|false, "window": {"since": ..., "until": ...}}.

```
qits events query [--events-url <url>] [--filter <names>] [--limit <n>] [--output <text|json>] [--since <time>] [--until <time>]
```

| Name | What it does |
|---|---|
| `--events-url <url>` | The events service's base URL, without /events. Default: QITS_EVENTS_URL, else the session's idp address with `idp` swapped for `events`. |
| `--filter <names>` | Which events: exact event names, comma-separated (for example ReleaseRequestStateChanged,EntityTransitioned), or * for every event. No patterns. Default: *. |
| `--limit <n>` | At most this many, 1 to 1000. When more match, the newest are kept. Default: 100. |
| `-o, --output <text\|json>` | text: the window, then one line per event (the default). json: one object with the events, whether the answer was cut, and the window. |
| `--since <time>` | Where the window starts, inclusive: an ISO-8601 instant (2026-10-01T18:00:00Z) or a time back from now, a whole number with s, m, h or d (90s, 15m, 2h, 7d). Default: 1h. |
| `--until <time>` | Where the window ends, inclusive, in the same two forms. A time after now is taken as now. Default: now. |

### Examples

```
qits events query --filter=ReleaseRequestStepChanged --since 1d
qits events query --filter=ReleaseRequestChanged --since 2026-10-01T18:00:00Z --until 2026-10-01T19:00:00Z
qits events query --since 15m -o json | jq -r '.events[].name'
```

--filter takes exact event names, as `qits events` does. A pattern such as Build* is refused.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (a pattern in --filter, a time that cannot be read, --since after --until, a --limit outside 1..1000), not signed in, or the session ended.

## qits observe

Print what qits-observability takes in (logs, spans with their events, metrics) as it arrives. Use it to watch a service's errors or to follow one trace live. The service applies the filters and sends only the records that match.

Each --filter is one group of conditions, separated by spaces, that must all hold. A record that fits any group is printed. Live only: records that arrive while it reconnects are missed. Notes go to stderr. Stops on SIGINT or SIGTERM.

Conditions: F=V equal and F^=V starts with (both match case: status=ERROR, not status=error), F~V contains (any case), F? present, !F absent, level>=V severity at or above V (TRACE, DEBUG, INFO, WARN, ERROR, FATAL or 1-24).

Fields: kind service trace span level body name status event attr.<key> resource.<key>. attr.<key> is the record's own attribute, resource.<key> its resource's. Quote a value that holds spaces: body~"connection refused".

Subcommands read what the buffer holds now and do not wait: query searches it with these filters, sources lists its buckets, and errors, slow-spans and metrics sum up one bucket. issues reads the stored error issues, which outlive the buffer, and memory each service's container memory peak, limit and OOM kills over the last days.

```
qits observe [--filter <conditions>...] [--observability-url <url>] [--output <text|json>]
```

| Name | What it does |
|---|---|
| `--filter <conditions>...` | Required. One group of conditions, for example 'kind=log level>=ERROR'. Give it again for another group. '*' streams every record. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: one line per record (the default). json: each record's frame as the service sends it, one per line. |

### Examples

```
qits observe --filter 'kind=log level>=ERROR' --filter 'kind=span event=exception'
qits observe --filter 'service^=qits-ci kind=log body~"connection refused"'
qits observe --filter 'trace=4bf92f3577b34da6a3ce929d0e0e4736'
qits observe --filter 'kind=log level>=WARN' -o json | jq -r .record.body
qits observe --filter 'service=qits-ci-daemon'
qits observe --filter 'service=qits-ci-daemon resource.qits.ci.run_id=5f2c0a9e-1b7d-4c2e-9a41-3d8e6f0b2c17'
```

- A span's exception is an event of the span: event=exception finds it. attr.exception.type? matches logs only.
- F=V and F^=V match case: status=ERROR, not status=error. F~V ignores case.
- level takes >= only (level>=WARN), and only logs have a level.
- --filter '*' streams every record, which can be a lot.
- The stream and the subcommands take qits:admin, qits:admin-agent, qits:desk-admin or qits:agent, but for issues dismiss, which qits:agent may not.

### Exit codes

- `0` Stopped by SIGINT or SIGTERM, or stdout was closed.
- `1` The platform refused the socket (401, 403 or another 4xx).
- `2` A --filter cannot be read or the service refused the filters, not signed in, or the session ended.

## qits observe query

Print the logs, spans and metrics qits-observability still holds for a window of time, oldest first, filtered as `qits observe` filters. It answers with what the service holds when it is called and never waits for a new record; `qits observe` is the live form.

The window is --since to --until, both inclusive; --since is an hour ago and --until is now unless given. A record is in the window by its own time: a log's time, a span's start. A metric keeps only its latest point, so a metric is found only when that point is in the window. When more than --limit records match, the newest --limit are kept.

The service keeps a bounded buffer, not a history. When the window starts before the oldest record it still holds, a note on stderr says so: an empty answer there is not proof that nothing happened.

The text form starts with a line giving the window as two absolute instants, then prints one line per record, the line `qits observe` prints, and ends with a line saying so when the answer was cut. -o json prints one object: {"records": [...], "truncated": true|false, "window": {"since": ..., "until": ...}}, each record the frame the live stream sends.

--filter takes the conditions and fields `qits observe` takes; see `qits observe --help`.

```
qits observe query --filter <conditions>... [--limit <n>] [--observability-url <url>] [--output <text|json>] [--since <time>] [--source <key>] [--until <time>]
```

| Name | What it does |
|---|---|
| `--filter <conditions>...` | Required. One group of conditions, for example 'kind=log level>=ERROR'. Give it again for another group. '*' matches every record. |
| `--limit <n>` | At most this many, 1 to 1000. When more match, the newest are kept. Default: 100. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: the window, then one line per record (the default). json: one object with the records, whether the answer was cut, and the window. |
| `--since <time>` | Where the window starts, inclusive: an ISO-8601 instant (2026-10-01T18:00:00Z) or a time back from now, a whole number with s, m, h or d (90s, 15m, 2h, 7d). Default: 1h. |
| `--source <key>` | Only this source's records: a key such as _service/qits-ci. Default: every source. |
| `--until <time>` | Where the window ends, inclusive, in the same two forms. A time after now is taken as now. Default: now. |

### Examples

```
qits observe query --filter 'kind=log level>=ERROR' --since 2h
qits observe query --filter 'trace=4bf92f3577b34da6a3ce929d0e0e4736' --since 1d --limit 1000
qits observe query --filter 'kind=span status=ERROR' --source _service/qits-ci -o json
```

- --source takes a key as the service's telemetry sources list it (_service/<name>, a repository or a workspace). Without it every source is searched.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (a --filter that cannot be read or that the service refused, a time that cannot be read, --since after --until, a --limit outside 1..1000), not signed in, or the session ended.

## qits observe sources

List the buckets qits-observability holds telemetry in: each one's key, kind (SERVICE, WORKSPACE or UNSCOPED), label, repository and workspace ids, and how many spans, logs and metric series it holds.

Reads GET /observability/api/telemetry/sources. The key is what --source takes; pass it back as it is.

```
qits observe sources [--observability-url <url>] [--output <text|json>]
```

| Name | What it does |
|---|---|
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |

### Examples

```
qits observe sources
qits observe sources -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits observe errors

Recent errors in one bucket, grouped by trace: spans with an error status, their exception events with stack traces, and ERROR logs. Start here when a failure needs explaining; follow a trace with `qits observe query --filter 'trace=<id>'`.

Reads GET /observability/api/telemetry/errors. The table shows each trace, its service, how many error spans and logs it has, and the first message; -o json has every span, event and log in full.

```
qits observe errors [--limit <n>] [--observability-url <url>] [--output <text|json>] [--repository-id <id>] [--service <name>] [--since-minutes <n>] [--source <key>] [--workspace-id <id>]
```

| Name | What it does |
|---|---|
| `--limit <n>` | At most n traces, 1 to 1000. Default: 200. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |
| `--repository-id <id>` | With --workspace-id, the bucket of one workspace: its repository's id. |
| `--service <name>` | Only records of this service.name. |
| `--since-minutes <n>` | Only errors received in the last n minutes. Default: everything buffered. |
| `--source <key>` | The bucket: a key as `qits observe sources` lists it, such as _service/qits-ci. Wins over --repository-id and --workspace-id. |
| `--workspace-id <id>` | With --repository-id, the bucket of one workspace: its id. |

### Examples

```
qits observe errors --source _service/qits-ci --since-minutes 30
qits observe errors --repository-id <repo> --workspace-id <workspace> -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example a --limit above 1000, HTTP 400), or cannot be reached.
- `2` Used wrongly (for example no bucket named), not signed in, or the session ended.

## qits observe slow-spans

Spans in one bucket that took at least --threshold-ms, slowest first: duration, service, span name, status and trace.

Reads GET /observability/api/telemetry/slow-spans. -o json has each span's attributes and events too.

```
qits observe slow-spans [--limit <n>] [--observability-url <url>] [--output <text|json>] [--repository-id <id>] [--service <name>] [--since-minutes <n>] [--source <key>] [--threshold-ms <ms>] [--workspace-id <id>]
```

| Name | What it does |
|---|---|
| `--limit <n>` | At most n spans, 1 to 1000. Default: 200. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |
| `--repository-id <id>` | With --workspace-id, the bucket of one workspace: its repository's id. |
| `--service <name>` | Only records of this service.name. |
| `--since-minutes <n>` | Only spans received in the last n minutes. Default: everything buffered. |
| `--source <key>` | The bucket: a key as `qits observe sources` lists it, such as _service/qits-ci. Wins over --repository-id and --workspace-id. |
| `--threshold-ms <ms>` | The shortest duration to list, in milliseconds. Default: 500. |
| `--workspace-id <id>` | With --repository-id, the bucket of one workspace: its id. |

### Examples

```
qits observe slow-spans --source _service/qits-ci --threshold-ms 1000
qits observe slow-spans --repository-id <repo> --workspace-id <workspace> --since-minutes 10
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example a --limit above 1000, HTTP 400), or cannot be reached.
- `2` Used wrongly (for example no bucket named), not signed in, or the session ended.

## qits observe metrics

The latest value of every metric series in one bucket: name, type, value, unit, service and the series' attributes. Gauges, counters and histograms alike, with no maths over time. TYPE is GAUGE, COUNTER, UP_DOWN_COUNTER, HISTOGRAM or EXPONENTIAL_HISTOGRAM and, for the sums and histograms, the temporality (CUMULATIVE or DELTA) follows it; -o json has the histogram fields too (count, sum, min, max, bounds, counts).

Reads GET /observability/api/telemetry/metrics.

With --history it prints the values the buffer holds over time instead: every point of the series of --name, oldest first, one block per series. --attr narrows to the series with that attribute (repeatable, all must match). Reads GET /observability/api/telemetry/metrics/series.

```
qits observe metrics [--attr <key=value>...] [--history] [--name <metric>] [--observability-url <url>] [--output <text|json>] [--repository-id <id>] [--service <name>] [--source <key>] [--workspace-id <id>]
```

| Name | What it does |
|---|---|
| `--attr <key=value>...` | With --history, only series whose attribute key has this value. Repeatable. |
| `--history` | Print the points of the series over time instead of the latest value. |
| `--name <metric>` | Only the series of this metric, by its exact name. Required with --history. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |
| `--repository-id <id>` | With --workspace-id, the bucket of one workspace: its repository's id. |
| `--service <name>` | Only records of this service.name. |
| `--source <key>` | The bucket: a key as `qits observe sources` lists it, such as _service/qits-ci. Wins over --repository-id and --workspace-id. |
| `--workspace-id <id>` | With --repository-id, the bucket of one workspace: its id. |

### Examples

```
qits observe metrics --source _service/qits-ci
qits observe metrics --source _service/qits-ci --name http.server.active_requests -o json
qits observe metrics --source _service/qits-ci --history --name http.server.request.duration --attr http.route=/invoices
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example no bucket named, or --history without --name), not signed in, or the session ended.

## qits observe issues

Stored error issues: every ERROR log of a platform service, folded by its fingerprint into one issue with a count, hourly counts, versions and a sample stack trace. An issue stays OPEN until a person dismisses it, and opens again when it recurs.

list reads the issues, show one issue in full and the tickets made from it, dismiss closes one.

## qits observe issues list

The stored error issues, the last seen first: fingerprint, state, service, how often it occurred, when it was last seen, and its title (exception type and message).

Reads GET /observability/api/error-issues. The fingerprint is what show and dismiss take.

```
qits observe issues list [--limit <n>] [--observability-url <url>] [--output <text|json>] [--service <name>] [--state <OPEN|DISMISSED|ALL>]
```

| Name | What it does |
|---|---|
| `--limit <n>` | At most n issues, 1 to 1000. Default: 200. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |
| `--service <name>` | Only issues of this service.name. |
| `--state <OPEN\|DISMISSED\|ALL>` | Only issues in this state, or ALL. Default: OPEN. |

### Examples

```
qits observe issues list
qits observe issues list --state ALL --service qits-ci
qits observe issues list --state DISMISSED -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example a --limit outside 1 to 1000), not signed in, or the session ended.

## qits observe issues show

One error issue in full: state, service, first and last version, code location, first and last seen, occurrences, regressions, who dismissed it, the hourly counts, the sample stack trace, and the tickets of --project made from it.

Reads GET /observability/api/error-issues/{fingerprint}, then the project's tickets that carry the fingerprint as errorIssue. -o json prints {"issue": ..., "tickets": [...]}.

```
qits observe issues show [--hours <n>] [--observability-url <url>] [--output <text|json>] [--project <project>] [--projects-url <url>] <fingerprint>
```

| Name | What it does |
|---|---|
| `<fingerprint>` | The issue's fingerprint, 32 hex characters. |
| `--hours <n>` | The hourly counts of the last n hours, 1 to 720. Default: 168. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |
| `--project <project>` | The project whose tickets made from the issue are shown: its id or its slug. Default: qits. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects`. |

### Examples

```
qits observe issues show 0123456789abcdef0123456789abcdef
qits observe issues show 0123456789abcdef0123456789abcdef --hours 24 -o json
```

- Make a ticket from an issue by naming its fingerprint as errorIssue in the ticket's payload:

```
echo '{"project":"qits","title":"...","ticketType":"BUG","impetus":"...","errorIssue":"<fingerprint>"}' | qits work create --archetype ticket
```

- One issue may have many tickets, for example a new one after a regression; show lists them all.
- When the tickets cannot be read, the issue is still shown, with a line saying so.

### Exit codes

- `0` Done.
- `1` The platform refused (for example an unknown fingerprint, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example a fingerprint that is not 32 hex characters), not signed in, or the session ended.

## qits observe issues dismiss

Dismiss an error issue: it is closed until its fingerprint occurs again, when it opens again as a regression and keeps its history.

Calls POST /observability/api/error-issues/{fingerprint}/dismiss. A person decides this: qits:admin, qits:admin-agent or qits:desk-admin may, and the agent credential (qits:agent) is refused with HTTP 403.

```
qits observe issues dismiss [--observability-url <url>] [--output <text|json>] <fingerprint>
```

| Name | What it does |
|---|---|
| `<fingerprint>` | The issue's fingerprint, 32 hex characters. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |

### Examples

```
qits observe issues dismiss 0123456789abcdef0123456789abcdef
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example the agent credential, HTTP 403, or an unknown fingerprint, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example a fingerprint that is not 32 hex characters), not signed in, or the session ended.

## qits observe rules

Metric rules: the thresholds a deployed repository declares over its own metrics, evaluated by qits-observability. A rule is OK, WARN or CRIT, has NO_DATA when its metric has not arrived, and is INVALID when it cannot be evaluated.

list reads the rules, not-OK first; show one rule with its transitions and evaluation points.

## qits observe rules list

The metric rules of every deployed repository, the ones that are not OK first: state, since when, repository, rule, the value, the warn and crit thresholds and the description. A last column says when a rule is warming up (its window is not covered yet), carries a note, or has an error.

Reads GET /observability/api/rules. The repository id and rule id are what show takes.

```
qits observe rules list [--observability-url <url>] [--output <text|json>] [--project <project>] [--projects-url <url>] [--repository-id <id>] [--state <OK|WARN|CRIT|NO_DATA|INVALID>]
```

| Name | What it does |
|---|---|
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |
| `--project <project>` | Only the rules of this project: its id or its slug. |
| `--projects-url <url>` | The projects service's base URL, without /projects, used to look a slug up. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects`. |
| `--repository-id <id>` | Only the rules of this repository (its id). |
| `--state <OK\|WARN\|CRIT\|NO_DATA\|INVALID>` | Only rules in this state. |

### Examples

```
qits observe rules list
qits observe rules list --project qits --state CRIT
qits observe rules list --repository-id <repo> -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example a --state that is none of the five), not signed in, or the session ended.

## qits observe rules show

One metric rule in full: its state and value, the metric it watches and how, its thresholds, the version that declared it, then its state transitions and the points of its recent evaluation (time, value, state), in the order the service sends them.

Reads GET /observability/api/rules/{repositoryId}/{ruleId}. -o json prints the service's answer: {"rule": ..., "transitions": [...], "points": [...]}.

```
qits observe rules show [--observability-url <url>] [--output <text|json>] <repositoryId> <ruleId>
```

| Name | What it does |
|---|---|
| `<repositoryId>` | The repository's id, as `qits observe rules list` shows it. |
| `<ruleId>` | The rule's id within its repository. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |

### Examples

```
qits observe rules show 00000000-0000-4000-8000-0000000000a1 latency-p95
qits observe rules show <repositoryId> <ruleId> -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example an unknown rule, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example a rule id with a slash), not signed in, or the session ended.

## qits observe memory

Container memory per service, from the daily memory table qits-observability keeps for 35 days: the limit in force, the peak anon memory over the last --days days (container.memory.anon, the process's own memory) and how much of the limit that is, the cgroup peak (container.memory.peak, which includes the page cache) and its day, the OOM kills and how often the limit was hit (memory.events max, which counts page cache reclaim too). Days kept before the table recorded anon memory show it as unknown. Every service container is read, Java and Go alike.

With --service, also that service's deployed versions (peak anon, cgroup peak, limit, kills and hits each) and its days. Reads GET /observability/api/memory; -o json prints the service's answer.

```
qits observe memory [--days <n>] [--limits] [--maintenance-url <url>] [--observability-url <url>] [--output <text|json>] [--repository <name>] [--service <name>]
```

| Name | What it does |
|---|---|
| `--days <n>` | How many UTC days back, today included: 1 to 35. Default: 10. |
| `--limits` | Instead of the daily table, qits-maintenance's memory-limit decision per deployed application (qits-3831): the declared limit, the ten-day working-set peak the rule judges, the headroom, and the decision (raise, lower, keep, held) with its reason. The rule's window is always ten days, so --days does not apply. --service narrows it to one application. Reads GET /maintenance/api/memory-limits. |
| `--maintenance-url <url>` | With --limits, the maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`. |
| `--observability-url <url>` | The observability service's base URL, without /observability. Default: QITS_OBSERVABILITY_URL, else the session's idp address with `idp` swapped for `observability`. |
| `-o, --output <text\|json>` | text: aligned columns (the default). json: the service's answer. |
| `--repository <name>` | With --limits, only the applications this repository deploys, such as qits-artifacts-goservice. |
| `--service <name>` | Only this service (its service.name, such as qits-workspaces-goservice), with its versions and days. |

### Examples

```
qits observe memory
qits observe memory --days 3
qits observe memory --service qits-workspaces-goservice
qits observe memory --service qits-workspaces-goservice -o json
qits observe memory --limits
qits observe memory --limits --repository qits-artifacts-goservice
qits observe memory --limits --service qits-containers -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (for example --days outside 1 to 35, or --repository without --limits), not signed in, or the session ended.

## qits wait

Declare what this holder waits on: a domain event that fits a selection. The platform gives the holder a turn when one arrives, or when the timeout passes. The command returns at once; it never blocks.

Bare, it takes the event's name and its conditions. branch, release-request and work are presets for the usual waits; list shows the holder's waits and cancel ends one.

A timer is the bare form with --after <duration> or --until <instant> instead of an event: the holder gets a turn when that time comes, and no event wakes it. To look at something again later, declare a timer, never a selection made so that it cannot match. A timer takes --label, and neither --event, --when nor --timeout.

Prefer `wait branch` for your own work: a request id goes stale when it refolds or is superseded.

Each --when is one group of conditions, separated by spaces, that must all hold. An event that fits any group matches; with no --when, every event of the name does. Conditions: path=value equal, path^=value starts with, path? present, !path absent. A path is the payload's fields joined by dots; [] after a field means some element of that array, and the conditions of one group that go through the same name[] must hold on the same element (entities[].entityId=<id> entities[].status=VERIFIED). Quote a value that holds spaces or is empty: label="two words", note="". At most 16 groups of 8 conditions.

Two --when are OR, not AND: --when 'repoName=a' --when 'status=b' fires on either; --when 'repoName=a status=b' needs both.

The holder is --agent or --desk (give one, not both), else QITS_AGENT_ID, else QITS_DESK_PROJECT: the harness sets QITS_AGENT_ID in an agent's environment and QITS_DESK_PROJECT in a project's kept front-desk session, and the MCP server sets QITS_AGENT_ID from the caller's token's agent claim, or QITS_DESK_PROJECT from its project claim when the token names no agent and is a desk's (the role qits:desk-admin, or a context_kind of desk-session or desk-delivery). An agent may declare and cancel waits for itself only; a project's desk, for its own project's only.

With none of those, the holder is the project's long-running agent the caller's token belongs to (epic qits-2520), and every wait it declares is held for one work item: --work <item>, else the item `wait work` names, else the <id> of a `wait branch` on ticket/<id> or epic/<id>. Its list and cancel go to its own door, list narrowed to --work when given.

```
qits wait [--after <duration>] [--agent <id>] [--desk <project>] [--event <Name>] [--label <text>] [--output table|json] [--timeout <duration>] [--until <instant>] [--when <conditions>...] [--work <item>] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `--after <duration>` | A timer: wake the holder after this long, with no event. 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H), as --timeout; the most is 24h, and the platform refuses a longer one. Not with --event, --when, --timeout or --until. |
| `--agent <id>` | The agent whose waits these are. Mutually exclusive with --desk. Default: QITS_AGENT_ID (on the MCP server, from the caller's token's agent claim). |
| `--desk <project>` | The project whose desk's waits these are: its id, slug or name. Mutually exclusive with --agent. Default: QITS_DESK_PROJECT (on the MCP server, from the caller's token's project claim, when the token names no agent and is a desk's). |
| `--event <Name>` | Required, unless a preset is named or the wait is a timer (--after, --until). The event's name, as the bus carries it: ReleaseRequestStepChanged, EntityTransitioned. |
| `--label <text>` | What the agent waits on, in a few words. The platform shows the agent as `waiting on <label>`. A preset gives one of its own. |
| `-o, --output table\|json` | table (the default): the wait for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--timeout <duration>` | Close the wait and wake the agent after this long, if nothing fitted: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H). Default: 8h, the platform's ceiling for an unstated timeout; the most any wait may run is 24h, and the platform refuses a longer one. |
| `--until <instant>` | A timer: wake the holder at this time, with no event. ISO-8601 with a zone: 2026-11-18T03:05:00Z or 2026-11-18T04:05:00+01:00. It must be in the future and at most 24h away. Not with --event, --when, --timeout or --after. |
| `--when <conditions>...` | One group of conditions, for example 'stepRunId=<id> state=SUCCEEDED'. Give it again for another group, up to 16: that is OR, not AND, so an event fitting either fires the wait. Conditions that must all hold go in the one quoted --when. Without one, every event of the name fits. |
| `--work <item>` | The work item this wait is for: a project's long-running agent names one on every wait (qits-2520). Its qualified id (qits-123) or its id. Default: the item of `wait work`, or the <id> of `wait branch ticket/<id>` or `epic/<id>`. With list, only that item's waits. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Waiting on the platform

- Declare the wait, then end your turn. You get a new turn that names what fired: the event, or the timeout.
- Never poll in a background loop (sleep, watch, `qits events`) for something a wait can say.
- While a wait is open, the platform shows the holder as waiting on its label, not as blocked.
- A wait closes when it fires, times out, is cancelled, or breaks: the platform decided it can never fire (BROKEN, with a reason). Declare a new one to wait again.
- Waits take qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent. Every agent, admin-agent included, declares, lists and cancels its own waits only; qits:desk-admin acts on the agents of its own project and names one with --agent; qits:admin and qits:system act on any agent.

```
qits wait branch ticket/qits-123 --until released
qits wait release-request qits-ci-service-rr-12
qits wait work qits-123 --status VERIFIED --timeout 2h
qits wait --event ReleaseRequestStepChanged --when 'stepRunId=108974 state=FAILED' --label 'tests to fail'
qits wait --event EntityTransitioned --when 'entities[].status=VERIFIED' --timeout 30m
qits wait --after 2h --label 'sweep cancelled runs'
qits wait --until 2026-11-18T03:05:00Z --label '03:00 GC run'
qits wait list --state OPEN
qits wait cancel 7c1e2d3f-0000-4000-8000-000000000001
qits wait release-request qits-ci-service-rr-12 --desk qits
qits wait list --work qits-123
```

### Exit codes

- `0` The wait is declared; it is printed. A wait already MATCHED or otherwise closed when declared is 0 too: there is nothing left to wait for.
- `1` The platform refused (the message names the status), cannot be reached, or the wait came back BROKEN already (the platform decided it can never fire; the message says why).
- `2` Used wrongly (no holder and no --work, both --agent and --desk, no --event and no timer, a --when, --timeout, --after or --until that cannot be read or is over a limit, a timer given with a selection or --timeout, an --until in the past), not signed in, or the session ended.

## qits wait branch

Wait until a branch is joined, released or live, or fails, in one repository or in every repository that knows it. Prefer this to `wait release-request` for your own work: a request id goes stale when the request refolds or is superseded, the branch does not.

The platform composes the wait from the branch, --repository and --until, the same way for this command, the MCP tool and the wait it declares itself when a branch joins a request. With --repository the target is the repository's step: joined is JOINED or MOVED, released is RELEASED or LIVE, live is LIVE. Without it the target is everywhere, the least advanced step across the branch's repositories: joined is JOINED, RELEASED or LIVE, released is RELEASED or LIVE, live is LIVE. Every target also fires early on a step FAILED, CONFLICTED or WITHDRAWN, so a broken delivery wakes you. failed waits for a step FAILED or CONFLICTED.

The platform looks the branch up as it declares. A target already reached answers at once: it says so and exits 0, with nothing to wait for. A branch already FAILED or CONFLICTED is old news: the wait stays open for the next outcome, after your fix is pushed and folded. A wait that can never fire (a withdrawn delivery, say) comes back BROKEN and exits 1. It prints where the branch stands now.

```
qits wait branch --until joined|released|live|failed [--agent <id>] [--desk <project>] [--label <text>] [--output table|json] [--project <project>] [--projects-url <url>] [--repository <name>] [--timeout <duration>] [--work <item>] [--workspaces-url <url>] <branch>
```

| Name | What it does |
|---|---|
| `<branch>` | The branch, by its whole name: ticket/qits-123. |
| `--until joined\|released\|live\|failed` | Required. What to wait for: joined (in a release request), released (tagged), live (deployed, or released for a library) or failed (a red fold or a conflict). |
| `--agent <id>` | The agent whose waits these are. Mutually exclusive with --desk. Default: QITS_AGENT_ID (on the MCP server, from the caller's token's agent claim). |
| `--desk <project>` | The project whose desk's waits these are: its id, slug or name. Mutually exclusive with --agent. Default: QITS_DESK_PROJECT (on the MCP server, from the caller's token's project claim, when the token names no agent and is a desk's). |
| `--label <text>` | What the agent waits on, in a few words. The platform shows the agent as `waiting on <label>`. A preset gives one of its own. |
| `-o, --output table\|json` | table (the default): the wait for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--project <project>` | Deprecated, ignored: the platform's door does not scope a branch wait by project. Narrow it with --repository. |
| `--projects-url <url>` | Deprecated, ignored: nothing is read from the projects service any more. |
| `--repository <name>` | Only this repository's delivery, by name. Default: every repository that knows the branch, by their least advanced step. |
| `--timeout <duration>` | Close the wait and wake the agent after this long, if nothing fitted: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H). Default: 8h, the platform's ceiling for an unstated timeout; the most any wait may run is 24h, and the platform refuses a longer one. |
| `--work <item>` | The work item this wait is for: a project's long-running agent names one on every wait (qits-2520). Its qualified id (qits-123) or its id. Default: the item of `wait work`, or the <id> of `wait branch ticket/<id>` or `epic/<id>`. With list, only that item's waits. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits wait branch ticket/qits-123 --until released
qits wait branch ticket/qits-123 --until joined --repository qits-ci-service
qits wait branch ticket/qits-123 --until live --timeout 1d
qits wait branch ticket/qits-123 --until failed --repository qits-ci-service
```

- Give the branch's whole name, as you pushed it: the wait matches it exactly.
- --repository takes the repository's name, as the event carries it.
- A branch can carry on into a new request when its request releases without it or is superseded (MOVED): the wait does not care which request it is on.
- For a project's long-running agent the wait is held for the item ticket/<id> or epic/<id> names, unless --work names another.
- --project and --projects-url are deprecated and ignored: the platform's door does not scope a branch wait by project. Narrow it with --repository.

### Exit codes

- `0` The wait is declared and printed (OPEN), or the branch already reached the target (MATCHED: nothing to wait for); it says which.
- `1` The platform refused (the message names the status), cannot be reached, or the wait came back BROKEN already (the message says why).
- `2` Used wrongly (no holder, no branch, an --until that is not joined, released, live or failed), not signed in, or the session ended.

## qits wait release-request

Wait for a release request's outcome: FINALIZED (success: released, and deployed where it deploys), REJECTED, CONFLICTED or FAILED. Nothing else fires it.

A request already REJECTED, CONFLICTED or FAILED when the wait is declared is old news: the wait stays open and fires on its next outcome, after a push folds it again or a rerun. A request already FINALIZED answers at once (MATCHED). A request WITHDRAWN or OBSOLETE can have no outcome, so the wait breaks (BROKEN).

The platform composes the wait from the request, the same way for this command and the MCP tool, and looks the request up as it declares; the command prints where it stands now.

Prefer `wait branch` for your own work: a request id goes stale when it refolds or is superseded.

```
qits wait release-request [--agent <id>] [--desk <project>] [--label <text>] [--output table|json] [--timeout <duration>] [--work <item>] [--workspaces-url <url>] <id>
```

| Name | What it does |
|---|---|
| `<id>` | The release request: its id (qits-ci-service-rr-12) or its whole uuid. |
| `--agent <id>` | The agent whose waits these are. Mutually exclusive with --desk. Default: QITS_AGENT_ID (on the MCP server, from the caller's token's agent claim). |
| `--desk <project>` | The project whose desk's waits these are: its id, slug or name. Mutually exclusive with --agent. Default: QITS_DESK_PROJECT (on the MCP server, from the caller's token's project claim, when the token names no agent and is a desk's). |
| `--label <text>` | What the agent waits on, in a few words. The platform shows the agent as `waiting on <label>`. A preset gives one of its own. |
| `-o, --output table\|json` | table (the default): the wait for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--timeout <duration>` | Close the wait and wake the agent after this long, if nothing fitted: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H). Default: 8h, the platform's ceiling for an unstated timeout; the most any wait may run is 24h, and the platform refuses a longer one. |
| `--work <item>` | The work item this wait is for: a project's long-running agent names one on every wait (qits-2520). Its qualified id (qits-123) or its id. Default: the item of `wait work`, or the <id> of `wait branch ticket/<id>` or `epic/<id>`. With list, only that item's waits. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits wait release-request qits-ci-service-rr-12
qits wait release-request qits-ci-service-rr-12 --timeout 3h
qits wait release-request 4f2a91c0-1d2e-4c3b-9a8f-0123456789ab
```

- Give the whole id, as `qits release-request list` shows it, or the whole uuid. The wait matches it exactly, so the start of a uuid is refused, and the id must be in the case the list shows.

### Exit codes

- `0` The wait is declared and printed (OPEN), or the request is already FINALIZED (MATCHED: nothing to wait for); it says which.
- `1` The platform refused (the message names the status), cannot be reached, or the wait came back BROKEN already (a request WITHDRAWN or OBSOLETE, or one that does not exist; the message says why).
- `2` Used wrongly (no holder, not a whole id or uuid), not signed in, or the session ended.

## qits wait work

Wait until a work item reaches a status.

The item is looked up in the projects service first, so its qualified id (qits-123) works. The same as --event EntityTransitioned --when 'entities[].entityId=<its id> entities[].status=<STATUS>'.

Each --status is checked against the item's own lifecycle, as the service's archetype registry (GET /projects/api/work/archetypes) states it, before anything is declared: an issue walks OPEN, RESOLVED and OBSOLETE, the other archetypes REPORTED to DONE and DROPPED. A word outside it is refused with the legal ones, so no wait is left that can never fire (qits-4017). Give --status again to wait for whichever comes first, such as an issue's two ends.

```
qits wait work --status <STATUS>... [--agent <id>] [--desk <project>] [--label <text>] [--output table|json] [--projects-url <url>] [--timeout <duration>] [--work <item>] [--workspaces-url <url>] <entity>
```

| Name | What it does |
|---|---|
| `<entity>` | The work item: its qualified id (qits-123) or its id. |
| `--status <STATUS>...` | Required. The status to wait for: a word of the item's lifecycle, such as VERIFIED, DONE or DROPPED for a ticket, RESOLVED or OBSOLETE for an issue. Repeatable: the wait fires on whichever is reached first. |
| `--agent <id>` | The agent whose waits these are. Mutually exclusive with --desk. Default: QITS_AGENT_ID (on the MCP server, from the caller's token's agent claim). |
| `--desk <project>` | The project whose desk's waits these are: its id, slug or name. Mutually exclusive with --agent. Default: QITS_DESK_PROJECT (on the MCP server, from the caller's token's project claim, when the token names no agent and is a desk's). |
| `--label <text>` | What the agent waits on, in a few words. The platform shows the agent as `waiting on <label>`. A preset gives one of its own. |
| `-o, --output table\|json` | table (the default): the wait for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where the item is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--timeout <duration>` | Close the wait and wake the agent after this long, if nothing fitted: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H). Default: 8h, the platform's ceiling for an unstated timeout; the most any wait may run is 24h, and the platform refuses a longer one. |
| `--work <item>` | The work item this wait is for: a project's long-running agent names one on every wait (qits-2520). Its qualified id (qits-123) or its id. Default: the item of `wait work`, or the <id> of `wait branch ticket/<id>` or `epic/<id>`. With list, only that item's waits. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits wait work qits-123 --status VERIFIED
qits wait work qits-123 --status DONE --timeout 1d --label 'qits-123 to be done'
qits wait work qits-456 --status RESOLVED --status OBSOLETE
```

### Exit codes

- `0` The wait is declared; it is printed. An item already at that status fires it at once (MATCHED), which is 0 too.
- `1` The platform refused (for example an item it does not know, HTTP 404), cannot be reached, or the wait came back BROKEN already (the message says why).
- `2` Used wrongly (no holder, no --status, a status the item's archetype does not have, or an archetype with no lifecycle), not signed in, or the session ended.

## qits wait list

The holder's waits: id, state, event (timer, for a timer), label, when it was declared, when it times out and, for a BROKEN wait, why. WORK appears when some wait is held for a work item: a project's long-running agent's.

With no --agent, --desk, QITS_AGENT_ID or QITS_DESK_PROJECT it lists the project's long-running agent's waits, on every item or only --work's.

```
qits wait list [--agent <id>] [--desk <project>] [--output table|json] [--state <STATE>] [--work <item>] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `--agent <id>` | The agent whose waits these are. Mutually exclusive with --desk. Default: QITS_AGENT_ID (on the MCP server, from the caller's token's agent claim). |
| `--desk <project>` | The project whose desk's waits these are: its id, slug or name. Mutually exclusive with --agent. Default: QITS_DESK_PROJECT (on the MCP server, from the caller's token's project claim, when the token names no agent and is a desk's). |
| `-o, --output table\|json` | table (the default): the wait for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--state <STATE>` | Only the waits in this state: OPEN, MATCHED, TIMED_OUT, BROKEN or CANCELLED. Default: all. |
| `--work <item>` | The work item this wait is for: a project's long-running agent names one on every wait (qits-2520). Its qualified id (qits-123) or its id. Default: the item of `wait work`, or the <id> of `wait branch ticket/<id>` or `epic/<id>`. With list, only that item's waits. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits wait list
qits wait list --state OPEN -o json
qits wait list --work qits-123
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly (a state qits does not know), not signed in, or the session ended.

## qits wait cancel

End one of the holder's open waits. An agent holder gets no turn for it. With no --agent, --desk, QITS_AGENT_ID or QITS_DESK_PROJECT it ends one of the project's long-running agent's waits.

```
qits wait cancel [--agent <id>] [--desk <project>] [--output table|json] [--work <item>] [--workspaces-url <url>] <wait id>
```

| Name | What it does |
|---|---|
| `<wait id>` | The wait's id, as `qits wait list` shows it. |
| `--agent <id>` | The agent whose waits these are. Mutually exclusive with --desk. Default: QITS_AGENT_ID (on the MCP server, from the caller's token's agent claim). |
| `--desk <project>` | The project whose desk's waits these are: its id, slug or name. Mutually exclusive with --agent. Default: QITS_DESK_PROJECT (on the MCP server, from the caller's token's project claim, when the token names no agent and is a desk's). |
| `-o, --output table\|json` | table (the default): the wait for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--work <item>` | The work item this wait is for: a project's long-running agent names one on every wait (qits-2520). Its qualified id (qits-123) or its id. Default: the item of `wait work`, or the <id> of `wait branch ticket/<id>` or `epic/<id>`. With list, only that item's waits. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits wait cancel 7c1e2d3f-0000-4000-8000-000000000001
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example a wait it does not know, HTTP 404), or cannot be reached.
- `2` Used wrongly (no wait id), not signed in, or the session ended.

## qits workspaces

The workspaces of qits-workspaces, with every action the landing app's workspace pages offer, each on the same door the page calls: the slots and their containers, and a container's sign-in and plugins (agents). The agents themselves are `qits agents`. The nodes slots are placed on are `qits targets`.

A slot is a workspace row, named by its number (`qits workspaces list` shows it). It hosts agents; an agent works on one work item. Starting a container is a technical process, whose log `qits workspaces log` follows.

### Notes

- Reads are open to every credential, qits:agent included. Writes on the JSON API need qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project); qits:agent alone is refused (HTTP 403) by design. Each command's help names its door.
- A container's sign-in and plugins (agents sign-in, agents plugins) come from the slot's daemon, through qits-workspaces' container proxy, which checks the caller: a person, qits:system, qits:admin or qits:admin-agent may reach any slot, qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there: the slot is a shell that can push.
- `qits workspaces attach` is the agent's Terminal tab: it attaches this terminal to a command's terminal on the slot's daemon. The live chat socket stays the landing app's: the CLI reads the chat's transcript and sends prompts.
- --workspaces-url, --projects-url, --githost-url and --output may come before or after the command.

## qits workspaces list

The ACTIVE workspace slots of one repository, named by --repository: each with its container and placement. The project's Workspaces page.

GET /workspaces/api/workspaces?repositoryId=. Any credential may read it, qits:agent included.

```
qits workspaces list --repository <repository> [--githost-url <url>] [--output table|json] [--project <project>] [--projects-url <url>] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `--repository <repository>` | Required. The wrapper repository whose slots to list: its uuid (as `qits repositories list -o json` shows it), or, with --project, its id or name. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--project <project>` | The project: its id, slug or name. Needed only when --repository names the repository rather than giving its uuid. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces list --repository 0d9e8f7a-6b5c-4d3e-8f2a-1b0c9d8e7f6a
qits workspaces list --project qits --repository qits-ci-service
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces show

One workspace slot: its container (and its error), placement and daemon, then the live agents placed in it, as `qits agents list` prints them. The status strip of a slot's page.

GET /workspaces/api/workspaces/{id}, then GET /workspaces/api/workspaces/{id}/agents. With -o json, only the first answer, as it always was; the agents' own JSON is `qits agents list --workspace <n> -o json`. A service too old to list a slot's agents (HTTP 404) leaves them out. Any credential may read it, qits:agent included.

```
qits workspaces show [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <workspace>
```

| Name | What it does |
|---|---|
| `<workspace>` | The slot's number. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces show 1
qits workspaces show 1 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces active-process

The technical process starting a slot's container, if one is live. Its log is `qits workspaces log <process id>`.

GET /workspaces/api/workspaces/{id}/active-process. Any credential may read it, qits:agent included.

```
qits workspaces active-process [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <workspace>
```

| Name | What it does |
|---|---|
| `<workspace>` | The slot's number. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces active-process 1
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces start

Bring a slot's container up, or join the start already running. Start on a slot's page.

POST /workspaces/api/workspaces/{id}/ensure-container, no body. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.

```
qits workspaces start [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <workspace>
```

| Name | What it does |
|---|---|
| `<workspace>` | The slot's number. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces start 1
```

- A slot on a target that is not available is refused: HTTP 409.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces stop

Stop a slot's container. Stop on a slot's page.

POST /workspaces/api/workspaces/{id}/stop-container, no body. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.

```
qits workspaces stop [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <workspace>
```

| Name | What it does |
|---|---|
| `<workspace>` | The slot's number. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces stop 1
```

- A slot on a target that is not available is refused: HTTP 409.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces recreate

Replace a slot's container with a new one. Recreate on a slot's page.

POST /workspaces/api/workspaces/{id}/recreate-container, no body. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.

```
qits workspaces recreate [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <workspace>
```

| Name | What it does |
|---|---|
| `<workspace>` | The slot's number. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces recreate 1
```

- Refused (HTTP 400) unless the service can prove the working tree clean: commit or discard the changes, and have the daemon connected, first. A target that is not available is HTTP 409.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces log

Follow a technical process's log, such as a container's start, until the process ends: its segments, their lines and how each settled. The log of a slot's page.

Each connection replays what the process logged so far, then streams. With -o json, one frame per line as the service sends it; pings are left out. Stops on SIGINT or SIGTERM too.

GET /workspaces/api/technical-processes/{id}/events (Server-Sent Events). Any credential may read it, qits:agent included.

```
qits workspaces log [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <process>
```

| Name | What it does |
|---|---|
| `<process>` | The technical process's id. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces log 00000000-0000-4000-8000-000000000100
```

- `qits workspaces start` and `qits workspaces active-process` name the process.

### Exit codes

- `0` The process ended, or the command was stopped.
- `1` The platform refused (for example a process it does not know, HTTP 404), or the stream dropped.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces attach

Attach this terminal to a command's terminal on a slot's daemon: what you type goes to the command, what it prints comes here. The agent's Terminal tab in the landing app.

Command ids come from `qits workspaces agents sign-in open` (the sign-in terminal), which also takes --attach, opening and attaching to it at once. An agent's own harness is `qits agents attach`, which takes the agent rather than a command.

Ctrl-] detaches and leaves the command running; Ctrl-C and every other key go to the command. The window's size goes along and follows the window. The command ending ends this too. A dropped connection attaches again after 0.5, 1, 2, 4 and 4 s, and the screen is cleared before the daemon replays up to 256 KB of what the terminal held.

With stdin not a terminal (a pipe, a script, `qits tui`) it only streams what the command prints: nothing is typed and the size is left alone. It still ends when the command does.

WS /workspaces/container/{slot}/terminal/commands/{commandId}. It goes through qits-workspaces' container proxy to the slot's daemon. A person, qits:system, qits:admin or qits:admin-agent may reach any slot; qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there, because the slot is a shell that can push.

```
qits workspaces attach --workspace <n> [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <command>
```

| Name | What it does |
|---|---|
| `<command>` | The command's id. |
| `--workspace <n>` | Required. The slot whose daemon runs the command: its number, as `qits workspaces list` shows it. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces attach 00000000-0000-4000-8000-000000000100 --workspace 1
qits workspaces attach 00000000-0000-4000-8000-000000000100 --workspace 1 > terminal.log
```

- Detaching never ends the command.
- Not an MCP tool: it needs a terminal and runs until the command ends.

### Exit codes

- `0` The command ended, you detached (Ctrl-]), or it was stopped (SIGINT, SIGTERM); only the first ends the command.
- `1` The platform refused the socket, or the connection dropped and five attempts to attach again failed.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces items

The work items that have an ACTIVE workspace: the Workspace links on the work pages.

GET /workspaces/api/work/workspaces. Any credential may read it, qits:agent included.

```
qits workspaces items [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces items
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces history

One work item's workspaces in every state, newest first: state, branch, opened and closed. The work item page's list.

GET /workspaces/api/work/{workRef}/workspaces. Any credential may read it, qits:agent included.

```
qits workspaces history [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <work>
```

| Name | What it does |
|---|---|
| `<work>` | The work item: its qualified id (qits-123) or its id. The service takes either. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces history qits-123
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces agents

The workspace slots' container: a harness's sign-in and the plugins on its shared agent home, and rewriting rough notes into a prompt. The agents themselves are `qits agents`.

The commands here take the slot with --workspace, as the page does.

### Notes

- The reads are open to every credential, qits:agent included, and so is everything that goes through the container proxy (refine, sign-in, plugins).

## qits workspaces agents refine

Rewrite rough notes into a prompt, in the slot's container: Refine in the prompt box. Prints the rewrite; nothing is sent to an agent.

POST /workspaces/container/{slot}/prompt-refinements with {transcript, preamble?}. It goes through qits-workspaces' container proxy to the slot's daemon. A person, qits:system, qits:admin or qits:admin-agent may reach any slot; qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there, because the slot is a shell that can push.

```
qits workspaces agents refine --workspace <n> [--githost-url <url>] [--output table|json] [--preamble <text>] [--projects-url <url>] [--workspaces-url <url>] <notes>
```

| Name | What it does |
|---|---|
| `<notes>` | The rough notes. |
| `--workspace <n>` | Required. The slot: its number, as `qits workspaces list` shows it. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--preamble <text>` | What the prompt is about, which the rewrite keeps in front. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces agents refine --workspace 1 --preamble 'Fix the login' 'uh so the login fails when the name has spaces'
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces agents sign-in

Whether anybody signed the slot's harnesses in, on the credential volume every container shares, and the sign-in terminal that does it: the notice on an agent's Terminal tab.

## qits workspaces agents sign-in status

Each harness of the slot's daemon, whether it is signed in, and the daemon's hint when it is not.

GET /workspaces/container/{slot}/agents/available. It goes through qits-workspaces' container proxy to the slot's daemon. A person, qits:system, qits:admin or qits:admin-agent may reach any slot; qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there, because the slot is a shell that can push.

```
qits workspaces agents sign-in status --workspace <n> [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `--workspace <n>` | Required. The slot: its number, as `qits workspaces list` shows it. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces agents sign-in status --workspace 1
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces agents sign-in open

Start a harness's sign-in in the slot's container: Open the sign-in terminal. It is an interactive terminal: --attach attaches this one to it at once, or `qits workspaces attach <command> --workspace <n>` later, with the command id this prints. The agent's Terminal tab in the landing app shows the same terminal.

POST /workspaces/container/{slot}/agents/sign-in with {agentType} for --harness, else {}; the answer's command.id is the terminal's command. It goes through qits-workspaces' container proxy to the slot's daemon. A person, qits:system, qits:admin or qits:admin-agent may reach any slot; qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there, because the slot is a shell that can push.

```
qits workspaces agents sign-in open --workspace <n> [--attach] [--githost-url <url>] [--harness CLAUDE|KIMI] [--output table|json] [--projects-url <url>] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `--workspace <n>` | Required. The slot: its number, as `qits workspaces list` shows it. |
| `--attach` | Attach to the sign-in terminal once it is open, until it ends or Ctrl-] detaches. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `--harness CLAUDE\|KIMI` | The harness to sign in. Default: the daemon's. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces agents sign-in open --workspace 1 --harness CLAUDE --attach
qits workspaces agents sign-in open --workspace 1 --harness CLAUDE
```

- With --attach, Ctrl-] detaches and leaves the sign-in running. --attach needs a terminal for typing, and the MCP service refuses it; without a terminal it streams, read-only.

### Exit codes

- `0` Done; with --attach, the sign-in ended or you detached.
- `1` The platform refused or cannot be reached; with --attach, the connection could not be kept.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces agents plugins

The plugins on the agent home every container of the slot's daemon shares: the plugins section of an agent's Terminal tab.

## qits workspaces agents plugins list

The plugins installed, each marketplace-qualified, and whether it is switched on.

GET /workspaces/container/{slot}/agent-plugins. It goes through qits-workspaces' container proxy to the slot's daemon. A person, qits:system, qits:admin or qits:admin-agent may reach any slot; qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there, because the slot is a shell that can push.

```
qits workspaces agents plugins list --workspace <n> [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `--workspace <n>` | Required. The slot: its number, as `qits workspaces list` shows it. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces agents plugins list --workspace 1
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits workspaces agents plugins install

Install a plugin on the shared agent home: Install on a plugin not installed yet. Prints the installed set as it now is.

POST /workspaces/container/{slot}/agent-plugins/{pluginId}/install with {}. It goes through qits-workspaces' container proxy to the slot's daemon. A person, qits:system, qits:admin or qits:admin-agent may reach any slot; qits:agent only its own workspace's. qits:desk-admin is judged as qits:agent there, because the slot is a shell that can push.

```
qits workspaces agents plugins install --workspace <n> [--githost-url <url>] [--output table|json] [--projects-url <url>] [--workspaces-url <url>] <plugin>
```

| Name | What it does |
|---|---|
| `<plugin>` | The plugin's id, as the catalogue names it. |
| `--workspace <n>` | Required. The slot: its number, as `qits workspaces list` shows it. |
| `--githost-url <url>` | The githost's base URL, without /githost, where repositories are looked up and their history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives https://githost.qits.<QITS_DOMAIN>). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits workspaces agents plugins install pyright-lsp --workspace 1
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets

The execution targets qits-system-runner runs on, and their leases: list them with their connection, slots, login and quarantine; read one in full; declare one, or rotate its registration token, and print the line that installs its runner; change its slot reservations, slot maximums, slots setting, node mirror, release memory or description; work its slots total out again from its memory; reset a node mirror cache; lift a quarantine; ask for a health check or a login check; delete one; list the leases a target or a slot type holds, show one or end one; sign a target in; read or handle a target's own docker containers and volumes without a shell on it; and read or purge the volumes that hold a lease's state to one target. `swarm-services` lists the services of the platform's own swarm, which qits-system reads beside the targets. `usage` shows every target's live CPU, memory and storage use, whether it is online, and its leases. `maintenance` puts a target in maintenance (no new leases; running ones drain or end) now, later or on a weekly schedule.

A target is named by its name or its id (`qits targets list` shows both).

### Notes

- Reading, and asking for a health check, are open to qits:agent. Declaring, rotating a registration token, updating, recalculating, resetting a node mirror, deleting and asking for a login check need qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or (for all but login-check) qits:system; qits:agent alone is refused (HTTP 403) by design. Each command's help names its door.
- Ending a lease takes qits:admin, qits:admin-agent or qits:desk-admin, which end any lease and are audited, or qits:system, which ends its own.
- `qits targets docker` needs qits:admin, qits:admin-agent or qits:desk-admin; qits:agent and qits:system are refused (HTTP 403). Every call is audited; see its own help.
- `qits targets maintenance` start, end, schedule add and schedule remove need qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system; schedule list is open to qits:agent.
- `qits targets work-volumes` needs qits:admin, qits:admin-agent or qits:desk-admin; qits:agent alone is refused (HTTP 403). Every purge is audited.
- create and rotate-token print an install line that carries a one-time token: alone on stdout, shown once, and not served by the qits MCP server.
- --system-url and --output may come before or after the command.

## qits targets list

Every target, by name: connected (yes, no, or upgrading: its runner takes no new leases, finishes its running ones, then restarts at the new version), version, slots, login and quarantine. Slots show workspace and desk as used over reserved (with a maximum where set), then all used over the target's slot total. A reservation is a floor, not a limit: a type may use more while shared slots are free. A maximum is a limit: a type never runs more leases than its maximum.

HOST CLEANUP is the scope its runner may clean its node within, OWN or NODE (`qits targets docker gc`).

MAINTENANCE says what holds a target in maintenance now and until when (until ended: until `qits targets maintenance end`), with its reason; else when its next window starts (from: its ad hoc window, next: its soonest schedule); else -.

Release memory is the memory a target offers to release work, in MB: what its release leases take over what it offers (4000/8000 MB), or - when it offers none. When a target offers some, the list also says how many release leases wait for it, if any.

GET /system/api/targets; when a target offers release memory, then GET /system/api/targets/capacity?slotType=RELEASE. Any credential may call it, qits:agent included.

```
qits targets list [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets list
qits targets list -o json
```

- -o json prints the targets as the service sends them, releaseMemory included, and reads nothing else.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets show

One target in full: its slots, reservations and maximums, its slots total with where it comes from (the operator's setting, what its memory holds, or what its runner reported) and all three figures, its login state for claude and kimi, its login command for each (the docker run that signs its credential volume in), its quarantine, its newest connection (or, while its runner upgrades, from which version to which and since when), its node and kernel OOM kill counters with its last reported memory limit, the memory it holds back for the node's own processes, its release memory (offered, leased and free MB) and the release leases that wait for it, and whether it keeps a git mirror, an artifacts mirror and an image mirror, its host cleanup scope, and its maintenance: whether a window holds it now and until when, its ad hoc window, and its recurring schedules with when each next starts.

GET /system/api/targets/{id}; when the target offers release memory, then GET /system/api/targets/capacity?slotType=RELEASE. Any credential may call it, qits:agent included.

```
qits targets show --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets show --target localhost
qits targets show --target localhost -o json
```

- loginCommand and kimiLoginCommand are null until a login state has arrived on the target's current connection: `qits targets sign-in` names that.
- A queued release lease waits for release memory on any target, not on one: the release queue is the same on every target.
- -o json prints the target as the service sends it and reads nothing else.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets create

Declare a target and print the line that installs its runner, with a one-time registration token in it.

POST /system/api/targets with {name, description?, reservations?: {workspace, desk}, slots?} (HTTP 201 {target, registrationToken, installLine}). It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

THE INSTALL LINE IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. Run it on the target's own machine. Lost, `qits targets rotate-token` makes a new one.

```
qits targets create --name <name> [--description <text>] [--output table|json] [--reserved-desk <n>] [--reserved-workspace <n>] [--slots <n>] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--name <name>` | Required. The new target's name. |
| `--description <text>` | Free text. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--reserved-desk <n>` | Slots reserved for the desk. |
| `--reserved-workspace <n>` | Slots reserved for workspaces. |
| `--slots <n>` | The slots the install line has the runner report (QITS_SYSTEM_RUNNER_SLOTS); default: the reported total, or the reservations' sum. It only seeds that report: the target's slots total follows its memory and the operator's setting (`qits targets update --slots`), and the report counts only while neither is known. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets create --name buildbox
qits targets create --name buildbox --description 'The build machine under the desk' --reserved-workspace 2 --reserved-desk 1
```

- A reservation left out is not sent. HTTP 400: --slots is below the reservations' sum, or outside 0..1024. HTTP 409 TARGET_NAME_TAKEN: the name is in use. HTTP 503: commissioning is off, or the runner plane is not configured or pins no runner version.
- -o json prints the service's answer: the target, the registration token and the install line.
- Not served by the qits MCP server: the token would land in a transcript.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets rotate-token

Mint a new registration token and print the line that installs its runner with it. On a target whose runner has not registered yet, this is the first token's replacement; on a REGISTERED target, running the new line reinstalls its runner under the same target (its id is kept) and the old runner's client is decommissioned once the new one registers.

POST /system/api/targets/{id}/registration-token with an optional {slots?} (HTTP 200 {target, registrationToken, installLine}). It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

THE INSTALL LINE IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. Run it on the target's own machine.

```
qits targets rotate-token --target <name|id> [--output table|json] [--slots <n>] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--slots <n>` | The slots the new install line has the runner report (QITS_SYSTEM_RUNNER_SLOTS); default: the reported total, or the reservations' sum. It only seeds that report: the target's slots total follows its memory and the operator's setting (`qits targets update --slots`), and the report counts only while neither is known. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets rotate-token --target buildbox
qits targets rotate-token --target buildbox -o json
qits targets rotate-token --target buildbox --slots 8
```

- With no --slots, the request carries no body and the service picks max(reported total, the reservations' sum). HTTP 400: --slots is below the reservations' sum, or outside 0..1024. HTTP 503: commissioning is off, or the runner plane is not configured or pins no runner version.
- -o json prints the service's answer: the target, the registration token and the install line.
- Not served by the qits MCP server: the token would land in a transcript.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets update

Change a target's description, slot reservations, slot maximums, node memory reserve, slots setting, node mirror or release memory. Only what is given is sent; a reservation, maximum, reserve, setting, mirror option or release memory left out keeps its value. --release-memory is the memory, in MB, the target offers to release work; the memory of every other lease there is that much smaller. A reservation is a floor, not a limit: a type may use more while shared slots are free. A maximum is the limit: a type never runs more leases than its maximum on that target. The slots setting is the operator's ceiling on the target's slots total: the total is the smaller of it and what the target's memory holds. `none` clears a maximum or the slots setting, puts the node memory reserve back on the global one, and stops offering release memory. --git-mirror turns the target's node mirror, a read-only git mirror its runner runs beside the leases, on or off. --artifacts-mirror turns on or off that same node mirror's caching of maven and npm reads for builds, workspaces and CI steps on that node; it is reads only, since publishing always goes straight to qits-artifacts. --image-mirror turns on or off that same node mirror's caching of container image reads for builds on that node, in front of the registry and the platform's own image mirror; it is reads only, since CI always pushes a built image straight to the registry. --host-cleanup sets what the target's runner may clean on its node (`qits targets docker gc`): OWN, the default, only dangling images and build cache; NODE also unused, unpinned tagged images and anonymous unused volumes, for a node the platform has to itself.

PATCH /system/api/targets/{id} with {description?, reservations?: {workspace?, desk?}, maximums?: {workspace?, desk?}, nodeMemoryReserve?, slots?, gitMirror?, artifactsMirror?, imageMirror?, releaseMemory?, hostCleanup?}. It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets update --target <name|id> [--artifacts-mirror on|off] [--description <text>] [--git-mirror on|off] [--host-cleanup OWN|NODE] [--image-mirror on|off] [--max-desk <n>|none] [--max-workspace <n>|none] [--node-memory-reserve <size>|none] [--output table|json] [--release-memory <MB>|none] [--reserved-desk <n>] [--reserved-workspace <n>] [--slots <n>|none] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `--artifacts-mirror on\|off` | Whether this target's node mirror also caches maven and npm reads for builds, workspaces and CI steps on that node (qits-3004): reads only, since publishing always goes straight to qits-artifacts. `on` turns the cache on; `off` turns it off but keeps what it has already cached (`qits targets reset-mirror --mirror artifacts` deletes it). Left out, it is unchanged. |
| `--description <text>` | Free text. |
| `--git-mirror on\|off` | Whether this target keeps a node mirror (qits-3003): a read-only git mirror its runner runs beside the leases. `on` commissions the mirror's client at qits-idp; `off` gives it back. Left out, it is unchanged. |
| `--host-cleanup OWN\|NODE` | What this target's runner may clean on its node (qits-4262): OWN, the default, only dangling images and build cache; NODE also unused, unpinned tagged images and anonymous unused volumes, for a node the platform has to itself. Left out, it is unchanged. |
| `--image-mirror on\|off` | Whether this target's node mirror also caches container image reads for builds on that node (qits-3005): reads only, since CI always pushes a built image straight to the registry. `on` turns the cache on; `off` turns it off but keeps what it has already cached (`qits targets reset-mirror --mirror images` deletes it). Left out, it is unchanged. |
| `--max-desk <n>\|none` | Maximum slots this target ever runs for desk leases; `none` clears it, leaving no ceiling. |
| `--max-workspace <n>\|none` | Maximum slots this target ever runs for workspace leases; `none` clears it, leaving no ceiling. |
| `--node-memory-reserve <size>\|none` | Memory the placement holds back on this target for the node's own processes, instead of the global reserve (2g): for a node that also runs the platform's own services, such as the platform host. A docker size (10g, 512m; b, k, m or g, binary multiples) or a number of bytes; `none` puts it back on the global reserve. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--release-memory <MB>\|none` | The memory this target offers to release work, in MB (qits-3371): 8000 is about 8 GB. At most the target's memory less its node memory reserve. `none` or 0 offers none. Left out, it is unchanged. |
| `--reserved-desk <n>` | Slots reserved for the desk. |
| `--reserved-workspace <n>` | Slots reserved for workspaces. |
| `--slots <n>\|none` | The operator's ceiling on this target's slots total, 0..1024: the total is the smaller of it and what the target's memory holds. `none` clears it, so the memory's figure (or, with no memory reported, the runner's own) is the total again. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets update --target localhost --reserved-workspace 2 --reserved-desk 1
qits targets update --target localhost --description 'The build machine under the desk'
qits targets update --target ws-proof --max-workspace 2
qits targets update --target localhost --node-memory-reserve 10g
qits targets update --target localhost --slots 4
qits targets update --target localhost --slots none
qits targets update --target localhost --git-mirror on
qits targets update --target localhost --artifacts-mirror on
qits targets update --target localhost --image-mirror on
qits targets update --target localhost --host-cleanup NODE
qits targets update --target localhost --release-memory 8000
qits targets update --target localhost --release-memory none
```

- A blank --description clears it. HTTP 409 RESERVATIONS_EXCEED_TOTAL: their sum is above the target's slots total as the update leaves it. HTTP 409 MAXIMUM_BELOW_RESERVATION: a maximum would be below that type's reservation. HTTP 400 SLOTS_EXCEED_MEMORY: the target's reported memory can never hold the maximum or the reservations; the message names the limit. HTTP 400 on --node-memory-reserve: the service could not read the size. HTTP 400 RELEASE_MEMORY_EXCEEDS_MEMORY: the release memory is above the target's memory less its node memory reserve; the message names the most it can offer.
- --release-memory none sends an explicit null; 0 is sent as 0. The service reads both as "offers none".
- `qits targets show` prints the slots total with where it comes from; `qits targets recalculate` works it out again at once.
- Turning --git-mirror on commissions the mirror's client at qits-idp first: HTTP 502 IDP_REFUSED when qits-idp refuses it, HTTP 503 COMMISSIONING_OFF when this service commissions nothing. Turning it off gives the client back.
- Turning --artifacts-mirror off keeps what it has already cached: `qits targets reset-mirror --mirror artifacts` deletes it.
- Turning --image-mirror off keeps what it has already cached: `qits targets reset-mirror --mirror images` deletes it.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets recalculate

Work a target's slots total out again now, from its memory, the operator's slots setting and what its runner reported, and print the target as `qits targets show` does. The service does this itself on the runner's hello, on a memory report that moved, on an update and at every boot; this is for when a slot type's price (its last charge there) has moved since. A total that moves is sent to the target's runner and may grant leases that were waiting.

POST /system/api/targets/{id}/slots/recalculate, no body (HTTP 200, the target). It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets recalculate --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets recalculate --target localhost
qits targets recalculate --target localhost -o json
```

- The slots total is the smaller of the operator's setting (`qits targets update --slots`) and what the target's memory holds, else what its runner reported.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets reset-mirror

Reset one of a target's node mirror caches: its runner drops the cache (the git mirror's container and its state volume, or the node's artifacts or image cache) and, while that option is on, starts it again empty, git from a fresh clone. It is always available, whether the option is on or off and whether the target is connected or not: the service records the reset and its runner applies it asynchronously, at once when it is connected, else at its next ack. While the git mirror rebuilds, leases read from githost. --mirror artifacts deletes the node's artifacts cache: the next builds there fetch everything again from qits-artifacts and the upstream mirrors. --mirror images deletes the node's image cache: the next builds there fetch every base layer again from the registry and the platform's image mirror. Turning an option off keeps its cache; this is how to drop it.

POST /system/api/targets/{id}/node-mirror/reset, {mirror} (HTTP 202, the target). It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets reset-mirror --mirror git|artifacts|images --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--mirror git\|artifacts\|images` | Required. The node mirror whose cache to reset: git (its clones, cloned afresh), artifacts (the node's artifacts cache; the next builds there fetch everything again) or images (the node's image cache; the next builds there fetch every base layer again). |
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets reset-mirror --target localhost --mirror git
qits targets reset-mirror --target localhost --mirror artifacts
qits targets reset-mirror --target localhost --mirror images
qits targets reset-mirror --target localhost --mirror git -o json
```

- --mirror takes git or artifacts (qits-3004), or images (qits-3005); any other is refused: HTTP 400 UNKNOWN_MIRROR.
- `qits targets show -o json` reads mirrorResets.<mirror>.generation, the reset asked for; the runner's nodeMirror health check reports the one it applied.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets greenlight

Lift a target's quarantine. The service quarantines a target itself, after a failed health check, or when it registers.

POST /system/api/targets/{id}/greenlight, no body. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design.

```
qits targets greenlight --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets greenlight --target localhost
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets healthcheck

Ask a connected target for a health check now. The result arrives with a later `qits targets show`.

POST /system/api/targets/{id}/healthcheck, no body (HTTP 202 {requestId}). Any credential may call it, qits:agent included.

```
qits targets healthcheck --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets healthcheck --target localhost
```

- A disconnected target is refused: HTTP 409 TARGET_UNAVAILABLE.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets login-check

Ask a connected target to probe its credential volume's sign-in again. The result shows in a later `qits targets show` or `qits targets list`.

POST /system/api/targets/{id}/login-check, no body (HTTP 202). It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design.

```
qits targets login-check --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets login-check --target localhost
```

- A disconnected target is refused: HTTP 409 TARGET_UNAVAILABLE.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets delete

Decommission a target: retire its runner and give its credentials back.

DELETE /system/api/targets/{id}. It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets delete --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets delete --target localhost
```

- A target that still holds a lease that has not ended is refused: HTTP 409 TARGET_BUSY.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets leases

Leases, oldest first: filter by target, slot type (workspace, desk or release) or state. Each lease shows its work key and, for a release lease, the MB of release memory it takes (a QUEUED one: the MB it waits for). show reads one lease; end ends one.

GET /system/api/leases?targetId=&slotType=&state=. qits:admin, qits:admin-agent, qits:desk-admin and qits:agent read every lease; qits:system reads only its own.

```
qits targets leases [--output table|json] [--state <state>] [--system-url <url>] [--target <name|id>] [--type workspace|desk|release]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--state <state>` | Only this state: QUEUED, GRANTED, RUNNING, EXITED, FAILED, ENDING or ENDED. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |
| `--target <name\|id>` | Only this target's leases. |
| `--type workspace\|desk\|release` | Only this slot type. |

### Examples

```
qits targets leases
qits targets leases --target localhost
qits targets leases --type workspace --state RUNNING
qits targets leases --type release
qits targets leases --type release --state QUEUED
qits targets leases show 3f2a9c1e-0000-4000-8000-000000000001
qits targets leases end 3f2a9c1e-0000-4000-8000-000000000001 --reason 'stuck in ENDING'
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets leases show

Show one lease: its slot type, owner, state and detail, its resolvers and whether they are stale, its target, its OOM kills and peak memory, and when it was requested, granted, started and ended. A lease the ENDING deadline or an operator ended says so in its detail.

GET /system/api/leases/{id}. qits:admin, qits:admin-agent, qits:desk-admin and qits:agent read any lease; qits:system reads only its own.

```
qits targets leases show [--output table|json] [--system-url <url>] <lease id>
```

| Name | What it does |
|---|---|
| `<lease id>` | The lease's id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets leases show 3f2a9c1e-0000-4000-8000-000000000001
qits targets leases show 3f2a9c1e-0000-4000-8000-000000000001 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets leases end

End a lease, then show it. A queued lease, or one with no target, is ENDED at once. A granted or running one goes ENDING: its runner removes the container and reports it gone, and then it is ENDED. A lease already ENDING that an operator ends goes ENDED at once: that is the door for a lease stuck in ENDING because its runner never reported.

The owning service (qits-release, qits-workspaces) hears of it from the lease's change event and lets go of its run or slot.

DELETE /system/api/leases/{id}?reason=. It needs qits:admin, qits:admin-agent or qits:desk-admin, which end any lease, or qits:system, which ends only its own (HTTP 403 NOT_YOUR_LEASE). An operator's end is audited (target_audit, LEASE_END). qits:agent alone is refused (HTTP 403).

```
qits targets leases end [--output table|json] [--reason <text>] [--system-url <url>] <lease id>
```

| Name | What it does |
|---|---|
| `<lease id>` | The lease's id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--reason <text>` | Why it is ended: recorded in the audit row, and in the detail of an ENDING lease. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets leases end 3f2a9c1e-0000-4000-8000-000000000001
qits targets leases end 3f2a9c1e-0000-4000-8000-000000000001 --reason 'runner gone'
```

- --reason is recorded in the audit row, and in the detail of an ENDING lease it ends.
- Ending a lease stops what runs in it: a release step, or an agent's workspace container.

### Exit codes

- `0` The lease is ENDING or ENDED; it is printed.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets sign-in

Sign a target's credential volume in for a harness: starts a sign-in on the target (or resumes one with --sign-in), prints its URL and code as the runner reports them, pastes a claude code typed on stdin back to it, and waits for the harness to report signed in.

GET /system/api/targets/{id}; POST .../sign-ins {harness} (or POST .../sign-ins/{id}/code {code} to resume with --sign-in and --code); then GET .../sign-ins/{id} every 2s until the sign-in ends, then GET /system/api/targets/{id} every 2s until login.<harness> is PRESENT, or --timeout passes. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design.

Already PRESENT: prints that and exits at once, nothing is started.

Without --target it starts nothing: it reads GET /system/api/targets and lists each target whose login for --harness is not PRESENT, with its login state and slots, and under each the command that signs it in. With every target signed in it says so. That read is open to any credential, qits:agent included.

```
qits targets sign-in [--code <code>] [--harness claude|kimi] [--output table|json] [--sign-in <id>] [--system-url <url>] [--target <name|id>] [--timeout <duration>]
```

| Name | What it does |
|---|---|
| `--code <code>` | The code the browser showed, posted to --sign-in instead of reading one from stdin. |
| `--harness claude\|kimi` | The harness to sign in, or to list the targets for. Default: claude. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--sign-in <id>` | Resume this sign-in instead of starting a new one. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |
| `--target <name\|id>` | The target's name or id. Left out: list the targets that need a sign-in, and start nothing. |
| `--timeout <duration>` | How long to wait: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H). Default: 10m. |

### Examples

```
qits targets sign-in
qits targets sign-in --harness kimi
qits targets sign-in --target localhost
qits targets sign-in --target localhost --harness kimi --timeout 2h
qits targets sign-in --target localhost --sign-in <id> --code 123456
```

- A claude sign-in pauses at AWAITING_CODE and asks for the code on stdin. With none given (stdin closed or empty), it prints the command that resumes the same sign-in with --sign-in and --code, and exits 1: the sign-in itself keeps running on the target until it expires.
- --sign-in resumes a sign-in already running, whose URL or code this command already showed; --code needs --sign-in and is a usage error alone.
- FAILED, EXPIRED or CANCELLED fails naming the state and its detail. --timeout reached deletes the sign-in (best effort) and fails naming the last state.
- Without --target, the list is the answer: it exits 0 whether or not a target needs a sign-in. --sign-in and --code need --target.
- --output has no effect here: this command prints notices, never the service's answer.

### Exit codes

- `0` The harness reports PRESENT (already, or once the sign-in succeeds); or, without --target, the targets that need a sign-in were listed (or none does).
- `1` The platform refused or cannot be reached, the sign-in failed, expired or was cancelled, no code was given at AWAITING_CODE, or --timeout passed (the message names the last state, or the command that resumes).
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker

A target's own docker containers and volumes: list and inspect them, read a container's log (or a lease's own, by its id), run a command in one, stop or remove one, read the target's disk use, free its disk with the garbage collection doors (gc), and read the target's audit trail.

The runner answers only for resources it owns (named qits-system-runner-*, or labelled qits.system.runner=<targetId>); its own process container refuses exec, stop and rm.

### Notes

- It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

## qits targets docker ps

The target runner's own containers (docker ps -a).

GET /system/api/targets/{id}/docker/containers. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker ps --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker ps --target localhost
qits targets docker ps --target localhost -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker inspect

docker inspect of one of the runner's containers, secrets redacted.

GET /system/api/targets/{id}/docker/containers/{name}. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker inspect --target <name|id> [--output table|json] [--system-url <url>] <name>
```

| Name | What it does |
|---|---|
| `<name>` | The container's name. |
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker inspect --target localhost qits-system-runner-work-ws-1-a1b2c3d4
```

- HTTP 404: no such target, or no such container of its runner.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker logs

A container's log: either --target and its name, or --lease and the lease ends up on its own container.

GET /system/api/targets/{id}/docker/containers/{name}/logs?tail=&since=, or GET /system/api/leases/{id}/logs?tail=&since= for --lease. text/plain. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker logs [--lease <id>] [--output table|json] [--since <s>] [--system-url <url>] [--tail <n>] [--target <name|id>] [<name>]
```

| Name | What it does |
|---|---|
| `<name>` | The container's name; required with --target, and not given with --lease. |
| `--lease <id>` | A lease's id: reads its own container's log, on its target. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--since <s>` | Only lines at or after this time. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |
| `--tail <n>` | The newest lines to read. |
| `--target <name\|id>` | The target's name or id; needs the container's name too. |

### Examples

```
qits targets docker logs --target localhost qits-system-runner-work-ws-1-a1b2c3d4
qits targets docker logs --target localhost qits-system-runner-work-ws-1-a1b2c3d4 --tail 50
qits targets docker logs --lease 3f2a9c1e-0000-4000-8000-000000000001
```

- --tail defaults to 200 and is capped at 5000 by the service; the output is capped at 1 MiB, and a notice on stderr says so when the service cut it.
- --lease reads the lease's own container, resolved by its target and the qits.system.runner.lease label; HTTP 404: no such lease, it is on no target, or its container is gone. HTTP 409 TARGET_UNAVAILABLE: its target is not connected.
- -o json has no effect here: the log is always printed as text.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker exec

docker exec in one of the runner's containers: no TTY, no stdin.

POST /system/api/targets/{id}/docker/containers/{name}/exec {argv, timeoutSeconds?}. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker exec --target <name|id> [--output table|json] [--system-url <url>] [--timeout <seconds>] <name> [<argv>]
```

| Name | What it does |
|---|---|
| `<name>` | The container's name. |
| `<argv>` | The command and its arguments, after --; no shell is put in front. |
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |
| `--timeout <seconds>` | How long it may run; default 30, at most 120. |

### Examples

```
qits targets docker exec --target localhost qits-system-runner-work-ws-1-a1b2c3d4 -- ls -la
qits targets docker exec --target localhost qits-system-runner-work-ws-1-a1b2c3d4 --timeout 60 -- cat /etc/hostname
```

- --timeout defaults to 30 and is capped at 120 by the service; stdout and stderr are capped at 1 MiB each, each with its own truncation notice on stderr.
- The exit code is the command run in the container's, printed and also this command's own exit code when it is 0..125 (a shell's reserved range above that prints but is not repeated as this command's exit, to keep it inside this CLI's own codes).
- HTTP 403 DOCKER_REFUSED: the runner's own process container.

### Exit codes

- `0-125` The command ran, with this exit code.
- `126,127` The command ran; its own exit code is printed, but not repeated here.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker stop

docker stop -t 10 of one of the runner's containers.

POST /system/api/targets/{id}/docker/containers/{name}/stop, no body. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker stop --target <name|id> [--output table|json] [--system-url <url>] <name>
```

| Name | What it does |
|---|---|
| `<name>` | The container's name. |
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker stop --target localhost qits-system-runner-work-ws-1-a1b2c3d4
```

- HTTP 403 DOCKER_REFUSED: the runner's own process container.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker rm

docker rm -f of one of the runner's containers.

DELETE /system/api/targets/{id}/docker/containers/{name}. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker rm --target <name|id> [--output table|json] [--system-url <url>] <name>
```

| Name | What it does |
|---|---|
| `<name>` | The container's name. |
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker rm --target localhost qits-system-runner-work-ws-1-a1b2c3d4
```

- HTTP 403 DOCKER_REFUSED: the runner's own process container.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker volumes

The target runner's own volumes (docker volume ls): those carrying its owner label, and those a container it owns mounts.

GET /system/api/targets/{id}/docker/volumes; with --size also GET /system/api/targets/{id}/docker/volume-sizes. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker volumes --target <name|id> [--output table|json] [--size] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--size` | Also read each volume's size (docker system df -v), which can take up to 150 s. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker volumes --target localhost
qits targets docker volumes --target localhost --size
```

- OWNED BY says why the runner counts a volume as its own: label (it carries the runner's owner label) or mirror (the target's node mirror holds it). A dash: the service did not say.
- --size adds a SIZE column from docker system df -v, in docker's decimal units (1.5GB). A dash: docker did not measure that volume, or did not list it. Measuring walks every volume, so it can take a while: the service waits up to 135 s for the runner, and this command up to 150 s.
- When the sizes cannot be read (HTTP 403, 502 DOCKER_FAILED, 504 because the runner did not answer in time, or no answer within 150 s), the listing is printed without them and one line on stderr says why. -o json with --size adds sizeBytes and links to each row.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker volume

docker volume inspect of one of the runner's volumes (labelled, or mounted by a container it owns), secrets redacted. No size: docker system df walks every volume (qits targets docker volumes --size reads it).

GET /system/api/targets/{id}/docker/volumes/{name}. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker volume --target <name|id> [--output table|json] [--system-url <url>] <name>
```

| Name | What it does |
|---|---|
| `<name>` | The volume's name. |
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker volume --target localhost qits-system-runner-work-ws-1-a1b2c3d4
```

- HTTP 404: no such target, or no such volume of its runner.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker df

The target's disk use (docker system df): images, containers, local volumes and the build cache, each with its count, how many are in use, its size and what could be reclaimed.

GET /system/api/targets/{id}/docker/disk-usage. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker df --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker df --target localhost
qits targets docker df --target localhost -o json
```

- The whole docker host's use, not only the runner's own resources: docker system df has no filter. Sizes are docker's own strings (2.1GB, 0B), printed as they come.
- docker system df walks every image, container and volume, so it can take a while: the service waits up to 135 s for the runner, and this command up to 150 s.
- HTTP 404: no such target. HTTP 409: the target is not connected. HTTP 502 DOCKER_FAILED: the runner's answer was not docker's. HTTP 504: the runner did not answer in time.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker gc

Free a target's disk: remove its unused images, its unused volumes or prune its build cache, as far as the target's host cleanup scope allows (OWN: dangling images and build cache only; NODE: also unused, unpinned tagged images and anonymous unused volumes; `qits targets update --host-cleanup OWN|NODE`).

Every command is a DRY RUN unless given --no-dry-run: it reports what would go and removes nothing.

### Examples

```
qits targets docker gc images --target localhost
qits targets docker gc images --target localhost --no-dry-run --min-age PT6H
qits targets docker gc volumes --target localhost --no-dry-run
qits targets docker gc build-cache --target localhost --keep-storage-bytes 10737418240
```

- It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker gc images

Remove a target's unused images within its host cleanup scope. OWN removes only dangling images; NODE also removes unused tagged images nothing pins. An image in use, younger than --min-age, or named by --keep or --keep-prefix is always kept.

A DRY RUN unless given --no-dry-run. POST /system/api/targets/{id}/docker/gc/images with {dryRun, minAge?, keep, keepPrefixes}. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker gc images --target <name|id> [--dry-run] [--keep <ref>...] [--keep-prefix <prefix>...] [--min-age <duration>] [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `--dry-run` | Report what would go and remove nothing (the default); --no-dry-run removes. |
| `--keep <ref>...` | An image reference to keep (PINNED). Repeatable. |
| `--keep-prefix <prefix>...` | A reference prefix whose images are kept (PINNED). Repeatable. |
| `--min-age <duration>` | An ISO-8601 duration (PT6H, P1D): an image younger than it is kept TOO_YOUNG. Left out, the runner's default. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker gc images --target localhost
qits targets docker gc images --target localhost --min-age PT6H --keep-prefix registry.qits.wohlben.eu/qits/workspace:2026
qits targets docker gc images --target localhost --no-dry-run -o json
```

- Kept reasons: IN_USE, PROTECTED, PINNED, TOO_YOUNG, OUT_OF_SCOPE. Removed: DANGLING, UNPINNED.
- The table counts by reason; -o json prints the report, every image included.
- HTTP 404: no such target. HTTP 409 TARGET_OFFLINE: the target is not connected; HTTP 409 RUNNER_TOO_OLD: its runner predates host cleanup. HTTP 400: a bad option. HTTP 502 DOCKER_FAILED: the runner failed. HTTP 504 DOCKER_TIMEOUT: no answer within 615 s; this command waits up to 620 s.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker gc volumes

Remove a target's anonymous unused volumes, within its host cleanup scope: only NODE removes any. A named volume, a volume in use or one younger than --min-age is kept.

A DRY RUN unless given --no-dry-run. POST /system/api/targets/{id}/docker/gc/volumes with {dryRun, minAge?}. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker gc volumes --target <name|id> [--dry-run] [--min-age <duration>] [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `--dry-run` | Report what would go and remove nothing (the default); --no-dry-run removes. |
| `--min-age <duration>` | An ISO-8601 duration (PT1H, P1D): a volume younger than it is kept TOO_YOUNG. Left out, the runner's default. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker gc volumes --target localhost
qits targets docker gc volumes --target localhost --no-dry-run --min-age PT1H
```

- Kept reasons: IN_USE, NAMED, TOO_YOUNG, OUT_OF_SCOPE. Removed: ANONYMOUS_UNUSED.
- The table counts by reason; -o json prints the report, every volume included.
- HTTP 404: no such target. HTTP 409 TARGET_OFFLINE: the target is not connected; HTTP 409 RUNNER_TOO_OLD: its runner predates host cleanup. HTTP 400: a bad option. HTTP 502 DOCKER_FAILED: the runner failed. HTTP 504 DOCKER_TIMEOUT: no answer within 615 s; this command waits up to 620 s.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker gc build-cache

Prune a target's build cache, the host's and each builder's, down to what --keep-storage-bytes and --builder-keep-storage-bytes leave. It prunes on every host cleanup scope.

A DRY RUN unless given --no-dry-run. POST /system/api/targets/{id}/docker/gc/build-cache with {dryRun, keepStorageBytes?, builderKeepStorageBytes?}. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker gc build-cache --target <name|id> [--builder-keep-storage-bytes <bytes>] [--dry-run] [--keep-storage-bytes <bytes>] [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `--builder-keep-storage-bytes <bytes>` | What each builder's cache is pruned down to, at least 0. Left out, the runner's default. |
| `--dry-run` | Report what would go and remove nothing (the default); --no-dry-run removes. |
| `--keep-storage-bytes <bytes>` | What the host's build cache is pruned down to, at least 0. Left out, the runner's default. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker gc build-cache --target localhost
qits targets docker gc build-cache --target localhost --no-dry-run --keep-storage-bytes 10737418240
```

- Left out, each size is the runner's default. A dry run reports what it would prune down to in the detail and reclaims 0 bytes.
- HTTP 404: no such target. HTTP 409 TARGET_OFFLINE: the target is not connected; HTTP 409 RUNNER_TOO_OLD: its runner predates host cleanup. HTTP 400: a bad option. HTTP 502 DOCKER_FAILED: the runner failed. HTTP 504 DOCKER_TIMEOUT: no answer within 615 s; this command waits up to 620 s.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets docker audit

The target's docker audit rows, newest first: every call this group made against it, refusals and timeouts included.

GET /system/api/targets/{id}/docker/audit?limit=. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone and qits:system are refused (HTTP 403) by design. Every call is a target_audit row (DOCKER_<op>), written before it answers, refusals and timeouts included; `qits targets docker audit` reads them back. An inspect's environment and label values, and a log's or an exec's output, whose key looks like a secret are ***; the runner redacts its own answer and the service redacts inspect and listing JSON again. The runner only touches its own target's containers and volumes.

```
qits targets docker audit --target <name|id> [--limit <n>] [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `--limit <n>` | At most this many rows. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets docker audit --target localhost
qits targets docker audit --target localhost --limit 20
```

- --limit defaults to 100 and is capped at 500 by the service.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets work-volumes

The volumes that keep a piece of work's state on the target it ran on: read them, by owner and target, or purge one so that work is free to run on any target again.

A lease whose work has a volume is placed on that volume's target only; a purge is how to undo that.

### Notes

- It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone is refused (HTTP 403) by design.

## qits targets work-volumes list

Every work volume, by owner then work key: its owner, work key, target (by name), volume name, and since when a purge is pending, if one is.

GET /system/api/work-volumes?ownerApp=&targetId=. It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets work-volumes list [--output table|json] [--owner <app>] [--system-url <url>] [--target <name|id>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--owner <app>` | Only this owner's volumes: qits-workspaces or qits-projects. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |
| `--target <name\|id>` | Only the volumes on this target: its name or id. |

### Examples

```
qits targets work-volumes list
qits targets work-volumes list --owner qits-workspaces
qits targets work-volumes list --target localhost -o json
```

- The TARGET column names the target when `qits targets list` can read it, and shows its id otherwise.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets work-volumes purge

Purge one work volume: it is marked, and the runner of its target removes it with the next state it is sent. The work it held is then free to run on any target.

DELETE /system/api/work-volumes/{ownerApp}/{workKey} (HTTP 202, the volume). It needs qits:admin, qits:admin-agent or qits:desk-admin, which a person's token or the delivery desk's carries. qits:agent alone is refused (HTTP 403) by design. Every call is audited (target_audit, WORK_VOLUME_PURGE), a refused one too.

```
qits targets work-volumes purge [--output table|json] [--system-url <url>] <ownerApp> <workKey>
```

| Name | What it does |
|---|---|
| `<ownerApp>` | The volume's owner: qits-workspaces or qits-projects. |
| `<workKey>` | The volume's work key (`qits targets work-volumes list` shows it). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets work-volumes purge qits-workspaces ws-17
qits targets work-volumes purge qits-workspaces ws-17 -o json
```

- A purge is the un-pin: a lease whose work has a volume is placed on that volume's target only, and there is no other way to let it go elsewhere.
- A QUEUED lease of that work does not block a purge: it waits, and is placed afresh once the volume is gone. HTTP 409 WORK_VOLUME_IN_USE while a lease of that work is GRANTED, RUNNING, EXITED, FAILED or ENDING. HTTP 404: that owner has no such volume.
- A volume on an offline target stays marked until its runner reports again.

### Exit codes

- `0` The volume is marked for purge; it is printed.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets swarm-services

List the services of the platform's own swarm: each service's name, mode, running and wanted replicas, image, published ports and when it was last updated.

GET /system/api/swarm/services (HTTP 200, a list of {id, name, mode, replicas, image, ports, updatedAt}). These are the platform's services on its swarm, not a target's own containers: `qits targets docker ps` lists those.

```
qits targets swarm-services [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets swarm-services
qits targets swarm-services -o json
```

- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets usage

Every target's live use, one row per node: whether its runner is online, CPU busy (the share of all its cores, and how many), memory used of total, release memory leased of offered, storage used of total (the disk docker keeps its data on), its running and queued leases, and when its runner sent the figures. Each runner sends them every 5 seconds; an offline target shows its last.

Running leases are its granted, running and ending ones, its standing release preparer left out. Queued leases are the ones that can only run there. A line under the table counts the queued leases any target may take.

GET /system/api/targets/usage. Any credential may call it, qits:agent included.

```
qits targets usage [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets usage
qits targets usage -o json
```

- A dash is a figure the runner could not read or has not sent since qits-system started.
- -o json prints the service's answer as it is, in bytes and MB.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets maintenance

A target's maintenance windows. While a window holds a target, it is granted no new lease; its running leases finish (drain, the default) or are ended when the window starts (--end-leases). `start` and `end` set and end the target's one ad hoc window, now or from a time, until a time or until ended; `schedule add|list|remove` are its recurring windows (days of the week, a start and an end in a time zone), which always drain.

`qits targets list` and `qits targets show` say which window holds a target, until when, and when its schedules next start.

### Notes

- start, end, schedule add and schedule remove: It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.
- schedule list: Any credential may call it, qits:agent included.

## qits targets maintenance start

Put a target in maintenance: set its ad hoc window, now or from --starts-at, until --until or until `qits targets maintenance end`. While it holds, the target is granted no new lease; its running leases finish (drain), or with --end-leases are ended when the window starts. A target has one ad hoc window: starting another replaces it.

POST /system/api/targets/{id}/maintenance with {startsAt?, until?, reason?, leases?} (HTTP 200, the target). It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets maintenance start --target <name|id> [--end-leases] [--output table|json] [--reason <text>] [--starts-at <instant|duration>] [--system-url <url>] [--until <instant|duration>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `--end-leases` | End the target's running leases when the window starts (leases END), rather than letting them finish (DRAIN, the default). |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--reason <text>` | Why, at most 1024 characters; shown to whoever reads the target. |
| `--starts-at <instant\|duration>` | When the window starts: an instant, or a duration from now such as 30m. Left out, now. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |
| `--until <instant\|duration>` | When the window ends by itself: an instant, or a duration such as 2h. Left out, it holds until `qits targets maintenance end`. |

### Examples

```
qits targets maintenance start --target lab --until 2h --reason 'kernel upgrade'
qits targets maintenance start --target lab --starts-at 2026-12-18T22:00:00Z --until 4h
qits targets maintenance start --target lab --end-leases
```

- --until and --starts-at take an instant (2026-12-17T18:00:00Z, or with an offset) or a duration (2h, 90m, 1d, 1h30m, PT2H). A duration in --until counts from --starts-at when given, else from now.
- Without --end-leases no leases field is sent, which the service reads as DRAIN.
- HTTP 400: a malformed time, an --until not after the start and now, or a reason over 1024 characters.
- -o json prints the target as the service answers it.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets maintenance end

End a target's ad hoc maintenance window now, whether it is active or still to start. Its schedules stay: `qits targets maintenance schedule remove` removes one.

DELETE /system/api/targets/{id}/maintenance (HTTP 200, the target). It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets maintenance end --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets maintenance end --target lab
```

- A target with no ad hoc window is answered the same, and nothing changes.
- -o json prints the target as the service answers it.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets maintenance schedule

A target's recurring maintenance windows: on the given days of the week, from a start to an end time in a time zone. A scheduled window always drains: running leases finish, and nothing new is granted while it holds.

### Notes

- add and remove: It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.
- list: Any credential may call it, qits:agent included.

## qits targets maintenance schedule add

Add a recurring maintenance window to a target: on --days (every day when left out), from --start to --end, local time in --zone. An --end at or before --start ends the next day (22:00 to 06:00 runs over midnight); equal to --start is a whole day.

POST /system/api/targets/{id}/maintenance/schedules with {days?, start, end, zone, reason?} (HTTP 201, the schedule). It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets maintenance schedule add --end <HH:mm> --start <HH:mm> --target <name|id> --zone <IANA zone> [--days <day>...] [--output table|json] [--reason <text>] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--end <HH:mm>` | Required. When each window ends, local time in --zone. |
| `--start <HH:mm>` | Required. When each window starts, local time in --zone. |
| `--target <name\|id>` | Required. The target's name or id. |
| `--zone <IANA zone>` | Required. The time zone the times are read in, such as Europe/Berlin or UTC. |
| `--days <day>...` | The days a window starts on: MON, TUE, WED, THU, FRI, SAT, SUN. Left out, every day. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--reason <text>` | Why, at most 1024 characters. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets maintenance schedule add --target lab --days SAT,SUN --start 22:00 --end 06:00 --zone Europe/Berlin --reason 'nightly backups'
qits targets maintenance schedule add --target lab --start 03:00 --end 04:00 --zone UTC
```

- --days takes MON..SUN or the whole names, any case, comma-separated.
- HTTP 400: an unknown zone, or a target that holds 32 schedules already.
- -o json prints the schedule as the service answers it.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets maintenance schedule list

A target's recurring maintenance windows, oldest first: each one's id, days, start, end, zone, next start, reason and who added it.

GET /system/api/targets/{id}/maintenance/schedules. Any credential may call it, qits:agent included.

```
qits targets maintenance schedule list --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets maintenance schedule list --target lab
qits targets maintenance schedule list --target lab -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits targets maintenance schedule remove

Remove one of a target's recurring maintenance windows. A window of it that holds the target now ends with it.

DELETE /system/api/targets/{id}/maintenance/schedules/{scheduleId} (HTTP 204). It needs qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system, which a person's token, the delivery desk's or qits-system's own carries. qits:agent alone is refused (HTTP 403) by design.

```
qits targets maintenance schedule remove --schedule <id> --target <name|id> [--output table|json] [--system-url <url>]
```

| Name | What it does |
|---|---|
| `--schedule <id>` | Required. The schedule's id. |
| `--target <name\|id>` | Required. The target's name or id. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--system-url <url>` | qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived from the idp address, like the other services. |

### Examples

```
qits targets maintenance schedule remove --target lab --schedule 3f2a9c1e-0000-4000-8000-000000000003
```

- `qits targets maintenance schedule list` shows each schedule's id. HTTP 404: no such schedule on that target.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits toggles

The platform's feature toggles in qits-toggles: list them, show one with its ordered rules, and replace a toggle's rules. A toggle is declared in qits-toggles-service's code and nowhere else, so there is no create and no delete here.

### Notes

- Rules are tried in order and the first that matches decides: USER (the caller, or the user a service acts for, is one of userSubjects), TIME (now is after afterInstant), and STATIC, which always matches and is always the last.
- Reading takes any signed-in caller. Changing the rules takes qits:admin or qits:desk-admin.
- --output and --toggles-url may come before or after the command.

## qits toggles list

List every declared toggle, sorted as the service answers: its slug, its declared default, its rules' version and how many rules it has, when a deployed consumer's pact last used it, and the removal ticket filed once none has for three days.

```
qits toggles list [--output table|json] [--toggles-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): for people. json: the service's answer, pretty-printed. |
| `--toggles-url <url>` | The toggles service's base URL, without /toggles. Default: QITS_TOGGLES_URL, else the session's idp address with `idp` swapped for `toggles`. |

### Examples

```
qits toggles list
qits toggles list -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits toggles show

Show one toggle: its description, declared default, version and usage, and its rules in the order they are tried.

```
qits toggles show [--output table|json] [--toggles-url <url>] <slug>
```

| Name | What it does |
|---|---|
| `<slug>` | The toggle's slug, as the list names it. |
| `-o, --output table\|json` | table (the default): for people. json: the service's answer, pretty-printed. |
| `--toggles-url <url>` | The toggles service's base URL, without /toggles. Default: QITS_TOGGLES_URL, else the session's idp address with `idp` swapped for `toggles`. |

### Examples

```
qits toggles show toggles-smoke
qits toggles show toggles-smoke -o json
```

- A slug no declaration names is HTTP 404.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits toggles set-rules

Replace one toggle's ordered rules.

Reads {"version":<n>,"rules":[...]} on stdin and sends it unchanged to PUT /toggles/api/toggles/{slug}/rules. version is the toggle's version as it was read; a rule is {"kind":"USER"|"TIME"|"STATIC","value":true|false,"userSubjects":[...],"afterInstant":"<instant>"}, and exactly one STATIC rule comes last. Prints the toggle as it is now, with its new version.

With nothing on stdin (a terminal, or empty) it sends nothing, prints the body it wants, and exits with 0.

```
qits toggles set-rules [--output table|json] [--toggles-url <url>] <slug>
```

| Name | What it does |
|---|---|
| `<slug>` | The toggle's slug, as the list names it. |
| `-o, --output table\|json` | table (the default): for people. json: the service's answer, pretty-printed. |
| `--toggles-url <url>` | The toggles service's base URL, without /toggles. Default: QITS_TOGGLES_URL, else the session's idp address with `idp` swapped for `toggles`. |

### Examples

```
qits toggles set-rules toggles-smoke </dev/null
qits toggles show toggles-smoke -o json | jq '{version, rules}' > rules.json
qits toggles set-rules toggles-smoke < rules.json
echo '{"version":3,"rules":[{"kind":"STATIC","value":true}]}' | qits toggles set-rules toggles-smoke
```

- The second and third lines edit the rules as they are: show prints version and rules in the shape set-rules takes.
- A USER rule's userSubjects are bearer subjects: a person's is their subject id, which `qits users subjects` lists; an agent's is its tok-... id.
- Refusals: 400 rules the service does not take (it names the rule's position), 403 a caller without qits:admin or qits:desk-admin, 404 an unknown slug, 409 the rules changed since that version was read: show the toggle again and resend with its version.

### Exit codes

- `0` The rules are replaced, or nothing was put in and the body is described.
- `1` The platform refused (HTTP 400, 403, 404 or 409, with the service's own sentence), or cannot be reached.
- `2` Used wrongly (for example a body that is not a JSON object), not signed in, or the session ended.

## qits dns

The platform's DNS records in qits-dns: every name with what it answers in the public zone and in its two views, and the shadow report of what it would change.

### Notes

- The views: overlay (port 53) answers containers on qits-private; tunnel (port 5300) answers WireGuard peers through 100.96.0.1. A private name answers the service's own address (target service); a public name answers the node (target node).
- Reading takes qits:agent, qits:admin or qits:system.
- qits-dns is a private app: on a workstation it answers through `qits network-access up`.
- --output and --dns-url may come before or after the command.

## qits dns records

List every name qits-dns knows, sorted by name: its exposure, environment and application, its target (node or service) and where that came from (platform, deployment or override), and what it answers in the public zone, the tunnel view and the overlay view.

Sends GET /dns/api/records.

```
qits dns records [--application <application>] [--dns-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--application <application>` | Only the names of this application, as its deployments.yml names it. The service answers every name; the filter is applied here, and not to the json form. |
| `--dns-url <url>` | The dns service's base URL, without /dns. Default: QITS_DNS_URL, else the session's idp address with `idp` swapped for `dns`. |
| `-o, --output table\|json` | table (the default): for people. json: the service's answer, pretty-printed. |

### Examples

```
qits dns records
qits dns records --application qits-ci
qits dns records -o json
```

- An answer is "A <address>[,...]", "CNAME <name>", or an rcode (SERVFAIL until the service has read its events once). A zone answer of - means nothing is written for the name.
- HTTP 503: the service has not read its projection yet; try again shortly.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits dns shadow

Show the shadow report: what the last zone pass wrote (write mode) or would write (shadow mode). An entry with EXPECTED is a known, accepted change. The last line counts the changes and those not expected.

The zone-writer cutover waits for a report with nothing that is not expected.

Sends GET /dns/api/shadow.

```
qits dns shadow [--check] [--dns-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--check` | Exit with 3 when a difference is not expected, for a script or a gate. |
| `--dns-url <url>` | The dns service's base URL, without /dns. Default: QITS_DNS_URL, else the session's idp address with `idp` swapped for `dns`. |
| `-o, --output table\|json` | table (the default): for people. json: the service's answer, pretty-printed. |

### Examples

```
qits dns shadow
qits dns shadow --check && echo ready for write mode
qits dns shadow -o json
```

### Exit codes

- `0` Done; with --check, every difference is expected.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).
- `3` With --check: at least one difference is not expected. The report is printed as without it.

## qits certificate

This workload's client certificate from qits-certificates (mTLS): issue one into a directory, or keep one there, renewed, for as long as this runs.

The key is an EC P-256 key made on this machine; only a certificate request (CSR) leaves it, to POST /certificates/api/workload-certificates, with the caller's bearer (QITS_TOKEN in a workspace, the session on a workstation).

### Notes

- Who the certificate names comes from the bearer alone, never from the CSR: urn:qits:principal:application:<app> for a service client, urn:qits:principal:agent:<id> (and urn:qits:project:<id>) for a workspace agent, urn:qits:principal:project:<id> for a project agent or desk token. A person's token and an exchanged token get none (HTTP 403).
- The files: key.pem (0600), cert.pem and chain.pem (the certificate, then the CA that signed it) in --dir, which is 0700. Each is written to a temporary file and renamed into place, the key first.
- A certificate lives one day. It is never printed, and neither is the key.

## qits certificate issue

Issue one workload certificate for the caller's principal into --dir, and stop.

```
qits certificate issue [--certificates-url <url>] [--dir <dir>]
```

| Name | What it does |
|---|---|
| `--certificates-url <url>` | The certificates service's base URL, without /certificates. Default: QITS_CERTIFICATES_URL, else the session's idp address with `idp` swapped for `certificates`. |
| `--dir <dir>` | Where key.pem, cert.pem and chain.pem go. Default: $QITS_WORKLOAD_CERT_DIR, else /run/qits/workload. |

### Examples

```
qits certificate issue
qits certificate issue --dir /tmp/workload
```

- It prints the principal, the serial and notAfter, never the key.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits certificate keep

Issue a workload certificate into --dir, then renew it at 2/3 of its life (about every 16 hours, give or take 10%) until SIGTERM or SIGINT. Each renewal makes a new key.

A failed renewal keeps the files and tries again after 30 s, doubling up to 10 min. It logs one line per certificate and one per failure streak to stderr.

```
qits certificate keep [--certificates-url <url>] [--dir <dir>]
```

| Name | What it does |
|---|---|
| `--certificates-url <url>` | The certificates service's base URL, without /certificates. Default: QITS_CERTIFICATES_URL, else the session's idp address with `idp` swapped for `certificates`. |
| `--dir <dir>` | Where key.pem, cert.pem and chain.pem go. Default: $QITS_WORKLOAD_CERT_DIR, else /run/qits/workload. |

### Examples

```
qits certificate keep &
qits certificate keep --dir /run/qits/workload
```

- A refusal the service would repeat every time (400, 401, 403: a person's or an exchanged token, say) stops it with exit 1; the files already written stay.

### Exit codes

- `0` Stopped by SIGTERM or SIGINT.
- `1` The certificates service refuses this token, or a certificate cannot be written.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits git-login

Sign this workstation in for Git pushes to the platform's git host, through the browser. Run it once; afterwards Git gets its token from `qits git-credential`.

The sign-in may push branches under refs/heads/external/ and nothing else. It is stored in $XDG_CONFIG_HOME/qits/git.json, apart from the session of `qits login`.

```
qits git-login [--configure] [--git-host <url>] [--idp-url <url>] [--no-browser] [--timeout <seconds>]
```

| Name | What it does |
|---|---|
| `--configure` | Also run the `git config --global` commands that make Git ask `qits git-credential` for this git host (and no other), and, while the network-access companion runs, send that host through it. |
| `--git-host <url>` | The git host's address. Default: QITS_GIT_HOST_URL, else the idp's host with `idp` swapped for `githost` (https://githost.qits.<QITS_DOMAIN>). |
| `--idp-url <url>` | The idp's public base URL. Default: QITS_IDP_URL, else the idp of the `qits login` session, else https://idp.qits.<QITS_DOMAIN>/idp; with none of them, the command refuses. |
| `--no-browser` | Only print the sign-in address; do not start a browser. |
| `--timeout <seconds>` | How long to wait for the browser to come back. Default: 300. |

### Examples

```
qits git-login --configure
git push <remote> HEAD:refs/heads/external/log-view
```

- The git host refuses a push to any other ref, main included. A push releases nothing: ask for a release with `qits release-request`.
- --configure sets the credential helper for the git host only; a global helper (for example for GitHub) stays.
- The git host is a private app. While `qits network-access up` has the companion running, --configure also sets the git host's http.<origin>.proxy to it, so Git reaches the host through the tunnel; `network-access up` and `down` keep that line in step later.

### Exit codes

- `0` Signed in.
- `1` The sign-in did not complete (the browser did not come back in time, or the idp refused).
- `2` Used wrongly, or the git host cannot be worked out.

## qits git-credential

Git's credential helper for the platform's git host. Git runs it; a person does not.

On a workstation `qits git-login` sets it up: get prints that sign-in's access token, refreshing it first when needed. store is ignored. erase drops the cached access token and keeps the sign-in.

With a workspace token (QITS_TOKEN) get answers the git host only, https://githost.qits.<QITS_DOMAIN>, with that token, and answers no other host; store and erase do nothing and no file is written.

With QITS_PLATFORM set and no QITS_TOKEN it answers nothing: every action prints nothing, writes no file and exits 0, so Git asks its other helpers.

```
qits git-credential <get|store|erase>
```

| Name | What it does |
|---|---|
| `<get\|store\|erase>` | What Git asks for. |

### Examples

```
git config --global --get-all credential.https://githost.qits.<QITS_DOMAIN>.helper
```

The example shows the workstation setup. Do not run `get` yourself: it prints a token on stdout, because that is Git's helper protocol.

### Exit codes

- `0` Done. For a host without a sign-in, and with a workspace token for any host but the git host, it prints nothing and Git asks its other helpers. A credential that cannot be had says why on stderr and still exits 0, so Git carries on.
- `1` The sign-in file cannot be read or written.
- `2` No action named.

## qits registry-login

Give npm, Maven, Go and Docker on this workstation a login for the platform's registries: the access token of `qits login`, in a block of ~/.npmrc, two of ~/.m2/settings.xml and one of ~/.netrc that the CLI owns, and for Docker a credential helper that hands it the same token.

--configure sets it up: it asks the platform which npm registries there are, writes the blocks, and records the setup in $XDG_CONFIG_HOME/qits/registries.json. From then on `qits session-daemon` writes each new token into the blocks, and refreshes at least 5 minutes before expiry. Without --configure it writes the current token once into the recorded files.

A one-off login: --npmrc, --maven-settings, --go-env, --netrc and --docker-config without --configure write the current token once into the files they name, and only those, and record nothing, so `qits session-daemon` never renews them. Use this form for scratch files, such as a private login for one build. --configure refuses a path inside a temporary directory ($TMPDIR, /tmp, /var/tmp, the JVM's java.io.tmpdir): it would make the daemon renew the scratch files instead of the real ones. When --configure records other files than the recorded setup, it names each one it replaces.

For Go, --configure writes a block of the go env file ($GOENV, else $XDG_CONFIG_HOME/go/env, the file `go env -w` writes): GOPROXY=https://registry.qits.<domain>/artifacts/go/go,https://registry.qits.<domain>/artifacts/go/golang,off (the platform's own modules, then the pull-through cache of proxy.golang.org), GONOSUMDB=qits.<domain> (the platform's module prefix, which the public checksum database does not know) and GOAUTH=netrc. The token goes to $NETRC, else ~/.netrc, as `machine <host> login oauth2 password <token>` for both hosts. The module prefix comes from the platform's own address (https://qits.<domain>, or QITS_URL_LANDING); when that cannot be told, Go is left out, with a warning.

Only the blocks change; the rest of each file stays as it is. Each file is replaced atomically with mode 0600. The Maven blocks are the mirror `qits-maven-host` for the repository `qits-maven`, and servers for both ids with an `Authorization: Bearer` header.

While $XDG_CONFIG_HOME/qits/access.json names the network-access companion's proxy, the blocks also send npm and Maven through it: https-proxy and noproxy (loopback) in the npm block, and a third Maven block in <proxies>, the proxy `qits-network-access`. Without one they hold no proxy. The blocks are written again whenever the companion is started or stopped, so they follow it. A proxy setting of your own outside the blocks stays, with a warning saying which one wins. Go reads its proxy only from HTTPS_PROXY, so while a companion is configured the command prints that setting for Go and writes none.

For Docker, --configure sets credHelpers["registry.qits.<domain>"] to "qits" in ~/.docker/config.json (or $DOCKER_CONFIG/config.json), keeping every other entry, and writes docker-credential-qits beside the qits binary: a two-line script that runs `qits docker-credential`. Docker runs it for each pull and push, so no token is stored for Docker and nothing needs renewing.

Docker's daemon makes its pulls itself and never goes through the companion: while one is configured, --configure prints the daemon setting that sends pulls through it (a systemd drop-in for dockerd, or Docker Desktop's proxy setting) and writes none of it.

--install-daemon also installs `qits session-daemon` as a systemd user service, so the npm, Maven and Go token keeps being renewed. Without a running daemon the command warns when that token stops working, and says how to start one.

```
qits registry-login [--artifacts-url <url>] [--configure] [--docker-config <file>] [--dry-run] [--go-env <file>] [--install-daemon] [--maven-settings <file>] [--mirror-url <url>] [--netrc <file>] [--npmrc <file>] [--remove-stale]
```

| Name | What it does |
|---|---|
| `--artifacts-url <url>` | With --configure or a one-off login: qits-artifacts. Default: QITS_ARTIFACTS_URL, else https://registry.qits.<domain of the session's idp>. |
| `--configure` | Set up the blocks (again), with the registries the platform lists now. |
| `--docker-config <file>` | The Docker client config. Default with --configure: $DOCKER_CONFIG/config.json, else ~/.docker/config.json. Without --configure: a one-off login into this file. |
| `--dry-run` | Write nothing; print the changes as a redacted unified diff. |
| `--go-env <file>` | The go env file. Default with --configure: GOENV, else $XDG_CONFIG_HOME/go/env, else ~/.config/go/env. Without --configure: a one-off login into this file. |
| `--install-daemon` | With --configure: install and start `qits session-daemon` as a systemd user service, unless its unit file exists. |
| `--maven-settings <file>` | The Maven user settings. Default with --configure: ~/.m2/settings.xml. Without --configure: a one-off login into this file. |
| `--mirror-url <url>` | With --configure or a one-off login: pull-through cache base. Default: QITS_MIRROR_URL, else https://registry.qits.<domain of the session's idp>. |
| `--netrc <file>` | The netrc go reads the token from. Default with --configure: NETRC, else ~/.netrc. Without --configure: a one-off login into this file. |
| `--npmrc <file>` | The npm user config. Default with --configure: NPM_CONFIG_USERCONFIG, else ~/.npmrc. Without --configure: a one-off login into this file. |
| `--remove-stale` | Also drop *.dev.localhost registries and duplicates of the blocks' entries, and with --configure the Docker config's auths logins for those and the platform's registry. |

### Examples

```
qits registry-login --configure --remove-stale --dry-run
qits registry-login --configure --remove-stale
qits registry-login
qits registry-login --configure --install-daemon --dry-run
qits registry-login --maven-settings /tmp/build/settings.xml --npmrc /tmp/build/npmrc
```

- --dry-run writes nothing. It prints a unified diff per file, or "No changes". Every secret shows as <token>, and lines outside the blocks show only when they change.
- --remove-stale also drops lines for the old *.dev.localhost registries, and entries outside the blocks that use the same registries or ids. In the Docker config, read only with --configure, it drops the auths logins for those registries and for the platform's. Without it they stay, with a warning.
- --install-daemon writes $XDG_CONFIG_HOME/systemd/user/qits-session-daemon.service (else under ~/.config) with the qits binary's path, then runs `systemctl --user daemon-reload` and `systemctl --user enable --now qits-session-daemon`. An existing unit file is left as it is. Without a systemd user manager it writes nothing and says how to start the daemon by hand.
- A workstation command: inside the platform, or with QITS_TOKEN, the container has its own registry setup.
- To stop: delete $XDG_CONFIG_HOME/qits/registries.json and the blocks, and the qits entry of the Docker config's credHelpers.

### Exit codes

- `0` Done, or nothing to change.
- `1` A file cannot be read or written, the session cannot be refreshed, or systemctl failed.
- `2` Used wrongly, not signed in, not set up, or not on a workstation.

## qits docker-credential

Docker's credential helper for the platform's registry. Docker runs it, through the docker-credential-qits script that `qits registry-login --configure` writes; a person does not.

get reads the registry's address on stdin and, for https://registry.qits.<domain of the session's idp> (or QITS_ARTIFACTS_URL), prints the access token of `qits login` as the password of `oauth2`, refreshing the session first when it has less than 5 minutes left. store and erase do nothing: the token comes from the session. list prints {}.

For any other registry, without a session, and with QITS_TOKEN or QITS_PLATFORM, get prints `credentials not found in native keychain` and exits 1, which Docker reads as no login, so it pulls without one.

```
qits docker-credential <get|store|erase|list>
```

| Name | What it does |
|---|---|
| `<get\|store\|erase\|list>` | What Docker asks for. |

### Examples

```
qits registry-login --configure
printf 'registry.qits.<domain>' | qits docker-credential get
```

Do not run `get` yourself: it prints a token on stdout, because that is Docker's helper protocol.

### Exit codes

- `0` Done. get printed the login; store, erase and list always end here.
- `1` get has no login for that registry. A session that cannot be refreshed says why on stderr.
- `2` No action named, or one Docker does not have.

## qits network-access

Reach the platform's private apps from this workstation: `up` runs the network-access companion in Docker, a WireGuard tunnel to the platform's WireGuard gateway (qits-gateway) with a proxy on 127.0.0.1:47813, and from then on every qits command, and a browser too, dials the platform's hosts through it.

The companion's state is the Docker volume qits-network-access-companion (its private key never leaves it) and $XDG_CONFIG_HOME/qits/access.json (the peer and the proxy).

A browser reaches the same tunnel through the companion's proxy auto-config file: set its proxy auto-config URL to http://127.0.0.1:47813/proxy.pac.

peers, nodes, edge and config read what the network-access page shows: the peers in three lists (platform managed, qits clients, managed by hand), the joined execution targets, the WireGuard gateway the tunnels end at, and a device's WireGuard config.

delete-edge deletes one stale tunnel endpoint row.

### Notes

- up, down and status are workstation commands, signed in as a person: with QITS_TOKEN or inside the platform they refuse, because host containers reach the platform's services over the overlay. The exception is `up --dry-run` and `down --dry-run`, which also run with QITS_TOKEN: they run nothing and only print the docker commands, which is how a workspace live-checks this command.
- Registering a device takes qits:admin.
- QITS_NETWORK_ACCESS_PROXY=<url> names the companion's address instead of access.json's, and QITS_NETWORK_ACCESS_PROXY=off sends every call direct.
- Only https and wss calls to hosts under the platform's domain go through the companion; loopback and every QITS_URL_* address go direct. When the companion does not answer, calls go direct with one warning.
- Git follows too, for the git host only and with no command of its own: when `qits git-login --configure` set Git up for it, `up` sets that host's http.<origin>.proxy in your --global Git config to the companion and `down` unsets it, `qits session-daemon` keeps the line in step while it runs (reconnects included), and `qits git-credential` repairs it on the next fetch.

## qits network-access up

Run the network-access companion and send this workstation's platform calls, and a browser's, through it. Gets the image the platform names, makes the companion's key, registers it as a CLI connection of yours (once: a later `up` reuses it), hands it its tunnel and starts it, published on 127.0.0.1:47813 only.

Running it again, or `status`, brings the companion onto the current config and the image the platform names now. A device this CLI registered before peers carried how they are managed is marked a CLI connection on the way.

The image comes the first way that works: an image already in Docker is used as it is; else, while a companion is running, this command fetches the image through it and hands it to `docker load`, since the Docker daemon itself never goes through the companion; else `docker pull`.

qits commands dial the companion's CONNECT proxy directly; a browser instead needs its proxy auto-config URL set to http://127.0.0.1:47813/proxy.pac, which this command prints once the companion is up.

Git follows for the git host alone, once `qits git-login --configure` set it up: `up` sets http.<git host>.proxy to the companion.

npm and Maven follow the same way, once `qits registry-login --configure` set them up: `up` writes their blocks again, now with the companion as their https proxy.

```
qits network-access up [--dry-run] [--name <label>] [--network-access-url <url>]
```

| Name | What it does |
|---|---|
| `--dry-run` | Run nothing and register nothing; print the docker commands `up` would run. |
| `--name <label>` | The device's name, a DNS label. Default: this machine's short host name. |
| `--network-access-url <url>` | The network-access service's base URL, without /network-access. Default: QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for `network-access`. |

### Examples

```
qits network-access up
qits network-access up --name laptop
qits network-access up --dry-run
```

- --dry-run runs no docker, registers no device and writes no file: it reads the companion the platform names and prints, in order, the docker commands `up` would run, the image's download as one # line first. It needs no Docker, and runs with QITS_TOKEN too.
- Needs Docker. The image is fetched through a running companion with your session's token. With none running, `docker pull` needs a daemon that reaches the registry, with its login from `qits registry-login --configure`. Otherwise start the old companion (docker start qits-network-access-companion), or load the image by hand as qits-network-access-service's README, "Joining by hand", says (ssh <server> docker save <image> | docker load), and run `up` again.
- Registering the device takes qits:admin.
- network-access is a private app: `up` reaches it through the companion already running, and makes all its calls before it replaces that companion. With none running, see qits-network-access-service's README, "Joining by hand".

### Exit codes

- `0` The companion is up and healthy.
- `1` The platform refused, docker failed, or the companion did not become healthy in 20 s.
- `2` Used wrongly, not signed in, or not on a workstation (with --dry-run: inside the platform).
- `3` Docker is missing or not running, or the registry refused the image: run `qits registry-login --configure`.

## qits network-access down

Stop the network-access companion: platform calls go direct again, and so does Git for the git host (its http.<git host>.proxy is unset), and so do npm and Maven (their blocks are written again without the proxy). The device and the companion's key stay, so the next `up` reuses them.

--revoke also revokes the device at the platform and deletes the key's volume and access.json.

To leave the platform altogether, the device and this machine's sign-in alike, run `qits offboarding` instead: it does what --revoke does, then signs this machine out.

```
qits network-access down [--dry-run] [--network-access-url <url>] [--revoke]
```

| Name | What it does |
|---|---|
| `--dry-run` | Revoke nothing and run nothing; print the docker commands `down` would run. |
| `--network-access-url <url>` | The network-access service's base URL, without /network-access. Default: QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for `network-access`. |
| `--revoke` | Also revoke the device and delete its key. |

### Examples

```
qits network-access down
qits network-access down --revoke
qits network-access down --revoke --dry-run
```

- --dry-run revokes nothing, runs no docker and deletes no file: it prints the docker commands `down` would run. It needs no Docker, and runs with QITS_TOKEN too.
- Revoking takes qits:admin. It goes through the companion, so it runs before the companion is removed.
- network-access is a private app: once the companion is down, a later `up` needs a running tunnel, or see qits-network-access-service's README, "Joining by hand".
- When the Docker daemon's HTTPS proxy is still the companion, `down` says how to take it out: with the companion stopped, every pull would fail.

### Exit codes

- `0` Done.
- `1` The platform refused the revoke, or docker or a file failed.
- `2` Used wrongly, not signed in, or not on a workstation (with --dry-run: inside the platform).
- `3` Docker is missing or not running.

## qits network-access status

Show the device from access.json, the companion container's state and its health check.

While the companion is healthy, it also asks network-access whether the companion is current: its config (the networks the WireGuard gateway routes), its image, and the CLI that set it up. When one is not, it brings the companion current as `up` does, and says so first: the tunnel restarts for a few seconds. --no-refresh only reports.

It also marks the device as a CLI connection when it is not one yet, so the network-access page never asks you to download its config.

```
qits network-access status [--network-access-url <url>] [--no-refresh]
```

| Name | What it does |
|---|---|
| `--network-access-url <url>` | The network-access service's base URL, without /network-access. Default: QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for `network-access`. |
| `--no-refresh` | Only report whether the companion is current; never restart it. |

### Examples

```
qits network-access status
qits network-access status --no-refresh
```

### Exit codes

- `0` The companion is up, healthy and current (or was brought current).
- `1` It is down, not set up, not healthy, or (with --no-refresh) not current.
- `2` Used wrongly, or not on a workstation.
- `3` It had to be brought current, and Docker is missing or not running.

## qits network-access peers

List the network's peers you may see in three lists, by who keeps each one's config current: platform managed (joined nodes, kept by their runner), qits clients (kept by the qits CLI on that machine or the qits app) and managed by hand (a config a person downloaded). Each row says whether the peer's config is current; only a peer managed by hand asks a person to download it again.

-o json prints the same three lists as {platform, cli, manual}.

Sends GET /network-access/api/peers.

```
qits network-access peers [--network-access-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--network-access-url <url>` | The network-access service's base URL, without /network-access. Default: QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for `network-access`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits network-access peers
qits network-access peers -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits network-access nodes

List the execution targets joined to the private network: name, tunnel address, when each last joined, and its target id.

Sends GET /network-access/api/nodes.

```
qits network-access nodes [--network-access-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--network-access-url <url>` | The network-access service's base URL, without /network-access. Default: QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for `network-access`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits network-access nodes
qits network-access nodes -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits network-access edge

Show the WireGuard gateway the network runs through (qits-gateway): its public address and port, its WireGuard key, the tunnel network, its DNS address, MTU and domain, and when it last announced itself.

Sends GET /network-access/api/private-edge.

```
qits network-access edge [--network-access-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--network-access-url <url>` | The network-access service's base URL, without /network-access. Default: QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for `network-access`. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |

### Examples

```
qits network-access edge
qits network-access edge -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example no gateway has announced itself, HTTP 404), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits network-access config

Print a device peer's WireGuard config, as the page's download does, for a device that joins without the companion. Put the device's own private key where it says <PRIVATE_KEY>: the service never holds it.

Sends GET /network-access/api/peers/{peer}/config, the form for wg-quick on Linux, or with --app GET .../app-config, the form for the WireGuard apps.

```
qits network-access config [--app] [--network-access-url <url>] [--peer <peer>]
```

| Name | What it does |
|---|---|
| `--app` | The form for the WireGuard apps: plain DNS, no wg-quick hooks. |
| `--network-access-url <url>` | The network-access service's base URL, without /network-access. Default: QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for `network-access`. |
| `--peer <peer>` | The device peer (required): its id. |

### Examples

```
qits network-access config --peer 3f0c... > qits.conf
qits network-access config --peer 3f0c... --app
```

### Exit codes

- `0` Done.
- `1` The platform refused (for example your roles or another person's device, HTTP 403, or no such peer, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no --peer), not signed in, or the session ended.

## qits network-access delete-edge

Delete one tunnel endpoint row in qits-network-access. Every WireGuard config and tunnel answer is rendered against the row that wins: qits-gateway's while it has one, else the newest announced. The edges are retired, so the only use left is clearing a stale row; never delete qits-gateway's: the rows left behind would point at an address that no longer answers.

It changes no tunnel that is up: a device or node keeps the config it holds until it fetches a new one (`qits network-access up` again, a node's next join, or a config downloaded again). A gateway that announces itself again writes its row back.

Sends DELETE /network-access/api/private-edges/{application} (HTTP 204).

```
qits network-access delete-edge [--network-access-url <url>] <application>
```

| Name | What it does |
|---|---|
| `<application>` | The row's application, as `edge` names it. |
| `--network-access-url <url>` | The network-access service's base URL, without /network-access. Default: QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for `network-access`. |

### Examples

```
qits network-access delete-edge <application>
qits network-access edge
```

- The second line shows the gateway configs render against now.
- HTTP 404: no row for that application. HTTP 400: not a DNS label.
- Takes qits:admin or qits:system.

### Exit codes

- `0` Done.
- `1` The platform refused (for example your roles, HTTP 403, or no such row, HTTP 404), or cannot be reached.
- `2` Used wrongly (for example no application), not signed in, or the session ended.

## qits onboarding

Join this workstation to the platform's private network with a one-time onboarding token, and manage those tokens.

Bare, `qits onboarding` redeems the token (no sign-in needed) and brings the network-access companion up on the new device, exactly as `qits network-access up` does: the companion's key is made on this machine and never leaves it, and from then on `qits network-access status` keeps it current. Then sign in with `qits login`.

The token comes from --token, else QITS_ONBOARDING_TOKEN, else a prompt that does not echo it. A device, workstation or person token works here; a target token does not (a target joins with its install line).

tokens mint, list and revoke and audit are the admin's: they need a sign-in.

```
qits onboarding [--companion-image <image>:<version>] [--name <label>] [--onboarding-url <url>] [--output table|json] [--public-url <url>] [--token <token>]
```

| Name | What it does |
|---|---|
| `--companion-image <image>:<version>` | The companion's image, already in Docker, instead of the one network-access or the public host names. |
| `--name <label>` | The device's name, a DNS label. Default: this machine's short host name. |
| `--onboarding-url <url>` | The onboarding service's base URL, without /onboarding. Default: QITS_ONBOARDING_URL, else the session's idp address with `idp` swapped for `onboarding`. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |
| `--public-url <url>` | The public onboarding base, with /onboarding. Default: QITS_ONBOARDING_PUBLIC_BASE, else https://public.qits.<QITS_DOMAIN>/onboarding. |
| `--token <token>` | The onboarding token. Default: QITS_ONBOARDING_TOKEN, else asked for on the terminal. |

### Examples

```
QITS_ONBOARDING_TOKEN=<token> qits onboarding
qits onboarding --name laptop
qits onboarding --companion-image <image>:<version>
```

- Needs Docker, checked before the token is spent: a token is single-use. The token is used only after Docker, the companion's image and its key are ready; a refusal (used, expired or revoked token, a name already taken, the platform busy) leaves nothing installed.
- The companion's image: --companion-image when given (an image already in Docker); else the one network-access names, when a session can ask it; else the newest one on the public host (https://public.qits.<domain>/artifacts/public/companion/latest.json), downloaded, held to its sha256 and size, and loaded into Docker unless Docker has it already.
- The public address is --public-url, else QITS_ONBOARDING_PUBLIC_BASE, else https://public.qits.<QITS_DOMAIN>/onboarding.
- Prefer QITS_ONBOARDING_TOKEN or the prompt over --token: a command line is visible to every user of this machine. The token is never printed or logged.
- --output and --onboarding-url apply to tokens and audit, before or after the command.

### Exit codes

- `0` Joined: the companion is up and healthy.
- `1` The token was refused, the name is taken, the platform is busy (try again), docker failed, or the companion did not become healthy.
- `2` Used wrongly: no token, not a token, a target token, no public address, or not on a workstation, or joined already.
- `3` Docker is missing or not running.

## qits onboarding tokens

The one-time onboarding tokens: mint one, list them, revoke one that is still active.

## qits onboarding tokens mint

Mint a one-time onboarding token, and print it with its page and its line, once.

PERSON: someone new, sponsored by you until they register. DEVICE and WORKSTATION: a machine of yours (or of --owner-user-id). TARGET: an execution target qits-system knows (--target-id); its install line from System, Targets carries such a token already.

The token, the page (the token in its #t= fragment) and the line are printed on stdout and nowhere else: hand them over privately. Single use; it expires after --ttl. Needs qits:admin.

```
qits onboarding tokens mint --kind person|device|workstation|target --label <label> [--onboarding-url <url>] [--output table|json] [--owner-user-id <user id>] [--target-id <id>] [--ttl <duration>]
```

| Name | What it does |
|---|---|
| `--kind person\|device\|workstation\|target` | Required. Who or what the token is for. |
| `--label <label>` | Required. What the token is for, as lists show it: 1 to 64 characters. |
| `--onboarding-url <url>` | The onboarding service's base URL, without /onboarding. Default: QITS_ONBOARDING_URL, else the session's idp address with `idp` swapped for `onboarding`. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |
| `--owner-user-id <user id>` | DEVICE and WORKSTATION only: whose device it is. Default: yours. |
| `--target-id <id>` | TARGET only, and required there: the target the token joins. |
| `--ttl <duration>` | How long the token lasts, from 1h to 168h (e.g. 24h). Default: the service's, 24h. |

### Examples

```
qits onboarding tokens mint --kind device --label laptop
qits onboarding tokens mint --kind person --label jan --ttl 72h
qits onboarding tokens mint --kind target --label lab --target-id <target id>
qits onboarding tokens mint --kind device --label phone -o json
```

- -o json prints the service's answer: id, kind, label, state, expiresAt, token, pageUrl, redeemUrl and line.
- Not served by the qits MCP server: the token would land in a transcript.

### Exit codes

- `0` Done.
- `1` The service refused (HTTP 400 names the broken rule, 403: not qits:admin), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits onboarding tokens list

List the onboarding tokens, newest first: label, kind, state, who minted it and when, when it expires, and the device it was redeemed for. Never the token itself.

Needs qits:admin, qits:system or qits:agent.

```
qits onboarding tokens list [--kind person|device|workstation|target] [--limit <n>] [--onboarding-url <url>] [--output table|json] [--state active|redeemed|expired|revoked]
```

| Name | What it does |
|---|---|
| `--kind person\|device\|workstation\|target` | Only the tokens of this kind. |
| `--limit <n>` | At most this many, 1 to 1000. Default: the service's, 100. |
| `--onboarding-url <url>` | The onboarding service's base URL, without /onboarding. Default: QITS_ONBOARDING_URL, else the session's idp address with `idp` swapped for `onboarding`. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |
| `--state active\|redeemed\|expired\|revoked` | Only the tokens in this state. |

### Examples

```
qits onboarding tokens list
qits onboarding tokens list --state active --kind device
qits onboarding tokens list -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits onboarding tokens revoke

Revoke an onboarding token that is still active, so it can never be redeemed.

A token already redeemed is not revoked here: revoke its device on the network-access page (or with `qits network-access`). Needs qits:admin.

```
qits onboarding tokens revoke [--onboarding-url <url>] [--output table|json] <id>
```

| Name | What it does |
|---|---|
| `<id>` | The token's id, as list shows it. |
| `--onboarding-url <url>` | The onboarding service's base URL, without /onboarding. Default: QITS_ONBOARDING_URL, else the session's idp address with `idp` swapped for `onboarding`. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |

### Examples

```
qits onboarding tokens revoke <id>
qits onboarding tokens revoke <id> -o json
```

### Exit codes

- `0` Done.
- `1` No such token, the token is not active (redeemed, expired or revoked), the service refused, or it cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits onboarding audit

Show the onboarding audit, newest first: every mint, revoke, redeem and hand-over, who did it and how it ended.

Needs qits:admin or qits:system.

```
qits onboarding audit [--limit <n>] [--onboarding-url <url>] [--output table|json] [--token-id <id>]
```

| Name | What it does |
|---|---|
| `--limit <n>` | At most this many, 1 to 1000. Default: the service's, 100. |
| `--onboarding-url <url>` | The onboarding service's base URL, without /onboarding. Default: QITS_ONBOARDING_URL, else the session's idp address with `idp` swapped for `onboarding`. |
| `-o, --output table\|json` | table (the default): for people. json: the answer as JSON, pretty-printed. |
| `--token-id <id>` | Only this token's entries. |

### Examples

```
qits onboarding audit
qits onboarding audit --token-id <id>
qits onboarding audit --limit 20 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits offboarding

Leave the platform from this workstation in one command, the counterpart of `qits onboarding`.

First it revokes this machine's network-access device (the peer access.json names), through the companion and before the companion goes, then removes the companion's container, its key's volume and access.json, exactly as `qits network-access down --revoke` does.

Then it signs this machine out: it stops and disables the qits-session-daemon user service, takes the qits blocks out of the npm, Maven and Go files `qits registry-login --configure` wrote and its entry out of the Docker config, and deletes registries.json, git.json (the Git sign-in) and t.json (the session of `qits login`) under $XDG_CONFIG_HOME/qits.

To join again, mint a fresh onboarding token and run the one line: curl -fsSL https://public.qits.<domain>/onboarding | QITS_ONBOARDING_TOKEN=<token> sh

```
qits offboarding [--dry-run] [--force] [--yes]
```

| Name | What it does |
|---|---|
| `--dry-run` | Remove nothing; list what offboarding would do. |
| `--force` | When the device cannot be revoked, remove this machine's side anyway. |
| `--yes` | Do not ask for the confirmation. |

### Examples

```
qits offboarding
qits offboarding --dry-run
qits offboarding --yes
qits offboarding --yes --force
```

- Without --yes it lists what it removes and asks for a yes on the terminal; with no terminal and no --yes it refuses.
- When the revoke is refused (not signed in, a 401 or 403, network-access out of reach) it stops before removing anything and says why. --force removes this machine's side anyway and says that the device is still active: revoke it on the network-access page.
- Revoking takes qits:admin, as `network-access down --revoke` does.
- --dry-run lists what it would do and does nothing.
- On a machine that has not joined and is not signed in it says so and exits 0.
- A workstation command: with QITS_TOKEN or inside the platform it refuses.
- Left as they are: Git's credential helper line for the git host, docker-credential-qits, the session daemon's unit file, and the qits binary.

### Exit codes

- `0` Left (with --force, also when the device could not be revoked), or nothing to leave.
- `1` The platform refused the revoke or cannot be reached, docker or a file failed, or the answer to the question was not yes.
- `2` Used wrongly, not signed in while a device is to be revoked, no terminal to ask on and no --yes, or not on a workstation.
- `3` Docker is missing or not running while a companion is to be removed.

## qits artifacts

The platform's artifacts store. `qits artifacts publish` is a CI release step's publish client: a maven module, an npm package, a contract package, an sbom, a docs bundle or a daemon binary. `qits artifacts fetch` writes published artifacts to a local directory: the consumer pacts a provider's deployed consumers were built against. `qits artifacts baselines` keeps test baselines in the store instead of git: push uploads them from a CI step, pull puts them in place. `qits artifacts apk` lists the Android packages in the store and downloads one version.

## qits artifacts publish

Publish to qits-artifacts from a CI release step: a maven module, an npm package or a Go module (built, hashed and uploaded here, optionally only if its content changed), a contract package, an sbom, a docs bundle, a release's changelog, or a daemon binary. This is the qits-publish client.

Every publish follows one rule, for every surface: absent, PUT it and say what landed; occupied with the same bytes, say so and succeed (a retried or replayed step must go green); occupied with different bytes, fail naming both digests (a coordinate must never come to mean two things); occupied and not comparable, warn and skip.

### Notes

- This command never signs in and never reads or writes what `qits login` keeps: it runs in a CI step container with no person. `qits login` and `qits git-login` do not apply to it.
- Only a CI run may publish to qits-artifacts, so every request carries a bearer. The token comes from the first of these the environment has: QITS_PUBLISH_TOKEN_COMMAND (an executable that prints a fresh token, re-run for every request), else QITS_PUBLISH_TOKEN (a token). With neither of them the request still goes out, unauthenticated, and the store answers 401: the store decides who may write, not this client.
- Started under the name `qits-publish` (its own file, or a symlink to `qits`), any command runs exactly as `qits artifacts publish <command>`: `qits-publish sbom submit ...` behaves as `qits artifacts publish sbom submit ...`. A hand-written pipeline may still call it that way.
- The store and pull-through caches live at https://registry.qits.$QITS_DOMAIN; without QITS_DOMAIN a command refuses (exit 2). No other variable names an address: the hosted npm, maven and go repositories, the docs, sbom and daemon stores are fixed paths under the store's host.

### Exit codes

- `0` Published, or already published with the same bytes.
- `1` Refused, and re-running will not help: invalid arguments, a 4xx, or the coordinate already holds different bytes.
- `2` Could not ask, or could not be answered: the store unreachable, an I/O failure, or a 5xx. A step may retry a 2 and must not retry a 1.

## qits artifacts publish maven

Publish one maven module of the reactor at the working directory: its jar and a flattened pom, with the content hash. Prints exactly one line on stdout: `published <version>` or `unchanged since <version>`; the reasoning goes to stderr.

The pom uploaded is generated from the module's effective model: no parent, every version resolved, and only external dependencies. Every dependency on another module of the same reactor is bundled into the jar (classes, resources, META-INF/services merged; any other path present twice with different bytes is refused), unless --link names it: a linked sibling stays a pom dependency at the version decided for it in this release. A pom-packaging module is a product (a parent or BOM another repository consumes) and keeps its dependencyManagement.

With --if-changed the module is uploaded only when its content hash differs from the newest published version's. No published version, no stored hash, or another algorithm version all count as changed, and so does a newest version this repository (QITS_CI_REPO_NAME) is not recorded as having released. A re-run at a version already published answers `published <version>` without uploading.

With --dry-run (needs --if-changed) nothing is uploaded: the line is `changed` where an upload would happen, else as above. qits-ci asks every member of a link: group this way first, so the group publishes together or not at all. A linked sibling that is not published yet is a first publish in that group, so a dry run links it at --version; a real run refuses it, because the sibling must be uploaded first.

```
qits artifacts publish maven [--dry-run] [--if-changed] [--include <glob>...] [--link <groupId:artifactId>...] [--name <groupId:artifactId>...] [--path <dir>...] [--root <dir>...] [--sbom <file>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--dry-run` | Decide as --if-changed and upload nothing: print `changed` or `unchanged since <version>`. |
| `--if-changed` | Upload only when the content differs from the newest published version. |
| `--include <glob>...` | Hash only the jar entries matching one of these globs. Narrows the hash, never what is uploaded. Repeatable. |
| `--link <groupId:artifactId>...` | A reactor sibling that stays a pom dependency instead of being bundled. Repeatable. |
| `--name <groupId:artifactId>...` | The coordinate the entry declares. |
| `--path <dir>...` | The module's directory, relative to the reactor root. Default: `.`. |
| `--root <dir>...` | The reactor root, whose pom.xml lists the modules. Default: the working directory. |
| `--sbom <file>...` | The module's CycloneDX document, hashed with the content. Required with --if-changed. |
| `--version <version>...` | The release version. |

### Examples

```
qits artifacts publish maven --name eu.wohlben.qits:qits-registries-npm --path npm --sbom npm/target/sbom.json --link eu.wohlben.qits:qits-blobstore --if-changed --version 2026.1002.1
```

### Exit codes

- `0` Published, already published at this version with the same content, or unchanged.
- `1` Refused: bad arguments, a module that is not --name at --version, a bundling conflict, a 4xx, or this version already holds other content.
- `2` Could not ask: the store unreachable, an I/O failure, a 5xx, or an unreadable answer; never read as unchanged.

## qits artifacts publish npm

Publish one npm package from its built directory: the tarball is packed here (deterministic: sorted entries, fixed mode, owner and mtime) and PUT with the registry's publish document. Prints exactly one line on stdout: `published <version>` or `unchanged since <version>`; the reasoning goes to stderr.

package.json in --path must name --name at --version and must not be private. Every regular file is packed except node_modules/, .git/, .npmrc and the lockfiles, narrowed by "files" when the manifest has it (package.json, README* and LICENSE* always go in), else by a root .npmignore (ng-packagr writes one): its patterns drop files, package.json, README* and LICENSE* at the root still go in, and the .npmignore itself is never packed. With "files" the .npmignore is not read. A negation (!pattern) or a .npmignore below the root is refused.

A version below the registry's latest is a replay: it is published under the tag `replay` and leaves the real tags alone. Otherwise the `main` dist-tag is moved onto the version after the publish, on a re-run too.

With --if-changed the package is uploaded only when its content hash differs from the newest published version's (by version order, never the latest tag). The manifest's version field is not part of the hash. A newest version this repository (QITS_CI_REPO_NAME) is not recorded as having released counts as changed.

```
qits artifacts publish npm [--if-changed] [--include <glob>...] [--name <package>...] [--path <dir>...] [--sbom <file>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--if-changed` | Upload only when the content differs from the newest published version. |
| `--include <glob>...` | Hash only the files matching one of these globs (paths inside the package). Narrows the hash, never what is uploaded. Repeatable. |
| `--name <package>...` | The npm package name. |
| `--path <dir>...` | The built package's directory, holding its package.json. Default: `.`. |
| `--sbom <file>...` | The package's CycloneDX document, hashed with the content. Required with --if-changed. |
| `--version <version>...` | The release version. |

### Examples

```
qits artifacts publish npm --name @qits/ui-components --path dist/qits-spa-ui-components --sbom sbom.json --if-changed --version 2026.1002.1
```

### Exit codes

- `0` Published, already published at this version with the same content, or unchanged.
- `1` Refused: bad arguments, a package.json that is not --name at --version, an unsupported .npmignore, a 4xx, or this version already holds other content.
- `2` Could not ask: the registry unreachable, an I/O failure, a 5xx, or an unreadable answer; never read as unchanged.

## qits artifacts publish npm plan

Retired by `qits artifacts publish npm`, which decides, builds and uploads in one call; kept until the build-only npm-library archetype is live everywhere.

Decide, in one word on stdout, what to do with package@version: publish (the ordinary case), skip (this exact version is already there; versions are immutable), or publish-replay (this version is below the registry's latest, so it must take a throwaway tag rather than move latest backwards).

Only the word goes to stdout; the reasoning goes to stderr, so `plan=$(qits artifacts publish npm plan ...)` captures just the word.

```
qits artifacts publish npm plan [--package <name>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--package <name>...` | The npm package name. |
| `--version <version>...` | The version. |

### Examples

```
plan=$(qits artifacts publish npm plan --package @qits/ui-components --version 2026.906.1)
```

### Exit codes

- `0` Decided (the word is on stdout).
- `1` Refused: bad arguments, or a 4xx.
- `2` Could not ask: the registry unreachable, an I/O failure, or a 5xx; never read as "publish".

## qits artifacts publish npm dist-tag

Point a dist-tag at a version. Always run, never guarded behind whether this run's publish happened: moving a tag onto the version it already names costs one request and succeeds.

```
qits artifacts publish npm dist-tag [--package <name>...] [--tag <tag>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--package <name>...` | The npm package name. |
| `--tag <tag>...` | The dist-tag to move. |
| `--version <version>...` | The version. |

### Examples

```
qits artifacts publish npm dist-tag --package @qits/ui-components --version 2026.906.1 --tag main
```

### Exit codes

- `0` The tag now names that version.
- `1` Refused: bad arguments, or a 4xx (for example a backwards move of latest).
- `2` Could not ask: the registry unreachable, an I/O failure, or a 5xx.

## qits artifacts publish go

Publish one Go module from its directory: the module zip is built here (<module>@<version>/<file>, sorted, fixed times) and its .mod and .zip are PUT to qits-artifacts' hosted GOPROXY, https://registry.qits.$QITS_DOMAIN/artifacts/go/go. Prints exactly one line on stdout: `published <version>` or `unchanged since <version>`, the Go version; the reasoning goes to stderr.

The module path is qits.$QITS_DOMAIN/ followed by --name, and go.mod in --path must declare it. --name never holds the domain: the platform's domain is never written into a declaration, so the prefix is added here.

--version is the release's calver and is published as v0.YYYYMMDD.HMMSS, month and day padded inside the date and the time unpadded (semver allows no leading zero): 2026.1204.81632 is v0.20261204.81632.

In a git work tree only the files git tracks are packed. Outside one the command refuses, unless --all-files packs every file but credential files (.netrc, .npmrc, .env*, settings.xml, .htpasswd, *.tfvars, keys such as *.pem and id_rsa, and .qits-reports/, .ssh/, .docker/ and the like). When git is missing or fails, it refuses: nothing is packed. As golang.org/x/mod/zip does, VCS directories, subdirectories with their own go.mod, files below a package in a vendor directory and symbolic links are left out. The --sbom file is never packed.

With --if-changed the module is uploaded only when its content hash differs from the newest published version's. No published version, no stored hash, or another algorithm version all count as changed. A re-run at a version already published answers `published <version>` without uploading.

With --dry-run (needs --if-changed) nothing is uploaded: the line is `changed` where an upload would happen, else as above.

```
qits artifacts publish go [--all-files] [--dry-run] [--if-changed] [--include <glob>...] [--name <path>...] [--path <dir>...] [--sbom <file>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--all-files` | Outside a git work tree, pack every file in --path but credential files. Without it, a directory git does not track is refused. |
| `--dry-run` | Decide as --if-changed and upload nothing: print `changed` or `unchanged since <version>`. |
| `--if-changed` | Upload only when the content differs from the newest published version. |
| `--include <glob>...` | Hash only the files matching one of these globs (paths inside the module). Narrows the hash, never what is uploaded. Repeatable. |
| `--name <path>...` | The module path below qits.$QITS_DOMAIN/, for example qits-integrations-golib. |
| `--path <dir>...` | The module's directory, holding its go.mod. Default: `.`. |
| `--sbom <file>...` | The module's CycloneDX document, hashed with the content and never packed. Required with --if-changed. |
| `--version <version>...` | The release version (calver), published as v0.YYYYMMDD.HMMSS. |

### Examples

```
qits artifacts publish go --name qits-eventstream-golib/outbox --path outbox --sbom outbox/.sbom/sbom.json --if-changed --version 2026.1204.81632
```

### Exit codes

- `0` Published, already published at this version with the same content, or unchanged.
- `1` Refused: bad arguments, a version that is not calver, a go.mod that does not declare the module, a 4xx, or this version already holds other content.
- `2` Could not ask: the store unreachable, an I/O failure, a 5xx, or an unreadable answer; never read as unchanged.

## qits artifacts publish contract

Pack a provider's golden masters or a consumer's pacts from a directory into one package (a maven jar or an npm tarball), and publish it if its content changed. Prints exactly one line on stdout: `published <version>` or `unchanged since <version>`.

The packages are built deterministically: the same tree gives the same bytes. Inside the package the files sit under golden-masters/ or pacts/, by --kind, whatever --from is called; the jar carries directory entries, because a class-path pact loader asks for the directory. Every contract package is if-changed, and decides on its own: packages built from the same tree agree without any link between them.

Golden masters pack the whole --from tree. Pacts pack only the top-level files of --from named <consumer>_<provider>.json for the --provider given (both repository names), so one flat pacts/ directory serves every provider.

--name is the coordinate qits-ci derived from the contracts: section; this command does not derive coordinates.

```
qits artifacts publish contract [--application <application>...] [--ecosystem <maven|npm|go>...] [--from <dir>...] [--kind <golden-masters|pacts>...] [--name <coordinate>...] [--provider <repository>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--application <application>...` | The application whose contracts these are; named in the package's description. |
| `--ecosystem <maven\|npm\|go>...` | Which package to build. |
| `--from <dir>...` | The tree to pack. |
| `--kind <golden-masters\|pacts>...` | What the tree is. |
| `--name <coordinate>...` | groupId:artifactId for maven, the package name for npm, the module path below qits.$QITS_DOMAIN/ for go (the domain is added here). |
| `--provider <repository>...` | The provider a pact is with, by repository name: the pacts packed are --from's *_<provider>.json. Required for pacts, refused for golden masters. |
| `--version <version>...` | The release version. |

### Examples

```
qits artifacts publish contract --kind golden-masters --ecosystem maven --name eu.wohlben.qits:qits-projects-golden-masters --application qits-projects --from golden-masters/ --version 2026.1002.1
qits artifacts publish contract --kind pacts --ecosystem maven --name eu.wohlben.qits:qits-workspaces-service-pacts-qits-projects-service --application qits-workspaces --provider qits-projects-service --from pacts/ --version 2026.1002.1
```

### Exit codes

- `0` Published, already published at this version with the same content, or unchanged.
- `1` Refused: bad arguments, an empty --from (for pacts: no *_<provider>.json in it), a 4xx, or this version already holds other content.
- `2` Could not ask: the store unreachable, an I/O failure, a 5xx, or an unreadable answer; never read as unchanged.

## qits artifacts publish contract-docs

Publish the @contracts/<application> docs bundle when at least one golden-masters package is at --version: the tree under golden-masters/, plus contracts.json listing every --package with its newest version and whether that is this release. Prints exactly one line on stdout: `published <version>` or `unchanged` (no package moved; the docs store keeps the previous bundle).

--entities adds the entity exposure map as entities.json, beside contracts.json, and makes the bundle publish on every release even when no golden-masters package moved: the map can change on its own, e.g. marking an entity @Technical.

--database adds the generated entity diagrams (every `qits database diagram` file in the directory) under database/, with database/index.json naming each file's unit and the entities it draws, and likewise makes the bundle publish on every release: the schema can change with no golden master moving.

Run it after the contract packages are published: a package with no version at all is a refusal, not a state.

```
qits artifacts publish contract-docs [--application <application>...] [--database <dir>...] [--entities <file>...] [--from <dir>...] [--meta <key=value>...] [--package <ecosystem=coordinate>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--application <application>...` | The provider application; the site is @contracts/<application>. |
| `--database <dir>...` | The entity diagrams (docs/database/); its generated *.md files are bundled under database/ with an index.json, and the bundle is then published on every release. |
| `--entities <file>...` | The entity exposure map (docs/entities.json); bundled as entities.json, and the bundle is then published on every release. |
| `--from <dir>...` | The golden-masters tree. |
| `--meta <key=value>...` | A metadata header, sent as X-Artifacts-Meta-<key>. Repeatable. |
| `--package <ecosystem=coordinate>...` | A golden-masters package, e.g. npm=@qits/projects-golden-masters. Repeatable. |
| `--version <version>...` | The release version. |

### Examples

```
qits artifacts publish contract-docs --application qits-projects --from golden-masters/ --package maven=eu.wohlben.qits:qits-projects-golden-masters --package npm=@qits/projects-golden-masters --version 2026.1002.1 --meta git.commit.hash=deadbeef
```

### Exit codes

- `0` Published, already published, or unchanged.
- `1` Refused: bad arguments, a package with no published version, or a 4xx.
- `2` Could not ask: the store unreachable, an I/O failure, or a 5xx.

## qits artifacts publish sbom

An SBOM: submit a document that already exists, or build one from a Dockerfile's FROM lines.

## qits artifacts publish sbom submit

Publish a CycloneDX document at (packageType, name, version).

```
qits artifacts publish sbom submit [--file <path>...] [--name <name>...] [--type <npm|maven|docker|daemon|go>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--file <path>...` | The CycloneDX document to publish. |
| `--name <name>...` | The package name. |
| `--type <npm\|maven\|docker\|daemon\|go>...` | The package type the sbom store files this under. |
| `--version <version>...` | The version. |

### Examples

```
qits artifacts publish sbom submit --type docker --name qits/qits-ci --version 2026.906.1 --file sbom.json
```

### Exit codes

- `0` Published, or already published with the same bytes.
- `1` Refused: bad arguments, a 4xx, or the coordinate already holds different bytes.
- `2` Could not ask: the store unreachable, an I/O failure, or a 5xx.

## qits artifacts publish sbom from-dockerfile

Build a CycloneDX document from a Dockerfile's FROM lines: one component per distinct upstream image. Publishes nothing itself: write the file with -o, then `sbom submit` it.

null-style variables in a FROM resolve from the file's own ARG default, or from --build-arg, in the precedence a real build has.

```
qits artifacts publish sbom from-dockerfile [--build-arg <NAME=value>...] [--dockerfile <path>...] [--output <path>...] [--root-name <name>...] [--root-version <version>...]
```

| Name | What it does |
|---|---|
| `--build-arg <NAME=value>...` | A build argument, for a FROM that names one. Repeatable. |
| `--dockerfile <path>...` | A Dockerfile to read FROM lines from. Repeatable. Default: Dockerfile. |
| `-o, --output <path>...` | Where to write the document. Required, exactly once. |
| `--root-name <name>...` | The image's own name, for the document's root component. |
| `--root-version <version>...` | The image's own version. |

### Examples

```
qits artifacts publish sbom from-dockerfile --root-name qits/qits-ci --root-version 2026.906.1 -o sbom.json
qits artifacts publish sbom from-dockerfile --root-name x --root-version 1 --dockerfile a.Dockerfile --dockerfile b.Dockerfile --build-arg BASE=alpine:3.20 -o sbom.json
```

### Exit codes

- `0` Wrote the document.
- `1` Refused: bad arguments, a Dockerfile with no FROM line, or a variable nothing resolves.

## qits artifacts publish docs

A documentation bundle, at (site, version).

## qits artifacts publish docs submit

Publish a documentation bundle at (site, version).

--openapi publishes one OpenAPI document instead of an archive: it is packed as the bundle's only entry, openapi.yml (or openapi.json for a .json file). That is the platform's @apidocs publish.

--dir packs a directory instead: every regular file under it, named relative to it, so its own files sit at the bundle root. Symbolic links are skipped, never followed, as the store skips them in an archive. The pack is deterministic: sorted entries, fixed modes, owners and mtimes.

With --if-changed the bundle is published only when its content hash differs from the one recorded on the site's newest version, and the hash is recorded on the new version as content.hash. The hash covers each file's path and bytes, never its order or mtime. No such site, or a newest version with no hash, counts as changed. It prints one line on stdout: `published <version>` or `unchanged since <version>`.

The store explodes the archive into per-file blobs and keeps no archive digest, so an occupied version cannot be verified: it is skipped, with a WARN naming the degradation, rather than reported as a plain success.

```
qits artifacts publish docs submit [--archive <tgz>...] [--dir <directory>...] [--if-changed] [--meta <key=value>...] [--openapi <file>...] [--site <name>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--archive <tgz>...` | The gzipped tar archive to publish. Exclusive with --openapi and --dir. |
| `--dir <directory>...` | A directory to pack as the bundle, its files at the bundle root. Exclusive with --archive and --openapi. |
| `--if-changed` | Publish only when the content differs from the site's newest version, and record its hash as content.hash. |
| `--meta <key=value>...` | A metadata header, sent as X-Artifacts-Meta-<key>. Repeatable. |
| `--openapi <file>...` | An OpenAPI document (.yml, .yaml or .json) to publish as the whole bundle. Exclusive with --archive and --dir. |
| `--site <name>...` | The docs site's name. |
| `--version <version>...` | The version. |

### Examples

```
qits artifacts publish docs submit --site @apidocs/qits-ci --version 2026.906.1 --archive apidocs.tgz --meta git.commit.hash=deadbeef
qits artifacts publish docs submit --site @apidocs/qits-projects --version 2026.1002.1 --openapi docs/openapi.yml
qits artifacts publish docs submit --site @routes/qits-landing --version 2026.1109.1 --dir src/testing/browser/freezes --if-changed
```

### Exit codes

- `0` Published, already published (see above: not verified in that case), or unchanged.
- `1` Refused: bad arguments, a missing or empty --dir, or a 4xx that is not the store's "already there".
- `2` Could not ask: the store unreachable, an I/O failure, a 5xx, or (with --if-changed) a listing that is not an answer; never read as unchanged.

## qits artifacts publish changelog

Write this release's CHANGELOG.md and publish it as the docs site @changelog/<repository> at --version. Run in a release's publish step.

The release comes from QITS_EVENT_PAYLOAD (its repository, repositoryName, releaseRequestId, releaseRequestQualifiedId and occurredAt); the commits from the release request in qits-projects, oldest first and without the request's own merge commits, after those of every earlier release cut since the newest one that published a changelog (a release whose publish never completed has none of its own); and the tickets from the subjects of the commits other than dependency bumps (`feat(qits-9, qits-10): ...`), titled by qits-projects.

The second line's time is the payload's occurredAt, or QITS_EVENT_OCCURRED_AT when the payload has none; both are optional, and a value that does not parse as an ISO-8601 time is dropped rather than refused, so the line is left without a time instead.

The last line is always `associated tickets:` followed by every ticket that exists, as `qits-9`; `qits changelog bump-message` reads it back.

The bundle is a .tar.gz with one entry, CHANGELOG.md, published like `docs submit` with the given --meta, release.request.id=<uuid> and, when the event names it, release.request.qualified-id=<repository>-rr-<n>. An occupied version is skipped, as there.

```
qits artifacts publish changelog [--meta <key=value>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--meta <key=value>...` | A metadata header, sent as X-Artifacts-Meta-<key>. Repeatable. |
| `--version <version>...` | The release's version. |

### Examples

```
qits artifacts publish changelog --version "$QITS_VERSION" --meta git.commit.hash="$QITS_CI_SHA" --meta git.repository.name="$QITS_CI_REPO_NAME"
```

- qits-projects is https://projects.qits.$QITS_DOMAIN and qits-release https://release.qits.$QITS_DOMAIN; a ticket links to https://qits.$QITS_DOMAIN/projects/<slug>/work/detail/<id>.
- A ticket qits-projects does not know is listed as (no such work item), without a link, and left out of the last line.
- Changelogs are kept for good for now; nothing deletes one with its release.

### Exit codes

- `0` Published, or already published (not verified, as for docs submit).
- `1` Refused: bad arguments, QITS_EVENT_PAYLOAD missing or incomplete, the release request unknown, or a 4xx from the store.
- `2` Could not ask: a service unreachable, an I/O failure, or a 5xx.

## qits artifacts publish daemon

A daemon binary, at (name, version).

## qits artifacts publish daemon submit

Publish a daemon binary at (name, version).

Daemon versions are immutable: a re-publish always answers 409, even for identical bytes. The stored digest decides whether that is a re-fire of a run that already succeeded, or two builds claiming one version.

```
qits artifacts publish daemon submit [--file <bin>...] [--name <name>...] [--version <version>...]
```

| Name | What it does |
|---|---|
| `--file <bin>...` | The binary to publish. |
| `--name <name>...` | The daemon's name. |
| `--version <version>...` | The version. |

### Examples

```
qits artifacts publish daemon submit --name qits-platform-access-cli --version 2026.906.1 --file target/qits
```

### Exit codes

- `0` Published, or already published with the same bytes.
- `1` Refused: bad arguments, a 4xx, or the coordinate already holds different bytes.
- `2` Could not ask: the store unreachable, an I/O failure, or a 5xx.

## qits artifacts publish exists

Ask whether a coordinate is already published: daemon, docs, npm or sbom.

An sbom coordinate has two name parts, written <packageType>/<packageName>, for example docker/qits/qits-ci. A step that read an unreachable store as "absent" would republish on every outage, and one that read it as "present" would skip a publish that never happened, so a third exit code says "could not ask" instead.

```
qits artifacts publish exists [<type> <name> <version>]
```

| Name | What it does |
|---|---|
| `<type> <name> <version>` | The type (daemon, docs, npm or sbom), the name, and the version, in that order. |

### Examples

```
qits artifacts publish exists daemon qits-platform-access-cli 2026.906.1
qits artifacts publish exists sbom docker/qits/qits-ci 2026.906.1
qits artifacts publish exists npm @qits/ui-components 2026.906.1
```

### Exit codes

- `0` Published.
- `1` Not published, or the arguments are wrong.
- `2` Could not ask: the store unreachable, an I/O failure, or a 5xx.

## qits artifacts fetch

Write published artifacts to a local directory. deployed-pacts: the consumer pacts a provider has to keep honouring, one per consumer version that is deployed or kept for a rollback.

## qits artifacts fetch deployed-pacts

Download the consumer pacts a provider has to keep honouring: for each consumer version that is deployed or kept as a rollback target, the pact package it was built against.

qits-maintenance names the packages (GET /maintenance/api/deployed-pacts); each one's jar comes from qits-artifacts' hosted maven repository, and its pacts/*_<provider>.json files are written to <out>/<consumer repository>/<pact version>/. One line per pact: `fetched <consumer> pact <version> for deployed <v1>, <v2>`, then the count.

```
qits artifacts fetch deployed-pacts --out <dir> --provider <repository> [--artifacts-url <url>] [--maintenance-url <url>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--out <dir>` | Required. Where the pacts are written, created when missing. |
| `--provider <repository>` | Required. The provider's repository name, as its pact packages name it: qits-projects-service. |
| `--artifacts-url <url>` | qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else https://registry.qits.<domain>. |
| `--maintenance-url <url>` | The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, else derived from the idp address or QITS_DOMAIN. |
| `-o, --output table\|json` | table (the default): one line per pact and a count. json: the service's answer with the files written. |

### Examples

```
qits artifacts fetch deployed-pacts --provider qits-projects-service --out target/deployed-pacts
qits artifacts fetch deployed-pacts --provider qits-projects-service --out /tmp/pacts -o json
```

- --out is created when it is missing. A consumer version's directory is replaced as a whole; one the platform no longer names is left as it is, so give a fresh --out to get exactly what serves now.
- No deployed consumer is not an error: --out is created and the command says so.
- In a CI step the run's token (QITS_TOKEN) reads both services; elsewhere the session or the workspace's token does.
- -o json prints qits-maintenance's answer with `files` (the paths written) on each pact and `out`.

### Exit codes

- `0` Every named pact was written, or no consumer of the provider is deployed.
- `1` qits-maintenance refused (503: qits-deployments cannot say what serves), a jar could not be downloaded, a jar holds no pacts/*_<provider>.json, or --out could not be written.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits artifacts baselines

Test baselines kept in the artifacts store instead of git: screenshots and frozen pages a test run compares against. git keeps one reference per baseline, <refs>/<path>.ref, in a tree of its own that mirrors the baselines' paths (by default .baselines/), holding the file's sha-256 and size; the bytes live in the store's ci-baselines repository.

push (a CI step) uploads what the store lacks and writes the references; pull puts the files the references name in place.

### Notes

- A reference is exactly one line: sha256:<64 lowercase hex> <size in bytes>.
- --include is a glob relative to --root, with / between directories, read as Java's glob: * and ? stay inside one directory, ** crosses directories, {a,b} is either. **/x/** needs at least one directory before x, so it does not match x/ at the root itself.
- The store is https://registry.qits.$QITS_DOMAIN; without QITS_DOMAIN both commands refuse.

## qits artifacts baselines push

Upload the test baselines under --root that --include matches to the artifacts store, and write each one's reference, <refs>/<path>.ref.

For every matching file: its sha-256 and size; when its reference already names exactly those, nothing more (the store is not asked: a reference is only written after the store held the bytes); otherwise uploaded (to the store's ci-baselines repository, labelled with --repository and the path) when the store does not hold those bytes, then its reference written. Then every reference whose path --include matches and whose file is gone is deleted, with the directories that leaves empty, unless --keep-missing matches it too: then it stays. One line at the end: N files, C unchanged, U uploaded, S already stored, R references written, D references deleted. A second run right after changes nothing and sends no request.

```
qits artifacts baselines push --include <glob>... [--keep-missing <glob>...] [--refs <dir>] [--repository <name>] [--root <dir>] [--store-repository <name>] [--verbose]
```

| Name | What it does |
|---|---|
| `--include <glob>...` | Required. A glob of baseline paths relative to --root, such as '**/__screenshots__/**'. Repeat it for more; at least one. |
| `--keep-missing <glob>...` | A glob of baseline paths, like --include, whose reference stays when its file is not there. Repeat it for more. Default: none, so every reference whose file is gone is deleted. |
| `--refs <dir>` | Where the references are written, relative to --root. Default: .baselines. |
| `--repository <name>` | The repository the baselines belong to, sent with each upload. Default: QITS_CI_REPO_NAME, else the git remote origin's name. |
| `--root <dir>` | The directory the baselines' paths are relative to. Default: the current directory. |
| `--store-repository <name>` | The artifacts store's repository the bytes go to. Default: ci-baselines. |
| `--verbose` | Also print one line per file. |

### Examples

```
qits artifacts baselines push --include '**/__screenshots__/**' --include 'src/testing/browser/freezes/**'
qits artifacts baselines push --root web --refs .baselines --include '**/*.png' --verbose
qits artifacts baselines push --include '**/__screenshots__/**' --keep-missing '**/__screenshots__/**'
qits artifacts baselines push --include 'tapes/recordings/**'
```

- Only .gif, .html, .json, .png and .woff2 files are taken: any other file an include matches is refused, naming it, before anything is uploaded.
- .git, node_modules and the references' own directory are never walked. Symbolic links are skipped.
- --keep-missing is for a run that did not render every baseline and had none downloaded: a test that skipped itself leaves its baseline's reference as it is. What such a run no longer needs is deleted by the tool that knows it (qits-angular screenshots --prune --refs), not by push.
- A failed upload fails the command and names the file; that file's reference is not written. The other files are still uploaded and referenced.
- A 502, 503 or 504, or a request that got no answer, is tried again after 1, 2, 4, 8, 15 and 30 seconds before it fails the file: a short redeploy of the store does not fail the run.
- Only a CI run may upload, so the token comes from QITS_PUBLISH_TOKEN_COMMAND, else QITS_PUBLISH_TOKEN, as for `qits artifacts publish`; one token is presented for up to a minute rather than minted per request.
- --repository defaults to QITS_CI_REPO_NAME, which qits-ci sets in every step, else the name of the git remote origin under --root (the last path segment, without .git).

### Exit codes

- `0` Every matching file is in the store and referenced.
- `1` Refused, and re-running will not help: invalid arguments, a file of an extension the store does not take, no repository name, or a 4xx.
- `2` Could not ask, or could not be answered: the store unreachable, an I/O failure, a 5xx, or QITS_DOMAIN not set. A step may retry a 2.

## qits artifacts baselines pull

Put the test baselines the references under <refs> name in place under --root, from the artifacts store.

For every <refs>/<path>.ref (only those whose <path> --include matches, when it is given): a file at <path> with the referenced size and sha-256 is left as it is; otherwise the bytes are downloaded next to it, checked against the reference, and moved into place. One line at the end: N references, D downloaded, S already there.

```
qits artifacts baselines pull [--include <glob>...] [--refs <dir>] [--root <dir>] [--store-repository <name>] [--verbose]
```

| Name | What it does |
|---|---|
| `--include <glob>...` | Only the references whose baseline path, relative to --root, this glob matches. Repeat it for more. Default: every reference. |
| `--refs <dir>` | Where the references are, relative to --root. Default: .baselines. |
| `--root <dir>` | The directory the baselines' paths are relative to. Default: the current directory. |
| `--store-repository <name>` | The artifacts store's repository the bytes are in. Default: ci-baselines. |
| `--verbose` | Also print one line per file downloaded. |

### Examples

```
qits artifacts baselines pull
qits artifacts baselines pull --root web --include 'src/testing/browser/freezes/**'
```

- It never deletes a file: a baseline that no reference names stays where it is.
- A 502, 503 or 504, or a request that got no answer, is tried again after 1, 2, 4, 8, 15 and 30 seconds before it fails the file: a short redeploy of the store does not fail the run.
- A reference that is malformed, that names a blob the store does not hold (404), or whose blob does not match it is reported by name; the others are still pulled, and the command then exits non-zero listing what failed.
- Reads go out with the command's own credential, as every platform command's do: the run's QITS_TOKEN in a CI step, the workspace's token, or the session on a workstation.

### Exit codes

- `0` Every referenced file is in place.
- `1` Refused, and re-running will not help: invalid arguments, a malformed reference, a blob the store does not hold or that does not match its reference, or a 4xx.
- `2` Could not ask, or could not be answered: the store unreachable, an I/O failure, a 5xx, or QITS_DOMAIN not set. Retrying may help.

## qits artifacts apk

The Android packages in the artifacts store. list names them, or one package's versions; download writes one version to a local directory.

## qits artifacts apk list

List the Android packages in the store, or with --name one package's versions, newest first: its version, version code, size, the SHA-256 of the signing certificate and when it was published.

```
qits artifacts apk list [--artifacts-url <url>] [--name <apk>] [--output table|json]
```

| Name | What it does |
|---|---|
| `--artifacts-url <url>` | qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else https://registry.qits.<domain>. |
| `--name <apk>` | The package's name, as the list without --name gives it. |
| `-o, --output table\|json` | table (the default) or json: the service's answer. |

### Examples

```
qits artifacts apk list
qits artifacts apk list --name qits-landing-kotlinapp
qits artifacts apk list --name qits-landing-kotlinapp -o json
```

- Without --name: each package with its newest version. An empty store prints a line saying so.
- -o json prints the service's answer as it is.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits artifacts apk download

Download one version of an Android package to <dir>/<name>-<version>.apk, newest version unless --version names one, after checking its SHA-256 against the digest the store lists.

A file whose digest differs is not kept.

```
qits artifacts apk download --name <apk> --out <dir> [--artifacts-url <url>] [--version <version>]
```

| Name | What it does |
|---|---|
| `--name <apk>` | Required. The package's name, as `qits artifacts apk list` gives it. |
| `--out <dir>` | Required. Where the apk is written, created when missing. |
| `--artifacts-url <url>` | qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else https://registry.qits.<domain>. |
| `--version <version>` | The version to download. Default: the newest. |

### Examples

```
qits artifacts apk download --name qits-landing-kotlinapp --out ~/Downloads
qits artifacts apk download --name qits-landing-kotlinapp --version 2026.1218.101500 --out .
```

- --out is created when it is missing; an apk already there under the same name is replaced.
- The path written is printed.

### Exit codes

- `0` The apk was written and its digest matched.
- `1` The package or version is unknown, the download failed, the digest differs or --out could not be written.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits changelog

Release changelogs, as the docs store keeps them (@changelog/<repository>, one CHANGELOG.md per version). bump-message writes a dependency bump's commit message from them, in a CI step.

## qits changelog bump-message

Print the commit message of a dependency-bump step: `bump(<group>): <N> dependencies`, the step's body, a provenance section per bumped artifact, and the changelogs of the upstream releases that published it, with the tickets those changelogs name in the subject's scope.

N is the number of lines in --applied. The ranges are QITS_EVENT_PAYLOAD's changes[] that carry `changelog: {repository, versions}` and are listed in --applied. For a maven or npm change only the releases of the range that published a version of the coordinate are quoted, as its listing in qits-artifacts names them (maven-metadata.xml, the npm packument); a published version whose own changelog is missing is carried by the next one of the range. Any other change, or a coordinate with no listing, counts every release of the range.

Each provenance section names the artifact, its from -> to, what it is (a consumer pact package, golden masters, a submodule), how many releases of the range published it, and per quoted release its version, release request and tickets. The changelogs come from the docs store (@changelog/<repository> at each version, CHANGELOG.md), each once. With no changelog to read the message is the subject and the body alone.

```
qits changelog bump-message [--applied <file>] [--body <file>] [--group <group>]
```

| Name | What it does |
|---|---|
| `--applied <file>` | The changes this step applied, one `<ecosystem><TAB><name>` per line. |
| `--body <file>` | The step's body, printed as it is. |
| `--group <group>` | The bump's group, as in `bump(<group>)`. |

### Examples

```
qits changelog bump-message --group targeted --applied applied.tsv --body body.txt > message.txt
```

- --applied holds one `<ecosystem><TAB><name>` line per change the step applied; --body the step's own lines (`- maven g:a 1 -> 2 (pom.xml)`), printed as they are.
- With tickets the subject is `chore(qits-9, qits-10): bump(<group>): <N> dependencies`, the ids sorted by project and number: only those of the quoted releases.
- The store is https://registry.qits.$QITS_DOMAIN; the bearer comes from QITS_PUBLISH_TOKEN_COMMAND or QITS_PUBLISH_TOKEN, as for `qits artifacts publish`.

### Exit codes

- `0` The message is on stdout.
- `1` Refused: an option or QITS_EVENT_PAYLOAD missing or unreadable, no credential in the environment, a changelog that is not published (404) or whose last line is not `associated tickets: ...`, or another 4xx.
- `2` Could not ask: the store unreachable, a 5xx, or a token command that failed. The command has already asked three times (after 2 s, then 5 s) for a read that timed out, got no answer or answered a 5xx, naming each retry on stderr; a 4xx is never asked again.

## qits agents

The platform's agents: list them, show one, prompt, interrupt, stop or restart it, read its sessions, its chat and its worktree, attach to its terminal, keep its prompt draft, and discard it. Each on qits-workspaces' agent doors.

An agent is named by its id (`qits agents list` shows it), or by --work <qits-123>: the one active agent working on that item; none, or several, is refused (exit 1).

`qits agents claude ...` is what Claude Code runs on this machine; a person does not run those.

### Notes

- The reads are open to every credential, qits:agent included. prompt, interrupt, stop and restart need qits:admin, qits:admin-agent, qits:desk-admin, qits:desk (within its own project) or qits:system; discard and draft save|discard need qits:admin, qits:admin-agent or qits:desk-admin. A refused credential is HTTP 403 by design.
- chat, attach and files go through the agent proxy to the daemon of the slot the agent is placed in now, so none of them takes the slot. qits:agent reaches only its own agent there.
- --workspaces-url, --projects-url and --output are each verb's own: they come after the verb.

## qits agents list

Agents, newest first: what each works on, its slot, how it runs (RUNNING, STOPPED, ...; QUEUED, PROVISIONING or STARTING until its slot is READY), what it waits on and what it needs a person for. Bare, every agent; --work, one item's; --workspace, one slot's; --state ACTIVE, the live ones; --project, one project's.

WAITING ON is built from each open wait's subject: a release request or work item shows its qualified id and state, a CI run the first 8 characters of its id and state, a comments wait "comments on <item>", anything else its label; several are joined with "; ". With no waits array (an older service), it falls back to waitingOn. ATTENTION is attention.reason, a dash when there is none.

GET /workspaces/api/agents[?workId=&workspaceId=&state=&projectId=]. Any credential may read it, qits:agent included.

```
qits agents list [--output table|json] [--project <project>] [--projects-url <url>] [--state <STATE>] [--work <work>] [--workspace <n>] [--workspaces-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--project <project>` | Only the agents whose repository is this project's: its id, slug or name. Sent as projectId. Without it, every project's. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--state <STATE>` | Only the agents in this state: ACTIVE or REMOVED. Default: all. How each runs is the RUN column, not a filter. |
| `--work <work>` | Only this work item's agents: its qualified id (qits-123) or its id. |
| `--workspace <n>` | Only the agents this slot hosts. |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents list --state ACTIVE
qits agents list --work qits-123
qits agents list --project qits --state ACTIVE
qits agents list --workspace 1 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents show

One agent, in any state: what it works on, how it runs and what it waits for to start, its slot, branch and session, what it waits on and what it needs a person for.

GET /workspaces/api/agents/{id}. Any credential may read it, qits:agent included.

```
qits agents show [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents show 00000000-0000-4000-8000-0000000000a1
qits agents show --work qits-123 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (HTTP 404: no such agent), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents prompt

Say a turn to one agent: it hears it once its current turn ends (at once if it is idle), as its first turn, or, stopped, it starts again to hear it; an agent whose workspace stopped starts that workspace again to hear it.

POST /workspaces/api/agents/{id}/prompt with {text, compactFirst}. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project), or qits:system. qits:agent alone is refused (HTTP 403) by design.

```
qits agents prompt [--compact-first] [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>] [<text>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `<text>` | The prompt. |
| `--compact-first` | Have the harness compact its context before it hears the prompt. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents prompt 00000000-0000-4000-8000-0000000000a1 'Check the rounding first.'
qits agents prompt --work qits-123 'The ticket moved to REVIEW.'
qits agents prompt --work qits-123 --compact-first 'Start on the second half.'
```

- A blank text is refused before anything goes out; a removed agent is HTTP 409 AGENT_REMOVED.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents interrupt

Interrupt the agent's current turn: ESC into its running harness, as a person at its terminal would press it. How it runs does not change.

POST /workspaces/api/agents/{id}/interrupt, no body. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project), or qits:system. qits:agent alone is refused (HTTP 403) by design.

```
qits agents interrupt [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents interrupt --work qits-123
```

- HTTP 409 AGENT_NOT_RUNNING (no running session) or AGENT_NOT_INTERRUPTIBLE (no harness, not a terminal, not started yet); HTTP 503 AGENT_DAEMON_UNREACHABLE. Nothing was sent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents stop

Stop the agent: STOPPED. A placed agent's harness is stopped on its daemon, and its worktree and slot stay; a queued one gives up its place. Nothing places, resumes or drives a stopped agent; a wait that fires for it is heard once it is restarted or prompted.

POST /workspaces/api/agents/{id}/stop, no body. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project), or qits:system. qits:agent alone is refused (HTTP 403) by design.

```
qits agents stop [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents stop 00000000-0000-4000-8000-0000000000a1
```

- An agent already STOPPED stays so. A removed agent is HTTP 409 AGENT_REMOVED.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents restart

Restart the agent's harness: a RUNNING agent's is stopped and started again on its session, or its workspace is started again if it stopped; a STOPPED agent goes back to the scheduler as RUNNING (QUEUED without a workspace).

POST /workspaces/api/agents/{id}/restart, no body. It needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk (a desk, within its own project), or qits:system. qits:agent alone is refused (HTTP 403) by design.

```
qits agents restart [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents restart --work qits-123
```

- HTTP 409 AGENT_REMOVED, or AGENT_NOT_STARTED for a queued agent; HTTP 503 AGENT_DAEMON_UNREACHABLE when a running agent's daemon does not answer.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents sessions

The agent's harness sessions, oldest first, read off the shared harness volume: a removed agent's too. Each with when it started and ended, its messages and its subagents.

GET /workspaces/api/agents/{id}/sessions. Any credential may read it, qits:agent included.

```
qits agents sessions [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents sessions 00000000-0000-4000-8000-0000000000a1
```

- `qits agents transcript <agent> <session>` reads one of them.

### Exit codes

- `0` Done.
- `1` The platform refused (HTTP 404: no such agent), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents transcript

One of the agent's sessions, turn by turn: who said what, the tools it used named. A removed agent's sessions answer too.

GET /workspaces/api/agents/{id}/sessions/{sessionId}/transcript. With -o json, the session's raw JSON lines as the service answers them. Any credential may read it, qits:agent included.

```
qits agents transcript [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>] [<session>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `<session>` | The session's id, as `qits agents sessions` shows it. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents transcript 00000000-0000-4000-8000-0000000000a1 00000000-0000-4000-8000-0000000000d1
qits agents transcript --work qits-123 00000000-0000-4000-8000-0000000000d1 -o json
```

### Exit codes

- `0` Done.
- `1` The platform refused (HTTP 404: no such agent, or a session that is not its), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents chat

Read the agent's conversation: its harness command's transcript, in order. The agent's Chat tab, without the live socket.

GET /workspaces/agent/{id}/log?channel=TRANSCRIPT: the agent's last command, found by the service. With -o json, the transcript as the daemon answers it. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.

```
qits agents chat [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents chat 00000000-0000-4000-8000-0000000000a1
qits agents chat --work qits-123 -o json
```

- An agent waiting for a slot is HTTP 409: it has no daemon to ask.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents attach

Attach this terminal to the agent's harness terminal: what you type goes to the harness, what it prints comes here. The agent's Terminal tab in the landing app.

Ctrl-] detaches and leaves the harness running; Ctrl-C and every other key go to it. The window's size goes along. A dropped connection attaches again after 0.5, 1, 2, 4 and 4 s. With stdin not a terminal it only streams what the harness prints.

WS /workspaces/agent/{id}/terminal: the agent's running command on the daemon of the slot it is placed in now. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.

```
qits agents attach [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents attach 00000000-0000-4000-8000-0000000000a1
qits agents attach --work qits-123
```

- An agent that is not RUNNING is refused (HTTP 409): it has no terminal.
- Not an MCP tool: it needs a terminal and runs until the harness ends.

### Exit codes

- `0` The harness ended, you detached (Ctrl-]), or it was stopped (SIGINT, SIGTERM); only the first ends the harness.
- `1` The platform refused the socket, the connection dropped and five attempts to attach again failed, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents files

The agent's worktree, as its Files tab shows it: the tree, one file, and the frameworks and test links the tab draws.

## qits agents files list

The agent's worktree: without --path the whole tree, every gitignored directory a stub with its entry count; with --path that directory, one level deep.

GET /workspaces/agent/{id}/files[?path=]. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.

```
qits agents files list [--output table|json] [--path <dir>] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--path <dir>` | A directory of the worktree, relative to its root. Default: the whole tree. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents files list 00000000-0000-4000-8000-0000000000a1
qits agents files list --work qits-123 --path node_modules
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents files read

One file of the agent's worktree, its text. A binary file, or one over the daemon's 2 MB cap, is not shown.

GET /workspaces/agent/{id}/files/content?path=. In the table form each line is made safe for a terminal (a tab becomes a space); -o json keeps the text exact. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.

```
qits agents files read [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>] [<path>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `<path>` | The file, relative to the worktree's root. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents files read 00000000-0000-4000-8000-0000000000a1 src/main/java/app/Login.java
qits agents files read --work qits-123 README.md
```

### Exit codes

- `0` Done.
- `1` The platform refused (HTTP 404: the path names nothing), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents files detect

The frameworks the agent's worktree holds (each with its member paths) and which tests reach each source file: the Files tab's footer and its test links.

GET /workspaces/agent/{id}/detection. It goes through qits-workspaces' agent proxy to the daemon of the slot the agent is placed in now. qits:system, qits:admin and qits:admin-agent reach every agent; qits:agent only its own; qits:desk and qits:desk-admin read every agent's and open no terminal.

```
qits agents files detect [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents files detect 00000000-0000-4000-8000-0000000000a1
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents discard

Remove an agent: its worktrees, credential and draft go. --force removes it anyway.

POST /workspaces/api/agents/{id}/discard with {"force": false|true}. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.

```
qits agents discard [--force] [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `--force` | Remove it despite leftover work or a daemon that does not answer. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents discard 00000000-0000-4000-8000-0000000000a1
qits agents discard --work qits-123 --force
```

- Without --force the service refuses (HTTP 409) an agent whose worktrees hold work that never reached the git host (AGENT_HAS_LEFTOVER_WORK), whose daemon does not answer (AGENT_DAEMON_UNREACHABLE) or that is still busy (AGENT_BUSY). --force removes it anyway and throws the leftover work away.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), cannot be reached, or --work names no active agent or several.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents draft

An agent's saved prompt draft: what the prompt box on its Chat tab holds, kept on the service so it survives a reload and another device.

## qits agents draft show

The agent's saved prompt draft: its text and when it was written. An agent with none says so.

GET /workspaces/api/agents/{id}/prompt-draft (HTTP 404: nothing was composed). Any credential may read it, qits:agent included.

```
qits agents draft show [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents draft show 00000000-0000-4000-8000-0000000000a1
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents draft save

Save the agent's prompt draft, as typing in its prompt box does. The draft holds the text and no picked file ranges.

PUT /workspaces/api/agents/{id}/prompt-draft with {content: '{"text":<text>,"picked":[]}', serializedPrompt: <text, trimmed>}. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.

```
qits agents draft save [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>] [<text>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `<text>` | The draft's text. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents draft save 00000000-0000-4000-8000-0000000000a1 'Check the rounding.'
qits agents draft save --work qits-123 'Check the rounding.'
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents draft discard

Delete the agent's saved prompt draft: Discard on a restored draft.

DELETE /workspaces/api/agents/{id}/prompt-draft. It needs qits:admin, qits:admin-agent or qits:desk-admin (the delivery desk, within its own project), which a person's token or the desk's carries. qits:agent alone is refused (HTTP 403) by design: an agent keeps every read and loses the writes.

```
qits agents draft discard [--output table|json] [--projects-url <url>] [--work <work>] [--workspaces-url <url>] [<agent>]
```

| Name | What it does |
|---|---|
| `<agent>` | The agent's id, as `qits agents list` shows it. Leave it out with --work. |
| `-o, --output table\|json` | table (the default): for a person. json: the service's answer, pretty-printed, with control characters written as escapes. |
| `--projects-url <url>` | The projects service's base URL, without /projects, where a work item's qualified id (qits-123) is looked up. Default: QITS_PROJECTS_URL, else derived from the idp address. |
| `--work <work>` | Instead of <agent>: the work item whose one active agent is meant, by its qualified id (qits-123) or its id. No active agent, or more than one, is refused (exit 1). |
| `--workspaces-url <url>` | The workspaces service's base URL, without /workspaces. Default: QITS_WORKSPACES_URL, else derived from the idp address, like the other services. |

### Examples

```
qits agents draft discard 00000000-0000-4000-8000-0000000000a1
```

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agents claude

What Claude Code runs on this machine. A person does not run these.

## qits agents claude hook

Claude Code's hooks. Each is registered in Claude's settings.json; the help of each shows how.

## qits agents claude hook work-links

Claude Code's MessageDisplay hook: shows work ids such as qits-111 in Claude's messages as links to the landing app's work item page. Claude runs it; a person does not.

It reads one batch of the message on stdin and prints the text to show, or nothing when no id was linked. Only the screen changes: the transcript and the model keep the plain id. An id inside a word, a branch (ticket/qits-1152), a longer name (qits-1152-x), a link, inline code or a code block stays as it is. Any error prints nothing and exits 0, so Claude shows the original text.

The project slugs are cached for an hour in $XDG_CACHE_HOME/qits/work-links.json (default ~/.cache/qits/). A stale cache is used as it is while a refresh runs in the background, with this home's credential; until the first one is done only `qits` ids are linked.

```
qits agents claude hook work-links [--landing-url <url>] [--style <style>]
```

| Name | What it does |
|---|---|
| `--landing-url <url>` | The landing app's base URL. Default: QITS_LANDING_URL, else the platform's bare domain. |
| `--style <style>` | markdown ([qits-111](url)) or osc8 (a terminal hyperlink). Default: QITS_LINK_STYLE, else markdown. |

### Examples

```
{"hooks": {"MessageDisplay": [{"hooks": [{"type": "command", "command": "qits agents claude hook work-links", "timeout": 5}]}]}}
```

The example is the entry in Claude's settings.json (~/.claude/settings.json).

- The landing app is the platform's bare domain: on a workstation the session's idp address without `idp.`, elsewhere https://qits.<QITS_DOMAIN>. --landing-url or QITS_LANDING_URL sets it.
- QITS_LINK_STYLE=osc8 is the same as --style osc8. QITS_LINK_PROJECTS (comma-separated slugs) replaces the cache.

### Exit codes

- `0` Always, also when nothing was printed.

## qits agents claude statusline

Claude Code's status lines. Each is registered in Claude's settings.json; the help of each shows how.

## qits agents claude statusline work-items

Claude Code's status line: the work items this session spoke of most recently, newest first, each with its status square and block glyph and linked to the landing app (OSC 8). Claude runs it; a person does not.

It reads Claude's status line JSON on stdin and the end of the transcript it names, where ids count from Claude's text and from tool results, by the same rules as `qits agents claude hook work-links`. It prints one line, or nothing when there is no id. The squares are the session names' palette; a red mark in front means blocked, and an interrobang that the item's agent is waiting on a person.

Each id's status is cached for 60 seconds in $XDG_CACHE_HOME/qits/work-states.json (default ~/.cache/qits/). What is cached shows at once, an id with nothing cached shows without a mark, and one background refresh asks the projects service for the stale ids with this home's credential. Any error prints the ids without marks, or nothing; the exit is 0.

```
qits agents claude statusline work-items [--landing-url <url>] [--limit <n>]
```

| Name | What it does |
|---|---|
| `--landing-url <url>` | The landing app's base URL. Default: QITS_LANDING_URL, else the platform's bare domain. |
| `--limit <n>` | How many ids to show. Default: 5. |

### Examples

```
"statusLine": {"type": "command", "command": "qits agents claude statusline work-items", "refreshInterval": 30}
```

The example is the entry in Claude's settings.json (~/.claude/settings.json).

- Your own status line script can run it too: pass the JSON it was given on stdin and print the line it prints.
- The landing app and the project slugs are found as `qits agents claude hook work-links` finds them, with the same --landing-url, QITS_LANDING_URL and QITS_LINK_PROJECTS.

### Exit codes

- `0` Always, also when nothing was printed.

## qits agent-mcp

The catalog of MCP servers the platform gives its agents, in qits-projects. `credentials` stores the secrets those servers are reached with.

## qits agent-mcp credentials

The credentials of the agent MCP catalog: secrets a catalog entry names by key, stored once in qits-projects and handed to the MCP servers that need them. Only the keys are ever shown.

### Notes

- --output and --projects-url may come before or after the command.
- list takes the catalog's read roles: qits:admin, qits:admin-agent, qits:desk-admin or qits:agent. set and delete take qits:admin or qits:admin-agent.

## qits agent-mcp credentials list

List the stored credentials' keys, with when and by whom each was last set. Never a value.

```
qits agent-mcp credentials list [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects`. |

### Examples

```
qits agent-mcp credentials list
```

- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agent-mcp credentials set

Store one credential under a key, replacing any stored before. The value is read on stdin, never from a flag, so it stays out of the shell's history; one trailing line break is taken off. It is never printed or sent back.

```
qits agent-mcp credentials set --key <KEY> [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--key <KEY>` | Required. The credential's key, as catalog entries name it: env.<VAR>, such as env.GITHUB_TOKEN. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects`. |

### Examples

```
qits agent-mcp credentials set --key env.GITHUB_TOKEN < token.txt
printf '%s' "$TOKEN" | qits agent-mcp credentials set --key env.GITHUB_TOKEN
```

- A terminal on stdin, or nothing on it, is refused with exit 2 and nothing is sent.
- 400 (exit 1) means the key is not env.<VAR>, or the value is blank or larger than 16 KiB.
- Takes qits:admin or qits:admin-agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits agent-mcp credentials delete

Delete the credential stored under a key.

```
qits agent-mcp credentials delete --key <KEY> [--output table|json] [--projects-url <url>]
```

| Name | What it does |
|---|---|
| `--key <KEY>` | Required. The credential's key: env.GITHUB_TOKEN. |
| `-o, --output table\|json` | table (the default): aligned columns. json: the service's answer, pretty-printed. |
| `--projects-url <url>` | The projects service's base URL, without /projects. Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for `projects`. |

### Examples

```
qits agent-mcp credentials delete --key env.GITHUB_TOKEN
```

- 404 (exit 1) means no credential is stored under the key; 400 that the key is not env.<VAR>.
- Takes qits:admin or qits:admin-agent.

### Exit codes

- `0` Done.
- `1` The platform refused (the message names the status), or cannot be reached.
- `2` Used wrongly, not signed in, or the session ended (run `qits login`).

## qits update

Updates qits on this workstation to the newest released version, and says what it did.

It asks qits-artifacts for the newest version with the session of `qits login`, downloads it next to the running binary, checks its length, its sha256 digest and that it answers `-V` with that version, and then puts it in place of the running binary in one rename. Any failure leaves the installed qits as it was.

qits also does this by itself: a signed-in qits on a workstation checks at most once an hour, in the background, so no command waits for it. A failure there is one line on stderr of the next command. `qits -V` prints the version this binary is.

Only on a workstation: inside the platform, in a workspace with QITS_TOKEN and in the MCP service the image decides which qits there is, and this refuses.

```
qits update [--artifacts-url <url>] [--check]
```

| Name | What it does |
|---|---|
| `--artifacts-url <url>` | qits-artifacts' base URL. Default: QITS_ARTIFACTS_URL, else from the session's idp address. |
| `--check` | Only say whether a newer version is released; download nothing. |

### Examples

```
qits update
qits update --check
QITS_AUTO_UPDATE=false qits projects list
```

- QITS_AUTO_UPDATE=false (or 0, off, no) turns the automatic update off; `qits update` still works.
- Where the binary's directory is not writable, the new version is downloaded and checked into $XDG_CACHE_HOME/qits/ (default ~/.cache/qits/), and the command to install it (`sudo install -m 755 ...`) is printed.
- The store's address is https://registry.qits.<domain>, from the session's idp address; --artifacts-url or QITS_ARTIFACTS_URL sets it.

### Exit codes

- `0` Up to date, updated, or (with --check) a newer version reported.
- `1` Not updated: the store refused or cannot be reached, a download failed its checks, the directory is not writable, or this build cannot update itself. The message says which.
- `2` Used wrongly, not on a workstation, not signed in, or the session ended (run `qits login`).

## qits tui

Pick a command instead of remembering it: an interactive screen over every qits command.

The upper half is the picker: the commands, then the options of the one chosen, with the values the platform can offer. The command being built is shown between the halves, so the screen also teaches the command line. The lower half is the output of what was run.

```
qits tui
```

### Examples

```
qits tui
```

- Keys: arrows or k/j move, Enter chooses, Esc goes back, / filters, Ctrl-R runs, Ctrl-C stops a run, Ctrl-P shows this session's history, q quits.
- Needs an interactive terminal of at least 80x24. In a pipe or a CI step it says so and exits 2.
- It runs a command by starting this same binary again, so a run behaves exactly as it does when typed.

### Exit codes

- `0` Done.
- `1` Unused.
- `2` There is no interactive terminal, or it is smaller than 80x24.
