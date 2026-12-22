package repositories

import (
	"net/url"
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

var organisation = regexp.MustCompile(`^(?i:https://github\.com)(?::\d+)?/+([A-Za-z0-9][A-Za-z0-9-]*)(?:/|$)`)

// tokenHint says how to make and store the GitHub token of a project's
// backups, when the last backups show that it is missing or refused.
func tokenHint(all *answer.Value, slug string) []string {
	needed := false
	org := ""
	for _, entry := range all.Items("entries") {
		r := entry.At("repository")
		if r.Text("backupUrl") == "" {
			continue
		}
		outcome, detail := r.Text("lastBackup.outcome"), r.Text("lastBackup.detail")
		needed = needed || outcome == "AUTH_REQUIRED" ||
			outcome == "FAILED" && (strings.Contains(detail, "secret not configured") || strings.Contains(detail, "returned error: 502"))
		found := organisation.FindStringSubmatch(r.Text("backupUrl"))
		if found != nil && (org == "" || r.Text("id") == all.Text("wrapper.repositoryId")) { // the wrapper's goes first
			org = found[1]
		}
	}
	if !needed || slug == "" {
		return nil
	}
	form := "(no backup url names a GitHub organisation to prefill the token form for)"
	if org != "" {
		form = "https://github.com/settings/personal-access-tokens/new?" + url.Values{
			"name": {"qits-backup-" + org}, "description": {"qits-egress backup git push and archive twin rename for project " + slug},
			"target_name": {org}, "contents": {"write"}, "administration": {"write"}, "expires_in": {"365"},
		}.Encode()
	}
	return []string{"",
		"The project's GitHub backup token is missing or was rejected. Create a fine-grained token, select All repositories, store it and redeploy qits-egress-goservice:",
		"  " + form,
		"  qits deployments settings set --application qits-egress-goservice --environment dev --key QITS_EGRESS_SECRET_PROJECT_" +
			strings.ToUpper(strings.ReplaceAll(clean(slug), "-", "_")) + "_GITHUB_BACKUP --secret",
	}
}
