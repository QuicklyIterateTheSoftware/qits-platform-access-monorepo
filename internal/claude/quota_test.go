package claude

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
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

// ages are those of a report that is sent at once.
var ages = regexp.MustCompile(`,"ageSeconds":[0-9](\.[0-9]+)?\b`)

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
		if asked := services.Asked(); len(asked) != 1 || ages.ReplaceAllString(asked[0], "") != quotaDoor+" "+c.body ||
			len(ages.FindAllString(asked[0], -1)) != 2 {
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
	old.SeenAt -= (9 * 24 * time.Hour).Milliseconds()
	all["s-2"] = old
	raw, _ := json.Marshal(all)
	h.write(quotaFile, string(raw), 0)
	reports(true, strings.Replace(ofClaude, "s-1", "s-3", 1))
	if _, still := readQuotas(h.env)["s-2"]; still {
		t.Error("a session of last week is kept")
	}
}

// A limit of Antigravity that is used up is reported at once, but once: qits-workspaces types nothing for 90 seconds
// after a stop, and learns only so that it was the limit (qits-5705).
func TestAUsedUpLimitIsReportedAtOnce(t *testing.T) {
	h := newHome(t)
	left := func(share string) string { return strings.Replace(ofAgy, "0.75", share, 1) }
	reports := func(want bool, stdin string) {
		t.Helper()
		if got := h.line(stdin); (got != "") != want {
			t.Errorf("%q, want a report: %v", got, want)
		}
	}
	reports(true, left("0.03"))
	reports(false, left("0.02"))
	reports(true, left("0.01"))
	if sent := h.quotas("c-1").Sent; sent == nil || sent.Limits[1].UsedPercent != 99 {
		t.Errorf("%+v", sent)
	}
	reports(false, left("0.01")) // it is drawn again
	reports(false, left("0"))
	all := readQuotas(h.env) // the report failed
	entry := all["c-1"]
	entry.Sent = nil
	all["c-1"] = entry
	raw, _ := json.Marshal(all)
	h.write(quotaFile, string(raw), 0)
	reports(false, left("0"))
	h.ago(time.Minute)
	reports(true, left("0"))
	reports(false, left("0.5")) // given back, and taken again before that was sent
	reports(false, left("0"))

	reports(true, ofClaude) // Claude Code says a stop itself
	reports(false, used(ofClaude, "100"))
}

// The age of a value counts from when a session first said it, not from when it is sent.
func TestTheAgeOfAValue(t *testing.T) {
	h := newHome(t)
	other := strings.Replace(ofClaude, "s-1", "s-2", 1)
	// back lets d pass.
	back := func(d time.Duration) {
		t.Helper()
		h.ago(d)
		all := readQuotas(h.env)
		for _, entry := range all {
			for _, l := range entry.Said.Limits {
				if l.SeenAt != nil {
					*l.SeenAt -= d.Milliseconds()
				}
			}
		}
		raw, _ := json.Marshal(all)
		h.write(quotaFile, string(raw), 0)
	}
	ages := func(session string, want ...time.Duration) {
		t.Helper()
		for i, l := range h.quotas(session).Said.aged(time.Now().UnixMilli()).Limits {
			if l.SeenAt != nil || l.AgeSeconds == nil || *l.AgeSeconds < want[i].Seconds() || *l.AgeSeconds > want[i].Seconds()+30 {
				t.Errorf("%s of %s: %+v, want %v", l.Window, session, l, want[i])
			}
		}
	}
	h.line(ofClaude)
	ages("s-1", 0, 0)
	h.line(used(ofClaude, "42")) // too soon to be sent, but seen now
	if sent := h.quotas("s-1").Sent; sent == nil || sent.Limits[1].UsedPercent != 41 {
		t.Errorf("%+v", sent)
	}
	back(2 * time.Hour)
	if h.line(used(ofClaude, "42")) == "" {
		t.Error("it is not sent later")
	}
	ages("s-1", 2*time.Hour, 2*time.Hour)
	h.line(used(ofClaude, "40")) // lower
	ages("s-1", 2*time.Hour, 0)
	back(time.Hour)
	h.line(used(other, "40")) // after /clear
	ages("s-2", 3*time.Hour, time.Hour)
	h.line(used(other, "43"))
	ages("s-2", 3*time.Hour, 0)
	ages("s-1", 3*time.Hour, time.Hour)
	h.line(used(other, "40")) // the provider gave some back: new, though the idle one says the same
	ages("s-2", 3*time.Hour, 0)
	h.line(ofAgy)
	back(time.Hour)
	h.line(strings.Replace(strings.Replace(ofAgy, "0.75", "0.7", 1), "2026-12-28T23:00:00.5", "2026-12-29T00:00:00.5", 1))
	ages("c-1", 0, 0) // 0% with another reset is another answer

	// The cache of a CLI from before does not say it, so neither does the report until the value changes.
	h.write(quotaFile, `{"s-1":{"said":{"limits":[{"window":"WEEKLY","usedPercent":41,"resetsAt":"2027-01-03T18:13:20Z"}]},"sentAt":0,"seenAt":`+
		strconv.FormatInt(time.Now().UnixMilli(), 10)+`}}`, 0)
	h.line(ofClaude)
	if l := h.quotas("s-1").Said.aged(0).Limits; l[0].AgeSeconds == nil || l[1].AgeSeconds != nil {
		t.Errorf("%+v", l)
	}
}

