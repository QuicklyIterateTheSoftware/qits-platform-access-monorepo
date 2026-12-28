package cli

import (
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

func TestTheQuotas(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 14, 0, 0, time.UTC)
	for name, c := range map[string]struct{ queue, want string }{
		"used, and held back": {`{"settings":{"harnesses":["CLAUDE","AGY"]},"quotas":[
			{"harness":"CLAUDE","group":null,"counts":true,"window":"WEEKLY","usedPercent":44.9,"resetsAt":"2027-01-03T20:00:00Z","reportedAt":"2026-12-28T18:12:00Z","heldUntil":null,"heldBecause":null},
			{"harness":"AGY","group":"gemini","counts":true,"window":"FIVE_HOUR","usedPercent":62,"resetsAt":"2026-12-28T21:10:00Z","reportedAt":"2026-12-28T18:13:00Z","heldUntil":"2026-12-28T19:16:00Z","heldBecause":"x"},
			{"harness":"AGY","group":"3p","counts":false,"window":"WEEKLY","usedPercent":100,"resetsAt":"2026-12-30T21:10:00Z","reportedAt":"2026-12-28T15:13:00Z","heldUntil":null}]}`,
			`Quota of Claude Code: weekly 44% used, resets 2027-01-03 20:00 UTC, as of 2 minutes ago
Quota of Antigravity (Gemini models): 5 hours 62% used, resets 2026-12-28 21:10 UTC, as of 1 minute ago. Held back until 19:16 UTC
Quota of Antigravity (other models): weekly 100% used, resets 2026-12-30 21:10 UTC, as of 3 hours ago. Its workers do not use these models`},
		"held for days, a passed reset, none": {`{"quotas":[
			{"harness":"CLAUDE","window":"WEEKLY","usedPercent":91,"resetsAt":"2026-12-30T20:00:00Z","reportedAt":"2026-12-28T18:14:30Z","heldUntil":"2026-12-30T20:00:00Z"},
			{"harness":"CLAUDE","window":"FIVE_HOUR","usedPercent":80,"resetsAt":"2026-12-28T18:14:00Z","reportedAt":"2026-12-28T15:14:00Z"},
			{"harness":"AGY","group":"gemini","window":"WEEKLY","usedPercent":0,"resetsAt":null,"reportedAt":"2026-12-25T15:14:00Z"}]}`,
			`Quota of Claude Code: weekly 91% used, resets 2026-12-30 20:00 UTC, as of just now. Held back until 2026-12-30 20:00 UTC
Quota of Claude Code: 5 hours not used since the reset at 2026-12-28 18:14 UTC
Quota of Antigravity (Gemini models): weekly 0% used, as of 3 days ago`},
		"nothing is known":           {`{"settings":{"harnesses":["CLAUDE","AGY"]},"quotas":[]}`, "Quota of Claude Code: not known yet\nQuota of Antigravity: not known yet"},
		"a service from before":      {`{"settings":{"harnesses":["CLAUDE"]}}`, ""},
		"names from a later service": {`{"quotas":[{"harness":"NEW\u001b","group":"g","window":"DAILY","usedPercent":1}]}`, "Quota of " + harnessName("NEW\x1b") + " (g): DAILY 1% used"},
	} {
		queue, err := answer.Parse([]byte(c.queue))
		if err != nil {
			t.Fatal(name, err)
		}
		if got := strings.Join(quotas(queue, now), "\n"); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, c.want)
		}
	}
}
