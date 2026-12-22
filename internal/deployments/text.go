package deployments

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var settingsSetText = index.Command{
	Command: "deployments settings set",
	Summary: "Store one setting of an application in an environment. The value is read on stdin, never from a flag, so it stays out of the shell's history; one trailing line break is taken off.",
	Notes: []string{
		"--secret stores it as a secret: no answer sends its value back again. It prints the stored row with the value shown as ********, whether secret or not: the command never repeats what it was given.",
		"A terminal on stdin, or nothing on it, is refused with exit 2 and nothing is sent.",
		"The new value reaches the application on its next deployment: `qits deployments settings preview` shows what that would change.",
	},
	Examples: []string{
		"echo 'https://hooks.example.org' | qits deployments settings set --application qits-ci --environment dev --key WEBHOOK_URL",
		"qits deployments settings set --application qits-ci --environment dev --key API_TOKEN --secret < token.txt",
	},
	Method: "PUT", Path: "/deployments/api/settings/{application}/{environment}/{key}", Stdin: "body.value",
	Roles:    []string{"qits:admin", "qits:system"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "application", In: "path", Name: "application", Options: []string{"--application"}, Type: "string", Required: true, Completes: "deployments applications", Description: "The application, as qits-deployments names it: qits-ci."},
		{Key: "environment", In: "path", Name: "environment", Options: []string{"--environment"}, Type: "string", Required: true, Completes: "deployments environments", Column: "NAME", Description: "The environment: dev."},
		{Key: "key", In: "path", Name: "key", Options: []string{"--key"}, Type: "string", Label: "KEY", Required: true, Description: "The setting's key: API_TOKEN."},
		{Key: "secret", In: "body", Name: "secret", Options: []string{"--secret"}, Type: "boolean", Default: false, Description: "Store the value as a secret, never sent back by any answer."},
	},
}

var settingsPreviewText = index.Command{
	Command: "deployments settings preview",
	Summary: "Show what the next deployment of an application in an environment would change in its settings, against what the running deployment was given.",
	Notes: []string{
		"One line each: `+ KEY=value` added, `- KEY=value` removed, `~ KEY from -> to` changed, `= KEY=value` kept (with --include-extras), a secret's value as ********; then how many are unchanged.",
		"When anything differs, a last line names the command that applies it now, without a new release: `qits deployments redeploy`.",
	},
	Examples: []string{
		"qits deployments settings preview --application qits-ci --environment dev",
		"qits deployments settings preview --application qits-ci --environment dev --include-extras",
	},
	Method: "GET", Path: "/deployments/api/settings/preview/{application}/{environment}",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "application", In: "path", Name: "application", Options: []string{"--application"}, Type: "string", Required: true, Completes: "deployments applications", Description: "The application, as qits-deployments names it: qits-ci."},
		{Key: "environment", In: "path", Name: "environment", Options: []string{"--environment"}, Type: "string", Required: true, Completes: "deployments environments", Column: "NAME", Description: "The environment: dev."},
		{Key: "include-extras", In: "query", Name: "extras", Options: []string{"--include-extras"}, Type: "boolean", Description: "Also list the values the running deployment has that no setting holds, which the next deployment keeps (`= KEY=value`)."},
	},
}

var rollbackText = index.Command{
	Command: "deployments rollback",
	Summary: "Put one application in one environment back on an earlier version that already served there. No build: the deployer queues a deployment of that version, and the serving one stays until the new one passes its health check, so a rollback that fails changes nothing. Only that application moves, never the rest of its release. It prints the versions it moves between and the deployment it replaces.",
	Notes: []string{
		"The application id is <environmentId>:<name>, the id the deployer lists each application by (GET /deployments/api/applications).",
		"HTTP 400: no version or reason, or a reason over 500 characters. HTTP 404: the id names no environment, or nothing was ever deployed for it. HTTP 409: the version never served there or is the one serving now (the answer names the versions that did serve), it updates stop-first or declares no deployment at that version, it is the deployer itself, a deployment of it is still in flight, or nothing of it is ACTIVE. HTTP 502: the git host could not be read. Each is exit 1, and nothing was queued.",
	},
	Examples: []string{
		"qits deployments rollback --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-ci --version 2026.1120.90000 --reason \"the newer version answers 500\"",
	},
	Method: "POST", Path: "/deployments/api/applications/{applicationId}/rollback",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "application", In: "path", Name: "applicationId", Options: []string{"--application"}, Type: "string", Label: "applicationId", Required: true, Description: "The application's id, <environmentId>:<name>, as the deployer lists it."},
		{Key: "version", In: "body", Name: "version", Options: []string{"--version"}, Type: "string", Required: true, Description: "The version to put back. It must have served this application in this environment before, and must not be the one serving now."},
		{Key: "reason", In: "body", Name: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Required: true, Description: "Why, in at most 500 characters. The deployer writes it to its audit log and its rollback event."},
	},
}

