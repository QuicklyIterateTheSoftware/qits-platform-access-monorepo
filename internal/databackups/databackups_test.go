package databackups

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func TestDataBackupsList(t *testing.T) {
	body := `{
		"generatedAt": "2026-12-30T18:00:00Z",
		"repository": "/srv/qits/orchestrator/backup",
		"repoTotalBytes": 536870912,
		"repoSnapshotCount": 14,
		"repoMeasuredAt": "2026-12-30T17:55:00Z",
		"lastBackupRun": {
			"id": "00000000-0000-4000-8000-000000000010",
			"status": "SUCCEEDED",
			"finishedAt": "2026-12-30T03:05:00Z",
			"summary": "backed up 2 components"
		},
		"lastRestoreTestRun": {
			"id": "00000000-0000-4000-8000-000000000011",
			"status": "SUCCEEDED",
			"finishedAt": "2026-12-28T04:10:00Z",
			"summary": "verified qits-release"
		},
		"components": [
			{
				"projectSlug": "qits",
				"component": "qits-artifacts",
				"repositoryName": "qits-artifacts-goservice",
				"backedUp": false,
				"source": "declared",
				"reason": "images and packages are built again from git",
				"nothingToBackUp": false,
				"neverBackedUp": false,
				"latestReleaseDiffers": false,
				"dataBytes": 1073741824,
				"backupBytes": 0,
				"databaseCount": 0,
				"directoryCount": 0,
				"excludedCount": 2,
				"lastSucceededAt": null,
				"lastFailedAt": null
			},
			{
				"projectSlug": "qits",
				"component": "qits-release",
				"repositoryName": "qits-release-service",
				"backedUp": true,
				"source": "default",
				"reason": null,
				"nothingToBackUp": false,
				"neverBackedUp": false,
				"latestReleaseDiffers": true,
				"latestVersion": "2026.1230.180000",
				"dataBytes": 2147483648,
				"backupBytes": 536870912,
				"databaseCount": 1,
				"directoryCount": 0,
				"excludedCount": 1,
				"lastSucceededAt": "2026-12-30T03:05:00Z",
				"lastFailedAt": null
			}
		]
	}`
	s := testkit.NewServices(t, "GET /orchestrator/api/backups", body)
	run := func(args ...string) commandtest.Outcome {
		return commandtest.Run(Commands(), s.Env(), "", append([]string{"data-backups"}, args...)...)
	}

	got := run("list")
	if got.Exit != 0 || got.Err != "" {
		t.Fatalf("unexpected outcome: %+v", got)
	}
	for _, want := range []string{
		"repository         /srv/qits/orchestrator/backup",
		"repo total         512.0 MiB (14 snapshots, shared once), measured 2026-12-30 17:55:00 UTC",
		"last backup        SUCCEEDED (2026-12-30 03:05:00 UTC) - backed up 2 components",
		"last restore test  SUCCEEDED (2026-12-28 04:10:00 UTC) - verified qits-release",
		"qits-release-service",
		"default",
		"512.0 MiB",
		"1 db, 1 excl",
		"latest 2026.1230.180000 differs",
		"images and packages are built again from git",
	} {
		if !strings.Contains(got.Out, want) {
			t.Errorf("missing %q in output:\n%s", want, got.Out)
		}
	}
	// Largest backupBytes comes first even if input was unsorted.
	if strings.Index(got.Out, "qits-release-service") > strings.Index(got.Out, "qits-artifacts-goservice") {
		t.Errorf("expected largest-first ordering in:\n%s", got.Out)
	}

	jsonGot := run("list", "-o", "json")
	if jsonGot.Exit != 0 || !strings.HasPrefix(jsonGot.Out, "{\n") || !strings.Contains(jsonGot.Out, `"repoTotalBytes" : 536870912`) {
		t.Errorf("unexpected json outcome: %+v", jsonGot)
	}

	empty := testkit.NewServices(t, "GET /orchestrator/api/backups", `{"repository":"/srv/backup","repoTotalBytes":0,"repoSnapshotCount":0,"components":[]}`)
	emptyGot := commandtest.Run(Commands(), empty.Env(), "", "data-backups", "list")
	if emptyGot.Exit != 0 || !strings.Contains(emptyGot.Out, "No components.") {
		t.Errorf("unexpected empty outcome: %+v", emptyGot)
	}
}

