package adhoc

import (
	"errors"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// An admin agent and another one never share a workspace (qits-5065).
func TestAnAdminAgent(t *testing.T) {
	b := newBench(t, echo)
	var p *person
	begins := func(values map[string]any) chan error {
		p = newPerson(t, b)
		values["project"] = "qits"
		b.line(values)
		done := make(chan error, 1)
		go func() { done <- start(t.Context(), b.call) }()
		return done
	}
	detach := func(done chan error) {
		t.Helper()
		p.types("\x1d")
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	at := func(name string) (one placed) {
		b.cloud.do(func() {
			if found := b.cloud.agents["agent-"+name]; found != nil {
				one = *found
			}
		})
		return one
	}

	done := begins(map[string]any{"name": "adhoc-one", "docker": true})
	eventually(t, "a normal agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	if at("adhoc-one").Admin || p.sees(" admin ") {
		t.Error("--docker brings the role")
	}
	detach(done)

	// The workspace that runs is not for it, although it has Docker.
	done = begins(map[string]any{"name": "adhoc-two", "docker": true, "admin": true})
	eventually(t, "an admin agent", func() bool { return p.sees("ready-command-agent-adhoc-two") && p.sees(" admin ") })
	if two := at("adhoc-two"); !two.Admin || two.Workspace == at("adhoc-one").Workspace {
		t.Errorf("%+v", two)
	}
	// One that is started from the list is of the same kind.
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("1 adhoc-two (admin) ◂") && p.sees("2 new agent") })
	p.types("2")
	eventually(t, "another admin agent", func() bool { return p.sees("ready-command-agent-made-up") })
	if !at("made-up").Admin {
		t.Error("the list started a normal agent")
	}
	detach(done)

	// The next ones join the workspace of their kind.
	done = begins(map[string]any{"name": "adhoc-three", "docker": true, "admin": true})
	eventually(t, "the third", func() bool { return p.sees("ready-command-agent-adhoc-three") })
	detach(done)
	done = begins(map[string]any{"name": "adhoc-four", "docker": true})
	eventually(t, "the fourth", func() bool { return p.sees("ready-command-agent-adhoc-four") })
	detach(done)
	if at("adhoc-three").Workspace != at("adhoc-two").Workspace || at("adhoc-four").Workspace != at("adhoc-one").Workspace {
		t.Error("a workspace of the other kind")
	}

	// A wrong choice gets the platform's answer.
	err := <-begins(map[string]any{"name": "adhoc-five", "docker": true, "admin": true, "workspace": at("adhoc-one").Workspace})
	if codeOf(err) != "ADHOC_ADMIN_APART" || !strings.Contains(err.Error(), "of the other kind") {
		t.Error(err)
	}

	// Its container has no Docker unless that is asked for.
	done = begins(map[string]any{"name": "adhoc-six", "admin": true})
	eventually(t, "one without Docker", func() bool { return p.sees("ready-command-agent-adhoc-six") })
	detach(done)
	if six := b.workspace(t, at("adhoc-six").Workspace, "x"); six.about().Docker || at("adhoc-six").Workspace == at("adhoc-two").Workspace {
		t.Error("--admin brings Docker")
	}
	if title := titled(at("adhoc-six")).title; title != "admin agent · runs" {
		t.Error(title)
	}
}

// A qits-workspaces of before qits-5065 ignores the wish and starts a normal agent.
func TestNoAdminAgentWithAnOldService(t *testing.T) {
	b := newBench(t, nobody)
	newPerson(t, b)
	b.cloud.before = true
	begins := func(more map[string]any) {
		t.Helper()
		values := map[string]any{"name": "adhoc-two", "project": "qits", "admin": true, "work": "qits-5"}
		for key, value := range more {
			values[key] = value
		}
		b.line(values)
		if err := start(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "cannot start admin agents yet") {
			t.Error(err)
		}
		if b.cloud.agents["agent-adhoc-two"] != nil || len(b.cloud.patched) != 0 {
			t.Error("the normal agent is still there, or has the item")
		}
	}
	begins(nil)
	if b.docker.started != 0 {
		t.Error("a container was started")
	}

	// In a workspace that runs it may have begun: it goes, the workspace stays.
	b.cloud.agents["agent-adhoc-one"] = &placed{ID: "agent-adhoc-one", Name: "adhoc-one", Project: "qits", Workspace: "ws-7", Lease: "l1", Running: true}
	w, _ := b.up(t)
	b.cloud.do(func() { b.cloud.leftover = true })
	begins(map[string]any{"workspace": "ws-7"})
	if box := b.docker.box(w.name); box == nil || !box.running {
		t.Error("the workspace of the other agent is gone")
	}
}

func TestAnAdminAgentNeedsAWorkspace(t *testing.T) {
	b := newBench(t, nobody)
	b.line(map[string]any{"noWorkspace": true, "admin": true})
	var refused *failure.Error
	if err := start(t.Context(), b.call); !errors.As(err, &refused) || refused.Exit != failure.Usage || len(b.cloud.calls) != 0 {
		t.Error(err, b.cloud.calls)
	}
	for _, one := range Commands {
		if strings.HasPrefix(one.Command.Command, "agents adhoc") && one.NoMCP == "" {
			t.Error("a tool of the MCP service:", one.Command.Command)
		}
	}
}
