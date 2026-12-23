package work

import (
	"context"
	"fmt"
	"net/http"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

// putDesign adds a design to the item's refinement room, or rewrites the one
// --design names. With nothing on stdin it prints the schema of what it takes.
func putDesign(ctx context.Context, call *handwritten.Call) error {
	method, path := http.MethodPost, "/designs"
	spec, id := path, call.Text("design")
	if id != "" {
		method, path, spec = http.MethodPut, answer.Path("/designs/{}", id), "/designs/{designId}"
	}
	body, err := rest.Payload(call, false)
	if err != nil {
		return err
	}
	if body == nil {
		return rest.SpecSchema(ctx, call, projects, method, "/projects/api/refinements/{id}"+spec)
	}
	design, err := rest.Send(ctx, call, method, projects, answer.Path("/projects/api/refinements/{}", call.Text("entity"))+path, body)
	if err != nil {
		return err
	}
	return call.Print(design, func() {
		rest.Fields(call, "id", design.Text("id"), "title", design.Text("title"), "version", design.Text("version"),
			"bytes", design.Text("htmlBytes"), "updated", design.Text("updatedAt"))
		if html := design.Text("html"); html != "" { // the service leaves it out of a write's answer
			fmt.Fprintln(call.Out)
			rest.Lines(call, "", html)
		}
	})
}
