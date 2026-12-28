package claude

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

const (
	quotaDoor = "POST /workspaces/api/agents/me/quota"
	address   = "somebody@example.org"
	ofClaude  = `{"session_id":"s-1","model":{"id":"claude-x","display_name":"X"},"email":"` + address + `","rate_limits":{` +
		`"five_hour":{"used_percentage":23.5,"resets_at":1798488000},"seven_day":{"used_percentage":41,"resets_at":1799000000}}}`
	ofAgy = `{"conversation_id":"c-1","email":"` + address + `","product":"antigravity","model":{"id":"gemini-x"},"quota":{` +
		`"gemini-weekly":{"remaining_fraction":0.75,"reset_time":"2027-01-02T10:00:00Z","reset_in_seconds":5},` +
		`"gemini-5h":{"remaining_fraction":1,"reset_time":"2026-12-28T23:00:00.5+01:00"},` +
		`"3p-weekly":{"disabled":true,"remaining_fraction":0},"3p-5h":{"reset_time":"2026-12-28T22:00:00Z"}}}`
)

func (h *home) quotas(session string) quotaEntry {
	h.t.Helper()
	return readQuotas(h.env)[session]
}

// ago makes the last try of all sessions so much older.
func (h *home) ago(d time.Duration) {
	h.t.Helper()
	all := readQuotas(h.env)
	for session, entry := range all {
		entry.SentAt -= d.Milliseconds()
		all[session] = entry
	}
	raw, err := json.Marshal(all)
	if err != nil {
		h.t.Fatal(err)
	}
	h.write(quotaFile, string(raw), 0)
	if err := os.Chmod(h.file(quotaFile), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) line(stdin string) string {
	h.t.Helper()
	if got := h.run(workItems, stdin, nil); got != "" { // no transcript, so no ids
		h.t.Error(got)
	}
	return strings.Join(h.spawned, "\n")
}

func used(stdin, percent string) string { return strings.Replace(stdin, `41,`, percent+`,`, 1) }

func TestTheQuotaIsReported(t *testing.T) {
	for session, c := range map[string]struct{ stdin, body string }{
		"s-1": {ofClaude, `{"sessionId":"s-1","model":"claude-x","limits":[{"window":"FIVE_HOUR","usedPercent":23.5,"resetsAt":"2026-12-28T20:00:00Z"},` +
			`{"window":"WEEKLY","usedPercent":41,"resetsAt":"2027-01-03T18:13:20Z"}]}`},
		"c-1": {ofAgy, `{"sessionId":"c-1","model":"gemini-x","limits":[{"group":"gemini","window":"FIVE_HOUR","usedPercent":0,"resetsAt":"2026-12-28T22:00:00Z"},` +
			`{"group":"gemini","window":"WEEKLY","usedPercent":25,"resetsAt":"2027-01-02T10:00:00Z"}]}`},
	} {
		services := testkit.NewServices(t, quotaDoor, "204 ")
		h := newHome(t)
		h.env = services.Env()
		h.env["XDG_CACHE_HOME"] = t.TempDir()
		if got := h.line(c.stdin); got != "agents claude statusline work-items --report-quota="+session {
			t.Fatal(got)
		}
		if len(services.Asked()) != 0 {
			t.Error("the line waited for", services.Asked())
		}
		if got := h.run(workItems, "", map[string]any{"report-quota": session}); got != "" {
			t.Error(got)
		}
		if asked := services.Asked(); len(asked) != 1 || asked[0] != quotaDoor+" "+c.body {
			t.Errorf("%q\nwant\n%s", asked, c.body)
		}
		files, _ := os.ReadDir(h.env["XDG_CACHE_HOME"] + "/qits")
		for _, f := range files {
			if strings.Contains(h.read(f.Name()), "@") {
				t.Error("the address is in", f.Name())
			}
		}
		if h.quotas(session).Sent == nil {
			t.Error("it is not kept as sent")
		}
	}
}

// Each session is compared with what it sent itself, and not more than once a minute.
func TestWhenTheQuotaIsReported(t *testing.T) {
	h := newHome(t)
	other := strings.Replace(ofClaude, "s-1", "s-2", 1)
	reports := func(want bool, stdin string) {
		t.Helper()
		if got := h.line(stdin); (got != "") != want {
			t.Errorf("%q, want a report: %v", got, want)
		}
	}
	reports(true, ofClaude)
	reports(true, used(other, "44"))
	reports(false, used(ofClaude, "42")) // a second ago
	h.ago(2 * time.Minute)
	reports(false, ofClaude) // two idle ones repeat what they said
	reports(false, used(other, "44"))
	reports(true, used(ofClaude, "42"))
	h.ago(2 * time.Minute)
	reports(false, used(ofClaude, "42"))
	reports(true, strings.Replace(used(ofClaude, "42"), "1799000000", "1799600000", 1)) // the next week
	h.ago(2 * time.Minute)
	reports(true, strings.Replace(ofClaude, "claude-x", "claude-y", 1))

	reports(true, ofAgy)
	h.ago(2 * time.Minute)
	reports(false, strings.Replace(ofAgy, "2026-12-28T23:00:00.5", "2026-12-28T23:09:00.5", 1)) // unused, it moves on

	all := readQuotas(h.env)
	if got := slices.Sorted(maps.Keys(all)); !slices.Equal(got, []string{"c-1", "s-1", "s-2"}) {
		t.Error(got)
	}
	old := all["s-2"]
	old.SeenAt -= (25 * time.Hour).Milliseconds()
	all["s-2"] = old
	raw, _ := json.Marshal(all)
	h.write(quotaFile, string(raw), 0)
	reports(true, strings.Replace(ofClaude, "s-1", "s-3", 1))
	if _, still := readQuotas(h.env)["s-2"]; still {
		t.Error("a session of yesterday is kept")
	}
}

func TestWhenNothingIsReported(t *testing.T) {
	h := newHome(t)
	for _, stdin := range []string{`{}`, `not JSON`, `{"session_id":"s","model":{"id":"m"}}`, `{"session_id":"s","rate_limits":{}}`,
		`{"session_id":"s","rate_limits":{"five_hour":{"used_percentage":null}}}`, `{"session_id":"s","rate_limits":{"five_hour":{"used_percentage":"many"}}}`,
		`{"rate_limits":{"five_hour":{"used_percentage":4}}}`, `{"conversation_id":"c","quota":{"gemini-5h":{"disabled":true,"remaining_fraction":1}}}`,
		strings.Replace(ofClaude, "s-1", strings.Repeat("s", 201), 1)} {
		if got := h.line(stdin); got != "" {
			t.Errorf("%s: %s", stdin, got)
		}
	}
	h.env["QITS_TOKEN"] = "" // a person's machine
	if got := h.line(ofClaude); got != "" || h.quotas("s-1").SentAt != 0 {
		t.Error(got)
	}
	h.env["QITS_TOKEN"] = "made-up"
	h.env["XDG_CACHE_HOME"] = "/proc/none"
	if got := h.line(ofClaude); got != "" {
		t.Error("without a cache each line would report:", got)
	}
}

// While another process holds the cache the line does not wait, and the next one reports.
func TestTheLineDoesNotWaitForTheCache(t *testing.T) {
	h := newHome(t)
	h.line(ofClaude)
	lock, err := private.Acquire(h.file(quotaLock))
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	h.ago(2 * time.Minute)
	if got := h.line(used(ofClaude, "50")); got != "" || time.Since(began) > 5*time.Second {
		t.Error(got, time.Since(began))
	}
	lock.Release()
	if got := h.line(used(ofClaude, "50")); got == "" {
		t.Error("no report afterwards")
	}
}

// A report that fails is quiet, and the same values are sent again a minute later.
func TestAReportThatFails(t *testing.T) {
	h := newHome(t)
	h.env = testkit.NewServices(t, quotaDoor, `404 {"message":"No active agent matches this credential"}`).Env()
	h.env["XDG_CACHE_HOME"] = t.TempDir()
	h.line(ofClaude)
	if got := h.run(workItems, "", map[string]any{"report-quota": "s-1"}); got != "" {
		t.Error(got)
	}
	if h.quotas("s-1").Sent != nil {
		t.Error("it counts as sent")
	}
	if h.line(ofClaude) != "" {
		t.Error("it is asked again at once")
	}
	h.ago(time.Minute)
	if h.line(ofClaude) == "" {
		t.Error("it is never sent again")
	}
	if got := h.run(workItems, "", map[string]any{"report-quota": "unknown"}); got != "" {
		t.Error(got)
	}
}
