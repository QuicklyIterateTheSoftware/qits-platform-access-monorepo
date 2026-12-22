// Package toggles is `qits toggles`.
package toggles

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
)

const app = "toggles"

// Commands are all of this package.
func Commands() []handwritten.Command {
	set := operation.Command(app, setRulesText, nil, nil)
	set.Run = setRules
	return []handwritten.Command{
		operation.Command(app, listText, nil, func(call *handwritten.Call, v *answer.Value) {
			var rows [][]string
			for _, t := range v.Items("") {
				rows = append(rows, []string{t.Cell("slug"), t.Cell("declaredDefault"), t.Cell("version"), fmt.Sprint(len(t.Items("rules"))),
					t.Cell("lastUsedAt"), t.Cell("removalTicket")})
			}
			call.Table([]string{"SLUG", "DEFAULT", "VERSION", "RULES", "LAST USED", "REMOVAL TICKET"}, rows)
		}),
		operation.Command(app, showText, nil, show),
		set,
	}
}

func show(call *handwritten.Call, v *answer.Value) {
	for _, field := range [][2]string{{"slug", "slug"}, {"type", "type"}, {"description", "description"}, {"default", "declaredDefault"},
		{"declared", "firstDeclaredAt"}, {"version", "version"}, {"last used", "lastUsedAt"}, {"removal ticket", "removalTicket"}} {
		fmt.Fprintf(call.Out, "%-14s  %s\n", field[0], v.Cell(field[1]))
	}
	var rows [][]string
	for i, rule := range v.Items("rules") {
		matches := "always"
		switch rule.Text("kind") {
		case "USER":
			matches = operation.Cell(rule.At("userSubjects"))
		case "TIME":
			matches = "after " + rule.Cell("afterInstant")
		}
		rows = append(rows, []string{fmt.Sprint(i + 1), rule.Cell("kind"), rule.Cell("value"), matches})
	}
	if len(rows) > 0 {
		fmt.Fprintln(call.Out)
		call.Table([]string{"#", "KIND", "VALUE", "MATCHES"}, rows)
	}
}

const body = `Nothing was sent. set-rules reads the toggle's new rules on stdin, as one JSON object:
{"version": <the version you read>,
 "rules": [{"kind": "USER", "value": true, "userSubjects": ["<sub>"]},
           {"kind": "TIME", "value": true, "afterInstant": "2026-12-01T00:00:00Z"},
           {"kind": "STATIC", "value": false}]}
Rules are tried in order; exactly one STATIC rule, and it is the last.
A person's <sub> is their subject id: ` + "`qits users subjects`" + ` lists them.
` + "`qits toggles show <slug> -o json | jq '{version, rules}'`" + ` prints the current ones in this shape.`

func setRules(ctx context.Context, call *handwritten.Call) error {
	v, err := operation.Ask(ctx, call, app)
	var refused *failure.Error
	switch slug := call.Text("slug"); {
	case errors.Is(err, command.ErrNoBody):
		if call.Line.Missing != nil {
			return call.Line.Missing
		}
		fmt.Fprintln(call.Out, body)
		return nil
	case errors.As(err, &refused):
		said := map[int]string{
			http.StatusNotFound: "No toggle is declared as '" + slug + "': `qits toggles list` lists them.\n",
			http.StatusConflict: "The rules of " + slug + " changed since that version was read: `qits toggles show " + slug + "` has the new version.\n",
		}[refused.Status]
		return &failure.Error{Message: said + refused.Message, Exit: cmp.Or(refused.Exit, failure.Failed), Status: refused.Status}
	case err != nil:
		return err
	}
	return call.Print(v, func() {
		fmt.Fprintf(call.Out, "The rules of %s are replaced: version %s.\n\n", v.Cell("slug"), v.Cell("version"))
		show(call, v)
	})
}
