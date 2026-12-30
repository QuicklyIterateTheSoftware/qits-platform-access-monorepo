package adhoc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// column returns the 1-based terminal column of text on row 2 (the menu bar).
func (p *person) column(t *testing.T, text string) int {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	lines := strings.Split(p.now.String(), "\n")
	if len(lines) < 2 {
		t.Fatalf("no row 2: %q", p.now.String())
	}
	row := lines[1]
	i := strings.Index(row, text)
	if i < 0 {
		t.Fatalf("%q not on row 2: %q", text, row)
	}
	return cells(row[:i]) + 1
}

func TestTheListsOfARun(t *testing.T) {
	b := newBench(t, echo)
	at := time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	b.cloud.requests = []any{
		map[string]any{"qualifiedId": "qits-rr-7", "state": "FAILED", "repoName": "a-repo", "detail": "why", "sources": []any{map[string]any{"name": "external/adhoc-one-x"}}},
		map[string]any{"qualifiedId": "qits-rr-8", "state": "OPEN", "sources": []any{map[string]any{"name": "external/other"}}},
		map[string]any{"qualifiedId": "qits-rr-9", "state": "OPEN", "sources": []any{map[string]any{"name": "external/another"}}}, // only the event tells of the agent
	}
	// One event is in the log, one comes live; a payload may be a text.
	payload, _ := json.Marshal(map[string]any{"branch": "external/adhoc-one-x", "qualifiedId": "qits-rr-7", "step": "FAILED", "failure": "CI"})
	b.cloud.events = []any{map[string]any{"name": "BranchDeliveryChanged", "occurredAt": at, "payload": string(payload)}}
	live, _ := json.Marshal(map[string]any{"name": "BranchDeliveryChanged", "occurredAt": time.Now().Add(2 * time.Minute).UTC().Format(time.RFC3339),
		"payload": map[string]any{"branch": "external/adhoc-one-y", "qualifiedId": "qits-rr-9", "step": "JOINED"}})
	b.cloud.live = ": hello\n\ndata: " + string(live) + "\n\n"

	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })
	typed := func() string { return strings.Join(b.inside.data(), "") }

	// By key and by mouse.
	p.types("\x1bOP")
	eventually(t, "the work items", func() bool { return p.sees("A title") })
	p.types("\x1bOQ")
	eventually(t, "the requests", func() bool { return p.sees("a-repo · why") })
	p.types("\x1b[B\x1b[A\x1b[6~\x1b[5~\x1b[F\x1b[H ")
	eventually(t, "the id for the harness", func() bool { return strings.HasSuffix(typed(), "qits-rr-7 ") })
	eventually(t, "the list closes", func() bool { return !p.shows("a-repo · why") })
	col := p.column(t, "F2")
	p.types(fmt.Sprintf("\x1b[<0;%d;2M\x1b[<0;%d;2m\x1b[<65;5;3M\x1b[<0;5;20M\x1b[<32;5;1M\x1b[<0;5;20m", col, col))
	eventually(t, "the list again", func() bool { return p.shows("a-repo · why") })
	p.shuts(t, "a-repo · why")
	p.types("x")
	eventually(t, "the key", func() bool { return strings.HasSuffix(typed(), "qits-rr-7 x") })

	// The requests of both events are kept for the next time.
	eventually(t, "the requests of the events", func() bool {
		raw, _ := os.ReadFile(filepath.Join(b.home, "state", "qits", "adhoc", "workspaces", "agents", "adhoc-one.json"))
		return strings.Contains(string(raw), "qits-rr-7") && strings.Contains(string(raw), "qits-rr-9")
	})
	p.types("Q")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestThePickerOfRestore(t *testing.T) {
	b := newBench(t, echo)
	b.line(map[string]any{})
	if err := restore(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "interactive terminal") {
		t.Error(err)
	}
	p := newPerson(t, b)
	if err := restore(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "nothing to restore") {
		t.Error(err)
	}
	b.line(map[string]any{"agent": "nobody"})
	if err := restore(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "There is no ad-hoc agent 'nobody'") {
		t.Error(err)
	}

	// Escape picks nothing.
	b.cloud.do(func() {
		b.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "adhoc-one", Project: "qits", Workspace: "ws-7", Host: "laptop"}
	})
	b.line(map[string]any{})
	done := make(chan error, 1)
	go func() { done <- restore(t.Context(), b.call) }()
	eventually(t, "the picker", func() bool { return p.sees("Restore an ad-hoc agent") && p.sees("adhoc-one") })
	p.types("nothing")
	eventually(t, "no match", func() bool { return p.sees("Nothing matches") })
	p.types(strings.Repeat("\x7f", 7))
	p.types("\x1b")
	if err := <-done; err != nil {
		t.Error(err)
	}

	b.cloud.do(func() { b.cloud.down = true })
	if err := restore(t.Context(), b.call); err == nil {
		t.Error("the platform is down")
	}
}

func TestThePickerDraws(t *testing.T) {
	var all []session
	for i := range 30 {
		all = append(all, session{fmt.Sprintf("title %d", i), "workspace ws-7", placed{ID: fmt.Sprint(i), Name: "adhoc-" + fmt.Sprint(i) + "x", Used: time.Now().Add(-time.Duration(i) * 5 * time.Hour)}})
	}
	p := &picker{all: all}
	lines := p.render(80, 10)
	text := strings.Join(lines, "\n")
	if len(lines) != 10 || !strings.Contains(text, "adhoc-0x") || !strings.Contains(text, "ws-7") || !strings.Contains(text, "5h ago") {
		t.Errorf("%d %q", len(lines), text)
	}
	for _, key := range []string{"page-down", "page-down", "down", "page-up"} {
		p.press(token{key: key, raw: []byte{0x1b}})
	}
	if text = strings.Join(p.render(80, 10), "\n"); !strings.Contains(text, "title 11") || strings.Contains(text, "adhoc-0x") || !strings.Contains(text, "2d ago") {
		t.Errorf("%q", text)
	}
	p.press(token{raw: []byte("title 29\x01")})
	if chosen, done := p.press(token{raw: []byte("\r"), key: "enter"}); !done || chosen.at.ID != "29" {
		t.Error(p.filter, chosen, done)
	}
}

// A long pull does not cost the lease.
func TestALeaseStaysWhileAnImageIsPulled(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.alive(t.Context(), func() error {
		eventually(t, "claims", func() bool {
			b.cloud.mu.Lock()
			defer b.cloud.mu.Unlock()
			return b.cloud.claims > 1
		})
		return nil
	}); err != nil {
		t.Error(err)
	}
	if len(b.cloud.reports) != 0 {
		t.Error("it does not run yet:", b.cloud.reports)
	}
}
