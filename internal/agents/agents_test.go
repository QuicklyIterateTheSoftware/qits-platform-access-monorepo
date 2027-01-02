package agents

import (
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

// An agent is named by its id or by its work item, which the service takes too.
func TestTheAgentOfALine(t *testing.T) {
	const at = "/workspaces/agent/"
	w := clitest.New(t, Commands, "GET "+at+"a1/log?channel=TRANSCRIPT", `{}`, "GET "+at+"qits-1/log?channel=TRANSCRIPT", `{}`,
		"GET /workspaces/api/agents/qits-1/sessions/s1/transcript?limit=200", `{}`, "GET "+at+"qits-2/log?channel=TRANSCRIPT", `404 {"message":"No active agent works on qits-2."}`)
	for line, want := range map[string]string{"chat a1": at + "a1/log?channel=TRANSCRIPT", "chat --work qits-1": at + "qits-1/log?channel=TRANSCRIPT",
		"transcript --work qits-1 s1": "/workspaces/api/agents/qits-1/sessions/s1/transcript?limit=200"} {
		if got := w.Want("", "agents "+line, 0, "The conversation is empty."); !slices.Equal(got, []string{"GET " + want}) {
			t.Error(line, got)
		}
	}
	w.Want("", "agents chat --work qits-2", 1, "No active agent works on qits-2.")
	w.Want("", "agents chat", 2, "Name the agent: its id")
	w.Want("", "agents chat a1 --work qits-1", 2, "not both")
	w.Want("", "agents transcript a1", 2, "Name the session")
	clitest.New(t, Commands, "GET "+at+"qits-1/terminal", "404 {}").Want("", "agents attach --work qits-1", 1, "/workspaces/agent/qits-1/terminal answered HTTP 404")
}

func TestDraftShow(t *testing.T) {
	const at = "GET /workspaces/api/agents/"
	w := clitest.New(t, Commands, at+"a1/prompt-draft", `{"draft":{"content":"{\"text\":\"a\\nb\"}","updatedAt":"then"}}`, at+"qits-1", `{"agentId":"a1"}`,
		at+"a2/prompt-draft", "404 {}", at+"qits-2", `404 {"message":"No active agent works on qits-2."}`)
	w.Want("", "agents draft show a1", 0, "Draft of agent a1, written then:\n  a\n  b\n")
	if got := w.Want("", "agents draft show --work qits-1", 0, "Draft of agent a1"); !slices.Equal(got, []string{at + "qits-1", at + "a1/prompt-draft"}) {
		t.Error(got)
	}
	w.Want("", "agents draft show a2", 0, "Agent a2 has no saved draft.\n")
	w.Want("", "agents draft show a2 -o json", 0, "{\n  \"draft\" : null\n}\n")
	w.Want("", "agents draft show --work qits-2", 1, "No active agent works on qits-2.")
	w.Want("", "agents draft show b", 1, "HTTP 501")
	w.Want("", "agents draft show", 2, "Name the agent: its id")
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
		"GET /workspaces/api/agents/a1/sessions/s%2F1/transcript?limit=200", `{"lines":["`+strings.Join(talk, `","`)+`"]}`, "GET /workspaces/api/agents/a1/sessions/s2/transcript?limit=200", `{}`,
		"GET "+at+"/files", `{"paths":["a b"],"lazyDirs":[{"path":"node_modules","childCount":7}]}`)
	for line, want := range map[string]string{"chat a1": said, "transcript a1 s/1": said, "transcript a1 s2": "The conversation is empty.\n",
		"files list a1": "a b\nnode_modules/  (7 entries, not listed: --path node_modules)\n"} {
		if out, errs, exit := w.Run("", "agents "+line); out != want || exit != 0 {
			t.Errorf("%s: %q %s", line, out, errs)
		}
	}
	w.Asked()
	if got := w.Want("", "agents files list a1 --path x/y", 0); !slices.Equal(got, []string{"GET " + at + "/files?path=x%2Fy"}) {
		t.Error(got)
	}
	clitest.New(t, Commands, "GET "+at+"/terminal", "404 {}").Want("", "agents attach a1", 1, "/workspaces/agent/a1/terminal answered HTTP 404")
}

// A part of a transcript is told with the way to the one before; an old service answers all and no way.
func TestThePartsOfATranscript(t *testing.T) {
	const at = "/workspaces/api/agents/a1/sessions/s1/transcript"
	part := func(line, older string) string {
		return `{"lines":[` + line + `],"older":` + older + `,"size":1234567}`
	}
	const user, cut = `"{\"type\":\"user\",\"message\":{\"content\":\"hi\"}}"`, `"{\"type\":\"qits_line_cut\",\"bytes\":5000000,\"start\":\"{\"}"`
	w := clitest.New(t, Commands, "GET "+at+"?limit=200", part(user+","+cut, `"1200000"`), "GET "+at+"?limit=5&bytes=16384&before=1200000&subagent=x", part(user, "null"),
		"GET "+at+"?limit=1", part("", `"7"`), "GET "+at+"?limit=0", `400 {"message":"limit is a number from 1 to 2000"}`)
	out, errs, exit := w.Run("", "agents transcript a1 s1")
	if out != "user: hi\n[a line of 5000000 bytes, too long for this answer]\n" || exit != 0 ||
		!strings.Contains(errs, "the first 1200000 of 1234567 bytes") || !strings.Contains(errs, "Add --before 1200000 ") {
		t.Errorf("%d %q %q", exit, out, errs)
	}
	if out, errs, _ := w.Run("", "agents transcript a1 s1 --limit 5 --bytes 16384 --before 1200000 --subagent x"); out != "user: hi\n" || errs != "" {
		t.Errorf("%q %q", out, errs)
	}
	if out, errs, _ := w.Run("", "agents transcript a1 s1 --limit 1"); out != "" || !strings.Contains(errs, "--before 7 ") {
		t.Errorf("a part of blank lines: %q %q", out, errs)
	}
	if out, errs, _ := w.Run("", "agents transcript a1 s1 -o json"); !strings.Contains(out, `"older" : "1200000"`) || !strings.Contains(errs, "--before 1200000") {
		t.Errorf("%q %q", out, errs)
	}
	w.Want("", "agents transcript a1 s1 --limit 0", 1, "limit is a number from 1 to 2000")
}

func TestAttachRawAndValidation(t *testing.T) {
	const at = "/workspaces/agent/"
	w := clitest.New(t, Commands,
		"GET "+at+"a1/terminal", "404 {}",
		"GET "+at+"qits-1/terminal", "404 {}")
	w.Want("", "agents attach --raw a1", 1, "/workspaces/agent/a1/terminal answered HTTP 404")
	w.Want("", "agents attach --raw --work qits-1", 1, "/workspaces/agent/qits-1/terminal answered HTTP 404")
	w.Want("", "agents attach --raw", 2, "Name the agent: its id")
	w.Want("", "agents attach --raw a1 --work qits-1", 2, "not both")

	out, errs, exit := w.Run("", "agents attach -h")
	if exit != 0 || errs != "" {
		t.Fatalf("agents attach -h: exit=%d errs=%q", exit, errs)
	}
	for _, want := range []string{"--raw", "wrapped", "F3", "F7", "F8", "F12"} {
		if !strings.Contains(out, want) {
			t.Errorf("agents attach -h missing %q:\n%s", want, out)
		}
	}
}
