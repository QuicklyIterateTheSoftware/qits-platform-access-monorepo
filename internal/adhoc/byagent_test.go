package adhoc

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

const (
	oneAgent = `{"agentId":"id-1","name":"adhoc-fox","displayName":"Ad hoc 2","projectSlug":"qits","runState":"RUNNING","commandId":"c-1","workspace":{"workspaceId":"ws-7","leaseId":"l-1"}}`
	notMine  = `403 {"code":"ADHOC_OTHER_WORKSPACE","message":"An admin agent may use only the ad-hoc agents of the workspace it runs in."}`
	anAgent  = "/workspaces/api/adhoc/agents/adhoc-fox"
)

// agentCall is a call with the token of an agent, in a container without Docker and with a home that must stay empty.
func agentCall(t *testing.T, values map[string]any, answers ...string) (call *handwritten.Call, out, errs *bytes.Buffer, asked func() []string) {
	t.Helper()
	s := testkit.NewServices(t, append([]string{"GET /projects/api/projects", `{"entries":[{"project":{"id":"p-1","slug":"qits","name":"qits"}}]}`}, answers...)...)
	home := t.TempDir()
	env := platform.Env{"QITS_TOKEN": "made-up", "QITS_DOMAIN": "example.test", "HOME": home, "PATH": t.TempDir(), "DOCKER_HOST": "unix:///nowhere"}
	for _, app := range []string{"projects", "workspaces"} {
		env[platform.Variable(app)] = s.URL
	}
	out, errs = &bytes.Buffer{}, &bytes.Buffer{}
	t.Cleanup(func() {
		if files, err := os.ReadDir(home); err != nil || len(files) != 0 {
			t.Errorf("files in the home of the container: %v %v", files, err)
		}
	})
	return &handwritten.Call{Out: out, Err: errs, Line: &command.Line{Values: values}, Platform: &platform.Platform{Env: env, Err: errs}}, out, errs, s.Asked
}

func TestAnAgentUsesAdhocAgentsWithoutDockerOrATerminal(t *testing.T) {
	for name, c := range map[string]struct {
		run     func(context.Context, *handwritten.Call) error
		values  map[string]any
		answers []string
		asks    []string // but for the list of projects
		out     string
		says    string
	}{
		"new": {start, map[string]any{"project": "qits", "name": "adhoc-fox", "admin": true},
			[]string{"POST /workspaces/api/adhoc/agents", oneAgent},
			[]string{`POST /workspaces/api/adhoc/agents {"projectId":"qits","name":"adhoc-fox","admin":true}`}, "adhoc-fox id-1\n", "qits agents prompt id-1"},
		"new for an item": {start, map[string]any{"project": "qits", "work": "qits-5"},
			[]string{"POST /workspaces/api/adhoc/agents", oneAgent, "GET /projects/api/work/qits-5", `{"qualifiedId":"qits-5"}`, "PATCH /projects/api/work/qits-5", `{}`},
			[]string{"GET /projects/api/work/qits-5", `POST /workspaces/api/adhoc/agents {"projectId":"qits","workId":"qits-5"}`,
				`PATCH /projects/api/work/qits-5 {"assigneeId":"id-1","assigneeType":"AGENT","expectedAssigneeId":null}`}, "adhoc-fox id-1\n", ""},
		"list": {listAgents, map[string]any{}, []string{"GET /workspaces/api/adhoc/agents", `{"agents":[` + oneAgent + `]}`},
			[]string{"GET /workspaces/api/adhoc/agents"}, "adhoc-fox", ""},
		"restore": {restore, map[string]any{"agent": "adhoc-fox"}, []string{"POST " + anAgent + "/start", oneAgent},
			[]string{"POST " + anAgent + "/start"}, "adhoc-fox id-1\n", ""},
		"stop": {stopAgent, map[string]any{"agent": "adhoc-fox"}, []string{"GET " + anAgent, oneAgent, "POST /workspaces/api/adhoc/agents/id-1/stop", oneAgent},
			[]string{"GET " + anAgent, "POST /workspaces/api/adhoc/agents/id-1/stop?command=c-1"}, "", "Ad hoc 2 is stopped"},
		"remove": {removeAgent, map[string]any{"agent": "adhoc-fox", "force": true}, []string{"GET " + anAgent, oneAgent, "DELETE /workspaces/api/adhoc/agents/id-1", `{"workspaceRemoved":false}`},
			[]string{"GET " + anAgent, "DELETE /workspaces/api/adhoc/agents/id-1?force=true"}, "", "Ad hoc 2 (adhoc-fox) is removed"},
		"remove with --resolve": {removeAgent, map[string]any{"agent": "adhoc-fox", "resolve": true}, []string{"GET " + anAgent, oneAgent, "POST /workspaces/api/adhoc/agents/id-1/removal", `{"agent":{"agentId":"id-1"}}`},
			[]string{"GET " + anAgent, "POST /workspaces/api/adhoc/agents/id-1/removal"}, "", "Ad hoc 2 (adhoc-fox) was told what is not pushed"},
	} {
		t.Run(name, func(t *testing.T) {
			call, out, errs, asked := agentCall(t, c.values, c.answers...)
			if err := c.run(t.Context(), call); err != nil {
				t.Fatal(err)
			}
			got := slices.DeleteFunc(asked(), func(one string) bool { return strings.HasPrefix(one, "GET /projects/api/projects") })
			if !slices.Equal(got, c.asks) {
				t.Errorf("asked %q", got)
			}
			if !strings.Contains(out.String(), c.out) || !strings.Contains(errs.String(), c.says) {
				t.Errorf("out %q, err %q", out, errs)
			}
		})
	}
}

