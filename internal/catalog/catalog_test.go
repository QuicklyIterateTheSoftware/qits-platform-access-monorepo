package catalog

import (
	"os"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

func never(string) bool { return false }

// all calls f for each command, with its words.
func all(c *Command, words string, f func(string, *Command)) {
	for _, child := range c.Commands {
		name := strings.TrimSpace(words + " " + child.Name)
		f(name, child)
		all(child, name, f)
	}
}

func tree(t *testing.T, commands []index.Command, hand []handwritten.Command, withJava bool, goHas func(string) bool) *Command {
	t.Helper()
	for _, c := range hand {
		commands = append(commands, c.Command)
	}
	made, err := New(command.NewTree(commands, []index.Part{{Service: "s", Groups: map[string]index.Group{
		"work": {Summary: "Go's group.", Notes: []string{"A note."}}, "fresh": {Summary: "New."}}}}), hand, withJava, goHas)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// SKILL.md is what the Java CLI prints for the same tree.
func TestTheJavaTreeGivesItsSkill(t *testing.T) {
	want, err := os.ReadFile("../../SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(Skill(tree(t, nil, nil, true, never)), "\n")
	for i, line := range strings.Split(string(want), "\n") {
		if i >= len(got) || got[i] != line {
			t.Fatalf("line %d is not %q: write java.json and SKILL.md again, see AGENTS.md", i+1, line)
		}
	}
}

func TestGoWinsAndIsAddedOnlyWhenItAnswers(t *testing.T) {
	commands := []index.Command{
		{Command: "work list", Summary: "Go lists.", Method: "GET", Path: "/w", Examples: []string{"qits work list"}, Roles: []string{"r"},
			Args: []index.Arg{
				{Key: "p", Options: []string{"--project", "-p"}, Type: "string", Enum: []any{"a", "b"}, Default: "a", Completes: "projects list"},
				{Key: "ids", Position: 1, Name: "ids", Type: "array", Items: "integer", Required: true},
				{Key: "f", Options: []string{"--fixed"}, Type: "string", Fixed: "x"},
				{Key: "s", Options: []string{"--switch"}, Type: "boolean"},
			}},
		{Command: "fresh one", Summary: "Only in Go.", Method: "POST", Path: "/f", Stdin: "body.value", Confirm: "Sure?"},
		{Command: "secret", Summary: "Hidden.", Hidden: true},
	}
	hand := []handwritten.Command{{Command: index.Command{Command: "events", Summary: "Go streams.", NoOutput: true, ExitCodes: []string{"Ended."}},
		Behaves: handwritten.Streaming, NoTUI: "no"}}

	made := tree(t, commands, hand, true, never)
	list := made.Find("work list")
	if list.Description[0] != "Go lists." || !list.Runs || !list.Reads || len(list.Args) != 4 {
		t.Errorf("%+v", list)
	}
	if got := strings.Join(list.Notes, "|"); got != "  qits work list||- Takes one of the roles r." {
		t.Error(got)
	}
	project := list.Arg("--project")
	if project == nil || project.Fallback != "a" || len(project.Values) != 2 || project.Completes != "projects list" ||
		project.Description != "One of: a, b. Default: a." || project.Label != "<project>" {
		t.Errorf("%+v", project)
	}
	if ids := list.Args[1]; !ids.Repeats || ids.Type != "integer" || len(ids.Options) != 0 {
		t.Errorf("%+v", ids)
	}
	if !list.Args[2].Switch() || list.Args[2].Label != "" {
		t.Errorf("%+v", list.Args[2])
	}
	if work := made.Find("work"); work.Description[0] != "Go's group." || work.Notes[0] != "- A note." || work.child("create") == nil {
		t.Errorf("%+v", work)
	}
	if events := made.Find("events"); events.Behaves != handwritten.Streaming || !events.NoTUI || events.child("query") == nil ||
		len(events.Args) != 0 || len(events.ExitCodes) != 1 {
		t.Errorf("%+v", events)
	}
	if made.Find("fresh") != nil || made.Find("secret") != nil {
		t.Error("a command that does not run is offered")
	}

	made = tree(t, commands, hand, true, func(words string) bool { return words == "fresh one" })
	fresh := made.Find("fresh one")
	if fresh == nil || fresh.Stdin != "text" || fresh.Arg("--yes") == nil || made.Find("fresh").Description[0] != "New." {
		t.Errorf("%+v", fresh)
	}
	// Without Java, only Go's commands run.
	made = tree(t, commands, hand, false, never)
	if made.Find("fresh one") == nil || made.Find("work create") != nil || made.Name != "qits" {
		t.Error("the tree of a build without Java")
	}
}

// Each command that lists values exists and only reads.
func TestTheSourcesOfValues(t *testing.T) {
	made := tree(t, nil, nil, true, never)
	all(made, "", func(name string, c *Command) {
		for _, arg := range c.Args {
			if arg.Completes == "" {
				continue
			}
			if source := made.Find(arg.Completes); source == nil || !source.Runs || !source.Reads {
				t.Errorf("%s %s: no command that reads is %q", name, arg.Name, arg.Completes)
			}
		}
	})
}
