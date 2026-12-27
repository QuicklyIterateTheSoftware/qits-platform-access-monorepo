package adhoc

import (
	"context"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// A gone agent leaves the items of every project, and keeps all of them when
// they cannot be listed.
func TestUnassignEverywhere(t *testing.T) {
	const list = "GET /projects/api/work"
	held := `{"entities":[{"qualifiedId":"qits-1","assigneeId":"a1","status":"IMPLEMENTING"},{"qualifiedId":"nodes-32","assigneeId":"a1","status":"REFINED"}]}`
	for answer, c := range map[string]struct {
		says    string
		patched int
	}{
		held: {"", 2}, "404 {}": {"answered HTTP 404", 0}, "405 {}": {"answered HTTP 405", 0}, "{}": {"without a list of items", 0},
	} {
		s := testkit.NewServices(t, list, answer, "PATCH /projects/api/work/qits-1", `{}`, "PATCH /projects/api/work/nodes-32", `{}`)
		from := source{p: &platform.Platform{Env: s.Env()}, slug: "qits"}
		err := from.unassign(context.Background(), placed{ID: "a1", Name: "red-fox"})
		if (c.says == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", answer, err)
		}
		asked := s.Asked()
		if patched := len(slices.DeleteFunc(slices.Clone(asked), func(r string) bool { return !strings.HasPrefix(r, "PATCH ") })); patched != c.patched {
			t.Errorf("%s: %v", answer, asked)
		}
	}
}
