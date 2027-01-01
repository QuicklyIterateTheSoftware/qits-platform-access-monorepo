# AGENTS.md — qits-platform-access-monorepo

## What this repository is

The `qits` command: access to the qits platform from a Linux or WSL workstation. A static Go
binary. Its commands: `qits login`
(browser sign-in, session stored in `$XDG_CONFIG_HOME/qits/t.json`), `qits session-daemon` (keeps
that session fresh), `qits projects|repositories|work|ideas|release-request` (the projects service;
`work` is every work item, of every archetype; the repository reads are the githost's, qits-3387), `qits ui-builder` (the UI builder page's reads of
qits-artifacts' docs store, for the ui-builder named agent; qits-2156), `qits orchestrator` (qits-orchestrator's processes and their runs: processes, runs, start, run;
qits-2490), `qits userflows trace` (what a repository's UI interactions set off: calls, published events
and reactions, from qits-maintenance's trace door; qits-3317), `qits users` (the idp's users: invite, register, list,
subjects, delete), `qits remembered-devices` (the signed-in person's remembered browsers at the idp: list,
revoke; qits-1944), `qits service-clients` (the idp's service clients: list; qits-2531),
`qits signing-keys` (the platform's Android signing key in qits-release: show, generate; epic qits-2397),
`qits toggles` (qits-toggles' declared feature toggles: list, show, set-rules; qits-2704),
`qits dns` (qits-dns' records and shadow report; qits-3268),
`qits network-access` (this workstation onto the private network through a
Docker companion and the WireGuard gateway; epic qits-1977), `qits events` (the live event
stream), `qits wait` (an agent's declared waits in qits-workspaces), `qits workspaces` (every action
of the landing app's workspace pages, on the same qits-workspaces doors), `qits checkout-daemon` (a local checkout held at what a repository released, root and
submodules), `qits checkout sync` (a workstation clone of a wrapper fast-forwarded on every
repository's own `main`, nested submodules included; pure git), `qits worktree` (an item's worktrees and its own Maven
repository in a long-running agent's container: take, create, remove, finish, show, drop-artifact;
qits-2982), `qits observe` (the live, server-filtered telemetry stream of qits-observability, over
a WebSocket), and `qits git-login` / `qits git-credential` (Git pushes to
`refs/heads/external/*`, sign-in stored in `$XDG_CONFIG_HOME/qits/git.json`), `qits registry-login` /
`qits docker-credential` (npm, Maven, Go and Docker logins for the platform's registries; qits-2082), `qits agents` (the
platform's agents, one verb each, on qits-workspaces' agent doors; epic qits-1667), `qits agents claude …` (what
Claude Code runs: the work-links hook and the work-items status line), `qits update` (the binary
replacing itself with the newest release, also started in the background), and `qits tui` (an
interactive screen over all of them). Their help says how each behaves.

It has **three homes**. A workstation, where a person signs in with a browser and the session lives
in a file; a workspace handed a token of its own (`QITS_TOKEN`: every agent container, a runner
node, an admin or editor workspace), which sends that token as it is to the public vhosts; and
in-platform (`QITS_PLATFORM=true`), which the MCP service sets for the commands it runs: services
are dialled at the same public vhosts of `QITS_DOMAIN`, with the caller's own bearer handed to each
command (no home dials a wire alias, qits-1436). The mode is
decided once at startup and the homes are never mixed.

## The code

`qits` is one Go binary (epic qits-4393). Most commands come from `x-qits-action` in a service's
OpenAPI document, read by `actions.ReadActions` of qits-integrations-golib; the others are written in
Go. It replaced a Java CLI: the tag `2026.1222.95213` has its last source.

    cmd/qits           the program
    cmd/qits-tray      the Windows system tray companion binary (GOOS=windows GOARCH=amd64, -H=windowsgui)
    cmd/compare        compares a command with the Java CLI, until the port is done
    cmd/commandindex   writes internal/index/commands.json from the live specs
    internal/index     the shipped index, a service's spec as commands, the cache and its refresh
    internal/command   the command tree, parsing, help, and the request of a command line
    internal/platform  service addresses, credentials, the companion proxy, calls, refusals
    internal/session   t.json and its refresh
    internal/private   0600 files and the fcntl lock
    internal/handwritten  what a command written in Go states
    internal/answer    a service's JSON for a command written in Go: get, read, change, print
    internal/testcount the tests a release step ran, in words; the TESTS column of two generated commands
    internal/operation a command of one call that needs a lookup or a check; durations, time windows
    internal/stream    a command that prints until Ctrl-C, and connects again
    internal/resolve   a project, repository or release request from what the user typed
    internal/idp       tokens from the idp's /token, and PKCE
    internal/signin    login, git-login, git-credential
    internal/registry  registry-login and docker-credential: the files of npm, Maven, Go and Docker
    internal/daemon    session-daemon
    internal/network   network-access, offboarding; access.json is internal/access
    internal/checkout  checkout sync and checkout-daemon
    internal/worktree  worktree
    internal/program   starts git, docker, systemctl; internal/repo is git in one repository
    internal/update    `qits update` and the automatic update (also updates installed Windows tray)
    internal/tray      Windows system tray core (config, PE32+ check, WSL parsing, node actions, menu) and Win32 UI
    internal/winsetup  `qits setup windows-integration`: installs, inspects, and removes `qits-tray.exe` from WSL
    internal/cli       runs one command line and prints the answer: JSON, or table.go for people
    internal/mcpserver `qits mcp`: the commands as MCP tools, see "The Go MCP service"
    internal/catalog   every command, as the TUI and `qits help skill` show it
    internal/tui       `qits tui`: reads the catalog only
    internal/choices   the values an argument can have, from a table of another command: for the TUI and TAB
    internal/complete  `qits completions`, and the hidden `qits complete!` that its scripts run on TAB
    internal/manual    `qits help skill` and `qits help guide`
    internal/{observe,deployments,egress,events,dns,toggles,uibuilder,artifacts}  the commands
                       of these groups; text.go has their help
    internal/nodes     `qits nodes invite` and `nodes resources`; their pacts are recorded in internal/nodes/pact
    internal/work      `qits work` and `ideas spawn`, as far as they are not generated
    internal/agents, internal/workspaces  the same for these groups
    internal/rest      what those four share: the payload on stdin, its schema, tables with optional columns
    internal/attach    a terminal over a WebSocket: raw mode, size, Ctrl-], reconnects
    internal/adhoc     `qits agents adhoc`: Claude Code below a heading, in an emulated terminal. It runs in a container on
                       this machine (workspace.go)
    internal/claude    `qits agents claude`: the hook and the status line of Claude Code
    internal/contracts checks pacts/ (tests only)
    internal/contracts/foreign  copies of the golden masters of services of other projects: no go.mod names those (qits-5163)
    internal/golden    reads a service's golden masters (tests and cmd/compare)
    internal/tapes     plays tapes/ in a terminal (tests only), see "The tapes"
    internal/safetext  the width of a text in a terminal, and text without control characters

- **The TUI names no command** (`TestNoCommandIsNamed`). A command in Go says with `Behaves` how it
  runs. The values of an option come from the command its `completes` names: the TUI runs it with the
  options both have, and takes the first column of its table.
- **Values for TAB and the TUI:** an argument written in Go names the command that lists its values
  (`Completes`, with `Column` when they are not in the first one, and `Within` for `qits-12`), or
  `Offers` the usual ones, or says it is a `Path`. A generated option without a source has that of the
  same option of a command in Go of its group. The source must only read.
- **TAB** (`internal/complete`) prints no error and evaluates no answer. Lists are made by a second
  `qits`, which is never stopped, since it may be refreshing the session. Only `main` names that
  program: a test that started itself took the machine down on 2026-12-22.
  After a change of `zsh.sh` run `scripts/test-completions.sh`: it needs Docker, and presses TAB in old
  and new shells. Without zsh, `go test` skips the zsh cases and only checks that this was done.
- **The copy of the guide:** `internal/manual/workstation.md` is for people who are not signed in yet.
  When the guide changes: `qits help guide --for workstation > internal/manual/workstation.md`.
- **Texts of groups:** a service's spec describes its groups. `internal/catalog/texts.json` has the
  text of `qits` itself, the platform rules among it, and of the groups that no service describes.
- **Write nothing into a workspace's home:** `HOME` is `/workspace` there, the repository is cloned
  into it, and git refuses a folder that is not empty. So `Env.CacheFolders` puts the cache of the commands in the temporary
  folder there.
- **The index:** sign in, run `go run ./cmd/commandindex`, commit `commands.json`. The build only
  reads it. At run time a newer part from `~/.cache/qits/commands` replaces a service's shipped part.
  Each part has a `madeAt`: when its spec was read. A run that finds no difference writes nothing; else every
  part gets the new date. A part without one counts with the date of the file.
- **Parsing is our own**, not the library's `Action.Parse`: messages and exit codes are those of the Java CLI, and
  the index holds no `Action`.
- **Output:** the answer goes to stdout, everything said about it to stderr. A pipe gets full cells
  and texts as they are. A terminal gets rows cut to its width, but never the first column, and no
  control character: `fit` in `internal/answer/table.go` says what gives way first.
- **A usage error** has the whole help below it only in a pipe, as the Java CLI had. A person gets the
  usage line, so that the error stays on the screen (`App.Person`).
- **A command written in Go** has a package with a `handwritten.Command`: name, help, options and
  exit codes in the form of a generated command, why MCP or the TUI does not offer it (`NoMCP`,
  `NoTUI`; empty offers it), whether it only reads (`Reads`), and `Run`. Add it to `handWritten` in `cmd/qits/main.go` and to
  `docs/commands.md` with the reason. It wins over a generated command of the same name. `Run`
  prints to `call.Out`, and a `failure.Error` ends it with a message and an exit code.
- **Text and files of others:** print a text somebody else wrote with `call.WriteText`, never raw. Write
  files below a folder through `os.OpenRoot`, so that no symbolic link leads outside.
- **The update** replaces the file of `/proc/self/exe`. Installed versions, the Java ones
  too, run a downloaded file with `-V` and want exactly the version: do not change that, nor
  `update.json`.
- **F6 of an ad-hoc agent** is the box to write in (box.go the text, compose.go the sending). It types the
  message, in pieces of 512 characters: Claude Code hands on a pasted text, even a short one, inside
  `<pasted_content>`, as words that the person may not have written. Only the path of an image is pasted. It sends
  nothing while the daemon says that a dialog is open or that the prompt has unsent text.
- **F7 of an ad-hoc agent** previews agent images and pitches (`qits agents images list|pitch`, `qits-6095`);
  the legacy `qits pitches` CLI commands (`/projects/api/pitches`) and their pacts were retired in
  `2027.101.25326` (`qits-6096`).
- **F12 of an ad-hoc agent** updates qits the same way, and becomes the new one by exec. All that ends with the
  process must be over by then: the terminal is given back, `agents adhoc hold` runs, and no refresh of `t.json`
  is on its way (`session.Store.Still`).
- **An option that sends false** (`negate`, such as `--no-dry-run`) is a property with the positive name in
  the MCP server (`dry-run`), because the description is that of the field.
- **To move a command from Go into a service's spec**, release the service first. Until then a refresh would
  take the command away again. An older CLI keeps its own, which wins, and leaves out a command whose
  `version` it does not know. Then remove the Go code, its calls in `pacts/`, and write the index again.
  Keep the tests: they run the shipped index (`internal/nodes/nodes_test.go`).
- **Raise `index.Format`** when the index's form changes, or when an unchanged spec now makes other
  commands. Otherwise old caches stay in use.
- **Claude Code's hook and status line** run inside people's sessions: no network, no error, exit 0.
  A background process does what needs the network: the refreshes, and an agent's report of its usage limits (`quota.go`).
  Both print byte for byte what Java printed: `QITS_JAVA_CLI=<its binary> go test -tags javacli -run Claude ./cmd/qits`.
- **Tests:** `go vet ./... && GOMAXPROCS=4 go test -p 2 ./...`. The help texts are golden files:
  `QITS_GOLDEN_UPDATE=true` writes them. No test
  needs the platform or Docker. `scripts/test-image.sh` builds the image and tries it, with Docker.

## Comparing Go with Java

    go run ./cmd/compare                          # every command Go has; about 80 s
    go run ./cmd/compare nodes "observe rules"  # groups or commands
    go run ./cmd/compare -checkout <folder of a service> toggles  # its spec before the release

Sign in first. It builds the Go `qits` of this checkout. `-java <file>` names the Java CLI, a file of a
release up to 2026.1222.95213; the default is the installed `qits`. Attach the output to the task. The
exit code is not 0 when a command is `DIFFERENT`.

- **It compares** the help (options, positions, exit codes, examples), the MCP tool with the live
  Java service, and for each case the exit code, stderr, the requests and the `-o json` output. The
  cases come from the spec and the golden masters: each recorded answer, each option alone, wrong
  usage, stdin, refusals. Of a table it only sees whether there is one.
- **No write reaches the platform.** Both programs run with an empty environment, a made-up token
  and the address of a server inside the tool for every service. It answers from the newest
  published golden masters. A request without a recording is an error, `not compared`.
- **Reads also run live**, through a proxy in the tool that has the real session and refuses all but
  GET. A new read that needs an argument needs a line under `live` in `cmd/compare/compare.yml`.
- **A meant difference** goes under `allowed` in that file, with the reason and the ticket. Write the
  pattern narrowly: it hides what it matches. A full run names entries that match nothing.
- **A command written in Go** needs its lines under `written` there.
- **The fake keeps no state**: where Java makes several calls, each gets a recorded answer, so their
  sum can differ from Go's one answer.
- **The session, the messages, the JSON layout and the update** have tests of their own:
  `QITS_JAVA_CLI=<file> go test -tags javacli ./cmd/qits`.

- **Commands that change this machine** play scenes on a fake workstation (`internal/testkit/machine`,
  `cmd/qits/*_scenes_test.go`): a home of its own, fake Docker, systemd and browser. With the tag
  `javacli` the Java CLI plays the same scenes, and output, requests and files must be equal.

## The tapes

A tape is a recording of the real `qits` in a terminal of 110x30, against a fake platform that answers
from the services' golden masters. `tapes/<name>.tape` says what a person does,
`tapes/golden/<name>.txt` is what they see. `TestTapes` plays all in parallel and compares the texts.

**Every command needs a tape.** To add one, write a few lines, such as `tapes/toggles-cli.tape`:

    # A comment. A state is the name of one in the golden masters.
    state two toggles
    $ qits toggles list
    $ qits toggles show new-menu -o json | head -n 25

or in the TUI, or for a command that asks or streams:

    open toggles list
    press Ctrl+R
    see exit 0
    type q

Then write the texts, **read them**, and commit both:

    QITS_GOLDEN_UPDATE=true go test ./cmd/qits -run TestTapes
    QITS_TAPES_GIFS=/tmp/tapes go test ./cmd/qits -run TestTapes/toggles   # pictures to watch

- **The steps:** `state` takes one state, or several with ` + ` between them: the first one that has an
  answer gives it. `$` runs a shell line on an empty screen. `open` starts the TUI and goes to a command.
  `type` types a text, `secret` types a secret and fails if echo is on or any character of it appears on screen, `press` one key: Enter, Escape, Up, Down, PageUp,
  PageDown, Backspace, Ctrl+C. `see` waits for a
  text that was not there before the keys; more than one space, and the frames, do not count. Before the
  next `$`, `open` or `state`, and at the end, the player waits until the command has ended.
- **A stream or a socket** (`qits events`, `qits agents attach`): `send <text>` is what the platform sends
  on it, with `\r`, `\n` and `\e` as signs, and `close` ends it well.
- **What no golden master has:** `answer GET /dns/api/records <JSON>`, or in place of the JSON the name of a
  file in `tapes/answers`. qits-dns has no golden masters at all.
- **Never wait for time.** Choose for `see` the last text that comes. The pauses a person needs are only
  in the pictures' timing.
- **In a text** `>` marks a highlighted row and `.` a dim one.
- **An answer** is the one of the state, a refusal too, else any recorded success of the operation. A
  request that no golden master answers fails the tape.
- **A service that is new here:** `go get` its golden masters and add it in `internal/tapes/masters.go`. Of a
  service of another project, take a copy (`internal/contracts/foreign`).
- **A command without a tape** stands in `unrecorded` (`cmd/qits/tapes_test.go`) with the reason.
- **All is fixed:** a new home, a made-up person, UTC, C.UTF-8, and the clock `tapes.Clock` for a
  command that asks `platform.Platform.Now`, never `time.Now`, for a time that it shows.
- **In a release request** the platform's automation `cli-tapes` sources `tapes/prepare.sh` at each new
  state of the branches. It commits changed texts, and uploads their pictures: `.baselines/` names them,
  and the request shows both. So a bump of a golden master corrects the texts by itself. An agent or a
  person approves the change. Only a tape that cannot be played, such as one whose state is gone, needs
  a repair.

## The MCP service

`qits mcp` (`internal/mcpserver`) serves the commands as tools at `https://mcp.qits.<domain>/mcp`. Agents
use it, with their own bearer.

- **Tools come from the index** (`tools.go`), none from code of its own. A read-only connection sees
  the GETs, and the commands in Go with `Reads`. Commands with `confirm` or `NoMCP` are no tools;
  the instructions list them.
- **A call has only its caller's bearer** (`server.go`): each has its own `platform.Platform` with
  `Handed` set, and `environment` passes on addresses only. So a command in Go must take all from its
  `handwritten.Call`, never from `os.Getenv`, the home folder or a package variable.
- **The server's own idp client** reads the services' specs, every 10 minutes and after a 404,
  checks `qits_tok_` tokens and exports telemetry. The index is the only state that calls share.
- **No sessions:** the SDK (github.com/modelcontextprotocol/go-sdk) runs stateless. It speaks the
  protocols with `initialize` and the one without (2026-07-28).
- **Limits:** 10 MiB a request, 4 MiB an answer of a service, 64 calls at once, one minute a call on
  top of the command's own timeout.
- **Telemetry** is behind the build tag `telemetry`, which only the image sets: the exporters add
  8 MB and 1 ms to every start of the CLI.
- **An old index is noticed** (`drift.go`): after each refresh the server compares the live commands with
  the shipped index. Texts and commands written in Go do not count. The gauge `qits.cli.index.drift.age` is
  the age in days of the oldest shipped part that differs, 0 when none does, and
  `qits.cli.index.drift.commands` counts the commands of each service. The log names them. The rule
  `command-index-age` in `.config/qits/observability.yml` opens an issue after 7 days: write the index
  again, and release.
- **Deployment:** `.config/qits/deployments.yml`, from the image's target `service`.
- **Try it:** `QITS_DOMAIN=<domain> QITS_HTTP_ADDR=127.0.0.1:8080 go run ./cmd/qits mcp`. Test it
  with `go test -race ./internal/mcpserver`.

## Releases

Only through a release request. `qits-release` reads `.config/qits/`; no step starts Maven.

- **`release.yml`:** the archetype `daemon`. It ships the file `qits` as the daemon artifact
  `qits-platform-access-cli`, which `install.sh`, `qits update` and the workspace image download, the
  cross-compiled Windows tray `out/windows-tray/out/qits-tray.exe` as the daemon artifact
  `qits-tray-windows-amd64` (sharing `.sbom/sbom.json`), and the MCP service as an image. All come
  from `docker/Dockerfile`.
- **`release-steps.yml`:** one step more. It writes the version, which the build reads, and the SBOM.
- **Never add a `pom.xml` or `mvnw`.** The platform starts Maven for a repository that has them.
- **No pin jar.** Up to 2026.1222.95213 a release also published
  `eu.wohlben.qits:qits-platform-access-cli-binary`, by which qits-workspace-oci pins the CLI. It has to pin
  the image `qits/qits-platform-access-mcp-service` instead: the same version, and `/work/qits` in it is the CLI.

## The pacts

`pacts/` says what the commands ask each service, and each service checks it before its release. The
Java CLI recorded them, and nothing writes them again, but for those of `qits nodes invite`,
`qits nodes resources`, `show`, `start` and `schedule add` of `qits nodes maintenance`, and `qits network-access` on a node, in one file: `internal/nodes/pact` records it with the contracts package of qits-integrations-golib. That package
alone links the native pact library, which the build has. Its README says how to get it; without it, that one
package does not build. `QITS_GOLDEN_UPDATE=true go test ./internal/nodes/pact` writes the pact again.

- **A generated command needs none:** it follows the service's spec.
- **A command written in Go needs its calls there**, or a service can break it unseen. Until a Go
  test records them, take a call out by hand when no command makes it any more. When a file is empty,
  delete it with its line in `release.yml`.
- `TestOwnPacts` checks the files. The platform needs a test of this name in a Go repository with pacts.

## Conventions

- **Plain Language everywhere**: comments, commit messages, documentation and every text the program
  prints. A comment says why, not what.
- **`docs/commands.md` lists every command**, with the reason when it is written in Go.
- **Never print or log a token**: not in an error, not in a test failure. Only `git-credential get` and
  `docker-credential get` print one, on stdout, since Git and Docker ask for it that way. Three commands
  print another secret for one person, on stdout alone: `users invite`, `users register` and `nodes invite`.
  The MCP service offers none of them.
- **An ad-hoc workspace is not trusted.** Its container gets Claude's access token, never the refresh
  token, and nothing that stands in the container reaches this machine: not its login file, and no question
  for the clipboard. The lease's spec gives the image, the environment, the user and the limits; mounts, port
  and network are in `internal/adhoc/workspace.go` alone.
- **The files of an ad-hoc workspace** (`internal/adhoc/mirror.go`, qits-5400) are hard links to the git mirror of the
  machine, in `/srv/qits/workspaces/<key>` where `<key>` is `<id>-<platform hash>` (older workspaces keep `<id>`). The
  volume `qits-adhoc-<key>-files` only names that directory; one made before is a volume of Docker's own, and keeps
  working. A container fills and deletes the directory, with `workspacefill` of qits-integrations-golib and with
  `eraseScript`. qits never opens `/srv` itself: with Docker Desktop it is not on the person's file system. qits
  deletes the files only when its own removal took the last agent of this platform's workspace, or when qits-workspaces
  says that the leader removed the workspace (`removed.go`, qits-5784, qits-5807): never for an ended lease, a missing
  agent, another platform's workspace or an error. A directory that is gone is never filled anew without
  `restore --refill`. No mirror, no workspace.
- **Only Claude Code renews Claude's login.** qits reads `~/.claude/.credentials.json` and never writes it.
  When its end is near, qits runs `claude auth status --text`, which renews in the last five minutes and asks
  no model (tried with 2.1.337 and 2.1.356; Claude's documentation does not say it).
- **Refresh and write `t.json` only under its lock**, and read it again under it. A refresh token works
  once; a spent one ends the whole session. So write the new pair before anything else. `git.json` has
  the same rules, a lock of its own, and tokens of another client.
- **Kill a `qits` only inside `session.Store.Still`.** A refresh holds SIGTERM back until the new token is
  written, but not SIGKILL. The TUI does so with a command that does not end (`runner.kill`).
- **Never replace a lock file, and open it only to lock.** They are fcntl locks: the kernel drops a
  process's lock when any descriptor of that file closes.
- **One service is outside `qits.<domain>`:** `nodes`, at exactly `nodes.<domain>`. A name below that is a
  node, and never gets the token (`TestTheTokenGoesToNoNode`).
- **`internal/platform` alone decides addresses and credentials.** Never send `X-Qits-User` or
  `X-Qits-Roles`.
- **An answer that brings nothing for 30 s is cut short** (`internal/platform/silence.go`). A call whose answer is a
  stream or a download sets `Stream` in its `platform.Request`, and has a rule of its own.
- **Text of others is untrusted**: telemetry, logs, titles, comments. It goes through `safetext`.
- **Git setup is per host**: `credential.<git host>.helper`, never `credential.helper`. A test that runs
  `git config --global` sets `GIT_CONFIG_GLOBAL`.
