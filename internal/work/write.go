package work

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// archetypeSchema is what the service takes for an archetype at a door:
// create, update or transition.
func archetypeSchema(ctx context.Context, call *handwritten.Call, archetype, door string) (schema *answer.Value, from string, err error) {
	path := answer.Path(root+"/archetypes/{}/schemas/"+door, archetype)
	if schema, err = get(ctx, call, path); err != nil {
		err = rest.Unsent(err, "The payload's schema comes from the service (GET "+path+"), which could not be read")
	}
	return schema, "From the service: GET " + path, err
}

func printArchetypeSchema(ctx context.Context, call *handwritten.Call, archetype, door string) error {
	schema, from, err := archetypeSchema(ctx, call, archetype, door)
	if err != nil {
		return err
	}
	return rest.Schema(call, schema, nil, from)
}

// send sends the write and shows the item it answers.
func send(ctx context.Context, call *handwritten.Call, method, path string, body any) error {
	written, err := rest.Send(ctx, call, method, projects, path, body)
	if err != nil {
		return err
	}
	return call.Print(written, func() { table(call, []*answer.Value{written}) })
}

// agree refuses a payload that names another value for a field than its option.
func agree(payload *answer.Value, archetype string) error {
	return agreeField(payload, "archetype", "--archetype", archetype)
}

func agreeField(payload *answer.Value, field, option, want string) error {
	if payload == nil || want == "" {
		return nil
	}
	stated := payload.At(field)
	if stated.Null() || strings.EqualFold(strings.TrimSpace(stated.String()), want) {
		return nil
	}
	return failure.Usagef("The payload says %q: %s, and %s says %s. Nothing was sent.",
		field, safetext.Line(stated.JSON()), option, want)
}

func create(ctx context.Context, call *handwritten.Call) error {
	payload, err := rest.Payload(call, true)
	if err != nil {
		return err
	}
	archetype := upper(call, "archetype")
	if payload == nil {
		return printArchetypeSchema(ctx, call, archetype, "create")
	}
	if err := agree(payload, archetype); err != nil {
		return err
	}
	payload.Set("archetype", archetype)
	return send(ctx, call, http.MethodPost, root, payload)
}

// carried are the properties of an item that a transition takes along. The
// target's schema decides which stay.
var carried = []string{"title", "description", "status", "outcome", "ticketType", "impetus", "assignee", "assigneeType", "assigneeId", "supersededBy",
	"repositoryId", "implementingAt", "implementedAt", "acceptanceCriteria"}

// readable are the fields of an item that hold what a property names in the
// form for people. The service takes that form back.
var readable = map[string]string{"supersededBy": "supersededByQualifiedId", "repositoryId": "repositoryName", "parent": "parentQualifiedId"}

func empty() *answer.Value { return answer.Of(map[string]any{}) }

// current is the item as the full state that the transition door takes.
func current(item *answer.Value) *answer.Value {
	now := empty()
	set := func(on *answer.Value, name string) {
		if value := item.At(cmp.Or(readable[name], name)); !value.Null() {
			on.Set(name, value)
		}
	}
	for _, name := range carried {
		set(now, name)
	}
	membership := empty()
	if set(membership, "parent"); len(membership.Names()) > 0 {
		set(membership, "position")
		now.Set("membership", membership)
	}
	return now
}

// merge applies a JSON merge patch (RFC 7396): null removes, an object
// merges, anything else replaces.
func merge(target, patch *answer.Value) *answer.Value {
	if !patch.Object() {
		return patch
	}
	out := without(target, func(name string) bool { return slices.Contains(patch.Names(), name) && patch.At(name).Null() })
	for _, name := range patch.Names() {
		if value := patch.At(name); !value.Null() {
			out.Set(name, merge(target.At(name), value))
		}
	}
	return out
}

// without is a copy of the object that has not the unwanted fields.
func without(of *answer.Value, unwanted func(name string) bool) *answer.Value {
	out := empty()
	if of.Object() {
		for _, name := range of.Names() {
			if !unwanted(name) {
				out.Set(name, of.At(name))
			}
		}
	}
	return out
}

// takes are the properties the schema lists.
func takes(schema *answer.Value) (*answer.Value, error) {
	if of := schema.At("properties"); of.Object() {
		return of, nil
	}
	return nil, failure.Failedf("Nothing was sent. The service's schema lists no properties, so what the target archetype takes cannot be told.")
}

// unslotted are the properties of the state that the target does not have.
func unslotted(takes, state *answer.Value) (out []string) {
	for _, name := range state.Names() {
		if !slices.Contains(takes.Names(), name) {
			out = append(out, name)
		}
	}
	return out
}

// missing are the required properties that the state does not have, those of
// an object as membership.parent.
func missing(schema, state *answer.Value) (out []string) {
	for _, name := range schema.Texts("required") {
		inner := schema.At("properties").At(name).Texts("required")
		value := state.At(name)
		if value.Null() && len(inner) == 0 {
			out = append(out, name)
		}
		if value.Null() || value.Object() {
			for _, field := range inner {
				if value.At(field).Null() {
					out = append(out, name+"."+field)
				}
			}
		}
	}
	return out
}

