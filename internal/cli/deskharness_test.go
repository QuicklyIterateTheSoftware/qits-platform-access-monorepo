package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

func TestDeskHarnesses(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	parse := func(t *testing.T, raw string) any {
		t.Helper()
		var v any
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	for name, c := range map[string]struct {
		op, body, want string
	}{
		"normal harnesses": {
			op: "chooseFrontDeskHarness",
			body: `{"harnesses":[
				{"harness":"CLAUDE","displayName":"Claude Code","usable":true,"refusal":null,"quotaUsedUp":null,"model":null,"effort":null},
				{"harness":"AGY","displayName":"Antigravity","usable":true,"refusal":null,"quotaUsedUp":null,"model":null,"effort":null}
			]}`,
			want: "Harnesses:\nClaude Code\nAntigravity\n",
		},
		"configured model and effort": {
			op: "chooseFrontDeskHarness",
			body: `{"harnesses":[
				{"harness":"CLAUDE","displayName":"Claude Code","usable":true,"refusal":null,"quotaUsedUp":null,"model":null,"effort":"medium"},
				{"harness":"AGY","displayName":"Antigravity","usable":true,"refusal":null,"quotaUsedUp":null,"model":"gemini-4-neon","effort":"medium"}
			]}`,
			want: "Harnesses:\nClaude Code: effort medium\nAntigravity: model gemini-4-neon; effort medium\n",
		},
		"signed out and quota used up": {
			op: "chooseFrontDeskHarness",
			body: `{"harnesses":[
				{"harness":"CLAUDE","displayName":"Claude Code","usable":true,"refusal":null,"quotaUsedUp":{"window":"WEEKLY","resetsAt":"2027-01-03T20:00:00Z"}},
				{"harness":"AGY","displayName":"Antigravity","usable":false,"refusal":"Antigravity is not signed in","quotaUsedUp":{"window":"FIVE_HOUR","resetsAt":"2026-12-30T14:30:00Z"}}
			]}`,
			want: "Harnesses:\nClaude Code: quota used up (weekly limit), resets 2027-01-03 20:00 UTC\nAntigravity: Antigravity is not signed in; quota used up (5-hour limit), resets 2026-12-30 14:30 UTC\n",
		},
		"unknown reset time and past reset": {
			op: "chooseFrontDeskHarness",
			body: `{"harnesses":[
				{"harness":"CLAUDE","displayName":"Claude Code","usable":true,"refusal":null,"quotaUsedUp":{"window":null,"resetsAt":null}},
				{"harness":"AGY","displayName":"Antigravity","usable":true,"refusal":null,"quotaUsedUp":{"window":"FIVE_HOUR","resetsAt":"2026-12-30T09:59:00Z"}}
			]}`,
			want: "Harnesses:\nClaude Code: quota used up, reset time not known\nAntigravity\n",
		},
		"absent quotaUsedUp (older service)": {
			op: "chooseFrontDeskHarness",
			body: `{"harnesses":[
				{"harness":"CLAUDE","displayName":"Claude Code","usable":true,"refusal":null},
				{"harness":"AGY","displayName":"Antigravity","usable":true,"refusal":null}
			]}`,
			want: "Harnesses:\nClaude Code\nAntigravity\n",
		},
		"absent harnesses (even older service)": {
			op:   "chooseFrontDeskHarness",
			body: `{"harness":"CLAUDE","state":"IDLE"}`,
			want: "",
		},
		"other operation ignored": {
			op:   "getFrontDeskConversation",
			body: `{"harnesses":[{"harness":"CLAUDE","displayName":"Claude Code","usable":true,"refusal":null,"quotaUsedUp":{"window":"WEEKLY","resetsAt":"2027-01-03T20:00:00Z"}}]}`,
			want: "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := deskHarnessesAt(c.op, parse(t, c.body), now)
			if got != c.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

func TestShowChooseFrontDeskHarnessIncludesHarnesses(t *testing.T) {
	var out, errBuf bytes.Buffer
	app := &App{Out: &out, Err: &errBuf}
	var body any
	raw := `{
		"harness":"AGY",
		"state":"FAILED",
		"startRefusal":"Antigravity has begun no turn within 3 minutes",
		"nextHarness":"CLAUDE",
		"nextHarnessChosen":true,
		"nextHarnessRefusal":null,
		"nextDueAt":null,
		"request":null,
		"harnesses":[
			{"harness":"CLAUDE","displayName":"Claude Code","usable":true,"refusal":null,"quotaUsedUp":{"window":"WEEKLY","resetsAt":"2099-01-03T20:00:00Z"}},
			{"harness":"AGY","displayName":"Antigravity","usable":true,"refusal":null,"quotaUsedUp":null}
		]
	}`
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	app.show(index.Output{
		Columns: []string{"harness", "state", "nextHarness"},
	}, "chooseFrontDeskHarness", body)
	got := out.String()
	for _, want := range []string{
		"harness      AGY",
		"nextHarness  CLAUDE",
		"Harnesses:",
		"Claude Code: quota used up (weekly limit), resets 2099-01-03 20:00 UTC",
		"Antigravity",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}