func TestWhatIsForAPersonsMachineIsRefusedToAnAgent(t *testing.T) {
	for key, value := range map[string]any{"docker": true, "kvm": true, "memory": "8g", "workspace": "ws-7"} {
		call, _, _, asked := agentCall(t, map[string]any{"project": "qits", key: value})
		if err := start(t.Context(), call); err == nil || !strings.Contains(err.Error(), "--"+key+" is for a person") || len(asked()) != 0 {
			t.Errorf("new --%s: %v, asked %q", key, err, asked())
		}
	}
	for key, value := range map[string]any{"docker": true, "kvm": true, "memory": "8g", "refill": true, "update": true} {
		call, _, _, asked := agentCall(t, map[string]any{"agent": "adhoc-fox", key: value})
		if err := restore(t.Context(), call); err == nil || !strings.Contains(err.Error(), "--"+key+" is for a person") || len(asked()) != 0 {
			t.Errorf("restore --%s: %v, asked %q", key, err, asked())
		}
	}
	call, _, _, _ := agentCall(t, map[string]any{})
	if err := restore(t.Context(), call); err == nil || !strings.Contains(err.Error(), "Name the agent") {
		t.Errorf("restore without a name: %v", err)
	}
}

func TestAnAgentHearsTheRefusalOfThePlatform(t *testing.T) {
	for name, c := range map[string]struct {
		run   func(context.Context, *handwritten.Call) error
		asked string
	}{
		"new":     {start, "POST /workspaces/api/adhoc/agents"},
		"list":    {listAgents, "GET /workspaces/api/adhoc/agents"},
		"restore": {restore, "POST " + anAgent + "/start"},
		"stop":    {stopAgent, "GET " + anAgent},
		"remove":  {removeAgent, "GET " + anAgent},
	} {
		call, _, _, _ := agentCall(t, map[string]any{"project": "qits", "agent": "adhoc-fox"}, c.asked, notMine)
		if err := c.run(t.Context(), call); err == nil || !strings.Contains(err.Error(), "of the workspace it runs in") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRemoveHelpDistinguishesPersonAndAdminAgent(t *testing.T) {
	for _, one := range Commands {
		if one.Command.Command != "agents adhoc remove" {
			continue
		}
		notes := strings.Join(one.Command.Notes, "\n")
		if strings.Contains(notes, "Your message to the agent calls the removal off") {
			t.Errorf("remove help still says 'Your message to the agent calls the removal off': %q", notes)
		}
		if !strings.Contains(notes, "person who leads the agent calls the removal off") {
			t.Errorf("remove help does not say the person who leads the agent calls the removal off: %q", notes)
		}
		if !strings.Contains(notes, "An admin agent's message does not") {
			t.Errorf("remove help does not say an admin agent's message does not call off removal: %q", notes)
		}
		return
	}
	t.Fatal("command 'agents adhoc remove' not found")
}
