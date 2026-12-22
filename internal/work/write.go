package work

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// archetypeSchema is what the service takes for an archetype at a door:
// create, update or transition.
func archetypeSchema(ctx context.Context, call *handwritten.Call, archetype, door string) (schema rest.Answer, from string, err error) {
	path := root + "/archetypes/" + rest.Segment(archetype) + "/schemas/" + door
	if schema, err = rest.Get(ctx, call, projects, path); err != nil {
		err = rest.Unsent(err, "The payload's schema comes from the service (GET "+path+"), which could not be read")
	}
	return schema, "From the service: GET " + path, err
}

func printArchetypeSchema(ctx context.Context, call *handwritten.Call, archetype, door string) error {
	schema, from, err := archetypeSchema(ctx, call, archetype, door)
	if err != nil {
		return err
	}
	return rest.Schema(call, schema.Raw, nil, from)
}

// send sends the write and shows the item it answers.
func send(ctx context.Context, call *handwritten.Call, method, path string, body any) error {
	answer, err := rest.Send(ctx, call, method, projects, path, body)
	if err != nil {
		return err
	}
	return answer.Print(call, one(call))
}

// with is the payload's fields with --archetype among them. A payload that
// names another one is refused.
func with(payload json.RawMessage, archetype string) (map[string]json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	_ = json.Unmarshal(payload, &fields) // it is an object: Body has read it
	if stated := fields["archetype"]; len(stated) > 0 && string(stated) != "null" {
		var text string
		if json.Unmarshal(stated, &text) != nil || !strings.EqualFold(strings.TrimSpace(text), archetype) {
			return nil, failure.Usagef("The payload says \"archetype\": %s, and --archetype says %s. Nothing was sent.",
				safetext.Line(string(stated)), archetype)
		}
	}
	fields["archetype"] = rest.JSON(archetype)
	return fields, nil
}

func create(ctx context.Context, call *handwritten.Call) error {
	payload, err := call.Line.Body(call.In, call.Terminal)
	if err == nil {
		err = call.Line.Missing
	}
	if err != nil {
		return err
	}
	archetype := upper(call, "archetype")
	if payload == nil {
		return printArchetypeSchema(ctx, call, archetype, "create")
	}
	body, err := with(payload, archetype)
	if err != nil {
		return err
	}
	return send(ctx, call, http.MethodPost, root, body)
}

func update(ctx context.Context, call *handwritten.Call) error {
	payload, err := call.Line.Body(call.In, call.Terminal)
	if err == nil {
		err = call.Line.Missing
	}
	if err != nil {
		return err
	}
	if payload == nil {
		now, err := rest.Get(ctx, call, projects, item(call))
		if err != nil {
			return err
		}
		return printArchetypeSchema(ctx, call, rest.Text(now.Value, "archetype"), "update")
	}
	return send(ctx, call, http.MethodPatch, item(call), payload)
}

// carried are the properties of an item that a transition takes along, in the
// order they are named to a person. The target's schema decides which stay.
var carried = []string{"title", "description", "status", "outcome", "ticketType", "impetus", "assignee", "supersededBy",
	"repositoryId", "implementingAt", "implementedAt", "acceptanceCriteria", "membership"}

// current is the item as the full state that the transition door takes.
func current(item any) map[string]any {
	now := map[string]any{}
	for _, name := range carried {
		if value := rest.At(item, name); value != nil && name != "membership" {
			now[name] = value
		}
	}
	if parent := rest.At(item, "parent"); parent != nil {
		membership := map[string]any{"parent": parent}
		if position := rest.At(item, "position"); position != nil {
			membership["position"] = position
		}
		now["membership"] = membership
	}
	return now
}

// merge applies a JSON merge patch (RFC 7396): null removes, an object
// merges, anything else replaces.
func merge(target, patch any) any {
	fields, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	now, _ := target.(map[string]any)
	out := maps.Clone(now)
	if out == nil {
		out = map[string]any{}
	}
	for name, value := range fields {
		if value == nil {
			delete(out, name)
		} else {
			out[name] = merge(out[name], value)
		}
	}
	return out
}

func object(raw json.RawMessage) map[string]any {
	var out map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	_ = decoder.Decode(&out)
	return out
}

func properties(schema any) (map[string]any, error) {
	if of, ok := rest.At(schema, "properties").(map[string]any); ok {
		return of, nil
	}
	return nil, failure.Failedf("Nothing was sent. The service's schema lists no properties, so what the target archetype takes cannot be told.")
}

// unslotted are the properties of the state that the target does not have:
// the carried ones first, then others by name.
func unslotted(takes, state map[string]any) (out []string) {
	for _, name := range slices.Sorted(maps.Keys(state)) {
		if _, ok := takes[name]; !ok {
			out = append(out, name)
		}
	}
	place := func(name string) int {
		if i := slices.Index(carried, name); i >= 0 {
			return i
		}
		return len(carried)
	}
	slices.SortStableFunc(out, func(a, b string) int { return place(a) - place(b) })
	return out
}

