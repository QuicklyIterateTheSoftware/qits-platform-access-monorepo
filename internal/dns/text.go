package dns

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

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