func transition(ctx context.Context, call *handwritten.Call) error {
	payload, err := rest.Payload(call, true)
	if err != nil {
		return err
	}
	entity, target := call.Text("entity"), upper(call, "archetype")
	switch {
	case call.On("map") && entity+target != "":
		return failure.Usagef("--map takes no --entity and no --archetype: the payload's keys name the items and each state names its archetype. Nothing was sent.")
	case call.On("map"):
		return restate(ctx, call, payload)
	case entity == "":
		return failure.Usagef("Name the entity: --entity <id or qualified id, like qits-100>.")
	case target == "":
		return failure.Usagef("Name the archetype: --archetype <EPIC, TICKET, FEATURE, TASK or ISSUE>.")
	}
	now, err := get(ctx, call, item(call))
	if err != nil {
		return err
	}
	schema, from, err := archetypeSchema(ctx, call, target, "transition")
	if err != nil {
		return err
	}
	slots, err := takes(schema)
	if err != nil {
		return err
	}
	state := current(now)
	if payload == nil {
		notes := []string{"Required and missing (the item does not carry them yet): " + rest.Listed(missing(schema, state)) + "."}
		if dropped := unslotted(slots, state); len(dropped) > 0 {
			notes = append(notes, "Not carried: "+rest.Listed(dropped)+" "+verb(dropped, "has", "have")+" no slot on "+target+".")
		}
		return rest.Schema(call, schema, notes, from)
	}
	expected := func(name string) bool { return name == "expectedAssignee" || name == "expectedAssigneeId" }
	state = without(merge(state, payload), func(name string) bool { return name == "archetype" || expected(name) })
	if err := unnamed(now, slots, payload, state, target); err != nil {
		return err
	}
	if dropped := unslotted(slots, state); len(dropped) > 0 {
		fmt.Fprintf(call.Err, "%s %s no slot on %s and %s not carried.\n", safetext.Line(rest.Listed(dropped)),
			verb(dropped, "has", "have"), safetext.Line(target), verb(dropped, "is", "are"))
		state = without(state, func(name string) bool { return slices.Contains(dropped, name) })
	}
	// They are no properties of the item, so the schema of a target without an assignee has them not.
	for _, name := range payload.Names() {
		if expected(name) {
			state.Set(name, payload.At(name))
		}
	}
	state.Set("archetype", target)
	body := empty()
	body.Set(entity, state)
	written, err := rest.Send(ctx, call, http.MethodPost, projects, transitions(call), body)
	if err != nil {
		return err
	}
	return call.Print(written, func() { table(call, []*answer.Value{written.At(entity)}) }) // keyed as it was asked
}

// unnamed refuses to leave out a repository that nobody asked to clear, for
// the door clears what the request leaves out. The answer has no name of a
// repository that is gone, nor while the git host does not answer.
func unnamed(item, slots, payload, state *answer.Value, target string) error {
	const slot = "repositoryId"
	if !slices.Contains(slots.Names(), slot) || slices.Contains(payload.Names(), slot) || !state.At(slot).Null() {
		return nil
	}
	return failure.Failedf("Nothing was sent. A %s takes a %s, and the platform names no repository for %s: it has none, its repository is gone, or the git host did not answer. "+
		"Try again, or put %q on stdin: the name of a repository of its project (`qits repositories list --project <project>`).", safetext.Line(target), slot, label(item), slot)
}

// transitions is where a transition goes. Only the caller says that it may
// take an item from its holder.
func transitions(call *handwritten.Call) string {
	if call.On("overwriteAssignee") {
		return root + "/transition?overwriteAssignee=true"
	}
	return root + "/transition"
}

func verb(names []string, one, many string) string {
	if len(names) == 1 {
		return one
	}
	return many
}

// restate sends the payload as the whole request.
func restate(ctx context.Context, call *handwritten.Call, payload *answer.Value) error {
	if payload == nil {
		return rest.SpecSchema(ctx, call, projects, http.MethodPost, root+"/transition")
	}
	written, err := rest.Send(ctx, call, http.MethodPost, projects, transitions(call), payload)
	if err != nil {
		return err
	}
	return call.Print(written, func() {
		var items []*answer.Value
		for _, entity := range written.Names() {
			items = append(items, written.At(entity))
		}
		table(call, items)
	})
}

// spawn files a work item from an idea.
func spawn(ctx context.Context, call *handwritten.Call) error {
	payload, err := rest.Payload(call, true)
	if err != nil {
		return err
	}
	archetype, relation := upper(call, "archetype"), upper(call, "relation")
	if err := agree(payload, archetype); err != nil {
		return err
	}
	if err := agreeField(payload, "ideaRelation", "--relation", relation); err != nil {
		return err
	}
	idea, err := get(ctx, call, answer.Path("/projects/api/ideas/{}", call.Text("entity")))
	if err != nil {
		return err
	}
	project, id := idea.Text("projectSlug"), idea.Text("qualifiedId")
	if project == "" || id == "" {
		return failure.Failedf("Nothing was sent. The platform answered the idea without its project's slug or its logical id.")
	}
	filled := empty()
	filled.Set("project", project)
	filled.Set("title", idea.Text("title"))
	if text := idea.Text("description"); strings.TrimSpace(text) != "" {
		filled.Set("description", text)
	}
	filled.Set("inspiredBy", id)
	filled.Set("ideaRelation", cmp.Or(relation, "INSPIRED_BY"))
	if payload == nil {
		schema, from, err := archetypeSchema(ctx, call, archetype, "create")
		if err != nil {
			return err
		}
		if _, err := takes(schema); err != nil {
			return err
		}
		return rest.Schema(call, schema, []string{"Filled in from the idea: " + rest.Listed(filled.Names()) + ".",
			"Required and missing (put them on stdin): " + rest.Listed(missing(schema, filled)) + "."}, from)
	}
	body := merge(filled, payload)
	body.Set("archetype", archetype)
	if relation != "" {
		body.Set("ideaRelation", relation)
	}
	return send(ctx, call, http.MethodPost, root, body)
}
