package adhoc

import (
	"errors"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// An admin agent shares a workspace with the others (qits-5390), and --admin
// brings the role alone.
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

	// It joins the workspace that runs.
	done = begins(map[string]any{"name": "adhoc-two", "docker": true, "admin": true})
	eventually(t, "an admin agent", func() bool { return p.sees("ready-command-agent-adhoc-two") && p.sees(" admin ") })
	if two := at("adhoc-two"); !two.Admin || two.Workspace != at("adhoc-one").Workspace {
		t.Errorf("%+v", two)
	}
	detach(done)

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

// F3 starts an agent of either kind, whichever kind is shown (qits-5390).
func TestTheListStartsAnAdminAgent(t *testing.T) {
	for _, menu := range []bool{false, true} {
		t.Run(map[bool]string{false: "at once", true: "with the harness menu"}[menu], func(t *testing.T) {
			b := newBench(t, echo)
			enter, chevron := "", ""
			if menu {
				b.cloud.do(func() { b.cloud.harnesses = []map[string]any{{"harness": "CLAUDE", "displayName": "Claude Code"}} })
				enter, chevron = "\r", " ›"
			}
			p := newPerson(t, b)
			b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
			done := make(chan error, 1)
			go func() { done <- start(t.Context(), b.call) }()
			eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
			choose := func(key string, sees ...string) {
				t.Helper()
				p.types("\x1bOR")
				for _, text := range sees {
					eventually(t, text, func() bool { return p.sees(text) })
				}
				time.Sleep(50 * time.Millisecond) // else the keys are one text
				p.types(key)
				if menu {
					eventually(t, "the menu", func() bool { return p.sees("▸ Claude Code") })
					time.Sleep(50 * time.Millisecond)
					p.types(enter)
				}
			}
			choose("3", "2 new agent"+chevron, "3 new agent (admin)"+chevron)
			eventually(t, "the admin agent", func() bool { return p.sees("ready-command-agent-made-up") && p.sees(" admin ") })
			choose("3", "2 made-up (admin) ◂", "3 new agent"+chevron, "4 new agent (admin)"+chevron)
			eventually(t, "a normal agent", func() bool { return p.sees("ready-command-agent-made-up-again") })
			b.cloud.do(func() {
				one, admin, normal := b.cloud.agents["agent-adhoc-one"], b.cloud.agents["agent-made-up"], b.cloud.agents["agent-made-up-again"]
				if !admin.Admin || normal.Admin || admin.Workspace != one.Workspace || normal.Workspace != one.Workspace {
					t.Errorf("%+v %+v", admin, normal)
				}
			})
			p.types("\x1d")
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
}

// With a service of before qits-5065 the normal agent it makes goes again.
func TestTheListWithAnOldService(t *testing.T) {
	b := newBench(t, echo)
	b.cloud.before = true
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the first agent", func() bool { return p.sees("ready-command-agent-adhoc-one") })
	p.types("\x1bOR")
	eventually(t, "the list", func() bool { return p.sees("3 new agent (admin)") })
	p.types("3")
	eventually(t, "the refusal", func() bool { return p.sees("cannot start admin agents yet") })
	b.cloud.do(func() {
		if len(b.cloud.agents) != 1 {
			t.Error("the normal agent is still there")
		}
	})
	p.types("q")
	if err := <-done; err != nil {
		t.Error(err)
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