var redeployText = index.Command{
	Command: "deployments redeploy",
	Summary: "Deploy one application in one environment again at the version it is serving, with its current settings: how a `qits deployments settings set` reaches a running application without a new release. No build: the deployer queues an ordinary deployment of that version, and only that application moves, never the rest of its release. It prints the version and the deployment it queued.",
	Notes: []string{
		"With --environment the id is looked up in GET /deployments/api/applications first.",
		"HTTP 400: not an application id. HTTP 404: the id names no environment, or nothing was ever deployed for it. HTTP 409: a deployment of it is still in flight, nothing of it is ACTIVE, or it is the deployer itself. Each is exit 1, and nothing was queued.",
	},
	Examples: []string{
		"qits deployments redeploy --application qits-ci --environment dev",
		"qits deployments redeploy --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-ci",
	},
	Method: "POST", Path: "/deployments/api/applications/{applicationId}/redeploy",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "application", In: "path", Name: "applicationId", Options: []string{"--application"}, Type: "string", Required: true, Completes: "deployments applications", Description: "The application, as qits-deployments names it (qits-ci) together with --environment, or its id alone, <environmentId>:<name>."},
		{Key: "environment", Name: "environment", Options: []string{"--environment"}, Type: "string", Completes: "deployments environments", Column: "NAME", Description: "The environment's name: dev. Leave it out when --application is the id."},
	},
}

var retireText = index.Command{
	Command: "deployments retire",
	Summary: "Remove one application in one environment that nothing replaces. The deployer removes its swarm service, its catalogue row, its settings and its idp client (unless a setting still names that client), and marks its deployments DECOMMISSIONED. It keeps its databases and volumes. A rollback does not undo it: only a new release of its repository deploys the application again, and its settings are gone. It prints the service it removes.",
	Notes: []string{
		"The deployer does the work after it answers; `qits deployments` listings show the result. With --environment the id is looked up in GET /deployments/api/applications first.",
		"Calling it again on a retired application finishes what was left.",
		"HTTP 400: not an application id. HTTP 404: nothing was ever deployed for it, or its environment is gone. HTTP 409: a deployment of it is still in flight, or it is the deployer itself. Each is exit 1, and nothing was queued.",
	},
	Examples: []string{
		"qits deployments retire --application qits-stt --environment dev",
		"qits deployments retire --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-stt",
	},
	Method: "POST", Path: "/deployments/api/applications/{applicationId}/retire",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "application", In: "path", Name: "applicationId", Options: []string{"--application"}, Type: "string", Required: true, Completes: "deployments applications", Description: "The application, as qits-deployments names it (qits-stt) together with --environment, or its id alone, <environmentId>:<name>."},
		{Key: "environment", Name: "environment", Options: []string{"--environment"}, Type: "string", Completes: "deployments environments", Column: "NAME", Description: "The environment's name: dev. Leave it out when --application is the id."},
	},
}

