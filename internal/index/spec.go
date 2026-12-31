package index

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"qits.wohlben.eu/qits-integrations-golib/actions"
)

// FromSpec reads a service's OpenAPI document. problems name the commands
// that cannot be built, which are left out.
func FromSpec(service string, raw []byte) (part Part, problems []string, err error) {
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil || doc["openapi"] == nil || doc["paths"] == nil {
		return part, nil, errors.New("the answer is no OpenAPI document")
	}
	found, err := actions.ReadActions(raw)
	if err != nil {
		return part, nil, err
	}
	groups, err := actions.ReadActionGroups(raw)
	if err != nil {
		return part, nil, err
	}
	version, _ := at(doc, "info", "version").(string)
	part = Part{Service: service, SpecVersion: version, Commands: []Command{}}
	claimed := map[string]bool{}
	for _, action := range found {
		c, err := commandOf(doc, action)
		if err == nil && claimed[action.Command] {
			err = errors.New("two operations claim it")
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: `%s` is left out: %v", service, action.Command, err))
			continue
		}
		claimed[action.Command] = true
		part.Commands = append(part.Commands, c)
	}
	for _, words := range slices.Sorted(maps.Keys(groups)) {
		group := groups[words]
		if len(group.Problems) > 0 {
			problems = append(problems, fmt.Sprintf("%s: the help of the group `%s` is left out: %s", service, words, strings.Join(group.Problems, "; ")))
			continue
		}
		if part.Groups == nil {
			part.Groups = map[string]Group{}
		}
		part.Groups[words] = Group{Summary: group.Summary, Notes: group.Notes}
	}
	slices.SortFunc(part.Commands, func(a, b Command) int { return strings.Compare(a.Command, b.Command) })
	return part, problems, nil
}

func commandOf(doc map[string]any, a actions.Action) (Command, error) {
	if len(a.Problems) > 0 {
		return Command{}, errors.New(strings.Join(a.Problems, "; "))
	}
	operation, _ := at(doc, "paths", a.Path, strings.ToLower(a.Method)).(map[string]any)
	c := Command{
		Command: a.Command, Summary: a.Summary, Notes: a.Notes, Examples: a.Examples,
		OperationID: a.OperationID, Method: a.Method, Path: a.Path, Roles: roles(operation),
		ExactlyOne: a.ExactlyOne, MinFields: a.Body.MinProperties(), Stdin: a.Stdin, Confirm: a.Confirm, Seconds: time.Duration(a.Timeout).Seconds(),
		BodyType: a.BodyType, BodyRequired: a.BodyRequired, AnswerType: a.AnswerType,
		Output: Output(a.Output),
	}
	if a.Stdin == "body" {
		schema, err := json.Marshal(resolve(a.Body.Node(), doc, nil))
		if err != nil {
			return c, fmt.Errorf("its body's schema cannot be written: %w", err)
		}
		c.BodySchema = schema
	}
	for key, arg := range a.Args {
		out := Arg{
			Key: key, In: arg.In, Name: arg.Name, Options: arg.Options(), Position: arg.Position,
			Type: arg.Type, Description: arg.Description, Enum: arg.Schema.Enum(),
			Required: arg.Required, Default: arg.Default, Fixed: arg.Fixed,
			Negate: arg.Negate, Words: arg.Words, Label: arg.Label, Completes: arg.Completes, Column: arg.Column, Values: arg.Values, Blank: arg.Blank,
		}
		if arg.Type == "array" {
			out.Items, out.Enum = arg.Value().Type(), arg.Value().Enum()
		}
		out.Minimum, out.Maximum = arg.Value().Range()
		c.Args = append(c.Args, out)
	}
	slices.SortFunc(c.Args, func(a, b Arg) int {
		if a.Position != b.Position && a.Position*b.Position != 0 {
			return a.Position - b.Position
		}
		if (a.Position == 0) != (b.Position == 0) {
			return b.Position - a.Position
		}
		return strings.Compare(a.Key, b.Key)
	})
	return c, nil
}

// roles are those of the operation's security, any of which will do.
func roles(operation map[string]any) []string {
	var out []string
	schemes, _ := operation["security"].([]any)
	for _, scheme := range schemes {
		of, _ := scheme.(map[string]any)
		for _, names := range of {
			list, _ := names.([]any)
			for _, name := range list {
				out = append(out, fmt.Sprint(name))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func at(node any, path ...string) any {
	for _, name := range path {
		of, _ := node.(map[string]any)
		node = of[name]
	}
	return node
}

// resolve copies a schema with each local $ref replaced by its target. One
// inside its own definition stays, so a schema made of itself ends.
func resolve(v any, doc map[string]any, open []string) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = resolve(v[i], doc, open)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		if ref, ok := v["$ref"].(string); ok && strings.HasPrefix(ref, "#/") && !slices.Contains(open, ref) {
			target, found := at(doc, strings.Split(ref[2:], "/")...).(map[string]any)
			if found {
				out = resolve(target, doc, append(slices.Clone(open), ref)).(map[string]any)
				v = without(v, "$ref") // what stands beside it says more
			}
		}
		for name, value := range v {
			out[name] = resolve(value, doc, open)
		}
		return out
	}
	return v
}

func without(m map[string]any, name string) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if k != name {
			out[k] = v
		}
	}
	return out
}

// BodySchema is the schema of an operation's body, its references resolved,
// and its media type. The names in the path's braces do not count.
func BodySchema(raw []byte, method, path string) (json.RawMessage, string, error) {
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil || doc["paths"] == nil {
		return nil, "", errors.New("the answer is no OpenAPI document")
	}
	paths, _ := doc["paths"].(map[string]any)
	for _, template := range slices.Sorted(maps.Keys(paths)) {
		if brace.ReplaceAllString(template, "{}") != brace.ReplaceAllString(path, "{}") {
			continue
		}
		content, _ := at(paths[template], strings.ToLower(method), "requestBody", "content").(map[string]any)
		for _, kind := range slices.Sorted(maps.Keys(content)) {
			if schema := at(content[kind], "schema"); schema != nil {
				text, err := json.Marshal(resolve(schema, doc, nil))
				return text, kind, err
			}
		}
	}
	return nil, "", fmt.Errorf("it describes no body for %s %s", method, path)
}

var brace = regexp.MustCompile(`\{[^}/]*\}`)
