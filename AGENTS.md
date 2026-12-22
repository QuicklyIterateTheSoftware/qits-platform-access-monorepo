# AGENTS.md — qits-platform-access-monorepo

## What this repository is

The `qits` command: access to the qits platform from a Linux or WSL workstation. A Quarkus
command-mode CLI with picocli, built as a GraalVM native binary. Its commands: `qits login`
(browser sign-in, session stored in `$XDG_CONFIG_HOME/qits/t.json`), `qits session-daemon` (keeps
that session fresh), `qits projects|repositories|work|ideas|pitches|release-request` (the projects service;
`work` is every work item, of every archetype; the repository reads are the githost's, qits-3387), `qits ui-builder` (the UI builder page's reads of
qits-artifacts' docs store, for the ui-builder named agent; qits-2156), `qits database diagram` (a repository's entity
diagram, generated from its compiled classes), `qits contracts coverage` (the OpenAPI operations no
golden master records), `qits orchestrator` (qits-orchestrator's processes and their runs: processes, runs, start, run;
qits-2490), `qits userflows trace` (what a repository's UI interactions set off: calls, published events
and reactions, from qits-maintenance's trace door; qits-3317), `qits users` (the idp's users: invite, register, list,
subjects, delete), `qits remembered-devices` (the signed-in person's remembered browsers at the idp: list,
revoke; qits-1944), `qits service-clients` (the idp's service clients: list; qits-2531),
`qits signing-keys` (the platform's Android signing key in qits-release: show, generate, export; epic qits-2397),
`qits toggles` (qits-toggles' declared feature toggles: list, show, set-rules; qits-2704),
`qits dns` (qits-dns' records and shadow report; qits-3268),
`qits network-access` (this workstation onto the private network through a
Docker companion and the WireGuard gateway; epic qits-1977), `qits events` (the live event
stream), `qits wait` (an agent's declared waits in qits-workspaces), `qits workspaces` (every action
of the landing app's workspace pages, on the same qits-workspaces doors), `qits targets` (execution
targets and their leases, qits-system-service's doors; epic qits-1481), `qits checkout-daemon` (a local checkout held at what a repository released, root and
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
interactive screen over all of them). The README says how each behaves.

It has **three homes**. A workstation, where a person signs in with a browser and the session lives
in a file; a workspace handed a token of its own (`QITS_TOKEN`: every agent container, a runner
node, an admin or editor workspace), which sends that token as it is to the public vhosts; and
in-platform (`QITS_PLATFORM=true`), which the MCP service sets for the commands it runs: services
are dialled at the same public vhosts of `QITS_DOMAIN`, with the caller's own bearer handed to each
command (no home dials a wire alias, qits-1436). The mode is
decided once at startup and the homes are never mixed.

## Four modules

Since 2026-09-17 this repository is a Maven reactor. The root `pom.xml` is an aggregator
(`eu.wohlben:qits`, packaging `pom`) holding the shared properties and the quarkus-bom import, the
shape qits-ci-daemon's root has, and it lists four modules, in this order:

    platform-access-cli-binary  the pin. One class, three strings, no bytes of the binary: the
                                daemons-store name, the command name (`qits`), and the version the
                                same release published the binary under, filtered in from
                                `${project.version}`. THE ONLY ARTIFACT THIS REPOSITORY DEPLOYS TO A
                                MAVEN REPOSITORY.
    platform-access-commands    the commands (`eu.wohlben.qits:qits-platform-access-commands`).
                                Everything under `access/` but `Main`, `session/`, `tui/api/` and
                                `tui/model/`, with their tests: the whole picocli tree except
                                `qits tui`. A plain jar on plain picocli — never quarkus-picocli,
                                which would make every consumer a command-mode application, and no
                                JLine. quarkus-arc is there for the annotations (the completion
                                sources are beans, the records Jackson binds carry @RegisterForReflection).
                                picocli-codegen writes the tree's native-image reflection config
                                into the jar, and a Jandex index lets Quarkus see its classes.
                                Deploys nothing (`maven.deploy.skip`); consumed in this reactor.
                                Also builds a test jar, so the MCP service's tests run against the
                                same fakes (`FakePlatform`, `FakeSocketServer`).
                                maven-model-builder (quarkus-bom's 3.9 line) is here for
                                `publish maven`'s effective models; its super pom and the model
                                classes its interpolator reflects on are declared under
                                META-INF/native-image/qits-platform-access-commands/maven-model-builder/.
    platform-access-mcp-service the MCP service (`eu.wohlben.qits:qits-platform-access-mcp-service`,
                                application `qits-platform-access-mcp-service`): the commands served
                                as MCP tools at `/mcp`. quarkus-mcp-server-http, quarkus-oidc (bearer
                                check only), health. Never quarkus-oidc-client, never quarkus-picocli.
                                Deploys nothing to Maven; the release ships it as an image. See "The
                                MCP service" below.
    platform-access-cli         the program. The sources moved from `src/` to
                                `platform-access-cli/src/` on 2026-09-17, and its published
                                coordinates (`eu.wohlben.qits:qits-platform-access-cli`) did not
                                move — they are the repository's identity. Since the commands
                                moved out, it holds `Main`, `QitsCommandLine`, `tui/` (minus api/
                                and model/), JLine, quarkus-picocli and the native profile. It
                                deploys nothing (`maven.deploy.skip`): what it produces is the
                                binary, published to the artifacts store as bytes.

**How the program finds its tree.** `AccessCli` carries no `@TopCommand` (a quarkus-picocli
annotation) and does not list `tui`. `application.properties` names it as
`quarkus.picocli.top-command`, and `QitsCommandLine` produces the `CommandLine` `Main` is handed:
quarkus-picocli's tree with `tui` put back before `help`, the order it was declared in, so `--help`
and `SKILL.md` did not change. A test that needs the binary's tree builds it the same way,
`QitsCommandLine.withTui(new CommandLine(new AccessCli()))`.

**Why a second module rather than a second pom beside one.** The release stamper walks a reactor by
`<module>` only, so a nested pom the root does not list is never version-stamped — and the pin is
worthless unless its version is the released version by construction.

**Why the pin exists at all.** qits-ci hands the `qits` CLI to every composed release step, and it
used to download whatever was latest in the daemons store at the moment the step started: a shared,
unversioned, unreviewed input to every release on the platform at once. On 2026-09-13 one bad CLI
release broke all of them, with nothing changed in any consumer's tree and no line to revert. Now
qits-ci's *pom* depends on this jar and injects the version it names — a bad CLI breaks one
repository's gate, and the fix is a revert of one line. `PlatformAccessCliBinary`'s javadoc carries
the whole reasoning; `.config/qits/ci-event-release.yml`'s last step publishes it.

`SKILL.md` stays at the repository root and did not follow the sources into the module; the test
that keeps it in step (`SkillDocumentTest`) resolves it one directory up and says why.

## The Go module

`qits` is one Go binary (epic qits-4393), built from the module at the repository root. It carries
the Java CLI, which answers every command Go does not own yet. Most Go commands come from `x-qits-action` in a
service's OpenAPI document, read by `actions.ReadActions` of qits-integrations-golib; a few are
written in Go.

    cmd/qits           the program
    cmd/onefile        packs the Java CLI for the build, and merges the SBOM
    cmd/commandindex   writes internal/index/commands.json from the live specs
    internal/index     the shipped index, a service's spec as commands, the cache and its refresh
    internal/command   the command tree, parsing, help, and the request of a command line
    internal/platform  service addresses, credentials, the companion proxy, calls, refusals
    internal/session   t.json and its refresh, shared with the Java CLI
    internal/private   0600 files and the fcntl lock (Java's ExclusiveLock)
    internal/handwritten  what a command written in Go states
    internal/answer    a service's JSON for a command written in Go: get, read, change, print
    internal/resolve   a project, repository, release request or target from what the user typed
    internal/java      unpacks the Java CLI and becomes it
    internal/update    `qits update` and the automatic update
    internal/cli       runs one command line and prints the answer: JSON, or table.go for people
    internal/mcpserver `qits mcp`: the commands as MCP tools, see "The Go MCP service"
    internal/catalog   every command this program runs, Java's too, and SKILL.md made from it
    internal/tui       `qits tui`: reads the catalog only
    internal/manual    `qits help skill` and `qits help guide`
    internal/work      `qits work`, `ideas spawn` and `pitches show`, as far as they are not generated
    internal/projects, internal/agents, internal/workspaces  the same for these groups
    internal/rest      what those four share: the payload on stdin, its schema, tables with optional columns
    internal/attach    a terminal over a WebSocket: raw mode, size, Ctrl-], reconnects
    internal/claude    `qits agents claude`: the hook and the status line of Claude Code
    internal/safetext  the width of a text in a terminal, and text without control characters

- **The hand-over:** `App.Run` gives a command to Java unless `owned` in `cmd/qits/main.go` names it,
  also when Go has it. Today that is `update`; a task that moves a command adds it there. `added` are
  the commands only Go has: `mcp`. Java writes the help of its own commands.
- **`tui`, `help skill` and `help guide` are in Go but not `owned` yet** (qits-4498, qits-4515). To
  turn them on, add these three texts to `owned`. A plain `go build` runs them now, but with Go's
  commands only.
- **The Java command tree** is `internal/catalog/java.json`, made by `CommandTreeFileTest`. A command
  Go has replaces Java's entry. The catalog leaves out a command that would not run: one that only Go
  has while neither `owned` nor `added` names it, and Java's in a build without Java.
- **The TUI names no command** (`TestNoCommandIsNamed`). A command in Go says with `Behaves` how it
  runs. The values of an option come from the command its `completes` names: the TUI runs it with the
  options both have, and takes the first column of its table. For Java, `SOURCES` in
  `CommandTreeFileTest` names that command, and the column when it is not the first.
- **The copy of the guide:** `internal/manual/workstation.md` is for people who are not signed in yet.
  When the guide changes: `qits help guide --for workstation > internal/manual/workstation.md`.
- **The Java copy** is at `~/.cache/qits/cli/<digest>/cli`, started through a link named `qits`, so
  `pgrep -x qits` finds it. Never name the file `qits*` or `java*`: Java would update it or do
  nothing in the background. Its content is checked on every start, in blocks on all cores.
- **Write nothing into a workspace's home:** `HOME` is `/workspace` there, the repository is cloned
  into it, and git refuses a folder that is not empty. So `Env.CacheFolders` puts both caches, the copy and the commands, in the
  temporary folder there.
- **The installed path** reaches Java in `QITS_CLI_INSTALLED` as `<process id>:<path>`; Java ignores
  another process's id (`Detached.installed`). Java code that names qits to another program, or
  starts it again, uses that and never `/proc/self/exe`.
- **Build with Java inside:** `go run ./cmd/onefile pack <java binary>`, then
  `go build -tags withjava ./cmd/qits`. A plain `go build` has no Java, so Go answers all it has: the
  build for tests of the generated commands.
- **Compare with Java** before a command moves to Go: see "Comparing Go with Java".
- **The index:** sign in, run `go run ./cmd/commandindex`, commit `commands.json`. The build only
  reads it. At run time a newer part from `~/.cache/qits/commands` replaces a service's shipped part.
- **Parsing is our own**, not the library's `Action.Parse`: messages and exit codes are picocli's, and
  the index holds no `Action`.
- **Output:** the answer goes to stdout, everything said about it to stderr. A pipe gets full cells
  and texts as they are. A terminal gets rows cut to its width, but never the first column, and no
  control character.
- **A command written in Go** has a package with a `handwritten.Command`: name, help, options and
  exit codes in the form of a generated command, why MCP or the TUI does not offer it (`NoMCP`,
  `NoTUI`; empty offers it), whether it only reads (`Reads`), and `Run`. Add it to `handWritten` in `cmd/qits/main.go` and to
  `docs/commands.md` with the reason. It wins over a generated command of the same name. `Run`
  prints to `call.Out`, and a `failure.Error` ends it with a message and an exit code.
- **The update** replaces the file of `/proc/self/exe`, so it must run in the installed Go file,
  never in an unpacked copy. `update.json`, the names of temporary files and the version check
  (`-V` prints only the version) are shared with the Java CLI: do not change them.
- **Raise `index.Format`** when the index's form changes, or when an unchanged spec now makes other
  commands. Otherwise old caches stay in use.
- **Claude Code's hook and status line** run inside people's sessions: no network, no error, exit 0.
  Both print byte for byte what Java printed: `QITS_JAVA_CLI=<its binary> go test -tags javacli -run Claude ./cmd/qits`.
- **Tests:** `go vet ./... && GOMAXPROCS=4 go test -p 2 ./...`. The help texts are golden files:
  `QITS_GOLDEN_UPDATE=true` writes them. After a change to the session, a message or the JSON layout,
  compare with the Java CLI, also after a change to the update: `QITS_JAVA_CLI=<its binary> go test -tags javacli ./cmd/qits`.

## Comparing Go with Java

    go run ./cmd/compare                          # every command Go has; about 40 s
    go run ./cmd/compare targets "observe rules"  # groups or commands
    go run ./cmd/compare -checkout <folder of a service> toggles  # its spec before the release

Sign in first; nothing else is needed. It builds the Go `qits` of this checkout. The Java one is what
the installed `qits` carries, or is; `-java <file>` names another. Attach the output to the task. The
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

## The Go MCP service

`qits mcp` (`internal/mcpserver`) serves the Go commands as tools. It is to replace the Java service
below, whose names, schemas and answers it keeps, and runs beside it as `mcp-next.qits.<domain>`.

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
- **Image and deployment:** the MCP image holds both services. `.config/qits/deployments.next.yml` is
  a variant, so qits-deployments sets `QITS_VARIANT=next`, and `docker/mcp-entrypoint.sh` starts Go.
- **Try it:** `QITS_DOMAIN=<domain> QITS_HTTP_ADDR=127.0.0.1:8080 go run ./cmd/qits mcp`. Test it
  with `go test -race ./internal/mcpserver`.

## The MCP service

`platform-access-mcp-service/src/main/java/eu/wohlben/qits/cli/mcp/`: three classes.

    ToolCatalog  the tools, read off the picocli tree: one per command that runs (a leaf, or a
                 runnable parent), named by its path joined with `_`. A command is NOT a tool when
                 the nearest `@TuiCommand(interaction)` from it upwards is BROWSER, STREAMING,
                 TERMINAL, CI_ONLY or LOCAL; those are listed, with their reason, in the server's
                 `instructions`. A flag that would attach to a terminal (`--attach`) cannot be
                 left out of a schema, so the command refuses it there (`CliContext.inMcpService`).
                 The schema is the command's options (inherited ones included) and
                 positionals, minus help/version and every `*-url` option (a caller-chosen address
                 would receive the caller's bearer), plus `payload` on `input = PAYLOAD` commands.
                 `--output` defaults to `json` where the command offers it.
    ToolRunner   one call: a fresh CommandLine, argv built from the arguments (never a shell), the
                 payload as stdin, buffered stdout/stderr, a CliContext on every PlatformCommand
                 with the caller's bearer (`RequestCredential`) and a fixed environment
                 (`QITS_PLATFORM=true`, `QITS_ENV`, the `QITS_<APP>_URL` overrides the service was
                 configured with, nothing else). One call adds `QITS_AGENT_ID` from the `agent`
                 claim of the caller's token, so `qits wait` finds the calling agent (qits-1213).
                 Exit 0 is the stdout (and stderr, when it says something); anything else is
                 `isError` with stderr, `exit <n>` and stdout.
    McpTools     registers the catalog with `ToolManager` under the server `qits`, runs each call on
                 a worker thread (the commands block), and answers `instructions`. It sets
                 `QITS_MCP_SERVICE` first, so `CliContext.system()` throws in this process.

A new command or option on the CLI is a tool or a schema property with no change here.
`McpToolCatalogTest` walks the real tree and fails when that stops being true; `McpServiceTest`
proves the 401 without a bearer, `tools/list`, the instructions and a call carrying the caller's
bearer; `McpWireJsonTest` reads a `tools/call` answer as bytes and fails on any `null` member
(`"_meta":null`, `"annotations":null`, `"structuredContent":null`), which MCP clients reject;
`BearerIssuerTest` proves the tenant pins the issuer the idp publishes (below). A plain `mvn verify`
runs all four; none needs docker or a real idp (the bearer tests sign with a key under
`src/test/resources`).

**The bearer check pins the idp's published issuer** (qits-708). The tenant runs with discovery on
and no issuer key at all: it reads `<auth-server-url>/.well-known/openid-configuration` and checks
every bearer's `iss` against the `issuer` that document publishes (`https://idp.qits.<domain>`),
besides the signature (keys from its `jwks_uri`, fetched when a bearer first needs one), `exp` and
the audience `qits-platform`. Never add `quarkus.oidc.token.issuer`: the issuer is not
configuration (qits-730), and `ClientCallsGuardTest.theMcpTenantsReadsArePacted` refuses one. The
two reads are rows of the idp's contract (`IdpContract`, framework rows triggered by `StartupEvent`
from `qits-platform-access-mcp-service`, the issuer bound by value), because this repository has
one pacticipant and the service is part of it. `BearerIssuerTest` runs the shipped tenant against
`IssuerIdp`, a discovery document and a JWKS in the test's process: a correctly signed token with
another `iss` is a 401. There is no `connection-delay`: one read at boot, and an idp that does not
answer is a WARN and a retry on the first bearer, so readiness never waits on the idp.

**The native runner has tests of its own**, because one failure exists only there (qits-1226):
Vert.x's JSON codec, which writes every tool result, may be initialised at native-image build time
with a bare ObjectMapper instead of the one carrying the MCP extension's NON_NULL mixins, and then
every result carries those nulls. Whether a build does it is not deterministic. `McpTools` resets
the codec at startup (`QuarkusJacksonJsonCodec.reset()`, a Quarkus-internal class: re-check it on a
Quarkus upgrade), and `McpWireJsonIT` — `McpWireJsonTest` as a `@QuarkusIntegrationTest` — holds it
against the runner. Failsafe is bound in the service pom's `native` profile only, so a plain `verify`
never looks for a runner; `./mvnw verify -Dnative -pl platform-access-mcp-service -am` builds one and
runs it, `-Dnative.image.path=<runner>` with the goals `test-compile failsafe:integration-test
failsafe:verify` tests any runner without compiling, and docker/Dockerfile's `service-it` stage does
exactly that to the runner the image ships, so a red IT fails the release request.

## Layout

The commands' sources, under `platform-access-commands/src/main/java/eu/wohlben/qits/cli/access/`
(`Main` and `QitsCommandLine`, in the same package, are in `platform-access-cli`):

    idp/       the idp's /token endpoint and which idp to use
    session/   the session file, its atomic write, the two locks, and the one refresh (SessionRefresh)
    login/     qits login: PKCE, the pasted code, the browser opener
    daemon/    qits session-daemon: the refresh loop, the sleeper seam, the stop signals, and whether
               one runs (DaemonProbe, which takes session-daemon.lock for an instant)
    platform/  what every platform command shares: the context, the token (with inline refresh),
               the HTTP client and its error messages, which address a service has (PlatformUrls),
               the aligned table (Table), and the --since/--until/--limit window both query
               commands share (QueryWindow, a picocli mixin)
    projects/  qits projects, repositories, work, ideas, pitches and release-request. `qits work` is one group for
               every archetype (WorkCommand; WorkEntities holds the transition's full-state merge
               and the tables). Its writes take a JSON payload on stdin and, with none, print the
               usage and the schema the service serves per archetype and door (entity doors) or
               its OpenAPI document (comment doors), through WorkPayload; the CLI keeps no copy of
               a schema and no route per archetype. `repositories remote-login` (RemoteLoginCommand,
               qits-1268) attaches to WS /githost/api/repositories/{id}/remote-login through
               terminal/'s TerminalAttach; without --repository it is the list's
               wrapper.repositoryId, as the page's Backups panel picks it, and a clean close is
               followed by the panel's project-wide backup-sync and one re-read 3 s later
               The repository reads (the list, --all, every lookup of --repository, branches,
               commits, commit-changes, commit-diff, commit-subjects, and remote-login's re-read of
               the backups, qits-3753) go to the githost through ProjectsApi#githost
               (githost/GithostApi, qits-3387), addressed by githost/GithostOption (--githost-url,
               QITS_GITHOST_URL). So are the writes (create, delete, reconcile, the backup-sync, the
               remote-login socket, backup reset; qits-3841), since qits-projects-goservice stopped
               serving them
               `repositories backup reset` (RepositoriesCommand.BackupCommand, qits-1885) is POST
               /githost/api/repositories/{id}/backup-reset with {reason}: a person's or the
               project's desk's door, which words its own 403, so it posts with no role hint
               `qits ideas` (IdeasCommand, epic qits-888) is a project's ideas on /projects/api/ideas, the
               same shape: --entity is the idea's id, the writes' schemas come from the OpenAPI
               document through WorkPayload, and `spawn` files work through createWork with the
               idea's project, title, description and inspiredBy filled in
               `qits ideas` (IdeasCommand, epic qits-888) is a project's ideas on /projects/api/ideas, the
               same shape: --entity is the idea's id, the writes' schemas come from the OpenAPI
               document through WorkPayload, and `spawn` files work through createWork with the
               idea's project, title, description and inspiredBy filled in
               `qits pitches` (PitchesCommand, qits-2155) is a named agent's mock snapshots on
               /projects/api/pitches, the same shape with --pitch; create and add-version are a
               named agent's doors, which word their own 403, so they post with no role hint.
               `show --number <n|latest>` prints that version's HTML alone (not --version: the
               MCP catalog refuses a property of that name, and the help mixin owns it)
               `projects agent-sessions` (qits-3038, qits-4214) is the project desk daemon's session lineage,
               qits-workspace-daemon's listAgentSessions, reached as the landing app reaches it: through
               qits-projects' container proxy, /projects/container/{projectId}/…, on qits-projects'
               origin (ProjectsDaemonApi). Its row is in WorkspaceDaemonContract
               (pacts/…_qits-workspace-daemon.json), sending the state's apiToken as its bearer, which
               is what the proxy presents to the daemon
               What an item needs (epic qits-1899) is its `needs`, written whole by create and
               update; the NEEDS column and the details' needs lines read the work reads' `needs`
               and `unmetNeeds` (WorkEntities.needs, needsCell, needLine). Campaigns, their members
               and progress, milestones and dependsOn are gone (qits-1905). The word is "needs",
               never "waiting": that is an agent's wait
    report/    Release reports (`qits release-request report`). The framework (ReportKind, ReportParser,
               StepContext, Highlight, TestCaseLocator, ChangedLines), the one registry of kinds
               and parsers (ReportKinds: a new kind is one entry there plus its class), the
               test-results kind (TestResultsKind over SurefireXmlParser, FailsafeXmlParser and
               VitestJunitParser, all JUnit XML read with StAX), the coverage kind (CoverageKind
               over JacocoExecParser, org.jacoco.core pinned to the archetypes' agent version, and
               IstanbulJsonParser; diff coverage from GitChangedLines), the contracts kind in contracts/
               (ContractsReportKind over PactFileParser, PactJvmVerificationReportParser and
               GoldenMasterIndexParser; ContractChanges, the identity rules the ui-components view
               shares through the fixtures under report/contracts/diff/. A pact made on a service's
               behalf by a library carries a `via` (PactEntry.Via: repository, artifact, version),
               read off the pact's `qits-via` comment reference; it is part of a pact's identity
               (ContractChanges.Pair's `via`), so a direct pact and a library's pact for the same
               consumer and provider are two pacts, never merged, and a highlight that names such a
               pair shows the library and its version), the entity-changes kind
               (EntityChangesReportKind, fed by no parser: step 0's generated docs/database/*.md
               against the same files at the baseline's tag, parsed back with the database/
               package's MermaidEntityDiagramFormat), the screenshots kind in screenshots/
               (ScreenshotsReportKind, fed by no parser: the committed baseline images at HEAD and
               at the baseline's tag as `git ls-tree` path -> blob maps, never bytes; a tracked
               blob-store reference .baselines/<p>.ref (qits-3013, publish/Baselines' format) counts
               as the image at <p>, its sha256:<hex> as the blob, an image against a reference
               compared by sha-256 through one streamed `git cat-file --batch`; where they
               live is a ScreenshotConvention, one per storage convention, listed in
               ScreenshotConventions; VitestBrowserScreenshots is the one today), BaselineTag (the
               one shallow fetch of the baseline's tag, for every kind that reads the baseline's
               files: list and read; screenshots peels its ref), Git (public for the subpackages'
               kinds), and
               the commands: submit (CI-step
               only: the publish chain's bearer through PublishCredential.forCiStep, qits-ci at
               Store.publicOrigin("ci"), its own 120 s deadline) and show. Payload records carry
               @RegisterForReflection all the way down; Jackson writes and reads them back
               (ReportJson). The server never learns what a kind means.
    database/  qits database diagram: the entity diagram under docs/database/ (epic qits-760).
               EntityModelSource (one per language/ORM, listed in EntityModelSources) gives UnitModels
               of TableModel/ColumnModel/RelationModel; EntityDiagramFormat renders and parses them
               (MermaidEntityDiagramFormat, which the entity-changes report kind parses back).
               JpaEntityModelSource is the jpa one: JpaInputs (the reactor's target/classes indexed
               with Jandex, the classpath files' jars listed and indexed lazily), JpaUnits (the units
               the reactor's own config declares) and JpaMapping (the mapping, Hibernate's naming).
               JpaMappingConformanceTest holds JpaMapping against Hibernate's Metadata over the
               fixtures under database/fixtures; Hibernate is a test dependency only. The golden
               files are rewritten with -Dgolden.update=true, as the pact file is.
    contracts/ qits contracts coverage (qits-1940): the operations of a service's docs/openapi.yml
               (OpenApiDocument, YAML or JSON read as a tree) that golden-masters/index.json records no
               call for (GoldenMasterMatch; the index read by report/contracts/GoldenMasterIndexParser
               .operations). CI-step only; its --out TSV feeds the golden-master-coverage report kind
               (report/GoldenMasterCoverageReportKind). The test package of the same name is the
               consumer pacts' harness, a different thing
    events/    qits events: the SSE parser and the reconnecting stream; `query` under it pages the
               events log over a window (EventsQueryCommand)
    checkout/  qits checkout-daemon: the Git side of one checkout (Checkout) and the reconcile-and-
               watch loop over ReleaseRequestStateChanged to FINALIZED (ReleaseWatcher; never
               SCMRelease, qits-1470), a sibling of events/EventStream that shares its SSE parser
               qits checkout sync (CheckoutCommand, CheckoutSyncCommand; Sync, qits-2043): a
               workstation clone of a wrapper fast-forwarded on each repository's own main, pure git,
               Interaction.LOCAL. Submodules is what both read alike: tracked changes, the declared
               and initialised submodules, a gitlink
    observe/   qits observe: the --filter grammar, the reconnecting WebSocket stream, the line form,
               and SafeText (terminal control characters out of every streamed value); `query`
               under it asks the records search with the same filters (ObserveQueryCommand)
    egress/    qits egress: grants list (qits-deployments' declared egress routes) and forward
               (EgressForward, qits-2655): a local listener whose every TCP connection is a byte
               pipe over a WebSocket of its own to qits-egress's /egress/api/forward, with the
               command's bearer, CompanionProxy (the companion on a workstation only, never
               HTTPS_PROXY; qits-2745), binary frames and request(1) back-pressure;
               Interaction.STREAMING, so the MCP service does not serve it
    waits/     qits wait: the --when grammar (WhenGrammar, a copy of qits-eventstream-javalib's
               selection grammar and limits, producing its wire JSON; keep the two in step), the
               --timeout reader, the presets and list/cancel on qits-workspaces' agent waits. A third
               holder (epic qits-2520): with no --agent, --desk or variable, a project's long-running
               agent on /workspaces/api/project-agent/waits, each declaration held for --work, else the
               preset's item (wait work, wait branch on ticket/<id> or epic/<id>). Its rows are
               WaitsContract's, sent with the state's own bearer. wait branch and wait
               release-request (qits-3651) compose no selection: they send {branch, repository?,
               until} or {releaseRequest} and the door composes the wait, the same one the MCP
               tools and the platform's membership wait declare (WaitCommand.declarePreset); a
               branch wait leaves `work` to the door. Their rows are the qits-workspaces golden
               masters' `… declaring a wait on a … release request` and `… on a (live) branch …`
    workspaces/ qits workspaces: the landing app's workspace pages, one command per action (qits-1261).
               WorkspacesApi is every door, with the method, path, query and body the page sends;
               the daemon's doors go through the container proxy, /workspaces/container/{slot}/…;
               Doors is who may call each kind of door, in the help's words. Pact parity with the
               landing app (qits-2465) is not a local test: `.config/qits/release.yml`'s
               `contracts.mirror` names qits-landing-app as this repository's mirror
               counterpart, and since qits-3721 drift is reported, not refused (`qits parity`,
               `qits release-request parity`; projects/ParityCommand). Register runner and rotate token are
               left out: they answer a one-time token. `attach` is the Terminal tab, on terminal/'s
               TerminalAttach; `--attach` on `workspaces agents sign-in open` does the same for the
               sign-in terminal.
               `qits agents`' verbs live here too (epic qits-1667), because WorkspacesApi does:
               AgentCommands (the verbs, listed by agents/AgentsCommand), AgentRef (an agent's id or
               --work, the one ACTIVE agent on the item; none or several is exit 1), AgentOptions
               (each verb's -o and service URLs, a mixin, so `qits agents claude` carries none),
               WorkspacesAccess (what both trees take from their options) and AgentViews (the
               agents table, the draft, the chat, file and detection printing, shared with `qits
               workspaces show`, which prints a slot's agents the same way). The deprecated aliases
               of epic qits-1667 (`qits workspaces agents list|discard|prompt|draft|chat|terminate|
               harness|files`) lived for one release and are gone (qits-1749); `workspaces agents`
               keeps only sign-in, plugins and refine, the container's harness install. chat, attach
               and files go through the agent proxy, /workspaces/agent/{id}/…, never the container
               proxy, so no verb takes the slot
    terminal/  attaching this terminal to a remote one over a WebSocket, shared by `workspaces
               attach` and `repositories remote-login`: TerminalAttach is the reconnecting socket
               with the landing app's frames and backoff (what is attached to is only a label in
               its log lines, TerminalAttach.Subject; ended() tells a clean close from a detach);
               LocalTerminal is the caller's terminal, SttyTerminal the real one (stty on /dev/tty,
               SIGWINCH through sun.misc.Signal plus a size poll; no JLine here), READ_ONLY the
               answer when stdin is no terminal
    targets/   qits targets: execution targets and their leases, qits-system-service's /system/api
               (epic qits-1481, ticket qits-1530). TargetsApi is every door; the command group is
               modelled on workspaces/'s WorkspaceRunnersCommand. `create` and `rotate-token`
               (qits-1574) answer a one-time registration token inside an install line: they print
               the line alone on stdout, once, and are Interaction.LOCAL, as `users invite` is.
               `sign-in` runs a harness's sign-in on the target through the sign-ins doors and
               polls until PRESENT or --timeout passes; without --target it lists the targets not
               PRESENT for the harness, each with its sign-in command, and starts nothing (qits-2905).
               Its rows are SystemContract's (qits-2942), each running the command in-process with
               the recorded target id; the sign-in loop's own doors are rows of TargetsApi, since no
               recorded state holds both a target to sign in and its sign-in. The logs doors bind
               their status only (text/plain), and recalculate waits as pending until a pinned
               qits-system-golden-masters records `a target sized by its memory`.
               `work-volumes list|purge` (TargetWorkVolumesCommand, qits-3212) are the operator's
               listWorkVolumes and purgeWorkVolumeAsOperator; list names each target from listTargets
               after its own read, so its row runs TargetsApi.workVolumes and the command's table rows
               rather than the command. Both rows use `an unused workspace work volume`
               `docker df` (TargetDockerCommand.DfCommand, qits-3677) is targetDiskUsage in `a connected
               target with a lease container`; TargetsApi.diskUsage gives that one GET 150 s
               (PlatformClient.get(uri, timeout)), because the service waits up to 135 s on the runner.
               `docker volumes`' OWNED BY reads each row's ownedBy (label|mirror); `docker ps` has no such
               column, because the recorded listTargetContainers rows carry no ownedBy
               `docker volumes --size` adds targetVolumeSizes (TargetsApi.volumeSizes, 150 s too); the
               command makes two calls and the mock answers one, so its row runs TargetsApi.volumeSizes
               and VolumesCommand's join (sizesByName, humanSize) rather than the command. A failed
               sizes read falls back to the plain listing with a line on stderr
               `docker gc images|volumes|build-cache` (TargetDockerCommand.GcCommand, qits-4262) are
               gcTargetImages, gcTargetVolumes and gcTargetBuildCache, given 620 s (TargetsApi.GC_TIMEOUT,
               PlatformClient.post(uri, body, timeout)); a DRY RUN unless --no-dry-run: `--dry-run` is a
               negatable `Boolean`, null meaning dry run, because picocli's `defaultValue = "true"` on a
               negatable boolean made `--no-dry-run` send true. `update --host-cleanup` and list's and show's
               hostCleanup have rows pending the same way (states `a target cleaning its whole node`, `a target
               cleaning only its own resources`), so the committed pact lacks them until the pin moves
               `maintenance start|end` and `maintenance schedule add|list|remove` (TargetMaintenanceCommand,
               qits-3705) are setTargetMaintenance, clearTargetMaintenance and the three schedule doors;
               the same class renders list's MAINTENANCE column and show's maintenance rows. `start`
               sends no `leases` unless --end-leases (END), so its row binds the recorded DRAIN body with
               `sendsWithout("leases")`. Their rows, and list's and show's in the new states, wait as
               pending: the states are recorded only in qits-system-goservice-golden-masters (from
               2026.1217.175428), not in the pinned qits-system-golden-masters of the retired Java service.
               Checked by hand against that jar: every SystemContract row, the new ones included, passes
               on it; only the committed pact file differs. Moving the contract onto it is a rename of the
               pact's provider as well (qits-3560 did the same for artifacts), with landing's parity
               exclusions moved along with it
    git/       qits git-login and git-credential: the loopback callback, git.json, Git's helper
               protocol, the per-host Git setup
    registry/  qits registry-login and docker-credential: the npm and Maven blocks (ManagedBlocks,
               RegistryLogins, registries.json as RegistryState), the redacted --dry-run diff
               (UnifiedDiff), the Docker config's credHelpers entry (DockerConfig, written in
               docker's own tab layout), the docker-credential-qits script beside the binary
               (DockerShim; install.sh writes the same), Docker's helper protocol
               (DockerCredentialCommand, qits-2082), and --install-daemon's systemd user unit
               (SessionDaemonUnit, systemctl behind a runner seam; qits-2108)
    artifacts/ qits artifacts: the group, with publish and baselines (both in publish/ below) and fetch. `fetch
               deployed-pacts` (qits-1765, Interaction.LOCAL: it writes files) asks qits-maintenance's
               MaintenanceApi.deployedPacts which pact package each deployed consumer version was
               built against and unpacks each jar's pacts/*_<provider>.json through PactJars (the
               hosted maven repository over PlatformClient, the command's own credential). Its rows:
               listDeployedPacts in MaintenanceContract, pending until a pinned
               qits-maintenance-golden-masters records `a provider whose deployed consumers publish
               pacts`; the jar GET in ArtifactsContract (FetchRows)
    uibuilder/ qits ui-builder routes|freeze|golden-masters|entities (qits-2156): the landing app's UI
               builder reads, for the ui-builder named agent. DocsStore is the client (the docs store's
               listDocsSites, listDocsVersions and getDocsFile, a site's `/` and `@` literal on the wire,
               the rest percent-encoded as the page's literalDocsUrl does); Bundles finds a repository's
               @routes/ site and a provider's @contracts/ site from the versions' git.repository.name, as
               the page does. Its rows are ArtifactsContract's (UiBuilderRows). `freeze --html`'s read is
               bound to the manifest's path: the only recorded freeze path holds `[slug]`, which the
               recorded request names literally while the store needs it encoded. The version option is
               --bundle-version, for the reason pitches' --number is not --version
    changelog/ qits changelog bump-message, and the two grammars a changelog shares with its
               readers: CommitSubjects (the ids a `type(qits-9, qits-10):` subject names, and their
               order) and AssociatedTickets (the changelog's last line, written and read back).
               The changelog itself is written by `publish changelog` (publish/Changelog,
               ChangelogCommand).
    publish/   qits artifacts publish: the qits-publish client, folded in from the retired
               qits-artifacts-cli. Store, Publisher, Npm, DockerfileSbom, Http, Json, Sha256,
               VersionOrder, Env, Console, CliException and ExitCode were that repository's
               classes, kept as they were; the picocli commands and PublishArgs (the
               argument-grammar checks Args used to do) are new. Touches no session file — see
               Conventions.
               Since epic qits-620 it also owns maven and npm publishing: ContentHash (the
               `v1:sha256:` value; HashManifest, SbomCanonical, CanonicalJson, pinned by
               ContentHashGoldenTest's fixtures F1-F5: a rule change is `v2`, never an edit of a
               fixture), Decision (the if-changed flow over the store's content-hash reads,
               ContentHashes; for maven and npm it skips only onto a newest version the store's
               release origins, ReleaseOrigins, record as QITS_CI_REPO_NAME's own: qits-3746),
               MavenPublisher (flatten + bundle + link over maven-model-builder's
               effective models, MavenReactor), NpmPublisher (the tarball and publish document),
               ContractPackager and ContractDocs, and Archives (the deterministic jar and tar.gz).
               It also holds `qits artifacts baselines push|pull` (qits-3013), a sibling of `publish`
               under `qits artifacts`, here because it speaks the same wire: BaselinesCommand and its
               two leaves, Baselines (the walk, the globs, the one-line reference format, the
               mirrored refs tree, eight-at-a-time parallelism) and BaselineStore (the blob store's
               HEAD, POST and GET; the metadata keys git.repository.name and qits.path are its
               constants). Its rows in ArtifactsContract (headBlob, uploadBlob, getBlob) are pending
               until qits-artifacts names and records those doors. push presents the publish chain
               with one token reused for a minute (PublishCredential.reusedFor); pull presents the
               caller's own credential (AbstractPublishCommand.httpAsCaller), the one exception to
               "never touches the session" below, because it runs in workspaces and on workstations.
    deployments/ qits deployments settings list|set|delete|preview, on qits-deployments' settings doors
               (DeploymentsApi; epic qits-765). Its rows are DeploymentsContract. qits deployments requests approve
               (RequestsCommand, qits-2268) is approveDeploymentRequest in `a deployment request held for
               approval`, pending until a pinned qits-deployments-golden-masters records that state; decline
               (qits-2271) is declineDeploymentRequest in `a deployment request held for decline`, pending until
               the pin reaches 2026.1116.213739 (published). A decline is final: nothing un-declines it, and the
               request's release request ends WITHDRAWN. qits deployments rollback (RollbackCommand, qits-2779)
               is rollbackApplication in `an application serving with a rollback version` (params
               applicationId and version), pending until a pinned qits-deployments-golden-masters records it;
               the leaf has its own --version, so it declares -h/--help instead of mixinStandardHelpOptions.
               qits deployments redeploy (RedeployCommand, qits-3185) is listApplications and
               redeployApplication in `an application running in an environment` (param applicationId),
               live since the pin reached qits-deployments-golden-masters 2026.1207.31644
               qits deployments retire (RetireCommand, qits-3261) is listApplications and retireApplication
               in the same state, live at the pin 2026.1207.132712; the door takes no body, so no --reason
               qits deployments decommission and decommissions (DecommissionCommand, DecommissionsCommand,
               qits-3529) are listApplications in `an application running in an environment`,
               decommissionApplication in `an application whose only deployment failed` (recorded body {},
               so the row sends no --repository), and listDecommissions in `an application decommissioned
               with its artifacts purged`, live at the pin 2026.1208.124713
               qits deployments resolver-drift (ResolverDriftCommand, qits-3256) is getResolverDrift in `a
               private service whose resolvers drift`, recorded since the pin reached 2026.1207.71513
               qits deployments resolver-drift align (ResolverDriftCommand.AlignCommand, qits-3508) is
               alignResolvers (202) in the same state, recorded at the pin 2026.1209.145045
               qits deployments applications and list (ApplicationsCommand, DeploymentsListCommand,
               qits-3659) are listApplications in `an application running in an environment` and
               listDeployments in `an application deployed in an environment`: two of the five list reads
               of the landing app's Components page, whose other three are `qits targets swarm-services`
               (TargetSwarmServicesCommand, listSwarmServices in `a single-node swarm` and `a swarm running
               no services`), `qits maintenance artifacts` (ArtifactsCommand, listArtifacts in `released
               artifacts, some behind` and `no released artifacts`) and `qits repositories loc`
               (RepositoryLocCommand, listLoc in `a repository with counted lines` and `a repository not
               counted yet`, its names from listRepositoryRecords)
    userflows/ qits userflows trace (qits-3317, epic qits-3178): qits-maintenance's trace door
               through MaintenanceApi.userflowTraces, printed as one indented tree per UI
               interaction (UserflowsCommand.printTraces). Its row is listUserflowTraces in
               MaintenanceContract, state `a consumer whose ui interaction reaches two providers and
               an event`, recorded from qits-maintenance-golden-masters 2026.1207.134310. Its help
               names no other command group: the TUI's search matches descriptions
    orchestrator/ qits orchestrator processes|runs|start|run (qits-2490), on qits-orchestrator's
               /orchestrator/api (OrchestratorApi): listProcesses, listProcessRuns, startProcessRun,
               getProcessRun (?bodies=false unless --bodies) and getProcessRunStep, exactly
               the five the landing app's Orchestrator pages call, so qits-ci's pact parity needs no
               exclusion for the provider. Its rows are OrchestratorContract
    agentmcp/  qits agent-mcp credentials list|set|delete, on qits-projects' agent MCP catalog
               (AgentMcpApi; epic qits-765). Its rows belong to ProjectsContract (AgentMcpContract)
    remembered/ qits remembered-devices list and revoke (qits-1944), on the idp's
               /idp/api/remembered-devices doors (IdpRememberedDevicesApi), addressed as users/
               addresses the idp. A person's doors: the idp admits a CLI bearer
               (credential_type=cli) or a browser session and 403s every other bearer; the
               list's GET carries no role hint (get(uri, false)), since an agent is refused a read.
               Its rows (IdpRememberedDevicesContract, part of idp/IdpContract) send
               `Authorization: {authorization}` in `a remembered device`, pending until a pinned
               qits-idp-golden-masters records that state with a CLI bearer as its authorization
               param.
    networkaccess/ qits network-access up|down|status (epic qits-1977, Interaction.LOCAL, workstation
               only): Docker (the docker CLI as a subprocess, looked up on the command's own PATH so
               a test puts a recording fake first), NetworkAccessApi (getCompanion, getPeer,
               createPeer, getPeerTunnel, revokePeer; through CompanionProxy like every call, since
               qits-network-access is private (qits-2740), so `up` and `down --revoke` make every
               call before the old companion goes, and a call nothing answers adds
               NetworkAccessApi.UNREACHED to its cause),
               CompanionHealth (the loopback /healthz probe, NOT_A_CLIENT) and AccessState
               (access.json). delete-edge (qits-3259) is DELETE /private-edges/{application}, which clears
               a stale tunnel endpoint row: a write that runs in every home (Interaction.PLAIN); its row is
               live since the pin reached 2026.1207.60848. The companion is published on 127.0.0.1:47813 only, and
               NetworkAccessCommandsTest holds that exact -p argument. platform/CompanionProxy is
               the ProxySelector every HttpClient here is built with; see the README
               UpCommand.connect takes an Enrollment (how the companion's key becomes a peer), so `up`
               and `status` (createPeer/claim with the bearer) and `qits onboarding` (the redeem) share
               everything else; access.json records the edge's domain, which CompanionProxy takes as
               the platform suffix while no session exists (right after a join, for `qits login`)
    onboarding/ qits onboarding (qits-4233, epic qits-2749). Bare (Interaction.LOCAL): the join,
               OnboardingPublicApi's anonymous POST <public base>/redeem with client qits-cli, then
               NetworkAccessCommand.join, which checks Docker, the companion and its image, and makes
               the key BEFORE the single-use token is spent. GET /companion is private, so before a join
               the image is networkaccess/PublicCompanion's: qits-artifacts' anonymous
               /artifacts/public/companion/latest.json and /latest on the public host, downloaded,
               held to sha256 and size, docker-loaded (--companion-image overrides). tokens mint (LOCAL: prints the
               token), tokens list|revoke and audit (PLAIN, MCP tools) on OnboardingApi with the bearer.
               OnboardingContract's redeem rows add `client` to the recorded body (CliRow.sendsWith):
               the pinned golden masters record the client only for the qits app
    offboarding/ qits offboarding (epic qits-2749, Interaction.LOCAL, workstation only): the counterpart of
               onboarding. network-access down --revoke's own halves (NetworkAccessCommand.revokePeer, then
               removeCompanion; a refused revoke removes nothing unless --force), then the sign-in:
               registry/RegistryLogout (the session daemon's user service disabled, the blocks out of the
               files registries.json names, the Docker credHelpers entry, registries.json), git.json and
               t.json under their write locks. No idp revocation door exists, so the session ends by
               deletion. --yes, else a typed yes on a terminal (OffboardingCommand.TERMINAL is the seam)
    toggles/   qits toggles list, show and set-rules (qits-2704, epic qits-2542): the landing app's
               Toggles section's three doors (TogglesApi: getToggles, getToggle, putToggleRules),
               so qits-ci's contracts.mirror parity with qits-landing-app holds. set-rules reads its
               body through projects/WorkPayload and sends it unchanged. TogglesContract's rows are
               recorded in qits-toggles-golden-masters (first pin set by hand, then bumped), the
               refusals (400, 403, 404, 409) included; a rule's userSubjects and afterInstant are not
               bound, because each is null on the rules of the other kinds and qits-pact-consumer
               cannot express that yet
    dns/       qits dns records and shadow (qits-3268, epic qits-3256), on qits-dns' /dns/api (DnsApi:
               listRecords, getShadow). `shadow --check` exits 3 when a zone change carries no
               `expected`. The override of a private name's target (`targets set|delete`) is gone
               (qits-3261): with the edges retired every private name answers its service. DnsContract's
               rows are one qits-dns-golden-masters state (first pin set by hand); a record's environment,
               application and zone answer, and a change's expected, are null or absent in some elements,
               so no row binds them
    certificate/ qits certificate issue and keep (qits-2761, epic qits-2626): this workload's client
               certificate from qits-certificates' POST /certificates/api/workload-certificates
               (CertificatesApi), for the principal of the caller's own bearer. WorkloadKey makes the
               EC P-256 key per issue and DER-encodes the CSR by hand (no Bouncy Castle in the binary;
               the tests' CA uses it); CertificateKeeper writes key.pem first, then cert.pem and
               chain.pem through session/PrivateFiles (0700, 0600, rename), renews at 2/3 of the life
               with 10% jitter, backs off 30 s to 10 min and stops with exit 1 on a 400/401/403. Both
               commands are Interaction.LOCAL: the files are the caller's. CertificatesContract's rows
               are qits-certificates-golden-masters' three workload states (first pin set by hand)
    serviceclients/ qits service-clients list (qits-2531), on the idp's GET /idp/api/service-clients
               (IdpServiceClientsApi), addressed as users/ addresses the idp. Its row
               (IdpServiceClientsContract, part of idp/IdpContract) sends `Authorization:
               {authorization}` in `a database service client, read by an admin signed in to the
               CLI`, pending until a pinned qits-idp-golden-masters records that state.
    users/     qits users invite, register, list and delete, on the idp's user doors (IdpUsersApi).
               register sends no bearer: the register token is the credential, and the person has
               no session yet. The idp's address is the session's, the public vhost inside
               (PlatformEndpoints), or, for register with no session, IdpUrl's default
               subjects (qits-2725) is GET /idp/api/user-subjects, each user's subject id and name,
               the ids a toggle's USER rule names; qits:admin or the delivery desk. The mirror of
               the landing Toggles editor's person picker, so contracts.mirror parity holds. Its
               two rows (`an admin signed in to the CLI`, `a person without the admin role signed in
               to the CLI`) are pending until a pinned qits-idp-golden-masters records them
    agents/    qits agents: the group (AgentsCommand), whose verbs are workspaces/AgentCommands; only
               its `claude` group is Interaction.LOCAL.
               Caller identity (`qits work list --assigned-to-me`, `--unassigned` without --project,
               and `qits worktree take`) uses WorkspacesApi#me (`GET /workspaces/api/agents/me`,
               qits-4213), verified in WorkspacesContract.
               qits agents claude: what Claude Code runs. hook work-links (WorkLinks, the id matching;
               LinkProjects, the slug cache, refreshed by the same command's hidden --refresh started
               detached). The hook path never waits for the network and never fails: errors print nothing
               and exit 0
               statusline work-items (TranscriptIds, the transcript's tail; WorkStates, the per-id state
               cache, refreshed by a detached --refresh <ids>; StatusMarker, a copy of qits-coding-agents'
               session-name palette). Detached starts either refresh, and the background update
    update/    qits update and the automatic update (qits-1262). QitsVersion is the built-in version
               (`${project.version}` filtered into qits-version.properties, which
               META-INF/native-image/qits-platform-access-commands/version/ names for the native
               image) and `-V`'s provider, handed to every command by QitsVersion.provideTo;
               SelfUpdate the one check-download-verify-rename, with the store (Releases,
               ArtifactsReleases), the binary's path and the `-V` probe as seams; AutoUpdate what
               Main runs before every command: workstation only, QITS_AUTO_UPDATE, the hourly gate in
               update.json (UpdateState), the commands that never start a check, and the detached
               `qits update --background` (agents/Detached). Ordering is publish/VersionOrder
    githost/   GithostApi: qits-githost-goservice's repository reads (/githost/api), the one
               client the repository commands, the TUI and qits worktree read repositories with
               (qits-3387); GithostOption is the --githost-url mixin. It also holds the repository
               writes (archive, unarchive, create, delete, reconcile, backup sync and reset) and the
               remote-login socket (qits-3841)
    help/      qits help skill (hidden): the commands' help arranged as SKILL.md
    complete/  the five platform sources behind the TUI's dropdowns (projects, repositories,
               release requests, release steps, versions), over the credential the commands use

Two packages sit outside `access/`, because neither is about one command:

    ../tui/      `qits tui`: the screen over the whole command tree. api/ is its contract
                 (@TuiCommand, CompletionSource, @Completes), model/ the tree read from
                 CommandSpec, screen/ the lines, run/ the fork and the history, complete/ the
                 resolution and caching of sources. TuiApp is all of the behaviour, with no
                 terminal in it. api/ and model/ are in platform-access-commands, beside the
                 commands that use them; the rest, and JLine, are in platform-access-cli.
    ../session/  which of the CLI's three homes this is (Mode), where the services are in it
                 (PlatformEndpoints), the workspace's token (TokenCredential), a caller's bearer
                 handed in by the MCP service (RequestCredential), what a call is made with any
                 way (Credential), and BrowserGuard.

## Conventions

- **Plain Language everywhere**: comments, commit messages, documentation and every string the
  program prints. A comment says why, not what.
- **The help texts are the one source of SKILL.md.** A command's `description`, `footer` (examples
  are the lines with two spaces in front; the other lines are notes) and `exitCodeList` are
  picocli's own fields; no custom annotations, which would need reflection in the native binary.
  `SkillDocumentTest` fails when `SKILL.md` differs from the help: write it again with
  `./mvnw test -Dtest=SkillDocumentTest,CommandTreeFileTest -Dqits.skill.update=true`, which also
  writes `internal/catalog/java.json` for the Go program, and commit both with the change.
  Keep the help ASCII, and remember that picocli formats it (`%n` is a line break, `%%` a percent).
- **`docs/commands.md` says how each command moves to the Go binary** (qits-4629). `SkillDocumentTest`
  fails when it lacks a command or lists one that is gone.
- **Never print or log a token** — not with a flag, not in an error, not in a test failure.
  `Session`, `TokenResponse` and `Pkce` override `toString` for that reason. An error from the idp
  names its status, `error` and `error_description`, never the request form. A Jackson error on a
  session or token body is replaced, because its message can quote the body.
  **The two exceptions are `qits git-credential get`**, which prints the git access token on
  stdout because that is Git's credential helper protocol, **and `qits docker-credential get`**,
  which prints the session's access token on stdout for the platform's registry only, because that
  is Docker's (qits-2082). Nothing else prints one, and stderr and logs never carry one, those
  commands' included.
  Four commands print a secret that is not an access token, because handing it to one person is
  their whole job: `qits users invite` prints a register token, `qits users register` prints the
  generated password, and `qits targets create` and `qits targets rotate-token` print the install
  line that embeds a target's registration token, each once. Each goes to stdout alone and nowhere
  else: never stderr, a log, a file or an error message (`UsersCommandsTest` and
  `TargetsCommandsTest` hold them). All four are `Interaction.LOCAL`, so the MCP service does not
  serve them and none lands in an agent's transcript.
- **Every refresh and every write of `t.json` happens under the write lock**, and the file is read
  again under it. Refresh tokens rotate; a spent one presented again revokes the whole session.
  `SessionRefresh` is the only code that spends a `t.json` refresh token; the daemon and the
  platform commands both call it. Do not copy it. `git.json` follows the same rules under
  `git.json.lock` (`GitAccess`); its tokens are another client's (`qits-git-workstation`), so the
  two files never share a token. Both are written through `PrivateFiles`.
- **One place decides a service's address**: `PlatformEndpoints`. `PlatformUrls` keeps the commands'
  own flags and `QITS_<APP>_URL` variables and hands the rest to it. The public vhosts
  in every home — from the session's idp on a workstation, from `QITS_DOMAIN` inside the platform —
  and `QITS_URL_<APP>` over either. The wire aliases (`http://<env>-qits-<app>:8080`) the
  in-platform home used to dial are gone with the internal address plane (qits-1436).
- **One credential interface**: `Credential`. `AccessTokens` is the workstation's, `TokenCredential`
  the token home's, and `CliContext.credential()` picks by mode. A command never asks which it has.
  They are never mixed: only a workstation opens the session file (`BothHomesTest`). The third,
  `RequestCredential`, is a caller's bearer handed in whole by the MCP service
  (`CliContext.withCredential`); it never mints or refreshes. In-platform has no credential of its
  own: a call there without one handed refuses (`CliContext.NOTHING_HANDED`). That service
  sets `QITS_MCP_SERVICE`, and `CliContext.system()` then throws: a command it forgot to hand a
  context must not call the platform as the service.
- **The TUI holds no command's name.** Everything it shows it read from picocli's model.
  `FictionalCommandTest` fails the build if a string literal under `eu.wohlben.qits.cli.tui`, in
  either module, names a command. What the model cannot say is said by
  `@TuiCommand(interaction, output, input)` on the command and `@Completes(SomeSource.class)` on the
  option — all optional, all with a working default. `Interaction.LOCAL` (only means something on the
  caller's machine) and `input = PAYLOAD` (reads a JSON payload on stdin; `PayloadMarkerTest`) are
  for whoever runs the commands somewhere else; the screen treats `LOCAL` like `PLAIN`.
  `input = TEXT` is a command that reads one plain value on stdin through `StdinValue.read` (a
  secret: `deployments settings set`, `agent-mcp credentials set`), which refuses a terminal or
  nothing with exit 2 and takes off one trailing line break; the MCP service gives it a string
  `payload`, sent as the command's stdin as it is. Such a command never prints the value back.
- **The CLI never sends `X-Qits-User` / `X-Qits-Roles`.** Those are what the gateway asserts about a
  caller; a client that writes them asserts a role it does not hold. An agent that needs a door its
  credential cannot open is granted the audience instead.
- **Platform answers are read as Jackson trees** (`JsonNode`), not records: the services add fields
  and grow their word lists, and a tree needs no reflection in the native binary.
- **Write first.** Once the idp answers a refresh, the old refresh token is spent: write the new
  pair before anything else.
- **Time comes from a `Clock` and a `Sleeper`.** Nothing in `daemon/` calls `Thread.sleep` or
  `Instant.now()` directly, so the tests move time instead of waiting.
- **Stopping never interrupts the daemon thread.** An interrupt during the file write closes the
  channel and loses a rotated token. `stop()` wakes the sleeper instead. `qits events` stops the
  same way, and aborts its open connection (`HttpClient.shutdownNow`), never the thread.
  `EventStream` waits through its `Sleeper`; only its idle watchdog reads `System.nanoTime`.
  `qits observe` does the same: `stop()` aborts the socket and puts a stop mark on the loop's queue.
- **A stream's `query` never touches the stream.** `qits events` and `qits observe` are runnable
  parents: bare, they stream; `query` under each reads a window of the past and returns. A parent's
  required options are checked even when a subcommand is named, so `qits observe` refuses a
  missing `--filter` in `execute`, in picocli's words, rather than with `required = true`. The
  `query` leaves say `@TuiCommand(interaction = PLAIN)` themselves, so the parents' `STREAMING`
  does not reach them (nearest declaration wins). `SkillDocument` documents the options of a parent
  that has its own, as it does a leaf's.
- **Streamed telemetry is untrusted text.** Ingest takes records without a sign-in, so anyone who
  reaches it writes what `qits observe` shows. Every streamed value goes through `SafeText.line`
  (the line form) or `SafeText.JSON` (the JSON form), notices and close reasons included. A new
  field in the output goes through them too. A CI step's output is untrusted in the same way (the
  code the step builds writes it), so `qits release-request step` and `steps` put every value through
  `SafeText` as well. So does
  `qits work`: people and agents write an item's title, description and comments. Its JSON form
  goes through `SafeJson`, never `ProjectsApi.printJson`, which escapes nothing.
- **The observe wire protocol is qits-observability-service's README, "The live stream"**, shared
  with qits-observability. Change it there first, and on both sides.
  The server sends no acknowledgement for a subscribe frame, so an `{"error": …}` before the first
  record is taken as its answer.
- The commands do not configure their idp client (`TokenClient`) from its discovery document: they
  address the idp they were given directly. The MCP service's bearer check is the one reader of
  discovery here, for the issuer it publishes (qits-708).
- The PKCE and token code, `GitOrigin` and `LoopbackCallback` were copied from qits-bootstrap-cli.
  Do not share a jar with it.
- **Git setup is per host.** `qits git-login` sets `credential.<git host>.helper` and never
  `credential.helper`: the person's global helper serves GitHub and must stay. A test that runs
  `git config --global` sets `GIT_CONFIG_GLOBAL` to a scratch file first.
- **`qits artifacts publish` never touches `t.json`, `git.json` or their locks.** It runs in a CI
  step container with no person signed in, so its commands read only `CliContext.env()`, `.out()`
  and `.err()` — never `.sessionFile()` or `.tokens()`. If a change to `publish/` needs
  either, that change belongs somewhere else. One exception, a read: `qits artifacts baselines
  pull` builds its client with `httpAsCaller()`, which reaches the caller's credential only through
  `CliContext.credential()` (qits-3013); no publish ever does.
- **Every publish request carries a bearer.** Only a CI run may write to qits-artifacts, and its
  reads want one too, so `Http` puts an `Authorization` header on every PUT, GET and HEAD.
  `PublishCredential` is the one place that decides where the token comes from, in this order:
  `QITS_PUBLISH_TOKEN_COMMAND` (an executable printing a fresh token, run again for every request,
  because a release step can publish an hour after it started), then `QITS_PUBLISH_TOKEN`. With
  neither of them the request is still **sent**, without the header: the store is the authority on who
  may write, and refusing locally would hide its 401 behind a message about a variable. A command
  builds its client with `AbstractPublishCommand.http()`, never `new Http(...)`, so an anonymous
  client cannot be had by forgetting an argument.
- **A `publish/` command that has its own `--version` flag must not use
  `mixinStandardHelpOptions`.** The mixin's `-V`/`--version` (the binary's own version) collides by
  name with qits-publish's `--version` (the artifact version), and picocli then recognises neither
  the mixin's `--version` nor `--help` on that command — proven the hard way, and guarded by
  `CommandSurfaceTest.helpWorksOnEveryCommandThatHasItsOwnVersionFlag`. Declare `-h`/`--help` alone
  instead (`usageHelp = true`, no `versionHelp`).

## Build forms

    sdk env && ./mvnw package -Dnative -DskipTests   the binary: platform-access-cli/target/qits,
                                                     and the service:
                                                     platform-access-mcp-service/target/
                                                     qits-platform-access-mcp-service
    ./mvnw clean verify                              the tests; packages the pin and commands jars
    docker build --target binary --output type=local,dest=out -f docker/Dockerfile .
                                                     the released form: static musl, out/qits

The first two are ROOT invocations and build the whole reactor. The pin module is one class with
no main-scope dependency, so it costs seconds next to a native compile and is never worth skipping.
The Dockerfile builds `-pl platform-access-cli -am`: the program and the commands it is built
from, without the pin, which its own release step deploys. Its stage `one-file` then puts that binary
into the Go `qits`, with the version it answers to `-V`, and adds the Go modules to the SBOM.

The application module builds no jar; its pom keeps it so the same way qits-bootstrap-cli's does.
The one jar this repository deploys is `platform-access-cli-binary`'s, and it carries three
strings rather than any of this code — see Three modules above. The commands jar is built and never
deployed. Run `clean verify` before a native
build, never after: `clean` removes the binary. `.sdkmanrc` pins 25.0.2-graalce.

The released binary is static (musl) and the host build is not: only `docker/Dockerfile` adds
`--static --libc=musl`, with `additional-build-args-append`, so the pom's own build args stay. The
two recipes in `.config/qits/` build that Dockerfile on the platform's BuildKit, and the release
recipe publishes `out/qits` as the daemon binary `qits-platform-access-cli` and then, in a second
step on a maven image, deploys the pin jar that names it (README, Releases). The export layout is
what keeps those recipes short: the binary lands in `platform-access-cli/target/` now, but the
Dockerfile's `binary` stage still exports `out/qits` and its `sbom` stage `/sbom.json`, so nothing
outside the Dockerfile moved when the reactor split.
The same release step builds the MCP service from the Dockerfile's `service` target (a second
native compile in its own `service-build` stage, never on the binary's RUN: two native-image
processes would not fit the 4g cap; then `service-it` runs the runner's ITs, and the image takes the
runner from there, so the QA step's `service` build is the gate) and pushes it as `qits/qits-platform-access-mcp-service`; its
SBOM comes from `service-sbom` into `out/service/`, and the composed postlude submits both declared
SBOMs from that one step, which is why the image is built there and not in a step of its own.
`.config/qits/deployments.yml` makes qits-deployments deploy it (application
`qits-platform-access-mcp-service`, `routes: /mcp`, `host: mcp`, `health_path: /q/health/ready`).
`binary` stays the Dockerfile's last stage, so a plain build still yields `qits`.
Keep their `buildctl` calls identical, argument for argument: the builder's cache is shared, and
that is what makes a release after a green fold cache hits. The musl toolchain is a stage of that
Dockerfile, copied from qits-ci-daemon's `docker/Dockerfile.musl-builder`: no registry tag, so a cold
platform needs no other repository's run. Keep the copy identical to that file. The recipes pass the
tarballs' in-network URLs; off the platform, pass the build args the Dockerfile's header names.

Native rules: HTTP and WebSocket with `java.net.http`, never `java.awt` (the browser is `wslview`/`xdg-open`). A
class with a `SecureRandom` in a static field is initialised at run time (`Pkce`, in the native
profile). Records Jackson reads or writes carry `@RegisterForReflection`. A change to any of these
is proven with the native binary, not with the tests.

JLine is asked for its `exec` provider by name and the pom depends on `jline-terminal`, never the
aggregate `jline`: the jni and ffm providers do not survive GraalVM's analysis. `org.jline.nativ` is
initialised at run time for the same reason. `NativeImageRulesTest` fails the build if a forbidden
provider reaches the classpath, and `docker/Dockerfile` runs `qits tui` in the built binary with no
terminal and checks it says so and exits 2 rather than waiting for a key. An enum used as an option
type needs `@RegisterForReflection` for the TUI to list its constants; without it the option is
typed rather than picked, never a crash.

## Tests

`./mvnw clean verify` must be green on a clone with **no docker and no platform**. No test reaches
a real idp: `FakeIdp` is an idp in the test's own process (`com.sun.net.httpserver`), and
`FakeTime` is the clock and the sleeper. The lock tests start a second JVM (`LockHolder`), because
an fcntl lock works between processes and a test in one JVM would only prove the in-process gate.
`FakePlatform` is the services: canned JSON by method and path, and an SSE route whose
connections follow scripts. `FakeSocketServer` is a WebSocket server on a plain `ServerSocket` (the
RFC 6455 handshake; text, binary, ping, pong and close frames), one script per connection; it needs only the
JDK, so a native proof can run it from `target/test-classes`. `PlatformCommandsTest` runs picocli in the test's process with its own
`CliContext` (environment, stdout, stderr, clock), so a command test needs no second process.

**The consumer pacts** (epics qits-546 and qits-965, ticket qits-1149). Every REST call the
commands make to a qits service is a row of its provider's contract, and `pacts/qits-platform-access-monorepo_<provider>.json`
at the repository root is what those rows write: written, never hand-edited. Each provider has one
`CliPact` (test), the table of (command, state, operation) rows beside the client it calls
(`projects/ProjectsContract`, ...), listed in `contracts/Contracts`, and one `*ConsumerPactTest`
extending `contracts/CliPactTest`, which runs each row's real client against a pact-jvm mock server
answering that row alone, checks the client method the call went through (`Reached`, a credential
that reads the stack) and compares the committed file byte for byte (rewrite it with
`-Dgolden.update=true` and review the diff). Every answer comes from the provider's golden masters,
read through qits-integrations' `qits-pact-consumer` from the jar `eu.wohlben.qits:<app>-golden-masters`
pinned by `qits.<app>-golden-masters.version` in the root pom and bumped by qits-maintenance, so a
row names a provider state the provider records. A row binds only what the command reads of the
answer (`consumes`), and sends exactly the recorded request, body and query included, but for the
top-level body members it names with `sendsWithout`: a field the provider has deprecated and ignores
but still records its own request with (qits-1673: `create`'s `summary`). A path the row names
with `notAnId` is matched by type where the provider's index freezes it as an id but records
values that are no UUID (qits-4069: a lease's `ownerRef`). A row whose
state the provider has not recorded yet stays in the table, skipped with the state it needs and
its door, and out of the file until a newer pin records it. Every interaction carries `qits-call`
and a `qits-trigger` of kind `command` naming the command (`qits work details`), but the MCP
service's two reads of the idp (`CliRow.framework`, qits-708), whose trigger is the `StartupEvent`
of `qits-platform-access-mcp-service` and which `ClientCallsGuardTest` holds to that service's
`application.properties` instead of to a client method.

`contracts/ClientCallsGuardTest` holds the table to the code: every class whose bytecode calls a
request method of `PlatformClient`, the publish `Http` or the JDK's `HttpClient` is a client of
some contract or named in its `NOT_A_CLIENT` with the reason (the transports, the SSE and
WebSocket streams); every door of every client (each non-private instance method of an `*Api`
class, or the named methods of a command class) is reached by a row or named as an exclusion of
its contract with the reason (`openApi`, the served OpenAPI document; a WebSocket address); and
every contract with a recorded row has its committed file and its line in `release.yml`'s
`contracts.pacts`, which publishes each file; each provider verifies its own.

The qits-projects table (`projects/ProjectsContract`) is the `/work` doors by qualified id (epic
qits-965), the project lookups of every command that names one, and the doors
outside `/work`: the release request's commits for `qits artifacts publish changelog`
(`listReleaseRequestCommits`, state `a released release request`); the repository's requests of
every state, where a command finds a request by its logical id (`listRepositoryReleaseRequests` with
`state=all`, state `a repository with a release not merged to main`; qits-1158); a refinement's
designs for `qits work design` (state `a ticket with a design`; qits-1174); the idea doors of `qits ideas`
(epic qits-888: list, get, create, patch, archive, unarchive in `a project with ideas`, create also
in `a project with no work`; pending until the pin reaches qits-projects-service 2026.1030.185452); the idea doors of `qits ideas`
(epic qits-888: list, get, create, patch, archive, unarchive in `a project with ideas`, create also
in `a project with no work`; pending until the pin reaches qits-projects-service 2026.1030.185452); the room itself for `qits
work refinement` (qits-1383): `open`'s `startWorkRefinement` then `ensureRefinementContainer`, both in
`a ticket with a design`, and its 409 in `a refined ticket`; `show`'s `getWorkRefinement` in `a
reported ticket` (null) and `a ticket with a design`; `discard`'s `getWorkRefinement` and
`discardRefinement` in `a ticket with a design`; and `qits
release-request approve` / `decline` (qits-1287): the project's door that finds a request by its
logical id (`getProjectReleaseRequest`, state `a project with release requests in every state`) and
the two decisions (`approveReleaseRequest` in `a release request awaiting approval while its build
runs`, `declineReleaseRequest` in `a release request awaiting approval`); the needs of `qits work list` / `details` (epic qits-1899): `listProjectWork` and `getWork` in `a ticket
that needs another`, recorded since the pin reached qits-projects-service 2026.1106.140436; `qits pitches`
(qits-2155): list, get, get version (`latest`), create, add version and archive in `a project with a
pitch`, create and add version sent with the ui-builder agent's bearer (`authorization`), pending until a
golden-masters pin records that state; `qits repositories
backup reset` (qits-1885): `backupResetRepository` in `a repository whose backup twin holds unrelated
history`, as the person that state names (its `authorization` bearer), pending until a golden-masters
pin records that state; and `qits projects desk prompt` /
`answer` (qits-1572): `promptFrontDesk` and `getFrontDeskLastAnswer` in `a project whose front desk
is running`, both pending until a golden-masters pin records that state; and `qits release-request
hold-deploy` (qits-2268): `setReleaseRequestDeployHold` with `hold: true` in `a release request
awaiting approval` and with `hold: false` (`--off`) in `a release request whose deploy is held`,
pending until a golden-masters pin records them; and `qits work list --unassigned --by-priority
--limit 10` and `--assigned-to-me` (epic qits-2520): `listProjectWork` in `work for a long-running agent
to take and hold` and in `work a long-running agent holds`, pending until the pin reaches
qits-projects-service 2026.1124.202345. A path the recorder froze
under both `ids` and `strings` (`qualityGates[*].checks[*].runId`) holds a whole UUID in some
elements only, so no row consumes it: qits-pact-consumer would match it as a UUID.

The qits-githost table (`githost/GithostContract`, qits-3387) is the repository reads that moved
from qits-projects: every lookup of `--repository` (`listProjectRepositoryRecords`), `qits
repositories list` with a project and with `--all` (`listRepositoryRecords`), remote-login's wrapper,
the TUI's dropdown, and the history (branches, commits, commit changes and diff, commit subjects), in
the githost's own states `a project with a wrapper repository` and `a repository with a branch off
main`, from the `qits-githost-golden-masters` jar (`qits.githost-golden-masters.version`). Since
qits-projects-goservice stopped serving them (qits-3841) it also holds the repository writes:
`createProjectRepository`, `deleteProjectRepository` and `reconcileProjectRepositories` in `a project
with a wrapper repository`, `remote-login`'s `backupSyncProjectRepositories` in `a repository with a
backup twin` and `backupResetRepository` in `a repository whose backup twin has other history`. The
sign-in socket (`GithostApi#remoteLoginSocket`) is an exclusion: a WebSocket outside the githost's
OpenAPI document, with no recording.

The qits-release-service table (`release/ReleaseContract`, qits-3639) is `qits release-request
comments` and its create, update, resolve and unresolve, through `release/ReleaseApi`
(`/release/api` on the `release` host, `--release-url` / `QITS_RELEASE_URL`): the request lookup on
qits-release itself (`listRepositoryReleaseRequests` with --repository, `getProjectReleaseRequest`
without) and the thread doors `listReleaseRequestThreads`, `startReleaseRequestThread`,
`addReleaseRequestThreadComment`, `editReleaseRequestThreadComment` and
`setReleaseRequestThreadResolved`: the lookups and starting a thread in the state `a folded release
request with two branches`, the other thread doors in `a release request with a review thread`, and
unresolve, pending, in `a release request with a resolved review thread`, which the provider does not
record yet. The same table holds `qits release-request shadow`'s four reads (qits-3548):
`listShadowPairs`, `getShadowSummary`, `getReleaseRequest` and `getReleaseRequestStepLog`, in the
states `a mirrored release request with a green build` and `a mirrored release request whose build
failed`, with the whole run's `listShadowPairs` (no `repoId`) in `a shadow run with a mirrored release
request with a green build`. The steps of qits-3953 (ReleaseStepCommands, ReleaseStepView, StepSource): `qits
release-request steps` and the TUI's step list (`listProjectReleaseSteps`), the step lookup of `step`,
`cancel-step` and `rerun-step` (`getProjectReleaseStep`) and `cancel-step`'s door
(`cancelReleaseRequestStep`), all in `a project with steps running, next and waiting`, which also holds
`list`'s queue (`listProjectReleaseRequests`, `listRepositoryReleaseRequests`); `step`'s log
(`getReleaseRequestStepLog`) and `rerun-step`'s door (`rerunReleaseRequestStep`) in `a mirrored release
request whose build failed`. `qits release-request preparers` (qits-4253, `getReleasePreparers`) is in `a
release preparer with a command running and one waiting` and `an idle release preparer and one whose target
is gone`. A step row's fields that are null until the step gets that far are bound
type-or-null where the recording holds a value (`CliPact.valued`). The table is bound to qits-release's published golden masters
(`qits-release-golden-masters`, pinned by `qits.release-golden-masters.version`; qits-3669), which
replaced a hand-written stand-in; `pacts/qits-platform-access-monorepo_qits-release-service.json`
(declared in release.yml's `contracts.pacts`) holds every live row.

The qits-workspaces table (`workspaces/WorkspacesContract`) has the `qits agents` rows of epic
qits-1667; the deprecated `qits workspaces agents` rows they replaced went with the aliases
(qits-1749). `getAgent` (`show`) is pinned and live; prompt, interrupt, stop, restart,
sessions, transcript and `qits workspaces show`'s `listWorkspaceAgents` are recorded on the
provider's epic branch and pending until a pin carries them; `--work`'s lookup (`listAgents` with
`workId` and `state=ACTIVE`) is recorded in no state yet and waits in `an agent working on a
ticket`. The agent proxy's routes are exclusions, not rows.

**The tapes** (epic qits-881). `tapes/<integration>-cli.tape` and `-tui.tape` are VHS tapes that
play the released static binary in a real terminal against a fake platform; README, "The tapes",
says what each shows and how to play one by hand. `./mvnw verify` never plays them: QA does, in the
third `release-request:` step of `.config/qits/release.yml` (`check-outputs: [cli-tapes]`), which
runs qits-ci's cli-tapes generator and fails when a golden under `tapes/golden/` moved. Goldens and
GIFs come from `qits release-request regenerate --kind cli-tapes`, never by hand.
`TapesCoverageTest` (platform-access-cli) walks the binary's command tree: a top-level command with
no tapes fails it, unless `NOT_AN_INTEGRATION` or `CLI_ONLY` names it with the reason.
`tapes/prepare.sh` is SOURCED by the generator (bash, `set -eu`, no `exit`, background output to a
file): it builds the Dockerfile's `tapes-kit` target with the QA build's own arguments
(`docker/buildctl-args.sh`, which release.yml's build steps source too, so the native compile is a
cache hit), starts `FakePlatformMain` (commands module, test classes: `FakePlatform` and `FakeSocketServer`
on free ports picked at start and written to a file, which the goldens show as 47080 and 47081
through prepare.sh's `vhs` function, qits-3750; answers from the golden masters and `src/test/resources/tapes/`,
every write a 403) and exports the `QITS_URL_<APP>` addresses and a fake token home. A tape shows
nothing that moves between plays: no clock, no random port, no temporary path, no version of this
build. Each command or key is typed while hidden and shown once its screen is finished, because vhs
writes a text frame after every command and a frame taken mid-output would make the golden flaky.
A golden-master state the fake names that a newer pin drops fails `prepare.sh`, not a tape.

What only a person can prove: a real sign-in in the browser, and a daemon that rotates the session
against the real idp for longer than one access token lives.

## Gotchas

- Java's file locks are fcntl record locks. The kernel drops a process's lock when ANY descriptor
  of that file closes, so nothing may open a lock file except `ExclusiveLock`. Inside one JVM an
  overlapping lock throws rather than waits; `ExclusiveLock`'s per-path semaphore covers that.
- An atomic rename gives `t.json` a new inode. Watch it by polling (`SessionFile.fingerprint`), not
  with a watch on the old inode.
