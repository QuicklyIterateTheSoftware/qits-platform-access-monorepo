package releases

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// clean is a text somebody else wrote, whole and on one line.
func clean(text string) string { return safetext.Line(text) }

// about puts more after a text, if there is more.
func about(text, by, more string) string {
	if more == "" {
		return text
	}
	return text + by + more
}

// when is a service's time in the local zone, "" for none.
func when(v *answer.Value, path string) string { return answer.Line(v.Text(path)) }
