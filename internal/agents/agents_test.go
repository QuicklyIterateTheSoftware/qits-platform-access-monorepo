package agents

import (
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	item = "GET /projects/api/work/qits-1"
	find = "GET /workspaces/api/agents?workId=u1&state=ACTIVE"
	uuid = "00000000-0000-4000-8000-00000000000a"
)

func named1(more ...string) []string {
	return append([]string{item, `{"id":"u1"}`, find, `{"agents":[{"agentId":"a1"}]}`}, more...)
}

func TestTheAgentOfALine(t *testing.T) {
	w := clitest.New(t, Commands, named1("GET /workspaces/api/agents/a1", `{"agentId":"a1","workId":"u1","entityId":"qits-1","entityStatus":"OPEN","phase":"STARTING","phaseSince":"soon","runState":"RUNNING","startRefusal":"full"}`,
		"GET /workspaces/api/agents/s", `{"agentId":"s","name":"developer","phase":"READY","runState":"IDLE"}`,
		"GET /workspaces/api/agents?workId="+uuid+"&state=ACTIVE", `{"agents":[]}`)...)
	shown := []string{"item           qits-1 (OPEN)\n", "run            STARTING\n", "phase          STARTING since soon\n", "start refused  full\n"}
	if got := w.Want("", "agents show a1", 0, shown...); !slices.Equal(got, []string{"GET /workspaces/api/agents/a1"}) {
		t.Error(got)
	}
	if got := w.Want("", "agents show --work qits-1", 0, shown...); !slices.Equal(got, []string{item, find, "GET /workspaces/api/agents/a1"}) {
		t.Error(got)
	}
	w.Want("", "agents show s", 0, "name           developer\n", "run            IDLE\n", "!item", "!title", "!refused")
	if got := w.Want("", "agents show --work "+uuid, 1, "No active agent works on "+uuid); len(got) != 1 {
		t.Error(got)
	}
	w.Want("", "agents show", 2, "Name the agent: its id")
	w.Want("", "agents show a1 --work qits-1", 2, "not both")
	w.Want("", "agents show --work qits-2", 1, "HTTP 501")
	for _, line := range []string{"interrupt", "prompt x", "transcript x", "files list", "files read x", "draft show", "draft save x", "draft discard", "attach"} {
		w.Want("", "agents "+line+" --work "+uuid, 1, "No active agent works on")
	}
	clitest.New(t, Commands, item, `{}`).Want("", "agents show --work qits-1", 1, "answered qits-1 without its id")
	clitest.New(t, Commands, item, `{"id":"u1"}`).Want("", "agents show --work qits-1", 1, "HTTP 501")
	clitest.New(t, Commands, item, `{"id":"u1"}`, find, `{"agents":[{}]}`).Want("", "agents show --work qits-1", 1, "answered the agent on qits-1 without its id")
	clitest.New(t, Commands, item, `{"id":"u1"}`, find, `{"agents":[{"agentId":"a","workspaceRowId":3,"runState":"IDLE"},{"agentId":"b"}]}`).
		Want("", "agents show --work qits-1", 1, "2 active agents work on qits-1: a (slot 3, IDLE), b (slot -, -). Name one by its id.")
}

func TestList(t *testing.T) {
	w := clitest.New(t, Commands, item, `{"id":"u1"}`, "GET /projects/api/projects", `{"entries":[{"project":{"id":"p1","slug":"qits"}}]}`,
		"GET /workspaces/api/agents", `{"agents":[{"agentId":"a","workId":"w","entityId":"qits-1","workspaceRowId":2,"state":"ACTIVE","runState":"IDLE","harness":"CLAUDE","attention":{"reason":"asks"},"waits":[`+
			`{"subjectKind":"WORK_ITEM","subjectQualifiedId":"qits-2","subjectState":"DONE"},{"subjectKind":"CI_RUN","subjectRef":"0123456789"},{"subjectKind":"CI_RUN","subjectRef":"01"},{"subjectKind":"COMMENTS","subjectRef":"r"},{"label":"a timer"}]},`+
			`{"agentId":"b","name":"developer","waitingOn":"old words"}]}`)
	got := w.Want("", "agents list --work qits-1 --project qits --workspace 2 --state active", 0,
		"a      2     qits-1     ACTIVE  IDLE  CLAUDE   qits-2 DONE; run 01234567 ?; run 01 ?; comments on r; a timer  -      asks\n", "b      -     developer  ", "old words")
	if got[len(got)-1] != "GET /workspaces/api/agents?workId=u1&workspaceId=2&state=ACTIVE&projectId=p1" {
		t.Error(got)
	}
	w.Want("", "agents list --state x", 2, "[ACTIVE, REMOVED]")
	w.Want("", "agents list --workspace 0", 2, "at least 1")
	w.Want("", "agents list --project x", 2, "No project has")
	w.Want("", "agents list --work qits-2", 1, "HTTP 501")
}

