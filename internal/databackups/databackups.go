// Package databackups implements `qits data-backups list`, `qits data-backups show`,
// and `qits data-backups restore`.
package databackups

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Commands are all commands of this package.
func Commands() []handwritten.Command {
	return []handwritten.Command{
		{Command: listText, Reads: true, Run: list},
		{Command: showText, Reads: true, Run: show},
		{Command: restoreText, Run: restore},
	}
}

func list(ctx context.Context, call *handwritten.Call) error {
	v, err := answer.Get(ctx, call.Platform, "orchestrator", listText.Path)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		repo := v.Cell("repository")
		repoTotal := fmt.Sprintf("%s (%d snapshots, shared once)", formatBytes(v.Int("repoTotalBytes")), v.Int("repoSnapshotCount"))
		if measured := v.Text("repoMeasuredAt"); measured != "" {
			repoTotal += ", measured " + answer.Line(measured)
		}
		fmt.Fprintf(call.Out, "repository         %s\n", repo)
		fmt.Fprintf(call.Out, "repo total         %s\n", repoTotal)
		fmt.Fprintf(call.Out, "last backup        %s\n", formatRun(v.At("lastBackupRun")))
		fmt.Fprintf(call.Out, "last restore test  %s\n", formatRun(v.At("lastRestoreTestRun")))

		components := slices.Clone(v.Items("components"))
		slices.SortFunc(components, func(a, b *answer.Value) int {
			if c := cmp.Compare(b.Int("backupBytes"), a.Int("backupBytes")); c != 0 {
				return c
			}
			if c := cmp.Compare(b.Int("dataBytes"), a.Int("dataBytes")); c != 0 {
				return c
			}
			if c := strings.Compare(a.Text("projectSlug"), b.Text("projectSlug")); c != 0 {
				return c
			}
			return strings.Compare(a.Text("repositoryName"), b.Text("repositoryName"))
		})
		fmt.Fprintln(call.Out)
		if len(components) == 0 {
			fmt.Fprintln(call.Out, "No components.")
			return
		}
		var rows [][]string
		for _, c := range components {
			rows = append(rows, []string{
				c.Cell("projectSlug"),
				c.Cell("component"),
				c.Cell("repositoryName"),
				backedUpStatus(c),
				c.Cell("source"),
				formatBytes(c.Int("dataBytes")),
				formatBytes(c.Int("backupBytes")),
				formatItemCounts(c),
				lastSucceededCell(c),
				componentNotes(c),
			})
		}
		call.Table(
			[]string{"PROJECT", "COMPONENT", "REPOSITORY", "BACKED UP", "SOURCE", "DATA", "BACKUP", "ITEMS", "LAST SUCCEEDED", "NOTES"},
			rows,
		)
	})
}

