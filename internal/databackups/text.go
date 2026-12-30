package databackups

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var readRoles = []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:system", "qits:agent"}

var listText = index.Command{
	Command: "data-backups list",
	Summary: "List every deployed component's data backups, largest first, with the shared-once repository total, what is backed up, whether it is declared or default, space used, and the latest backup and restore-test runs.",
	Notes: []string{
		"Reads GET /orchestrator/api/backups.",
		"Repository total space is deduplicated and shared once across all components and snapshots.",
		"Use `qits data-backups show --project <slug> --component <repo>` for one component's databases, directories, copies, excluded items and tables with their reasons, recent snapshots, and latest restore test.",
		"For external GitHub mirror copies of git repositories, use `qits repositories backup`.",
	},
	Examples: []string{
		"qits data-backups list",
		"qits data-backups list -o json",
	},
	Method: "GET",
	Path:   "/orchestrator/api/backups",
	Roles:  readRoles,
}

var showText = index.Command{
	Command: "data-backups show",
	Summary: "Show one component's data backup details: its databases, directories, copies, space, whether each is declared or default, what is left out with its reason, recent snapshots, and the latest restore test.",
	Notes: []string{
		"Reads GET /orchestrator/api/backups/projects/{slug}/components/{repo}.",
		"Excluded directories and excluded tables are listed with the reason declared by the component.",
	},
	Examples: []string{
		"qits data-backups show --project qits --component qits-release-service",
		"qits data-backups show --project qits --component qits-release-service -o json",
	},
	Method: "GET",
	Path:   "/orchestrator/api/backups/projects/{slug}/components/{repo}",
	Roles:  readRoles,
	Args: []index.Arg{
		{
			Key:         "project",
			In:          "path",
			Name:        "slug",
			Options:     []string{"--project"},
			Label:       "slug",
			Type:        "string",
			Required:    true,
			Completes:   "projects list",
			Description: "The project slug, as `qits projects list` shows it.",
		},
		{
			Key:         "component",
			In:          "path",
			Name:        "repo",
			Options:     []string{"--component"},
			Label:       "repo",
			Type:        "string",
			Required:    true,
			Completes:   "repositories list",
			Description: "The component's repository name (or component name), as `qits data-backups list` shows it.",
		},
	},
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"data-backups": {
		Summary: "Platform data backups of every component's databases and files, managed by qits-orchestrator: list shows all components largest-first with the shared-once repository total, and show inspects one component's databases, directories, copies, defaults, exclusions with reasons, recent snapshots, and latest restore test.",
		Notes: []string{
			"Reading takes qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent.",
			"For external GitHub mirror copies of git repositories, use `qits repositories backup`.",
			"--output and --orchestrator-url may come before or after the command.",
		},
	},
}
