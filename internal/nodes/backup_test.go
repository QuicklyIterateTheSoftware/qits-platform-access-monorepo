package nodes

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestBackupShow(t *testing.T) {
	const get = "GET /nodes/api/backup"
	const configured = `200 {"backupHost":{"nodeId":"00000000-0000-4000-8000-000000000001","target":"laptop","url":"https://laptop.nodes.example.org/","path":"/srv/qits/orchestrator/backup","state":"running","certNotAfter":"2027-01-01T00:00:00Z","problem":null,"reportedAt":"2026-01-01T00:00:00Z"},"restoreTestNodes":[{"nodeId":"00000000-0000-4000-8000-000000000001","target":"laptop","online":true,"dockerReady":true}]}`
	const empty = `200 {"backupHost":null,"restoreTestNodes":[]}`

	w := clitest.New(t, Commands,
		get, configured,
		get, configured,
		get, empty,
		get, `403 {"code":"forbidden","message":"forbidden"}`,
	)

	out, errs, exit := w.Run("", "nodes backup show")
	if exit != 0 || errs != "" {
		t.Fatalf("configured: exit=%d errs=%q", exit, errs)
	}
	for _, want := range []string{
		"target", "laptop",
		"url", "https://laptop.nodes.example.org/",
		"path", "/srv/qits/orchestrator/backup",
		"state", "running",
		"certNotAfter", "2027-01-01 00:00:00 UTC",
		"TARGET", "ONLINE", "DOCKER READY", "NODE ID", "yes",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("backup show missing %q:\n%s", want, out)
		}
	}

	w.Want("", "nodes backup show -o json", 0, `"backupHost"`, `"https://laptop.nodes.example.org/"`, `"restoreTestNodes"`)

	out, errs, exit = w.Run("", "nodes backup show")
	if exit != 0 || errs != "" || !strings.Contains(out, "backupHost  none") || !strings.Contains(out, "No restore-test nodes configured.") {
		t.Errorf("empty: exit=%d out=%q errs=%q", exit, out, errs)
	}

	w.Want("", "nodes backup show", 1, "HTTP 403")

	if !backupShow.Reads || backupShow.NoMCP != "" || backupShow.NoTUI != "" {
		t.Errorf("backup show must be read-only and offered in MCP/TUI: reads=%v noMCP=%q noTUI=%q", backupShow.Reads, backupShow.NoMCP, backupShow.NoTUI)
	}
}

func TestBackupHostAndRestoreTest(t *testing.T) {
	const putHost = "PUT /nodes/api/nodes/laptop/backup-store"
	const putRestore = "PUT /nodes/api/nodes/laptop/restore-test"
	const hostOn = `200 {"id":"1","kind":"node","target":"laptop","backup":{"store":true,"restoreTest":false}}`
	const hostOff = `200 {"id":"1","kind":"node","target":"laptop","backup":{"store":false,"restoreTest":false}}`
	const restoreOn = `200 {"id":"1","kind":"node","target":"laptop","backup":{"store":false,"restoreTest":true}}`
	const restoreOff = `200 {"id":"1","kind":"node","target":"laptop","backup":{"store":false,"restoreTest":false}}`

	w := clitest.New(t, Commands,
		putHost, hostOn,
		putHost, hostOff,
		putHost, `409 {"code":"backup-host-conflict","message":"another node (platform) is already the backup store host: disable it first"}`,
		putHost, `409 {"code":"port-443-in-use","message":"port 443 on laptop is already in use by prod-public-ingress"}`,
		putRestore, restoreOn,
		putRestore, restoreOff,
		putRestore, `409 {"code":"no-docker","message":"laptop has no Docker that answers"}`,
	)

	out, errs, exit := w.Run("", "nodes backup host set --node laptop")
	if asked := w.Asked(); exit != 0 || errs != "" || !strings.Contains(out, "backup.store") || !strings.Contains(out, "yes") || asked[0] != putHost+` {"enabled":true}` {
		t.Errorf("host set: exit=%d out=%q errs=%q asked=%q", exit, out, errs, asked)
	}

	out, errs, exit = w.Run("", "nodes backup host off --node laptop -o json")
	if asked := w.Asked(); exit != 0 || errs != "" || !strings.Contains(out, `"store" : false`) || asked[0] != putHost+` {"enabled":false}` {
		t.Errorf("host off json: exit=%d out=%q errs=%q asked=%q", exit, out, errs, asked)
	}

	w.Want("", "nodes backup host set --node laptop", 1, "HTTP 409: another node (platform) is already the backup store host")
	w.Want("", "nodes backup host set --node laptop", 1, "HTTP 409: port 443 on laptop is already in use")

	out, errs, exit = w.Run("", "nodes backup restore-test set --node laptop")
	if asked := w.Asked(); exit != 0 || errs != "" || !strings.Contains(out, "backup.restoreTest") || !strings.Contains(out, "yes") || asked[0] != putRestore+` {"enabled":true}` {
		t.Errorf("restore-test set: exit=%d out=%q errs=%q asked=%q", exit, out, errs, asked)
	}

	out, errs, exit = w.Run("", "nodes backup restore-test off --node laptop")
	if asked := w.Asked(); exit != 0 || errs != "" || !strings.Contains(out, "backup.restoreTest") || !strings.Contains(out, "no") || asked[0] != putRestore+` {"enabled":false}` {
		t.Errorf("restore-test off: exit=%d out=%q errs=%q asked=%q", exit, out, errs, asked)
	}

	w.Want("", "nodes backup restore-test set --node laptop", 1, "HTTP 409: laptop has no Docker that answers")

	for _, bad := range []string{
		"nodes backup host set",
		"nodes backup host off",
		"nodes backup restore-test set",
		"nodes backup restore-test off",
	} {
		if asked := w.Want("", bad, 2); len(asked) > 0 {
			t.Errorf("%s should fail usage, asked=%q", bad, asked)
		}
	}

	for _, cmd := range []struct {
		name string
		c    bool
	}{
		{"host set", backupHostSet.Reads},
		{"host off", backupHostOff.Reads},
		{"restore-test set", backupRestoreTestSet.Reads},
		{"restore-test off", backupRestoreTestOff.Reads},
	} {
		if cmd.c {
			t.Errorf("%s must not be marked Reads", cmd.name)
		}
	}
}
