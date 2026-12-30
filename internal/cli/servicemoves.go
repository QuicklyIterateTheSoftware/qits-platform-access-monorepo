package cli

import (
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// serviceMoves is what stands below the answers of `qits deployments move` and
// `qits deployments moves` (qits-5940), and "" for every other operation. The
// service has no field for it: that a move began, or only could, is in the id.
func (a *App) serviceMoves(operation string, value any) string {
	answered := answer.Of(value)
	switch operation {
	case "moveApplication":
		if answered.Text("id") == "" {
			return "The service can move there. Nothing was changed: without --check the move begins.\n"
		}
		return "The move began. `qits deployments moves` shows its step, its result, and the reason when it goes back.\n"
	case "listMoves":
		if a.Width == 0 {
			return "" // a pipe has the whole reason in the table
		}
		var lines []string
		for _, move := range answered.Items("moves") {
			if reason := move.Text("reason"); reason != "" {
				lines = append(lines, safetext.Line(move.Text("applicationName")+" to "+move.Text("to")+", "+answer.Line(move.Text("since"))+": "+reason)+"\n")
			}
		}
		return strings.Join(lines, "")
	}
	return ""
}