func TestDataBackupsShow(t *testing.T) {
	body := `{
		"projectSlug": "qits",
		"component": "qits-release",
		"repositoryName": "qits-release-service",
		"applicationName": "qits-release",
		"environmentName": "platform",
		"version": "2026.1001.20000",
		"backedUp": true,
		"source": "declared",
		"reason": null,
		"nothingToBackUp": false,
		"neverBackedUp": false,
		"latestReleaseDiffers": false,
		"declarationError": null,
		"dataBytes": 1048576,
		"backupBytes": 524288,
		"repoTotalBytes": 524288,
		"lastSucceededAt": "2026-01-01T00:00:00Z",
		"lastFailedAt": null,
		"lastError": null,
		"databases": [
			{
				"resourceName": "db",
				"database": "qits_release",
				"backedUp": true,
				"source": "declared",
				"reason": null,
				"copies": {"daily": 7, "weekly": 4, "monthly": null, "yearly": null},
				"dataBytes": 1048576,
				"backupBytes": 524288,
				"snapshotCount": 3,
				"lastSucceededAt": "2026-01-01T00:00:00Z",
				"excludedTables": [
					{
						"schema": "public",
						"table": "release_step_log",
						"reason": "ephemeral step logs",
						"sizeBytes": 4096
					}
				]
			}
		],
		"directories": [
			{
				"name": "cache",
				"containerPath": "/data",
				"hostPath": "/srv/qits/qits-release/data",
				"backedUp": false,
				"source": "declared",
				"reason": "temporary cache rebuilt on startup",
				"copies": null,
				"dataBytes": 0,
				"backupBytes": 0,
				"snapshotCount": 0,
				"lastSucceededAt": null
			}
		],
		"recentSnapshots": [
			{
				"snapshotId": "snap-qits-release-1",
				"runId": "00000000-0000-4000-8000-000000000001",
				"kind": "database",
				"itemName": "qits_release",
				"createdAt": "2026-01-01T00:00:00Z",
				"retainUntil": "2026-01-08T00:00:00Z",
				"sizeBytes": 1048576,
				"exclusiveBytes": 524288
			}
		],
		"lastRestoreTest": {
			"id": "00000000-0000-4000-8000-000000000002",
			"runId": "00000000-0000-4000-8000-000000000003",
			"itemKind": "database",
			"itemName": "qits_release",
			"snapshotId": "snap-qits-release-1",
			"status": "SUCCEEDED",
			"verifiedTables": 12,
			"excludedTablesEmpty": true,
			"detail": "restored 12 tables into qits_restore_test_abcd1234",
			"testedAt": "2026-01-01T00:00:00Z"
		}
	}`
	s := testkit.NewServices(t, "GET /orchestrator/api/backups/projects/qits/components/qits-release-service", body)
	run := func(args ...string) commandtest.Outcome {
		return commandtest.Run(Commands(), s.Env(), "", append([]string{"data-backups"}, args...)...)
	}

	got := run("show", "--project", "qits", "--component", "qits-release-service")
	if got.Exit != 0 || got.Err != "" {
		t.Fatalf("unexpected outcome: %+v", got)
	}
	for _, want := range []string{
		"project            qits",
		"component          qits-release (qits-release-service)",
		"backed up          yes (declared)",
		"space              1.0 MiB data, 512.0 KiB backup (repo total 512.0 KiB, shared once)",
		"Databases",
		"qits_release",
		"7d, 4w",
		"Excluded tables",
		"public.release_step_log",
		"4.0 KiB",
		"ephemeral step logs",
		"Directories",
		"cache",
		"temporary cache rebuilt on startup",
		"Recent snapshots",
		"snap-qits-release-1",
		"Last restore test",
		"status             SUCCEEDED (2026-01-01 00:00:00 UTC)",
		"verified           12 tables, excluded tables empty: yes",
		"restored 12 tables into qits_restore_test_abcd1234",
	} {
		if !strings.Contains(got.Out, want) {
			t.Errorf("missing %q in output:\n%s", want, got.Out)
		}
	}

	jsonGot := run("show", "--project", "qits", "--component", "qits-release-service", "-o", "json")
	if jsonGot.Exit != 0 || !strings.HasPrefix(jsonGot.Out, "{\n") || !strings.Contains(jsonGot.Out, `"snapshotId" : "snap-qits-release-1"`) {
		t.Errorf("unexpected json outcome: %+v", jsonGot)
	}

	// Missing required options is a usage error (exit 2).
	if missing := run("show", "--project", "qits"); missing.Exit != 2 {
		t.Errorf("expected exit 2, got %+v", missing)
	}

	// Service error returns exit 1.
	down := testkit.NewServices(t)
	if failed := commandtest.Run(Commands(), down.Env(), "", "data-backups", "show", "--project", "qits", "--component", "qits-release-service"); failed.Exit != 1 {
		t.Errorf("expected exit 1, got %+v", failed)
	}
}

