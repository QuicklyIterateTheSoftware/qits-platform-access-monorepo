package agents

import (
	"cmp"
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// standing agents have a name and no work item.
func standing(a *answer.Value) bool { return a.Text("workId") == "" && a.Text("name") != "" }

// run is how the agent runs. Until its phase is READY the phase says more: the
// service calls it RUNNING as soon as it has a slot.
func run(a *answer.Value) string {
	if phase := a.Text("phase"); phase != "" && phase != "READY" {
		return phase
	}
	return a.Text("runState")
}

// waits is what the agent waits for.
func waits(a *answer.Value) string {
	if a.At("waits") == nil {
		return a.Text("waitingOn")
	}
	var all []string
	for _, w := range a.Items("waits") {
		ref, state := w.Text("subjectRef"), cmp.Or(w.Text("subjectState"), "?")
		name := cmp.Or(w.Text("subjectQualifiedId"), ref)
		switch w.Text("subjectKind") {
		case "RELEASE_REQUEST", "WORK_ITEM":
			all = append(all, name+" "+state)
		case "CI_RUN":
			all = append(all, "run "+ref[:min(8, len(ref))]+" "+state)
		case "COMMENTS":
			all = append(all, "comments on "+name)
		default:
			all = append(all, w.Text("label"))
		}
	}
	return strings.Join(all, "; ")
}

// Table shows agents, a row each.
func Table(call *handwritten.Call, agents []*answer.Value) {
	var rows [][]string
	for _, a := range agents {
		item := a.Text("entityId")
		if standing(a) {
			item = a.Text("name")
		}
		rows = append(rows, []string{a.Text("agentId"), a.Text("workspaceRowId"), item, a.Text("state"), run(a), a.Text("harness"),
			waits(a), a.Text("entityTitle"), a.Text("attention.reason")})
	}
	rest.Table(call, []string{"AGENT", "SLOT", "ITEM", "STATE", "RUN", "HARNESS", "?WAITING ON", "TITLE", "?ATTENTION"}, rows)
}

func showAgent(call *handwritten.Call, _ string, a *answer.Value) {
	item, status := a.Text("entityId"), a.Text("entityStatus")
	if status != "" {
		item += " (" + status + ")"
	}
	phase, since := a.Text("phase"), a.Text("phaseSince")
	if phase != "" && since != "" {
		phase += " since " + answer.Line(since)
	}
	fields := []string{"agent", a.Text("agentId")}
	if standing(a) {
		fields = append(fields, "name", a.Text("name"), "?title", a.Text("entityTitle"))
	} else {
		fields = append(fields, "item", item, "title", a.Text("entityTitle"))
	}
	rest.Fields(call, append(fields, "state", a.Text("state"), "run", run(a), "phase", phase, "waiting for", a.Text("phaseDetail"),
		"harness", a.Text("harness"), "slot", a.Text("workspaceRowId"), "branch", a.Text("wrapperBranch"), "session", a.Text("sessionId"),
		"waiting on", waits(a), "attention", a.Text("attention.reason"), "?start refused", a.Text("startRefusal"),
		"last activity", a.Text("lastActivityAt"), "created", a.Text("createdAt"))...)
}

// showDelivery says what became of a prompt.
func showDelivery(call *handwritten.Call, asked string, v *answer.Value) {
	became := "Agent %s was not told."
	switch {
	case v.Text("agentId") == "":
	case v.True("delivered"):
		became = "Queued for agent %s: said when its current turn ends."
	case v.True("launched"):
		became = "Agent %s hears it as its first turn, once it starts."
	case v.True("resumed"):
		became = "Agent %s resumes to hear it."
	}
	rest.Say(call, became, cmp.Or(v.Text("agentId"), asked))
	if detail := v.Text("detail"); detail != "" {
		rest.Say(call, "%s", detail)
	}
}

func showSessions(call *handwritten.Call, _ string, v *answer.Value) {
	var rows [][]string
	for _, s := range v.Items("sessions") {
		rows = append(rows, []string{s.Text("sessionId"), s.Text("startedAt"), s.Text("endedAt"), s.Text("messageCount"),
			fmt.Sprint(len(s.Items("subagents")))})
	}
	rest.Table(call, []string{"SESSION", "STARTED", "ENDED", "MESSAGES", "SUBAGENTS"}, rows)
}

func showChat(call *handwritten.Call, _ string, v *answer.Value) {
	turns(call, sorted(v.Items("lines")))
}

// turns shows the harness's JSON lines, a turn each.
func turns(call *handwritten.Call, lines []string) {
	if len(lines) == 0 {
		rest.Say(call, "The conversation is empty.")
	}
	for _, line := range lines {
		if said := turn(line); said != "" {
			fmt.Fprintln(call.Out, said)
		}
	}
}

// turn is who said it and what, with the tools it used named. A line that is
// no JSON object stays as it is; one with nothing to say is "".
func turn(content string) string {
	line, err := answer.Parse([]byte(content))
	if err != nil || !line.Object() {
		return safetext.Line(content)
	}
	kind := line.Text("type")
	switch kind {
	case "result":
		return "result: " + safetext.Line(line.Text("result"))
	case "user", "assistant":
	default:
		return ""
	}
	parts := []string{line.Text("message.content")}
	for _, part := range line.Items("message.content") {
		switch part.Text("type") {
		case "text":
			parts = append(parts, part.Text("text"))
		case "tool_use":
			parts = append(parts, "[tool "+part.Text("name")+"]")
		case "tool_result":
			parts = append(parts, "[tool result]")
		}
	}
	text := strings.TrimSpace(safetext.Line(strings.Join(parts, " ")))
	if text == "" {
		return ""
	}
	return kind + ": " + text
}

func showFiles(call *handwritten.Call, _ string, v *answer.Value) {
	for _, path := range v.Texts("paths") {
		rest.Say(call, "%s", path)
	}
	for _, dir := range v.Items("lazyDirs") {
		path := dir.Text("path")
		rest.Say(call, "%s/  (%d entries, not listed: --path %s)", path, dir.Int("childCount"), path)
	}
}

func showDetection(call *handwritten.Call, _ string, v *answer.Value) {
	var rows [][]string
	for _, f := range v.Items("frameworks") {
		rows = append(rows, []string{f.Text("frameworkId"), f.Text("root"), f.Text("label"), fmt.Sprint(len(f.Items("memberPaths")))})
	}
	rest.Table(call, []string{"FRAMEWORK", "ROOT", "LABEL", "FILES"}, rows)
	for _, link := range v.Items("links") {
		var tests []string
		for _, test := range link.Items("tests") {
			tests = append(tests, test.Text("path"))
		}
		rest.Say(call, "%s  <-  %s", link.Text("path"), strings.Join(tests, ", "))
	}
}
