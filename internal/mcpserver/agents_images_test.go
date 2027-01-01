package mcpserver

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/agents"
)

func TestAgentsImagesMCPTools(t *testing.T) {
	const (
		agentUUID = "00000000-0000-4000-8000-0000000000a1"
		imageID   = "019c0000-0000-7000-8000-000000000001.png"
	)
	w := newWorld(t, agents.Commands...)
	w.server.env["QITS_WORKSPACES_URL"] = w.server.env["QITS_PROJECTS_URL"]
	w.answer = func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/workspaces/agent/"+agentUUID+"/images":
			fmt.Fprint(rw, `{"images":[{"id":"`+imageID+`","filename":"`+imageID+`","contentType":"image/png","size":100,"createdAt":"2026-12-31T19:30:00Z","path":"/var/tmp/qits-agent-images/`+agentUUID+`/`+imageID+`"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/workspaces/agent/"+agentUUID+"/images/"+imageID+"/pitches":
			rw.WriteHeader(http.StatusCreated)
			fmt.Fprint(rw, `{"version":1,"hasHtml":true,"imageSize":200,"createdAt":"2026-12-31T19:31:00Z","imagePath":"/var/tmp/qits-agent-images/`+agentUUID+`/019c0000-0000-7000-8000-000000000001.pitches/v1.png"}`)
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}

	// Read-write session sees both agents_images_list and agents_images_pitch.
	rwSession := w.alice()
	rwNames := names(t, rwSession)
	if !strings.Contains(rwNames, "agents_images_list") || !strings.Contains(rwNames, "agents_images_pitch") {
		t.Fatalf("missing agents_images_* tools in read-write session: %s", rwNames)
	}

	// Read-only session sees agents_images_list, not agents_images_pitch.
	roSession := w.connect("/mcp?agentReadOnly=true", w.token("alice", "qits-platform"), "")
	roNames := names(t, roSession)
	if !strings.Contains(roNames, "agents_images_list") {
		t.Fatalf("missing agents_images_list in read-only session: %s", roNames)
	}
	if strings.Contains(roNames, "agents_images_pitch") {
		t.Fatalf("write tool agents_images_pitch exposed in read-only session: %s", roNames)
	}

	// Call agents_images_list over MCP.
	text, isErr := call(t, rwSession, "agents_images_list", `{"agent":"`+agentUUID+`"}`)
	if isErr || !strings.Contains(text, imageID) {
		t.Fatalf("agents_images_list MCP call: isErr=%v text=%q", isErr, text)
	}

	// Call agents_images_pitch with local --html file path -> refused by MCP safety guard.
	text, isErr = call(t, rwSession, "agents_images_pitch", `{"agent":"`+agentUUID+`","image":"`+imageID+`","html":"/etc/passwd"}`)
	if !isErr || !strings.Contains(text, "not available on the MCP server") {
		t.Fatalf("expected MCP file read refusal: isErr=%v text=%q", isErr, text)
	}

	// Call agents_images_pitch with inline html-content -> succeeds cleanly.
	text, isErr = call(t, rwSession, "agents_images_pitch", `{"agent":"`+agentUUID+`","image":"`+imageID+`","html-content":"<div>Pitch</div>","note":"Cleaner"}`)
	if isErr || !strings.Contains(text, `"version" : 1`) {
		t.Fatalf("agents_images_pitch inline MCP call: isErr=%v text=%q", isErr, text)
	}
	if seen := w.seen(); !strings.Contains(seen, `POST /workspaces/agent/`+agentUUID+`/images/`+imageID+`/pitches {"html":"<div>Pitch</div>","note":"Cleaner"}`) {
		t.Errorf("unexpected backend calls:\n%s", seen)
	}
}