func TestDataBackupsRestore(t *testing.T) {
	body := `{
		"restoreRunId": "00000000-0000-4000-8000-000000000001",
		"sourceRunId": "00000000-0000-4000-8000-000000000002",
		"projectSlug": "qits",
		"component": "qits-release",
		"repositoryName": "qits-release-service",
		"dryRun": true,
		"status": "SUCCEEDED",
		"databases": [
			{
				"database": "qits_release",
				"snapshotId": "snap-qits-release-1",
				"status": "SUCCEEDED",
				"detail": "dry run: would restore database qits_release from snapshot snap-qits-release-1"
			}
		],
		"directories": [
			{
				"name": "uploads",
				"hostPath": "/srv/qits/qits-release/uploads",
				"snapshotId": "snap-qits-release-2",
				"status": "SUCCEEDED",
				"detail": "dry run: would restore directory uploads from snapshot snap-qits-release-2"
			}
		],
		"summary": "dry run: would restore qits/qits-release from run 00000000-0000-4000-8000-000000000002 (1 database(s), 1 director(ies))"
	}`
	s := testkit.NewServices(t, "POST /orchestrator/api/backups/projects/qits/components/qits-release-service/restore", body)
	run := func(args ...string) commandtest.Outcome {
		return commandtest.Run(Commands(), s.Env(), "", append([]string{"data-backups"}, args...)...)
	}

	got := run("restore", "--project", "qits", "--component", "qits-release-service", "--dry-run")
	if got.Exit != 0 || got.Err != "" {
		t.Fatalf("unexpected outcome: %+v", got)
	}
	if asked := s.Asked(); len(asked) != 1 || asked[0] != `POST /orchestrator/api/backups/projects/qits/components/qits-release-service/restore {"dryRun":true}` {
		t.Errorf("unexpected request: %v", asked)
	}
	for _, want := range []string{
		"restore run        00000000-0000-4000-8000-000000000001",
		"source run         00000000-0000-4000-8000-000000000002",
		"project            qits",
		"component          qits-release (qits-release-service)",
		"dry run            yes",
		"status             SUCCEEDED",
		"summary            dry run: would restore qits/qits-release from run 00000000-0000-4000-8000-000000000002 (1 database(s), 1 director(ies))",
		"Databases",
		"qits_release",
		"snap-qits-release-1",
		"Directories",
		"uploads",
		"/srv/qits/qits-release/uploads",
		"snap-qits-release-2",
	} {
		if !strings.Contains(got.Out, want) {
			t.Errorf("missing %q in output:\n%s", want, got.Out)
		}
	}

	// With --run-id and -o json.
	jsonGot := run("restore", "--project", "qits", "--component", "qits-release-service", "--run-id", "00000000-0000-4000-8000-000000000002", "-o", "json")
	if jsonGot.Exit != 0 || !strings.HasPrefix(jsonGot.Out, "{\n") || !strings.Contains(jsonGot.Out, `"restoreRunId" : "00000000-0000-4000-8000-000000000001"`) {
		t.Errorf("unexpected json outcome: %+v", jsonGot)
	}
	if asked := s.Asked(); len(asked) != 1 || asked[0] != `POST /orchestrator/api/backups/projects/qits/components/qits-release-service/restore {"runId":"00000000-0000-4000-8000-000000000002"}` {
		t.Errorf("unexpected run-id request: %v", asked)
	}

	// Without optional flags sends {}.
	plainGot := run("restore", "--project", "qits", "--component", "qits-release-service")
	if plainGot.Exit != 0 {
		t.Errorf("unexpected plain outcome: %+v", plainGot)
	}
	if asked := s.Asked(); len(asked) != 1 || asked[0] != `POST /orchestrator/api/backups/projects/qits/components/qits-release-service/restore {}` {
		t.Errorf("unexpected plain request: %v", asked)
	}

	// Missing required options is a usage error (exit 2).
	if missing := run("restore", "--project", "qits"); missing.Exit != 2 {
		t.Errorf("expected exit 2, got %+v", missing)
	}

	// Service error returns exit 1.
	down := testkit.NewServices(t)
	if failed := commandtest.Run(Commands(), down.Env(), "", "data-backups", "restore", "--project", "qits", "--component", "qits-release-service"); failed.Exit != 1 {
		t.Errorf("expected exit 1, got %+v", failed)
	}
}
