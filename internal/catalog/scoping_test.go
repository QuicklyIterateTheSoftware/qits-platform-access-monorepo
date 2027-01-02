package catalog_test

import (
	"slices"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/adhoc"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/agents"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/workspaces"
)

func buildCatalog(t *testing.T, commands []index.Command, hand []handwritten.Command) *catalog.Command {
	t.Helper()
	all := slices.Clone(commands)
	for _, c := range hand {
		all = append(all, c.Command)
	}
	made, err := catalog.New(command.NewTree(all, nil), hand)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestAgentCompletionScoping(t *testing.T) {
	idx, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	shipped, _ := index.Commands(idx.Services, idx)
	hand := slices.Concat(agents.Commands, adhoc.Commands, workspaces.Commands)
	made := buildCatalog(t, shipped, hand)

	type want struct{ completes, column, where string }
	check := func(cmdName, argName string, exp want) {
		t.Helper()
		cmd := made.Find(cmdName)
		if cmd == nil {
			t.Fatalf("missing command %q", cmdName)
		}
		arg := cmd.Arg(argName)
		if arg == nil {
			t.Fatalf("%s: missing arg %q", cmdName, argName)
		}
		if arg.Completes != exp.completes || arg.Column != exp.column || arg.Where != exp.where {
			t.Errorf("%s %s: got (%q, %q, %q), want (%q, %q, %q)",
				cmdName, argName, arg.Completes, arg.Column, arg.Where, exp.completes, exp.column, exp.where)
		}
	}

	const active = "agents list --state ACTIVE"
	const running = "RUN STATE=RUNNING"

	// Handwritten RUNNING-only commands.
	check("agents attach", "<agent>", want{active, "", running})
	check("agents attach", "--work", want{active, "ENTITY ID", running})
	check("agents open", "<agent>", want{active, "", running})

	// Handwritten ACTIVE-only commands.
	for _, cmd := range []string{"agents chat", "agents files list", "agents draft show"} {
		check(cmd, "<agent>", want{active, "", ""})
		check(cmd, "--work", want{active, "ENTITY ID", ""})
	}
	for _, cmd := range []string{"agents images list", "agents images pitch"} {
		check(cmd, "--agent", want{active, "", ""})
		check(cmd, "--work", want{active, "ENTITY ID", ""})
	}

	// Handwritten historical read-only command: <agent> stays unfiltered, --work stays ACTIVE.
	check("agents transcript", "<agent>", want{"agents list", "", ""})
	check("agents transcript", "--work", want{active, "ENTITY ID", ""})

	// Generated live-only commands.
	for _, cmd := range []string{
		"agents prompt", "agents stop", "agents restart", "agents discard",
		"agents draft save", "agents draft discard", "agents files detect", "agents files read",
		"agents renew-token", "agents cancel-renew-token",
	} {
		check(cmd, "--work", want{active, "", ""})
	}
	for _, cmd := range []string{"agents transition", "agents transition-cancel", "agents transition-targets"} {
		check(cmd, "--agent", want{active, "", ""})
	}

	// Generated RUNNING-only command.
	check("agents interrupt", "--work", want{active, "", running})

	// Generated historical read-only commands keep unfiltered completion.
	for _, cmd := range []string{"agents show", "agents sessions", "agents usage"} {
		check(cmd, "--work", want{"agents list", "", ""})
	}

	// Workspaces live-slot completion.
	for _, cmd := range []string{"workspaces attach", "workspaces agents sign-in open"} {
		check(cmd, "--workspace", want{active, "WORKSPACE ROW ID", ""})
	}

	// Live OpenAPI spec refresh with bare "agents list" still gets scoped, and m.lent never lends Where.
	refreshed := []index.Command{
		{Command: "agents list", Method: "GET", Path: "/workspaces/api/agents"},
		{Command: "agents prompt", Method: "POST", Path: "/workspaces/api/agents/{id}/prompt",
			Args: []index.Arg{{Key: "id", Options: []string{"--work"}, Position: 1, Type: "string", Completes: "agents list"}}},
		{Command: "agents interrupt", Method: "POST", Path: "/workspaces/api/agents/{id}/interrupt",
			Args: []index.Arg{{Key: "id", Options: []string{"--work"}, Position: 1, Type: "string", Completes: "agents list"}}},
		{Command: "agents show", Method: "GET", Path: "/workspaces/api/agents/{id}",
			Args: []index.Arg{{Key: "id", Options: []string{"--work"}, Position: 1, Type: "string", Completes: "agents list"}}},
		{Command: "agents future", Method: "POST", Path: "/workspaces/api/agents/{id}/future",
			Args: []index.Arg{{Key: "work", Options: []string{"--work"}, Type: "string"}}},
	}
	onlyAttach := []handwritten.Command{{
		Command: index.Command{Command: "agents attach", Args: []index.Arg{
			{Key: "work", Options: []string{"--work"}, Type: "string", Completes: active, Column: "ENTITY ID", Where: running},
		}},
	}}
	rebuilt := buildCatalog(t, refreshed, onlyAttach)
	if arg := rebuilt.Find("agents prompt").Arg("--work"); arg.Completes != active || arg.Where != "" {
		t.Errorf("refreshed agents prompt: %+v", arg)
	}
	if arg := rebuilt.Find("agents interrupt").Arg("--work"); arg.Completes != active || arg.Where != running {
		t.Errorf("refreshed agents interrupt: %+v", arg)
	}
	if arg := rebuilt.Find("agents show").Arg("--work"); arg.Completes != "agents list" || arg.Where != "" {
		t.Errorf("refreshed agents show: %+v", arg)
	}
	if arg := rebuilt.Find("agents future").Arg("--work"); arg.Completes != active || arg.Column != "ENTITY ID" || arg.Where != "" {
		t.Errorf("m.lent must not lend Where: %+v", arg)
	}
}
