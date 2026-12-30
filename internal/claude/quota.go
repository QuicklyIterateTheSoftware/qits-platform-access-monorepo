package claude

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// The harness tells its status line how much of the provider's usage limits is
// used. An agent of the platform reports that to qits-workspaces (qits-5723),
// in the background and only the fields below: Antigravity's JSON has the
// account's address too.

const (
	quotaFile = "quota-reports.json"
	quotaLock = "quota-reports.lock"
	// quotaPause is the least time between two reports of a session.
	quotaPause = time.Minute
	// quotaUsedUp is the used share, in percent, from which on qits-workspaces takes a stop for the limit's.
	quotaUsedUp = 99
	// quotaKept is how long a session stays that says nothing new: longer than the
	// longest window, else its old values would look new.
	quotaKept = 8 * 24 * time.Hour
	// quotaAnswer is how long the report waits for its answer.
	quotaAnswer = 20 * time.Second
)

var errHeld = errors.New("another process writes the cache")

// limit is one usage limit, as qits-workspaces takes it.
type limit struct {
	Group       string     `json:"group,omitempty"`
	Window      string     `json:"window"`
	UsedPercent float64    `json:"usedPercent"`
	ResetsAt    *time.Time `json:"resetsAt,omitempty"`
	// SeenAt is when a session first said this value, in milliseconds. Only the
	// cache has it. It is nil in a cache from before.
	SeenAt *int64 `json:"seenAt,omitempty"`
	// AgeSeconds is how long that is ago. Only the report has it: an age holds
	// also where the clock of the service differs.
	AgeSeconds *float64 `json:"ageSeconds,omitempty"`
}

// same: b says nothing else than a. The reset of a limit that nobody uses moves
// on with the clock.
func (a limit) same(b limit) bool {
	return a.repeats(b) || a.UsedPercent == 0 && b.UsedPercent == 0 && a.Group == b.Group && a.Window == b.Window
}

// repeats: a may be the very answer of the provider that b is. One with another
// reset is not.
func (a limit) repeats(b limit) bool {
	if a.Group != b.Group || a.Window != b.Window || a.UsedPercent != b.UsedPercent {
		return false
	}
	if a.ResetsAt == nil || b.ResetsAt == nil {
		return a.ResetsAt == b.ResetsAt
	}
	return a.ResetsAt.Sub(*b.ResetsAt).Abs() < time.Minute
}

// quotaReport is what a session's status line said last.
type quotaReport struct {
	Model  string  `json:"model,omitempty"`
	Limits []limit `json:"limits"`
}

// quotaEntry is a session's part of the cache. An idle session repeats its old
// values, so each is compared with what the same session sent.
type quotaEntry struct {
	Said   quotaReport  `json:"said"`
	Sent   *quotaReport `json:"sent,omitempty"` // nil: nothing, or it failed
	SentAt int64        `json:"sentAt"`         // of the last try, in milliseconds
	SeenAt int64        `json:"seenAt"`
}

