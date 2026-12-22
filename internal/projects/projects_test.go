package projects

import (
	"slices"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestAgentSessions(t *testing.T) {
	const all = "GET /projects/api/projects"
	const at = "GET /projects/container/p1/agent-sessions"
	w := clitest.New(t, Commands, all, `{"entries":[{"project":{"id":"p1","slug":"qits","name":"Q"}},{"project":{"id":"p2","slug":"b","name":"B"}}]}`,
		at, `{"sessions":[{"sessionId":"s1","messageCount":3,"newestCommandId":"c1","subagents":[{"agentId":"a1","agentType":"Explore","description":"look"},{"agentId":"a2","description":"only"}],"children":[{"sessionId":"s2"}]},{"sessionId":"s3","forkedFromSessionId":"s0"}]}`)
	for _, project := range []string{"qits", "Q", "p1"} {
		got := w.Want("", "projects agent-sessions --project "+project, 0, "session    s1  -       -    3         -        command c1\n",
			"sub-agent  a1  s1      -    -         -        Explore: look\n", "sub-agent  a2  s1      -    -         -        only\n", "fork       s2  s1", "fork       s3  s0")
		if !slices.Equal(got, []string{all, at}) {
			t.Error(got)
		}
	}
	w.Want("", "projects agent-sessions", 2, "--project")
	w.Want("", "projects agent-sessions --project x", 2, "No project has the id, slug or name 'x'. Projects: qits, b.")
	w.Want("", "projects agent-sessions --project b", 1, "HTTP 501")
}