func TestVerbs(t *testing.T) {
	const at = "/workspaces/api/agents/a1"
	w := clitest.New(t, Commands, named1("POST "+at+"/prompt", `{"agentId":"a1","delivered":true}`, "POST "+at+"/interrupt", `{"interrupted":true,"detail":"why"}`,
		"POST "+at+"/stop", `{"runState":"STOPPED"}`, "POST "+at+"/restart", `{"runState":"STARTING"}`, "POST "+at+"/discard", `{"state":"REMOVED"}`, "POST "+at+"/renew-token", `{"runState":"RUNNING","oldTokenDeleted":true}`,
		"GET "+at+"/sessions", `{"sessions":[{"sessionId":"s1","messageCount":4,"subagents":[{},{}]}]}`, "GET "+at+"/prompt-draft", `{"draft":{"content":"{\"text\":\"a\\nb\"}","updatedAt":"then"}}`,
		"PUT "+at+"/prompt-draft", `{"draft":{"updatedAt":"now"}}`, "DELETE "+at+"/prompt-draft", "204 ")...)
	for _, c := range [][3]string{
		{"prompt a1 hello", "POST " + at + `/prompt {"compactFirst":false,"text":"hello"}`, "Queued for agent a1: said when its current turn ends.\n"},
		{"prompt --work qits-1 hello --compact-first", "POST " + at + `/prompt {"compactFirst":true,"text":"hello"}`, "Queued"},
		{"interrupt a1", "POST " + at + "/interrupt", "Agent a1: interrupted.\nwhy\n"},
		{"stop a1", "POST " + at + "/stop", "Agent a1: STOPPED.\n"},
		{"restart --work qits-1", "POST " + at + "/restart", "Agent a1: STARTING.\n"},
		{"renew-token --work qits-1", "POST " + at + `/renew-token {"force":false}`, "Agent a1: token renewed, RUNNING.\n"},
		{"renew-token a1 --force", "POST " + at + `/renew-token {"force":true}`, "Agent a1: token renewed, RUNNING.\n"},
		{"discard a1 --force", "POST " + at + `/discard {"force":true}`, "Agent a1: REMOVED.\n"},
		{"sessions a1", "GET " + at + "/sessions", "s1       -        -      4         2\n"},
		{"draft show a1", "GET " + at + "/prompt-draft", "Draft of agent a1, written then:\n  a\n  b\n"},
		{"draft save a1 x<y", "PUT " + at + `/prompt-draft {"content":"{\"text\":\"x<y\",\"picked\":[]}","serializedPrompt":"x<y"}`, "Saved the draft of agent a1, now.\n"},
		{"draft discard a1", "DELETE " + at + "/prompt-draft", "Discarded the draft of agent a1.\n"},
	} {
		if got := w.Want("", "agents "+c[0], 0, c[2]); got[len(got)-1] != c[1] {
			t.Errorf("%s: %s", c[0], got)
		}
	}
	if out, errs, exit := w.Run("", "agents draft discard a1 -o json"); out+errs != "" || exit != 0 {
		t.Error(out, errs, exit)
	}
	for line, needs := range map[string]string{"prompt a1": "The prompt is empty", "prompt": "The prompt is empty", "transcript a1": "Name the session", "files read a1": "Name the file", "draft save a1": "Give the draft's text"} {
		w.Want("", "agents "+line, 2, needs)
	}
	for _, line := range []string{"prompt b hi", "stop b", "draft show b", "draft save b x", "draft discard b"} {
		w.Want("", "agents "+line, 1, "HTTP 501")
	}
	none := clitest.New(t, Commands, "GET "+at+"/prompt-draft", "404 {}", "POST "+at+"/interrupt", `{}`)
	none.Want("", "agents draft show a1", 0, "Agent a1 has no saved draft.\n")
	none.Want("", "agents draft show a1 -o json", 0, "{\n  \"draft\" : null\n}\n")
	none.Want("", "agents interrupt a1", 0, "Agent a1: not interrupted.\n")
	for answer, want := range map[string]string{`{"agentId":"b","launched":true}`: "Agent b hears it as its first turn", `{"agentId":"a1","resumed":true,"detail":"x"}`: "resumes to hear it.\nx\n",
		`{"agentId":"a1"}`: "Agent a1 was not told.", `{"delivered":true}`: "Agent a1 was not told."} {
		clitest.New(t, Commands, "POST "+at+"/prompt", answer).Want("", "agents prompt a1 hi", 0, want)
	}
}

