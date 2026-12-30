package repositories

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

// Commands are written by hand until the services have what docs/commands.md
// names.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "repositories list",
			Summary: "List the project's repositories: name, archetype, component and id. --project may come before or after list. Reads GET /githost/api/projects/{project}/repositories.",
			Notes: []string{
				"With --all instead of --project it lists every project's repositories, as the platform's Repositories page does: name, archetype, whether its wrapper declares it, the slug of its project and id (GET /githost/api/repository-records).",
				"Archived repositories are hidden unless --archived is given, which includes them alongside live ones and adds an ARCHIVED column to the table.",
				"The githost follows the projects service's rows: a repository made a moment ago shows up within about a minute.",
				"When a repository's last backup says the project's GitHub backup token is missing or rejected (AUTH_REQUIRED, or the egress answering 502 for a secret it does not hold), the table is followed by GitHub's fine-grained token form prefilled for the backup organisation (https://github.com/settings/personal-access-tokens/new?name=qits-backup-<org>&description=...&target_name=<org>&contents=write&administration=write&expires_in=365) and the single command that tests and stores it: qits egress secrets set GITHUB_BACKUP --project <slug>. Choose All repositories on the form; qits-deployments redeploys qits-egress-goservice automatically after storing the token.",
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
			Command: "repositories remote-login",
			Summary: "Attach this terminal to a repository's backup-remote sign-in: the server runs an interactive git push to the backup remote, and git's username and password prompts come here. What you answer fills the credential store every backup of the project pushes with, so one sign-in fixes every repository whose last backup says AUTH_REQUIRED.",
			Notes: []string{
				"Without --repository it is the project repository (the one whose .gitmodules names the others), as the project page's Backups panel uses: what the sign-in authenticates is the host, not the repository. The repository needs a backup remote.",
				"Ctrl-] detaches; the sign-in waits about a minute for you to attach again (run the same command), and the server replays what the terminal held. Every other key goes to git. A dropped connection attaches again after 0.5, 1, 2, 4 and 4 s.",
				"When the sign-in ends (git exits, or the server refuses in the terminal, for example because a push is already running), it asks for every backup of the project to run again (POST /githost/api/projects/{project}/repositories/backup-sync), waits 3 s and prints each repository's last backup as the githost's repository list holds it. The pushes run in the background, so a result still says AUTH_REQUIRED until its push has run: ask again with `qits repositories list -o json`.",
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
	operation.Command("githost", index.Command{
		Command: "repositories stored",
		Summary: "List what the git host stores: every repository's id, and whether its default branch is protected.",
		Notes: []string{
			"`qits repositories list --all` shows the records of the repositories: name, project and archetype.",
			"A repository the git host cannot read is listed too: it is there, but damaged. The table then has a column UNREADABLE, with yes for each of them; -o json marks it with unreadable.",
		},
		Examples: []string{
			"qits repositories stored",
			"qits repositories stored -o json",
		},
		Method: "GET", Path: "/githost/api/repositories",
	}, nil, stored),
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"repositories backup": {
		Summary: "GitHub mirror copies of a project's git repositories on an external forge (not component data backups — use `qits data-backups` for database and file backups): set says where the wrapper is copied to and the others follow, show tells where and with which sign-in, remove ends the copies, reset makes one copy's main ours when it shares no history with ours.",
		Notes: []string{
			"This manages external GitHub mirror copies of git repositories only. For platform backups of component databases and files, use `qits data-backups list` and `qits data-backups show`.",
		},
	},
}

// needed: a list of repositories, such as TAB's, is of one project.
func needed(arg index.Arg) index.Arg {
	arg.Needed = true
	return arg
}