// When a window disappears, remaining windows get a fresh SeenAt even if their percentage is unchanged (qits-5978).
func TestOmittedWindowGetsFreshAge(t *testing.T) {
	h := newHome(t)
	weeklyOnly := func(session string) string {
		return `{"session_id":"` + session + `","model":{"id":"claude-x"},"rate_limits":{"seven_day":{"used_percentage":41,"resets_at":1799000000}}}`
	}
	back := func(d time.Duration) {
		t.Helper()
		h.ago(d)
		all := readQuotas(h.env)
		for _, entry := range all {
			for _, l := range entry.Said.Limits {
				if l.SeenAt != nil {
					*l.SeenAt -= d.Milliseconds()
				}
			}
		}
		raw, _ := json.Marshal(all)
		h.write(quotaFile, string(raw), 0)
	}
	age := func(session string, idx int) float64 {
		t.Helper()
		l := h.quotas(session).Said.aged(time.Now().UnixMilli()).Limits[idx]
		if l.AgeSeconds == nil {
			t.Fatalf("%s[%d]: nil AgeSeconds", session, idx)
		}
		return *l.AgeSeconds
	}

	// Same session: FIVE_HOUR disappears with WEEKLY unchanged -> reports after quotaPause with fresh age (~0s).
	if got := h.line(ofClaude); got == "" {
		t.Fatal("initial report not sent")
	}
	back(2 * time.Hour)
	if got := h.line(weeklyOnly("s-1")); got == "" {
		t.Fatal("weekly-only report not sent after window disappeared")
	}
	if got := age("s-1", 0); got > 30 {
		t.Errorf("same session after omission: ageSeconds = %v, want ~0", got)
	}
	// Subsequent identical line does not re-report or advance SeenAt.
	back(time.Hour)
	if got := h.line(weeklyOnly("s-1")); got != "" {
		t.Errorf("identical weekly-only line re-reported: %s", got)
	}
	if got := age("s-1", 0); got < time.Hour.Seconds()-5 {
		t.Errorf("identical weekly-only line advanced SeenAt: ageSeconds = %v", got)
	}

	// New session after /clear seeing fewer windows than a cached session -> fresh age (~0s).
	h2 := newHome(t)
	h2.line(ofClaude)
	// Shift s-1 back by 2h.
	h2.ago(2 * time.Hour)
	all := readQuotas(h2.env)
	for _, l := range all["s-1"].Said.Limits {
		*l.SeenAt -= (2 * time.Hour).Milliseconds()
	}
	raw, _ := json.Marshal(all)
	h2.write(quotaFile, string(raw), 0)

	// New session seeing the same window set still inherits the old SeenAt (~2h).
	if got := h2.line(strings.Replace(ofClaude, "s-1", "s-same", 1)); got == "" {
		t.Fatal("s-same not reported")
	}
	for i, l := range h2.quotas("s-same").Said.aged(time.Now().UnixMilli()).Limits {
		if l.AgeSeconds == nil || *l.AgeSeconds < (2*time.Hour).Seconds()-5 {
			t.Errorf("s-same[%d]: %+v, want inherited ~2h age", i, l)
		}
	}

	// New session seeing fewer windows gets fresh age (~0s).
	if got := h2.line(weeklyOnly("s-fewer")); got == "" {
		t.Fatal("s-fewer not reported")
	}
	if l := h2.quotas("s-fewer").Said.aged(time.Now().UnixMilli()).Limits; len(l) != 1 || l[0].AgeSeconds == nil || *l[0].AgeSeconds > 30 {
		t.Errorf("s-fewer: %+v, want fresh age ~0", l)
	}

	// Empty rate_limits reports nothing.
	if got := h2.line(`{"session_id":"s-empty","model":{"id":"claude-x"},"rate_limits":{}}`); got != "" {
		t.Errorf("empty rate_limits reported: %s", got)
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