func show(ctx context.Context, call *handwritten.Call) error {
	project := call.Text("project")
	component := call.Text("component")
	path := answer.Path("/orchestrator/api/backups/projects/{}/components/{}", project, component)
	v, err := answer.Get(ctx, call.Platform, "orchestrator", path)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		fmt.Fprintf(call.Out, "project            %s\n", v.Cell("projectSlug"))
		fmt.Fprintf(call.Out, "component          %s (%s)\n", v.Cell("component"), v.Cell("repositoryName"))
		fmt.Fprintf(call.Out, "application        %s (%s)\n", v.Cell("applicationName"), v.Cell("environmentName"))
		version := v.Cell("version")
		if v.True("latestReleaseDiffers") {
			if latest := v.Text("latestVersion"); latest != "" {
				version += fmt.Sprintf(" (latest %s differs)", answer.Line(latest))
			} else {
				version += " (latest release differs)"
			}
		}
		fmt.Fprintf(call.Out, "version            %s\n", version)
		backed := fmt.Sprintf("%s (%s)", backedUpStatus(v), v.Cell("source"))
		if reason := v.Text("reason"); reason != "" {
			backed += " - " + safetext.Text(answer.Line(reason))
		}
		fmt.Fprintf(call.Out, "backed up          %s\n", backed)
		fmt.Fprintf(call.Out, "space              %s data, %s backup (repo total %s, shared once)\n",
			formatBytes(v.Int("dataBytes")), formatBytes(v.Int("backupBytes")), formatBytes(v.Int("repoTotalBytes")))
		fmt.Fprintf(call.Out, "last succeeded     %s\n", lastSucceededCell(v))
		if failed := v.Text("lastFailedAt"); failed != "" || v.Text("lastError") != "" {
			line := answer.Dash(answer.Line(failed))
			if msg := v.Text("lastError"); msg != "" {
				line += " " + safetext.Text(answer.Line(msg))
			}
			fmt.Fprintf(call.Out, "last failed        %s\n", line)
		}
		if declErr := v.Text("declarationError"); declErr != "" {
			fmt.Fprintf(call.Out, "declaration error  %s\n", safetext.Text(answer.Line(declErr)))
		}

		databases := v.Items("databases")
		var excludedTableRows [][]string
		if len(databases) > 0 {
			fmt.Fprintln(call.Out)
			fmt.Fprintln(call.Out, "Databases")
			var rows [][]string
			for _, db := range databases {
				dbName := db.Cell("database")
				rows = append(rows, []string{
					dbName,
					db.Cell("resourceName"),
					answer.YesNo(db.True("backedUp")),
					db.Cell("source"),
					formatCopies(db.At("copies")),
					formatBytes(db.Int("dataBytes")),
					formatBytes(db.Int("backupBytes")),
					fmt.Sprintf("%d", db.Int("snapshotCount")),
					db.Cell("lastSucceededAt"),
					db.Cell("reason"),
				})
				for _, excl := range db.Items("excludedTables") {
					table := excl.Cell("table")
					if schema := excl.Text("schema"); schema != "" {
						table = answer.Line(schema) + "." + table
					}
					excludedTableRows = append(excludedTableRows, []string{
						dbName,
						table,
						formatBytes(excl.Int("sizeBytes")),
						excl.Cell("reason"),
					})
				}
			}
			call.Table(
				[]string{"DATABASE", "RESOURCE", "BACKED UP", "SOURCE", "COPIES", "DATA", "BACKUP", "SNAPSHOTS", "LAST SUCCEEDED", "REASON"},
				rows,
			)
		}

		if len(excludedTableRows) > 0 {
			fmt.Fprintln(call.Out)
			fmt.Fprintln(call.Out, "Excluded tables")
			call.Table([]string{"DATABASE", "TABLE", "SIZE", "REASON"}, excludedTableRows)
		}

		directories := v.Items("directories")
		if len(directories) > 0 {
			fmt.Fprintln(call.Out)
			fmt.Fprintln(call.Out, "Directories")
			var rows [][]string
			for _, dir := range directories {
				dirPath := dir.Text("containerPath")
				if dirPath == "" {
					dirPath = dir.Text("hostPath")
				}
				rows = append(rows, []string{
					dir.Cell("name"),
					answer.Dash(answer.Line(dirPath)),
					answer.YesNo(dir.True("backedUp")),
					dir.Cell("source"),
					formatCopies(dir.At("copies")),
					formatBytes(dir.Int("dataBytes")),
					formatBytes(dir.Int("backupBytes")),
					fmt.Sprintf("%d", dir.Int("snapshotCount")),
					dir.Cell("lastSucceededAt"),
					dir.Cell("reason"),
				})
			}
			call.Table(
				[]string{"NAME", "PATH", "BACKED UP", "SOURCE", "COPIES", "DATA", "BACKUP", "SNAPSHOTS", "LAST SUCCEEDED", "REASON"},
				rows,
			)
		}

		snapshots := v.Items("recentSnapshots")
		if len(snapshots) > 0 {
			fmt.Fprintln(call.Out)
			fmt.Fprintln(call.Out, "Recent snapshots")
			var rows [][]string
			for _, snap := range snapshots {
				rows = append(rows, []string{
					snap.Cell("snapshotId"),
					snap.Cell("kind"),
					snap.Cell("itemName"),
					snap.Cell("createdAt"),
					snap.Cell("retainUntil"),
					formatBytes(snap.Int("sizeBytes")),
					formatBytes(snap.Int("exclusiveBytes")),
				})
			}
			call.Table(
				[]string{"SNAPSHOT", "KIND", "ITEM", "CREATED", "RETAIN UNTIL", "SIZE", "EXCLUSIVE"},
				rows,
			)
		}

		if test := v.At("lastRestoreTest"); !test.Null() {
			fmt.Fprintln(call.Out)
			fmt.Fprintln(call.Out, "Last restore test")
			fmt.Fprintf(call.Out, "status             %s (%s)\n", test.Cell("status"), test.Cell("testedAt"))
			fmt.Fprintf(call.Out, "item               %s %s (snapshot %s)\n", test.Cell("itemKind"), test.Cell("itemName"), test.Cell("snapshotId"))
			fmt.Fprintf(call.Out, "verified           %d tables, excluded tables empty: %s\n", test.Int("verifiedTables"), answer.YesNo(test.True("excludedTablesEmpty")))
			if detail := test.Text("detail"); detail != "" {
				fmt.Fprintf(call.Out, "detail             %s\n", safetext.Text(answer.Line(detail)))
			}
		}
	})
}

