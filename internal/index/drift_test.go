package index

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestDrifts(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	command := func(name string, change func(*Command)) Command {
		c := Command{Command: name, Summary: "s", Method: "GET", Path: "/a", Confirm: "Sure?",
			Args: []Arg{{Key: "limit", Name: "limit", Options: []string{"--limit"}, Type: "integer", Default: 5, Enum: []any{5, 6}}}}
		if change != nil {
			change(&c)
		}
		return c
	}
	made := Index{Format: Format, MadeAt: day(9), Services: []Part{
		{Service: "a", MadeAt: day(3), Commands: []Command{command("a gone", nil), command("a option", nil), command("a same", nil), command("a text", nil),
			command("clash", nil), command("hand", nil), command("moved", nil)}},
		{Service: "b", Commands: []Command{command("b confirm", nil)}},
		{Service: "c", MadeAt: day(4), Commands: []Command{command("c same", nil)}},
	}}
	// As from the file: its numbers are float64.
	raw, _ := json.Marshal(made)
	shipped, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	live := []Part{
		{Service: "new", Commands: []Command{command("new x", nil)}},
		{Service: "c", Commands: []Command{command("c same", nil)}},
		{Service: "b", Commands: []Command{command("b confirm", func(c *Command) { c.Confirm = "" }), command("moved", nil),
			command("clash", func(c *Command) { c.Path = "/b" })}},
		{Service: "a", Commands: []Command{
			command("a same", nil), command("a new", nil), command("clash", nil), command("hand", func(c *Command) { c.Path = "/other" }),
			command("a option", func(c *Command) { c.Args = append(c.Args, Arg{Key: "x", Options: []string{"--x"}}) }),
			command("a text", func(c *Command) {
				c.Summary, c.Notes, c.Examples, c.OperationID, c.Roles = "other", []string{"n"}, []string{"e"}, "id", []string{"r"}
				c.BodySchema, c.Confirm = json.RawMessage(`{}`), "Really?"
				c.Args[0].Description, c.Args[0].Completes = "d", "a same"
			})}},
	}
	want := []Drift{
		{Service: "a", MadeAt: day(3), New: []string{"a new"}, Gone: []string{"a gone", "moved"}, Changed: []string{"a option"}},
		{Service: "b", MadeAt: day(9), New: []string{"moved"}, Changed: []string{"b confirm"}}, // no date of its own
		{Service: "c", MadeAt: day(4)},
		{Service: "new", MadeAt: day(9), New: []string{"new x"}},
	}
	got := Drifts(shipped, live, []string{"hand"})
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("\n%v\nwant\n%v", got, want)
	}
	if got[0].Count() != 4 || got[2].Count() != 0 {
		t.Error(got[0].Count(), got[2].Count())
	}
	if live[3].Commands[5].Args[0].Description != "d" {
		t.Error("the comparison changed a live part")
	}
}
