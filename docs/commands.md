# Commands of the qits CLI

This list says for each `qits` command which operations it calls and whether it can come from a service's spec (epic qits-4393). Read it before you annotate a spec or move a hand-written command into one.

All commands are in Go since 2026-12-22; the Java CLI is gone. A line whose verdict is `change` is hand-written until its service has the named change. "Today" and "differs" speak of the Java CLI.

A test fails when a command written in Go has no line here that says so.

## Verdicts

| Verdict | Meaning | Commands |
|---|---|---|
| generated | One operation. Its options are parameters or body fields, and the JSON passes through. | 90 |
| change S, M, L | Generated once the service has the named change. S: a parameter, a name beside an id, or a returned field (101). M: one new combined operation (32). L: more (2). | 135 |
| hand-written | Needs logic, a local file, a program, a terminal, a secret on stdout, or more than a plain stream. | 57 |

These are the 282 commands that stay in `qits`. 19 more leave it, see [the end of the list](#commands-that-leave-qits). `completions` and the hidden `help guide` and `help skill` are listed but not counted.

The verdict judges `-o json`. Tables may get plainer. "Table only" marks a change that just keeps a fact in the table.

## How to read a line

- **Operations:** the first path segment names the service. Words in parentheses before a path are lookups: calls that only turn a name into an id.
- **Not in the spec:** what the CLI does with options beyond passing them on. The `--...-url` options are left out: they go away.
- **stdin:** "schema when empty" means empty stdin sends nothing, prints the JSON schema of the body and exits 0. The generator does this for every JSON body.
- **JSON differs:** how `-o json` differs from the service's answer.
- **Notes:** stderr, secrets, exit codes that depend on the answer, and tables that are more than plain columns.
- **MCP:** the tool as offered today. "Should be read" marks a read that is a write today only because nobody marked it.

## Decided by the owner

Names, options and JSON stay as they were, with these exceptions (2026-12-22):

- Four filters apply to the JSON too: `dns records --application`, `egress grants list`, `maintenance artifacts --repository`, `parity list`.
- Four deletes print no sentence as JSON: `agent-mcp credentials delete`, `deployments settings delete`, `users delete`, `remembered-devices revoke`.
- `observe query` has one more JSON field, `note`.
- The `--...-url` options are gone.

## What the format must also express

- a flag that sends a fixed or a negated value: `work block`, `work unblock`, `release-request hold-deploy --off`, `targets docker gc ... --no-dry-run`
- a default that differs from the service's: `orchestrator run` sends `bodies=false`
- a comma list: `targets maintenance schedule add --days`
- exactly one of several options: `ideas rank`
- positional words joined into one field: `projects desk prompt`, `projects agents prompt`
- a time limit per command: `targets docker df`, `targets docker gc ...`
- a stderr note when the answer says `truncated`: `repositories commits`, `commit-changes`, `commit-diff`
- enum values in any case, when the service takes them: `onboarding tokens list`
- operations from the spec of `qits-workspace-godaemon`: `workspaces agents ...`, `projects agent-sessions`

## Sign-in, helpers and this machine

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `login` | idp: sign-in flow | `--no-browser` | text (the code) | - | - | no tool | hand-written | browser sign-in with a pasted code; writes the session file |
| `session-daemon` | idp: token refresh | `--margin` | none | - | - | no tool | hand-written | daemon; refreshes the session file and the registry blocks |
| `checkout sync` | - | - | none | - | - | no tool | hand-written | git on a local clone |
| `checkout-daemon` | `GET /events/api/stream`; `GET /events/api/events`: the newest finalized release request | all | none | - | - | no tool | hand-written | daemon: event stream, version comparison and git; the projects daemon starts it in a project agent's container |
| `git-login` | idp: sign-in flow | all | none | - | - | no tool | hand-written | browser sign-in; writes a file and the git configuration |
| `git-credential` | idp: token refresh | - | text | - | secret on stdout; explains on stderr and exits 0 | no tool | hand-written | Git helper: git's own format on stdin, a token on stdout |
| `registry-login` | artifacts, idp: lists the npm registries; token refresh | all | none | - | - | no tool | hand-written | edits npm, Maven, Go, Docker and systemd files |
| `docker-credential` | idp: token refresh | - | text | - | secret on stdout; exit 1 means no login | no tool | hand-written | Docker helper: a token on stdout |
| `update` | artifacts: daemon version read; GET daemon | `--check` | none | - | - | no tool | hand-written | replaces the running binary |
| `mcp` | - | - | none | no JSON form | exists only in Go | no tool | hand-written | server: the commands as MCP tools, until stopped |
| `tui` | - | - | none | - | - | no tool | hand-written | interactive screen |
| `help guide` | `GET /projects/api/guide`; with `--list` `GET /projects/api/guide/variants` | `--for` (default depends on where it runs), `--list` (chooses the operation), `--hash-only` | none | no JSON form; prints two fields of the answer as text | exit 1 with `--hash-only` when there is no hash | read | hand-written | default by run mode, two operations, text picked out of the answer, and a copy of the workstation guide for who is not signed in |
| `completions` | - | - | none | no JSON form | exists only in Go; without a shell it takes the calling one, exit 2 when it cannot tell | no tool | hand-written | prints the script for TAB in bash or zsh |
| `help skill` | - | - | none | - | - | no tool | hand-written | prints the command tree itself |

## worktree

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `worktree take` | `GET /workspaces/api/agents/me`; projects, release, githost: item read and assign; branch deliveries | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | git worktrees; several calls |
| `worktree create` | projects, release, githost: item read; branch deliveries | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | git worktrees; several calls |
| `worktree remove` | - | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | local git |
| `worktree finish` | projects, release, githost: item read; branch deliveries; branch reads | all; also QITS_WORKTREE_COMMANDS | none | - | refusal reasons on stderr; exit depends on the answers | no tool | hand-written | local git compared with item status and deliveries |
| `worktree show` | - | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | local git |
| `worktree drop-artifact` | - | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | deletes files in a local Maven repository |

## projects

`--project` takes an id, slug or name; the routes take the id only.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `projects list` | `GET /projects/api/projects` | - | none | no | - | read | generated | - |
| `projects delivery` | `GET /projects/api/projects` (the project is picked from the list) | `--project` is id, slug or name | none | yes: only the project's delivery object, or null | table: defaults are filled in by the CLI | read | hand-written | until change M: one operation that answers a project's delivery settings, defaults filled in, by slug or name |
| `projects desk prompt` | (project) `POST /projects/api/projects/{projectId}/front-desk/prompt` | the positional words are joined with spaces into body text | none | no | table: one of three sentences, chosen by delivered/queued/state | write | hand-written | until change S: the route takes slug and name as well as id |
| `projects desk answer` | (project) `GET /projects/api/projects/{projectId}/front-desk/last-answer` | - | none | no | table: fields, then the text; the heading names the project | read | hand-written | until change S: the route takes slug and name as well as id |
| `projects desk triggers` | (project) `GET /projects/api/projects/{projectId}/desk-triggers` | - | none | no | table: event count and joined sources | read | hand-written | until change S: the route takes slug and name as well as id |
| `projects agents list` | (project) `GET /projects/api/projects/{projectId}/agents` | - | none | no | heading names the project | read | hand-written | until change S: the route takes slug and name as well as id |
| `projects agents prompt` | (project) `POST /projects/api/projects/{projectId}/agents/{name}/prompt` | the positional words are joined with spaces into body text | none | no | table: one of four sentences, chosen by the answer | write | hand-written | until change S: the route takes slug and name as well as id |
| `projects agents answer` | (project) `GET /projects/api/projects/{projectId}/agents/{name}/last-answer` | - | none | no | table: fields, then the text | read | hand-written | until change S: the route takes slug and name as well as id |
| `projects refinements` | (project) `GET /projects/api/projects/{projectId}/refinements` | - | none | no | - | read | hand-written | until change S: the route takes slug and name as well as id |
| `projects agent-capabilities` | `GET /projects/api/agent-capabilities` | - | none | no | table: models joined in one cell | read | generated | - |
| `projects agent-sessions` | (project) `GET /projects/container/{projectId}/agent-sessions` | - | none | no | table: a tree of sessions and sub-agents flattened to rows | read | hand-written | until change S: the route takes slug and name as well as id. It is in qits-workspace-godaemon/docs/openapi.yml, without an answer schema: the generator must read that spec too, and table columns need the schema. A flat table needs flat rows from the service |
| `projects reconcile` | (project) `POST /projects/api/projects/{projectId}/reconcile` | - | none | no | - | write | hand-written | until change S: the route takes slug and name as well as id |

## repositories

`--project` and `--repository` take an id or a name; `{repoId}` takes the id only.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `repositories list` | (project) `GET /githost/api/projects/{project}/repositories`; `GET /githost/api/repository-records` (`--all`) | `--all` chooses the operation and excludes `--project`; `--archived` adds rows | none | yes: archived repositories left out unless `--archived` | table: hint on stdout with a prefilled GitHub token link, computed from the answer | read | hand-written | hand-written until this is generated: one list operation with project optional and a parameter archived. The token hint becomes a field, or goes |
| `repositories create` | (project) `POST /githost/api/projects/{project}/repositories` | `--project` also by name; name is positional; `--archetype` is sent in upper case | none | no | a 403 gets a longer hint; table: more than plain columns | write | hand-written | hand-written until this is generated: the project also by its name, archetype in any case |
| `repositories delete` | (project, repository) `DELETE /githost/api/repositories/{repoId}` | - | none | no | the sentence names the repository | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories reconcile` | (project) `POST /githost/api/projects/{project}/repositories/reconcile` | `--project` also by name | none | no | - | write | hand-written | hand-written until this is generated: the project also by its name; slug and id work already |
| `repositories archive` | (project, repository) `POST /githost/api/repositories/{repoId}/archive` | no body without `--purge` | none | no | table: rows only for fields that are set | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories unarchive` | (project, repository) `POST /githost/api/repositories/{repoId}/unarchive` | - | none | no | table: rows only for fields that are set | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories restore` | (project) `POST /githost/api/projects/{project}/repositories/restore` | `--project` also by name; `--archetype` is sent in upper case; a `--name` with archived_ is refused with the right name | none | no | table: more than plain columns | write | hand-written | hand-written until this is generated: the project also by its name, archetype in any case, and the archived_ refusal with the right name |
| `repositories branches` | (project, repository) `GET /githost/api/repositories/{repoId}/branches` | - | none | no | - | read | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories commits` | (project, repository) `GET /githost/api/repositories/{repoId}/commits` | - | none | no | table: file count, first line of the message; stderr note when truncated is true, with the count | read | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories commit-changes` | (project, repository) `GET /githost/api/repositories/{repoId}/commits/{commitHash}/changes` | `--commit` is commitHash | none | no | stderr note when truncated is true, with the counts | read | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories commit-diff` | (project, repository) `GET /githost/api/repositories/{repoId}/commits/{commitHash}/diff` | `--commit` is commitHash | none | no | table: heading, then the diff; stderr note when truncated is true | read | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories commit-subjects` | (project, repository) `GET /githost/api/repositories/{repoId}/commit-subjects` | - | none | no | table: a computed summary line | read | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories remote-login` | (project, repository) `WS /githost/api/repositories/{repoId}/remote-login` (not in the spec); `POST /githost/api/projects/{project}/repositories/backup-sync`; `GET /githost/api/projects/{project}/repositories` | `--repository` defaults to the project's wrapper repository | terminal | no JSON output | exit code from the terminal session; stderr note on detach | no tool | hand-written | attaches a terminal over a WebSocket, then starts the backups and reports them |
| `repositories backup reset` | (project, repository) `POST /githost/api/repositories/{repoId}/backup-reset` | `--reason` is required here, optional in the spec | none | no | table: before and after shas in one cell | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `repositories loc` | `GET /githost/api/loc`; `GET /githost/api/repository-records` (table only, for the names) | `--project` is refused | none | no | table: one row for each repository and language; a failed name lookup is silent | read | hand-written | hand-written until this is generated: table only: a loc entry also answers the repository's name. The JSON is generated today |

## work

`--entity` is the path parameter `qualifiedId`.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `work list` | `GET /projects/api/projects/{project}/work`; `GET /workspaces/api/agents/me` (`--assigned-to-me`, or no `--project` with `--unassigned`) | `--by-priority` sends order=priority; `--assigned-to-me` sends assignee=`<own name>`, active=true and the own project; `--project` may be left out for an agent | none | only with `--outcome`: entities filtered again, with no effect because the service filters too | a 404 of agents/me is reworded, exit 2; table: columns appear only when used | read | hand-written | until change M: the work list takes assignee=me and a "my project" (the service reads the agent from the token), and byPriority as a flag |
| `work details` | `GET /projects/api/work/{qualifiedId}`; `GET /projects/api/work/{qualifiedId}/comments`; `GET /projects/api/work/{qualifiedId}/children`; `GET /projects/api/projects/{project}/work?supersededBy=` | - | none | yes: `{entity, comments, children, supersedes}` built from four answers | stderr note and no "supersedes" when the fourth call fails; table: sections | read | hand-written | until change M: one operation that answers the item with comments, children and the items it supersedes |
| `work create` | `POST /projects/api/work`; `GET /projects/api/work/archetypes/{archetype}/schemas/create` (empty stdin) | `--archetype` is written into the stdin body; refused when the body names another one | json; empty prints the schema of that archetype from the service | no | the usage text is printed with the schema; table: more than plain columns | write | hand-written | empty stdin calls a second operation chosen by `--archetype`, and option and body are checked against each other. Sending alone would be generated |
| `work update` | `PATCH /projects/api/work/{qualifiedId}`; `GET /projects/api/work/{qualifiedId}` and `GET /projects/api/work/archetypes/{archetype}/schemas/update` (empty stdin) | sent as application/merge-patch+json | json; empty prints the schema for the item's archetype | no | usage text with the schema; table: more than plain columns | write | hand-written | empty stdin reads the item, then its archetype's schema. Sending alone would be generated |
| `work replace` | `PUT /projects/api/work/{qualifiedId}` | - | json, schema when empty | no | table: conditional columns | write | generated | - |
| `work transition` | `GET /projects/api/work/{qualifiedId}`; `GET /projects/api/work/archetypes/{archetype}/schemas/transition`; `POST /projects/api/work/transition` | `--archetype` and `--entity` build the body {`<entity>`: state}; `--map` sends stdin as the whole body and excludes both | json; empty prints schema, missing and dropped fields | no with `-o json` (the map); the table shows the one item | stderr names the dropped fields, depends on the answer | write | hand-written | reads the item, merges the patch into it, drops fields the target schema lacks, then sends |
| `work status` | `GET /projects/api/work/{qualifiedId}`; `GET /projects/api/work/archetypes`; `POST /projects/api/work/{qualifiedId}/status` | - | json; empty prints a schema built from the legal moves of the item | no | exit 2 when the archetype has no lifecycle (depends on the answer) | write | hand-written | builds the schema from the registry and the item's status, and reads both before each send. Sending alone would be generated |
| `work block` | `POST /projects/api/work/{qualifiedId}/blocked` | fixed body value blocked=true; `--reason` required here, optional in the spec | none | no | - | write | generated | one operation with a fixed body value |
| `work unblock` | `POST /projects/api/work/{qualifiedId}/blocked` | fixed body value blocked=false | none | no | - | write | generated | one operation with a fixed body value |
| `work delete` | `DELETE /projects/api/work/{qualifiedId}` | - | none | no | text output is a fixed sentence | write | generated | - |
| `work dispatch` | `POST /projects/api/work/{qualifiedId}/dispatch` | `--mode` is FLOW or PHASE in any case (the service takes any case) | none | no | table: the ENTITY column shows the option, not the answer | write | generated | - |
| `work comment create` | `POST /projects/api/work/{qualifiedId}/comments` | - | json, schema when empty | no | table: author shown as "`<x>`'s agent" | write | generated | - |
| `work comment update` | `PATCH /projects/api/work/{qualifiedId}/comments/{commentId}` | `--comment` is commentId; merge-patch content type | json, schema when empty | no | table: author | write | generated | - |
| `work comment delete` | `DELETE /projects/api/work/{qualifiedId}/comments/{commentId}` | `--comment` is commentId | none | no | - | write | generated | - |
| `work dossier list` | `GET /projects/api/work/{qualifiedId}/dossier` | - | none | no | - | read | generated | - |
| `work dossier get` | `GET /projects/api/work/{qualifiedId}/dossier/{page}` | - | none | no | table: fields, then the Markdown body | read | generated | - |
| `work dossier put` | `POST /projects/api/work/{qualifiedId}/dossier` (no `--page`); `PUT /projects/api/work/{qualifiedId}/dossier/{page}` (`--page`) | `--page` chooses the operation | json, schema of the chosen operation when empty | no | table: more than plain columns | write | hand-written | until change M: one upsert operation with page optional in the body or query; or split the command in two |
| `work dossier move` | `POST /projects/api/work/{qualifiedId}/dossier/{page}/move` | - | none | no | table: more than plain columns | write | generated | - |
| `work dossier delete` | `DELETE /projects/api/work/{qualifiedId}/dossier/{page}` | - | none | no | - | write | generated | - |
| `work dossier inline` | `POST /projects/api/work/{qualifiedId}/dossier-assets` | `--source` is body sourceId; `--kind` in any case (the service takes any case) | none | no | text output is the field markdown alone | write | generated | - |
| `work refinement open` | `POST /projects/api/work/{qualifiedId}/refinement`; `POST /projects/api/refinements/{id}/ensure-container` | - | none | the second call's answer only | exit 1 when the first answer has no room | write | hand-written | until change M: one operation that opens the room and ensures its container, answering `{refinement, technicalProcessId}` |
| `work refinement show` | `GET /projects/api/work/{qualifiedId}/refinement` | - | none | no | fixed sentence when refinement is null | read | generated | - |
| `work refinement discard` | (room) `POST /projects/api/refinements/{id}/discard` | - | none | no | - | write | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement start` | (room) `POST /projects/api/refinements/{id}/ensure` | - | none | no | - | write | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement stop` | (room) `POST /projects/api/refinements/{id}/stop` | - | none | no | - | write | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement prompt show` | (room) `GET /projects/api/refinements/{id}/prompt-draft` | - | none | no | table: more than plain columns | read | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement prompt save` | (room) `PUT /projects/api/refinements/{id}/prompt-draft` | - | json, schema when empty | no | table: more than plain columns | write | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement prompt discard` | (room) `DELETE /projects/api/refinements/{id}/prompt-draft` | - | none | no | 204 prints null as JSON | write | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement images list` | (room) `GET /projects/api/refinements/{id}/prompt-attachments` | - | none | no | - | read | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement images add` | (room) `POST /projects/api/refinements/{id}/prompt-attachments` | - | json, schema when empty | no | - | write | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement images replace` | (room) `PUT /projects/api/refinements/{id}/prompt-attachments/{attachmentId}` | `--image` is attachmentId | json, schema when empty | no | - | write | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work refinement images delete` | (room) `DELETE /projects/api/refinements/{id}/prompt-attachments/{attachmentId}` | `--image` is attachmentId | none | no | 204 prints null as JSON | write | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work design list` | (room) `GET /projects/api/refinements/{id}/designs` | - | none | no | - | read | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work design get` | (room) `GET /projects/api/refinements/{id}/designs/{designId}` | `--design` is designId | none | no | table: fields, then the HTML | read | hand-written | until change S: `{id}` also takes the item's qualified id |
| `work design put` | (room) `POST /projects/api/refinements/{id}/designs` (no `--design`); `PUT /projects/api/refinements/{id}/designs/{designId}` (`--design`) | `--design` chooses the operation | json, schema of the chosen operation when empty | no | table: more than plain columns | write | hand-written | until change M: one upsert operation with designId optional that takes the item's qualified id; or split the command in two |
| `work design delete` | (room) `DELETE /projects/api/refinements/{id}/designs/{designId}` | `--design` is designId | none | no | 204 prints null as JSON | write | hand-written | until change S: `{id}` also takes the item's qualified id |

## ideas

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `ideas list` | `GET /projects/api/ideas` | - | none | no | - | read | generated | it takes the slug or the id itself |
| `ideas details` | `GET /projects/api/ideas/{id}` | `--entity` is id | none | no | table: sections, and a hint line on stdout when the enabling idea is archived | read | generated | - |
| `ideas create` | `POST /projects/api/ideas` | - | json, schema when empty | no | - | write | generated | - |
| `ideas update` | `PATCH /projects/api/ideas/{id}` | `--entity` is id; merge-patch content type | json, schema when empty | no | - | write | generated | - |
| `ideas archive` | `POST /projects/api/ideas/{id}/archive` | `--entity` is id | none | no | - | write | generated | - |
| `ideas unarchive` | `POST /projects/api/ideas/{id}/unarchive` | `--entity` is id | none | no | - | write | generated | - |
| `ideas rank` | `PUT /projects/api/ideas/{id}/priority` | `--entity` is id; exactly one of `--above` and `--below` | none | no | - | write | generated | the exclusion can be expressed |
| `ideas spawn` | `GET /projects/api/ideas/{id}`; `POST /projects/api/work`; `GET /projects/api/work/archetypes/{archetype}/schemas/create` (empty stdin) | `--archetype` (EPIC or TICKET) is written into the body; refused when the body names another one | json; empty prints schema, filled and missing fields | no | table: more than plain columns | write | hand-written | fills project, title, description and inspiredBy from the idea, merges stdin over it, and computes the schema notes |

## pitches

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `pitches list` | `GET /projects/api/pitches` | `--project` is required here, optional in the spec | none | no | - | read | generated | it takes the slug or the id itself |
| `pitches show` | `GET /projects/api/pitches/{id}` (no `--number`); `GET /projects/api/pitches/{id}/versions/{number}` (`--number`) | `--pitch` is id; `--number` chooses the operation, number or latest in any case | none | no | table: detail, or the version's HTML alone | read | hand-written | until change M: one operation with an optional version that answers detail and version; or split the command in two |
| `pitches create` | `POST /projects/api/pitches` | - | json, schema when empty | no | table: more than plain columns | write | generated | - |
| `pitches add-version` | `POST /projects/api/pitches/{id}/versions` | `--pitch` is id | json, schema when empty | no | table: more than plain columns | write | generated | - |
| `pitches archive` | `POST /projects/api/pitches/{id}/archive` | `--pitch` is id | none | no | table: more than plain columns | write | generated | - |

## ui-builder

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `ui-builder routes` | `GET /artifacts/docs/docs`; `GET /artifacts/docs/docs/{site}` per site until one matches; `GET /artifacts/docs/docs/{site}/-/{version}/manifest.json` | `--repository` (searched in site metadata), `--bundle-version` (default: newest) | none | yes: `{site, version, manifest}` is built here | - | read | hand-written | until change M: one operation that finds the @routes site by repository, takes a version or "newest", and answers `{site, version, manifest}` |
| `ui-builder freeze` | `GET /artifacts/docs/docs`; `GET /artifacts/docs/docs/{site}` per site until one matches; `GET /artifacts/docs/docs/{site}/-/{version}/manifest.json`; with `--html` also .../{file} | `--repository`, `--bundle-version`, `--screenshot` (picks one array entry), `--html` (other file, raw HTML) | none | yes: one entry of the manifest; raw HTML with `--html` | - | read | hand-written | until change L: find the site by repository on the service, answer one manifest entry, and the same entry as HTML; two answer types behind one flag |
| `ui-builder golden-masters` | `GET /artifacts/docs/docs`; `GET /artifacts/docs/docs/{site}` per site until one matches; `GET /artifacts/docs/docs/{site}/-/{version}/golden-masters/index.json`; with `--operation` also golden-masters/{file} | `--provider` (application or repository), `--bundle-version`, `--state` (slug or name), `--operation` (needs `--state`) | none | yes with `--state`: one entry of the index; with `--operation`: another file | - | read | hand-written | until change L: find the site by repository on the service or application, then answer index, one state or one recorded response: three answer shapes |
| `ui-builder entities` | `GET /artifacts/docs/docs`; `GET /artifacts/docs/docs/{site}` per site until one matches; `GET /artifacts/docs/docs/{site}/-/{version}/entities.json` | `--provider` (application or repository), `--bundle-version` (default: newest) | none | no (the file as published) | the text form also shows site and version, which the JSON lacks | read | hand-written | until change M: one operation that finds the @contracts site by application or repository, takes a version or "newest", and answers its entities.json |

## release-request

`--project` and `--repository` take an id or a name; `--request` takes the qualified id, the uuid or its start. "Refusals reworded" means: the CLI words them by status, so the service's own message must say it.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `release-request list` | (project, repository) `GET /release/api/projects/{projectId}/release-requests`; `GET /release/api/repositories/{repoId}/release-requests` (`--repository`); `GET /release/api/projects/{projectId}/last-releases` (`--last`) | `--repository` and `--last` choose the operation; `--last` excludes `--state`; `--limit` is applied by the CLI | none | yes: cut to `--limit`; FINALIZED left out with `--repository` and no `--state`; `--last` filtered by repository | table: computed QUEUE, NODE, NOW, ENDS, FREEZE, ITEMS | read | hand-written | hand-written until this is generated: one project operation with repository, state, limit and last, that leaves FINALIZED out when no state is given |
| `release-request create` | (project, repository) `POST /release/api/repositories/{repoId}/release-requests` | - | none | no | table: placement line, then the request card | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name |
| `release-request join` | (project, repository, request) `POST /release/api/repositories/{repoId}/release-requests/{requestId}/sources` | - | none | no | table: more than plain columns; refusals reworded | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid |
| `release-request move` | (project, repository, request) `POST /release/api/repositories/{repoId}/release-requests/{requestId}/sources/move` | - | none | no | table: more than plain columns; refusals reworded; 400 is exit 2 | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid |
| `release-request withdraw` | (project, repository, request) `POST /release/api/repositories/{repoId}/release-requests/{requestId}/withdraw` | - | none | no | table: more than plain columns; refusals reworded | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid |
| `release-request approve` | (project) `GET /release/api/projects/{projectId}/release-requests/{ref}`; `POST /release/api/repositories/{repoId}/release-requests/{requestId}/approve` | only `--project` and `--request` are needed; `--sha` defaults to the request's current mergedSha; `--kind` in any case (the service takes any case) | none | no | exit 1 when there is no fold yet; table: requirements before and after | write | hand-written | hand-written until this is generated: a project operation `{project}/release-requests/{ref}/approve` with mergedSha optional (the current fold). This lets a caller decide on a fold they did not name, as the CLI does today |
| `release-request decline` | (project) `GET /release/api/projects/{projectId}/release-requests/{ref}`; `POST /release/api/repositories/{repoId}/release-requests/{requestId}/decline` | only `--project` and `--request` are needed; `--sha` defaults to the request's current mergedSha | none | no | exit 1 when there is no fold yet; table: requirements before and after | write | hand-written | hand-written until this is generated: a project operation `{project}/release-requests/{ref}/decline` with mergedSha optional (the current fold). This lets a caller decide on a fold they did not name, as the CLI does today |
| `release-request regenerate` | (project, repository, request) `POST /release/api/repositories/{repoId}/release-requests/{requestId}/automations/{kind}/runs` | `--request` defaults to the only open request; `--kind` is sent in lower case | none | no | table: next steps with the job id; refusals reworded | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid, or "open" for the only open request; `{kind}` in any case |
| `release-request override` | (project, repository, request) `POST /release/api/repositories/{repoId}/release-requests/{requestId}/upstream-overrides` | `--upstream` is body upstreamRequestId, sent as it is | none | no | table: more than plain columns | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid |
| `release-request rerun` | (project, repository, request) `POST /release/api/repositories/{repoId}/release-requests/{requestId}/pipeline/{phase}/rerun` | `--phase` in any case (the service takes any case) | none | no | table: more than plain columns; refusals reworded | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid |
| `release-request hold-deploy` | (project, repository, request) `PUT /release/api/repositories/{repoId}/release-requests/{requestId}/deploy-hold` | `--request` defaults to the only open request; `--off` sends hold=false, else hold=true | none | no | table: more than plain columns; refusals reworded | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid, or "open" for the only open request. The inverted flag must be expressible, else the body needs a field off |
| `release-request relocate` | (project, repository, request) `POST /release/api/repositories/{repoId}/release-requests/{requestId}/relocate` | `--force` is sent only when set | none | no | table: next step line; refusals reworded | write | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid |
| `release-request dependencies` | (project, repository, request) `GET /release/api/repositories/{repoId}/release-requests/{requestId}/dependency-changes` | `--request` defaults to the only open request | none | no | table: one row for each dependency and version | read | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid, or "open" for the only open request |
| `release-request builds` | (project, repository, request) `GET /release/api/repositories/{repoId}/release-requests/{requestId}/builds` | `--request` defaults to the only open request | none | no | table: a table for each fold, counted steps | read | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid, or "open" for the only open request |
| `release-request parity` | (project, repository, request) `GET /release/api/repositories/{repoId}/release-requests/{requestId}/reports` | `--request` defaults to the only open request | none | no | table: report table | read | hand-written | hand-written until this is generated: `{repoId}` also takes a name, `{requestId}` the start of the uuid, or "open" for the only open request |
| `release-request comments` | (project, request (three ways)) `GET /release/api/repositories/{repoId}/release-requests/{requestId}/threads` | `--request` alone, `--repository` alone (its only open request) or both; the lookup differs | none | no | the listing marks the comments it shows as read, though it is marked READ; table: threads as text | read (but it marks comments read) | hand-written | hand-written until this is generated: project operations for threads, `{project}/release-requests/{ref}/threads...`, where ref is any request id or, with repository, the only open one |
| `release-request comments create` | (project, request (three ways)) `POST /release/api/repositories/{repoId}/release-requests/{requestId}/threads` (no `--thread`); `POST /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/comments` (`--thread`) | `--request` alone, `--repository` alone (its only open request) or both; the lookup differs; `--thread` chooses the operation; `--anchor` path:line[:end] is split into body anchor.path, lineStart, lineEnd; excludes `--thread` and a body anchor | json, schema of the chosen operation when empty | no | table: more than plain columns | write | hand-written | splits `--anchor`, checks it against the body, chooses between two operations and three request lookups |
| `release-request comments update` | (project, request (three ways)) `PATCH /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/comments/{commentId}` | `--request` alone, `--repository` alone (its only open request) or both; the lookup differs | json, schema when empty | no | - | write | hand-written | hand-written until this is generated: project operations for threads, `{project}/release-requests/{ref}/threads...`, where ref is any request id or, with repository, the only open one |
| `release-request comments resolve` | (project, request (three ways)) `PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/resolved` | `--request` alone, `--repository` alone (its only open request) or both; the lookup differs; fixed body value resolved=true | none | no | table: thread as text | write | hand-written | hand-written until this is generated: project operations for threads, `{project}/release-requests/{ref}/threads...`, where ref is any request id or, with repository, the only open one |
| `release-request comments unresolve` | (project, request (three ways)) `PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/resolved` | `--request` alone, `--repository` alone (its only open request) or both; the lookup differs; fixed body value resolved=false | none | no | table: thread as text | write | hand-written | hand-written until this is generated: project operations for threads, `{project}/release-requests/{ref}/threads...`, where ref is any request id or, with repository, the only open one |
| `release-request steps` | (project) `GET /release/api/projects/{projectId}/steps` | `--project` also by name; `--state` is a comma list, sent in upper case (the service takes any case) | none | no | table: computed cells and a line of counts; 400 reworded | read | hand-written | hand-written until this is generated: the project also by its name; slug and id work already |
| `release-request step` | (project) `GET /release/api/projects/{projectId}/steps/{stepRunId}`; `GET /release/api/repositories/{repoId}/release-requests/{requestId}/steps/{stepRunId}/log` (repeated) | step id is positional; `--logs`, `--follow`; `--follow` excludes `-o json` | none | with `--logs`: a field log `{source, text, cut}` joined from all pages is added | table: more than plain columns; a failed step prints its last 20 lines; stderr note when that log cannot be read; `--follow` is refused in MCP | read | hand-written | reads log pages in a loop, polls and removes repeated lines with `--follow`, shows a tail that depends on the state |
| `release-request cancel-step` | (project) `GET /release/api/projects/{projectId}/steps/{stepRunId}` (lookup of repoId and requestId); `POST /release/api/repositories/{repoId}/release-requests/{requestId}/steps/{stepRunId}/cancel` | step id is positional; the repository and request are not named | none | no | table: more than plain columns; refusals reworded | write | hand-written | hand-written until this is generated: a project operation `{project}/steps/{stepRunId}/cancel` |
| `release-request rerun-step` | (project) `GET /release/api/projects/{projectId}/steps/{stepRunId}` (lookup of repoId and requestId); `POST /release/api/repositories/{repoId}/release-requests/{requestId}/steps/{stepRunId}/rerun` | step id is positional; the repository and request are not named | none | no | table: next step line; refusals reworded | write | hand-written | hand-written until this is generated: a project operation `{project}/steps/{stepRunId}/rerun` |
| `release-request preparers` | `GET /release/api/preparers` | the inherited `--project` and `--repository` do nothing | none | no | 503 reworded; table: computed MEMORY, LIMIT and NOW / LAST cells | read | hand-written | hand-written until the spec has it |

## parity

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `parity list` | (project) `GET /release/api/projects/{projectId}/parity` | `--project` also by name; `--repository` and `--unmatched` filter only the table, not the JSON | none | no | table: a heading and a table for each repository | read | hand-written | hand-written until this is generated: parameters repository and unmatched, and the project by its name. The JSON is then filtered too |
| `parity ticket` | (project) `POST /release/api/projects/{projectId}/parity/tickets` | `--project` also by name; `--operation` is body operationId; `--kind` is sent in lower case | none | no | table: one sentence | write | hand-written | hand-written until this is generated: the project also by its name, kind in any case |
| `parity ignore` | (project) `POST /release/api/projects/{projectId}/parity/ignores` | `--project` also by name; `--operation` is body operationId; `--reason` has at most 500 characters | none | no | a 403 gets a longer hint; table: one sentence | write | hand-written | hand-written until this is generated: the project also by its name; slug and id work already; the hint moves into the service's 403 |

## deployments

`--application` with `--environment` becomes `<environmentId>:<name>`; a full id goes without `--environment`.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `deployments settings list` | `GET /deployments/api/settings` | - | none | no | a null or secret value shows as ******** | read | generated | one masked field |
| `deployments settings set` | `PUT /deployments/api/settings/{application}/{environment}/{key}` | stdin fills the body field value | text (one trailing line break is cut; a terminal or nothing is refused) | value is set to null | the value is never printed | write | hand-written | until the service's spec has the command; text on stdin, one masked field |
| `deployments settings delete` | `DELETE /deployments/api/settings/{application}/{environment}/{key}` | - | none | 204; prints "deleted" for json too | - | write | generated | - |
| `deployments settings preview` | `GET /deployments/api/settings/preview/{application}/{environment}` | `--include-extras` becomes extras=include | none | no | the text is a diff with secrets masked and a hint | read | hand-written | until change S: a boolean parameter for the extras. The diff text would become tables or a text field |
| `deployments requests approve` | `POST /deployments/api/deployment-requests/{id}/approve` | - | none | no | - | write | generated | - |
| `deployments requests decline` | `POST /deployments/api/deployment-requests/{id}/decline` | - | none | no | - | write | generated | - |
| `deployments rollback` | `POST /deployments/api/applications/{applicationId}/rollback` | - | none | no | the 202 answer has no schema in the spec | write | hand-written | until the service's spec has the command; takes only the full id today |
| `deployments redeploy` | (application) `POST /deployments/api/applications/{applicationId}/redeploy` | - | none | no | the 202 answer has no schema in the spec | write | hand-written | until change S: `{applicationId}` also takes a name, with an environment parameter |
| `deployments retire` | (application) `POST /deployments/api/applications/{applicationId}/retire` | - | none | no | the 202 answer has no schema in the spec | write | hand-written | until change S: `{applicationId}` also takes a name, with an environment parameter |
| `deployments decommission` | (application) `POST /deployments/api/applications/{applicationId}/decommission` | `--repository` repeats | none | no | - | write | hand-written | until change S: `{applicationId}` also takes a name, with an environment parameter. That also works after retire, when the listing no longer has it |
| `deployments decommissions` | (application) `GET /deployments/api/applications/{applicationId}/decommissions` | - | none | no | - | read | hand-written | until change S: `{applicationId}` also takes a name, with an environment parameter |
| `deployments resolver-drift` | `GET /deployments/api/resolver-drift` | - | none | no | the text also counts by verdict | read | generated | - |
| `deployments resolver-drift align` | `POST /deployments/api/resolver-drift/align` | - | none | no | the 202 answer has no schema in the spec | write | generated | - |
| `deployments applications` | `GET /deployments/api/applications` | - | none | no | - | read | generated | - |
| `deployments list` | `GET /deployments/api/deployments` | - | none | no | - | read | generated | takes the environment id only |

## egress

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `egress grants list` | `GET /deployments/api/egress-grants` | `--principal` (filtered here), `--application` (short for `--principal` application:`<name>`; excludes `--principal`) | none | no; the filters are ignored in JSON today | text has two tables (routes, refused) | read | hand-written | until change S: `principal` and `application` query parameters. JSON is then filtered too |
| `egress forward` | WebSocket `/egress/api/forward` | `--listen`, `--url` | none | - | one stderr line per refused connection | no tool | hand-written | local listener that carries TCP over WebSockets |

## maintenance and userflows

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `maintenance bumps` | `GET /maintenance/api/bumps/standing` | the inherited `--project` and `--repository` do nothing | none | no | table: it renames the states (HELD is shown as IN FLIGHT) and shows only the first change | read | generated | - |
| `maintenance sbom versions` | `GET /maintenance/api/artifacts/versions` | - | none | no | - | read | generated | - |
| `maintenance sbom reread` | `POST /maintenance/api/artifacts/ingest` | - | none | no | text is a fixed sentence with the job id | write | hand-written | hand-written until this is generated: declare the 202 answer `{id}` in the spec: the service sends it, the Go spec has no answer body |
| `maintenance artifacts` | `GET /maintenance/api/artifacts` | `--repository` is filtered by the CLI; `--project` is refused | none | no; the filter is ignored in JSON today | - | read | hand-written | hand-written until this is generated: a `repository` query parameter |
| `maintenance adoption latest` | (project) `GET /maintenance/api/adoption/latest` | `--project` (id, slug or name, looked up); `--repository` is refused | none | no | - | read | hand-written | hand-written until this is generated: `project` accepts slug and name; the service compares it with the id only |
| `maintenance adoption release` | `GET /maintenance/api/adoption/by-release` | two positionals become query parameters; the inherited `--project` and `--repository` are refused | none | no | table: it counts the adopters | read | generated | - |
| `userflows trace` | `GET /maintenance/api/userflows/traces` | - | none | no | table: a recursive tree of calls, events and reactions | read | hand-written | hand-written until this is generated: table only: the operation also answers the tree as text/plain. The JSON is generated today |

## orchestrator

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `orchestrator processes` | `GET /orchestrator/api/processes` | - | none | no | the STEPS column is the size of an array | read | generated | - |
| `orchestrator runs` | `GET /orchestrator/api/processes/{kind}/runs` | - | none | no | a `--limit` below 1 is refused here; the service raises it to 1 | read | generated | - |
| `orchestrator start` | `POST /orchestrator/api/processes/{kind}/runs` | - | none | no | own sentences for 400, 403, 404 and 409 in front of the service's message: lost unless the service words them | write | generated | - |
| `orchestrator run` | `GET /orchestrator/api/runs/{id}`; with `--step` `GET /orchestrator/api/runs/{id}/steps/{stepId}` | `--step` chooses the operation; without `--bodies` it sends bodies=false (the service's default is true) | none | no | - | read | change S | a `step` parameter on the run read |

## users

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `users invite` | `POST /idp/api/register-tokens` | - | none | no, but it holds the token | prints a one-time token on stdout, a note on stderr | no tool | hand-written | a secret on stdout |
| `users register` | `POST /idp/api/auth/register` | the idp address works without a session | none | yes: only username and password | prints the password on stdout; calls without a sign-in; own texts for each refusal | no tool | hand-written | a secret on stdout, and no credential |
| `users list` | `GET /idp/api/users` | - | none | no | adds a fixed sentence to a 403 | read | generated | - |
| `users subjects` | `GET /idp/api/user-subjects` | - | none | no | adds a fixed sentence to a 403 | read | generated | - |
| `users delete` | `DELETE /idp/api/users/{username}` | - | none | 204; prints a sentence for json too | adds a fixed sentence to a 403; own texts for 404 and 409 | write | generated | the service's messages replace the own texts |

## remembered-devices

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `remembered-devices list` | `GET /idp/api/remembered-devices` | - | none | no | adds a fixed sentence to a 403 (only a person's session works) | read | generated | - |
| `remembered-devices revoke` | `DELETE /idp/api/remembered-devices/{id}` | - | none | 204; prints a sentence for json too | adds a fixed sentence to a 403; own text for 404; a non-uuid is refused first | write | generated | - |

## service-clients

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `service-clients list` | `GET /idp/api/service-clients` | - | none | no; only the table is sorted by client id | adds a fixed sentence to a 403 | read | generated | - |

## signing-keys

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `signing-keys show` | `GET /release/api/signing-keys/android` | - | none | no | 404 reworded with the command to run; text says fingerprint only | read | generated | the 404 hint is lost unless the service says it |
| `signing-keys generate` | `POST /release/api/signing-keys/android` | `--yes` skips the question; no `-o json` today | none; the answer yes is read from stdin | no JSON output today | exit 1 when the answer is not yes | no tool | generated | one operation with confirm |
| `signing-keys export` | `GET /release/api/signing-keys/android` (without `--confirm`); `POST /release/api/signing-keys/android/export` | `--out` names a directory | none; the typed fingerprint without `--confirm` | no JSON output; prints two file paths | the answer holds the keystore and its password: secrets, never printed | no tool | hand-written | writes the keystore and its password into two new local files with mode 0600, decodes base64, refuses to overwrite |

## events

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `events` | `GET /events/api/stream` | `--filter` (joined list; a pattern is refused here) | none | yes: `payload` arrives as a string and is printed as JSON | reconnect and idle notes on stderr; 4xx ends with 1 | no tool | hand-written | changes each event, and reconnects with an idle limit. GENERATED only if the service can send payload as JSON and the shared stream code reconnects |
| `events query` | `GET /events/api/events`, repeated per page | `--since`, `--until` (relative times; no `until` in the API: a cursor is made from it), `--limit` over pages | none | yes: `{events, truncated, window}`; order reversed, two fields removed, payload parsed | - | read | hand-written | until change M: a window search that takes relative since/until and a limit, and answers `{events, truncated, window}` oldest first with payload as JSON |

## observe

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `observe` | WebSocket `/observability/stream` | `--filter` (own grammar, repeatable) | none | no with `-o json` (one frame per line) | reconnect notes on stderr; pings; exit 1 or 2 by cause | no tool | hand-written | WebSocket with a subscribe frame, filter grammar, pings and reconnect |
| `observe query` | `POST /observability/api/telemetry/records/search` | `--filter` (own grammar turned into the body), `--since`, `--until` (relative times) | none | yes: `bufferedSince` removed, `window` added | answer-dependent stderr note when the buffer does not reach back; 400 gives exit 2 | read | hand-written | until change M: a search that takes the filter as text and relative times, and answers `{records, truncated, window, note}`. The note then moves into the answer |
| `observe sources` | `GET /observability/api/telemetry/sources` | - | none | no | - | read | generated | - |
| `observe errors` | `GET /observability/api/telemetry/errors` | `--source`, or `--repository-id` with `--workspace-id` (one of the two is required: checked here) | none | no | text counts spans and logs and picks a first message | read | hand-written | until change S: answer 400 when no bucket is named; today the service answers an empty list |
| `observe slow-spans` | `GET /observability/api/telemetry/slow-spans` | `--source`, or `--repository-id` with `--workspace-id` (one of the two is required: checked here) | none | no | - | read | hand-written | until change S: the same 400 as `observe errors` |
| `observe metrics` | `GET /observability/api/telemetry/metrics`; with `--history` `GET /observability/api/telemetry/metrics/series` | `--source`, or `--repository-id` with `--workspace-id` (one of the two is required: checked here); `--history` (chooses the operation, needs `--name`); `--attr` (only with `--history`) | none | no | - | read | hand-written | until change M: one operation for both forms, plus the 400 without a bucket |
| `observe issues list` | `GET /observability/api/error-issues` | - | none | no | lower-case `--state` works: the service raises it | read | generated | - |
| `observe issues show` | `GET /observability/api/error-issues/{fingerprint}`; `GET /projects/api/projects/{project}/work?errorIssue=` | `--project` (default qits) | none | yes: `{issue, tickets}` | when the tickets cannot be read: stderr note, tickets null, exit 0 | read | hand-written | joins two services and tolerates one failing. Without the tickets it is generated |
| `observe issues dismiss` | `POST /observability/api/error-issues/{fingerprint}/dismiss` | an upper-case fingerprint is lowered by the CLI; the service answers 400 for one | none | no | table: a fixed sentence | write | generated | - |
| `observe rules list` | (project) `GET /observability/api/rules` | `--project` (id, or slug or name looked up) | none | no | - | read | hand-written | until change S: `project` accepts slug and name; the service compares it with the id only |
| `observe rules show` | `GET /observability/api/rules/{repositoryId}/{ruleId}` | - | none | no | table: three blocks | read | generated | - |
| `observe memory` | `GET /observability/api/memory`; with `--limits` `GET /maintenance/api/memory-limits` | `--limits` (chooses the service), `--service` (filters `decisions` here with `--limits`), `--repository` (only with `--limits`), `--days` (not with `--limits`) | none | yes with `--limits` and `--service`: other decisions removed | table: it computes percentages and unknown values | read | hand-written | one flag chooses between two services. Split in two, `observe memory` is generated and `maintenance memory-limits` needs an `application` parameter (change S) |

## wait

The holder chooses one of three routes: `/workspaces/api/agents/{agentId}/waits`, `/workspaces/api/desks/{projectId}/waits` or `/workspaces/api/project-agent/waits`. It comes from `--agent`, `--desk` (a name), `QITS_AGENT_ID`, `QITS_DESK_PROJECT`, else the token.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `wait` | POST ...`/waits` | `--when` has its own grammar; `--after` and `--until` become an ISO timeout, `--until` from the clock | none | no | BROKEN in the answer is exit 1 with the reason; the text depends on the state | write | hand-written | the `--when` grammar, a timer from the clock, the choice of three operations and an exit code from the answer. Moving all of it to the service would be L |
| `wait branch` | POST ...`/waits` | work comes from `ticket/<id>` or `epic/<id>`; `--timeout` takes 2h; two ignored options | none | no | BROKEN in the answer is exit 1; subjectError is a stderr warning | write | hand-written | until change M: one `POST /waits` that works out the holder from agent, desk or the token and from the branch name; timeout accepts 2h; a wait that is broken at once is refused with an error status |
| `wait release-request` | POST ...`/waits` | `--timeout` takes 2h; a uuid is lower-cased | none | no | BROKEN in the answer is exit 1; subjectError is a stderr warning | write | hand-written | until change M: one `POST /waits` that works out the holder from agent, desk or the token; the rest as wait branch |
| `wait work` | GET projects work item; GET projects archetypes; POST ...`/waits` | `--status` repeats and becomes a selection on the item id; `--timeout` takes 2h | none | no | BROKEN in the answer is exit 1; a status outside the lifecycle is refused (exit 2) | write | hand-written | until change M: the same `POST /waits`, with a preset `{work item, statuses}` that looks the item up and checks its lifecycle; the rest as wait branch |
| `wait list` | GET ...`/waits` | `--work` only narrows the project agent's list | none | yes for a project agent: filtered by state in the client and rebuilt | - | write (should be read) | hand-written | until change M: one `GET /waits` with agent, desk, work and any single state |
| `wait cancel` | DELETE ...`/waits/{waitId}` | - | none | no; a project agent's 204 prints nothing | - | write | hand-written | until change M: one `DELETE /waits/{waitId}` that finds the holder and answers the wait |

## workspaces

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `workspaces list` | (project and repository) `GET /workspaces/api/workspaces` | `--project` is only needed with a repository name | none | no | - | read | hand-written | until change S: `GET /workspaces` takes a repository name, with a project parameter |
| `workspaces show` | `GET /workspaces/api/workspaces/{id}`; `GET /workspaces/api/workspaces/{id}/agents` (table only) | - | none | no: json is only the first answer | a 404 of the second call is ignored | read | hand-written | until change S: table only: `GET /workspaces/{id}` returns its agents. The JSON is generated today |
| `workspaces active-process` | `GET /workspaces/api/workspaces/{id}/active-process` | - | none | no | - | read | generated | - |
| `workspaces start` | `POST /workspaces/api/workspaces/{id}/ensure-container` | - | none | no | the text depends on whether a process was started | write | generated | - |
| `workspaces stop` | `POST /workspaces/api/workspaces/{id}/stop-container` | - | none | no | - | write | generated | - |
| `workspaces recreate` | `POST /workspaces/api/workspaces/{id}/recreate-container` | - | none | no | the text depends on whether a process was started | write | generated | - |
| `workspaces log` | `GET /workspaces/api/technical-processes/{id}/events` (SSE, hidden: not in the spec) | - | none | yes: one line per frame, ping frames left out | ends at the done frame; a dropped stream is exit 1; text is formatted by frame kind | no tool | hand-written | a stream with logic: it drops pings, stops at done and tells a drop from an end. Would be plain if the service declared it and sent pings as SSE comments |
| `workspaces attach` | WebSocket `/workspaces/container/{slot}/terminal/commands/{id}` | - | text (the terminal) | has no json form | raw terminal, Ctrl-] detaches, reconnects | no tool | hand-written | a terminal |
| `workspaces items` | `GET /workspaces/api/work/workspaces` | - | none | no | - | read | generated | - |
| `workspaces history` | `GET /workspaces/api/work/{workRef}/workspaces` | - | none | no | - | read | generated | workRef already takes a qualified id |
| `workspaces agents refine` | `POST /workspaces/container/{workspaceId}/prompt-refinements` | - | none | no | blank notes are refused before sending | write | generated | in the spec of qits-workspace-godaemon |
| `workspaces agents sign-in status` | `GET /workspaces/container/{workspaceId}/agents/available` | - | none | no | - | read | generated | in the spec of qits-workspace-godaemon |
| `workspaces agents sign-in open` | `POST /workspaces/container/{workspaceId}/agents/sign-in`; with `--attach` also the terminal WebSocket | `--attach` opens a terminal | text (the terminal, with `--attach`) | no | - | write | hand-written | `--attach` needs a terminal. Without that option it would be generated |
| `workspaces agents plugins list` | `GET /workspaces/container/{workspaceId}/agent-plugins` | - | none | no | - | read | generated | in the spec of qits-workspace-godaemon |
| `workspaces agents plugins install` | `POST /workspaces/container/{workspaceId}/agent-plugins/{pluginId}/install` | - | none | no | - | write | generated | in the spec of qits-workspace-godaemon |

## targets

`--target` takes a name or an id. The `/docker/` routes take both today, the others only the id.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `targets list` | `GET /system/api/targets`; `GET /system/api/targets/capacity?slotType=RELEASE` (table only) | - | none | no | - | write (should be read) | hand-written | until change S: table only: return the number of queued release leases with the targets. The JSON is generated today |
| `targets show` | (target) `GET /system/api/targets/{id}`; `GET /system/api/targets/capacity?slotType=RELEASE` (table only) | - | none | no | - | write (should be read) | hand-written | until change S: `{id}` also takes the target's name; and return the queued release count |
| `targets create` | `POST /system/api/targets` | `--reserved-workspace` and `--reserved-desk` are nested body paths (fine) | none | no, but it holds the token | prints the install line with a one-time token on stdout, a note on stderr; exit 1 when the answer has no line | no tool | hand-written | a secret on stdout |
| `targets rotate-token` | (target) `POST /system/api/targets/{id}/registration-token` | no body at all without `--slots` | none | no, but it holds the token | prints the install line with a one-time token on stdout, a note on stderr | no tool | hand-written | a secret on stdout |
| `targets update` | (target) `PATCH /system/api/targets/{id}` | `none` becomes null in `--max-workspace`, `--max-desk`, `--node-memory-reserve`, `--slots`, `--release-memory`; on/off becomes a boolean in the three --*-mirror options; `--host-cleanup` is upper-cased | none | no | refuses an empty change before sending | write | hand-written | until change S: `{id}` also takes the target's name; the body accepts "none" for the five clearable fields and on/off for the mirrors; an empty change is a 400. Several small changes on one operation |
| `targets recalculate` | (target) `POST /system/api/targets/{id}/slots/recalculate` | - | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets reset-mirror` | (target) `POST /system/api/targets/{id}/node-mirror/reset` | `--mirror` is lower-cased | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets greenlight` | (target) `POST /system/api/targets/{id}/greenlight` | - | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets healthcheck` | (target) `POST /system/api/targets/{id}/healthcheck` | - | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets login-check` | (target) `POST /system/api/targets/{id}/login-check` | - | none | no | 202 without a body: json prints nothing | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets delete` | (target) `DELETE /system/api/targets/{id}` | - | none | 204: json prints nothing | - | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets leases` | (target) `GET /system/api/leases` | `--type` is slotType | none | no | - | write (should be read) | hand-written | until change S: the targetId query accepts a target name |
| `targets leases show` | `GET /system/api/leases/{id}` | - | none | no | a non-uuid is refused before sending (the service answers 404) | write (should be read) | generated | - |
| `targets leases end` | `DELETE /system/api/leases/{id}` | - | none | no | - | write | generated | reason is a query parameter |
| `targets sign-in` | `GET /system/api/targets`; `GET /system/api/targets/{id}`; `POST /system/api/targets/{id}/sign-ins`; `GET /system/api/targets/{id}/sign-ins/{signInId}` (polled); POST ...`/code`; DELETE ...`/sign-ins/{signInId}` | mode depends on `--target`, `--sign-in` and `--code`; `--timeout` is a client-side limit | text (asks for the browser code, one line) | has no json form | exit 1 on FAILED, EXPIRED, CANCELLED or timeout; the code is typed in | write | hand-written | interactive: polls, asks for a code, cancels on timeout |
| `targets docker ps` | `GET /system/api/targets/{id}/docker/containers` | - | none | no | - | write (should be read) | generated | the service takes the name |
| `targets docker inspect` | `GET /system/api/targets/{id}/docker/containers/{name}` | - | none | no (always json) | the service masks secrets | write (should be read) | generated | - |
| `targets docker logs` | `GET /system/api/targets/{id}/docker/containers/{name}/logs`; `GET /system/api/leases/{id}/logs` | `--target` with `<name>`, or `--lease` without it: the options choose the operation | none | has no json form (text) | the X-Qits-Truncated header becomes a stderr note | write (should be read) | hand-written | until change M: one logs operation that takes target and container, or lease; and the truncation told in the text, not a header |
| `targets docker exec` | `POST /system/api/targets/{id}/docker/containers/{name}/exec` | argv is everything after -- | none | no | the command's stderr goes to stderr; exit code is the answer's exitCode when 0..125, else 0; truncation note | write | hand-written | the exit code and the split of stdout and stderr come from the answer |
| `targets docker stop` | `POST /system/api/targets/{id}/docker/containers/{name}/stop` | - | none | no | - | write | generated | - |
| `targets docker rm` | `DELETE /system/api/targets/{id}/docker/containers/{name}` | - | none | no | - | write | generated | - |
| `targets docker volumes` | `GET /system/api/targets/{id}/docker/volumes`; with `--size` also `GET /system/api/targets/{id}/docker/volume-sizes` | `--size` adds a second call | none | yes with `--size`: sizeBytes and links are joined in by volume name | notes on stderr when sizes are cut off or cannot be read; that is not an error; the sizes call waits up to 150 s | write (should be read) | hand-written | until change S: `GET /docker/volumes` takes size=true and returns sizeBytes, links and why sizes are missing |
| `targets docker volume` | `GET /system/api/targets/{id}/docker/volumes/{name}` | - | none | no (always json) | - | write (should be read) | generated | - |
| `targets docker df` | `GET /system/api/targets/{id}/docker/disk-usage` | - | none | no | waits up to 150 s (default is 30 s) | write (should be read) | generated | the format needs a per-command time limit |
| `targets docker gc images` | `POST /system/api/targets/{id}/docker/gc/images` | `--no-dry-run` is a negated flag; `--keep` and `--keep-prefix` repeat | none | no; the table counts by reason | waits up to 620 s; `--min-age` is checked first (the service checks it too) | write | hand-written | until change S: a positive body field such as remove=true, unless the format gets negated flags; it needs a time limit |
| `targets docker gc volumes` | `POST /system/api/targets/{id}/docker/gc/volumes` | `--no-dry-run` is a negated flag | none | no; the table counts by reason | waits up to 620 s | write | hand-written | until change S: a positive body field such as remove=true, unless the format gets negated flags; it needs a time limit |
| `targets docker gc build-cache` | `POST /system/api/targets/{id}/docker/gc/build-cache` | `--no-dry-run` is a negated flag | none | no | waits up to 620 s | write | hand-written | until change S: a positive body field such as remove=true, unless the format gets negated flags; it needs a time limit |
| `targets docker audit` | `GET /system/api/targets/{id}/docker/audit` | - | none | no | - | write (should be read) | generated | - |
| `targets work-volumes list` | `GET /system/api/targets` (name lookup, and names for the table); `GET /system/api/work-volumes` | `--owner` is ownerApp | none | no | - | read | hand-written | until change S: the targetId query accepts a name, and each row returns targetName |
| `targets work-volumes purge` | `DELETE /system/api/work-volumes/{ownerApp}/{workKey}` | - | none | no | - | write | generated | two positionals |
| `targets swarm-services` | `GET /system/api/swarm/services` | - | none | no | - | read | generated | - |
| `targets usage` | `GET /system/api/targets/usage` | - | none | no | the table also prints unplacedQueued in a line below, and computed cells (percent, sizes) | read | generated | the table gets plain cells |
| `targets maintenance start` | (target) `POST /system/api/targets/{id}/maintenance` | `--until` and `--starts-at` take a duration (2h), `--until` counts from `--starts-at`; `--end-leases` becomes leases=END | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name; startsAt and until accept durations; a boolean endLeases |
| `targets maintenance end` | (target) `DELETE /system/api/targets/{id}/maintenance` | - | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets maintenance schedule add` | (target) `POST /system/api/targets/{id}/maintenance/schedules` | `--days` is split at commas and MON becomes MONDAY (the service takes both) | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name. `--days` needs a comma list in the format, or is repeated |
| `targets maintenance schedule list` | (target) `GET /system/api/targets/{id}/maintenance/schedules` | - | none | no | - | read | hand-written | until change S: `{id}` also takes the target's name |
| `targets maintenance schedule remove` | (target) `DELETE /system/api/targets/{id}/maintenance/schedules/{scheduleId}` | - | none | 204: json prints nothing | - | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets runner-image set` | (target) `PUT /system/api/targets/{id}/runner-image` | `--image` is body runnerImage | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name |
| `targets runner-image clear` | (target) `DELETE /system/api/targets/{id}/runner-image` | - | none | no | - | write | hand-written | until change S: `{id}` also takes the target's name |

## toggles

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `toggles list` | `GET /toggles/api/toggles` | - | none | no | the RULES column is the size of an array | read | hand-written | until the service's spec has the command |
| `toggles show` | `GET /toggles/api/toggles/{slug}` | - | none | no | - | read | hand-written | until the service's spec has the command |
| `toggles set-rules` | `PUT /toggles/api/toggles/{slug}/rules` | - | json | no | empty stdin prints a fixed example and exits 0; own sentences for 404 and 409 | write | hand-written | until the service's spec has the command |

## dns

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `dns records` | `GET /dns/api/records` | `--application` (filtered here) | none | no; the filter is ignored in JSON today | - | read | hand-written | until change S: an `application` query parameter |
| `dns shadow` | `GET /dns/api/shadow` | `--check` | none | no | exit 3 with `--check` when a change has no `expected`; text counts the changes | read | hand-written | the exit code depends on the answer. Without `--check` it is generated |

## certificate

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `certificate issue` | `POST /certificates/api/workload-certificates` | `--dir`, QITS_WORKLOAD_CERT_DIR | none | has no json form | makes a key and a CSR, writes three files | no tool | hand-written | client crypto and local files |
| `certificate keep` | `POST /certificates/api/workload-certificates`, again and again | `--dir`, QITS_WORKLOAD_CERT_DIR | none | has no json form | runs until stopped, with retries | no tool | hand-written | client crypto, local files, a loop |

## network-access

Each read adds a fixed hint when nothing answers.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `network-access up` | `GET /network-access/api/companion`; GET, `POST /network-access/api/peers...`; `GET /network-access/api/peers/{peerId}/tunnel`; POST ...`/claim` | `--name` defaults to the machine name | none | has no json form | makes a key, pulls and starts a container | no tool | hand-written | runs Docker, local files, several calls |
| `network-access down` | with `--revoke`: `POST /network-access/api/peers/{peerId}/revoke` | - | none | has no json form | - | no tool | hand-written | runs Docker, local files |
| `network-access status` | `GET /network-access/api/companion`; `GET /network-access/api/peers/{peerId}`; may do all of up | `--no-refresh` | none | has no json form | exit 1 when not set up, unhealthy or stale | no tool | hand-written | runs Docker, local files, may repair the connection |
| `network-access peers` | `GET /network-access/api/peers` | - | none | yes: the array is grouped into platform, cli and manual | - | read | hand-written | until change S: the service can answer the three lists, with management always filled in |
| `network-access nodes` | `GET /network-access/api/nodes` | - | none | no | - | read | generated | - |
| `network-access edge` | `GET /network-access/api/private-edge` | - | none | no | - | read | generated | - |
| `network-access config` | `GET /network-access/api/peers/{peerId}/config`, or with `--app` `GET /network-access/api/peers/{peerId}/app-config` | `--app` chooses the operation | none | has no json form (text) | no secret: the key is a placeholder | read | hand-written | until change S: `/config` takes app=true |
| `network-access delete-edge` | `DELETE /network-access/api/private-edges/{application}` | - | none | 204, no json form | - | write | generated | - |

## onboarding and offboarding

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `onboarding` | `POST /onboarding/redeem`, then the steps of network-access up | the token comes from `--token`, QITS_ONBOARDING_TOKEN or a hidden prompt | text (a hidden prompt) | has no json form | calls without a sign-in; makes a key; writes files | no tool | hand-written | a secret, a prompt, Docker and local files |
| `onboarding tokens mint` | `POST /onboarding/api/tokens` | `--kind` is upper-cased; `--target-id` exactly with kind target | none | no, but it holds the token | prints a one-time token on stdout, a note on stderr | no tool | hand-written | a secret on stdout |
| `onboarding tokens list` | `GET /onboarding/api/tokens` | the spec lists `--state` and `--kind` in upper case only; the service takes any case, so the generator must not check the enum before sending | none | no | - | read | hand-written | until its action is in the spec |
| `onboarding tokens revoke` | `DELETE /onboarding/api/tokens/{id}` | - | none | no | own texts for 404 and 409; the service's message replaces them | write | generated | the service's 404 and 409 messages say the same |
| `onboarding audit` | `GET /onboarding/api/audit` | - | none | no | - | read | generated | - |
| `offboarding` | `POST /network-access/api/peers/{peerId}/revoke`, plus Docker and local files | `--force`, `--dry-run` | text (asks for yes) | has no json form | - | no tool | hand-written | Docker, local files, a confirmation that lists a local plan |

## artifacts

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `artifacts baselines pull` | `GET /artifacts/api/repositories/{repo}/blobs/{id}` | all | none | - | the caller's own credential; no symbolic link, `..` or `.git` in a baseline's path; exit 1 refused, 2 could not ask | no tool | hand-written | downloads, checks and writes files |
| `artifacts apk list` | `GET /artifacts/api/repositories/apk/apks`; with `--name` `GET /artifacts/api/repositories/apk/apks/{apk}/versions` | `--name` (chooses the operation) | none | no | - | read | hand-written | until change M: one operation for both forms |
| `artifacts apk download` | GET ...`/apks/{apk}/versions`; `GET /artifacts/apk/{name}/{version}` | `--out`, `--version` (default: newest) | none | - | - | no tool | hand-written | picks the newest version, writes a file, checks its digest |
| `artifacts fetch deployed-pacts` | `GET /maintenance/api/deployed-pacts`; GET maven jar per pact | `--out` | none | yes: adds `files` to each pact and `out` | - | no tool | hand-written | downloads and unpacks jars into files; the contract tests of the Go services run it (qits-integrations-golib) |

## agents

`--work` replaces `<agent>` by the one active agent on that item; none or several is exit 1. Where the verdict is a change, `--work` can be an alias of `{id}` once the route takes a work item (409 when there are several agents).

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `agents list` | (project and work item) `GET /workspaces/api/agents` | `--project` takes a name, `--work` a qualified id; `--state` is upper-cased | none | no | - | read | hand-written | until change S: projectId accepts a name, workId a qualified id, and state any case (the service answers 404 for `active`) |
| `agents show` | `GET /workspaces/api/agents/{id}`; `--work` first looks up the agent | - | none | no | exit 1 when no or several agents fit | read | hand-written | until change S: `{id}` also takes a work item |
| `agents prompt` | `POST /workspaces/api/agents/{id}/prompt`; `--work` first looks up the agent | `--work` shifts the positionals | none | no | - | write | hand-written | with `--work` the first positional is no longer the agent but the next value: logic the format lacks. It becomes generated, change S, if the owner lets `--work` go here |
| `agents interrupt` | `POST /workspaces/api/agents/{id}/interrupt`; `--work` first looks up the agent | - | none | no | - | write | hand-written | until change S: `{id}` also takes a work item |
| `agents stop` | `POST /workspaces/api/agents/{id}/stop`; `--work` first looks up the agent | - | none | no | - | write | hand-written | until change S: `{id}` also takes a work item |
| `agents restart` | `POST /workspaces/api/agents/{id}/restart`; `--work` first looks up the agent | - | none | no | - | write | hand-written | until change S: `{id}` also takes a work item |
| `agents renew-token` | `POST /workspaces/api/agents/{id}/renew-token` with `{"force"}`; `--work` first looks up the agent | `--force` is the body's force | none | no | exit 1 when the answer's `oldTokenDeleted` is false (the old token is still valid at qits-idp; stderr says so), after the answer was printed | write | hand-written | until change S: `{id}` also takes a work item |
| `agents sessions` | `GET /workspaces/api/agents/{id}/sessions`; `--work` first looks up the agent | - | none | no | the table counts subagents | read | hand-written | until change S: `{id}` also takes a work item |
| `agents transcript` | `GET /workspaces/api/agents/{id}/sessions/{sessionId}/transcript`; `--work` first looks up the agent | `--work` shifts the positionals | none | no; the text form parses each line into turns | - | read | hand-written | with `--work` the first positional is no longer the agent but the next value: logic the format lacks. It becomes generated, change S, if the owner lets `--work` go here; the readable turns also need a field from the service |
| `agents chat` | `GET /workspaces/agent/{agentId}/log?channel=TRANSCRIPT`; `--work` first looks up the agent | channel is a constant | none | no; the text form sorts and parses the lines into turns | - | read | hand-written | until change M: declare this proxied agent operation in the workspaces spec (it is in none today), and accept a work item id; TRANSCRIPT the default channel; turns as text from the service |
| `agents attach` | WebSocket `/workspaces/agent/{agentId}/terminal`; `--work` first looks up the agent | - | text (the terminal) | has no json form | raw terminal | no tool | hand-written | a terminal |
| `agents files list` | `GET /workspaces/agent/{agentId}/files`; `--work` first looks up the agent | - | none | no | - | read | hand-written | until change M: declare this proxied agent operation in the workspaces spec (it is in none today), and accept a work item id |
| `agents files read` | `GET /workspaces/agent/{agentId}/files/content`; `--work` first looks up the agent | `--work` shifts the positionals | none | no | a binary file is named, not printed | read | hand-written | with `--work` the first positional is no longer the agent but the next value: logic the format lacks. It becomes generated, change S, if the owner lets `--work` go here; the operation is also in no spec (change M) |
| `agents files detect` | `GET /workspaces/agent/{agentId}/detection`; `--work` first looks up the agent | - | none | no | - | read | hand-written | until change M: declare this proxied agent operation in the workspaces spec (it is in none today), and accept a work item id |
| `agents discard` | `POST /workspaces/api/agents/{id}/discard`; `--work` first looks up the agent | - | none | no | - | write | hand-written | until change S: `{id}` also takes a work item |
| `agents draft show` | `GET /workspaces/api/agents/{id}/prompt-draft`; `--work` first looks up the agent | - | none | yes: a 404 becomes {"draft": null} with exit 0; the text form reads JSON inside the content string | - | read | hand-written | until change S: `{id}` also takes a work item; answer 200 with draft null when there is none; return the text as a field |
| `agents draft save` | `PUT /workspaces/api/agents/{id}/prompt-draft`; `--work` first looks up the agent | `--work` shifts the positionals; the text becomes content, a JSON string {text, picked: []}, and serializedPrompt | none | no | - | write | hand-written | with `--work` the first positional is no longer the agent but the next value: logic the format lacks. It becomes generated, change S, if the owner lets `--work` go here; the body must then also accept plain text |
| `agents draft discard` | `DELETE /workspaces/api/agents/{id}/prompt-draft`; `--work` first looks up the agent | - | none | 204: json prints nothing | - | write | hand-written | until change S: `{id}` also takes a work item |
| `agents claude hook work-links` | `GET /projects/api/projects`, in a detached process | hidden `--refresh` | json (a Claude event) | makes its own json for Claude | cache and state files; always exit 0 | no tool | hand-written | client logic, local files, starts a process |
| `agents claude statusline work-items` | GET projects work item for each id, in a detached process | hidden `--refresh` | json (the Claude status line) | has no json form | reads the transcript file, cache files; always exit 0 | no tool | hand-written | client logic, local files, starts a process |

## agent-mcp

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `agent-mcp credentials list` | `GET /projects/api/agent-mcp-catalog/credentials` | - | none | no | the answer holds no values | read | generated | - |
| `agent-mcp credentials set` | `PUT /projects/api/agent-mcp-catalog/credentials/{key}` | stdin is body field value | text, one trailing line break removed; a terminal or empty stdin is exit 2 | no | secret on stdin, never printed; the answer does not hold it | write | generated | text stdin into one body field |
| `agent-mcp credentials delete` | `DELETE /projects/api/agent-mcp-catalog/credentials/{key}` | - | none | yes: `-o json` is ignored, it prints "deleted" | - | write | generated | `-o json` would start to print the answer |

## Commands that leave qits

The commands of release builds go to `qits-release-cli` (epic qits-4668). None is an MCP tool. The `artifacts` ones take their credential from `QITS_PUBLISH_TOKEN_COMMAND` or `QITS_PUBLISH_TOKEN` and exit 1 when refused, 2 when they could not ask.

| Command | Operations | What it does beyond the calls | Goes to |
|---|---|---|---|
| `database diagram` | - | reads compiled classes, writes files; `--check` sets the exit code | qits-release-cli |
| `contracts coverage` | - | compares two local files; exit 3 depends on the result | qits-release-cli |
| `artifacts publish maven` | content hash reads; GET and `PUT /artifacts/maven/...` | builds and hashes local files, compares, uploads | qits-release-cli |
| `artifacts publish npm` | artifacts: GET packument; PUT package; PUT dist-tag | packs and hashes a local directory, compares, uploads | qits-release-cli |
| `artifacts publish npm plan` | `GET /artifacts/npm/npm/{package}` | compares versions and prints one word; retired, so it is not ported | nowhere |
| `artifacts publish npm dist-tag` | `PUT /artifacts/npm/npm/-/package/{package}/dist-tags/{tag}` | CI credential and own exit codes; otherwise one operation | qits-release-cli |
| `artifacts publish go` | artifacts: content hash reads; PUT .mod and .zip | packs and hashes a local directory, uploads | qits-release-cli |
| `artifacts publish contract` | artifacts: as maven, npm or go | packs local files, compares, uploads | qits-release-cli |
| `artifacts publish contract-docs` | version reads; `PUT /artifacts/docs/docs/{site}/-/{version}` | builds a bundle from local files and version reads | qits-release-cli |
| `artifacts publish sbom submit` | PUT, `GET /artifacts/sboms/{packageType}/{packageName}/-/{version}` | uploads a local file; compares digests when taken | qits-release-cli |
| `artifacts publish sbom from-dockerfile` | - | reads Dockerfiles, writes a file | qits-release-cli |
| `artifacts publish docs submit` | `GET /artifacts/docs/docs/{site}`; PUT .../-/{version} | packs or reads local files, compares, uploads | qits-release-cli |
| `artifacts publish changelog` | projects, release, artifacts: release request and ticket reads; docs reads; PUT docs | event payload, several reads, builds and uploads a bundle | qits-release-cli |
| `artifacts publish daemon submit` | PUT, `HEAD /artifacts/daemons/{daemon}/{version}` | uploads a local file; compares digests on 409 | qits-release-cli |
| `artifacts publish exists` | artifacts: HEAD or GET per type | the type chooses the operation; the exit code is the answer | qits-release-cli |
| `artifacts baselines push` | HEAD, `POST /artifacts/api/repositories/{repo}/blobs` | hashes local files, uploads, writes references | qits-release-cli |
| `changelog bump-message` | artifacts: docs, maven-metadata and packument reads | event payload, local files, many reads, builds a text | qits-release-cli |

## New commands for landing app actions

The landing app calls these operations, and no command offers them (`contracts.mirror` in `.config/qits/release.yml`).

| Service | Operation | Command | Options | MCP | Verdict | Note |
|---|---|---|---|---|---|---|
| qits-artifacts-goservice | `listDaemonVersions` | `artifacts daemon versions` | `--name` | read | generated | `repo` fixed to daemons |
| qits-artifacts-goservice | `listDocsVersionSummaries` | `artifacts docs versions` | `--site` | read | generated | `repo` fixed to docs |
| qits-artifacts-goservice | `listImages` | `artifacts image list` | - | read | generated | `repo` fixed to qits |
| qits-artifacts-goservice | `listImageTagSummaries` | `artifacts image tags` | `--name` | read | generated | `repo` fixed to qits |
| qits-artifacts-goservice | `listImageManifestSummaries` | `artifacts image manifests` | `--name` | read | generated | `repo` fixed to qits |
| qits-artifacts-goservice | `listMavenVersionSummaries` | `artifacts maven versions` | `--name` `<groupId:artifactId>` | read | generated | `repo` fixed to maven |
| qits-artifacts-goservice | `listNpmVersionSummaries` | `artifacts npm versions` | `--name` | read | generated | `repo` fixed to npm |
| qits-artifacts-goservice | `listSbomVersions` | `artifacts sbom versions` | `--type`, `--name` | read | generated | what the store holds; `maintenance sbom versions` shows what was read |
| qits-artifacts-goservice | `listMirrorRepositories` | `artifacts mirror repositories` | - | read | generated | - |
| qits-artifacts-goservice | `listMirrorRepositoryPackages` | `artifacts mirror packages` | `--repository` | read | generated | - |
| qits-artifacts-goservice | `listMirrorUpstreams` | `artifacts mirror upstreams` | - | read | generated | - |
| qits-deployments-goservice | `listDeploymentRequests` | `deployments requests list` | `--project`, `--repository`, `--version`, `--application`, `--environment`, `--variants` | read | change S | accept project, repository and environment names |
| qits-deployments-goservice | `getDeploymentRequest` | `deployments requests show` | `--request` | read | generated | - |
| qits-deployments-goservice | `listEnvironments` | `deployments environments` | - | read | generated | - |
| qits-events-goservice | `getEvent` | `events show` | `<id>` | read | generated | `payload` stays a string, unlike `qits events` |
| qits-events-goservice | `listEventNames` | `events names` | - | read | generated | - |
| qits-githost-goservice | `getRaw` | `repositories raw` | `--project`, `--repository`, `--path`, `--rev`, `--out` `<file>` | read | hand-written | binary: writes a file |
| qits-githost-goservice | `getRepository` | none | - | - | - | `repositories branches` lists the branches; add the default branch there |
| qits-githost-goservice | `getRepositoryFile` | `repositories file` | `--project`, `--repository`, `--path`, `--rev` | read | change S | accept a repository name with its project; declare the answer in the spec |
| qits-githost-goservice | `getRepositoryTree` | `repositories tree` | `--project`, `--repository`, `--rev` | read | change S | accept a repository name with its project; declare the answer in the spec |
| qits-githost-goservice | `listRepositories` | `repositories stored` | - | read | generated | what the git host stores; `repositories list --all` shows the records |
| qits-githost-goservice | `listTags` | `repositories tags` | `--project`, `--repository`, `--limit` | read | change S | accept a repository name with its project; declare the answer in the spec |
| qits-maintenance-goservice | `getRepository` | `maintenance repositories show` | `<repository>` | read | generated | - |
| qits-maintenance-goservice | `getRepositoryDownstream` | `maintenance repositories downstream` | `<repository>` | read | generated | - |
| qits-maintenance-goservice | `listRepositoryDependents` | `maintenance repositories dependents` | `<repository>` | read | generated | - |
| qits-maintenance-goservice | `listRepositories` | none | - | - | - | the landing app calls it no more |
| qits-maintenance-goservice | `listDependencies` | `maintenance dependencies list` | `--kind`, `--name` `<glob>` | read | generated | - |
| qits-maintenance-goservice | `listDependencyDependents` | `maintenance dependencies dependents` | `--ecosystem`, `--name`, `--all` | read | generated | - |
| qits-observability-goservice | `getTelemetryStore` | `observe store` | - | read | generated | - |
| qits-observability-goservice | `getTelemetryTrace` | `observe traces show` | `<traceId>`, `--source`, `--repository-id`, `--workspace-id` | read | change S | 400 without a bucket |
| qits-observability-goservice | `listTelemetryTraces` | `observe traces list` | `--source`, `--repository-id`, `--workspace-id`, `--service`, `--since-minutes`, `--threshold-ms`, `--sort`, `--limit` | read | change S | 400 without a bucket |
| qits-observability-goservice | `searchTelemetryLogs` | none | - | - | - | `observe query --filter "kind=log ..."` covers it |
| qits-projects-goservice | `getProject` | `projects show` | `--project` | read | change S | accept slug and name |
| qits-projects-goservice | `listProjectWorkBriefs` | none | - | - | - | a page helper for link titles; `work details` and `work list` cover it |
| qits-projects-goservice | `listWorkDossierAssets` | `work dossier assets` | `--entity` | read | generated | - |
| qits-projects-goservice | `listWrapperClosings` | `projects wrapper-closings` | `--project` | read | generated | takes id or slug; a name needs S |
| qits-projects-goservice | `reprioritizeWork` | `work rank` | `--entity`, `--above` or `--below` | write | generated | as `ideas rank` |
| qits-projects-goservice | `startAgent` | `projects agents start` | `--project`, `--name` | write | change S | accept slug and name for the project |
| qits-release-service | `getReleaseRequestApprovalEligibility` | `release-request eligibility` | `--request` | read | change S | find the request by its own id, without the repository |
| qits-release-service | `getReleaseRequestArtifacts` | `release-request artifacts` | `--request` | read | change S | find the request by its own id, without the repository |
| qits-release-service | `listReleaseRequestChanges` | `release-request changes` | `--request` | read | change S | find the request by its own id, without the repository |
| qits-release-service | `getReleaseRequestChangeDiff` | `release-request changes diff` | `--request`, `--path` | read | change S | find the request by its own id, without the repository |
| qits-release-service | `getReleaseRequestSubmoduleChanges` | `release-request changes submodule` | `--request`, `--path` | read | change S | find the request by its own id, without the repository |
| qits-release-service | `getReleaseRequestSubmoduleChangeDiff` | `release-request changes submodule-diff` | `--request`, `--path`, `--file` | read | change S | find the request by its own id, without the repository |
| qits-release-service | `setReleaseSourcePriority` | `release-request set-priority` | `--request`, `--branch`, `--priority` | write | change S | find the request by its own id, without the repository |
| qits-release-service | `waiveReleaseRequestAutomations` | `release-request waive-automations` | `--request`, `--sha`, `--reason` | write | change S | find the request by its own id, without the repository. Ask for confirmation |
| qits-system-goservice | `openTerminal` | `swarm attach` | `--container`, `--shell` | no tool | hand-written | one command opens, attaches and closes; needs a terminal; not a tool |
| qits-system-goservice | `closeTerminal` | none | - | - | - | part of `swarm attach` |
| qits-system-goservice | `getTerminal` | none | - | - | - | part of `swarm attach` |
| qits-system-goservice | `getContainerLogs` | `swarm containers logs` | `--node`, `--container`, `--tail` | read | generated | prints the field `text` |
| qits-system-goservice | `getSwarmConfig` | `swarm configs show` | `--config` | read | generated | - |
| qits-system-goservice | `listSwarmConfigs` | `swarm configs list` | - | read | generated | - |
| qits-system-goservice | `listSwarmNodes` | `swarm nodes list` | - | read | generated | - |
| qits-system-goservice | `getSwarmNode` | `swarm nodes show` | `--node` | read | generated | - |
| qits-system-goservice | `listSwarmNodeTasks` | `swarm nodes tasks` | `--node` | read | generated | - |
| qits-system-goservice | `getSwarmService` | `swarm services show` | `--service` | read | generated | the list stays `targets swarm-services` |
| qits-system-goservice | `listSwarmSecrets` | `swarm secrets list` | - | read | generated | names only |
| qits-system-goservice | `listNodeContainers` | `swarm containers list` | `--node`, `--all` | read | generated | - |
| qits-system-goservice | `listNodeImages` | `swarm images list` | `--node` | read | generated | - |
| qits-system-goservice | `listNodeNetworks` | `swarm networks list` | `--node` | read | generated | - |
| qits-system-goservice | `listNodeVolumes` | `swarm volumes list` | `--node` | read | generated | - |
| qits-system-goservice | `getTargetHealth` | `targets health` | `--target` | read | change S | accept the target name; declare the answer in the spec |
| qits-system-goservice | `getTargetInstallScript` | none | - | - | - | `targets create` prints the line that fetches and runs it |
| qits-workspace-godaemon | `detect` | none | - | - | - | `agents files detect` exists |
| qits-workspace-godaemon | `listFiles` | none | - | - | - | `agents files list` exists |
| qits-workspace-godaemon | `readFile` | none | - | - | - | `agents files read` exists |
| qits-workspace-godaemon | `getCommandLog` | none | - | - | - | `agents chat` reads the log of the agent's last command |
| qits-workspaces-goservice | `getAgentActiveProcess` | `agents active-process` | `<agent>` | read | change S | accept what `agents show` accepts for an agent; as `workspaces active-process` |

`listBumps` and `listPendingBumps` of qits-maintenance are gone from the service and from the landing app, so they get no command.