// quotaOf reads the known fields of the status line's JSON: Claude Code's, or
// Antigravity's. There are no limits before a session's first answer, nor with
// an API key.
func quotaOf(stdin []byte) (session string, said quotaReport) {
	type window struct {
		Used   *float64 `json:"used_percentage"`
		Resets *float64 `json:"resets_at"` // in seconds
	}
	type share struct {
		Remaining *float64 `json:"remaining_fraction"`
		Reset     string   `json:"reset_time"`
		Disabled  bool     `json:"disabled"`
	}
	var event struct {
		Session      string `json:"session_id"`
		Conversation string `json:"conversation_id"`
		Model        struct {
			ID string `json:"id"`
		} `json:"model"`
		Limits struct {
			FiveHour *window `json:"five_hour"`
			SevenDay *window `json:"seven_day"`
		} `json:"rate_limits"`
		Quota struct {
			GeminiWeekly *share `json:"gemini-weekly"`
			GeminiFive   *share `json:"gemini-5h"`
			ThirdWeekly  *share `json:"3p-weekly"`
			ThirdFive    *share `json:"3p-5h"`
		} `json:"quota"`
	}
	if json.Unmarshal(stdin, &event) != nil {
		return "", said // a later harness says it in another way
	}
	add := func(group, name string, used float64, resets *time.Time) {
		if !math.IsNaN(used) && !math.IsInf(used, 0) {
			said.Limits = append(said.Limits, limit{Group: group, Window: name, UsedPercent: math.Round(max(used, 0)*100) / 100, ResetsAt: resets})
		}
	}
	for _, w := range []struct {
		name string
		*window
	}{{"FIVE_HOUR", event.Limits.FiveHour}, {"WEEKLY", event.Limits.SevenDay}} {
		if w.window == nil || w.Used == nil {
			continue
		}
		var resets *time.Time
		if w.Resets != nil && *w.Resets > 0 && *w.Resets < 1e11 {
			at := time.Unix(int64(*w.Resets), 0).UTC()
			resets = &at
		}
		add("", w.name, *w.Used, resets)
	}
	for _, s := range []struct {
		group, name string
		*share
	}{{"gemini", "FIVE_HOUR", event.Quota.GeminiFive}, {"gemini", "WEEKLY", event.Quota.GeminiWeekly},
		{"3p", "FIVE_HOUR", event.Quota.ThirdFive}, {"3p", "WEEKLY", event.Quota.ThirdWeekly}} {
		if s.share == nil || s.Disabled || s.Remaining == nil {
			continue
		}
		var resets *time.Time
		if at, err := time.Parse(time.RFC3339, s.Reset); err == nil {
			at = at.UTC().Truncate(time.Second)
			resets = &at
		}
		add(s.group, s.name, 100*(1-*s.Remaining), resets)
	}
	said.Model = event.Model.ID
	session = strings.TrimSpace(event.Session)
	if session == "" {
		session = strings.TrimSpace(event.Conversation)
	}
	return session, said
}

// same: nothing in r is news after sent.
func (r quotaReport) same(sent *quotaReport) bool {
	return sent != nil && r.Model == sent.Model && slices.EqualFunc(r.Limits, sent.Limits, limit.same)
}

// usesUp: r is the first to say that a limit of Antigravity is used up, before being what the session said last.
// qits-workspaces needs that at once (qits-5705); a stop of Claude Code it learns in another way.
func (r quotaReport) usesUp(before quotaReport) bool {
	return slices.ContainsFunc(r.Limits, func(l limit) bool {
		return l.Group != "" && l.UsedPercent >= quotaUsedUp && !slices.ContainsFunc(before.Limits, func(o limit) bool {
			return o.Group == l.Group && o.Window == l.Window && o.UsedPercent >= quotaUsedUp
		})
	})
}

// omitsWindowFrom: prev has a limit of group whose window is absent from r.
func (r quotaReport) omitsWindowFrom(group string, prev []limit) bool {
	return slices.ContainsFunc(prev, func(o limit) bool {
		return o.Group == group && !slices.ContainsFunc(r.Limits, func(l limit) bool {
			return l.Group == group && l.Window == o.Window
		})
	})
}

// date notes when each limit's value was first said. That is now for one that
// the session did not say before. A new session may repeat what another one was
// told, as after /clear, so its value is as old as there. When a window of a
// group disappears, the remaining limits of that group are dated now so the
// service treats the report as newer than the omitted window.
func (r quotaReport) date(session string, all map[string]quotaEntry, now int64) {
	for i, l := range r.Limits {
		own := func(o limit) bool { return o.Group == l.Group && o.Window == l.Window }
		before := all[session].Said.Limits
		if at := slices.IndexFunc(before, own); at >= 0 {
			if l.repeats(before[at]) && !r.omitsWindowFrom(l.Group, before) {
				r.Limits[i].SeenAt = before[at].SeenAt
			} else {
				r.Limits[i].SeenAt = &now
			}
			continue
		}
		known := false
		for _, entry := range all {
			if r.omitsWindowFrom(l.Group, entry.Said.Limits) {
				continue
			}
			for _, o := range entry.Said.Limits {
				if !l.repeats(o) {
					continue
				}
				known = true
				if seen := r.Limits[i].SeenAt; o.SeenAt != nil && (seen == nil || *o.SeenAt > *seen) {
					r.Limits[i].SeenAt = o.SeenAt
				}
			}
		}
		if !known {
			r.Limits[i].SeenAt = &now
		}
	}
}