var decommissionText = index.Command{
	Command: "deployments decommission",
	Summary: "Retire what is left of one application in one environment and DELETE FOR GOOD the packages its repositories published: images, maven, npm and the other artifacts in qits-artifacts. Nothing restores them. The deployer marks its deployments DECOMMISSIONED and purges the artifacts of every repository its release ledger knows, plus each --repository. It prints what it deleted.",
	Notes: []string{
		"With --environment the id is looked up in GET /deployments/api/applications first; after `retire` that listing no longer has the application, so give its id. `qits deployments decommissions` shows every run.",
		"The deleted packages are gone for good. Run it only for an application nothing will deploy again.",
		"Calling it again retries a purge that failed; it deletes nothing a first run already deleted.",
		"HTTP 400: not an application id, or not a repository name. HTTP 404: nothing was ever deployed for it. HTTP 409: it is still deployed, or a deployment of it is in flight. HTTP 502: retired, but qits-artifacts could not purge; call it again. Each is exit 1.",
	},
	Examples: []string{
		"qits deployments decommission --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-stt --repository qits-stt-service",
		"qits deployments decommission --application qits-stt --environment dev",
	},
	Method: "POST", Path: "/deployments/api/applications/{applicationId}/decommission", BodyRequired: true,
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "application", In: "path", Name: "applicationId", Options: []string{"--application"}, Type: "string", Required: true, Completes: "deployments applications", Description: "The application, as qits-deployments names it (qits-stt) together with --environment, or its id alone, <environmentId>:<name>."},
		{Key: "environment", Name: "environment", Options: []string{"--environment"}, Type: "string", Completes: "deployments environments", Column: "NAME", Description: "The environment's name: dev. Leave it out when --application is the id."},
		{Key: "repository", In: "body", Name: "repositories", Options: []string{"--repository"}, Type: "array", Items: "string", Description: "A repository whose published artifacts are the application's too, by name. Repeat it for more. The repositories the release ledger knows are purged without it."},
	},
}

var decommissionsText = index.Command{
	Command: "deployments decommissions",
	Summary: "List every decommission run of one application in one environment, oldest first: who ran it, the repositories it purged, and the artifacts it deleted, or why the purge failed.",
	Notes: []string{
		"With --environment the id is looked up in GET /deployments/api/applications first; after `retire` that listing no longer has the application, so give its id.",
		"An application with no run on record lists none. HTTP 400: not an application id.",
	},
	Examples: []string{
		"qits deployments decommissions --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-stt",
	},
	Method: "GET", Path: "/deployments/api/applications/{applicationId}/decommissions",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "application", In: "path", Name: "applicationId", Options: []string{"--application"}, Type: "string", Required: true, Completes: "deployments applications", Description: "The application, as qits-deployments names it (qits-stt) together with --environment, or its id alone, <environmentId>:<name>."},
		{Key: "environment", Name: "environment", Options: []string{"--environment"}, Type: "string", Completes: "deployments environments", Column: "NAME", Description: "The environment's name: dev. Leave it out when --application is the id."},
	},
}

var grantsListText = index.Command{
	Command: "egress grants list",
	Summary: "List every repository's declared egress grants: each route's principal, name, target, the secret it is injected with, how it is injected, its methods and the version it was declared at.",
	Notes: []string{
		"A repository the deployer could not read the declaration of (a bad egress.yml, a version it has not deployed) shows under Refused instead, with the reason.",
		"--principal filters the table on an exact match; --application is shorthand for --principal application:<application>. The service always answers every repository.",
	},
	Examples: []string{
		"qits egress grants list",
		"qits egress grants list --principal application:qits-ci",
		"qits egress grants list --principal project:00000000-0000-4000-8000-000000000001",
		"qits egress grants list --application qits-ci",
		"qits egress grants list -o json",
	},
	Method: "GET", Path: "/deployments/api/egress-grants",
	Roles: []string{"qits:admin", "qits:agent", "qits:system"},
	Args: []index.Arg{
		{Key: "principal", Name: "principal", Options: []string{"--principal"}, Type: "string", Description: "Only this principal's routes, an exact match: application:qits-ci, or project:<project id>."},
		{Key: "application", Name: "application", Options: []string{"--application"}, Type: "string", Completes: "deployments applications", Description: "Shorthand for --principal application:<application>."},
	},
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"egress grants": {Summary: "The outbound routes a repository has declared it needs, in its own .config/qits/egress.yml, read off the version qits-deployments has deployed. This only reads what was declared; it never grants or changes one."},
}
