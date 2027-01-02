package adhoc

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

func TestAgentsAdhocTransition(t *testing.T) {
	b := newBench(t, nobody)
	now := time.Now().UTC()
	b.cloud.harnesses = []map[string]any{
		{"harness": "CLAUDE", "displayName": "Claude Code"},
		{"harness": "AGY", "displayName": "Antigravity"},
	}
	b.cloud.agents["id-1"] = &placed{
		ID: "id-1", Name: "adhoc-fox", Project: "qits", Harness: "CLAUDE",
		Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-time.Hour),
	}
	b.cloud.agents["id-admin"] = &placed{
		ID: "id-admin", Name: "adhoc-boss", Project: "qits", Harness: "CLAUDE", Admin: true,
		Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-time.Hour),
	}

	run := func(args map[string]any, asJSON bool) (string, error) {
		t.Helper()
		var out bytes.Buffer
		b.call.Out = &out
		b.line(args)
		b.call.Line.JSON = asJSON
		err := transitionAgent(t.Context(), b.call)
		return out.String(), err
	}

	// --list-targets (table output).
	out, err := run(map[string]any{"agent": "adhoc-fox", "list-targets": true}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ID", "LABEL", "KIND", "DESCRIPTION", "harness:AGY", "Antigravity", "HARNESS", "bearer:ADMIN", "Admin", "BEARER"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in --list-targets table:\n%s", want, out)
		}
	}

	// --list-targets (-o json outputs raw backend JSON).
	out, err = run(map[string]any{"agent": "adhoc-fox", "list-targets": true}, true)
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Targets []struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Kind        string `json:"kind"`
			Description string `json:"description"`
		} `json:"targets"`
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil || len(listed.Targets) != 2 {
		t.Fatalf("unexpected --list-targets json: %v\n%s", err, out)
	}
	if listed.Targets[0].ID != "harness:AGY" || listed.Targets[1].ID != "bearer:ADMIN" {
		t.Errorf("unexpected target order: %+v", listed.Targets)
	}

	// --list-targets when empty prints friendly message.
	b.cloud.do(func() {
		b.cloud.onTargets = func(*placed) ([]map[string]any, int, string) { return []map[string]any{}, 200, "" }
	})
	out, err = run(map[string]any{"agent": "adhoc-fox", "list-targets": true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "No transition targets available.") {
		t.Errorf("unexpected empty --list-targets output: %q", out)
	}
	b.cloud.do(func() { b.cloud.onTargets = nil })

	// Start transition via --target harness:AGY with reason (text output uses targetLabel without uppercasing).
	out, err = run(map[string]any{"agent": "adhoc-fox", "target": "harness:AGY", "reason": "Switching provider"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Transitioning adhoc-fox to Antigravity (HANDOVER).") {
		t.Errorf("unexpected text output: %q", out)
	}
	if tr := b.cloud.agents["id-1"].Transition; tr == nil || tr.TargetID != "harness:AGY" || tr.TargetLabel != "Antigravity" || tr.TargetHarness != "AGY" || tr.Reason != "Switching provider" || tr.Status != "HANDOVER" {
		t.Fatalf("unexpected transition state: %+v", tr)
	}

	// Verify the unified /workspaces/api/agents/{id}/transition endpoint was called.
	b.cloud.do(func() {
		if !has(b.cloud.calls, "GET /workspaces/api/agents/id-1/transition/targets") {
			t.Errorf("expected unified targets GET call, got %v", b.cloud.calls)
		}
		if !has(b.cloud.calls, "POST /workspaces/api/agents/id-1/transition") {
			t.Errorf("expected unified transition POST call, got %v", b.cloud.calls)
		}
	})

	// Starting again while in HANDOVER returns 409.
	_, err = run(map[string]any{"agent": "adhoc-fox", "target": "harness:AGY"}, false)
	var refused *failure.Error
	if !errors.As(err, &refused) || refused.Status != 409 {
		t.Fatalf("expected 409 refusal, got %v", err)
	}

	// Conflicting flag combinations all fail with usage error (exit 2).
	for name, badArgs := range map[string]map[string]any{
		"cancel+target":        {"agent": "adhoc-fox", "cancel": true, "target": "harness:AGY"},
		"cancel+harness":       {"agent": "adhoc-fox", "cancel": true, "harness": "AGY"},
		"cancel+reason":        {"agent": "adhoc-fox", "cancel": true, "reason": "oops"},
		"cancel+list-targets":  {"agent": "adhoc-fox", "cancel": true, "list-targets": true},
		"list-targets+target":  {"agent": "adhoc-fox", "list-targets": true, "target": "harness:AGY"},
		"list-targets+harness": {"agent": "adhoc-fox", "list-targets": true, "harness": "AGY"},
		"list-targets+reason":  {"agent": "adhoc-fox", "list-targets": true, "reason": "oops"},
		"target+harness":       {"agent": "adhoc-fox", "target": "harness:AGY", "harness": "AGY"},
	} {
		_, err = run(badArgs, false)
		if !errors.As(err, &refused) || refused.Exit != 2 {
			t.Errorf("%s: expected usage error (exit 2), got %v", name, err)
		}
	}

	// Cancel in-progress transition (-o json).
	out, err = run(map[string]any{"agent": "adhoc-fox", "cancel": true}, true)
	if err != nil {
		t.Fatal(err)
	}
	var cancelled struct {
		Name       string `json:"name"`
		Transition struct {
			Status string `json:"status"`
		} `json:"transition"`
	}
	if err := json.Unmarshal([]byte(out), &cancelled); err != nil {
		t.Fatalf("invalid json %q: %v", out, err)
	}
	if cancelled.Name != "adhoc-fox" || cancelled.Transition.Status != "CANCELLED" {
		t.Errorf("unexpected cancel json: %+v", cancelled)
	}

	// Bearer transition to Admin (--target bearer:ADMIN).
	out, err = run(map[string]any{"agent": "adhoc-fox", "target": "bearer:ADMIN"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Transitioning adhoc-fox to Admin (HANDOVER).") {
		t.Errorf("unexpected bearer:ADMIN output: %q", out)
	}
	if tr := b.cloud.agents["id-1"].Transition; tr == nil || tr.TargetID != "bearer:ADMIN" || tr.TargetKind != "BEARER" || tr.TargetAdmin == nil || !*tr.TargetAdmin {
		t.Fatalf("unexpected bearer:ADMIN transition state: %+v", tr)
	}
	_, err = run(map[string]any{"agent": "adhoc-fox", "cancel": true}, false)
	if err != nil {
		t.Fatal(err)
	}

	// Bearer transition to Normal (--target bearer:NORMAL) on admin agent.
	out, err = run(map[string]any{"agent": "adhoc-boss", "target": "bearer:NORMAL"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Transitioning adhoc-boss to Normal (HANDOVER).") {
		t.Errorf("unexpected bearer:NORMAL output: %q", out)
	}
	if tr := b.cloud.agents["id-admin"].Transition; tr == nil || tr.TargetID != "bearer:NORMAL" || tr.TargetAdmin == nil || *tr.TargetAdmin {
		t.Fatalf("unexpected bearer:NORMAL transition state: %+v", tr)
	}

	// Same bearer is refused (409 ADHOC_SAME_BEARER).
	_, err = run(map[string]any{"agent": "adhoc-fox", "target": "bearer:NORMAL"}, false)
	if !errors.As(err, &refused) || refused.Status != 409 {
		t.Fatalf("expected 409 same bearer, got %v", err)
	}

	// Deprecated --harness alias maps to harness:<UPPER>.
	out, err = run(map[string]any{"agent": "adhoc-fox", "harness": "agy"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Transitioning adhoc-fox to Antigravity (HANDOVER).") {
		t.Errorf("unexpected deprecated --harness output: %q", out)
	}
	_, _ = run(map[string]any{"agent": "adhoc-fox", "cancel": true}, false)

	// Same harness is refused (409).
	_, err = run(map[string]any{"agent": "adhoc-fox", "harness": "CLAUDE"}, false)
	if !errors.As(err, &refused) || refused.Status != 409 {
		t.Fatalf("expected 409 same harness, got %v", err)
	}

	// Handover-only decommission (no --target or --harness).
	out, err = run(map[string]any{"agent": "adhoc-fox", "reason": "All quotas full"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Starting handover-only decommission for adhoc-fox (HANDOVER).") {
		t.Errorf("unexpected handover-only output: %q", out)
	}

	// Cancel again (text output).
	out, err = run(map[string]any{"agent": "adhoc-fox", "cancel": true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Transition cancelled for adhoc-fox.") {
		t.Errorf("unexpected cancel text output: %q", out)
	}

	// Unknown agent returns 404.
	_, err = run(map[string]any{"agent": "no-such-agent", "target": "harness:AGY"}, false)
	if !errors.As(err, &refused) || refused.Status != 404 {
		t.Fatalf("expected 404, got %v", err)
	}
}

func TestAgentsAdhocListWithTransitions(t *testing.T) {
	b := newBench(t, nobody)
	now := time.Now().UTC()
	falseVal := false
	trueVal := true
	b.cloud.agents["id-1"] = &placed{
		ID: "id-1", Name: "adhoc-handover", Project: "qits", Harness: "CLAUDE",
		Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-10 * time.Minute),
		Transition: &agentTransition{
			Status:        "HANDOVER",
			TargetHarness: "AGY",
			TargetID:      "harness:AGY",
			TargetLabel:   "Antigravity",
			TargetKind:    "HARNESS",
			TargetAdmin:   &falseVal,
			RequestedAt:   now.Add(-2 * time.Minute),
			RequestedBy:   "person",
			Reason:        "quota",
		},
	}
	b.cloud.agents["id-2"] = &placed{
		ID: "id-2", Name: "adhoc-bearer", Project: "qits", Harness: "CLAUDE", Admin: true,
		Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-15 * time.Minute),
		Transition: &agentTransition{
			Status:        "REPLACING",
			TargetHarness: "CLAUDE",
			TargetID:      "bearer:NORMAL",
			TargetLabel:   "Normal",
			TargetKind:    "BEARER",
			TargetAdmin:   &falseVal,
			RequestedAt:   now.Add(-5 * time.Minute),
		},
	}
	b.cloud.agents["id-3"] = &placed{
		ID: "id-3", Name: "adhoc-legacy", Project: "qits", Harness: "CLAUDE",
		Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-18 * time.Minute),
		Transition: &agentTransition{
			Status:        "HANDOVER",
			TargetHarness: "AGY",
			RequestedAt:   now.Add(-6 * time.Minute),
		},
	}
	b.cloud.agents["id-4"] = &placed{
		ID: "id-4", Name: "adhoc-done", Project: "qits", Harness: "CLAUDE",
		Workspace: "ws-7", Host: "laptop", Running: false, Created: now.Add(-20 * time.Minute),
		Transition: &agentTransition{
			Status:             "COMPLETED",
			TargetHarness:      "AGY",
			TargetID:           "bearer:ADMIN",
			TargetLabel:        "Admin",
			TargetKind:         "BEARER",
			TargetAdmin:        &trueVal,
			RequestedAt:        now.Add(-15 * time.Minute),
			Handover:           "Branch pushed, tests green.",
			HandoverAt:         now.Add(-12 * time.Minute),
			ReplacementAgentID: "id-replacement-99",
			CompletedAt:        now.Add(-11 * time.Minute),
		},
	}
	b.cloud.agents["id-5"] = &placed{
		ID: "id-5", Name: "adhoc-failed", Project: "qits", Harness: "AGY",
		Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-30 * time.Minute),
		Transition: &agentTransition{
			Status:        "FAILED",
			TargetHarness: "CLAUDE",
			RequestedAt:   now.Add(-25 * time.Minute),
			FailureReason: "no capacity",
			Automatic:     true,
		},
	}

	var out, errs bytes.Buffer
	b.call.Out, b.call.Err = &out, &errs
	b.line(map[string]any{})
	if err := listAgents(t.Context(), b.call); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"transitioning to Antigravity (handover)",
		"replacing with Normal",
		"transitioning to AGY (handover)",
		"transitioned -> id-replacement-99",
		"transition failed",
		"adhoc-done replacement agent: id-replacement-99",
		"adhoc-done handover:",
		"Branch pushed, tests green.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if !strings.Contains(errs.String(), "adhoc-failed transition failed: no capacity") {
		t.Errorf("missing failure warning in stderr:\n%s", errs.String())
	}

	// JSON output includes targetId, targetLabel, targetKind, and explicit targetAdmin (including false).
	out.Reset()
	b.call.Line.JSON = true
	if err := listAgents(t.Context(), b.call); err != nil {
		t.Fatal(err)
	}
	var said struct {
		Agents []struct {
			Name       string `json:"name"`
			Transition *struct {
				Status             string `json:"status"`
				TargetHarness      string `json:"targetHarness"`
				TargetID           string `json:"targetId"`
				TargetLabel        string `json:"targetLabel"`
				TargetKind         string `json:"targetKind"`
				TargetAdmin        *bool  `json:"targetAdmin"`
				Handover           string `json:"handover"`
				ReplacementAgentID string `json:"replacementAgentId"`
				FailureReason      string `json:"failureReason"`
				Automatic          bool   `json:"automatic"`
			} `json:"transition"`
		} `json:"agents"`
	}
	if err := json.Unmarshal(out.Bytes(), &said); err != nil || len(said.Agents) != 5 {
		t.Fatalf("unexpected json: %v\n%s", err, out.String())
	}
	if tr := said.Agents[0].Transition; tr == nil || tr.Status != "HANDOVER" || tr.TargetID != "harness:AGY" || tr.TargetLabel != "Antigravity" || tr.TargetKind != "HARNESS" || tr.TargetAdmin == nil || *tr.TargetAdmin {
		t.Errorf("unexpected agent 0 transition: %+v", tr)
	}
	if tr := said.Agents[1].Transition; tr == nil || tr.Status != "REPLACING" || tr.TargetID != "bearer:NORMAL" || tr.TargetLabel != "Normal" || tr.TargetKind != "BEARER" || tr.TargetAdmin == nil || *tr.TargetAdmin {
		t.Errorf("unexpected agent 1 transition (explicit false targetAdmin): %+v", tr)
	}
	if tr := said.Agents[2].Transition; tr == nil || tr.TargetHarness != "AGY" || tr.TargetID != "" || tr.TargetAdmin != nil {
		t.Errorf("unexpected legacy agent 2 transition: %+v", tr)
	}
	if tr := said.Agents[3].Transition; tr == nil || tr.ReplacementAgentID != "id-replacement-99" || tr.TargetAdmin == nil || !*tr.TargetAdmin || tr.Handover != "Branch pushed, tests green." {
		t.Errorf("unexpected agent 3 transition: %+v", tr)
	}
	if tr := said.Agents[4].Transition; tr == nil || tr.FailureReason != "no capacity" || !tr.Automatic {
		t.Errorf("unexpected agent 4 transition: %+v", tr)
	}
}
