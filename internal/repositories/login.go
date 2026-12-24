package repositories

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/attach"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

// settle is how long the backups get before they are read again.
var settle = 3 * time.Second

// remoteLogin signs in to a backup's remote in a terminal on the platform.
// After that it asks for the project's backups, for only they say whether it
// worked.
func remoteLogin(ctx context.Context, call *handwritten.Call) error {
	if call.Platform.Handed != "" {
		return failure.Usagef("The sign-in needs a terminal, and the MCP service has none: run `qits repositories remote-login` in a terminal.")
	}
	project, err := resolve.Project(ctx, call.Platform, call.Text("project"))
	if err != nil {
		return err
	}
	path, label := answer.Path("/githost/api/projects/{}/repositories", resolve.Address(project)), resolve.Label(project)
	var found *answer.Value
	if wanted := call.Text("repository"); wanted != "" {
		if found, err = resolve.Repository(ctx, call.Platform, project, wanted); err != nil {
			return err
		}
	} else {
		all, err := get(ctx, call, path)
		if err != nil {
			return err
		}
		if found = projectRepository(all); found == nil {
			return failure.Usagef("Project %s has no project repository. Name the repository to sign in through: --repository <id or name>.", label)
		}
	}
	name := found.Text("name")
	if name == "" {
		name = found.Text("id")
	}
	if found.At("backupUrl") != nil && found.Text("backupUrl") == "" {
		return failure.Failedf("Repository %s has no backup remote, so there is nothing to sign in to.", name)
	}
	ended, err := attach.Run(ctx, call, attach.Target{App: "githost", Path: answer.Path("/githost/api/repositories/{}/remote-login", found.Text("id")),
		Label: "the backup-remote sign-in of " + name, Noun: "the sign-in"})
	if err != nil {
		return err
	}
	if !ended {
		fmt.Fprintln(call.Err, "qits: it waits about a minute for you to attach again: run the same command.")
		return nil
	}
	asked, err := answer.Call(ctx, call.Platform, platform.Request{App: "githost", Method: http.MethodPost, Path: path + "/backup-sync"}, nil)
	if err != nil {
		return err
	}
	fmt.Fprintf(call.Out, "Asked for the backups of project %s to run again (repositories: %d). A close says the sign-in ended, not that it worked: the backups say that.\n",
		label, asked.Int("scheduled"))
	time.Sleep(settle)
	all, err := get(ctx, call, path)
	if err != nil {
		return err
	}
	var rows [][]string
	for _, entry := range all.Items("entries") {
		if r := entry.At("repository"); r.Text("backupUrl") != "" {
			outcome := "never"
			if !r.At("lastBackup").Null() {
				outcome = r.Cell("lastBackup.outcome")
			}
			rows = append(rows, []string{r.Cell("name"), outcome, r.Cell("lastBackup.at"), r.Cell("lastBackup.detail")})
		}
	}
	if len(rows) > 0 {
		call.Table([]string{"REPOSITORY", "LAST BACKUP", "AT", "DETAIL"}, rows)
	}
	for _, line := range tokenHint(all, label) {
		fmt.Fprintln(call.Out, line)
	}
	fmt.Fprintf(call.Out, "The pushes run in the background, and the githost follows each backup up to a minute late, so a backup may still read as before."+
		" Ask again with `qits repositories --project %s list -o json` (each repository's lastBackup).\n", label)
	return nil
}