func TestRenewTokenOldTokenStays(t *testing.T) {
	const at = "/workspaces/api/agents/a1"
	w := clitest.New(t, Commands, "POST "+at+"/renew-token", `{"runState":"STOPPED","oldTokenDeleted":false}`)
	out, errs, exit := w.Run("", "agents renew-token a1")
	if exit != 1 || out != "Agent a1: token renewed, STOPPED.\n" || !strings.Contains(errs, "still valid at qits-idp") {
		t.Error(out, errs, exit)
	}
}

func TestTheDaemon(t *testing.T) {
	const at = "/workspaces/agent/a1"
	talk := []string{`{\"type\":\"user\",\"message\":{\"content\":\"a\\nb\"}}`, `{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"thinking\"},{\"type\":\"text\",\"text\":\"c\"},{\"type\":\"tool_use\",\"name\":\"Bash\"}]}}`,
		`{\"type\":\"user\",\"message\":{\"content\":[{\"type\":\"tool_result\"}]}}`, `{\"type\":\"result\",\"result\":\"ok\"}`, `{\"type\":\"system\"}`, `{\"type\":\"user\"}`, `plain \u001b[31mtext`}
	const said = "user: a b\nassistant: c [tool Bash]\nuser: [tool result]\nresult: ok\nplain text\n"
	var lines []string
	for i, line := range talk {
		lines = append([]string{`{"sequence":` + string(rune('1'+i)) + `,"content":"` + line + `"}`}, lines...)
	}
	w := clitest.New(t, Commands, "GET "+at+"/log?channel=TRANSCRIPT", `{"lines":[`+strings.Join(lines, ",")+`]}`,
		"GET /workspaces/api/agents/a1/sessions/s%2F1/transcript", `{"lines":["`+strings.Join(talk, `","`)+`"]}`, "GET /workspaces/api/agents/a1/sessions/s2/transcript", `{}`,
		"GET "+at+"/files", `{"paths":["a b"],"lazyDirs":[{"path":"node_modules","childCount":7}]}`, "GET "+at+"/files/content?path=a%20b", `{"content":"x\n\ty"}`, "GET "+at+"/files/content?path=c", `{"binary":true}`,
		"GET "+at+"/detection", `{"frameworks":[{"frameworkId":"ng","memberPaths":["a"]}],"links":[{"path":"a","tests":[{"path":"b"},{"path":"c"}]}]}`)
	for line, want := range map[string]string{"chat a1": said, "transcript a1 s/1": said, "transcript a1 s2": "The conversation is empty.\n",
		"files list a1":   "a b\nnode_modules/  (7 entries, not listed: --path node_modules)\n",
		"files read a1 c": "c is binary, or over the daemon's 2 MB cap: not shown.\n", "files detect a1": "FRAMEWORK  ROOT  LABEL  FILES\nng         -     -      1\na  <-  b, c\n"} {
		if out, errs, exit := w.Run("", "agents "+line); out != want || exit != 0 {
			t.Errorf("%s: %q %s", line, out, errs)
		}
	}
	w.Asked()
	if got := w.Want("", "agents files list a1 --path x/y", 0); !slices.Equal(got, []string{"GET " + at + "/files?path=x%2Fy"}) {
		t.Error(got)
	}
	w.Want("", "agents files read a1 c -o json", 0, `"binary" : true`)
	clitest.New(t, Commands, "GET "+at+"/terminal", "404 {}").Want("", "agents attach a1", 1, "/workspaces/agent/a1/terminal answered HTTP 404")
}
