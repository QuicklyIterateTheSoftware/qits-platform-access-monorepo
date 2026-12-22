package egress

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var forwardText = index.Command{
	Command: "egress forward",
	Summary: "Listen on a local address and carry every connection to qits-egress's proxy, at its own host, over a WebSocket of its own. Point a tool's HTTPS_PROXY and HTTP_PROXY at the listener: the proxy decides what may go out, and names this credential as the caller.",
	Notes: []string{
		"Each connection's upgrade carries this home's bearer (QITS_TOKEN in a workspace, else the session). A refused upgrade (401, 403) closes that connection and prints one line on stderr; the listener goes on. It dials through no proxy but the network-access companion, and that only on a workstation. Notes go to stderr. Runs until SIGINT or SIGTERM.",
		"Any qits bearer may open a forward; what goes through it is decided per request by the proxy.",
	},
	Examples: []string{
		"qits egress forward",
		"qits egress forward --listen 127.0.0.1:3128",
		"curl -x http://127.0.0.1:3128 https://example.com",
	},
	ExitCodes: []string{
		"Stopped by SIGINT or SIGTERM.",
		"The listening address cannot be taken.",
		"--listen cannot be read, not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "listen", Name: "listen", Options: []string{"--listen"}, Type: "string", Label: "host:port", Default: "127.0.0.1:3128", Description: "The local address to listen on. Port 0 takes a free one, named on stderr."},
	},
	NoOutput: true,
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"egress": {Summary: "Outbound access through qits-egress. grants reads the routes a repository has declared it needs; forward carries this machine's outbound connections to the egress proxy."},
}
