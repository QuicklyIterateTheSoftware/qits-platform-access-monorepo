package work

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

const specRoom = "/projects/api/refinements/{id}"

// inRoom calls an operation of the item's refinement room. The routes take
// the room's id only.
func inRoom(ctx context.Context, call *handwritten.Call, method, path string, body any) (*answer.Value, error) {
	means := ""
	if strings.HasPrefix(path, "/designs") {
		means = ", so it has no designs"
	}
	id, err := resolve.Room(ctx, call.Platform, call.Text("entity"), means)
	if err != nil {
		return nil, err
	}
	return rest.Send(ctx, call, method, projects, answer.Path("/projects/api/refinements/{}", id)+path, body)
}

func openRoom(ctx context.Context, call *handwritten.Call) error {
	opened, err := rest.Send(ctx, call, http.MethodPost, projects, item(call)+"/refinement", nil)
	if err != nil {
		return err
	}
	id := opened.Text("refinement.id")
	if id == "" {
		return failure.Failedf("The platform answered the open with no room.")
	}
	brought, err := rest.Send(ctx, call, http.MethodPost, projects, answer.Path("/projects/api/refinements/{}/ensure-container", id), nil)
	if err != nil {
		return err
	}
	return call.Print(brought, func() {
		showRoom(call, brought)
		rest.Say(call, "\nTechnical process: %s", brought.Text("technicalProcessId"))
	})
}

func showRoom(call *handwritten.Call, v *answer.Value) {
	r := v.At("refinement")
	rest.Table(call, []string{"ID", "ENTITY", "LABEL", "STATUS", "?DESK"},
		[][]string{{r.Text("id"), r.Text("entityId"), r.Text("label"), r.Text("runtimeStatus"), r.Text("deskStatus")}})
}

// session starts or stops the room's agent session.
func session(verb string) func(context.Context, *handwritten.Call) error {
	return func(ctx context.Context, call *handwritten.Call) error {
		answered, err := inRoom(ctx, call, http.MethodPost, "/"+verb, nil)
		if err != nil {
			return err
		}
		return call.Print(answered, func() { showRoom(call, answered) })
	}
}

func discardRoom(ctx context.Context, call *handwritten.Call) error {
	return remove(ctx, call, http.MethodPost, "/discard", "Discarded the refinement room of %s.", call.Text("entity"))
}

func discardPrompt(ctx context.Context, call *handwritten.Call) error {
	return remove(ctx, call, http.MethodDelete, "/prompt-draft", "Discarded the prompt of the refinement room of %s.", call.Text("entity"))
}

func deleteImage(ctx context.Context, call *handwritten.Call) error {
	id := call.Text("image")
	return remove(ctx, call, http.MethodDelete, answer.Path("/prompt-attachments/{}", id), "Deleted image %s.", id)
}

func deleteDesign(ctx context.Context, call *handwritten.Call) error {
	id := call.Text("design")
	return remove(ctx, call, http.MethodDelete, answer.Path("/designs/{}", id), "Deleted design %s.", id)
}

// remove takes something away and says so.
func remove(ctx context.Context, call *handwritten.Call, method, path, done, what string) error {
	answered, err := inRoom(ctx, call, method, path, nil)
	if err != nil {
		return err
	}
	return call.Print(answered, func() { rest.Say(call, done, what) })
}

// read shows what the room answers at the path.
func read(path string, show func(*handwritten.Call, *answer.Value)) func(context.Context, *handwritten.Call) error {
	return func(ctx context.Context, call *handwritten.Call) error {
		answered, err := inRoom(ctx, call, http.MethodGet, path, nil)
		if err != nil {
			return err
		}
		return call.Print(answered, func() { show(call, answered) })
	}
}

// put sends stdin to the room, or prints the schema of what it takes.
func put(ctx context.Context, call *handwritten.Call, method, path, spec string, show func(*handwritten.Call, *answer.Value)) error {
	body, err := rest.Payload(call, false)
	if err != nil {
		return err
	}
	if body == nil {
		return rest.SpecSchema(ctx, call, projects, method, specRoom+spec)
	}
	written, err := inRoom(ctx, call, method, path, body)
	if err != nil {
		return err
	}
	return call.Print(written, func() { show(call, written) })
}

// showPrompt shows the room's prompt, the editor's document.
func showPrompt(call *handwritten.Call, v *answer.Value) {
	draft := v.At("draft")
	if !draft.Object() {
		rest.Say(call, "The room has no saved prompt.")
		return
	}
	rest.Fields(call, "version", draft.Text("promptVersion"), "updated", draft.Text("updatedAt"))
	fmt.Fprintln(call.Out)
	rest.Lines(call, "", draft.Text("content"))
}

func savePrompt(ctx context.Context, call *handwritten.Call) error {
	return put(ctx, call, http.MethodPut, "/prompt-draft", "/prompt-draft", showPrompt)
}

func addImage(ctx context.Context, call *handwritten.Call) error {
	return put(ctx, call, http.MethodPost, "/prompt-attachments", "/prompt-attachments", showImage)
}

func replaceImage(ctx context.Context, call *handwritten.Call) error {
	return put(ctx, call, http.MethodPut, answer.Path("/prompt-attachments/{}", call.Text("image")),
		"/prompt-attachments/{attachmentId}", showImage)
}

func showImage(call *handwritten.Call, image *answer.Value) { images(call, []*answer.Value{image}) }

func showImages(call *handwritten.Call, v *answer.Value) { images(call, v.Items("attachments")) }

func images(call *handwritten.Call, list []*answer.Value) {
	var rows [][]string
	for _, i := range list {
		rows = append(rows, []string{i.Text("id"), i.Text("label"), i.Text("source"), i.Text("mimeType"),
			rest.Yes(i.True("inUse")), i.Text("createdAt")})
	}
	rest.Table(call, []string{"ID", "LABEL", "SOURCE", "TYPE", "IN USE", "ADDED"}, rows)
}

func showDesigns(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, d := range v.Items("designs") {
		rows = append(rows, []string{d.Text("id"), d.Text("title"), d.Text("version"), d.Text("htmlBytes"),
			rest.Yes(d.True("inUse")), d.Text("updatedAt")})
	}
	rest.Table(call, []string{"ID", "TITLE", "VERSION", "BYTES", "IN DOSSIER", "UPDATED"}, rows)
}

func showDesign(call *handwritten.Call, d *answer.Value) {
	rest.Fields(call, "id", d.Text("id"), "title", d.Text("title"), "version", d.Text("version"), "bytes", d.Text("htmlBytes"),
		"updated", d.Text("updatedAt"))
	if html := d.Text("html"); html != "" { // a write answers without it
		fmt.Fprintln(call.Out)
		rest.Lines(call, "", html)
	}
}

func getDesign(ctx context.Context, call *handwritten.Call) error {
	return read(answer.Path("/designs/{}", call.Text("design")), showDesign)(ctx, call)
}

func putDesign(ctx context.Context, call *handwritten.Call) error {
	if id := call.Text("design"); id != "" {
		return put(ctx, call, http.MethodPut, answer.Path("/designs/{}", id), "/designs/{designId}", showDesign)
	}
	return put(ctx, call, http.MethodPost, "/designs", "/designs", showDesign)
}
