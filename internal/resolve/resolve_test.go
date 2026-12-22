package resolve

import (
	"context"
	"errors"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

const (
	projects     = "GET /projects/api/projects"
	repositories = "GET /githost/api/projects/p1/repositories"
	requestsPath = "GET /release/api/repositories/r1/release-requests"
	id           = "0a1b2c3d-0000-0000-0000-000000000001"
)

var ctx = context.Background()

func world(t *testing.T, answers ...string) (*platform.Platform, *testkit.Services) {
	s := testkit.NewServices(t, append([]string{
		projects, `{"entries":[{"project":{"id":"p1","slug":"qits","name":"The Qits"}},{"project":{"id":"p2","name":"other"}},
			{"project":{"id":"p3","slug":"a","name":"twin"}},{"project":{"id":"p4","slug":"b","name":"twin"}},{}]}`,
		repositories, `{"entries":[{"repository":{"id":"r1","name":"ci"}},{"repository":{"id":"r2","name":"x"}},{"repository":{"id":"r3","name":"x"}},{}]}`,
	}, answers...)...)
	return &platform.Platform{Env: s.Env()}, s
}

// refused checks the message and the exit code. "" wants no error.
func refused(t *testing.T, err error, exit int, message string) {
	t.Helper()
	var f *failure.Error
	switch {
	case message == "" && err != nil:
		t.Errorf("not expected: %v", err)
	case message != "" && (!errors.As(err, &f) || f.Exit != exit || !strings.Contains(f.Message, message)):
		t.Errorf("got %v, want exit %d with %q", err, exit, message)
	}
}

func TestProject(t *testing.T) {
	p, _ := world(t)
	for wanted, want := range map[string]string{"p1": "p1", "qits": "p1", " The Qits ": "p1", "other": "p2"} {
		got, err := Project(ctx, p, wanted)
		if err != nil || got.Text("id") != want {
			t.Errorf("%s: %v %v", wanted, got.Text("id"), err)
		}
	}
	for wanted, message := range map[string]string{
		" ":    "Name the project: --project <id, slug or name>.",
		"QITS": "No project has the id, slug or name 'QITS'. Projects: qits, other, a, b.",
		"twin": "'twin' names more than one project: a (id p3), b (id p4). Name it by id.",
	} {
		_, err := Project(ctx, p, wanted)
		refused(t, err, 2, message)
	}
	none := &platform.Platform{Env: testkit.NewServices(t, projects, `{"entries":[]}`).Env()}
	_, err := Project(ctx, none, "x")
	refused(t, err, 2, "There are no projects.")
	down := &platform.Platform{Env: testkit.NewServices(t).Env()}
	_, err = Project(ctx, down, "x")
	refused(t, err, 1, "HTTP 501")
}

func TestRepository(t *testing.T) {
	p, s := world(t)
	for _, wanted := range []string{"r1", "ci"} {
		project, got, err := Both(ctx, p, "qits", wanted)
		if err != nil || got.Text("id") != "r1" || project.Text("id") != "p1" {
			t.Errorf("%s: %v %v", wanted, got.Text("id"), err)
		}
	}
	s.Asked()
	for _, c := range [][3]string{
		{"", "", "Name the project"},
		{"qits", "", "Name the repository: --repository <id or name>."},
		{"nope", "ci", "No project"},
		{"qits", "nope", "Project qits has no repository with the id or name 'nope'. `qits repositories --project qits list`"},
		{"qits", "x", "'x' names more than one repository of project qits: x (id r2), x (id r3). Name it by id."},
	} {
		_, _, err := Both(ctx, p, c[0], c[1])
		refused(t, err, 2, c[2])
		if asked := s.Asked(); c[1] == "" && len(asked) > 0 {
			t.Error("asked for nothing:", asked)
		}
	}
	_, err := Repository(ctx, p, answer.Of(map[string]any{"id": "p1"}), " ")
	refused(t, err, 2, "Name the repository")
	_, err = Repository(ctx, p, answer.Of(map[string]any{"id": "p9"}), "ci")
	refused(t, err, 1, "HTTP 501")
}

func TestRequest(t *testing.T) {
	p, _ := world(t, requestsPath+"?state=all", `{"requests":[
		{"id":"abc1","qualifiedId":"ci-rr-1","state":"PENDING"},{"id":"abc2","qualifiedId":"ci-rr-12","state":"READY"},{"id":"def3"},{"id":"def4","state":"READY"}]}`)
	project, repository := answer.Of(map[string]any{"slug": "qits"}), answer.Of(map[string]any{"id": "r1", "name": "ci"})
	for wanted, want := range map[string]string{"CI-rr-1": "abc1", " ci-rr-12": "abc2", "ABC2": "abc2", "def3": "def3"} {
		got, err := Request(ctx, p, project, repository, wanted)
		if err != nil || got.Text("id") != want {
			t.Errorf("%s: %v %v", wanted, got.Text("id"), err)
		}
	}
	for wanted, message := range map[string]string{
		"ci-rr-9": "Repository ci has no release request 'ci-rr-9'. Give its id (ci-rr-<n>), its uuid or the start of the uuid. `qits release-request --project qits --repository ci list --state all` shows them.",
		"ab":      "'ab' is the start of more than one release request of ci: ci-rr-1 abc1 (PENDING), ci-rr-12 abc2 (READY). Give",
		"def":     "of ci: def3, def4 (READY).",
	} {
		_, err := Request(ctx, p, project, repository, wanted)
		refused(t, err, 2, message)
	}
	_, err := Request(ctx, p, project, answer.Of(map[string]any{"id": "r9"}), "x")
	refused(t, err, 1, "HTTP 501")
}

func TestOpenRequest(t *testing.T) {
	repository := answer.Of(map[string]any{"id": "r1", "name": "ci"})
	for requests, want := range map[string]string{
		`{"id":"a","state":"FINALIZED"},{"id":"b","state":"REJECTED"}`:                                "",
		`{"id":"a","state":"released"}`:                                                               "Repository ci has no open release request. Name one with --request.",
		`{"id":"0123456789","state":"READY"},{"id":"b","qualifiedId":"ci-rr-2","state":"CONFLICTED"}`: "more than one open release request: 01234567 (READY), ci-rr-2 (CONFLICTED). Name one",
	} {
		p, _ := world(t, requestsPath, `{"requests":[`+requests+`]}`)
		got, err := OpenRequest(ctx, p, repository)
		refused(t, err, 2, want)
		if want == "" && got.Text("id") != "b" {
			t.Error(got.Text("id"))
		}
	}
	p, _ := world(t)
	_, err := OpenRequest(ctx, p, repository)
	refused(t, err, 1, "HTTP 501")
}

func TestRoomMeAndTarget(t *testing.T) {
	p, s := world(t,
		"GET /projects/api/work/q%2F1/refinement", `{"refinement":{"id":"room"}}`,
		"GET /projects/api/work/q-2/refinement", `{"refinement":null}`,
		"GET /workspaces/api/agents/me", `{"projectId":"p1"}`,
		"GET /system/api/targets", `[{"id":"t1","name":"laptop"}]`)
	room, err := Room(ctx, p, "q/1", "")
	if refused(t, err, 0, ""); room != "room" {
		t.Error(room)
	}
	_, err = Room(ctx, p, "q-2", ", so it has no designs")
	refused(t, err, 1, "No refinement is open for q-2, so it has no designs.")
	_, err = Room(ctx, p, "q-3", "")
	refused(t, err, 1, "HTTP 501")
	me, err := Me(ctx, p)
	if refused(t, err, 0, ""); me.Text("projectId") != "p1" {
		t.Error(me)
	}
	s.Asked()
	if got, err := Target(ctx, p, " "+id+" "); err != nil || got != id || len(s.Asked()) > 0 {
		t.Error(got, err)
	}
	if got, err := Target(ctx, p, "laptop"); err != nil || got != "t1" {
		t.Error(got, err)
	}
	_, err = Target(ctx, p, "nope")
	refused(t, err, 2, "No target named 'nope'.")
	_, err = Target(ctx, p, "")
	refused(t, err, 2, "Name the target")
	down := &platform.Platform{Env: testkit.NewServices(t).Env()}
	_, err = Target(ctx, down, "x")
	refused(t, err, 1, "HTTP 501")
}
