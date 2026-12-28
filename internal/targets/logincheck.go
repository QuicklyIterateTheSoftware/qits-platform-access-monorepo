package targets

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// What came of one target's check.
const (
	checked  = "CHECKED"
	noAnswer = "NO_ANSWER"
	skipped  = "SKIPPED"
)

// check is the login check of one target, which is as it was last read.
type check struct {
	target         *answer.Value
	result, detail string
}

func runLoginCheck(ctx context.Context, call *handwritten.Call) error {
	limit, err := timeout(call)
	if err != nil {
		return err
	}
	given, all := call.Text("target"), "/system/api/targets"
	read := func() ([]*answer.Value, error) {
		if given == "" {
			v, err := answer.Get(ctx, call.Platform, app, all)
			return v.Items(""), err
		}
		v, err := answer.Get(ctx, call.Platform, app, answer.Path(all+"/{}", given))
		return []*answer.Value{v}, err
	}
	targets, err := read()
	if err != nil {
		return err
	}
	var checks []*check
	waiting := map[string]*check{}
	for _, t := range targets {
		c := &check{target: t, result: skipped, detail: notViable(t)}
		checks = append(checks, c)
		if given == "" && c.detail != "" {
			continue
		}
		_, err := answer.Call(ctx, call.Platform, platform.Request{App: app, Method: http.MethodPost,
			Path: answer.Path(all+"/{}/login-check", t.Text("id"))}, nil)
		var refused *failure.Error
		switch {
		case err == nil:
			c.result, c.detail = noAnswer, "no answer within "+call.Text("timeout")
			waiting[t.Text("id")] = c
		case given != "" || !errors.As(err, &refused) || refused.Exit == failure.Usage || refused.Status == http.StatusForbidden:
			return err // the same for every target
		case refused.Status == http.StatusConflict:
			c.detail = "disconnected"
		default:
			c.result, c.detail = noAnswer, safetext.Line(refused.Message)
		}
	}
	away := outage{call: call}
	for deadline := operation.Now(call).Add(limit); len(waiting) > 0 && operation.Now(call).Before(deadline); {
		if err := sleep(ctx, poll); err != nil {
			return err
		}
		targets, err := read()
		if err := away.polled(ctx, err); err != nil {
			return err
		}
		if err != nil {
			continue
		}
		for _, t := range targets {
			// The time is the runner's own, so it is only compared with its earlier one.
			c := waiting[t.Text("id")]
			if c == nil || t.Text("login.checkedAt") == c.target.Text("login.checkedAt") {
				continue
			}
			delete(waiting, t.Text("id"))
			c.target, c.result, c.detail = t, checked, ""
			// The service keeps the last login for a while when a probe could not read it.
			if t.Text("login.unansweredSince") != "" || t.Text("login.claude") == "UNKNOWN" {
				c.result, c.detail = noAnswer, "the runner could not read the login"
			}
		}
	}
	if away.last != nil {
		for _, c := range waiting {
			c.detail = "qits-system could not be read; " + c.detail
		}
	}
	return printChecks(call, checks, away.last)
}

// notViable is why a target is not checked without --target, or "". It follows
// targetNeedsLogin of qits-system.
func notViable(t *answer.Value) string {
	total, workspaces, desks := t.Int("slotsTotal"), t.Int("reservations.workspace"), t.Int("reservations.desk")
	runs := func(kind string, reservedForOther int64) bool {
		return total > 0 && t.Text("maximums."+kind) != "0" && (workspaces+desks > total || reservedForOther < total)
	}
	switch {
	case !t.True("registered"):
		return "not registered"
	case !runs("workspace", desks) && !runs("desk", workspaces):
		return "release-only: no slot for a workspace or a desk"
	case t.Text("connectionState") == "DISCONNECTED":
		return "disconnected"
	}
	return ""
}

func checkHarnesses(checks []*check) []string {
	var seen []string
	add := func(h string) {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			return
		}
		for _, existing := range seen {
			if existing == h {
				return
			}
		}
		seen = append(seen, h)
	}
	for _, c := range checks {
		for _, entry := range c.target.Items("harnessLogins") {
			add(entry.Text("harness"))
		}
	}
	if len(seen) == 0 {
		return []string{"claude", "kimi", "agy"}
	}
	return seen
}

func harnessState(t *answer.Value, harness string) string {
	for _, entry := range t.Items("harnessLogins") {
		if strings.EqualFold(entry.Text("harness"), harness) {
			if st := entry.Text("state"); st != "" {
				return st
			}
		}
	}
	return t.Cell("login." + harness)
}

// printChecks takes the error of the last poll, nil when it was answered.
func printChecks(call *handwritten.Call, checks []*check, last error) error {
	harnesses := checkHarnesses(checks)
	var items []*answer.Value
	var rows [][]string
	var signIns, without []string
	for _, c := range checks {
		name, item := c.target.Cell("name"), &answer.Value{}
		item.Set("id", c.target.Text("id"))
		item.Set("name", c.target.Text("name"))
		item.Set("result", c.result)
		item.Set("detail", c.detail)
		item.Set("login", nil)
		row := make([]string, 0, len(harnesses)+4)
		row = append(row, name)
		switch c.result {
		case checked:
			item.Set("login", c.target.At("login"))
			for _, h := range harnesses {
				st := harnessState(c.target, h)
				row = append(row, st)
				if st == "ABSENT" {
					signIns = append(signIns, fmt.Sprintf("  qits targets sign-in --target %s --harness %s", name, h))
				}
			}
			row = append(row, c.target.Cell("login.checkedAt"), strings.ToLower(strings.ReplaceAll(c.result, "_", " ")))
		default:
			for range harnesses {
				row = append(row, "-")
			}
			row = append(row, "-", strings.ToLower(strings.ReplaceAll(c.result, "_", " ")))
			if c.result == noAnswer {
				without = append(without, name)
			}
		}
		items, rows = append(items, item), append(rows, append(row, answer.Dash(c.detail)))
	}
	headers := make([]string, 0, len(harnesses)+4)
	headers = append(headers, "NAME")
	for _, h := range harnesses {
		headers = append(headers, strings.ToUpper(h))
	}
	headers = append(headers, "CHECKED AT", "RESULT", "DETAIL")
	_ = call.Print(answer.List(items), func() {
		call.Table(headers, rows)
		if len(signIns) > 0 {
			call.Printf("\nNot signed in:\n%s\n", strings.Join(signIns, "\n"))
		}
	})
	if len(without) > 0 && last != nil {
		return failure.Failedf("No new login state of %s. The last error:\n%v", strings.Join(without, ", "), last)
	}
	if len(without) > 0 {
		return failure.Failedf("No new login state of %s.", strings.Join(without, ", "))
	}
	return nil
}
