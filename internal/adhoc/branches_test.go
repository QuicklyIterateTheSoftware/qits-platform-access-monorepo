package adhoc

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// F2 shows the pushed branches that no release request has yet.
func TestBranchesWithoutARequest(t *testing.T) {
	b := newBench(t, echo)
	p := newPerson(t, b)
	pushed := func(repo, name, branch string) any {
		return map[string]string{"repositoryId": repo, "repositoryName": name, "branch": branch}
	}
	b.cloud.do(func() {
		b.cloud.placed = []any{map[string]any{"agentId": "agent-adhoc-one", "kind": "ADHOC", "runState": "RUNNING", "branches": []any{
			pushed("r1", "service-a", "ticket/loose"), pushed("r1", "service-a", "ticket/asked"), pushed("r1", "service-a", "ticket/done"),
			pushed("r1", "service-a", "ticket/deleted"), pushed("r1", "service-a", "main"), pushed("broken", "service-b", "ticket/loose")}}}
		b.cloud.requests = []any{
			map[string]any{"qualifiedId": "a-rr-3", "state": "FOLDED", "repoName": "service-a", "sources": []any{map[string]string{"name": "ticket/asked"}}},
			// The same branch name, but another repository: not this agent's.
			map[string]any{"qualifiedId": "c-rr-4", "state": "FOLDED", "repoName": "service-c", "sources": []any{map[string]string{"name": "ticket/loose"}}}}
	})
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	eventually(t, "the request of a pushed branch", func() bool { return p.sees("F2 1 rr") })
	b.cloud.do(func() {
		if slices.ContainsFunc(b.cloud.calls, func(call string) bool { return strings.Contains(call, "/githost/") }) {
			t.Error("it asks before anybody looks")
		}
	})
	p.types("\x1b[1;5Q") // Ctrl-F2
	eventually(t, "the branch", func() bool { return p.sees("ticket/loose") && p.sees("-2 +4") && p.sees("did not answer for 1 of 2") })
	for _, other := range []string{"ticket/asked", "ticket/done", "ticket/deleted", "ticket/of-others", "c-rr-4"} {
		if p.sees(other) {
			t.Error(other)
		}
	}
	// The arrows go over the title, and the branch gets into the prompt.
	p.types("\x1b[B")
	time.Sleep(50 * time.Millisecond)
	p.types(" ")
	eventually(t, "the prompt", func() bool { return strings.Contains(strings.Join(b.inside.data(), ""), "ticket/loose ") })
	p.types("\x1d")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestTheTitleIsNoChoice(t *testing.T) {
	h := head{name: "a", loaded: true, pushes: true, open: requestTile, branchNote: "none"}
	h.move(1)
	if text := strings.Join(h.render(100, 30), "\n"); !strings.Contains(text, "No release requests yet") || !strings.Contains(text, "without a release request: none") {
		t.Error(text)
	}
	h.lists.requests = []entry{{id: "a-rr-1"}}
	h.selected = 0
	h.move(1)
	if h.selected != 0 {
		t.Error(h.selected)
	}
	h.branches = []entry{{id: "ticket/x", branch: true}}
	if h.move(1); h.selected != 2 {
		t.Error(h.selected)
	}
	if h.move(-1); h.selected != 0 {
		t.Error(h.selected)
	}
}
