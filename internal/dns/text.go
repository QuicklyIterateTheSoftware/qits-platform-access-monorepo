package dns

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var recordsText = index.Command{
	Command: "dns records",
	Summary: "List every name qits-dns knows, sorted by name: its exposure, environment and application, its target (node or service) and where that came from (platform, deployment or override), and what it answers in the public zone, the tunnel view and the overlay view.",
	Notes: []string{
		"An answer is \"A <address>[,...]\", \"CNAME <name>\", or an rcode (SERVFAIL until the service has read its events once). A zone answer of - means nothing is written for the name.",
		"HTTP 503: the service has not read its projection yet; try again shortly.",
	},
	Examples: []string{
		"qits dns records",
		"qits dns records --application qits-ci",
		"qits dns records -o json",
	},
	Method: "GET", Path: "/dns/api/records",
	Roles: []string{"qits:admin", "qits:agent", "qits:system"},
	Args: []index.Arg{
		{Key: "application", Name: "application", Options: []string{"--application"}, Type: "string", Completes: "deployments applications", Description: "Only the names of this application, as its deployments.yml names it. The service answers every name; the filter is applied here, and not to the json form."},
	},
}

var shadowText = index.Command{
	Command: "dns shadow",
	Summary: "Show the shadow report: what the last zone pass wrote (write mode) or would write (shadow mode). An entry with EXPECTED is a known, accepted change. The last line counts the changes and those not expected.",
	Notes: []string{
		"The zone-writer cutover waits for a report with nothing that is not expected.",
	},
	Examples: []string{
		"qits dns shadow",
		"qits dns shadow --check && echo ready for write mode",
		"qits dns shadow -o json",
	},
	ExitCodes: []string{
		"Done; with --check, every difference is expected.",
		"The platform refused (the message names the status), or cannot be reached.",
		"Used wrongly, not signed in, or the session ended (run `qits login`).",
		"With --check: at least one difference is not expected. The report is printed as without it.",
	},
	Method: "GET", Path: "/dns/api/shadow",
	Roles: []string{"qits:admin", "qits:agent", "qits:system"},
	Args: []index.Arg{
		{Key: "check", Name: "check", Options: []string{"--check"}, Type: "boolean", Description: "Exit with 3 when a difference is not expected, for a script or a gate."},
	},
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"dns": {Summary: "The platform's DNS records in qits-dns: every name with what it answers in the public zone and in its two views, and the shadow report of what it would change.", Notes: []string{
		"The views: overlay (port 53) answers containers on qits-private; tunnel (port 5300) answers WireGuard peers through 100.96.0.1. A private name answers the service's own address (target service); a public name answers the node (target node).",
		"qits-dns is a private app: on a workstation it answers through `qits network-access up`.",
	}},
}