// aged is r for the service, with ages in place of times.
func (r quotaReport) aged(now int64) quotaReport {
	r.Limits = slices.Clone(r.Limits)
	for i, l := range r.Limits {
		if l.SeenAt != nil {
			age := float64(max(now-*l.SeenAt, 0)) / 1000
			r.Limits[i].AgeSeconds = &age
		}
		r.Limits[i].SeenAt = nil
	}
	return r
}

// noteQuota keeps what the line said, and starts the report when it is news.
func noteQuota(call *handwritten.Call, stdin []byte) {
	if call.Platform.Env.Mode() != platform.WorkspaceToken {
		return // only an agent of the platform reports
	}
	session, said := quotaOf(stdin)
	if session == "" || len(session) > 200 || len(said.Limits) == 0 {
		return
	}
	now, due := time.Now().UnixMilli(), false
	err := changeQuotas(call.Platform.Env, false, func(all map[string]quotaEntry) bool {
		entry := all[session]
		due = !said.same(entry.Sent) && (entry.SentAt+quotaPause.Milliseconds() <= now || said.usesUp(entry.Said))
		if !due && said.same(&entry.Said) {
			return false
		}
		said.date(session, all, now) // also when it is not due yet: it may be sent much later
		entry.Said, entry.SeenAt = said, now
		if due {
			entry.Sent, entry.SentAt = &said, now
		}
		all[session] = entry
		return true
	})
	if err == nil && due {
		spawn(call, "agents", "claude", "statusline", "work-items", "--report-quota="+session)
	}
}

// reportQuota sends what the cache has of the session. It says nothing: nobody
// reads it.
func reportQuota(ctx context.Context, call *handwritten.Call, session string) error {
	env := call.Platform.Env
	entry, known := readQuotas(env)[session]
	if !known || len(entry.Said.Limits) == 0 || env.Mode() != platform.WorkspaceToken {
		return nil
	}
	body := struct {
		SessionID string `json:"sessionId"`
		quotaReport
	}{session, entry.Said.aged(time.Now().UnixMilli())}
	_, err := answer.Call(ctx, call.Platform, platform.Request{App: "workspaces", Method: http.MethodPost,
		Path: "/workspaces/api/agents/me/quota", Timeout: quotaAnswer}, body)
	if err != nil {
		_ = changeQuotas(env, true, func(all map[string]quotaEntry) bool {
			now, known := all[session]
			if !known || now.SentAt != entry.SentAt {
				return false // a later report is on its way
			}
			now.Sent = nil
			all[session] = now
			return true
		})
	}
	return nil
}

func readQuotas(env platform.Env) map[string]quotaEntry {
	all := map[string]quotaEntry{}
	if raw, _, err := read(env, quotaFile); err == nil {
		_ = json.Unmarshal(raw, &all)
	}
	if all == nil {
		all = map[string]quotaEntry{}
	}
	return all
}

// changeQuotas changes the cache, one process at a time, when change says so.
// Without wait it leaves a cache that another one holds: the next line tries.
func changeQuotas(env platform.Env, wait bool, change func(map[string]quotaEntry) bool) error {
	dir, err := folder(env)
	if err != nil {
		return err
	}
	take := private.TryAcquire
	if wait {
		take = private.Acquire
	}
	lock, err := take(filepath.Join(dir, quotaLock))
	if err != nil {
		return err
	}
	if lock == nil {
		return errHeld
	}
	defer lock.Release()
	all := readQuotas(env)
	if !change(all) {
		return nil
	}
	oldest := time.Now().Add(-quotaKept).UnixMilli()
	for session, entry := range all {
		if entry.SeenAt < oldest {
			delete(all, session)
		}
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return private.Cache(filepath.Join(dir, quotaFile), raw)
}
