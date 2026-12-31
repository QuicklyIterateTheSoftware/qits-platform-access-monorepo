package cli

import (
	"bytes"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func TestNodesListAndShowKindAndPublicEndpoint(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	s := testkit.NewServices(t,
		"GET /nodes/api/nodes", `[
			{"id":"1","kind":"node","target":"laptop","name":"laptop","nameProblem":null,"address":"100.97.0.2","lastContactAt":"2026-01-01T00:00:00Z","publicAddresses":[],"allowedPorts":[{"protocol":"tcp","port":22}],"report":{"agentVersion":"2026.1230.1"},"health":null},
			{"id":"2","kind":"public-endpoint","target":"edge-eu","name":"edge-eu","nameProblem":null,"address":null,"lastContactAt":null,"publicAddresses":[{"address":"203.0.113.10"}],"allowedPorts":[],"report":null,"health":null,"publicEndpoint":{"managementPort":8443,"certFingerprint":"abcd1234","pinnedAt":"2026-12-30T18:00:00Z","enrollExpiresAt":null,"pinnedVersion":null}}
		]`,
		"GET /nodes/api/nodes/edge-eu", `{"id":"2","kind":"public-endpoint","target":"edge-eu","name":"edge-eu","nameProblem":null,"address":null,"publicKey":null,"joinedAt":null,"lastContactAt":null,"joinTokenExpiresAt":null,"publicAddresses":[{"address":"203.0.113.10"}],"allowedPorts":[],"memoryLimitMb":128,"usableMemoryMb":null,"allotmentsApply":false,"maintenance":null,"health":null,"report":null,"publicEndpoint":{"managementPort":8443,"certFingerprint":"abcd1234","pinnedAt":"2026-12-30T18:00:00Z","enrollExpiresAt":null,"pinnedVersion":null},"backup":{"store":false,"restoreTest":false}}`,
		"GET /nodes/api/nodes/laptop", `{"id":"1","kind":"node","target":"laptop","name":"laptop","nameProblem":null,"address":"100.97.0.2","publicKey":"pk","joinedAt":"2026-01-01T00:00:00Z","lastContactAt":"2026-01-01T00:00:00Z","joinTokenExpiresAt":null,"publicAddresses":[],"allowedPorts":[],"memoryLimitMb":128,"usableMemoryMb":null,"allotmentsApply":false,"maintenance":null,"health":null,"report":{"agentVersion":"2026.1230.1","port":27812,"wsl2Nat":false,"addresses":[],"reportedAt":"2026-01-01T00:00:00Z"},"backup":{"store":true,"restoreTest":false}}`,
	)
	run := func(args ...string) (string, string, int) {
		var out, errs bytes.Buffer
		p := &platform.Platform{Env: s.Env(), Err: &errs}
		app := &App{
			In: strings.NewReader(""), Out: &out, Err: &errs,
			Platform: p, Store: &index.Store{Platform: p, Shipped: shipped, Dir: t.TempDir()},
		}
		exit := app.Run(t.Context(), args)
		return out.String(), errs.String(), exit
	}

	out, errs, exit := run("nodes", "list")
	if exit != 0 || errs != "" {
		t.Fatalf("list: exit=%d errs=%q", exit, errs)
	}
	for _, want := range []string{"TARGET", "KIND", "laptop", "node", "edge-eu", "public-endpoint"} {
		if !strings.Contains(out, want) {
			t.Errorf("nodes list missing %q:\n%s", want, out)
		}
	}

	out, errs, exit = run("nodes", "show", "--node", "edge-eu")
	if exit != 0 || errs != "" {
		t.Fatalf("show public-endpoint: exit=%d errs=%q", exit, errs)
	}
	for _, want := range []string{"kind", "public-endpoint", "publicEndpoint.managementPort", "8443", "publicEndpoint.certFingerprint", "abcd1234", "publicEndpoint.pinnedAt"} {
		if !strings.Contains(out, want) {
			t.Errorf("nodes show public-endpoint missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "publicKey") || strings.Contains(out, "report.agentVersion") || strings.Contains(out, "backup.store") {
		t.Errorf("nodes show public-endpoint should hide WireGuard/agent/backup fields:\n%s", out)
	}

	out, errs, exit = run("nodes", "show", "--node", "laptop")
	if exit != 0 || errs != "" {
		t.Fatalf("show ordinary node: exit=%d errs=%q", exit, errs)
	}
	for _, want := range []string{"kind", "node", "publicKey", "report.agentVersion", "backup.store", "backup.restoreTest"} {
		if !strings.Contains(out, want) {
			t.Errorf("nodes show node missing %q:\n%s", want, out)
		}
	}
}
