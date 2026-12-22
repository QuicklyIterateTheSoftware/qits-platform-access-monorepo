package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func TestRun(t *testing.T) {
	spec := func(command string) string {
		return `{"openapi":"3.1.0","info":{"version":"1"},"paths":{"/a":{"get":{
			"parameters":[{"name":"project","in":"query","schema":{"type":"string"}}],
			"x-qits-action":[{"command":"` + command + `","summary":"s","args":{"project":{"completes":"projects list"}}},
			{"command":"shared x","summary":"s","args":{"project":{"completes":"nope"}}},{"command":"BAD"}]}}}}`
	}
	answers := map[string]string{
		"/dns/api/records": `[{"name":"b.qits","exposure":"private","application":"b"},{"name":"a.qits","exposure":"private","application":"a"},{"name":"mcp.qits","exposure":"private","application":"m"}]`,
		"/a/q/openapi":     spec("a x"), "/b/q/openapi": spec("b x"),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answers[r.URL.Path] == "" {
			w.WriteHeader(404)
		}
		fmt.Fprint(w, answers[r.URL.Path])
	}))
	defer server.Close()
	services := &platform.Platform{Env: platform.Env{"QITS_TOKEN": "x"}}
	for _, app := range []string{"dns", "a", "b", "mcp"} {
		services.Env[platform.Variable(app)] = server.URL
	}
	dir := t.TempDir()
	file, list := filepath.Join(dir, "commands.json"), filepath.Join(dir, "commands.md")
	os.WriteFile(list, []byte("| Command |\n| `projects list` | x |\n"), 0o600)
	// b had the shared command first.
	os.WriteFile(file, []byte(`{"format":2,"services":[{"service":"b","commands":[{"command":"shared x"}]}]}`), 0o600)
	if err := run(context.Background(), services, file, list); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(file)
	text := string(first)
	if strings.Count(text, "shared x") != 1 || strings.Index(text, "shared x") < strings.Index(text, `"service": "b"`) ||
		strings.Count(text, `"completes": "projects list"`) != 2 || strings.Contains(text, "nope") || strings.Contains(text, "mcp") {
		t.Error(text)
	}
	// Nothing changed, so the file does not either.
	if err := run(context.Background(), services, file, list); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(file); string(again) != text {
		t.Error("the file changed")
	}
	// One service without an answer: nothing is written.
	answers["/a/q/openapi"] = "<html>"
	if err := run(context.Background(), services, file, list); err == nil || !strings.HasPrefix(err.Error(), "a: ") {
		t.Error(err)
	}
	if again, _ := os.ReadFile(file); string(again) != text {
		t.Error("the file changed")
	}
}
