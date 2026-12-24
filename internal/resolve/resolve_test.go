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
	repositories = "GET /githost/api/projects/qits/repositories"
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
	_, err := Repository(ctx, p, answer.Of(map[string]any{"id": "p1", "slug": "qits"}), " ")
	refused(t, err, 2, "Name the repository")
	_, err = Repository(ctx, p, answer.Of(map[string]any{"id": "p9"}), "ci")
	refused(t, err, 1, "HTTP 501")
}

// The git host is asked by the slug, whatever the person typed, and by the id
// when the project has no slug.
func TestAddress(t *testing.T) {
	other := `{"entries":[{"repository":{"id":"r9","name":"ci"}}]}`
	p, s := world(t, "GET /githost/api/projects/p2/repositories", other, "GET /githost/api/projects/a/repositories", other)
	for _, c := range [][3]string{{"p1", "ci", "r1"}, {"qits", "r1", "r1"}, {"p2", "ci", "r9"}, {"p3", "ci", "r9"}} {
		if _, got, err := Both(ctx, p, c[0], c[1]); err != nil || got.Text("id") != c[2] {
			t.Errorf("%v: %v %v", c, got.Text("id"), err)
		}
	}
	if asked := strings.Join(s.Asked(), "\n"); strings.Contains(asked, "projects/p1/") || strings.Contains(asked, "projects/p3/") {
		t.Error("asked by the id:", asked)
	}
}

func TestMe(t *testing.T) {
	p, _ := world(t, "GET /workspaces/api/agents/me", `{"project":"qits"}`)
	me, err := Me(ctx, p)
	if refused(t, err, 0, ""); me.Text("project") != "qits" {
		t.Error(me)
	}
}
