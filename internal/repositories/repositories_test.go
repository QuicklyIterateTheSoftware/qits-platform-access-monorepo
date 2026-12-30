package repositories

import (
	"bytes"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const projects = "/githost/api/projects/qits/repositories"

func world(t *testing.T, answers ...string) *clitest.World {
	return clitest.New(t, Commands, append([]string{
		"GET /projects/api/projects", `{"entries":[{"project":{"slug":"qits"}}]}`,
		"GET " + projects, `{"wrapper":{"repositoryName":"ci"},"entries":[
			{"repository":{"id":"r1","name":"ci","archetype":"SERVICE","component":"c","backupUrl":"https://github.com/the-org/ci.git","lastBackup":{"outcome":"FAILED","detail":"secret not configured"}}},
			{"repository":{"id":"r2","name":"archived_old","archived":true,"backupUrl":"https://github.com/other/x"}},{"repository":{"id":"r3","name":"bare","backupUrl":null}}]}`,
	}, answers...)...)
}

func TestList(t *testing.T) {
	w := world(t, "GET /githost/api/repository-records", `{"repositories":[{"id":"r1","name":"ci","declared":true},{"id":"r2","name":"gone","archived":true}]}`,
		"GET /githost/api/projects/x/repositories", `{}`)
	w.Want("", "repositories --project qits list", 0, "ci", "SERVICE", "!archived_old", "GitHub backup token is missing", "name=qits-backup-the-org", "target_name=the-org",
		"qits egress secrets set GITHUB_BACKUP --project qits")
	w.Want("", "repositories list --project qits -o json", 0, `"name" : "ci"`, "!archived_old", "!token is missing")
	w.Want("", "repositories list --project qits --archived", 0, "archived_old", "ARCHIVED", "yes")
	w.Want("", "repositories list --all", 0, "DECLARED", "ci", "!gone")
	w.Want("", "repositories list --all --archived", 0, "gone")
	w.Want("", "repositories list --all --project qits", 2, "Name a project or --all, not both.")
	w.Want("", "repositories list", 2, "Name the project")
	none := clitest.New(t, Commands, "GET /projects/api/projects", `{"entries":[{"project":{"slug":"x"}}]}`, "GET /githost/api/projects/x/repositories", `{}`, "GET /githost/api/repository-records", `{}`)
	none.Want("", "repositories list --project x", 0, "Project x has no repositories.")
	none.Want("", "repositories list --all", 0, "There are no repositories.")
	clitest.New(t, Commands).Want("", "repositories list --all", 1, "HTTP 501")
}

// Two projects have a repository of one name, and one row is of a project whose
// slug the git host does not know. The technical ids of the project are not read.
func TestListNamesTheProjectBySlug(t *testing.T) {
	w := clitest.New(t, Commands, "GET /githost/api/repository-records", `{"repositories":[
		{"id":"r1","name":"ci","archetype":"SERVICE","declared":true,"projectId":"p1","projectSlug":"qits"},
		{"id":"r2","name":"ci","archetype":"SERVICE","declared":false,"projectId":"p2","projectSlug":"other"},
		{"id":"r3","name":"ci","archetype":"SERVICE","declared":false,"projectId":"p3","projectSlug":null}]}`)
	want := "NAME  ARCHETYPE  DECLARED  PROJECT  ID\n" +
		"ci    SERVICE    yes       qits     r1\nci    SERVICE    no        other    r2\nci    SERVICE    no        -        r3\n"
	if out, errs, exit := w.Run("", "repositories list --all"); out != want || errs != "" || exit != 0 {
		t.Errorf("%d %s\n%s", exit, errs, out)
	}
}

// The project's own repository, in two projects with repositories of the same
// names. A UUID names the project too.
func TestRemoteLoginOfTheProjectsOwn(t *testing.T) {
	const second = "0a1b2c3d-0000-0000-0000-000000000002"
	wait := settle
	settle = time.Millisecond
	t.Cleanup(func() { settle = wait })
	for form, c := range map[string]struct{ wrapper, own string }{
		"named":             {`{"repositoryName":"home"}`, `"name":"home","archetype":"PROJECT"`},
		"previous git host": {`{"repositoryId":"-"}`, `"name":"home","archetype":"PROJECT"`},
		"without a name":    {`{"repositoryName":null}`, `"name":null,"archetype":"PROJECT"`},
	} {
		rows := func(prefix string) string {
			return `{"wrapper":` + c.wrapper + `,"entries":[{"repository":{"id":"` + prefix + `-ci","name":"ci","archetype":"SERVICE","backupUrl":"https://git.example.org/ci"}},` +
				`{"repository":{"id":"` + prefix + `-home",` + c.own + `,"backupUrl":"https://git.example.org/home"}}]}`
		}
		w := clitest.New(t, Commands, "GET /projects/api/projects", `{"entries":[{"project":{"slug":"a"}},{"project":{"slug":"b"}}]}`,
			"GET /projects/api/projects/"+second, `{"project":{"slug":"b"}}`,
			"GET /githost/api/projects/a/repositories", rows("a"), "GET /githost/api/projects/b/repositories", rows("b"),
			"POST /githost/api/projects/a/repositories/backup-sync", `202 {"scheduled":1}`, "POST /githost/api/projects/b/repositories/backup-sync", `202 {"scheduled":2}`)
		w.Socket("/githost/api/repositories/a-home/remote-login", "own of a\r\n")
		w.Socket("/githost/api/repositories/b-home/remote-login", "own of b\r\n")
		w.Socket("/githost/api/repositories/b-ci/remote-login", "ci of b\r\n")
		for line, want := range map[string]string{"--project a": "own of a", "--project b": "own of b", "--project " + second: "own of b",
			"--project b --repository ci": "ci of b", "--project " + second + " --repository b-ci": "ci of b"} {
			t.Log(form, line)
			w.Want("", "repositories remote-login "+line, 0, want, "Asked for the backups")
		}
	}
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
		return `{"repository":{"name":"` + url + `","backupUrl":"` + url + `","lastBackup":{"outcome":"` + outcome + `","detail":"` + detail + `"}}}`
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
		all, err := answer.Parse([]byte(`{"wrapper":{"repositoryName":"https://github.com/own/w"},"entries":[` + entries + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(tokenHint(all, "my-app"), "\n"); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", entries, got)
		} else if want != "" && !strings.Contains(got, "qits egress secrets set GITHUB_BACKUP --project my-app") {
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
	clitest.New(t, Commands, "GET /projects/api/projects", `{"entries":[{"project":{"slug":"qits"}}]}`, "GET "+projects, `{"entries":[]}`).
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

func TestRepositoriesBackupHelpDisambiguation(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	commands, _ := index.Commands(shipped.Services, shipped)
	tree := command.NewTree(commands, append([]index.Part{{Groups: Groups}}, shipped.Services...))
	node := tree.Find([]string{"repositories", "backup"})
	if node == nil {
		t.Fatal("repositories backup group not found")
	}
	var out bytes.Buffer
	node.Help(&out)
	help := out.String()
	for _, want := range []string{"GitHub mirror copies", "qits data-backups"} {
		if !strings.Contains(help, want) {
			t.Errorf("expected %q in repositories backup help:\n%s", want, help)
		}
	}
}
