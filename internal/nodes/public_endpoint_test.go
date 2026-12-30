package nodes

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestPublicEndpointAdd(t *testing.T) {
	const post = "POST /nodes/api/public-endpoints"
	const line = "(t=$(mktemp); curl -fsSL https://nodes.public.example.org/join/sh/abc -o \"$t\" && sudo env QITS_PUBLIC_ENDPOINT_TOKEN='qits_pe_SECRET' sh \"$t\")"
	const withLine = `201 {"node":{"id":"1","kind":"public-endpoint","target":"edge-eu"},"enrollToken":"qits_pe_SECRET","enrollExpiresAt":"2026-01-01T00:00:00Z","pinnedVersion":"2026.1230.150000","line":"` +
		`(t=$(mktemp); curl -fsSL https://nodes.public.example.org/join/sh/abc -o \"$t\" && sudo env QITS_PUBLIC_ENDPOINT_TOKEN='qits_pe_SECRET' sh \"$t\")"}`
	const withSSH = `201 {"node":{"id":"1","kind":"public-endpoint","target":"edge-eu"},"enrollToken":"qits_pe_SECRET","enrollExpiresAt":"2026-01-01T00:00:00Z","pinnedVersion":"2026.1230.150000","sshFallback":"scp public-ingress root@203.0.113.10:/tmp/\nssh root@203.0.113.10 install"}`

	w := clitest.New(t, Commands,
		post, withLine,
		post, withSSH,
		post, withLine,
		post, `201 {"node":{"id":"1","target":"edge-eu"}}`,
		post, `409 {"code":"outside-unavailable","message":"a public-endpoint outside cannot be invited now"}`,
		post, `503 {"code":"unavailable","message":"no signed public-ingress release is available"}`,
	)

	// Default sends outside=true and prints the one-liner alone on stdout.
	out, errs, exit := w.Run("", "nodes public-endpoint add --name edge-eu --address 203.0.113.10")
	if asked := w.Asked(); exit != 0 || out != line+"\n" ||
		!strings.Contains(errs, "Paste this line on the machine of public endpoint edge-eu (public-ingress 2026.1230.150000)") ||
		!strings.Contains(errs, "2026-01-01T00:00:00Z") ||
		asked[0] != post+` {"addresses":["203.0.113.10"],"name":"edge-eu","outside":true}` {
		t.Errorf("default: exit=%d out=%q errs=%q asked=%q", exit, out, errs, asked)
	}

	// --outside=false sends outside=false and prints the SSH fallback.
	out, errs, exit = w.Run("", "nodes public-endpoint add --name edge-eu --address 203.0.113.10 --outside=false")
	if asked := w.Asked(); exit != 0 || out != "scp public-ingress root@203.0.113.10:/tmp/\nssh root@203.0.113.10 install\n" ||
		!strings.Contains(errs, "Run these SSH bootstrap commands from your workstation for public endpoint edge-eu") ||
		asked[0] != post+` {"addresses":["203.0.113.10"],"name":"edge-eu","outside":false}` {
		t.Errorf("ssh fallback: exit=%d out=%q errs=%q asked=%q", exit, out, errs, asked)
	}

	// Repeatable --address, --management-port, and --ttl.
	if asked := w.Want("", "nodes public-endpoint add --name edge-eu --address 203.0.113.10 --address 203.0.113.11 --management-port 9443 --ttl 30", 0); asked[0] != post+` {"addresses":["203.0.113.10","203.0.113.11"],"managementPort":9443,"name":"edge-eu","outside":true,"ttlMinutes":30}` {
		t.Errorf("options: %q", asked)
	}

	w.Want("", "nodes public-endpoint add --name edge-eu --address 203.0.113.10", 1, "no enrollment token", "!qits_pe_SECRET")
	w.Want("", "nodes public-endpoint add --name edge-eu --address 203.0.113.10", 1, "HTTP 409: a public-endpoint outside cannot be invited now")
	w.Want("", "nodes public-endpoint add --name edge-eu --address 203.0.113.10", 1, "HTTP 503: no signed public-ingress release is available")

	for _, bad := range []string{
		"nodes public-endpoint add",
		"nodes public-endpoint add --name edge-eu",
		"nodes public-endpoint add --address 203.0.113.10",
		"nodes public-endpoint add --name edge-eu --address 203.0.113.10 --ttl 4",
		"nodes public-endpoint add --name edge-eu --address 203.0.113.10 --ttl 1441",
		"nodes public-endpoint add --name edge-eu --address 203.0.113.10 --management-port 0",
		"nodes public-endpoint add --name edge-eu --address 203.0.113.10 --management-port 65536",
	} {
		if asked := w.Want("", bad, 2); len(asked) > 0 {
			t.Errorf("%s should fail usage, asked=%q", bad, asked)
		}
	}

	if addPublicEndpoint.NoMCP == "" {
		t.Error("MCP must not offer nodes public-endpoint add because it prints a one-time secret")
	}
}

func TestRemoveNodeAndPublicEndpoint(t *testing.T) {
	const removeOrdinary = "DELETE /nodes/api/nodes/laptop"
	const removePE = "DELETE /nodes/api/nodes/edge-eu"
	const deletePE = "DELETE /nodes/api/nodes/edge-eu/entry"

	w := clitest.New(t, Commands,
		removeOrdinary, `200 {"id":"1","kind":"node","target":"laptop","name":"laptop","nameProblem":null,"address":null,"joinedAt":null,"lastContactAt":null,"publicAddresses":[],"allowedPorts":[],"memoryLimitMb":128,"usableMemoryMb":null,"allotmentsApply":false,"maintenance":null,"health":null,"report":null,"joinTokenExpiresAt":null}`,
		removePE, `409 {"code":"public-endpoint-unsupported","message":"this operation does not apply to a public-endpoint node"}`,
		deletePE, `200 {"id":"2","target":"edge-eu","volumes":[],"containers":[]}`,
		removePE, `409 {"code":"public-endpoint-unsupported","message":"this operation does not apply to a public-endpoint node"}`,
		deletePE, `200 {"id":"2","target":"edge-eu","volumes":[],"containers":[]}`,
		removeOrdinary, `404 {"code":"unknown-node","message":"no such node"}`,
	)

	// Ordinary node calls DELETE /nodes/api/nodes/{node} alone.
	out, errs, exit := w.Run("", "nodes remove --node laptop")
	if asked := w.Asked(); exit != 0 || errs != "" || !strings.Contains(out, "laptop") || len(asked) != 1 || asked[0] != removeOrdinary {
		t.Errorf("ordinary: exit=%d out=%q errs=%q asked=%q", exit, out, errs, asked)
	}

	// Public endpoint falls back to DELETE /nodes/api/nodes/{node}/entry without leaveBehind=true.
	out, errs, exit = w.Run("", "nodes remove --node edge-eu")
	if asked := w.Asked(); exit != 0 || errs != "" || !strings.Contains(out, "edge-eu") || len(asked) != 2 || asked[0] != removePE || asked[1] != deletePE {
		t.Errorf("public-endpoint: exit=%d out=%q errs=%q asked=%q", exit, out, errs, asked)
	}

	// -o json returns the deleted public-endpoint payload.
	w.Want("", "nodes remove --node edge-eu -o json", 0, `"target" : "edge-eu"`, `"volumes" : [ ]`)

	// Other errors do not fall back.
	w.Want("", "nodes remove --node laptop", 1, "HTTP 404: no such node")
}
