package catalog

import (
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// all calls f for each command, with its words.
func all(c *Command, words string, f func(string, *Command)) {
	for _, child := range c.Commands {
		name := strings.TrimSpace(words + " " + child.Name)
		f(name, child)
		all(child, name, f)
	}
}

func tree(t *testing.T, commands []index.Command, hand []handwritten.Command) *Command {
	t.Helper()
	for _, c := range hand {
		commands = append(commands, c.Command)
	}
	made, err := New(command.NewTree(commands, []index.Part{{Service: "s", Groups: map[string]index.Group{
		"work": {Summary: "Go's group.", Notes: []string{"A note."}}, "fresh": {Summary: "New."}}}}), hand)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// The skill starts with the platform rules and names every command.
func TestSkill(t *testing.T) {
	made := tree(t, shipped(t), nil)
	skill := Skill(made)
	if !strings.HasPrefix(skill, "---\nname: qits\ndescription: \"Use for any work on the qits platform") ||
		!strings.Contains(skill, "## Platform rules\n\n- Sign in once with `qits login`") ||
		!strings.Contains(skill, "- `2` Used wrongly") {
		t.Error(skill[:2000])
	}
	all(made, "", func(name string, c *Command) {
		if !strings.Contains(skill, "\n## qits "+name+"\n\n") || c.Description == nil {
			t.Errorf("%s: not in the skill, or without a description", name)
		}
	})
}

func shipped(t *testing.T) []index.Command {
	t.Helper()
	all, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	commands, _ := index.Commands(all.Services, all)
	return commands
}

func TestTree(t *testing.T) {
	commands := []index.Command{
		{Command: "work list", Summary: "Go lists.", Method: "GET", Path: "/w", Examples: []string{"qits work list"}, Roles: []string{"r"},
			Args: []index.Arg{
				{Key: "p", Options: []string{"--project", "-p"}, Type: "string", Enum: []any{"a", "b"}, Default: "a", Completes: "projects list"},
				{Key: "ids", Position: 1, Name: "ids", Type: "array", Items: "integer", Required: true},
				{Key: "f", Options: []string{"--fixed"}, Type: "string", Fixed: "x"},
				{Key: "s", Options: []string{"--switch"}, Type: "boolean"},
			}},
		{Command: "work create", Summary: "Creates."},
		{Command: "events query", Summary: "Queries."},
		{Command: "observe rules list", Summary: "Lists."},
		{Command: "fresh one", Summary: "Fresh.", Method: "POST", Path: "/f", Stdin: "body.value", Confirm: "Sure?"},
		{Command: "secret", Summary: "Hidden.", Hidden: true},
	}
	hand := []handwritten.Command{{Command: index.Command{Command: "events", Summary: "Go streams.", NoOutput: true, ExitCodes: []string{"Ended."}},
		Behaves: handwritten.Streaming, NoTUI: "no"}}

	made := tree(t, commands, hand)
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
	fresh := made.Find("fresh one")
	if fresh == nil || fresh.Stdin != "text" || fresh.Arg("--yes") == nil || made.Find("fresh").Description[0] != "New." {
		t.Errorf("%+v", fresh)
	}
	if rules := made.Find("observe rules"); rules.Description == nil || rules.Runs {
		t.Errorf("a group that no service describes: %+v", rules)
	}
	if made.Find("secret") != nil || made.Find("deployments") != nil {
		t.Error("a hidden command, or a group without one")
	}
}

// Each command that lists values exists and only reads.
func TestTheSourcesOfValues(t *testing.T) {
	made := tree(t, shipped(t), nil)
	written := []string{"repositories list", "repositories branches"} // in Go, so not in the tree
	all(made, "", func(name string, c *Command) {
		for _, arg := range c.Args {
			if arg.Completes == "" {
				continue
			}
			cmd, _ := index.SplitCompletes(arg.Completes)
			if slices.Contains(written, cmd) {
				continue
			}
			if source := made.Find(cmd); source == nil || !source.Runs || !source.Reads {
				t.Errorf("%s %s: no command that reads is %q", name, arg.Name, arg.Completes)
			}
		}
	})
}
