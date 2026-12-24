package projects

import (
	"slices"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestAgentSessions(t *testing.T) {
	const at = "/agent-sessions"
	const sessions = `{"sessions":[{"sessionId":"s1","messageCount":3,"newestCommandId":"c1","subagents":[{"agentId":"a1","agentType":"Explore","description":"look"},{"agentId":"a2","description":"only"}],"children":[{"sessionId":"s2"}]},{"sessionId":"s3","forkedFromSessionId":"s0"}]}`
	const slug, id = "GET /projects/container/qits" + at, "GET /projects/container/0a1b2c3d-0000-0000-0000-000000000001" + at
	w := clitest.New(t, Commands, slug, sessions, id, sessions)
	for project, asked := range map[string]string{"qits": slug, "0a1b2c3d-0000-0000-0000-000000000001": id} {
		got := w.Want("", "projects agent-sessions --project "+project, 0, "session    s1  -       -    3         -        command c1\n",
			"sub-agent  a1  s1      -    -         -        Explore: look\n", "sub-agent  a2  s1      -    -         -        only\n", "fork       s2  s1", "fork       s3  s0")
		if !slices.Equal(got, []string{asked}) {
			t.Error(got)
		}
	}
	w.Want("", "projects agent-sessions", 2, "--project")
	w.Want("", "projects agent-sessions --project=", 2, "--project")
	w.Want("", "projects agent-sessions --project b", 1, "HTTP 501")
}
