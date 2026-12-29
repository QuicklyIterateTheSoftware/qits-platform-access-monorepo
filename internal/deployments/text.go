package deployments

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var settingsSetText = index.Command{
	Command: "deployments settings set",
	Summary: "Store one setting of an application in an environment. The value is read from a terminal prompt or piped stdin, never from a flag, so it stays out of the shell's history; one trailing line break is taken off.",
	Notes: []string{
		"--secret stores it as a secret: no answer sends its value back again. It prints the stored row with the value shown as ********, whether secret or not: the command never repeats what it was given.",
		"When stdin is a terminal, qits prompts for the value on stderr — without echoing keystrokes when --secret is set. Pipe stdin to supply a value without a prompt. Empty input exits 2 and sends nothing.",
		"The new value reaches the application on its next deployment: `qits deployments settings preview` shows what that would change.",
	},
	Examples: []string{
		"qits deployments settings set --application qits-ci --environment dev --key API_TOKEN --secret",
		"echo 'https://hooks.example.org' | qits deployments settings set --application qits-ci --environment dev --key WEBHOOK_URL",
		"qits deployments settings set --application qits-ci --environment dev --key API_TOKEN --secret < token.txt",
	},
	Method: "PUT", Path: "/deployments/api/settings/{application}/{environment}/{key}", Stdin: "body.value",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:system"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "application", In: "path", Name: "application", Options: []string{"--application"}, Type: "string", Required: true, Completes: "deployments applications", Description: "The application, as qits-deployments names it: qits-ci."},
		{Key: "environment", In: "path", Name: "environment", Options: []string{"--environment"}, Type: "string", Required: true, Completes: "deployments environments", Column: "NAME", Description: "The environment: dev."},
		{Key: "key", In: "path", Name: "key", Options: []string{"--key"}, Type: "string", Label: "KEY", Required: true, Description: "The setting's key: API_TOKEN."},
		{Key: "secret", In: "body", Name: "secret", Options: []string{"--secret"}, Type: "boolean", Default: false, Description: "Store the value as a secret, never sent back by any answer."},
	},
}
