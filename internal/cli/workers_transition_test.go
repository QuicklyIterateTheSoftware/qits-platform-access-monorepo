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
	respBody := `{"id":"w-1","name":"worker-1","harness":"CLAUDE","state":"ENDING","transitionTarget":"AGY","transitionStatus":"ENDING","openItems":[]}`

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

	// Happy path with --reason and -o json.
	code, out, errs := run("workers", "transition", "--worker", "w-1", "--harness", "AGY", "--reason", "Weekly quota", "-o", "json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errs)
	}
	if gotMethod != http.MethodPost || gotPath != "/projects/api/workers/w-1/transition" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if gotBody["harness"] != "AGY" || gotBody["reason"] != "Weekly quota" {
		t.Fatalf("unexpected request body: %#v", gotBody)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("invalid json output %q: %v", out, err)
	}
	if parsed["transitionTarget"] != "AGY" || parsed["transitionStatus"] != "ENDING" {
		t.Errorf("unexpected response json: %#v", parsed)
	}

	// 409 error response.
	status = http.StatusConflict
	respBody = `{"code":"SAME_HARNESS","message":"worker already runs AGY"}`
	code, _, errs = run("workers", "transition", "--worker", "w-1", "--harness", "AGY")
	if code != 1 || !strings.Contains(errs, "worker already runs AGY") {
		t.Fatalf("expected exit 1 with error message, got code=%d stderr=%q", code, errs)
	}

	// Missing required flag -> usage error (exit 2).
	code, _, _ = run("workers", "transition", "--worker", "w-1")
	if code != 2 {
		t.Fatalf("expected exit 2 for missing --harness, got %d", code)
	}
}
