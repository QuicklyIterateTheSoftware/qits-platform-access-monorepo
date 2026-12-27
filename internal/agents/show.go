package agents

import (
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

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
	case "qits_line_cut": // the service's, for a line that is longer than an answer may be
		return "[a line of " + safetext.Line(line.Cell("bytes")) + " bytes, too long for this answer]"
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
