package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/golden"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// test is one command line and what the fake answers to it.
type test struct {
	name  string
	args  []string
	stdin string
	own   *answer // for the command's operation; nil takes a recording
	state string
	// The operation own answers for, when it is not the command's.
	method, path string
}

// line is a command line in parts, so that one can be changed.
type line struct {
	command *index.Command
	values  map[string]string // by the argument's key; a switch is "true"
}

func (l line) with(key, value string) line {
	values := maps.Clone(l.values)
	values[key] = value
	return line{l.command, values}
}

func (l line) without(key string) line {
	values := maps.Clone(l.values)
	delete(values, key)
	return line{l.command, values}
}

func (l line) args(more ...string) []string {
	args := strings.Fields(l.command.Command)
	var words []string
	for _, arg := range l.command.Args {
		value, given := l.values[arg.Key]
		switch {
		case !given || arg.Fixed != nil:
		case len(arg.Options) == 0:
			words = append(words, value)
		case arg.Switch():
			args = append(args, arg.Options[0])
		default:
			args = append(args, arg.Options[0]+"="+value)
		}
	}
	return append(append(args, words...), more...)
}

const (
	json1 = "--output=json"
	odd   = `ä b&c=d/e%+"f`
)

// tests are the cases of a generated command: each recorded answer, each
// option, each refusal, and wrong usage.
func tests(c *index.Command, known *service) []test {
	var recorded []*golden.Recording
	for _, r := range known.recordings {
		if r.Operation == c.OperationID && r.Method == c.Method {
			recorded = append(recorded, r)
		}
	}
	slices.SortStableFunc(recorded, func(a, b *golden.Recording) int { return a.Status/100 - b.Status/100 })
	var out []test
	base := made(c, nil)
	var good *answer // stays nil without a recorded success, which the fake then reports
	state := ""
	if len(recorded) > 0 {
		base = made(c, recorded[0])
		if recorded[0].OK() {
			said := replayed(recorded[0])
			good, state = &said, recorded[0].State
		}
	}
	stdin := ""
	add := func(name string, l line, own *answer, more ...string) {
		out = append(out, test{name: name, args: l.args(more...), stdin: stdin, own: own, state: state})
	}
	if c.Stdin != "" {
		add("nothing on stdin", base, good, json1)
		stdin = `{"a": 1}`
		if c.Stdin == "body" {
			for _, wrong := range []string{"nonsense", "[1]"} {
				stdin = wrong
				add(wrong+" on stdin", base, good, json1)
			}
			stdin = "{}"
			if len(recorded) > 0 && recorded[0].Body != nil {
				stdin = compact(recorded[0].Body)
			}
		}
	}
	if good == nil {
		add("a success", base, nil, json1)
	}
	for _, r := range recorded {
		said := replayed(r)
		out = append(out, test{name: fmt.Sprintf("HTTP %d: %s", r.Status, r.State), args: made(c, r).args(json1), stdin: stdin, own: &said, state: r.State})
	}
	add("as a table", base, good)
	least := base
	for _, arg := range c.Args {
		if !arg.Required {
			least = least.without(arg.Key)
		}
	}
	add("only what is required", least, good, json1)
	strange := base
	for _, arg := range c.Args {
		if arg.Fixed != nil {
			continue
		}
		name := arg.Shown()
		add("with "+name, least.with(arg.Key, sample(arg)), good, json1)
		if arg.Required {
			add("without "+name, base.without(arg.Key), good, json1)
		}
		if !arg.Switch() {
			add("an empty "+name, base.with(arg.Key, ""), good, json1)
		}
		if len(arg.Options) > 0 {
			value := arg.Options[0]
			if !arg.Switch() {
				value += "=" + sample(arg)
			}
			add("twice "+name, base.with(arg.Key, sample(arg)), good, value, json1)
			if !arg.Switch() {
				add(name+" without a value", base.without(arg.Key), good, json1, arg.Options[0])
			}
		}
		switch {
		case len(arg.Enum) > 0:
			add("nonsense as "+name, base.with(arg.Key, "nonsense"), good, json1)
			add("the other case in "+name, base.with(arg.Key, otherCase(fmt.Sprint(arg.Enum[0]))), good, json1)
		case arg.Type == "integer":
			for _, value := range []string{"abc", "0", "-1", "99999999999"} {
				add(value+" as "+name, base.with(arg.Key, value), good, json1)
			}
		case arg.Type == "string":
			strange = strange.with(arg.Key, odd)
		}
	}
	add("odd characters", strange, good, json1)
	add("an unknown option", base, good, "--nonsense", json1)
	add("a word too many", base, good, "nonsense", json1)
	add("an unknown output", base, good, "--output=nonsense")
	for _, refused := range []answer{
		{status: 400, body: []byte(`{"errors":[{"field":"a","message":"is wrong"}]}`)},
		{status: 401},
		{status: 403, body: []byte(`{"error":"forbidden","error_description":"not yours"}`)},
		{status: 404, body: []byte(`{"message":"no such thing"}`)},
		{status: 409, body: []byte(`{"message":"not now","code":"BUSY"}`)},
		{status: 500, body: []byte(`<html>broken</html>`)},
		{status: 200, body: []byte(`<html>no JSON</html>`)},
	} {
		add(fmt.Sprintf("made up HTTP %d %s", refused.status, refused.body), base, &refused, json1)
	}
	return out
}

// made is the line that asks for a recording, with made-up values where the
// recording has none.
func made(c *index.Command, r *golden.Recording) line {
	l := line{c, map[string]string{}}
	for _, arg := range c.Args {
		value, given := "", false
		if r != nil {
			switch arg.In {
			case "path":
				value, given = segment(c.Path, arg.Name, r.Path)
			case "query":
				value, given = r.Query.Get(arg.Name), r.Query.Has(arg.Name)
			case "header":
				value, given = r.Headers[strings.ToLower(arg.Name)]
			case "body":
				value, given = field(r.Body, arg.Name)
			}
		}
		if given && arg.Switch() && value != "true" {
			continue
		}
		if !given && arg.Required {
			value, given = sample(arg), true
		}
		if given {
			l.values[arg.Key] = value
		}
	}
	return l
}

func sample(arg index.Arg) string {
	kind := arg.Type
	if kind == "array" {
		kind = arg.Items
	}
	switch {
	case len(arg.Enum) > 0:
		return fmt.Sprint(arg.Enum[0])
	case kind == "boolean":
		return "true"
	case kind == "integer" || kind == "number":
		n := 3.0
		if arg.Minimum != nil {
			n = max(n, *arg.Minimum)
		}
		if arg.Maximum != nil {
			n = min(n, *arg.Maximum)
		}
		return fmt.Sprint(n)
	}
	return "some-" + arg.Name[strings.LastIndex(arg.Name, ".")+1:]
}

func otherCase(text string) string {
	if lower := strings.ToLower(text); lower != text {
		return lower
	}
	return strings.ToUpper(text)
}
