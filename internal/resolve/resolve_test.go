package resolve

import (
	"context"
	"errors"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

const (
	projects     = "GET /projects/api/projects"
	repositories = "GET /githost/api/projects/qits/repositories"
	id           = "0a1b2c3d-0000-0000-0000-000000000001"
	gone         = "0a1b2c3d-0000-0000-0000-000000000002"
)

var ctx = context.Background()

func world(t *testing.T, answers ...string) (*platform.Platform, *testkit.Services) {
	s := testkit.NewServices(t, append([]string{
		projects, `{"entries":[{"project":{"slug":"qits","name":"The Qits"}},{"project":{"slug":"other","name":"Another"}},
			{"project":{"slug":"a","name":"twin"}},{"project":{"slug":"b","name":"twin"}},{}]}`,
		"GET /projects/api/projects/" + id, `{"project":{"slug":"qits"}}`,
		"GET /projects/api/projects/" + gone, `404 {"message":"Project not found"}`,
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

// The list names no id, so the service is asked for the project of one.
func TestProject(t *testing.T) {
	p, s := world(t)
	for wanted, want := range map[string]string{id: "qits", "qits": "qits", " The Qits ": "qits", "Another": "other"} {
		got, err := Project(ctx, p, wanted)
		if err != nil || got != want {
			t.Errorf("%s: %v %v", wanted, got, err)
		}
	}
	s.Asked()
	if _, err := Project(ctx, p, "nope"); err == nil || len(s.Asked()) != 1 {
		t.Error("only an id needs a second call:", err)
	}
	for wanted, message := range map[string]string{
		gone:   "No project has the id, slug or name '" + gone + "'. Projects: qits, other, a, b.",
		" ":    "Name the project: --project <id, slug or name>.",
		"QITS": "No project has the id, slug or name 'QITS'. Projects: qits, other, a, b.",
		"twin": "'twin' names more than one project: a, b. Name it by its slug.",
	} {
		_, err := Project(ctx, p, wanted)
		refused(t, err, 2, message)
	}
	_, err := Project(ctx, p, id[:35]+"3")
	refused(t, err, 1, "HTTP 501") // no word on whether it is there
	none := &platform.Platform{Env: testkit.NewServices(t, projects, `{"entries":[]}`).Env()}
	_, err = Project(ctx, none, "x")
	refused(t, err, 2, "There are no projects.")
	down := &platform.Platform{Env: testkit.NewServices(t).Env()}
	_, err = Project(ctx, down, "x")
	refused(t, err, 1, "HTTP 501")
}

func TestRepository(t *testing.T) {
	p, s := world(t)
	for _, wanted := range []string{"r1", "ci"} {
		project, got, err := Both(ctx, p, "qits", wanted)
		if err != nil || got.Text("id") != "r1" || project != "qits" {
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
	_, err := Repository(ctx, p, "qits", " ")
	refused(t, err, 2, "Name the repository")
	_, err = Repository(ctx, p, "none", "ci")
	refused(t, err, 1, "HTTP 501")
}

// The git host is asked by the slug, whatever the person typed.
func TestAddress(t *testing.T) {
	other := `{"entries":[{"repository":{"id":"r9","name":"ci"}}]}`
	p, s := world(t, "GET /githost/api/projects/other/repositories", other, "GET /githost/api/projects/a/repositories", other)
	for _, c := range [][3]string{{id, "ci", "r1"}, {"qits", "r1", "r1"}, {"Another", "ci", "r9"}, {"a", "ci", "r9"}} {
		if _, got, err := Both(ctx, p, c[0], c[1]); err != nil || got.Text("id") != c[2] {
			t.Errorf("%v: %v %v", c, got.Text("id"), err)
		}
	}
	if asked := strings.Join(s.Asked(), "\n"); strings.Contains(asked, id+"/") {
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
