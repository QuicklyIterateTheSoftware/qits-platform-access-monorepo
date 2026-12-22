package repositories

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

// Commands are written by hand until the services have what docs/commands.md
// names.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "repositories list",
			Summary: "List the project's repositories: name, archetype, component and id. --project may come before or after list. Reads GET /githost/api/projects/{id}/repositories.",
			Notes: []string{
				"With --all instead of --project it lists every project's repositories, as the platform's Repositories page does: name, archetype, whether its wrapper declares it, project id and id (GET /githost/api/repository-records).",
				"Archived repositories are hidden unless --archived is given, which includes them alongside live ones and adds an ARCHIVED column to the table.",
				"The githost follows the projects service's rows: a repository made a moment ago shows up within about a minute.",
				"When a repository's last backup says the project's GitHub backup token is missing or rejected (AUTH_REQUIRED, or the egress answering 502 for a secret it does not hold), the table is followed by GitHub's fine-grained token form prefilled for the backup organisation (https://github.com/settings/personal-access-tokens/new?name=qits-backup-<org>&description=...&target_name=<org>&contents=write&administration=write&expires_in=365) and the command that stores it: qits deployments settings set --application qits-egress-goservice --environment dev --key QITS_EGRESS_SECRET_PROJECT_<SLUG>_GITHUB_BACKUP --secret. Select All repositories on the form, and redeploy qits-egress-goservice after storing the token.",
			},
			Examples: []string{
				"qits repositories --project qits list",
				"qits repositories list --project qits --archived",
				"qits repositories list --project qits -o json",
				"qits repositories list --all",
			},
			Args: []index.Arg{
				{Key: "all", Options: []string{"--all"}, Type: "boolean",
					Description: "Every project's repositories, not one project's."},
				{Key: "archived", Options: []string{"--archived"}, Type: "boolean",
					Description: "Include archived repositories alongside live ones."},
				needed(resolve.Optional(resolve.ProjectArg)),
			},
		},
		Reads: true,
		Run:   list,
	},
	{
		Command: index.Command{
			Command: "repositories create",
			Summary: "Create a repository in the project: a blank one on the platform's git host, seeded with the repository template, and mounted in the project's wrapper.",
			Notes: []string{
				"The NAME says what kind of component it is to a reader; it decides nothing. State the kind with --archetype, or leave it to the repository's own .config/qits/repository.yml (repository.archetype), which a wrapper reconcile applies. With neither, the repository has no archetype until one is declared. Name the repository <component>[-<modifier>]-<role> all the same, so a reader still sees the role.",
				"--component places the wrapper entry at components/<component>/<name>. Without it the wrapper's own layout decides.",
				"--archetype: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or IMAGE, any case. Anything else is left for the service to refuse.",
				"Creating a repository needs the role qits:admin or qits:agent.",
				"The command prints what the service answered: the name, the archetype (if any was declared), the component, the id, and the wrapper path the entry was written at.",
			},
			Examples: []string{
				"qits repositories --project qits create qits-docs-app --component qits-docs --archetype app",
				"qits repositories create qits-payments-service --project qits --component qits-payments --archetype service",
				"qits repositories --project qits create qits-docs-app -o json",
			},
			ExitCodes: []string{
				"The repository exists and the wrapper names it.",
				"The platform refused (the message names the status and what to do next), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "name", Position: 1, Type: "string", Label: "name", Required: true,
					Description: "The repository's name. Its role suffix tells a reader what kind of component it is, but decides nothing: state the kind with --archetype. It is also what ../<name>.git resolves to."},
				{Key: "component", Options: []string{"--component"}, Type: "string", Label: "component", Completes: "repositories list", Column: "COMPONENT",
					Description: "The technical component to mount the entry under: components/<component>/<name>. Default: the wrapper's own layout decides."},
				{Key: "archetype", Options: []string{"--archetype"}, Type: "string", Label: "archetype", Offers: []string{"SERVICE", "DAEMON", "LIBRARY", "FRONTEND", "APP", "CLI", "IMAGE"},
					Description: "The kind of component this is: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or IMAGE, any case. Default: none: the repository has no archetype until this, or its .config/qits/repository.yml, declares one."},
				resolve.ProjectArg,
			},
		},
		Run: create,
	},
	{
		Command: index.Command{
			Command: "repositories delete",
			Summary: "Delete a repository for good: its row and its bare repository on the platform's git host. Its history is destroyed and cannot be brought back from the git host.",
			Notes: []string{
				"Delete is not how a repository is retired. To retire a repository, archive it (`qits repositories archive`): its history stays, and unarchive brings it back.",
				"The githost deletes only an archived repository or one with no history. A repository that has history and is not archived is refused (HTTP 409, archive-first), and so is one the wrapper still declares (HTTP 409, still-declared); the service's own sentence is printed. Deleting an archived repository destroys its history for good.",
				"Sends DELETE /githost/api/repositories/{id}.",
				"Needs qits:admin; anybody else gets HTTP 403.",
			},
			Examples: []string{
				"qits repositories --project qits delete --repository archived_qits-old-service",
			},
			ExitCodes: []string{
				"The repository is gone.",
				"The platform refused (for example your roles, HTTP 403, a repository it does not know, HTTP 404, one with history that is not archived, HTTP 409 archive-first, or one the wrapper still declares, HTTP 409 still-declared), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				resolve.ProjectArg,
			},
		},
		Run: remove,
	},
	{
		Command: index.Command{
			Command: "repositories reconcile",
			Summary: "Bring the project's repository rows in line with what its wrapper declares on main, as the Repositories page's Reconcile does: an entry with no row gets one, a row's archetype and component follow the repository's own declaration.",
			Notes: []string{
				"Sends POST /githost/api/projects/{id}/repositories/reconcile and prints each wrapper entry with what was done to it.",
				"It asks the githost and touches only the repository rows. The project's own configuration (project.yml) and its dns record are `qits projects reconcile`, which asks the projects service.",
			},
			Examples: []string{
				"qits repositories --project qits reconcile",
				"qits repositories reconcile --project qits -o json",
			},
			ExitCodes: []string{
				"The rows follow the wrapper.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				resolve.ProjectArg,
			},
		},
		Run: reconcile,
	},
	{
		Command: index.Command{
			Command: "repositories archive",
			Summary: "Archive a repository in the catalog: rename it to archived_<name> and hide it from default lists.",
			Notes: []string{
				"Runs safety pre-checks first: wrapper and agent-config repositories cannot be archived, no active deployments, active CI runs, open release requests or live pact or artifact-pin dependents may exist, and archived_<name> must be free. When checks pass, renames any GitHub backup twin to archived_<name>, atomically marks the repository archived and renames it to archived_<name> in the catalog, and opens a wrapper release request on archive/<name> to remove the submodule entry when declared.",
				"Published packages are kept by default. Pass --purge to also purge the repository's published packages from qits-artifacts (irreversible).",
				"Idempotent (outcome unchanged) when already archived and --purge is not set.",
				"POST /githost/api/repositories/{id}/archive.",
				"Needs qits:admin, qits:admin-agent, qits:desk-admin, or qits:desk bound to its own project; qits:agent alone is refused (HTTP 403).",
			},
			Examples: []string{
				"qits repositories --project qits archive --repository qits-ci-service",
				"qits repositories --project qits archive --repository qits-ci-service --purge",
			},
			ExitCodes: []string{
				"The repository is archived (outcome archived) or was already archived (outcome unchanged).",
				"The platform refused (for example a safety pre-check blocker such as active deployments, active CI runs, open release requests, live dependents, target name taken, or --purge on an already-archived repository, HTTP 409), or cannot be reached (HTTP 502 or 503).",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				{Key: "purge", Options: []string{"--purge"}, Type: "boolean",
					Description: "Also purge the repository's published packages from qits-artifacts (irreversible). Packages are kept by default."},
				resolve.ProjectArg,
			},
		},
		Run: archive,
	},
	{
		Command: index.Command{
			Command: "repositories unarchive",
			Summary: "Take a repository out of the archive: strip the archived_ prefix, rename any GitHub backup twin back, and restore it in the catalog so it appears in default lists again.",
			Notes: []string{
				"Does not modify the project wrapper; re-add the submodule there if needed. Idempotent (outcome unchanged) when the repository is not archived.",
				"POST /githost/api/repositories/{id}/unarchive.",
				"Needs qits:admin, qits:admin-agent, qits:desk-admin, or qits:desk bound to its own project; qits:agent alone is refused (HTTP 403).",
			},
			Examples: []string{
				"qits repositories --project qits unarchive --repository archived_qits-ci-service",
			},
			ExitCodes: []string{
				"The repository is active again (outcome unarchived) or was already active (outcome unchanged).",
				"The platform refused (for example the restored name is invalid or already taken, HTTP 409), or cannot be reached (HTTP 502).",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				resolve.ProjectArg,
			},
		},
		Run: unarchive,
	},
	{
		Command: index.Command{
			Command: "repositories restore",
			Summary: "Bring back a repository that is gone from the platform's git host, from its GitHub backup twin, straight into the archive: the repository comes back as archived_<name>, archived in the catalog, and its twin is renamed to archived_<name>.",
			Notes: []string{
				"--name is the repository's original name, without archived_. Without --url the githost finds the twin by that name; --url names the twin when it lives elsewhere. Take it out of the archive afterwards with unarchive, if it is to live again.",
				"A live repository with that name is refused (HTTP 409, still-present): archive that one instead. A name with no twin is refused (HTTP 404, no-twin). Restoring again answers the archived_<name> repository already there.",
				"POST /githost/api/projects/{id}/repositories/restore.",
				"Needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent alone is refused (HTTP 403).",
			},
			Examples: []string{
				"qits repositories --project qits restore --name qits-maintenance-service",
				"qits repositories --project qits restore --name qits-old-service --url https://github.com/example-org/qits-old-service.git --component qits-old --archetype service",
			},
			ExitCodes: []string{
				"The repository is restored into the archive, or was already restored.",
				"The platform refused (for example your roles, HTTP 403, no backup twin, HTTP 404 no-twin, a live repository with that name, HTTP 409 still-present, or a refused --url, HTTP 400), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "name", Options: []string{"--name"}, Type: "string", Label: "name", Required: true,
					Description: "The repository's original name (required), without archived_."},
				{Key: "url", Options: []string{"--url"}, Type: "string", Label: "url",
					Description: "The backup twin's url. Default: the githost finds the twin by --name."},
				{Key: "component", Options: []string{"--component"}, Type: "string", Label: "component", Completes: "repositories list", Column: "COMPONENT",
					Description: "The technical component the repository belongs to. Default: none."},
				{Key: "archetype", Options: []string{"--archetype"}, Type: "string", Label: "archetype", Offers: []string{"SERVICE", "DAEMON", "LIBRARY", "FRONTEND", "APP", "CLI", "IMAGE"},
					Description: "The kind of component it is: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or IMAGE, any case. Default: none."},
				resolve.ProjectArg,
			},
		},
		Run: restore,
	},
	{
		Command: index.Command{
			Command: "repositories branches",
			Summary: "List a repository's branches: each with its parent, how far it is ahead of and behind that parent, and whether it can be cleaned up (fully merged, nothing depends on it).",
			Notes: []string{
				"Reads GET /githost/api/repositories/{id}/branches. CLEANUP shows - for every branch until the githost asks qits-workspaces what holds a branch.",
			},
			Examples: []string{
				"qits repositories --project qits branches --repository qits-ci-service",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				resolve.ProjectArg,
			},
		},
		Reads: true,
		Run:   branches,
	},
	{
		Command: index.Command{
			Command: "repositories commits",
			Summary: "List the commits on a branch that are not on its parent, newest first, each with the files it changed.",
			Notes: []string{
				"Reads GET /githost/api/repositories/{id}/commits?branch=<branch>. The table shows hash, date, author, file count and subject; -o json adds the full message, the files and the parents. The githost sends at most 1000 commits, and says so on stderr when it cut the list.",
			},
			Examples: []string{
				"qits repositories --project qits commits --repository qits-ci-service --branch ticket/x",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				{Key: "branch", Options: []string{"--branch"}, Type: "string", Label: "branch", Required: true, Completes: "repositories branches",
					Description: "The branch whose commits to list (required)."},
				resolve.ProjectArg,
			},
		},
		Reads: true,
		Run:   commits,
	},
	{
		Command: index.Command{
			Command: "repositories commit-changes",
			Summary: "List the files one commit changed against its first parent, or against --parent: path, old path for a rename, and change type.",
			Notes: []string{
				"Reads GET /githost/api/repositories/{id}/commits/{hash}/changes. Use commit-diff for one file's diff. The githost sends at most 2000 files, and says so on stderr when it cut the list.",
			},
			Examples: []string{
				"qits repositories --project qits commit-changes --repository qits-ci-service --commit 1a2b3c4",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				{Key: "commit", Options: []string{"--commit"}, Type: "string", Label: "hash", Required: true,
					Description: "The commit (required): its full or short hash."},
				{Key: "parent", Options: []string{"--parent"}, Type: "string", Label: "hash",
					Description: "The commit to compare against. Default: the commit's first parent."},
				resolve.ProjectArg,
			},
		},
		Reads: true,
		Run:   commitChanges,
	},
	{
		Command: index.Command{
			Command: "repositories commit-diff",
			Summary: "Print the unified diff of one file in one commit, against the same base as commit-changes. A binary file or a pure rename has an empty diff.",
			Notes: []string{
				"Reads GET /githost/api/repositories/{id}/commits/{hash}/diff?path=<path>. A diff over 1 MiB comes without its text, and a line on stderr says so.",
			},
			Examples: []string{
				"qits repositories --project qits commit-diff --repository qits-ci-service --commit 1a2b3c4 --path README.md",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				{Key: "commit", Options: []string{"--commit"}, Type: "string", Label: "hash", Required: true,
					Description: "The commit (required): its full or short hash."},
				{Key: "path", Options: []string{"--path"}, Type: "string", Label: "path", Required: true,
					Description: "The file (required): its path in the repository."},
				{Key: "parent", Options: []string{"--parent"}, Type: "string", Label: "hash",
					Description: "The commit to compare against. Default: the commit's first parent."},
				resolve.ProjectArg,
			},
		},
		Reads: true,
		Run:   commitDiff,
	},
	{
		Command: index.Command{
			Command: "repositories commit-subjects",
			Summary: "Count how many of a branch's newest commits fit one of qits-githost's accepted commit-message variants, and list the ones that fit none of them.",
			Notes: []string{
				"The variants: MERGE (any merge commit), BUMP (bump(<group>): N dependencies), RELEASE (release(<version>): ...), PLATFORM (chore(platform): ...), and SUBJECT (term(<project>-<n>[, <project>-<n>]): message, for example feat(qits-1337): add the export). qits-githost refuses a new commit that fits none of them, on every repository; a commit made before the rule took effect may still show as non-complying.",
				"Reads GET /githost/api/repositories/{id}/commit-subjects.",
			},
			Examples: []string{
				"qits repositories --project qits commit-subjects --repository qits-ci-service",
				"qits repositories --project qits commit-subjects --repository qits-ci-service --branch ticket/x --limit 20",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				{Key: "branch", Options: []string{"--branch"}, Type: "string", Label: "branch", Completes: "repositories branches",
					Description: "The branch to read. Default: the repository's main branch."},
				{Key: "limit", Options: []string{"--limit"}, Type: "integer", Label: "n",
					Description: "How many of the newest commits to read. Default 100, at most 1000."},
				resolve.ProjectArg,
			},
		},
		Reads: true,
		Run:   commitSubjects,
	},
	{
		Command: index.Command{
			Command: "repositories remote-login",
			Summary: "Attach this terminal to a repository's backup-remote sign-in: the server runs an interactive git push to the backup remote, and git's username and password prompts come here. What you answer fills the credential store every backup of the project pushes with, so one sign-in fixes every repository whose last backup says AUTH_REQUIRED.",
			Notes: []string{
				"Without --repository it is the project repository (the one whose .gitmodules names the others), as the project page's Backups panel uses: what the sign-in authenticates is the host, not the repository. The repository needs a backup remote.",
				"Ctrl-] detaches; the sign-in waits about a minute for you to attach again (run the same command), and the server replays what the terminal held. Every other key goes to git. A dropped connection attaches again after 0.5, 1, 2, 4 and 4 s.",
				"When the sign-in ends (git exits, or the server refuses in the terminal, for example because a push is already running), it asks for every backup of the project to run again (POST /githost/api/projects/{id}/repositories/backup-sync), waits 3 s and prints each repository's last backup as the githost's repository list holds it. The pushes run in the background, so a result still says AUTH_REQUIRED until its push has run: ask again with `qits repositories list -o json`.",
				"With stdin not a terminal it only streams what the terminal prints: nothing is typed.",
				"WS /githost/api/repositories/{id}/remote-login. Needs qits:admin or qits:admin-agent; qits:agent alone is refused, and so is qits:desk-admin: the socket runs an interactive push to the forge, and the delivery desk never pushes (epic qits-1621).",
				"git asks for a username and a password: give a scoped personal access token, not the account's password. Nothing is echoed at the password prompt.",
				"Not an MCP tool: it needs a terminal and runs until the sign-in ends.",
			},
			Examples: []string{
				"qits repositories remote-login --project qits",
				"qits repositories remote-login --project qits --repository qits-ci-service",
			},
			ExitCodes: []string{
				"The sign-in ended and the backups were asked to run again, you detached (Ctrl-]), or it was stopped (SIGINT, SIGTERM). A 0 does not say the sign-in worked: the backups say that.",
				"The platform refused (the socket or the backups), the repository has no backup remote, or the connection dropped and five attempts to attach again failed.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				resolve.Optional(resolve.RepositoryArg),
				resolve.ProjectArg,
			},
		},
		NoMCP:   "it needs a terminal",
		Behaves: handwritten.Terminal,
		Run:     remoteLogin,
	},
	{
		Command: index.Command{
			Command: "repositories backup reset",
			Summary: "Reset a repository's backup twin whose main shares no history with ours, such as a forge's seed commit (a README the forge created): ordinary backups are refused on such a twin, and this makes its main ours.",
			Notes: []string{
				"The service probes the twin's main and decides. A twin with no main, at ours or behind ours is fast-forwarded, with no force (kind FAST_FORWARD). A twin whose main shares no commit with ours has its main replaced by ours (kind UNRELATED_RESET); only main is ever forced. A twin that is ahead of ours or diverged from a common base holds work the platform does not have: it is refused (HTTP 409, naming both shas) and nothing is pushed.",
				"The reset is recorded with who decided it and --reason.",
				"POST /githost/api/repositories/{id}/backup-reset.",
				"Only a person (qits:admin, signed in as a person) or the project's own delivery desk may reset a twin: the decision is that the forge's copy of main may be discarded. Agents, CI and another project's desk are refused (HTTP 403).",
				"The table prints the repository, the kind, the twin's main before and after, who decided and the reason. -o json prints the service's answer.",
			},
			Examples: []string{
				"qits repositories --project qits backup reset --repository qits-ci-service --reason \"The forge seeded the twin with a README commit.\"",
				"qits repositories backup reset --project qits --repository qits-ci-service --reason \"Seed commit\" -o json",
			},
			ExitCodes: []string{
				"The twin's main is ours now: fast-forwarded, or reset from unrelated history.",
				"The platform refused (for example your roles, HTTP 403, a repository it does not know, HTTP 404, or a twin that is ahead, diverged, moved meanwhile or missing, HTTP 409), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				resolve.RepositoryArg,
				{Key: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Required: true,
					Description: "Why the twin's main may be replaced (required). It is recorded with the reset."},
				resolve.ProjectArg,
			},
		},
		Run: backupReset,
	},
	{
		Command: index.Command{
			Command: "repositories loc",
			Summary: "List the lines of code of every repository at its main branch's tip, one row per repository and language: the language, its category (CODE, DATA, DOCS ...), and its lines in main sources and in tests. A repository not counted yet has one row with no language.",
			Notes: []string{
				"STATUS is COUNTED, STALE (counted at an older commit; a new count is on its way) or PENDING (not counted yet). Reads GET /githost/api/loc, and GET /githost/api/repository-records for the repositories' names.",
				"Lists every project's repositories; it takes no --project.",
				"-o json is the githost's answer as it came, by repository id.",
			},
			Examples: []string{
				"qits repositories loc",
				"qits repositories loc -o json",
			},
			Args: []index.Arg{
				resolve.Optional(resolve.ProjectArg),
			},
		},
		Reads: true,
		Run:   loc,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"repositories": {
		Summary: "The repositories of one project: list shows them, create stands a new one up, archive retires one, delete removes an archived one (or one with no history) for good, reconcile brings the rows in line with the wrapper. Release requests take a repository's id or name as --repository.",
		Notes: []string{
			"reconcile here is the repository rows alone; the project's own configuration (project.yml) and its dns record are `qits projects reconcile`.",
			"branches, commits, commit-changes, commit-diff and commit-subjects read one repository's git history; each takes the repository as --repository <id or name>.",
			"Every repository read and write (list, create, delete, reconcile, archive, unarchive, restore, the history reads, backup reset, remote-login and every lookup of --repository) asks the githost (qits-githost-goservice). The project itself is still looked up on the projects service.",
			"archive runs safety pre-checks, renames the repository to archived_<name> in the catalog (and its GitHub backup twin, when it has one), opens a wrapper release request to remove the submodule when declared, and with --purge also removes its published packages from qits-artifacts. unarchive strips archived_ and restores it in the catalog without touching the wrapper. restore brings back a repository that is gone from the git host, from its GitHub backup twin, straight into the archive as archived_<name>.",
			"To retire a repository, archive it. delete refuses a repository that has history and is not archived (HTTP 409, archive-first), and on an archived one it destroys the history for good.",
			"remote-login attaches this terminal to a repository's backup-remote sign-in, where git asks for the credentials the project's backups push with.",
			"The backups push to GitHub through qits-egress-goservice with the project's token, the setting QITS_EGRESS_SECRET_PROJECT_<SLUG>_GITHUB_BACKUP. When it is missing or rejected, list prints a prefilled link to GitHub's fine-grained token form for the backup organisation and the qits deployments settings set command that stores it.",
			"loc lists every repository's lines of code per language, as the githost counts them at its main branch's tip.",
			"backup reset makes a repository's backup twin ours when its main shares no history with ours (a forge's seed commit).",
			"A repository's name says the role it plays to a reader, but it decides nothing (owner ruling 2026-11-03): state the kind with create's --archetype, or declare it in the repository's own .config/qits/repository.yml (repository.archetype), which the wrapper reconcile applies. With neither, the repository simply has no archetype yet.",
		},
	},
	"repositories backup": {
		Summary: "A repository's backup twin, the copy on the forge the project's backups push to: reset makes the twin's main ours when it shares no history with ours (a forge's seed commit).",
	},
}

// needed: a list of repositories, such as TAB's, is of one project.
func needed(arg index.Arg) index.Arg {
	arg.Needed = true
	return arg
}
