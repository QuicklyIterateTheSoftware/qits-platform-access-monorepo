# Commands of the qits CLI

This list says for each `qits` command which operations it calls and whether it can come from a service's spec (epic qits-4393). Read it before you annotate a spec or move a hand-written command into one.

All commands are in Go since 2026-12-22; the Java CLI is gone. "Today" and "differs" speak of the Java CLI.

A test holds the verdicts and their numbers to the commands `qits` has.

## Verdicts

| Verdict | Meaning | Commands |
|---|---|---|
| generated | One operation. Its options are parameters or body fields, and the JSON passes through. | 367 |
| hand-written | Needs logic, a local file, a program, a terminal, a secret on stdout, or more than a plain stream. | 104 |
| hand-written, "until ..." | Generated once the service has the named change. S: a parameter, a name beside an id, or a returned field (0). M: one new combined operation (2). L: more (2). Or its spec only lacks the command (2). | 6 |
| change S, M, L | Not there yet: generated once the service has the named change. | 10 |
| planned | Not there yet: will be hand-written. | 1 |

`qits` has 477 commands, 11 more are planned, and 17 [left it](#commands-that-leave-qits).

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
- `release-request approve` and `decline` without `--sha` judge the fold that is there when the call arrives.
- A service takes a logical id (`qits-123`, a slug, a name) wherever the thing has one. Events and the like keep their technical id.

What follows from generating a command: an unknown name is the service's 404 with exit code 1, a call that answers nothing (HTTP 204) prints nothing with `-o json`, and a table is plain columns.

## What the format must also express

- a flag that sends a fixed or a negated value: `work block`, `work unblock`, `release-request hold-deploy --off`, `targets docker gc ... --no-dry-run`
- a default that differs from the service's: `orchestrator run` sends `bodies=false`
- a comma list: `targets maintenance schedule add --days`
- exactly one of several options: `ideas rank`
- positional words joined into one field: `projects desk prompt`, `projects agents prompt`
- a word that stands for null or a boolean, a text that a blank clears, and at least one change: `targets update`
- a time limit per command: `targets docker df`, `targets docker gc ...`
- a stderr note when the answer says `truncated`: `repositories commits`, `commit-changes`, `commit-diff`
- enum values in any case, when the service takes them: `users invitations list`
- operations from the spec of `qits-workspace-godaemon`: `workspaces agents ...`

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
| `worktree take` | `GET /workspaces/api/agents/me`; projects, release: item read and assign; branch deliveries; for a given-up branch githost: whether it is gone | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | git worktrees; several calls |
| `worktree create` | projects, release: item read; branch deliveries; for a given-up branch githost: whether it is gone | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | git worktrees; several calls |
| `worktree remove` | - | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | local git |
| `worktree finish` | projects, release, githost, events: item read; branch deliveries; branch reads; a request's commits; for a given-up branch whether it is gone; for a PUSHED one the event of its deletion | all; also QITS_WORKTREE_COMMANDS | none | - | refusal reasons on stderr; exit depends on the answers | no tool | hand-written | local git compared with item status and deliveries |
| `worktree show` | - | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | local git |
| `worktree drop-artifact` | - | all; also QITS_WORKTREE_COMMANDS | none | - | - | no tool | hand-written | deletes files in a local Maven repository |

## projects

`--project` takes a slug, name or id, and so do the routes.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `projects list` | `GET /projects/api/projects` | - | none | no | - | read | generated | - |
| `projects delivery` | `GET /projects/api/projects/{projectId}/delivery` | - | none | no | - | read | generated | - |
| `projects desk prompt` | `POST /projects/api/projects/{projectId}/front-desk/prompt` | the positional words are joined with spaces into body text | none | no | - | write | generated | - |
| `projects desk answer` | `GET /projects/api/projects/{projectId}/front-desk/last-answer` | - | none | no | table: fields, then the text | read | generated | - |
| `projects desk triggers` | `GET /projects/api/projects/{projectId}/desk-triggers` | - | none | no | table: event count | read | generated | - |
| `projects desk conversation cancel` | `DELETE /projects/api/projects/{projectId}/front-desk/conversation` | - | none | no | - | write | generated | - |
| `projects desk conversation new` | `POST /projects/api/projects/{projectId}/front-desk/conversation` | - | none | no | - | write | generated | - |
| `projects desk conversation show` | `GET /projects/api/projects/{projectId}/front-desk/conversation` | - | none | no | - | read | generated | - |
| `projects desk harness` | `PUT /projects/api/projects/{projectId}/front-desk/harness` | - | none | no | - | write | generated | without a value it changes nothing and shows the harness (qits-5859) |
| `projects desk opening` | `GET /projects/api/projects/{projectId}/desk-opening` | - | none | no | - | read | generated | - |
| `projects agents list` | `GET /projects/api/projects/{projectId}/agents` | - | none | no | - | read | generated | - |
| `projects agents prompt` | `POST /projects/api/projects/{projectId}/agents/{name}/prompt` | the positional words are joined with spaces into body text | none | no | - | write | generated | - |
| `projects agents answer` | `GET /projects/api/projects/{projectId}/agents/{name}/last-answer` | - | none | no | table: fields, then the text | read | generated | - |
| `projects refinements` | `GET /projects/api/refinements` | - | none | no | - | read | generated | the rooms of all projects; `project` narrows them |
| `projects agent-capabilities` | `GET /projects/api/agent-capabilities` | - | none | no | table: models joined in one cell | read | generated | - |
| `projects reconcile` | `POST /projects/api/projects/{projectId}/reconcile` | - | none | no | - | write | generated | - |

## images

A project's image store (qits-5210): PNG, JPEG, GIF and WebP up to 5 MiB, readable by the project's signed-in readers only. `GET /projects/api/images/{id}/content` serves the bytes and makes no command of its own.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `images add` | `POST /projects/api/projects/{projectId}/images` | - | JSON body (`dataBase64`, `label`); schema when empty | no | - | write | generated | - |
| `images show` | `GET /projects/api/images/{id}` | - | none | no | - | read | generated | - |
| `images delete` | `DELETE /projects/api/images/{id}` | - | none | no | - | write | generated | - |
| `images upload` | `POST /projects/api/projects/{projectId}/images` | `<file>`, `--label` (default: the file's name) | none | no | prints the `markdown` line without -o json; a file over 5 MiB is refused before it is read or sent; a missing, unreadable file or a directory is exit 2 | no tool | hand-written | reads a local file and base64-encodes it into the body that `images add` takes on stdin |
| `images download` | `GET /projects/api/images/{id}/content` | `<id-or-url>`, `--out` (default: `./<id>.<type>`) | none | - | takes an id or the image's URL on the platform's own projects host, and refuses any other host or path before anything is sent | no tool | hand-written | the operation answers raw bytes, which a generated command does not write; it writes a file |

## repositories

`--repository` takes a name or an id, `--project` a slug or an id. The git host looks them up; it holds no project's display name.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `repositories list` | (project) `GET /githost/api/projects/{project}/repositories`; `GET /githost/api/repository-records` (`--all`) | `--all` chooses the operation and excludes `--project`; `--archived` adds rows | none | yes: archived repositories left out unless `--archived` | table: hint on stdout with a prefilled GitHub token link, computed from the answer | read | hand-written | `--all` and `--project` have two answers with different fields, archived ones show only when asked, and the token hint is computed |
| `repositories create` | `POST /githost/api/projects/{project}/repositories` | - | none | no | - | write | generated | `{project}` takes the slug; the archetype in any case |
| `repositories delete` | `DELETE /githost/api/repositories/{repoId}` | - | none | no | - | write | generated | `{repoId}` takes the name with `project` |
| `repositories reconcile` | `POST /githost/api/projects/{project}/repositories/reconcile` | - | none | no | - | write | generated | `{project}` takes the slug |
| `repositories archive` | `POST /githost/api/repositories/{repoId}/archive` | - | none | no | - | write | generated | `{repoId}` takes the name with `project` |
| `repositories unarchive` | `POST /githost/api/repositories/{repoId}/unarchive` | - | none | no | - | write | generated | `{repoId}` takes the name with `project` |
| `repositories restore` | `POST /githost/api/projects/{project}/repositories/restore` | - | none | no | - | write | generated | `{project}` takes the slug; the archetype in any case |
| `repositories branches` | `GET /githost/api/repositories/{repoId}/branches` | - | none | no | - | read | generated | `{repoId}` takes the name with `project` |
| `repositories commits` | `GET /githost/api/repositories/{repoId}/commits` | - | none | no | stderr note when truncated is true | read | generated | `{repoId}` takes the name with `project` |
| `repositories commit-changes` | `GET /githost/api/repositories/{repoId}/commits/{commitHash}/changes` | `--commit` is commitHash | none | no | stderr note when truncated is true | read | generated | `{repoId}` takes the name with `project` |
| `repositories commit-diff` | `GET /githost/api/repositories/{repoId}/commits/{commitHash}/diff` | `--commit` is commitHash | none | no | stderr note when truncated is true | read | generated | `{repoId}` takes the name with `project` |
| `repositories commit-subjects` | `GET /githost/api/repositories/{repoId}/commit-subjects` | - | none | no | the table lists the commits that fit no form; the counts are in the JSON | read | generated | `{repoId}` takes the name with `project` |
| `repositories remote-login` | (project, repository) `WS /githost/api/repositories/{repoId}/remote-login` (not in the spec); `POST /githost/api/projects/{project}/repositories/backup-sync`; `GET /githost/api/projects/{project}/repositories` | `--repository` defaults to the project's wrapper repository | terminal | no JSON output | exit code from the terminal session; stderr note on detach | no tool | hand-written | attaches a terminal over a WebSocket, then starts the backups and reports them |
| `repositories backup show` | `GET /githost/api/projects/{project}/backup-address` | - | none | no | - | read | generated | `{project}` takes the slug |
| `repositories backup set` | `PUT /githost/api/projects/{project}/backup-address` | - | none | no | stderr note without `--confirm`: nothing was changed | write | generated | `{project}` takes the slug |
| `repositories backup remove` | `DELETE /githost/api/projects/{project}/backup-address` | - | none | no | stderr note without `--confirm`: nothing was changed | write | generated | `{project}` takes the slug |
| `repositories backup reset` | `POST /githost/api/repositories/{repoId}/backup-reset` | `--reason` is required here, optional in the spec | none | no | - | write | generated | `{repoId}` takes the name with `project` |
| `repositories loc` | `GET /githost/api/loc` | - | none | no | the table has the number of languages, the JSON the lines of each | read | generated | an entry answers the repository's name |

## work

`--entity` is the path parameter `qualifiedId`.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `work list` | `GET /projects/api/projects/{project}/work`; `GET /projects/api/work` (`--assigned-to-me` or `--archetype ISSUE`, without `--project`); `GET /workspaces/api/agents/me` (`--assigned-to-me`, or no `--project` with `--unassigned`) | `--by-priority` sends order=priority; `--assigned-to-me` sends assigneeId=`<own id>` and active=true, and covers all projects; `--project` may be left out for an agent | none | no | a 404 of agents/me is reworded, exit 2; a 404 or 405 of the list of every project, or an answer without `entities`, is exit 1; table: columns appear only when used; stderr note when the answer says `truncated` | read | hand-written | which list, and which other options, depends on the caller, whom qits-workspaces knows; a filter for "me" would need an operation of its own in the service |
| `work orphaned` | `GET /projects/api/projects/{project}/work/orphaned` | - | none | no | - | read | generated | - |
| `work queue` | `GET /projects/api/work/queue` | - | none | no | the table has what comes next, and below it stand the harnesses of new workers, the next worker and when it comes, and the quota of each provider; the other settings, the workers and what is left alone are in the JSON | read | generated | - |
| `work queue set` | `PATCH /projects/api/work/queue` | - | none | no | sends only the options given; `--harnesses CLAUDE,AGY` lets new workers take turns in that order | write | generated | - |
| `work details` | `GET /projects/api/work/{qualifiedId}`; `GET /projects/api/work/{qualifiedId}/comments`; `GET /projects/api/work/{qualifiedId}/children`; `GET /projects/api/projects/{project}/work?supersededBy=` (the item's project first, then each other one); `GET /projects/api/projects` | - | none | yes: `{entity, comments, children, supersedes}` built from several answers | stderr note and no "supersedes" when a project cannot be asked; table: sections | read | hand-written | several answers in one, shown as sections with the description and the comments: the format has no nested text, so a generated screen would lose them |
| `work create` | `POST /projects/api/work`; `GET /projects/api/work/archetypes/{archetype}/schemas/create` (empty stdin) | `--archetype` is written into the stdin body; refused when the body names another one | json; empty prints the schema of that archetype from the service | no | the usage text is printed with the schema; table: more than plain columns | write | hand-written | empty stdin calls a second operation chosen by `--archetype`, and option and body are checked against each other. Sending alone would be generated |
| `work schema` | `GET /projects/api/work/archetypes/{archetype}/schemas/{door}` | `--for` is door | none | no | prints the JSON schema | read | generated | the fields that `work create`, `work update` and `work transition` take differ for each type |
| `work update` | `PATCH /projects/api/work/{qualifiedId}` | - | json, schema when empty | no | `--overwrite-assignee` is a query parameter; `work schema` shows the fields of one type | write | generated | in Go until qits-5133 |
| `work replace` | `PUT /projects/api/work/{qualifiedId}` | - | json, schema when empty | no | table: conditional columns | write | generated | - |
| `work transition` | `GET /projects/api/work/{qualifiedId}`; `GET /projects/api/work/archetypes/{archetype}/schemas/transition`; `POST /projects/api/work/transition` | `--archetype` and `--entity` build the body {`<entity>`: state}; `--map` sends stdin as the whole body and excludes both; `--overwrite-assignee` sends overwriteAssignee=true | json; empty prints schema, missing and dropped fields | no with `-o json` (the map); the table shows the one item | stderr names the dropped fields, depends on the answer; exit 1 when the item's repository has no name to send back | write | hand-written | reads the item, merges the patch into it, drops fields the target schema lacks, then sends |
| `work status` | `GET /projects/api/work/{qualifiedId}`; `GET /projects/api/work/archetypes`; `POST /projects/api/work/{qualifiedId}/status` | - | json; empty prints a schema built from the legal moves of the item | no | exit 2 when the archetype has no lifecycle (depends on the answer) | write | hand-written | builds the schema from the registry and the item's status, and reads both before each send. Sending alone would be generated |
| `work block` | `POST /projects/api/work/{qualifiedId}/blocked` | fixed body value blocked=true; `--reason` required here, optional in the spec | none | no | - | write | generated | one operation with a fixed body value |
| `work unblock` | `POST /projects/api/work/{qualifiedId}/blocked` | fixed body value blocked=false | none | no | - | write | generated | one operation with a fixed body value |
| `work branch give-up` | `POST /projects/api/work/{qualifiedId}/given-up-branches` | - | none | no | - | write | generated | - |
| `work attachments list` | `GET /projects/api/work/{qualifiedId}/attachments` | - | none | no | metadata only, never bytes | read | generated | - |
| `work attachments show` | `GET /projects/api/work/{qualifiedId}/attachments/{attachmentId}` | `--attachment` is attachmentId | none | no | metadata and download hint, never bytes | read | generated | - |
| `work attachments add` | `POST /projects/api/work/{qualifiedId}/attachments` | `--file`, `--name` (default: basename), `--type` | none | no | enforces 10 MiB and non-empty before upload; prints metadata only | no tool | hand-written | reads a local file and base64-encodes it for the service |
| `work attachments download` | `GET /projects/api/work/{qualifiedId}/attachments/{attachmentId}/content` | `--attachment`, `--output` (required) | none | - | writes bytes to `--output` via `os.OpenRoot`, prints only the path written, never bytes to stdout | no tool | hand-written | the operation answers raw bytes, which a generated command does not write; it writes a file |
| `work attachments delete` | `DELETE /projects/api/work/{qualifiedId}/attachments/{attachmentId}` | `--attachment` is attachmentId | none | no | - | write | generated | - |
| `work delete` | `DELETE /projects/api/work/{qualifiedId}` | - | none | no | text output is a fixed sentence | write | generated | - |
| `work comment create` | `POST /projects/api/work/{qualifiedId}/comments` | - | json, schema when empty | no | table: author shown as "`<x>`'s agent" | write | generated | - |
| `work comment update` | `PATCH /projects/api/work/{qualifiedId}/comments/{commentId}` | `--comment` is commentId; merge-patch content type | json, schema when empty | no | table: author | write | generated | - |
| `work comment delete` | `DELETE /projects/api/work/{qualifiedId}/comments/{commentId}` | `--comment` is commentId | none | no | - | write | generated | - |
| `work dossier list` | `GET /projects/api/work/{qualifiedId}/dossier?includeBody=false` | fixed query `includeBody=false` | none | no | table shows human-readable `SIZE` with `[large]` hints and download/get notes; `-o json` omits page bodies | read | hand-written | calls `?includeBody=false`, formats human-readable sizes with `[large]` hints, and omits bodies in JSON/MCP |
| `work dossier get` | `GET /projects/api/work/{qualifiedId}/dossier/{page}` | - | none | no | table: fields, then the Markdown body | read | generated | - |
| `work dossier put` | `POST /projects/api/work/{qualifiedId}/dossier` (no `--page`); `PUT /projects/api/work/{qualifiedId}/dossier/{page}` (`--page`) | `--page` chooses the operation | json, schema of the chosen operation when empty | no | table: more than plain columns | write | hand-written | `--page` chooses between two operations with different bodies; one upsert would only serve this command |
| `work dossier move` | `POST /projects/api/work/{qualifiedId}/dossier/{page}/move` | - | none | no | table: more than plain columns | write | generated | - |
| `work dossier delete` | `DELETE /projects/api/work/{qualifiedId}/dossier/{page}` | - | none | no | - | write | generated | - |
| `work dossier inline` | `POST /projects/api/work/{qualifiedId}/dossier-assets` | `--source` is body sourceId; `--kind` in any case (the service takes any case) | none | no | text output is the field markdown alone | write | generated | - |
| `work refinement open` | `POST /projects/api/work/{qualifiedId}/refinement?ensureSession=true` | - | none | no | - | write | generated | a fixed query value |
| `work refinement show` | `GET /projects/api/work/{qualifiedId}/refinement` | - | none | no | fixed sentence when refinement is null | read | generated | - |
| `work refinement discard` | `POST /projects/api/refinements/{id}/discard` | - | none | no | - | write | generated | - |
| `work refinement start` | `POST /projects/api/refinements/{id}/ensure` | - | none | no | - | write | generated | - |
| `work refinement stop` | `POST /projects/api/refinements/{id}/stop` | - | none | no | - | write | generated | - |
| `work refinement prompt show` | `GET /projects/api/refinements/{id}/prompt-draft` | - | none | no | table: more than plain columns | read | generated | - |
| `work refinement prompt save` | `PUT /projects/api/refinements/{id}/prompt-draft` | - | json, schema when empty | no | table: more than plain columns | write | generated | - |
| `work refinement prompt discard` | `DELETE /projects/api/refinements/{id}/prompt-draft` | - | none | no | 204 prints null as JSON | write | generated | - |
| `work refinement images list` | `GET /projects/api/refinements/{id}/prompt-attachments` | - | none | no | - | read | generated | - |
| `work refinement images add` | `POST /projects/api/refinements/{id}/prompt-attachments` | - | json, schema when empty | no | - | write | generated | - |
| `work refinement images replace` | `PUT /projects/api/refinements/{id}/prompt-attachments/{attachmentId}` | `--image` is attachmentId | json, schema when empty | no | - | write | generated | - |
| `work refinement images delete` | `DELETE /projects/api/refinements/{id}/prompt-attachments/{attachmentId}` | `--image` is attachmentId | none | no | 204 prints null as JSON | write | generated | - |
| `work design list` | `GET /projects/api/refinements/{id}/designs` | - | none | no | - | read | generated | - |
| `work design get` | `GET /projects/api/refinements/{id}/designs/{designId}` | `--design` is designId | none | no | table: fields, then the HTML | read | generated | - |
| `work design put` | `POST /projects/api/refinements/{id}/designs` (no `--design`); `PUT /projects/api/refinements/{id}/designs/{designId}` (`--design`) | `--design` chooses the operation | json, schema of the chosen operation when empty | no | table: more than plain columns | write | hand-written | `--design` chooses between two operations with different bodies; one upsert would only serve this command |
| `work design delete` | `DELETE /projects/api/refinements/{id}/designs/{designId}` | `--design` is designId | none | no | 204 prints null as JSON | write | generated | - |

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
| `pitches show` | `GET /projects/api/pitches/{id}` (no `--number`); `GET /projects/api/pitches/{id}/versions/{number}` (`--number`) | `--pitch` is id; `--number` chooses the operation, number or latest in any case | none | no | table: detail, or the version's HTML alone | read | hand-written | `--number` chooses between two operations with different answers |
| `pitches create` | `POST /projects/api/pitches` | - | json, schema when empty | no | table: more than plain columns | write | generated | - |
| `pitches add-version` | `POST /projects/api/pitches/{id}/versions` | `--pitch` is id | json, schema when empty | no | table: more than plain columns | write | generated | - |
| `pitches archive` | `POST /projects/api/pitches/{id}/archive` | `--pitch` is id | none | no | table: more than plain columns | write | generated | - |

## ui-builder

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `ui-builder routes` | `GET /artifacts/docs/docs`; `GET /artifacts/docs/docs/{site}` per site until one matches; `GET /artifacts/docs/docs/{site}/-/{version}/manifest.json` | `--repository` (searched in site metadata), `--bundle-version` (default: newest) | none | yes: `{site, version, manifest}` is built here, with the manifest's `shared` lists written out in each freeze | - | read | hand-written | until change M: one operation that finds the @routes site by repository, takes a version or "newest", and answers `{site, version, manifest}` |
| `ui-builder freeze` | `GET /artifacts/docs/docs`; `GET /artifacts/docs/docs/{site}` per site until one matches; `GET /artifacts/docs/docs/{site}/-/{version}/manifest.json`; with `--html` also .../{file} | `--repository`, `--bundle-version`, `--screenshot` (picks one array entry), `--html` (other file, raw HTML) | none | yes: one entry of the manifest; raw HTML with `--html` | - | read | hand-written | until change L: find the site by repository on the service, answer one manifest entry, and the same entry as HTML; two answer types behind one flag |
| `ui-builder golden-masters` | `GET /artifacts/docs/docs`; `GET /artifacts/docs/docs/{site}` per site until one matches; `GET /artifacts/docs/docs/{site}/-/{version}/golden-masters/index.json`; with `--operation` also golden-masters/{file} | `--provider` (application or repository), `--bundle-version`, `--state` (slug or name), `--operation` (needs `--state`) | none | yes with `--state`: one entry of the index; with `--operation`: another file | - | read | hand-written | until change L: find the site by repository on the service or application, then answer index, one state or one recorded response: three answer shapes |
| `ui-builder entities` | `GET /artifacts/docs/docs`; `GET /artifacts/docs/docs/{site}` per site until one matches; `GET /artifacts/docs/docs/{site}/-/{version}/entities.json` | `--provider` (application or repository), `--bundle-version` (default: newest) | none | no (the file as published) | the text form also shows site and version, which the JSON lacks | read | hand-written | until change M: one operation that finds the @contracts site by application or repository, takes a version or "newest", and answers its entities.json |

## release-request

`--project` and `--repository` take a name or an id; `--request` takes the qualified id, the uuid or its start. The service resolves them.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `release-request list` | `GET /release/api/projects/{projectId}/release-requests` | - | none | no | - | read | generated | one operation takes repository, state, limit and last; `internal/testcount` adds the TESTS column to its table |
| `release-request create` | `POST /release/api/repositories/{repoId}/release-requests` | - | none | no | - | write | generated | the service takes the names |
| `release-request join` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/sources` | - | none | no | - | write | generated | the service takes the names |
| `release-request move` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/sources/move` | - | none | no | - | write | generated | the service takes the names |
| `release-request withdraw` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/withdraw` | - | none | no | - | write | generated | the service takes the names |
| `release-request approve` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/approve` | only `--project` and `--request` are needed; without `--sha` it sends `current`, the fold the request is on | none | no | an explicit `--sha` that is stale is a 409 | write | generated | `{repoId}` is `-`: the request's own |
| `release-request decline` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/decline` | only `--project` and `--request` are needed; without `--sha` it sends `current`, the fold the request is on | none | no | an explicit `--sha` that is stale is a 409 | write | generated | `{repoId}` is `-`: the request's own |
| `release-request regenerate` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/automations/{kind}/runs` | `--request` defaults to `open`: the only open request | none | no | - | write | generated | the service takes the names, and the kind in any case |
| `release-request override` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/upstream-overrides` | `--upstream` is body upstreamRequestId, sent as it is | none | no | - | write | generated | the service takes the names |
| `release-request rerun` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/pipeline/{phase}/rerun` | - | none | no | - | write | generated | the service takes the names |
| `release-request hold-deploy` | `PUT /release/api/repositories/{repoId}/release-requests/{requestId}/deploy-hold` | `--request` defaults to `open`: the only open request; `--off` sends hold=false, else hold=true | none | no | - | write | generated | the service takes the names |
| `release-request relocate` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/relocate` | - | none | no | - | write | generated | the service takes the names |
| `release-request dependencies` | `GET /release/api/repositories/{repoId}/release-requests/{requestId}/dependency-changes` | `--request` defaults to `open`: the only open request | none | no | - | read | generated | the service takes the names |
| `release-request builds` | `GET /release/api/repositories/{repoId}/release-requests/{requestId}/builds` | `--request` defaults to `open`: the only open request | none | no | - | read | generated | the service takes the names |
| `release-request parity` | `GET /release/api/repositories/{repoId}/release-requests/{requestId}/reports` | `--request` defaults to `open`: the only open request | none | no | - | read | generated | the service takes the names |
| `release-request comments` | `GET /release/api/repositories/{repoId}/release-requests/{requestId}/threads` | `--request` alone, or `--repository` alone: its only open request | none | no | the listing marks the comments it shows as read, though it is marked READ; table: threads as text | read (but it marks comments read) | hand-written | a table cannot show the text of each comment under its thread; listing marks the comments read |
| `release-request comments create` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/threads` (no `--thread`); `POST /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/comments` (`--thread`) | `--request` alone, or `--repository` alone: its only open request; `--thread` chooses the operation; `--anchor` path:line[:end] is split into body anchor.path, lineStart, lineEnd; excludes `--thread` and a body anchor | json, schema of the chosen operation when empty | no | table: more than plain columns | write | hand-written | splits `--anchor`, checks it against the body, chooses between two operations |
| `release-request comments update` | `PATCH /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/comments/{commentId}` | `--request` alone, or `--repository` alone: its only open request | json, schema when empty | no | - | write | generated | the service takes `-` for the request's own repository and `open` for the only open request |
| `release-request comments resolve` | `PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/resolved` | `--request` alone, or `--repository` alone: its only open request; fixed body value resolved=true | none | no | - | write | generated | as update |
| `release-request comments unresolve` | `PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/resolved` | `--request` alone, or `--repository` alone: its only open request; fixed body value resolved=false | none | no | - | write | generated | as update |
| `release-request steps` | `GET /release/api/projects/{projectId}/steps` | - | none | no | - | read | generated | the service takes the project's name, and the states in any case; `internal/testcount` adds the TESTS column to its table |
| `release-request step` | `GET /release/api/projects/{projectId}/steps/{stepRunId}`; `GET /release/api/repositories/-/release-requests/-/steps/{stepRunId}/log` (repeated) | step id is positional; `--logs`, `--follow`; `--follow` excludes `-o json` | none | with `--logs`: a field log `{source, text, cut}` joined from all pages is added | table: more than plain columns; the test count and the names of the failed tests; a failed step prints its last 20 lines; stderr note when that log cannot be read; without an answer or with HTTP 5xx `--follow` asks again for up to 5 minutes, with a stderr note at the start and the end, and then exits 1; `--follow` is refused in MCP | read | hand-written | reads log pages in a loop, polls and removes repeated lines with `--follow`, shows a tail that depends on the state |
| `release-request report` | `GET /release/api/repositories/{repoId}/release-requests/{requestId}/test-report`; `GET /release/api/repositories/{repoId}/release-requests/{requestId}/test-report/tests` (failed tests, `--tests`, `--test` with a text); `GET /release/api/repositories/{repoId}/release-requests/{requestId}/test-report/tests/{position}` (`--test`); `GET …/{requestId}/test-report/changed-coverage` (a line, `--coverage`); `GET …/{requestId}/changes/contracts` (a line, `--contracts`); `GET …/{requestId}` (how the build ended, when no test failed) | `--request` alone, or `--repository` alone: its only open request; `--test` is a position or a text, and excludes `--tests`, `--status` and `--text`; `--coverage` and `--contracts` exclude each other and all of these | none | no | table: more than plain columns; `--test` exits with 1 for no test, several tests or no report; read again once when a newer report came in between; the two lines wait at most 5 s, and stderr says which could not be read | read | hand-written | puts several answers together, compares the numbers, and finds one test by a text |
| `release-request cancel-step` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/steps/{stepRunId}/cancel` | step id is positional; the repository and request are not named | none | no | - | write | generated | both are `-`: the step's own |
| `release-request rerun-step` | `POST /release/api/repositories/{repoId}/release-requests/{requestId}/steps/{stepRunId}/rerun` | step id is positional; the repository and request are not named | none | no | - | write | generated | both are `-`: the step's own |
| `release-request usage` | `GET /release/api/repositories/{repoId}/release-requests/{requestId}/usage` | - | none | no | - | read | generated | - |
| `release-request preparers` | `GET /release/api/preparers` | - | none | no | - | read | generated | no name in it |
| `release-request flaky-tests` | `GET /release/api/projects/{projectId}/flaky-tests` | - | none | no | - | read | generated | the service takes the project's name |
| `release-request placement-nodes show` | `GET /release/api/placement-nodes` | - | none | no | - | read | generated | - |
| `release-request placement-nodes set` | `PUT /release/api/placement-nodes` | - | none | no | - | write | generated | - |
| `release-request placement-nodes clear` | `PUT /release/api/placement-nodes` | - | none | no | sends no nodes | write | generated | - |
| `release-request image-builders list` | `GET /release/api/image-builders` | - | none | no | - | read | generated | - |
| `release-request image-builders set` | `PUT /release/api/image-builders/{node}` | the node is a name or an id | none | no | - | write | generated | - |
| `release-request image-builders off` | `DELETE /release/api/image-builders/{node}` | the node is a name or an id | none | no | - | write | generated | - |

## parity

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `parity list` | `GET /release/api/projects/{projectId}/parity` | - | none | no | the JSON is filtered too, and has the rows as a flat list, `entries` | read | generated | the service filters by repository and unmatched |
| `parity ticket` | `POST /release/api/projects/{projectId}/parity/tickets` | `--operation` is body operationId | none | no | - | write | generated | the service takes the project's name, and the kind in any case |
| `parity ignore` | `POST /release/api/projects/{projectId}/parity/ignores` | `--operation` is body operationId | none | no | - | write | generated | the service takes the project's name |

## deployments

`--application` takes the name, with `--environment`. The service finds the one application, or refuses. An application's id, `<environmentId>:<name>`, is still taken without `--environment`. No table shows a technical id of an environment, an application or a repository.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `deployments settings list` | `GET /deployments/api/settings` | - | none | no | a null or secret value shows as ******** | read | generated | one masked field |
| `deployments settings set` | `PUT /deployments/api/settings/{application}/{environment}/{key}` | prompts on terminal (hidden with `--secret`) or reads piped stdin for `body.value` | text (one trailing line break is cut; empty input exits 2) | value is set to null | the value is never printed | write | hand-written | until the service's spec has the command; interactive hidden prompt, one masked field |
| `deployments settings delete` | `DELETE /deployments/api/settings/{application}/{environment}/{key}` | - | none | 204; prints "deleted" for json too | - | write | generated | - |
| `deployments settings preview` | `GET /deployments/api/settings/preview/{application}/{environment}` | - | none | no | the service writes the lines, with secrets masked, as the field `text` | read | generated | - |
| `deployments requests approve` | `POST /deployments/api/deployment-requests/{id}/approve` | - | none | no | - | write | generated | - |
| `deployments requests decline` | `POST /deployments/api/deployment-requests/{id}/decline` | - | none | no | - | write | generated | - |
| `deployments requests auto-resolve` | `PUT /deployments/api/deployment-requests/{id}/auto-resolve` | exactly one of `--when-request` and `--when-toggle` | none | no | - | write | generated | the service checks that `--value` stands with a toggle |
| `deployments requests auto-resolve off` | `DELETE /deployments/api/deployment-requests/{id}/auto-resolve` | - | none | no | - | write | generated | - |
| `deployments endpoints list` | `GET /deployments/api/endpoints` | - | none | no | the JSON also has the refused files and whether the open ports are known | read | generated | - |
| `deployments public-edge show` | `GET /deployments/api/public-edge` | - | none | no | the JSON also has when the ingress was asked and when it started | read | generated | - |
| `deployments rollback` | `POST /deployments/api/applications/{applicationId}/rollback` | - | none | no | - | write | generated | - |
| `deployments redeploy` | `POST /deployments/api/applications/{applicationId}/redeploy` | - | none | no | - | write | generated | - |
| `deployments retire` | `POST /deployments/api/applications/{applicationId}/retire` | - | none | no | - | write | generated | `--no-keep-database` sends false; the text says which databases are deleted, and when; exit 1 when `--keep-database` met a service that does not know it |
| `deployments decommission` | `POST /deployments/api/applications/{applicationId}/decommission` | `--repository` repeats | none | no | - | write | generated | a name also works after retire; one that was never deployed is `<environment>:<name>`, without `--environment` and with `--repository` |
| `deployments decommissions` | `GET /deployments/api/applications/{applicationId}/decommissions` | - | none | no | the table counts what was deleted; the JSON names it | read | generated | - |
| `deployments homes list` | `GET /deployments/api/service-homes` | - | none | no | - | read | generated | - |
| `deployments homes compare` | `GET /deployments/api/applications/{applicationId}/home/comparison` | - | none | no | - | read | generated | - |
| `deployments homes move` | `PUT /deployments/api/applications/{applicationId}/home` | `--to` is home | none | no | the answer has the home of before | write | generated | - |
| `deployments move` | `POST /deployments/api/applications/{applicationId}/move` | `--to` is node | none | no | the table says below it whether the service can move, or how to follow the move that began | write | generated | - |
| `deployments moves` | `GET /deployments/api/moves` | - | none | no | a terminal cuts the table, so each reason also stands below it in full | read | generated | - |
| `deployments resolver-drift` | `GET /deployments/api/resolver-drift` | - | none | no | the text also counts by verdict | read | generated | - |
| `deployments resolver-drift align` | `POST /deployments/api/resolver-drift/align` | - | none | no | the 202 answer has no schema in the spec | write | generated | - |
| `deployments applications` | `GET /deployments/api/applications` | - | none | no | - | read | generated | - |
| `deployments list` | `GET /deployments/api/deployments` | - | none | no | - | read | generated | `--environment` takes the name |

## egress

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `egress grants list` | `GET /deployments/api/egress-grants` | - | none | no | the refused files are the field `refusedText`, below the table | read | generated | `--application` and `--principal` filter the JSON too; a project's `--principal` is `project:<slug>` |
| `egress secrets list` | `GET /egress/api/secrets` | `--project` | none | no | lists declared egress secrets, status, expiry, open issue, and replacement command (never a secret value) | read | generated | - |
| `egress secrets set` | `GET /egress/api/secrets`, `POST /egress/api/secrets/{secret}/test`, `PUT /deployments/api/settings/qits-egress-goservice/{environment}/QITS_EGRESS_SECRET_{secret}` | `<SECRET>`, `--project`, `--environment`, `--skip-test` | hidden terminal prompt or piped stdin | value is never printed | probes target before storing; refuses to store if rejected | no tool | hand-written | interactive hidden prompt + multi-service test-before-store flow |
| `egress forward` | WebSocket `/egress/api/forward` | `--listen`, `--url` | none | - | one stderr line per refused connection | no tool | hand-written | local listener that carries TCP over WebSockets |

## maintenance and userflows

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `maintenance bumps` | `GET /maintenance/api/bumps/standing` | the inherited `--project` and `--repository` do nothing | none | no | table: it renames the states (HELD is shown as IN FLIGHT) and shows only the first change | read | generated | - |
| `maintenance sbom versions` | `GET /maintenance/api/artifacts/versions` | - | none | no | - | read | generated | - |
| `maintenance sbom reread` | `POST /maintenance/api/artifacts/ingest` | - | none | no | - | write | generated | - |
| `maintenance artifacts` | `GET /maintenance/api/artifacts` | - | none | yes: `--repository` filters the JSON too | - | read | generated | the service has a `repository` parameter |
| `maintenance adoption latest` | `GET /maintenance/api/adoption/latest` | - | none | no | - | read | generated | `project` takes the slug or name |
| `maintenance adoption release` | `GET /maintenance/api/adoption/by-release` | two positionals become query parameters; the inherited `--project` and `--repository` are refused | none | no | table: it counts the adopters | read | generated | - |
| `maintenance memory-limits` | `GET /maintenance/api/memory-limits` | - | none | no | the table has bytes | read | generated | the other half of `observe memory --limits`, with `--application` for `--service` |
| `userflows trace` | `GET /maintenance/api/userflows/traces` | - | none | no | table: a recursive tree of calls, events and reactions | read | hand-written | until the service's spec has the command: the operation also answers the tree as text/plain. Table only |

## orchestrator

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `orchestrator processes` | `GET /orchestrator/api/processes` | - | none | no | the STEPS column is the size of an array | read | generated | - |
| `orchestrator runs` | `GET /orchestrator/api/processes/{kind}/runs` | - | none | no | a `--limit` below 1 is refused here; the service raises it to 1 | read | generated | - |
| `orchestrator start` | `POST /orchestrator/api/processes/{kind}/runs` | - | none | no | own sentences for 400, 403, 404 and 409 in front of the service's message: lost unless the service words them | write | generated | - |
| `orchestrator run` | `GET /orchestrator/api/runs/{id}` | without `--bodies` it sends bodies=false (the service's default is true) | none | no | - | read | generated | `--step` is the parameter `step` |

## data-backups

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `data-backups list` | `GET /orchestrator/api/backups` | - | none | no | header with shared-once repo total and latest backup/restore-test runs, plus largest-first table with human-readable byte sizes | read | hand-written | formats human-readable sizes, header summary, and largest-first component overview |
| `data-backups show` | `GET /orchestrator/api/backups/projects/{slug}/components/{repo}` | `--project` is slug, `--component` is repo | none | no | multi-section output: summary, databases with copies, excluded tables with reasons, directories with reasons, recent snapshots, and latest restore test | read | hand-written | multi-section component backup view with human-readable sizes, copies, exclusions and restore test |
| `data-backups restore` | `POST /orchestrator/api/backups/projects/{slug}/components/{repo}/restore` | `--project` is slug, `--component` is repo | none | no | restores databases and files together from a backup run (`--run-id`, `--dry-run`); prints restore summary and per-database/per-directory result tables; admin-only | write | hand-written | multi-section restore summary and per-item result tables for databases and directories |

## users

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `users invite` | `POST /idp/api/register-tokens` | `connect: true` unless `--no-connect`; `--ttl` is read as a duration and sent in hours, minutes and seconds | none | no, but it holds the token | prints a one-time link (with `--no-connect` a token) on stdout, notes on stderr | no tool | hand-written | a secret on stdout |
| `users register` | (`POST /idp/api/auth/register-device`) `POST /idp/api/auth/register` | `--token` takes the whole link too, and sends the token in it; the idp address works without a session; shows the device that joined with the token, and `--keep-device` or a yes sends `keepDevice` | a terminal: yes or no, when a device joined | yes: only username and password | prints the password on stdout; calls without a sign-in; own texts for each refusal | no tool | hand-written | a secret on stdout, and no credential |
| `users list` | `GET /idp/api/users` | - | none | no | adds a fixed sentence to a 403 | read | generated | - |
| `users subjects` | `GET /idp/api/user-subjects` | - | none | no | adds a fixed sentence to a 403 | read | generated | - |
| `users delete` | `DELETE /idp/api/users/{username}` | - | none | 204; prints a sentence for json too | adds a fixed sentence to a 403; own texts for 404 and 409 | write | generated | the service's messages replace the own texts |
| `users invitations list` | `GET /idp/api/register-tokens` | - | none | no | never carries a token | read | generated | - |
| `users invitations revoke` | `DELETE /idp/api/register-tokens/{id}` | asks first; `--yes` skips the question | none | no | an ordinary agent cannot revoke | no tool | generated | - |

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
| `events query` | `GET /events/api/events`, repeated per page | `--since`, `--until` (relative times; no `until` in the API: a cursor is made from it), `--limit` over pages | none | yes: `{events, truncated, window}`; order reversed, two fields removed, payload parsed | - | read | hand-written | one answer of the log is cut at 500 events and 1 MiB, so a window of up to 1000 is read over several pages; the text form is one JSON line for each event, for a pipe |

## observe

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `observe` | WebSocket `/observability/stream` | `--filter` (own grammar, repeatable) | none | no with `-o json` (one frame per line) | reconnect notes on stderr; pings; exit 1 or 2 by cause | no tool | hand-written | WebSocket with a subscribe frame, filter grammar, pings and reconnect |
| `observe query` | `POST /observability/api/telemetry/records/search` | `--filter` (own grammar turned into the body), `--since`, `--until` (relative times) | none | yes: `bufferedSince` removed, `window` added | answer-dependent stderr note when the buffer does not reach back; 400 gives exit 2 | read | hand-written | a filter may hold a comma, at which the format splits a list; each kind of record has a line of its own |
| `observe sources` | `GET /observability/api/telemetry/sources` | - | none | no | - | read | generated | - |
| `observe errors` | `GET /observability/api/telemetry/errors` | - | none | no | - | read | generated | the service answers 400 when no bucket is named |
| `observe slow-spans` | `GET /observability/api/telemetry/slow-spans` | - | none | no | - | read | generated | the service answers 400 when no bucket is named |
| `observe metrics` | `GET /observability/api/telemetry/metrics`; with `--history` `GET /observability/api/telemetry/metrics/series` | `--source`, or `--repository-id` with `--workspace-id` (one of the two is required: checked here); `--history` (chooses the operation, needs `--name`); `--attr` (only with `--history`) | none | no | - | read | hand-written | `--history` has another answer and another table, and `--attr` may hold a comma, at which the format splits a list |
| `observe issues list` | `GET /observability/api/error-issues` | - | none | no | lower-case `--state` works: the service raises it | read | generated | - |
| `observe issues show` | `GET /observability/api/error-issues/{fingerprint}`; `GET /projects/api/projects/{project}/work?errorIssue=` | `--project` (default qits) | none | yes: `{issue, tickets}` | when the tickets cannot be read: stderr note, tickets null, exit 0 | read | hand-written | joins two services and tolerates one failing. Without the tickets it is generated |
| `observe issues dismiss` | `POST /observability/api/error-issues/{fingerprint}/dismiss` | an upper-case fingerprint is lowered by the CLI; the service answers 400 for one | none | no | table: a fixed sentence | write | generated | - |
| `observe rules list` | `GET /observability/api/rules` | - | none | no | - | read | generated | `project` takes the slug or name, `repositoryId` the repository's name |
| `observe rules show` | `GET /observability/api/rules/{repositoryId}/{ruleId}` | - | none | no | table: three blocks | read | generated | `repositoryId` takes the repository's name or id, `project` tells two of one name apart |
| `observe memory` | `GET /observability/api/memory`; with `--limits` `GET /maintenance/api/memory-limits` | `--limits` (chooses the service), `--service` (filters `decisions` here with `--limits`), `--repository` (only with `--limits`), `--days` (not with `--limits`) | none | yes with `--limits` and `--service`: other decisions removed | table: it computes percentages and unknown values | read | hand-written | `--limits` reads another service. The spec has the command without it, and `maintenance memory-limits` is the other half: once `--limits` may go, delete the hand-written command |
| `observe containers` | `GET /observability/api/memory/containers` | - | none | no | - | read | generated | - |

## wait

The holder is `--agent`, `--desk` (a slug, name or id), else the one the caller's token belongs to: an agent, a desk or a project's long-running agent. The service works it out. Only the bare `wait` chooses one of the three older routes itself, and it alone reads `QITS_AGENT_ID` and `QITS_DESK_PROJECT`: `/workspaces/api/agents/{agentId}/waits`, `/workspaces/api/desks/{projectId}/waits` or `/workspaces/api/project-agent/waits`. For a desk whose token names no project it takes `/workspaces/api/waits`, where the service knows the project (qits-5427).

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `wait` | POST ...`/waits` | `--when` has its own grammar; `--after` and `--until` become an ISO timeout, `--until` from the clock | none | no | BROKEN in the answer is exit 1 with the reason; the text depends on the state; with an older qits-workspaces a note on stderr when an agent's wait does not keep `--work`; `--work` for a desk is wrong usage | write | hand-written | the `--when` grammar, a timer from the clock, the choice of three operations and an exit code from the answer. Moving all of it to the service would be L |
| `wait branch` | `POST /workspaces/api/waits` | - | none | no; one more field, `note`: where the branch stands, that every project counts when `--project` names none, and what to do now | a wait that is broken at once is HTTP 409, exit 1 | write | generated | three commands on one operation |
| `wait release-request` | `POST /workspaces/api/waits` | - | none | no; one more field, `note` | a wait that is broken at once is HTTP 409, exit 1 | write | generated | as wait branch |
| `wait work` | `POST /workspaces/api/waits` | - | none | no; one more field, `note` | the service checks the statuses against the item's lifecycle (HTTP 400, exit 1) | write | generated | as wait branch |
| `wait list` | `GET /workspaces/api/waits` | - | none | no | `--work` narrows the list to an item; HTTP 400 for a desk, whose waits have none | read | generated | - |
| `wait cancel` | `DELETE /workspaces/api/waits/{waitId}` | - | none | yes for a project agent: its wait, where nothing was | - | write | generated | - |

## workspaces

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `workspaces list` | `GET /workspaces/api/workspaces` | - | none | no | - | read | generated | the workspaces of all projects; `project` and `repositoryId`, a name, narrow them |
| `workspaces show` | `GET /workspaces/api/workspaces/{id}` | - | none | no | - | read | generated | the slot's agents are `agents list --workspace <n>` |
| `workspaces capacity` | `GET /workspaces/api/capacity` | - | none | no | - | read | generated | - |
| `workspaces placement-nodes show` | `GET /workspaces/api/placement-nodes` | - | none | no | - | read | generated | - |
| `workspaces placement-nodes set` | `PUT /workspaces/api/placement-nodes` | - | none | no | - | write | generated | - |
| `workspaces placement-nodes clear` | `PUT /workspaces/api/placement-nodes` | - | none | no | sends no nodes | write | generated | - |
| `workspaces placement-nodes same-machine` | `POST /workspaces/api/placement-nodes/same-machine` | - | none | no | - | write | generated | - |
| `workspaces active-process` | `GET /workspaces/api/workspaces/{id}/active-process` | - | none | no | - | read | generated | - |
| `workspaces start` | `POST /workspaces/api/workspaces/{id}/ensure-container` | - | none | no | the text depends on whether a process was started | write | generated | - |
| `workspaces stop` | `POST /workspaces/api/workspaces/{id}/stop-container` | - | none | no | - | write | generated | - |
| `workspaces recreate` | `POST /workspaces/api/workspaces/{id}/recreate-container` | - | none | no | the text depends on whether a process was started | write | generated | - |
| `workspaces log` | `GET /workspaces/api/technical-processes/{id}/events` (SSE, hidden: not in the spec) | - | none | yes: one line per frame, ping frames left out | ends at the done frame; a dropped stream is exit 1; text is formatted by frame kind | no tool | hand-written | a stream with logic: it drops pings, stops at done and tells a drop from an end. Would be plain if the service declared it and sent pings as SSE comments |
| `workspaces attach` | WebSocket `/workspaces/container/{slot}/terminal/commands/{id}` | - | text (the terminal) | has no json form | raw terminal, Ctrl-] detaches, reconnects | no tool | hand-written | a terminal |
| `workspaces logins` | `GET /workspaces/api/logins` | - | none | yes: table of shared Claude and Antigravity login status | - | read | generated | - |
| `workspaces sign-in` | `GET /workspaces/api/logins`, `POST /workspaces/api/sign-ins`, `GET /workspaces/api/sign-ins/{signInId}` (polled), `POST /workspaces/api/sign-ins/{signInId}/code`, `DELETE /workspaces/api/sign-ins/{signInId}` | `--harness` (`claude` or `agy`), `--renew`, `--sign-in`, `--code`, `--timeout` | text (asks for the browser authorization code, one line) | has no json form | exit 1 on FAILED, CANCELLED or timeout; retries transient poll errors until `--timeout`; reloads `GET /workspaces/api/logins` on COMPLETED | write | hand-written | interactive: starts or resumes a sign-in container, polls, asks for a code, cancels on timeout |
| `workspaces items` | `GET /workspaces/api/work/workspaces` | - | none | no | - | read | generated | - |
| `workspaces history` | `GET /workspaces/api/work/{workRef}/workspaces` | - | none | no | - | read | generated | workRef already takes a qualified id |
| `workspaces agents refine` | `POST /workspaces/container/{workspaceId}/prompt-refinements` | - | none | no | blank notes are refused before sending | write | generated | in the spec of qits-workspace-godaemon |
| `workspaces agents sign-in status` | `GET /workspaces/container/{workspaceId}/agents/available` | - | none | no | - | read | generated | in the spec of qits-workspace-godaemon |
| `workspaces agents sign-in open` | `POST /workspaces/container/{workspaceId}/agents/sign-in`; with `--attach` also the terminal WebSocket | `--attach` opens a terminal | text (the terminal, with `--attach`) | no | - | write | hand-written | `--attach` needs a terminal. Without that option it would be generated |
| `workspaces agents plugins list` | `GET /workspaces/container/{workspaceId}/agent-plugins` | - | none | no | - | read | generated | in the spec of qits-workspace-godaemon |
| `workspaces agents plugins install` | `POST /workspaces/container/{workspaceId}/agent-plugins/{pluginId}/install` | - | none | no | - | write | generated | in the spec of qits-workspace-godaemon |

## workers

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `workers list` | `GET /projects/api/workers` | - | none | no | the open items of each worker are in the JSON | read | generated | - |
| `workers create` | `POST /projects/api/workers` | - | none | no | - | write | generated | `--request-key` makes a repeated call answer the same worker |
| `workers end` | `POST /projects/api/workers/{workerId}/end` | `--worker` is workerId | none | no | the items that become unassigned are in the JSON | write | generated | - |
| `workers transition` | `POST /projects/api/workers/{workerId}/transition` | `--worker` is workerId | none | no | ends the worker cleanly and moves its open items to a replacement on the target harness | write | generated | - |
| `workers memory show` | `GET /workspaces/api/workers/memory/status` | - | none | no | - | read | generated | - |
| `workers memory list` | `GET /workspaces/api/workers/memory/requests` | - | none | no | - | read | generated | - |
| `workers memory request` | `POST /workspaces/api/workers/memory/requests` | - | none | no | - | write | generated | - |
| `workers memory grant` | `POST /workspaces/api/workers/memory/requests/{id}/grant` | - | none | no | - | write | generated | - |
| `workers memory refuse` | `POST /workspaces/api/workers/memory/requests/{id}/refuse` | - | none | no | - | write | generated | - |
| `workers memory release` | `POST /workspaces/api/workers/memory/release` | - | none | no | - | write | generated | - |

## targets

`--target` takes the target's name, or its id. The service resolves it.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `targets list` | `GET /system/api/targets` | - | none | no | - | write (should be read) | generated | - |
| `targets show` | `GET /system/api/targets/{id}` | - | none | no | - | write (should be read) | generated | - |
| `targets create` | `POST /system/api/targets` | `--reserved-workspace` and `--reserved-desk` are nested body paths (fine) | none | no, but it holds the token | prints the install line with a one-time token on stdout, a note on stderr; exit 1 when the answer has no line | no tool | hand-written | a secret on stdout |
| `targets rotate-token` | `POST /system/api/targets/{id}/registration-token` | no body at all without `--slots` | none | no, but it holds the token | prints the install line with a one-time token on stdout, a note on stderr | no tool | hand-written | a secret on stdout |
| `targets update` | `PATCH /system/api/targets/{id}` | - | none | no | the spec has the words: `none` sends null, on and off a boolean, a blank `--description` clears it; a call that changes nothing is refused before sending; `--name` renames the target, whose id stays | write | generated | written in Go until qits-5029 |
| `targets recalculate` | `POST /system/api/targets/{id}/slots/recalculate` | - | none | no | - | write | generated | the service takes the name |
| `targets reset-mirror` | `POST /system/api/targets/{id}/node-mirror/reset` | - | none | no | - | write | generated | the mirror is an enum, in any case |
| `targets mirror-image set` | `PUT /system/api/targets/{id}/mirror-image` | `--image` is the body's nodeMirrorImage | none | no | - | write | generated | the service takes the name |
| `targets mirror-image clear` | `DELETE /system/api/targets/{id}/mirror-image` | - | none | no | - | write | generated | the service takes the name |
| `targets greenlight` | `POST /system/api/targets/{id}/greenlight` | - | none | no | - | write | generated | the service takes the name |
| `targets healthcheck` | `POST /system/api/targets/{id}/healthcheck` | - | none | no | - | write | generated | the service takes the name |
| `targets delete` | `DELETE /system/api/targets/{id}` | - | none | 204: json prints nothing | - | write | generated | the service takes the name |
| `targets leases` | `GET /system/api/leases` | `--type` is slotType | none | no | - | write (should be read) | generated | each row has the target's name |
| `targets leases show` | `GET /system/api/leases/{id}` | - | none | no | a non-uuid is refused before sending (the service answers 404) | write (should be read) | generated | - |
| `targets leases end` | `DELETE /system/api/leases/{id}` | - | none | no | - | write | generated | reason is a query parameter |
| `targets docker ps` | `GET /system/api/targets/{id}/docker/containers` | - | none | no | - | write (should be read) | generated | the service takes the name |
| `targets docker inspect` | `GET /system/api/targets/{id}/docker/containers/{name}` | - | none | no (always json) | the service masks secrets | write (should be read) | generated | - |
| `targets docker logs` | `GET /system/api/targets/{id}/docker/containers/{name}/logs`; `GET /system/api/leases/{id}/logs` | `--target` with `<name>`, or `--lease` without it: the options choose the operation | none | has no json form (text) | the X-Qits-Truncated header becomes a stderr note | write (should be read) | hand-written | the options choose between two operations, and a header says that the log was cut off |
| `targets docker exec` | `POST /system/api/targets/{id}/docker/containers/{name}/exec` | argv is everything after -- | none | no | the command's stderr goes to stderr; exit code is the answer's exitCode when 0..125, else 0; truncation note | write | hand-written | the exit code and the split of stdout and stderr come from the answer |
| `targets docker stop` | `POST /system/api/targets/{id}/docker/containers/{name}/stop` | - | none | no | - | write | generated | - |
| `targets docker rm` | `DELETE /system/api/targets/{id}/docker/containers/{name}` | - | none | no | - | write | generated | - |
| `targets docker volumes` | `GET /system/api/targets/{id}/docker/volumes`; with `--size` also `GET /system/api/targets/{id}/docker/volume-sizes` | `--size` adds a second call | none | yes with `--size`: sizeBytes and links are joined in by volume name | notes on stderr when sizes are cut off or cannot be read; that is not an error; the sizes call waits up to 150 s | write (should be read) | hand-written | `--size` joins two answers; the list of volumes has no place to say why sizes are missing |
| `targets docker volume` | `GET /system/api/targets/{id}/docker/volumes/{name}` | - | none | no (always json) | - | write (should be read) | generated | - |
| `targets docker df` | `GET /system/api/targets/{id}/docker/disk-usage` | - | none | no | waits up to 150 s (default is 30 s) | write (should be read) | generated | the format needs a per-command time limit |
| `targets docker gc images` | `POST /system/api/targets/{id}/docker/gc/images` | `--no-dry-run` is a negated flag; `--keep` and `--keep-prefix` repeat | none | no | waits up to 620 s | write | generated | a negated flag and a time limit |
| `targets docker gc build-cache` | `POST /system/api/targets/{id}/docker/gc/build-cache` | `--no-dry-run` is a negated flag | none | no | waits up to 620 s | write | generated | a negated flag and a time limit |
| `targets docker audit` | `GET /system/api/targets/{id}/docker/audit` | - | none | no | - | write (should be read) | generated | - |
| `targets work-volumes list` | `GET /system/api/work-volumes` | `--owner` is ownerApp | none | no | - | read | generated | each row has the target's name |
| `targets work-volumes purge` | `DELETE /system/api/work-volumes/{ownerApp}/{workKey}` | - | none | no | - | write | generated | two positionals |
| `targets swarm-services` | `GET /system/api/swarm/services` | - | none | no | - | read | generated | - |
| `targets usage` | `GET /system/api/targets/usage` | - | none | no | the table also prints unplacedQueued in a line below, and computed cells (percent, sizes) | read | generated | the table gets plain cells |
| `targets disk-history` | `GET /system/api/targets/{id}/disk-history` | - | none | no | - | read | generated | the service takes the name |
| `targets maintenance start` | `POST /system/api/targets/{id}/maintenance` | - | none | no | - | write | generated | the service takes durations and endLeases |
| `targets maintenance end` | `DELETE /system/api/targets/{id}/maintenance` | - | none | no | - | write | generated | the service takes the name |
| `targets maintenance schedule add` | `POST /system/api/targets/{id}/maintenance/schedules` | `--days` is split at commas and MON becomes MONDAY (the service takes both) | none | no | - | write | generated | the days are an enum, split at commas |
| `targets maintenance schedule list` | `GET /system/api/targets/{id}/maintenance/schedules` | - | none | no | - | read | generated | the service takes the name |
| `targets maintenance schedule remove` | `DELETE /system/api/targets/{id}/maintenance/schedules/{scheduleId}` | - | none | 204: json prints nothing | - | write | generated | the service takes the name |
| `targets runner-image set` | `PUT /system/api/targets/{id}/runner-image` | `--image` is body runnerImage | none | no | - | write | generated | the service takes the name |
| `targets runner-image clear` | `DELETE /system/api/targets/{id}/runner-image` | - | none | no | - | write | generated | the service takes the name |
| `targets use-off` | `POST /system/api/targets/{id}/use-off` | - | none | no | - | write | generated | - |

## nodes

The service answers at nodes.<domain>, not below qits.<domain>.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `nodes invite` | `POST /nodes/api/join-tokens` | - | none | no, but it holds the token | prints the line that joins the machine, with a one-time token, on stdout, a note on stderr | no tool | hand-written | a secret on stdout |
| `nodes public-endpoint add` | `POST /nodes/api/public-endpoints` | - | none | no, but it holds the token | prints the one-line install command (or SSH fallback with `--outside=false`), with a one-time enrollment token, on stdout, a note on stderr | no tool | hand-written | a secret on stdout |
| `nodes backup show` | `GET /nodes/api/backup` | - | none | no | prints the backup store host fields and a table of eligible restore-test nodes | read | hand-written | spec carries no `x-qits-action`; combines host summary and restore-test table |
| `nodes backup host set` | `PUT /nodes/api/nodes/{node}/backup-store` | sends `{"enabled":true}` | none | no | - | write | hand-written | spec carries no `x-qits-action`; fixed boolean body |
| `nodes backup host off` | `PUT /nodes/api/nodes/{node}/backup-store` | sends `{"enabled":false}` | none | no | - | write | hand-written | spec carries no `x-qits-action`; fixed boolean body |
| `nodes backup restore-test set` | `PUT /nodes/api/nodes/{node}/restore-test` | sends `{"enabled":true}` | none | no | - | write | hand-written | spec carries no `x-qits-action`; fixed boolean body |
| `nodes backup restore-test off` | `PUT /nodes/api/nodes/{node}/restore-test` | sends `{"enabled":false}` | none | no | - | write | hand-written | spec carries no `x-qits-action`; fixed boolean body |
| `nodes list` | `GET /nodes/api/nodes` | - | none | no | - | read | generated | - |
| `nodes create` | `POST /nodes/api/nodes` | - | none | no | - | write | generated | - |
| `nodes show` | `GET /nodes/api/nodes/{node}` | - | none | no | - | read | generated | - |
| `nodes paths` | `GET /nodes/api/nodes/{node}/paths` | - | none | no | - | read | generated | - |
| `nodes resources` | `GET /nodes/api/resources` | - | none | no | the table has a row for each file system of each node, sizes in GiB and MiB | read | hand-written | the spec asks for no command (`x-qits-no-action`); one table of nested lists |
| `nodes disk-history` | `GET /nodes/api/nodes/{node}/disk-history` | - | none | no | - | read | generated | - |
| `nodes rename` | `PUT /nodes/api/nodes/{node}/name` | - | none | no | - | write | generated | - |
| `nodes remove` | `DELETE /nodes/api/nodes/{node}`; for a public endpoint `DELETE /nodes/api/nodes/{node}/entry` | - | none | no | deletes a public endpoint cleanly without requiring `--leave-behind` | write | hand-written | falls back to deleting the entry when `removeNode` refuses a `public-endpoint` with `public-endpoint-unsupported` |
| `nodes delete` | `DELETE /nodes/api/nodes/{node}/entry` | - | none | no | asks for confirmation | no tool | generated | - |
| `nodes revoke-invite` | `DELETE /nodes/api/nodes/{node}/join-token` | - | none | no | - | write | generated | - |
| `nodes address` | `PUT /nodes/api/nodes/{node}/public-addresses` | - | JSON body, the whole list; schema when empty | no | - | write | generated | - |
| `nodes ports` | `PUT /nodes/api/nodes/{node}/allowed-ports` | - | JSON body, the whole list; schema when empty | no | - | write | generated | - |
| `nodes proxy` | `PUT /nodes/api/nodes/{node}/proxy` | - | none | no | - | write | generated | - |
| `nodes memory` | `PUT /nodes/api/nodes/{node}/memory-limit` | - | none | no | - | write | generated | - |
| `nodes usable-memory set` | `PUT /nodes/api/nodes/{node}/usable-memory` | - | none | no | - | write | generated | - |
| `nodes usable-memory clear` | `DELETE /nodes/api/nodes/{node}/usable-memory` | - | none | no | - | write | generated | - |
| `nodes allotments list` | `GET /nodes/api/allotments` | - | none | no | - | read | generated | - |
| `nodes allotments set` | `PUT /nodes/api/nodes/{node}/allotments/{service}` | - | none | no | - | write | generated | - |
| `nodes allotments clear` | `DELETE /nodes/api/nodes/{node}/allotments/{service}` | - | none | 204, no json form | - | write | generated | - |
| `nodes allotments switch` | `PUT /nodes/api/nodes/{node}/allotments` | - | none | no | - | write | generated | - |
| `nodes maintenance show` | `GET /nodes/api/nodes/{node}/maintenance` | - | none | no | the table names the containers, one a line | read | hand-written | a generated table has only their number |
| `nodes maintenance start` | (`GET`) `PUT /nodes/api/nodes/{node}/maintenance` | refuses a `--starts-at` in the past; asks before `--containers stop`, with the containers there, unless `--yes` | the yes | no | the table names the containers, one a line | write | hand-written | it asks for one value of an option only |
| `nodes maintenance end` | `DELETE /nodes/api/nodes/{node}/maintenance` | - | none | no | - | write | generated | - |
| `nodes maintenance schedule list` | `GET /nodes/api/nodes/{node}/maintenance/schedules` | - | none | no | - | read | generated | - |
| `nodes maintenance schedule add` | (`GET /nodes/api/nodes/{node}/maintenance`) `POST /nodes/api/nodes/{node}/maintenance/schedules` | asks before `--containers stop`, with the containers there and the first time, unless `--yes` | the yes | no | - | write | hand-written | it asks for one value of an option only |
| `nodes maintenance schedule end` | `DELETE /nodes/api/nodes/{node}/maintenance/schedules/{schedule}/occurrence` | - | none | no | - | write | generated | - |
| `nodes maintenance schedule remove` | `DELETE /nodes/api/nodes/{node}/maintenance/schedules/{schedule}` | - | none | 204, no json form | - | write | generated | - |
| `nodes mirrors list` | `GET /nodes/api/mirrors` | - | none | no | - | read | generated | - |
| `nodes mirrors show` | `GET /nodes/api/nodes/{node}/mirror` | - | none | no | - | read | generated | - |
| `nodes mirrors switch` | `PUT /nodes/api/nodes/{node}/mirror` | - | none | no | - | write | generated | - |
| `nodes mirrors reset` | `POST /nodes/api/nodes/{node}/mirror/resets` | - | none | no | - | write | generated | - |
| `nodes mirrors cancel-reset` | `DELETE /nodes/api/nodes/{node}/mirror/resets/{part}` | - | none | no | - | write | generated | - |
| `nodes direct list` | `GET /nodes/api/direct-connections` | - | none | no | - | read | generated | - |
| `nodes direct set` | `PUT /nodes/api/direct-connections/{caller}/{callee}` | - | none | no | - | write | generated | - |
| `nodes direct delete` | `DELETE /nodes/api/direct-connections/{caller}/{callee}` | - | none | 204, no json form | - | write | generated | - |
| `nodes suggestions list` | `GET /nodes/api/suggestions` | - | none | no | - | read | generated | - |
| `nodes suggestions accept` | `POST /nodes/api/suggestions/{suggestion}/accept` | - | none | no | - | write | generated | - |
| `nodes suggestions dismiss` | `POST /nodes/api/suggestions/{suggestion}/dismiss` | - | none | no | - | write | generated | - |
| `nodes update show` | `GET /nodes/api/agent-rollout` | - | none | no | - | read | generated | - |
| `nodes update retry` | `POST /nodes/api/agent-rollout/retry` | - | none | no | - | write | generated | - |
| `nodes cleanups list` | `GET /nodes/api/cleanups` | - | none | no | - | read | generated | - |
| `nodes cleanups run` | `POST /nodes/api/nodes/{node}/cleanup/runs` | `--no-dry-run` is a negated flag | none | no | the service answers within 20 s, and the run goes on | write | generated | - |
| `nodes cleanups runs` | `GET /nodes/api/nodes/{node}/cleanup/runs` | - | none | no | - | read | generated | - |
| `nodes cleanups show` | `GET /nodes/api/nodes/{node}/cleanup` | - | none | no | - | read | generated | - |
| `nodes containers give-up` | `DELETE /nodes/api/containers/{container}` | - | none | no; nothing at a 204 | - | write | generated | - |
| `nodes containers list` | `GET /nodes/api/containers` | - | none | no | - | read | generated | - |
| `nodes containers logs` | `GET /nodes/api/containers/{container}/logs` | - | none | no | - | read | generated | - |
| `nodes containers show` | `GET /nodes/api/containers/{container}` | - | none | no | - | read | generated | - |
| `nodes containers start` | `POST /nodes/api/containers/{container}/start` | - | none | no | - | write | generated | - |
| `nodes containers stop` | `POST /nodes/api/containers/{container}/stop` | - | none | no | - | write | generated | - |
| `nodes orphans list` | `GET /nodes/api/orphans` | - | none | no | - | read | generated | - |
| `nodes orphans remove` | `DELETE /nodes/api/orphans/{node}/{kind}/{id}` | - | none | no | - | write | generated | - |
| `nodes images` | `GET /nodes/api/nodes/{node}/images` | - | none | no | - | read | generated | - |
| `nodes volumes` | `GET /nodes/api/nodes/{node}/volumes` | - | none | no | - | read | generated | - |
| `nodes configs` | `GET /nodes/api/nodes/{node}/configs` | - | none | no | - | read | generated | - |
| `nodes secrets` | `GET /nodes/api/nodes/{node}/secrets` | - | none | no | - | read | generated | - |
| `nodes services hand-back` | `POST /nodes/api/services/{service}/handback` | - | none | no; nothing at a 204 | - | write | generated | - |
| `nodes services list` | `GET /nodes/api/services` | - | none | no | - | read | generated | - |
| `nodes services logs` | `GET /nodes/api/services/{service}/logs` | - | none | no | - | read | generated | - |
| `nodes services remove` | `DELETE /nodes/api/services/{service}` | - | none | no; nothing at a 204 | - | write | generated | - |
| `nodes services restart` | `POST /nodes/api/services/{service}/restart` | - | none | no | - | write | generated | - |
| `nodes services results` | `GET /nodes/api/services/{service}/results` | - | none | no | - | read | generated | - |
| `nodes services roll-back` | `POST /nodes/api/services/{service}/rollback` | - | none | no | - | write | generated | - |
| `nodes services scale` | `PUT /nodes/api/services/{service}/replicas` | - | none | no | - | write | generated | - |
| `nodes services show` | `GET /nodes/api/services/{service}` | - | none | no | - | read | generated | - |
| `nodes services take-over` | `POST /nodes/api/services/{service}/takeover` | - | none | no | - | write | generated | - |
| `nodes shares list` | `GET /nodes/api/shares` | - | none | no | - | read | generated | - |
| `nodes shares remove` | `DELETE /nodes/api/nodes/{node}/share` | - | none | 204, no json form | - | write | generated | - |
| `nodes shares set` | `PUT /nodes/api/nodes/{node}/share` | - | JSON body; schema when empty | no | - | write | generated | - |
| `nodes shares upload-limit` | `PUT /nodes/api/nodes/{node}/share/upload-limit` | - | none | no | - | write | generated | - |
| `nodes shares use` | `PUT /nodes/api/nodes/{node}/shares/{other}` | - | none | no | - | write | generated | - |
| `nodes subnets list` | `GET /nodes/api/subnets` | - | none | no | - | read | generated | - |
| `nodes subnets set` | `PUT /nodes/api/nodes/{node}/swarm-subnet` | - | none | no | - | write | generated | - |
| `nodes swarms create` | `POST /nodes/api/nodes/{node}/swarm` | - | none | no | asks for confirmation | no tool | generated | - |
| `nodes swarms list` | `GET /nodes/api/swarms` | - | none | no | - | read | generated | - |
| `nodes swarms volumes` | `GET /nodes/api/swarms/{swarm}/volumes` | - | none | no | - | read | generated | - |
| `devices add` | `POST /nodes/api/devices` | - | none | no | the private key stays on the device; a refusal is the service's sentence, such as for the 21st device of an owner, the 41st within an hour, or an owner who was deleted | write | generated | - |
| `devices config` | `GET /nodes/api/devices/{device}/connection` | - | none | no | text: the WireGuard config, with `<PRIVATE_KEY>` for the private key | read | generated | - |
| `devices list` | `GET /nodes/api/devices` | - | none | no | - | read | generated | - |
| `devices remove` | `DELETE /nodes/api/devices/{device}` | - | none | no | - | write | generated | - |
| `devices show` | `GET /nodes/api/devices/{device}` | - | none | no | - | read | generated | - |
| `devices entrance off` | `DELETE /nodes/api/device-entrance` | - | none | 204, no json form | - | write | generated | - |
| `devices entrance set` | `PUT /nodes/api/device-entrance` | - | none | no | - | write | generated | - |
| `devices entrance show` | `GET /nodes/api/device-entrance` | - | none | no | - | read | generated | - |

## toggles

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `toggles list` | `GET /toggles/api/toggles` | - | none | no | the RULES column is the size of an array | read | generated | - |
| `toggles show` | `GET /toggles/api/toggles/{slug}` | - | none | no | - | read | hand-written | the rules are the point of the answer, and a generated table shows only their number |
| `toggles set-rules` | `PUT /toggles/api/toggles/{slug}/rules` | - | json | no | empty stdin prints a fixed example and exits 0; own sentences for 404 and 409 | write | hand-written | the rules are the point of the answer, and a generated table shows only their number |

## dns

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `dns records` | `GET /dns/api/records` | - | none | no | - | read | generated | `--application` filters the JSON too |
| `dns shadow` | `GET /dns/api/shadow` | `--check` | none | no | exit 3 with `--check` when a change has no `expected`; text counts the changes | read | hand-written | the exit code depends on the answer. Without `--check` it is generated |

## network-access

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `network-access browser` | local proxy `/healthz` | `--status`, `--remove`, `--yes` | text (asks for yes if another PAC URL is set) | has no json form | exit 1 when proxy unreachable, unsupported desktop, or `--status` not set to qits | no tool | hand-written | configures system browser PAC URL (Windows via WSL PowerShell, Linux GNOME/KDE) |

## offboarding

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `offboarding` | local files and systemd user daemon | `--yes`, `--dry-run` | text (asks for yes) | has no json form | - | no tool | hand-written | local files, a confirmation that lists a local plan |

## artifacts

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `artifacts baselines pull` | `GET /artifacts/api/repositories/{repo}/blobs/{id}` | all | none | - | the caller's own credential; no symbolic link, `..` or `.git` in a baseline's path; exit 1 refused, 2 could not ask | no tool | hand-written | downloads, checks and writes files |
| `artifacts apk list` | `GET /artifacts/api/repositories/apk/apks`; with `--name` `GET /artifacts/api/repositories/apk/apks/{apk}/versions` | `--name` (chooses the operation) | none | no | - | read | hand-written | the two forms are two answers with other rows and columns: `{apks}` and, with `--name`, `{versions}`. The format has one list of rows for an operation, and its commands keep their names |
| `artifacts apk download` | GET ...`/apks/{apk}/versions`; `GET /artifacts/apk/{name}/{version}` | `--out`, `--version` (default: newest) | none | - | - | no tool | hand-written | picks the newest version, writes a file, checks its digest |
| `artifacts fetch deployed-pacts` | `GET /maintenance/api/deployed-pacts`; GET maven jar per pact | `--out` | none | yes: adds `files` to each pact and `out` | - | no tool | hand-written | downloads and unpacks jars into files; the contract tests of the Go services run it (qits-integrations-golib) |

## agents

An agent is named by its id or by a work item, as the first word or with `--work`. A work item means the one active agent that was dispatched on it, else the one it is assigned to; the service finds it, and none is exit 1. `stop` and `discard` by a work item are refused (HTTP 409, exit 1) when the agent holds other open items; its id goes through.

| Command | Operations | Not in the spec | stdin | JSON differs | Notes | MCP | Verdict | Reason or service change |
|---|---|---|---|---|---|---|---|---|
| `agents list` | `GET /workspaces/api/agents` | - | none | no | - | read | generated | `projectId` takes a slug or name, `workId` a qualified id, `state` any case |
| `agents show` | `GET /workspaces/api/agents/{id}` | - | none | no | - | read | generated | `{id}` also takes a work item |
| `agents usage` | `GET /workspaces/api/agents/{id}/usage` | - | none | no | - | read | generated | - |
| `agents prompt` | `POST /workspaces/api/agents/{id}/prompt` | - | none | no | - | write | generated | `{id}` also takes a work item; `--work` and the first positional are one argument |
| `agents interrupt` | `POST /workspaces/api/agents/{id}/interrupt` | - | none | no | - | write | generated | `{id}` also takes a work item |
| `agents stop` | `POST /workspaces/api/agents/{id}/stop` | - | none | no | - | write | generated | `{id}` also takes a work item |
| `agents restart` | `POST /workspaces/api/agents/{id}/restart` | - | none | no | - | write | generated | `{id}` also takes a work item |
| `agents renew-token` | `POST /workspaces/api/agents/{id}/renew-token` | - | none | no | - | write | generated | `{id}` also takes a work item |
| `agents cancel-renew-token` | `DELETE /workspaces/api/agents/{id}/renew-token` | - | none | no | - | write | generated | `{id}` also takes a work item |
| `agents sessions` | `GET /workspaces/api/agents/{id}/sessions` | - | none | no | the table counts subagents | read | generated | `{id}` also takes a work item |
| `agents transcript` | `GET /workspaces/api/agents/{id}/sessions/{sessionId}/transcript?limit=` | `--work` shifts the positionals | none | no; the text form parses each line into turns, stderr names the part before | - | read | hand-written | the text form parses the harness's lines into turns. The service takes the work item |
| `agents chat` | `GET /workspaces/agent/{agentId}/log?channel=TRANSCRIPT` | channel is a constant | none | no; the text form sorts and parses the lines into turns | - | read | hand-written | the text form parses the harness's lines into turns. The service takes the work item |
| `agents attach` | WebSocket `/workspaces/agent/{agentId}/terminal` | - | text (the terminal) | has no json form | raw terminal | no tool | hand-written | a terminal |
| `agents files list` | `GET /workspaces/agent/{agentId}/files` | - | none | no | - | read | hand-written | the answer is a list of texts: the format has no table of plain texts |
| `agents files read` | `GET /workspaces/agent/{agentId}/files/content` | - | none | no | a binary file is named, not printed | read | generated | `{id}` also takes a work item; proxied to the daemon |
| `agents files detect` | `GET /workspaces/agent/{agentId}/detection` | - | none | no | - | read | generated | `{id}` also takes a work item; proxied to the daemon |
| `agents images list` | `GET /workspaces/agent/{agentId}/images` | defaults agent to `QITS_AGENT_ID` (or token `agent` claim on MCP) | none | no | lists submitted element captures and their pitch counts/notes | read | hand-written | defaults agent from `QITS_AGENT_ID`/token claim and formats pitch summary columns |
| `agents images pitch` | `POST /workspaces/agent/{agentId}/images/{imageId}/pitches` | defaults agent to `QITS_AGENT_ID` (or token `agent` claim on MCP); accepts container path or filename in `--image`; local files via `--html`/`--png`/`--html-stdin` on CLI or inline `--html-content`/`--image-base64` on MCP | optional (`--html-stdin` on CLI) | no | submits a versioned scriptless HTML and/or PNG pitch revision for F7 preview | write | hand-written | reads local HTML/PNG files or stdin on CLI, normalizes `--image` container paths, and blocks local file reads on MCP |
| `agents discard` | `POST /workspaces/api/agents/{id}/discard` | - | none | no | - | write | generated | `{id}` also takes a work item |
| `agents draft show` | `GET /workspaces/api/agents/{id}/prompt-draft` | - | none | yes: a 404 becomes {"draft": null} with exit 0; the text form reads JSON inside the content string | - | read | hand-written | a 404 becomes `{"draft": null}` with exit 0, and the text is inside a JSON string |
| `agents draft save` | `PUT /workspaces/api/agents/{id}/prompt-draft` | - | none | no | - | write | generated | `{id}` also takes a work item; the body takes the plain `text` |
| `agents draft discard` | `DELETE /workspaces/api/agents/{id}/prompt-draft` | - | none | 204: json prints nothing | - | write | generated | `{id}` also takes a work item |
| `agents adhoc new` | `GET` and `POST /workspaces/api/adhoc/agents`, `GET /workspaces/api/adhoc/agents/{id}`, `POST …/{id}/start`, `/stop`, `/replace` and `/removal`, `DELETE …/{id}` and `…/{id}/removal`, with `--admin` `"admin": true` in the body of the first `POST`; `POST /workspaces/api/adhoc/leases/{id}/claim` and `/report`, `POST /workspaces/api/adhoc/leases/removed`; `GET /projects/api/projects`, `GET /githost/api/projects/{project}/repositories`, `GET /projects/api/projects/{projectId}/work`; with `--work` `GET` and `PATCH /projects/api/work/{entity}`; `GET /release/api/projects/{projectId}/release-requests`, `GET /release/api/projects/{projectId}/release-requests/{requestId}`, `GET /events/api/stream`, `GET /events/api/events`; the daemon in the container: `GET agent-worktrees/{agentId}`, WebSocket `terminal/commands/{commandId}`; the reads of `update` | takes over the terminal | no | none | runs a container with two volumes in the local Docker, after short ones that look for the git mirror of this machine and link the repositories from it into `/srv/qits/workspaces/<workspace>-<platform>`, and `agents adhoc hold`; F12 may replace the running binary as `update` does, and goes on as the new one (`restore`, with the hidden `--update` when the container is to be updated too); may run `claude auth status`; state files | no tool | hand-written | needs a terminal, starts a process, local files; for an admin agent (QITS_TOKEN) it is one `POST /workspaces/api/adhoc/agents`, without Docker, terminal or files |
| `agents adhoc list` | `GET /workspaces/api/adhoc/agents`, `POST /workspaces/api/adhoc/leases/removed` | - | none | yes: names the fields for a person | deletes what this machine still has of a workspace that you removed in the app, as every `agents adhoc` command does | no tool | hand-written | it is for the caller's machine; for an admin agent only the `GET` |
| `agents adhoc restore` | as `agents adhoc new` | as `agents adhoc new`; a picker without a name; `--refill` makes new files for a workspace whose directory is gone, which is refused otherwise; a container that Docker cannot end, for a process in it outlives SIGKILL, is renamed to `qits-adhoc-<key>-stuck-<id>` and removed when it has ended | no | none | as `agents adhoc new` | no tool | hand-written | needs a terminal, starts a process, local files; for an admin agent one `POST …/{id}/start` |
| `agents open` | `GET /workspaces/api/agents`, `GET /workspaces/api/agents/{id}`, `GET /workspaces/api/adhoc/agents`, `POST /workspaces/api/adhoc/agents/{id}/replace`, `GET /workspaces/api/workspaces/{id}`, `GET /githost/api/repositories/{name}/branches?project={slug}`; `WS /workspaces/agent/{id}/terminal`; the reads of the heading as `agents adhoc new` | the agent's terminal below a heading; a list of workspaces without an agent; hidden `--web` for browser terminals | no | none | 0 closed or ended, 1 failed, 2 used wrongly | no tool | hand-written | needs a terminal, local files |
| `agents adhoc stop` | `GET /workspaces/api/adhoc/agents/{id}`, `POST …/{id}/stop?command={commandId}`, `GET /workspaces/api/adhoc/agents`, `POST /workspaces/api/adhoc/leases/{id}/report`, `POST /workspaces/api/adhoc/leases/removed` | - | no | none | stops the container with its last agent | no tool | hand-written | local Docker; for an admin agent only the calls on `…/{id}` |
| `agents adhoc remove` | `GET` and `DELETE /workspaces/api/adhoc/agents/{id}`, with `--resolve` `POST …/{id}/removal`, `POST /workspaces/api/adhoc/leases/{id}/report`, `POST /workspaces/api/adhoc/leases/removed` | - | no | none | removes the container, its volumes and its directory below `/srv/qits/workspaces` with the last agent | no tool | hand-written | local Docker; for an admin agent only the calls on `…/{id}` |
| `agents adhoc transition` | `POST /workspaces/api/adhoc/agents/{id}/transition`; with `--cancel` `DELETE /workspaces/api/adhoc/agents/{id}/transition` | `--cancel` chooses DELETE and excludes `--harness` and `--reason` | none | no | starts a harness transition (or handover-only decommission without `--harness`), or cancels one in HANDOVER | no tool | hand-written | two operations (`POST` and `DELETE` behind `--cancel`) for the caller's ad-hoc agents |
| `agents adhoc hold` | `GET /workspaces/api/adhoc/agents`, `POST /workspaces/api/adhoc/agents/{id}/replace`, `POST /workspaces/api/adhoc/leases/{id}/report` and `/claim`, `POST /workspaces/api/adhoc/leases/removed` | hidden; qits starts it | no | none | runs as long as the container; deletes it with its volumes and directory when you removed the workspace | no tool | hand-written | local Docker |
| `agents claude hook work-links` | `GET /projects/api/projects`, in a detached process | hidden `--refresh` | json (a Claude event) | makes its own json for Claude | cache and state files; always exit 0 | no tool | hand-written | client logic, local files, starts a process |
| `agents claude statusline work-items` | GET projects work item for each id, and `POST /workspaces/api/agents/me/quota` as an agent of the platform, each in a detached process | hidden `--refresh`, `--report-quota` | json (the Claude status line) | has no json form | reads the transcript file, cache files; always exit 0 | no tool | hand-written | client logic, local files, starts a process |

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
| qits-githost-goservice | `getRaw` | `repositories raw` | `--project`, `--repository`, `--path`, `--rev`, `--out` `<file>` | read | planned | binary: writes a file |
| qits-githost-goservice | `getRepository` | none | - | - | - | `repositories branches` lists the branches; add the default branch there |
| qits-githost-goservice | `getRepositoryFile` | `repositories file` | `--project`, `--repository`, `--path`, `--rev` | read | change S | declare the answer in the spec |
| qits-githost-goservice | `getRepositoryTree` | `repositories tree` | `--project`, `--repository`, `--rev` | read | change S | declare the answer in the spec |
| qits-githost-goservice | `listRepositories` | `repositories stored` | - | read | hand-written | the table has the column UNREADABLE only when the git host cannot read a repository; a column of the spec is always there |
| qits-githost-goservice | `listTags` | `repositories tags` | `--project`, `--repository`, `--limit` | read | change S | declare the answer in the spec |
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
| qits-projects-goservice | `listWrapperClosings` | `projects wrapper-closings` | `--project` | read | generated | takes slug, name or id |
| qits-projects-goservice | `reprioritizeWork` | `work rank` | `--entity`, `--above` or `--below` | write | generated | as `ideas rank` |
| qits-projects-goservice | `startAgent` | `projects agents start` | `--project`, `--name` | write | change S | accept slug and name for the project |
| qits-release-service | `getReleaseRequestApprovalEligibility` | `release-request eligibility` | `--request` | read | generated | without `--repository` it is the request's own |
| qits-release-service | `getReleaseRequestArtifacts` | `release-request artifacts` | `--request` | read | generated | without `--repository` it is the request's own |
| qits-release-service | `listReleaseRequestChanges` | `release-request changes` | `--request` | read | generated | without `--repository` it is the request's own |
| qits-release-service | `getReleaseRequestChangeDiff` | `release-request changes diff` | `--request`, `--path` | read | generated | without `--repository` it is the request's own |
| qits-release-service | `getReleaseRequestSubmoduleChanges` | `release-request changes submodule` | `--request`, `--path` | read | generated | without `--repository` it is the request's own |
| qits-release-service | `getReleaseRequestSubmoduleChangeDiff` | `release-request changes submodule-diff` | `--request`, `--path`, `--file` | read | generated | without `--repository` it is the request's own |
| qits-release-service | `setReleaseSourcePriority` | `release-request set-priority` | `--request`, `--branch`, `--priority` | write | generated | without `--repository` it is the request's own |
| qits-release-service | `waiveReleaseRequestAutomations` | `release-request waive-automations` | `--request`, `--sha`, `--reason` | write | generated | asks for confirmation |
| qits-system-goservice | `getTargetHealth` | `targets health` | `--target` | read | change S | accept the target name; declare the answer in the spec |
| qits-system-goservice | `getTargetInstallScript` | none | - | - | - | `targets create` prints the line that fetches and runs it |
| qits-workspace-godaemon | `detect` | none | - | - | - | `agents files detect` exists |
| qits-workspace-godaemon | `listFiles` | none | - | - | - | `agents files list` exists |
| qits-workspace-godaemon | `readFile` | none | - | - | - | `agents files read` exists |
| qits-workspace-godaemon | `getCommandLog` | none | - | - | - | `agents chat` reads the log of the agent's last command |
| qits-workspaces-goservice | `getAgentActiveProcess` | `agents active-process` | `<agent>` | read | change S | accept what `agents show` accepts for an agent; as `workspaces active-process` |

`listBumps` and `listPendingBumps` of qits-maintenance are gone from the service and from the landing app, so they get no command.
