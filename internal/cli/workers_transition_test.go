package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func TestWorkersTransitionCommand(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}

	var gotMethod, gotPath string
	var gotBody map[string]any
	status := http.StatusOK
	respBody := `{"id":"w-1","name":"worker-1","harness":"CLAUDE","state":"ENDING","transitionTarget":"AGY","transitionTargetId":"harness:AGY","transitionTargetLabel":"Antigravity","transitionTargetKind":"HARNESS","transitionStatus":"ENDING","openItems":[]}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(respBody))
	}))
	defer server.Close()

	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		env := platform.Env{
			"QITS_TOKEN":        "tok-" + "test",
			"QITS_PROJECTS_URL": server.URL,
		}
		p := &platform.Platform{Env: env, Err: &errs}
		app := &App{
			In: strings.NewReader(""), Out: &out, Err: &errs,
			Platform: p, Store: &index.Store{Platform: p, Shipped: shipped, Dir: t.TempDir()},
		}
		code := app.Run(t.Context(), args)
		return code, out.String(), errs.String()
	}

	// Preferred --target with --reason and -o json.
	code, out, errs := run("workers", "transition", "--worker", "w-1", "--target", "harness:AGY", "--reason", "Weekly quota", "-o", "json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errs)
	}
	if gotMethod != http.MethodPost || gotPath != "/projects/api/workers/w-1/transition" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if gotBody["target"] != "harness:AGY" || gotBody["reason"] != "Weekly quota" {
		t.Fatalf("unexpected request body: %#v", gotBody)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("invalid json output %q: %v", out, err)
	}
	if parsed["transitionTargetLabel"] != "Antigravity" || parsed["transitionStatus"] != "ENDING" {
		t.Errorf("unexpected response json: %#v", parsed)
	}

	// Deprecated --harness still works.
	code, _, errs = run("workers", "transition", "--worker", "w-1", "--harness", "AGY", "-o", "json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errs)
	}
	if gotBody["harness"] != "AGY" {
		t.Fatalf("expected harness=AGY in body, got %#v", gotBody)
	}

	// 409 error response.
	status = http.StatusConflict
	respBody = `{"code":"SAME_HARNESS","message":"worker already runs AGY"}`
	code, _, errs = run("workers", "transition", "--worker", "w-1", "--target", "harness:AGY")
	if code != 1 || !strings.Contains(errs, "worker already runs AGY") {
		t.Fatalf("expected exit 1 with error message, got code=%d stderr=%q", code, errs)
	}

	// Missing both --target and --harness -> usage error (exit 2).
	code, _, _ = run("workers", "transition", "--worker", "w-1")
	if code != 2 {
		t.Fatalf("expected exit 2 for missing --target/--harness, got %d", code)
	}

	// Supplying both --target and --harness -> usage error (exit 2).
	code, _, _ = run("workers", "transition", "--worker", "w-1", "--target", "harness:AGY", "--harness", "AGY")
	if code != 2 {
		t.Fatalf("expected exit 2 for conflicting --target and --harness, got %d", code)
	}
}

func TestAgentsTransitionCommands(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}

	var gotMethod, gotPath string
	var gotBody map[string]any
	status := http.StatusOK
	respBody := `{}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(respBody))
	}))
	defer server.Close()

	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		env := platform.Env{
			"QITS_TOKEN":          "tok-" + "test",
			"QITS_WORKSPACES_URL": server.URL,
		}
		p := &platform.Platform{Env: env, Err: &errs}
		app := &App{
			In: strings.NewReader(""), Out: &out, Err: &errs,
			Platform: p, Store: &index.Store{Platform: p, Shipped: shipped, Dir: t.TempDir()},
		}
		code := app.Run(t.Context(), args)
		return code, out.String(), errs.String()
	}

	const agentID = "00000000-0000-4000-8000-0000000000a1"

	// 1. agents transition-targets (table + JSON + empty).
	respBody = `{"targets":[{"id":"harness:AGY","label":"Antigravity","kind":"HARNESS","description":"Switch coding-agent harness to Antigravity"},{"id":"bearer:ADMIN","label":"Admin","kind":"BEARER","description":"Switch bearer permissions to Admin"}]}`
	code, out, errs := run("agents", "transition-targets", "--agent", agentID)
	if code != 0 {
		t.Fatalf("transition-targets exit %d, stderr: %s", code, errs)
	}
	if gotMethod != http.MethodGet || gotPath != "/workspaces/api/agents/"+agentID+"/transition/targets" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	for _, want := range []string{"ID", "LABEL", "KIND", "DESCRIPTION", "harness:AGY", "Antigravity", "bearer:ADMIN", "Admin"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in transition-targets table:\n%s", want, out)
		}
	}

	code, out, errs = run("agents", "transition-targets", "--agent", agentID, "-o", "json")
	if code != 0 {
		t.Fatalf("transition-targets json exit %d, stderr: %s", code, errs)
	}
	var listed struct {
		Targets []map[string]any `json:"targets"`
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil || len(listed.Targets) != 2 {
		t.Fatalf("unexpected json: %v\n%s", err, out)
	}

	respBody = `{"targets":[]}`
	code, out, errs = run("agents", "transition-targets", "--agent", agentID)
	if code != 0 || out != "" || !strings.Contains(errs, "Nothing to show.") {
		t.Fatalf("expected empty table note, got code=%d out=%q err=%q", code, out, errs)
	}

	// 2. agents transition (POST unified endpoint).
	respBody = `{"agentId":"` + agentID + `","name":"refiner","harness":"CLAUDE","runState":"RUNNING","transition":{"status":"HANDOVER","targetId":"harness:AGY","targetLabel":"Antigravity","targetKind":"HARNESS","automatic":false}}`
	code, out, errs = run("agents", "transition", "--agent", agentID, "--target", "harness:AGY", "--reason", "Switch refiner")
	if code != 0 {
		t.Fatalf("agents transition exit %d, stderr: %s", code, errs)
	}
	if gotMethod != http.MethodPost || gotPath != "/workspaces/api/agents/"+agentID+"/transition" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if gotBody["target"] != "harness:AGY" || gotBody["reason"] != "Switch refiner" {
		t.Fatalf("unexpected body: %#v", gotBody)
	}
	if !strings.Contains(out, "transition.targetId  harness:AGY") {
		t.Errorf("unexpected agents transition output:\n%s", out)
	}

	// 3. agents transition-cancel (DELETE unified endpoint).
	respBody = `{"agentId":"` + agentID + `","name":"refiner","harness":"CLAUDE","runState":"RUNNING","transition":{"status":"CANCELLED","automatic":false}}`
	code, out, errs = run("agents", "transition-cancel", "--agent", agentID)
	if code != 0 {
		t.Fatalf("agents transition-cancel exit %d, stderr: %s", code, errs)
	}
	if gotMethod != http.MethodDelete || gotPath != "/workspaces/api/agents/"+agentID+"/transition" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if !strings.Contains(out, "transition.status  CANCELLED") {
		t.Errorf("unexpected agents transition-cancel output:\n%s", out)
	}
}