func restore(ctx context.Context, call *handwritten.Call) error {
	project := call.Text("project")
	component := call.Text("component")
	path := answer.Path("/orchestrator/api/backups/projects/{}/components/{}/restore", project, component)
	body := map[string]any{}
	if runID := call.Text("run-id"); runID != "" {
		body["runId"] = runID
	}
	if call.On("dry-run") {
		body["dryRun"] = true
	}
	v, err := answer.Call(ctx, call.Platform, platform.Request{
		App:    "orchestrator",
		Method: http.MethodPost,
		Path:   path,
	}, body)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		fmt.Fprintf(call.Out, "restore run        %s\n", v.Cell("restoreRunId"))
		fmt.Fprintf(call.Out, "source run         %s\n", v.Cell("sourceRunId"))
		fmt.Fprintf(call.Out, "project            %s\n", v.Cell("projectSlug"))
		fmt.Fprintf(call.Out, "component          %s (%s)\n", v.Cell("component"), v.Cell("repositoryName"))
		fmt.Fprintf(call.Out, "dry run            %s\n", answer.YesNo(v.True("dryRun")))
		fmt.Fprintf(call.Out, "status             %s\n", v.Cell("status"))
		if summary := v.Text("summary"); summary != "" {
			fmt.Fprintf(call.Out, "summary            %s\n", safetext.Text(answer.Line(summary)))
		}

		databases := v.Items("databases")
		if len(databases) > 0 {
			fmt.Fprintln(call.Out)
			fmt.Fprintln(call.Out, "Databases")
			var rows [][]string
			for _, db := range databases {
				rows = append(rows, []string{
					db.Cell("database"),
					db.Cell("snapshotId"),
					db.Cell("status"),
					db.Cell("detail"),
				})
			}
			call.Table([]string{"DATABASE", "SNAPSHOT", "STATUS", "DETAIL"}, rows)
		}

		directories := v.Items("directories")
		if len(directories) > 0 {
			fmt.Fprintln(call.Out)
			fmt.Fprintln(call.Out, "Directories")
			var rows [][]string
			for _, dir := range directories {
				rows = append(rows, []string{
					dir.Cell("name"),
					dir.Cell("hostPath"),
					dir.Cell("snapshotId"),
					dir.Cell("status"),
					dir.Cell("detail"),
				})
			}
			call.Table([]string{"NAME", "HOST PATH", "SNAPSHOT", "STATUS", "DETAIL"}, rows)
		}
	})
}

func backedUpStatus(v *answer.Value) string {
	if v.True("nothingToBackUp") {
		return "nothing"
	}
	return answer.YesNo(v.True("backedUp"))
}

func lastSucceededCell(v *answer.Value) string {
	if ts := v.Text("lastSucceededAt"); ts != "" {
		return answer.Line(ts)
	}
	if v.True("neverBackedUp") {
		return "never"
	}
	return "-"
}

func formatItemCounts(v *answer.Value) string {
	var parts []string
	if n := v.Int("databaseCount"); n > 0 {
		parts = append(parts, fmt.Sprintf("%d db", n))
	}
	if n := v.Int("directoryCount"); n > 0 {
		parts = append(parts, fmt.Sprintf("%d dir", n))
	}
	if n := v.Int("excludedCount"); n > 0 {
		parts = append(parts, fmt.Sprintf("%d excl", n))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

func componentNotes(v *answer.Value) string {
	var parts []string
	if reason := v.Text("reason"); reason != "" {
		parts = append(parts, answer.Line(reason))
	}
	if failed := v.Text("lastFailedAt"); failed != "" {
		parts = append(parts, "failed "+answer.Line(failed))
	}
	if v.True("latestReleaseDiffers") {
		if latest := v.Text("latestVersion"); latest != "" {
			parts = append(parts, "latest "+answer.Line(latest)+" differs")
		} else {
			parts = append(parts, "latest differs")
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "; ")
}

func formatCopies(v *answer.Value) string {
	if v.Null() {
		return "-"
	}
	type spec struct {
		key, suffix string
	}
	var parts []string
	for _, s := range []spec{{"daily", "d"}, {"weekly", "w"}, {"monthly", "m"}, {"yearly", "y"}} {
		if n := v.Int(s.key); n > 0 {
			parts = append(parts, fmt.Sprintf("%d%s", n, s.suffix))
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

func formatRun(v *answer.Value) string {
	if v.Null() {
		return "-"
	}
	when := v.Text("finishedAt")
	if when == "" {
		when = v.Text("startedAt")
	}
	out := v.Cell("status")
	if when != "" {
		out += " (" + answer.Line(when) + ")"
	}
	if summary := v.Text("summary"); summary != "" {
		out += " - " + safetext.Text(answer.Line(summary))
	}
	return out
}

func formatBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
		tib = 1024 * gib
	)
	switch {
	case n >= tib:
		return fmt.Sprintf("%.1f TiB", float64(n)/float64(tib))
	case n >= gib:
		return fmt.Sprintf("%.1f GiB", float64(n)/float64(gib))
	case n >= mib:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(mib))
	case n >= kib:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(kib))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