// missing are the required properties that the state does not have, those of
// an object as membership.parent.
func missing(schema any, takes, state map[string]any) (out []string) {
	for _, name := range rest.Texts(schema, "required") {
		inner := rest.Texts(takes[name], "required")
		value := state[name]
		if value == nil && len(inner) == 0 {
			out = append(out, name)
		}
		if of, isObject := value.(map[string]any); value == nil || isObject {
			for _, field := range inner {
				if of[field] == nil {
					out = append(out, name+"."+field)
				}
			}
		}
	}
	return out
}

func listed(names []string) string {
	if len(names) == 0 {
		return "nothing"
	}
	return strings.Join(names, ", ")
}

func transition(ctx context.Context, call *handwritten.Call) error {
	payload, err := call.Line.Body(call.In, call.Terminal)
	if err != nil {
		return err
	}
	entity, target := rest.Option(call, "entity"), upper(call, "archetype")
	if call.On("map") {
		if entity != "" || target != "" {
			return failure.Usagef("--map takes no --entity and no --archetype: the payload's keys name the items and each state names its archetype. Nothing was sent.")
		}
		return restate(ctx, call, payload)
	}
	switch {
	case entity == "":
		return failure.Usagef("Name the entity: --entity <id or qualified id, like qits-100>.")
	case target == "":
		return failure.Usagef("Name the archetype: --archetype <EPIC, TICKET, FEATURE, TASK or ISSUE>.")
	}
	now, err := rest.Get(ctx, call, projects, item(call))
	if err != nil {
		return err
	}
	schema, from, err := archetypeSchema(ctx, call, target, "transition")
	if err != nil {
		return err
	}
	takes, err := properties(schema.Value)
	if err != nil {
		return err
	}
	state := current(now.Value)
	have := func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	}
	if payload == nil {
		notes := []string{"Required and missing (the item does not carry them yet): " + listed(missing(schema.Value, takes, state)) + "."}
		if dropped := unslotted(takes, state); len(dropped) > 0 {
			notes = append(notes, "Not carried: "+listed(dropped)+" "+have(len(dropped), "has", "have")+" no slot on "+target+".")
		}
		return rest.Schema(call, schema.Raw, notes, from)
	}
	state = merge(state, object(payload)).(map[string]any)
	delete(state, "archetype")
	if dropped := unslotted(takes, state); len(dropped) > 0 {
		fmt.Fprintf(call.Err, "%s %s no slot on %s and %s not carried.\n", safetext.Line(listed(dropped)),
			have(len(dropped), "has", "have"), safetext.Line(target), have(len(dropped), "is", "are"))
		for _, name := range dropped {
			delete(state, name)
		}
	}
	state["archetype"] = target
	answer, err := rest.Send(ctx, call, http.MethodPost, projects, root+"/transition", map[string]any{entity: state})
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) { // keyed as it was asked; an id may hold a dot
		of, _ := value.(map[string]any)
		one(call)(of[entity])
	})
}

// restate sends the payload as the whole request.
func restate(ctx context.Context, call *handwritten.Call, payload json.RawMessage) error {
	if payload == nil {
		return rest.SpecSchema(ctx, call, projects, http.MethodPost, root+"/transition")
	}
	answer, err := rest.Send(ctx, call, http.MethodPost, projects, root+"/transition", payload)
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) {
		of, _ := value.(map[string]any)
		var items []entry
		for _, key := range slices.Sorted(maps.Keys(of)) {
			if i, ok := of[key].(entry); ok {
				items = append(items, i)
			}
		}
		table(call, items)
	})
}

// spawn files a work item from an idea.
func spawn(ctx context.Context, call *handwritten.Call) error {
	payload, err := call.Line.Body(call.In, call.Terminal)
	if err == nil {
		err = call.Line.Missing
	}
	if err != nil {
		return err
	}
	archetype := upper(call, "archetype")
	if _, err := with(payload, archetype); err != nil {
		return err
	}
	idea, err := rest.Get(ctx, call, projects, "/projects/api/ideas/"+rest.Segment(rest.Option(call, "entity")))
	if err != nil {
		return err
	}
	filled := map[string]any{"project": rest.Text(idea.Value, "projectId"), "title": rest.Text(idea.Value, "title"),
		"inspiredBy": rest.Text(idea.Value, "id")}
	names := []string{"project", "title", "inspiredBy"}
	if text := rest.Text(idea.Value, "description"); strings.TrimSpace(text) != "" {
		filled["description"] = text
		names = slices.Insert(names, 2, "description")
	}
	if payload == nil {
		schema, from, err := archetypeSchema(ctx, call, archetype, "create")
		if err != nil {
			return err
		}
		takes, err := properties(schema.Value)
		if err != nil {
			return err
		}
		return rest.Schema(call, schema.Raw, []string{"Filled in from the idea: " + listed(names) + ".",
			"Required and missing (put them on stdin): " + listed(missing(schema.Value, takes, filled)) + "."}, from)
	}
	body := merge(filled, object(payload)).(map[string]any)
	body["archetype"] = archetype
	return send(ctx, call, http.MethodPost, root, body)
}
