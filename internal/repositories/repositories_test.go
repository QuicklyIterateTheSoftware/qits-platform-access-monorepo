package repositories

import (
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	projects = "/githost/api/projects/p1/repositories"
	at       = "/githost/api/repositories/r1"
	on       = " --project qits --repository ci "
)

func world(t *testing.T, answers ...string) *clitest.World {
	return clitest.New(t, Commands, append([]string{
		"GET /projects/api/projects", `{"entries":[{"project":{"id":"p1","slug":"qits"}}]}`,
		"GET " + projects, `{"wrapper":{"repositoryId":"r1"},"entries":[
			{"repository":{"id":"r1","name":"ci","archetype":"SERVICE","component":"c","backupUrl":"https://github.com/the-org/ci.git","lastBackup":{"outcome":"FAILED","detail":"secret not configured"}}},
			{"repository":{"id":"r2","name":"archived_old","archived":true,"backupUrl":"https://github.com/other/x"}},{"repository":{"id":"r3","name":"bare","backupUrl":null}}]}`,
	}, answers...)...)
}

func sent(t *testing.T, asked []string, want string) {
	t.Helper()
	if len(asked) == 0 || asked[len(asked)-1] != want {
		t.Errorf("asked %q, want %s", asked, want)
	}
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

func TestTheWrites(t *testing.T) {
	w := world(t, "POST "+projects, `201 {"wrapperPath":"components/x","repository":{"name":"n","id":"r9"}}`, "POST "+projects, `403 {"message":"no"}`, "POST "+projects, `409 {"message":"taken"}`,
		"POST "+projects+"/restore", `201 {"repository":{"name":"archived_n","archived":true,"backupUrl":"u"}}`, "POST "+projects+"/restore", `{"name":"flat"}`, "POST "+projects+"/restore", `404 {"error":"no-twin"}`,
		"DELETE "+at, `{"success":true}`, "DELETE "+at, `409 {"error":"archive-first"}`,
		"POST "+at+"/archive", `{"outcome":"archived","archived":true,"previousName":"ci","name":"archived_ci","purged":true,"removedPackages":3,"branch":"archive/ci","qualifiedId":"w-rr-1","detail":"done"}`,
		"POST "+at+"/unarchive", `{"outcome":"unarchived","archived":false}`, "POST "+at+"/unarchive", `409 {"error":"blocked"}`,
		"POST "+projects+"/reconcile", `{"entries":[{"name":"ci","outcome":"KEPT","warning":"w"}]}`, "POST "+projects+"/reconcile", `{}`, "POST "+projects+"/reconcile", `403 {}`,
		"POST "+at+"/backup-reset", `{"kind":"UNRELATED_RESET","pushedSha":"abc","reason":"why"}`, "POST "+at+"/backup-reset", `403 {"message":"not you"}`)
	sent(t, w.Want("", "repositories --project qits create n --component c --archetype service", 0, "Repository n", "components/x"), "POST "+projects+` {"archetype":"SERVICE","component":"c","name":"n"}`)
	w.Want("", "repositories --project qits create n", 1, "no\nCreating a repository needs qits:admin or qits:agent.")
	w.Want("", "repositories --project qits create n", 1, "taken")
	sent(t, w.Want("", "repositories --project qits restore --name n --url u", 0, "Restored repository archived_n into the archive."), "POST "+projects+`/restore {"name":"n","url":"u"}`)
	w.Want("", "repositories --project qits restore --name n", 0, "Restored repository flat")
	w.Want("", "repositories --project qits restore --name n", 1, "no-twin")
	w.Want("", "repositories --project qits restore --name archived_n", 2, "without archived_: --name n.")
	w.Want("", "repositories delete"+on, 0, "Deleted repository ci.")
	w.Want("", "repositories delete"+on, 1, "archive-first")
	sent(t, w.Want("", "repositories archive --purge"+on, 0, "archived_ci", "removed packages  3", "purged            yes", "w-rr-1"), "POST "+at+`/archive {"purge":true}`)
	sent(t, w.Want("", "repositories archive"+on, 0), "POST "+at+`/archive`)
	w.Want("", "repositories unarchive"+on, 0, "unarchived", "archived  no", "!purged")
	w.Want("", "repositories unarchive"+on, 1, "blocked")
	w.Want("", "repositories reconcile --project qits", 0, "KEPT")
	w.Want("", "repositories reconcile --project qits", 0, "The wrapper declares no repositories.")
	w.Want("", "repositories reconcile --project qits", 1, "HTTP 403")
	sent(t, w.Want("", "repositories backup reset --reason why"+on, 0, "(none) -> abc", "UNRELATED_RESET"), "POST "+at+`/backup-reset {"reason":"why"}`)
	w.Want("", "repositories backup reset --reason why"+on, 1, "not you", "!read-only")
	for _, line := range []string{"create n", "restore --name n", "reconcile", "delete --repository x", "archive --repository x", "backup reset --reason r --repository x", "branches --repository x", "remote-login"} {
		w.Want("", "repositories "+line+" --project no", 2, "No project")
	}
}

func TestTheHistory(t *testing.T) {
	w := world(t, "GET "+at+"/branches", `{"branches":[{"name":"b","ahead":2,"behind":0,"canCleanup":true}]}`, "GET "+at+"/branches", `{}`, "GET "+at+"/branches", `404 {}`,
		"GET "+at+"/commits?branch=a%2Fb", `{"commits":[{"shortHash":"abc","message":"one\ntwo","files":[1,2]}],"truncated":true}`, "GET "+at+"/commits?branch=c", `{}`,
		"GET "+at+"/commits/abc/changes?parent=d", `{"files":[{"path":"a","changeType":"ADDED"}],"truncated":true,"total":9}`, "GET "+at+"/commits/abc/changes", `{}`,
		"GET "+at+"/commits/abc/diff?path=a%2Fb", `{"path":"a/b","changeType":"MODIFIED","diff":"@@ -1 +1 @@\n-\tx\u001b[2J\r\n","truncated":true}`,
		"GET "+at+"/commit-subjects?limit=5", `{"branch":"main","counts":{"total":9,"nonComplying":1,"merge":2,"bump":5,"a":2},"nonComplying":[{"shortHash":"abc","subject":"oops"}]}`,
		"GET "+at+"/commit-subjects", `{"branch":"main"}`)
	w.Want("", "repositories branches"+on, 0, "yes", "2")
	w.Want("", "repositories branches"+on, 0, "The repository has no branches.")
	w.Want("", "repositories branches"+on, 1, "HTTP 404")
	w.Want("", "repositories commits --branch a/b"+on, 0, "abc", "one …", "The githost cut the list at 1 commits")
	w.Want("", "repositories commits --branch a/b -o json"+on, 0, `"truncated" : true`, "The githost cut the list at 1 commits")
	w.Want("", "repositories commits --branch c"+on, 0, "The branch has no commits of its own.")
	w.Want("", "repositories commit-changes --commit abc --parent d"+on, 0, "ADDED", "cut the list at 1 of 9 files.")
	w.Want("", "repositories commit-changes --commit abc"+on, 0, "The commit changed no files.")
	w.Want("", "repositories commit-diff --commit abc --path a/b"+on, 0, "MODIFIED a/b\n@@ -1 +1 @@\n-\tx\n", "over 1 MiB")
	w.Want("", "repositories commit-subjects --limit 5"+on, 0, "branch main: 1 non-complying of 9: 5 bump, 2 a, 2 merge\n", "oops")
	w.Want("", "repositories commit-subjects"+on, 0, "branch main: 0 non-complying of 0\n")
}

func TestLoc(t *testing.T) {
	w := world(t, "GET /githost/api/loc", `{"entries":[{"repositoryId":"r1","status":"COUNTED","commitSha":"0123456789abcdef","languages":[{"language":"Go","category":"CODE","mainLines":5,"testLines":7}]},{"repositoryId":"r2","status":"PENDING"}]}`,
		"GET /githost/api/loc", `{}`, "GET /githost/api/loc", `403 {}`, "GET /githost/api/repository-records", `{"repositories":[{"id":"r1","name":"ci"}]}`)
	w.Want("", "repositories loc", 0, "ci          COUNTED  0123456789ab  Go        CODE      5     7", "r2          PENDING")
	w.Want("", "repositories loc", 0, "The githost counts no repository.")
	w.Want("", "repositories loc", 1, "HTTP 403")
	w.Want("", "repositories loc --project qits", 2, "leave --project out")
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
