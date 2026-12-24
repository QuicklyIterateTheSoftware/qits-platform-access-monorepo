package nodes

import (
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestInvite(t *testing.T) {
	const tokens = "POST /nodes/api/join-tokens"
	const line = "curl -fsSL https://nodes.example.org/join/sh | sudo env QITS_NODES_TOKEN='SECRET' sh"
	const withLine = `201 {"token":"SECRET","line":"` + line + `","expiresAt":"2026-01-01T00:00:00Z","node":{"id":"7","target":"box"}}`
	const made = `201 {"token":"SECRET","expiresAt":"2026-01-01T00:00:00Z","node":{"id":"7","target":"box"}}`
	w := clitest.New(t, Commands, tokens, withLine, tokens, withLine, tokens, made, tokens, `201 {"tokens":"SECRET"}`, tokens, `404 {"code":"unknown-node","message":"no such node"}`,
		tokens, withLine, tokens, `409 {"code":"outside-unavailable","message":"a machine outside cannot join yet: this service has no public address"}`)
	if asked := w.Want("", "nodes invite --node box --ttl 15 --memory 256", 0); asked[0] != tokens+` {"memoryLimitMb":256,"target":"box","ttlMinutes":15}` {
		t.Error(asked)
	}
	// What is not given is not sent, and the line is on stdout alone, ready to paste.
	out, errs, exit := w.Run("", "nodes invite --node box")
	if asked := w.Asked(); exit != 0 || out != line+"\n" || errs != "Paste this line on the machine of node box: shown only this once. It works once, until 2026-01-01T00:00:00Z."+
		" Lost, `qits nodes invite` makes a new one; `qits nodes revoke-invite` takes it back.\n" || asked[0] != tokens+` {"target":"box"}` {
		t.Error(exit, out, errs, asked)
	}
	// A service that says no line.
	out, errs, exit = w.Run("", "nodes invite --node box")
	if asked := w.Asked(); exit != 0 || out != "SECRET\n" || errs != "Join token for node box: shown only this once. It works once, until 2026-01-01T00:00:00Z."+
		" Lost, `qits nodes invite` makes a new one; `qits nodes revoke-invite` takes it back.\n" || asked[0] != tokens+` {"target":"box"}` {
		t.Error(exit, out, errs, asked)
	}
	w.Want("", "nodes invite --node box", 1, "carries none", "!SECRET")
	w.Want("", "nodes invite --node nobody", 1, "HTTP 404: no such node")
	if asked := w.Want("", "nodes invite --node box --outside", 0); asked[0] != tokens+` {"outside":true,"target":"box"}` {
		t.Error(asked)
	}
	w.Want("", "nodes invite --node box --outside", 1, "HTTP 409: a machine outside cannot join yet")
	for _, line := range []string{"nodes invite", "nodes invite --node box --ttl 4", "nodes invite --node box --ttl 1441", "nodes invite --node box --memory 63", "nodes invite --node box --memory 4097"} {
		if asked := w.Want("", line, 2); len(asked) > 0 {
			t.Error(line, asked)
		}
	}
	if Commands[0].NoMCP == "" {
		t.Error("the MCP server offers it")
	}
}
