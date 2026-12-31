package egress

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var forwardText = index.Command{
	Command: "egress forward",
	Summary: "Listen on a local address and carry every connection to qits-egress's proxy, at its own host, over a WebSocket of its own. Point a tool's HTTPS_PROXY and HTTP_PROXY at the listener: the proxy decides what may go out, and names this credential as the caller.",
	Notes: []string{
		"Each connection's upgrade carries this home's bearer (QITS_TOKEN in a workspace, else the session). A refused upgrade (401, 403) closes that connection and prints one line on stderr; the listener goes on. It dials through no proxy but the network-access companion, and that only on a workstation. Notes go to stderr. Runs until SIGINT or SIGTERM.",
		"Any qits bearer may open a forward; what goes through it is decided per request by the proxy.",
		"With --media-listen, also bind loopback UDP and TCP on that address and relay WebRTC media to /egress/api/voice-media over WebSockets.",
	},
	Examples: []string{
		"qits egress forward",
		"qits egress forward --listen 127.0.0.1:3128",
		"qits egress forward --listen 127.0.0.1:3128 --media-listen 127.0.0.1:3129",
		"curl -x http://127.0.0.1:3128 https://example.com",
	},
	ExitCodes: []string{
		"Stopped by SIGINT or SIGTERM.",
		"The listening address cannot be taken.",
		"--listen or --media-listen cannot be read, not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "listen", Name: "listen", Options: []string{"--listen"}, Type: "string", Label: "host:port", Default: "127.0.0.1:3128", Description: "The local address to listen on. Port 0 takes a free one, named on stderr."},
		{Key: "media-listen", Name: "media-listen", Options: []string{"--media-listen"}, Type: "string", Label: "host:port", Description: "Optional loopback address for WebRTC UDP and TCP media (such as 127.0.0.1:3129). Port 0 takes a free one, named on stderr."},
	},
	NoOutput: true,
}

var secretsSetText = index.Command{
	Command: "egress secrets set",
	Summary: "Test and store one secret of qits-egress-goservice. Prompts without echoing in a terminal, or reads from piped stdin, probes the target before storing, and stores it on qits-egress-goservice.",
	Notes: []string{
		"Pass the secret name from .config/qits/egress.yml (such as HETZNER_DNS or GITHUB_BACKUP with --project <slug>), or its full name (PROJECT_<SLUG>_<SECRET>).",
		"When stdin is a terminal, qits shows any token creation link and note first, then prompts without echoing. Pipe stdin in scripts; one trailing line break is taken off.",
		"Unless --skip-test is set, qits asks qits-egress to test the candidate secret against its declared target first (POST /egress/api/secrets/{secret}/test). If refused, nothing is stored and the command exits 1.",
		"Once accepted (or with --skip-test), the secret is stored via PUT /deployments/api/settings/qits-egress-goservice/{environment}/QITS_EGRESS_SECRET_{secret} with secret=true. qits-deployments redeploys qits-egress-goservice automatically with the new secret.",
		"The secret value is never printed, logged, or accepted as a flag.",
	},
	Examples: []string{
		"qits egress secrets set HETZNER_DNS",
		"qits egress secrets set GITHUB_BACKUP --project qits",
		"qits egress secrets set GITHUB_BACKUP --project qits --environment dev",
		"printf '%s' \"$TOKEN\" | qits egress secrets set HETZNER_DNS",
	},
	ExitCodes: []string{
		"The secret was accepted (or --skip-test was given) and stored.",
		"The target refused the secret, could not be reached, or a platform call failed.",
		"Wrong arguments, empty input, not signed in, or the session ended.",
	},
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:system"},
	Args: []index.Arg{
		{Key: "secret", Name: "secret", Position: 1, Type: "string", Label: "SECRET", Required: true,
			Description: "The secret name from .config/qits/egress.yml (such as HETZNER_DNS or GITHUB_BACKUP) or its full name (PROJECT_QITS_GITHUB_BACKUP)."},
		{Key: "project", Name: "project", Options: []string{"--project"}, Type: "string", Label: "slug",
			Completes: "projects list", Description: "Project slug for a project-scoped secret: resolves GITHUB_BACKUP to PROJECT_<SLUG>_GITHUB_BACKUP."},
		{Key: "environment", Name: "environment", Options: []string{"--environment"}, Type: "string", Label: "environment", Default: "dev",
			Completes: "deployments environments", Column: "NAME", Description: "The environment of qits-egress-goservice (default: dev)."},
		{Key: "skip-test", Name: "skip-test", Options: []string{"--skip-test"}, Type: "boolean", Default: false,
			Description: "Store the secret without testing it at the target first."},
	},
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"egress":         {Summary: "Outbound access through qits-egress. grants reads the routes a repository has declared it needs; secrets lists and replaces stored egress secrets; forward carries this machine's outbound connections to the egress proxy."},
	"egress secrets": {Summary: "Inspect and replace stored secrets of qits-egress-goservice."},
}
