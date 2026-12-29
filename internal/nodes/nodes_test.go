package nodes

import (
	"slices"
	"strings"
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

func TestResources(t *testing.T) {
	const resources = "GET /nodes/api/resources"
	const current = `{"nodeId":"1","target":"laptop","state":"current","receivedAt":"2026-01-01T00:00:00Z","ageSeconds":5,` +
		`"memory":{"totalBytes":8589934592,"availableBytes":5368709120,"usedBytes":3221225472},"containerMemory":{"usableBytes":6442450944,"limitsBytes":1073741824,"othersBytes":0,"freeBytes":5368709120},"cpu":{"cores":4,"busyPercent":12.5},` +
		`"load":{"seconds":30,"average":{"oneMinute":23.7,"cpus":12,"of":"host"},"busy":{"percent":17.3,"cpus":4,"of":"host"},` +
		`"waiting":{"cpuPercent":0,"ioPercent":93.4,"allIoPercent":null,"of":"container"}},` +
		`"fileSystems":[{"mountPoint":"/","sizeBytes":107374182400,"usedBytes":0,"availableBytes":53687091200},` +
		`{"mountPoint":"/a\u001b[2J","sizeBytes":1048576,"usedBytes":1048576,"availableBytes":0}],"unmeasurableMountPoints":["/home"]}`
	const old = `{"nodeId":"2","target":"old","state":"out-of-date","receivedAt":"2026-01-01T00:00:00Z","ageSeconds":120,` +
		`"memory":{"totalBytes":8589934592,"availableBytes":5368709120,"usedBytes":3221225472},"cpu":{"cores":8,"busyPercent":null},` +
		`"fileSystems":[{"mountPoint":"/","sizeBytes":107374182400,"usedBytes":1073741824,"availableBytes":53687091200}],"unmeasurableMountPoints":[]}`
	const missing = `{"nodeId":"3","target":"spare","state":"missing","receivedAt":null,"ageSeconds":null,"memory":null,"cpu":null,"fileSystems":[],"unmeasurableMountPoints":[]}`
	const all = "[" + current + "," + old + "," + missing + "]"
	w := clitest.New(t, Commands, resources, "200 "+all, resources, "200 "+all, resources, "200 []", resources, "200 []", resources, "403 ")

	out, errs, exit := w.Run("", "nodes resources")
	var rows []string
	for _, row := range strings.Split(strings.TrimSpace(out), "\n") {
		rows = append(rows, strings.Join(strings.Fields(row), " "))
	}
	want := []string{
		"NODE STATE AGE MEM USED CONTAINERS CPU BUSY MOUNT USED SIZE AVAIL",
		"laptop current 5s 3.0/8.0 GiB 5.0/6.0 GiB 12.5% of 4 / 0 B 100.0 GiB 50.0 GiB",
		`laptop current 5s 3.0/8.0 GiB 5.0/6.0 GiB 12.5% of 4 /a\u001B[2J 1.0 MiB 1.0 MiB 0 B`,
		"laptop current 5s 3.0/8.0 GiB 5.0/6.0 GiB 12.5% of 4 /home - - -",
		"old out-of-date 2m0s 3.0/8.0 GiB - - of 8 / 1.0 GiB 100.0 GiB 50.0 GiB",
		"spare missing - - - - - - - -",
		"",
		"NODE AGE OVER BUSY LOAD CPU WAIT DISK WAIT ALL IN DISK WAIT",
		"laptop 5s 30s 17.3% (host) 23.7 of 12 (host) 0.0% (container) 93.4% (container) -",
	}
	if exit != 0 || errs != "" || !slices.Equal(rows, want) {
		t.Errorf("exit %d\n%s%s", exit, out, errs)
	}
	// The service's answer as it is, in bytes.
	w.Want("", "nodes resources -o json", 0, `"usedBytes" : 3221225472`, `"busyPercent" : null`, `"unmeasurableMountPoints" : [ "/home" ]`)
	w.Want("", "nodes resources", 0, "Nothing to show.", "!NODE")
	if out, _, _ := w.Run("", "nodes resources -o json"); out != "[ ]\n" {
		t.Errorf("%q", out)
	}
	w.Want("", "nodes resources", 1, "HTTP 403")

	// One that has just started, and one that is no container. Without a load there is no second table.
	started := strings.Replace(old, `"fileSystems"`, `"load":{"seconds":null,"average":{"oneMinute":0,"cpus":null,"of":"unknown"},"busy":null,"waiting":null},"fileSystems"`, 1)
	machine := strings.Replace(old, `"fileSystems"`, `"load":{"seconds":5,"average":null,"busy":{"percent":2,"cpus":8,"of":"machine"},"waiting":null},"fileSystems"`, 1)
	w = clitest.New(t, Commands, resources, "200 ["+started+","+machine+"]", resources, "200 ["+old+"]")
	out, _, _ = w.Run("", "nodes resources")
	_, second, _ := strings.Cut(out, "\n\n")
	if got := strings.Join(strings.Fields(second), " "); got != "NODE AGE OVER BUSY LOAD CPU WAIT DISK WAIT ALL IN DISK WAIT old 2m0s - - 0.0 of - (unknown) - - - old 2m0s 5s 2.0% - - - -" {
		t.Error(got)
	}
	w.Want("", "nodes resources", 0, "NODE", "!OVER")

	// A read-only MCP connection offers it.
	if c := Commands[1]; !c.Reads || c.NoMCP != "" || c.NoTUI != "" {
		t.Error(c.Reads, c.NoMCP, c.NoTUI)
	}
}
