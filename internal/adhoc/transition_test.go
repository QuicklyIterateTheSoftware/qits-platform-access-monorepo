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
	b.cloud.agents["id-1"] = &placed{
		ID: "id-1", Name: "adhoc-fox", Project: "qits", Harness: "CLAUDE",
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

	// Start transition to AGY with reason (text output).
	out, err := run(map[string]any{"agent": "adhoc-fox", "harness": "agy", "reason": "Switching provider"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Transitioning adhoc-fox to AGY (HANDOVER).") {
		t.Errorf("unexpected text output: %q", out)
	}
	if tr := b.cloud.agents["id-1"].Transition; tr == nil || tr.TargetHarness != "AGY" || tr.Reason != "Switching provider" || tr.Status != "HANDOVER" {
		t.Fatalf("unexpected transition state: %+v", tr)
	}

	// Starting again while in HANDOVER returns 409.
	_, err = run(map[string]any{"agent": "adhoc-fox", "harness": "AGY"}, false)
	var refused *failure.Error
	if !errors.As(err, &refused) || refused.Status != 409 {
		t.Fatalf("expected 409 refusal, got %v", err)
	}

	// --cancel with --harness or --reason is a usage error (exit 2).
	_, err = run(map[string]any{"agent": "adhoc-fox", "cancel": true, "harness": "AGY"}, false)
	if !errors.As(err, &refused) || refused.Exit != 2 {
		t.Fatalf("expected usage error (exit 2), got %v", err)
	}
	_, err = run(map[string]any{"agent": "adhoc-fox", "cancel": true, "reason": "oops"}, false)
	if !errors.As(err, &refused) || refused.Exit != 2 {
		t.Fatalf("expected usage error (exit 2), got %v", err)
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

	// Same harness is refused (409).
	_, err = run(map[string]any{"agent": "adhoc-fox", "harness": "CLAUDE"}, false)
	if !errors.As(err, &refused) || refused.Status != 409 {
		t.Fatalf("expected 409 same harness, got %v", err)
	}

	// Handover-only decommission (no --harness).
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
	_, err = run(map[string]any{"agent": "no-such-agent", "harness": "AGY"}, false)
	if !errors.As(err, &refused) || refused.Status != 404 {
		t.Fatalf("expected 404, got %v", err)
	}
}

func TestAgentsAdhocListWithTransitions(t *testing.T) {
	b := newBench(t, nobody)
	now := time.Now().UTC()
	b.cloud.agents["id-1"] = &placed{
		ID: "id-1", Name: "adhoc-handover", Project: "qits", Harness: "CLAUDE",
		Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-10 * time.Minute),
		Transition: &agentTransition{
			Status:        "HANDOVER",
			TargetHarness: "AGY",
			RequestedAt:   now.Add(-2 * time.Minute),
			RequestedBy:   "person",
			Reason:        "quota",
		},
	}
	b.cloud.agents["id-2"] = &placed{
		ID: "id-2", Name: "adhoc-done", Project: "qits", Harness: "CLAUDE",
		Workspace: "ws-7", Host: "laptop", Running: false, Created: now.Add(-20 * time.Minute),
		Transition: &agentTransition{
			Status:             "COMPLETED",
			TargetHarness:      "AGY",
			RequestedAt:        now.Add(-15 * time.Minute),
			Handover:           "Branch pushed, tests green.",
			HandoverAt:         now.Add(-12 * time.Minute),
			ReplacementAgentID: "id-replacement-99",
			CompletedAt:        now.Add(-11 * time.Minute),
		},
	}
	b.cloud.agents["id-3"] = &placed{
		ID: "id-3", Name: "adhoc-failed", Project: "qits", Harness: "AGY",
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

	// JSON output includes transition details.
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
				Handover           string `json:"handover"`
				ReplacementAgentID string `json:"replacementAgentId"`
				FailureReason      string `json:"failureReason"`
				Automatic          bool   `json:"automatic"`
			} `json:"transition"`
		} `json:"agents"`
	}
	if err := json.Unmarshal(out.Bytes(), &said); err != nil || len(said.Agents) != 3 {
		t.Fatalf("unexpected json: %v\n%s", err, out.String())
	}
	if said.Agents[0].Transition == nil || said.Agents[0].Transition.Status != "HANDOVER" || said.Agents[0].Transition.TargetHarness != "AGY" {
		t.Errorf("unexpected agent 0 transition: %+v", said.Agents[0].Transition)
	}
	if said.Agents[1].Transition == nil || said.Agents[1].Transition.ReplacementAgentID != "id-replacement-99" || said.Agents[1].Transition.Handover != "Branch pushed, tests green." {
		t.Errorf("unexpected agent 1 transition: %+v", said.Agents[1].Transition)
	}
	if said.Agents[2].Transition == nil || said.Agents[2].Transition.FailureReason != "no capacity" || !said.Agents[2].Transition.Automatic {
		t.Errorf("unexpected agent 2 transition: %+v", said.Agents[2].Transition)
	}
}
