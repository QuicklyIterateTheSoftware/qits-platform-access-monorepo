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
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func parse(t *testing.T, raw []byte) index.Index {
	t.Helper()
	idx, err := index.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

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
	os.WriteFile(file, []byte(`{"format":3,"services":[{"service":"b","commands":[{"command":"shared x"}]}]}`), 0o600)
	if err := run(context.Background(), services, file, list); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(file)
	text := string(first)
	if strings.Count(text, "shared x") != 1 || strings.Index(text, "shared x") < strings.Index(text, `"service": "b"`) ||
		strings.Count(text, `"completes": "projects list"`) != 2 || strings.Contains(text, "nope") || strings.Contains(text, "mcp") {
		t.Error(text)
	}
	made := parse(t, first)
	if time.Since(made.MadeAt) > time.Minute || made.MadeAt.Nanosecond() != 0 || len(made.Services) != 2 {
		t.Error(made.MadeAt, len(made.Services))
	}
	for _, part := range made.Services {
		if !part.MadeAt.Equal(made.MadeAt) {
			t.Error(part.Service, part.MadeAt)
		}
	}
	// Only the dates would change, so nothing is written.
	old := "2026-01-02T03:04:05Z"
	text = strings.ReplaceAll(text, made.MadeAt.Format(time.RFC3339), old)
	os.WriteFile(file, []byte(text), 0o600)
	if err := run(context.Background(), services, file, list); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(file); string(again) != text {
		t.Error("the file changed")
	}
	// One spec changed: each part gets the new date.
	answers["/b/q/openapi"] = spec("b y")
	if err := run(context.Background(), services, file, list); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(file)
	text = string(second)
	if strings.Contains(text, old) || strings.Count(text, `"madeAt"`) != 3 || !strings.Contains(text, "b y") {
		t.Error(text)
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

// Such as a database: it has a name too, but speaks no HTTP.
func TestAServiceThatCannotBeReached(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dns/api/records" {
			fmt.Fprint(w, `[{"name":"a.qits","exposure":"private","application":"a"},{"name":"store.qits","exposure":"private","application":"p"}]`)
			return
		}
		fmt.Fprint(w, `{"openapi":"3.1.0","info":{"version":"1"},"paths":{"/a":{"get":{"x-qits-action":[{"command":"a x","summary":"s"}]}}}}`)
	}))
	defer server.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	services := &platform.Platform{Env: platform.Env{"QITS_TOKEN": "x",
		platform.Variable("dns"): server.URL, platform.Variable("a"): server.URL, platform.Variable("store"): gone.URL}}
	dir := t.TempDir()
	file, list := filepath.Join(dir, "commands.json"), filepath.Join(dir, "commands.md")
	os.WriteFile(list, nil, 0o600)
	os.WriteFile(file, []byte(`{"format":3,"services":[]}`), 0o600)
	if err := run(context.Background(), services, file, list); err != nil {
		t.Fatal(err)
	}
	if made, _ := os.ReadFile(file); !strings.Contains(string(made), "a x") || strings.Contains(string(made), "store") {
		t.Error(string(made))
	}
	// One that has commands is only away for now: they stay.
	had := `{"format":3,"services":[{"service":"store","commands":[{"command":"p x"}]}]}`
	os.WriteFile(file, []byte(had), 0o600)
	if err := run(context.Background(), services, file, list); err == nil || !strings.Contains(err.Error(), "store") {
		t.Error(err)
	}
	if kept, _ := os.ReadFile(file); string(kept) != had {
		t.Error("the file changed")
	}
}
