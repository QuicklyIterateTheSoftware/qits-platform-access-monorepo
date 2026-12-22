package projects

import (
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	all  = "GET /projects/api/projects"
	list = `{"entries":[{"project":{"id":"p1","slug":"qits","name":"Q"}},{"project":{"id":"p2","slug":"b","name":"B","delivery":{"enabled":true,"startRefined":null,"approves":["patch","minor"]}}},` +
		`{"project":{"id":"p3","slug":"c","name":"C","delivery":{"approves":"all"}}}]}`
	at = "/projects/api/projects/p1"
)

func TestProjects(t *testing.T) {
	w := clitest.New(t, Commands, all, list,
		"GET "+at+"/desk-triggers", `{"messages":[{"openedAt":"x","state":"OWED","attempts":2,"events":[{"source":"b"},{"source":"a"},{"source":"b"}]}]}`,
		"GET "+at+"/agents", `{"agents":[{"name":"desk","surface":"chat","state":"IDLE"}]}`,
		"GET "+at+"/refinements", `{"refinements":[{"id":4,"entityId":"u","label":"a room"}]}`,
		"POST "+at+"/reconcile", `{"domain":"REGISTERED","domainDetail":null}`,
		"GET /projects/container/p1/agent-sessions", `{"sessions":[{"sessionId":"s1","messageCount":3,"newestCommandId":"c1","subagents":[{"agentId":"a1","agentType":"Explore","description":"look"},{"agentId":"a2","description":"only"}],"children":[{"sessionId":"s2"}]},{"sessionId":"s3","forkedFromSessionId":"s0"}]}`)
	for _, c := range []struct {
		line, request string
		texts         []string
	}{
		{"projects delivery --project qits", "", []string{"Project qits: delivery desk\n", "enabled        false (default)\n", "approves       none (default)\n"}},
		{"projects delivery --project B", "", []string{"enabled        true\nstart_refined  false (default)\napproves       patch, minor\n"}},
		{"projects delivery --project p3", "", []string{"approves       all\n"}},
		{"projects delivery --project qits -o json", "", []string{"null\n"}},
		{"projects delivery --project b -o json", "", []string{`"approves" : [ "patch", "minor" ]`}},
		{"projects desk triggers --project qits --limit 4", "GET " + at + "/desk-triggers?limit=4", []string{"x       OWED   3       b, a     2         -"}},
		{"projects agents list --project qits", "GET " + at + "/agents", []string{"desk  chat     IDLE   -"}},
		{"projects refinements --project qits", "GET " + at + "/refinements", []string{"4   u       a room  -"}},
		{"projects reconcile --project qits", "POST " + at + "/reconcile", []string{"Project qits: reconciled\ndomain  REGISTERED\n", "!detail"}},
		{"projects agent-sessions --project qits", "GET /projects/container/p1/agent-sessions", []string{"session    s1  -       -    3         -        command c1\n",
			"sub-agent  a1  s1      -    -         -        Explore: look\n", "sub-agent  a2  s1      -    -         -        only\n", "fork       s2  s1", "fork       s3  s0"}},
	} {
		want := []string{all}
		if c.request != "" {
			want = append(want, c.request)
		}
		if got := w.Want("", c.line, 0, c.texts...); !slices.Equal(got, want) {
			t.Errorf("%s asks %s", c.line, got)
		}
	}
	for _, words := range []string{"delivery", "desk triggers", "agents list", "refinements", "reconcile", "agent-sessions", "desk answer"} {
		w.Want("", "projects "+words, 2, "--project")
		w.Want("", "projects "+words+" --project x", 2, "No project has the id, slug or name 'x'. Projects: qits, b, c.")
		if words != "delivery" {
			w.Want("", "projects "+words+" --project b", 1, "HTTP 501")
		}
	}
	w.Want("", "projects desk prompt --project qits", 2, "Missing required parameter: '<text>'")
	w.Want("", "projects agents prompt --project qits hi", 2, "--name")
}

func TestPrompts(t *testing.T) {
	for answer, want := range map[string][2]string{
		`{"delivered":true,"commandId":"c1"}`:             {"delivered to the front desk (command c1).", "delivered to agent ui (command c1)."},
		`{"queued":true,"position":2,"state":"BUSY"}`:     {"queued for the front desk at position 2. It is BUSY;", "queued for agent ui at position 2. It is BUSY;"},
		`{"queued":true,"commandId":"c"}`:                 {"at its inbox (command c). It is not idle;", "at its inbox (command c). It is not idle;"},
		`{"queued":true,"state":"STARTING"}`:              {"the desk container was stopped; it is starting.", "is delivered to agent ui once its session is up."},
		`{}`:                                              {"the front desk took the turn, neither delivered", "agent ui took the turn, neither delivered"},
		`409 {"reason":"no desk runs \u001b[2Janywhere"}`: {"HTTP 409: no desk runs anywhere", "HTTP 409"},
	} {
		w := clitest.New(t, Commands, all, list, "POST "+at+"/front-desk/prompt", answer, "POST "+at+"/agents/ui/prompt", answer)
		exit := 0
		if strings.HasPrefix(answer, "409") {
			exit = 1
		}
		if got := w.Want("", "projects desk prompt --project qits say  -- --this", exit, want[0]); got[1] != "POST "+at+`/front-desk/prompt {"text":"say --this"}` {
			t.Error(got)
		}
		if got := w.Want("", "projects agents prompt --project qits --name ui hi", exit, want[1]); got[1] != "POST "+at+`/agents/ui/prompt {"text":"hi"}` {
			t.Error(got)
		}
	}
}

func TestAnswers(t *testing.T) {
	w := clitest.New(t, Commands, all, list, "GET "+at+"/front-desk/last-answer", `{"text":"one\ntwo","state":"IDLE"}`, "GET "+at+"/agents/ui/last-answer", `{"text":null}`)
	w.Want("", "projects desk answer --project qits", 0, "the last answer of the front desk\n", "state    IDLE\n", "\n\none\ntwo\n")
	w.Want("", "projects agents answer --project qits --name ui", 0, "Project qits: agent ui has not answered yet.\n")
}
