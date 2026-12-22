package work

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// outcomes say why an item was dropped.
var outcomes = []any{"DUPLICATE", "RESOLVED_ELSEWHERE", "SUPERSEDED", "OBSOLETE", "INVALID", "WONT_DO"}

func status(ctx context.Context, call *handwritten.Call) error {
	payload, err := rest.Payload(call, true)
	if err != nil {
		return err
	}
	now, err := get(ctx, call, item(call))
	if err != nil {
		return err
	}
	registry, err := get(ctx, call, root+"/archetypes")
	if err != nil {
		return err
	}
	archetype := now.Text("archetype")
	var declared *answer.Value
	for _, one := range registry.Items("archetypes") {
		if declared == nil && one.Text("archetype") == archetype {
			declared = one
		}
	}
	if len(declared.Items("lifecycle")) == 0 {
		return failure.Usagef("%s is a %s, and the service's archetype registry gives it no lifecycle, so no status. Nothing was sent.",
			safetext.Line(cmp.Or(now.Text("qualifiedId"), call.Text("entity"))), safetext.Line(archetype))
	}
	if payload != nil {
		return send(ctx, call, http.MethodPost, item(call)+"/status", payload)
	}
	from := now.Text("status")
	targets := []string{}
	for _, move := range declared.At("transitions").Items(from) {
		targets = append(targets, cmp.Or(move.String(), move.Text("to")))
	}
	open := "none"
	if len(targets) > 0 {
		open = rest.Listed(targets)
	}
	notes := []string{"Current status: " + from + ". Open moves: " + open + "."}
	if slices.Contains(targets, "DROPPED") {
		notes = append(notes, `DROPPED takes "outcome"; DUPLICATE, RESOLVED_ELSEWHERE and SUPERSEDED also take "supersededBy", the other item.`+
			" Do not drop work merely because it is hard or stale: block it instead.")
	}
	schema, err := answer.Parse([]byte(statusSchema(archetype+" status move from "+from, targets)))
	if err != nil {
		return err
	}
	return rest.Schema(call, schema, notes, "From the service: GET "+root+"/archetypes, the moves of "+archetype+" from "+from+".")
}

// statusSchema is the body of a move: one of the open targets. Into DROPPED it
// needs an outcome, and with some outcomes the other item.
func statusSchema(title string, targets []string) string {
	fields, rules := "", ""
	if slices.Contains(targets, "DROPPED") {
		fields, rules = dropFields, dropRules
	}
	return `{"title":` + answer.Of(title).JSON() + `,"type":"object","properties":{"target":{"enum":` +
		answer.Of(targets).JSON() + `}` + fields + `},"required":["target"],"additionalProperties":false` + rules + `}`
}

const (
	dropFields = `,"outcome":{"type":"string","description":"Why the item is dropped; only with target DROPPED, and required there.` +
		` DUPLICATE: another item asks for the same thing. RESOLVED_ELSEWHERE: another item's change already resolved it.` +
		` SUPERSEDED: a successor replaced it. OBSOLETE: the subject went away by itself. INVALID: it never was a problem.` +
		` WONT_DO: a decision was taken not to do it (scratch and probe items too). Not because it is hard or stale: block it instead.",` +
		`"enum":["DUPLICATE","RESOLVED_ELSEWHERE","SUPERSEDED","OBSOLETE","INVALID","WONT_DO"]},` +
		`"supersededBy":{"type":"string","description":"The other item, a qualified id or an id: required with DUPLICATE,` +
		` RESOLVED_ELSEWHERE and SUPERSEDED, refused with any other outcome or move."}`
	dropRules = `,"allOf":[{"if":{"properties":{"target":{"const":"DROPPED"}}},"then":{"required":["outcome"]},` +
		`"else":{"not":{"anyOf":[{"required":["outcome"]},{"required":["supersededBy"]}]}}},` +
		`{"if":{"properties":{"outcome":{"enum":["DUPLICATE","RESOLVED_ELSEWHERE","SUPERSEDED"]}},"required":["outcome"]},` +
		`"then":{"required":["supersededBy"]},"else":{"not":{"required":["supersededBy"]}}}]`
)
