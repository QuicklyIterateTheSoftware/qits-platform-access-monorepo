package adhoc

import (
	"context"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// The question names the open items of every project, and says when they
// cannot be listed.
func TestUnverifiedEverywhere(t *testing.T) {
	const list = "GET /projects/api/work"
	held := `{"entities":[{"qualifiedId":"qits-1","assigneeId":"a1","status":"IMPLEMENTING"},{"qualifiedId":"nodes-32","assigneeId":"a1","status":"REFINED"}]}`
	for answer, c := range map[string]struct {
		says string
		open []string
	}{
		held:     {"", []string{"qits-1 (IMPLEMENTING)", "nodes-32 (REFINED)"}},
		"404 {}": {"answered HTTP 404", nil}, "405 {}": {"answered HTTP 405", nil}, "{}": {"without a list of items", nil},
	} {
		s := testkit.NewServices(t, list, answer)
		from := source{p: &platform.Platform{Env: s.Env()}, slug: "qits"}
		open, err := from.unverified(context.Background(), "a1")
		if (c.says == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.says) || !slices.Equal(open, c.open) {
			t.Errorf("%s: %v %v", answer, open, err)
		}
	}
}
