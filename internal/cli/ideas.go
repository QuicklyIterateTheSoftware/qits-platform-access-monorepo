package cli

import (
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// ideaDetails renders the linked work items (with their INSPIRED_BY or
// IMPLEMENTS relation) and any archived-enabler hint below the fields of
// `qits ideas details` and `qits ideas graduate` (qits-6254).
func (a *App) ideaDetails(operation string, value any) string {
	if operation != "getIdea" && operation != "graduateIdea" {
		return ""
	}
	idea := answer.Of(value)
	var out strings.Builder
	if enabler := idea.At("enabledByIdea"); enabler.Object() && enabler.True("archived") {
		if id := safetext.Line(enabler.Text("qualifiedId")); id != "" {
			fmt.Fprintf(&out, "Note: enabling idea %s is archived.\n", id)
		}
	}
	linked := idea.Items("inspired")
	if len(linked) > 0 {
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "Linked work (%d):\n", len(linked))
		rows := make([][]string, 0, len(linked))
		for _, item := range linked {
			rows = append(rows, []string{
				answer.Dash(answer.Line(item.Text("qualifiedId"))),
				answer.Dash(answer.Line(item.Text("relation"))),
				answer.Dash(answer.Line(item.Text("archetype"))),
				answer.Dash(answer.Line(item.Text("status"))),
				answer.Dash(answer.Line(item.Text("title"))),
			})
		}
		answer.Hidden(a.Err, answer.Table(&out, a.Width, []string{"ID", "RELATION", "ARCHETYPE", "STATUS", "TITLE"}, rows))
	}
	return out.String()
}
