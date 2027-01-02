package choices

import (
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
)

func TestFromTable(t *testing.T) {
	for _, c := range []struct{ table, column, want string }{
		{"NAME\na\nb\na\n-\n", "", "a||a b||b"},
		{"LAST SEEN  ID\nx y        1\n           2\n", "ID", "1|x y|x y        1 2||           2"},
		{"NAME  A   B\na     -   x  y\n", "", "a|x  y|a     -   x  y"},
		{"NAME  ID\na     1\n", "GONE", ""},
		{"Two of two.\nNAME  ID\na     1\n", "ID", "1|a|a     1"},
		{"No projects.\n", "", ""},
		{"", "", ""},
		{"NAME    ID\n日本    1\nü       2\n", "ID", "1|日本|日本    1 2|ü|ü       2"}, // a wide character takes two cells
		{"NAME\na\\u001B[31m\na …\na\u202eb\n�\nok\n", "", "ok||ok"},             // not what the service has
	} {
		var got []string
		for _, choice := range FromTable(c.table, c.column) {
			got = append(got, choice.Value+"|"+choice.About+"|"+choice.Label)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%q: %q", c.table, got)
		}
	}
}

func TestFromTableWhere(t *testing.T) {
	table := "" +
		"AGENT ID  WORKSPACE ROW ID  ENTITY ID  NAME       SESSION NAME  RUN STATE  PHASE         ENTITY TITLE\n" +
		"a1        1                 qits-100   worker-1   claude        RUNNING    IMPLEMENTING  Fix completion\n" +
		"a2        2                 qits-200   worker-2   -             STOPPED    IMPLEMENTING  Paused work\n" +
		"a3        3                 -          worker-3   claude        RUNNING    IDLE          -\n" +
		"a4        4                 qits-200   worker-4   claude        RUNNING    VERIFYING     Active duplicate entity\n" +
		"a5        -                 qits-500   worker-5   -             QUEUED     QUEUED        Waiting\n"

	// Default first column filtered by RUN STATE=RUNNING keeps labels intact and excludes STOPPED/QUEUED.
	got := FromTableWhere(table, "", "RUN STATE=RUNNING")
	if len(got) != 3 || got[0].Value != "a1" || got[1].Value != "a3" || got[2].Value != "a4" {
		t.Fatalf("unexpected running agents: %+v", got)
	}
	if want := "1  qits-100  worker-1  claude  RUNNING  IMPLEMENTING  Fix completion"; got[0].About != want {
		t.Errorf("About = %q, want %q", got[0].About, want)
	}
	// Case-insensitive match works too.
	if ci := FromTableWhere(table, "", "RUN STATE=running"); len(ci) != 3 {
		t.Errorf("case-insensitive filter: got %d rows", len(ci))
	}
	// ENTITY ID column skips "-" (a3) and keeps qits-200 from the RUNNING row (a4) even though a2 was STOPPED.
	work := FromTableWhere(table, "ENTITY ID", "RUN STATE=RUNNING")
	if len(work) != 2 || work[0].Value != "qits-100" || work[1].Value != "qits-200" {
		t.Fatalf("unexpected running work items: %+v", work)
	}
	if !strings.Contains(work[1].About, "a4") || !strings.Contains(work[1].About, "worker-4") {
		t.Errorf("work About = %q", work[1].About)
	}
	// Missing filter column fails closed.
	if missing := FromTableWhere("AGENT ID  NAME\na1        worker-1\n", "", "RUN STATE=RUNNING"); missing != nil {
		t.Errorf("missing filter column should return nil, got %+v", missing)
	}
	// Malformed where expression fails closed.
	for _, bad := range []string{"RUN STATE", "=RUNNING"} {
		if res := FromTableWhere(table, "", bad); res != nil {
			t.Errorf("bad where %q should return nil, got %+v", bad, res)
		}
	}
	// Preamble line above table is skipped when column is empty and where is set.
	if pre := FromTableWhere("Summary line.\n"+table, "", "RUN STATE=RUNNING"); len(pre) != 3 {
		t.Errorf("preamble with where: got %d rows", len(pre))
	}
}

func TestSourceFixedFlags(t *testing.T) {
	cmd, fixed := Split("agents list --state ACTIVE")
	if cmd != "agents list" || !slices.Equal(fixed, []string{"--state", "ACTIVE"}) || Command("agents list --state ACTIVE") != "agents list" {
		t.Fatalf("Split = (%q, %v)", cmd, fixed)
	}
	root := &catalog.Command{Name: "qits", Commands: []*catalog.Command{
		{Name: "agents", Commands: []*catalog.Command{
			{Name: "list", Runs: true, Reads: true, Args: []catalog.Arg{
				{Name: "<scope>", Position: 1, Type: "string"},
				{Name: "--state", Options: []string{"--state"}, Type: "string", Required: true},
				{Name: "--project", Options: []string{"--project"}, Type: "string"},
				{Name: "--output", Options: []string{"-o", "--output"}, Type: "string"},
			}},
			{Name: "attach", Runs: true, Args: []catalog.Arg{
				{Name: "<scope>", Position: 1, Type: "string"},
				{Name: "<agent>", Position: 2, Type: "string", Completes: "agents list --state ACTIVE"},
				{Name: "--state", Options: []string{"--state"}, Type: "string"},
				{Name: "--project", Options: []string{"--project"}, Type: "string"},
			}},
		}},
	}}
	attach := root.Find("agents attach")
	agentArg := *attach.Arg("<agent>")
	of := Of{Root: root, Command: attach, Values: map[string]string{
		"<scope>":   "mine",
		"--state":   "REMOVED", // must not duplicate or override fixed --state ACTIVE
		"--project": "qits",
	}}
	if src := of.Source(agentArg); src == nil || src.Name != "list" {
		t.Fatalf("Source = %v", src)
	}
	// --state is satisfied by fixed flags so Needs is empty and Shared excludes --state.
	if needs := of.Needs(agentArg); len(needs) != 0 {
		t.Errorf("Needs = %v, want empty", needs)
	}
	if shared := of.Shared(agentArg); !slices.Equal(shared, []string{"<scope>", "--project"}) {
		t.Errorf("Shared = %v, want [<scope> --project]", shared)
	}
	wantLine := []string{"agents", "list", "mine", "--state", "ACTIVE", "--project", "qits", "--output", "table"}
	if got := of.Line(agentArg); !slices.Equal(got, wantLine) {
		t.Errorf("Line = %v, want %v", got, wantLine)
	}
}
