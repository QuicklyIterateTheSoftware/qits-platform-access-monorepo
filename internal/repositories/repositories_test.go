package repositories

import (
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const projects = "/githost/api/projects/p1/repositories"

func world(t *testing.T, answers ...string) *clitest.World {
	return clitest.New(t, Commands, append([]string{
		"GET /projects/api/projects", `{"entries":[{"project":{"id":"p1","slug":"qits"}}]}`,
		"GET " + projects, `{"wrapper":{"repositoryId":"r1"},"entries":[
			{"repository":{"id":"r1","name":"ci","archetype":"SERVICE","component":"c","backupUrl":"https://github.com/the-org/ci.git","lastBackup":{"outcome":"FAILED","detail":"secret not configured"}}},
			{"repository":{"id":"r2","name":"archived_old","archived":true,"backupUrl":"https://github.com/other/x"}},{"repository":{"id":"r3","name":"bare","backupUrl":null}}]}`,
	}, answers...)...)
}

func TestList(t *testing.T) {
	w := world(t, "GET /githost/api/repository-records", `{"repositories":[{"id":"r1","name":"ci","declared":true},{"id":"r2","name":"gone","archived":true}]}`,
		"GET /githost/api/projects/p2/repositories", `{}`)
	w.Want("", "repositories --project qits list", 0, "ci", "SERVICE", "!archived_old", "GitHub backup token is missing", "name=qits-backup-the-org", "target_name=the-org",
		"--key QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP --secret")
	w.Want("", "repositories list --project qits -o json", 0, `"name" : "ci"`, "!archived_old", "!token is missing")
	w.Want("", "repositories list --project qits --archived", 0, "archived_old", "ARCHIVED", "yes")
	w.Want("", "repositories list --all", 0, "DECLARED", "ci", "!gone")
	w.Want("", "repositories list --all --archived", 0, "gone")
	w.Want("", "repositories list --all --project qits", 2, "Name a project or --all, not both.")
	w.Want("", "repositories list", 2, "Name the project")
	none := clitest.New(t, Commands, "GET /projects/api/projects", `{"entries":[{"project":{"id":"p2","slug":"x"}}]}`, "GET /githost/api/projects/p2/repositories", `{}`, "GET /githost/api/repository-records", `{}`)
	none.Want("", "repositories list --project x", 0, "Project x has no repositories.")
	none.Want("", "repositories list --all", 0, "There are no repositories.")
	clitest.New(t, Commands).Want("", "repositories list --all", 1, "HTTP 501")
}

func TestStored(t *testing.T) {
	const path, two = "GET /githost/api/repositories", `{"repositories":[{"id":"r1","protectDefaultBranch":true},{"id":"r2","protectDefaultBranch":false%s}]}`
	for mark, want := range map[string]string{
		"":                   "ID  PROTECT DEFAULT BRANCH\nr1  yes\nr2  no\n",
		`,"unreadable":true`: "ID  PROTECT DEFAULT BRANCH  UNREADABLE\nr1  yes                     -\nr2  no                      yes\n",
	} {
		w := clitest.New(t, Commands, path, strings.Replace(two, "%s", mark, 1))
		if out, errs, exit := w.Run("", "repositories stored"); out != want || errs != "" || exit != 0 {
			t.Errorf("%s: %d %s\n%s", mark, exit, errs, out)
		}
	}
	w := clitest.New(t, Commands, path, strings.Replace(two, "%s", `,"unreadable":true`, 1))
	w.Want("", "repositories stored -o json", 0, `"unreadable" : true`)
	clitest.New(t, Commands, path, `{"repositories":[]}`).Want("", "repositories stored", 0, "Nothing to show.")
	clitest.New(t, Commands, path, `500 {}`).Want("", "repositories stored", 1, "HTTP 500")
}

func TestTokenHint(t *testing.T) {
	repository := func(url, outcome, detail string) string {
		return `{"repository":{"id":"` + url + `","backupUrl":"` + url + `","lastBackup":{"outcome":"` + outcome + `","detail":"` + detail + `"}}}`
	}
	for entries, want := range map[string]string{
		repository("https://github.com/a/b", "OK", ""):                                                                                         "",
		repository("https://github.com/a/b", "FAILED", "no route"):                                                                             "",
		repository("", "AUTH_REQUIRED", ""):                                                                                                    "",
		repository("https://github.com/a/b", "FAILED", "returned error: 502"):                                                                  "target_name=a",
		repository("https://git.example.org/a/b", "AUTH_REQUIRED", ""):                                                                         "(no backup url names",
		repository("https://GitHub.com/a", "AUTH_REQUIRED", "") + "," + repository("https://github.com/own/w", "OK", ""):                       "target_name=own",
		repository("https://github.com/a_b/c", "AUTH_REQUIRED", "") + "," + repository("https://github.com.evil.org/x/y", "AUTH_REQUIRED", ""): "(no backup url names",
	} {
		all, err := answer.Parse([]byte(`{"wrapper":{"repositoryId":"https://github.com/own/w"},"entries":[` + entries + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(tokenHint(all, "my-app"), "\n"); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", entries, got)
		} else if want != "" && !strings.Contains(got, "PROJECT_MY_APP_GITHUB_BACKUP") {
			t.Error(got)
		}
	}
}

func TestRemoteLoginBeforeTheTerminal(t *testing.T) {
	w := world(t)
	w.Want("", "repositories remote-login --project qits --repository bare", 1, "Repository bare has no backup remote")
	w.Want("", "repositories remote-login --project qits --repository none", 2, "has no repository")
	w.Handed = "x.y.z"
	w.Want("", "repositories remote-login --project qits", 2, "needs a terminal")
	clitest.New(t, Commands, "GET /projects/api/projects", `{"entries":[{"project":{"id":"p1","slug":"qits"}}]}`, "GET "+projects, `{"entries":[]}`).
		Want("", "repositories remote-login --project qits", 2, "Project qits has no project repository.")
}

func TestAfterTheRemoteLogin(t *testing.T) {
	wait := settle
	settle = time.Millisecond
	t.Cleanup(func() { settle = wait })
	w := world(t, "POST "+projects+"/backup-sync", `202 {"scheduled":2}`, "POST "+projects+"/backup-sync", `403 {}`)
	w.Socket("/githost/api/repositories/r1/remote-login", "device code: X\r\n")
	w.Want("", "repositories remote-login --project qits", 0, "device code: X", "the sign-in ended", "(repositories: 2)", "never", "secret not configured", "token is missing", "list -o json")
	w.Want("", "repositories remote-login --project qits", 1, "HTTP 403")
}
