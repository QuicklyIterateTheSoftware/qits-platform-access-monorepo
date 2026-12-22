package work

import (
	"context"
	"fmt"
	"net/http"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	specRoom    = "/projects/api/refinements/{id}"
	specImages  = specRoom + "/prompt-attachments"
	specDesigns = specRoom + "/designs"
)

// room is the path of the item's refinement room. The routes take the room's
// id only. tail says what it means that there is none.
func room(ctx context.Context, call *handwritten.Call, tail string) (string, error) {
	answer, err := rest.Get(ctx, call, projects, item(call)+"/refinement")
	if err != nil {
		return "", err
	}
	id := rest.Text(answer.Value, "refinement.id")
	if id == "" {
		return "", failure.Failedf("No refinement is open for %s%s.", safetext.Line(rest.Option(call, "entity")), tail)
	}
	return "/projects/api/refinements/" + rest.Segment(id), nil
}

// inRoom calls an operation of the item's room.
func inRoom(ctx context.Context, call *handwritten.Call, method, path string, body any) (rest.Answer, error) {
	at, err := room(ctx, call, "")
	if err != nil {
		return rest.Answer{}, err
	}
	return rest.Send(ctx, call, method, projects, at+path, body)
}

func openRoom(ctx context.Context, call *handwritten.Call) error {
	opened, err := rest.Send(ctx, call, http.MethodPost, projects, item(call)+"/refinement", nil)
	if err != nil {
		return err
	}
	id := rest.Text(opened.Value, "refinement.id")
	if id == "" {
		return failure.Failedf("The platform answered the open with no room.")
	}
	answer, err := rest.Send(ctx, call, http.MethodPost, projects, "/projects/api/refinements/"+rest.Segment(id)+"/ensure-container", nil)
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) {
		showRoom(call, value)
		rest.Say(call, "\nTechnical process: %s", rest.Text(value, "technicalProcessId"))
	})
}

func showRoom(call *handwritten.Call, value any) {
	of, _ := rest.At(value, "refinement").(entry)
	rest.Table(call, []rest.Row{{"id": of["id"], "entity": of["entityId"], "label": of["label"], "status": of["runtimeStatus"],
		"desk": of["deskStatus"]}}, "id", "entity", "label", "status", "?desk")
}

func discardRoom(ctx context.Context, call *handwritten.Call) error {
	return remove(ctx, call, http.MethodPost, "/discard", "Discarded the refinement room of %s.", rest.Option(call, "entity"))
}

func discardPrompt(ctx context.Context, call *handwritten.Call) error {
	return remove(ctx, call, http.MethodDelete, "/prompt-draft", "Discarded the prompt of the refinement room of %s.", rest.Option(call, "entity"))
}

func deleteImage(ctx context.Context, call *handwritten.Call) error {
	id := rest.Option(call, "image")
	return remove(ctx, call, http.MethodDelete, "/prompt-attachments/"+rest.Segment(id), "Deleted image %s.", id)
}

// remove takes something away and says so.
func remove(ctx context.Context, call *handwritten.Call, method, path, done, what string) error {
	answer, err := inRoom(ctx, call, method, path, nil)
	if err != nil {
		return err
	}
	return answer.Print(call, func(any) { rest.Say(call, done, what) })
}

func session(verb string) func(context.Context, *handwritten.Call) error {
	return func(ctx context.Context, call *handwritten.Call) error {
		answer, err := inRoom(ctx, call, http.MethodPost, "/"+verb, nil)
		if err != nil {
			return err
		}
		return answer.Print(call, func(value any) { showRoom(call, value) })
	}
}

func showPrompt(ctx context.Context, call *handwritten.Call) error {
	answer, err := inRoom(ctx, call, http.MethodGet, "/prompt-draft", nil)
	if err != nil {
		return err
	}
	return answer.Print(call, draft(call))
}

// draft shows the room's prompt, the editor's document.
func draft(call *handwritten.Call) func(any) {
	return func(value any) {
		of, ok := rest.At(value, "draft").(entry)
		if !ok {
			rest.Say(call, "The room has no saved prompt.")
			return
		}
		rest.Fields(call, rest.Row{"version": of["promptVersion"], "updated": of["updatedAt"]}, "version", "updated")
		fmt.Fprintln(call.Out)
		rest.Lines(call, "", rest.Text(of, "content"))
	}
}

// put sends stdin to the room, or prints the schema of what it takes.
func put(ctx context.Context, call *handwritten.Call, method, path, spec, tail string, show func(any)) error {
	body, err := call.Line.Body(call.In, call.Terminal)
	if err != nil {
		return err
	}
	if body == nil {
		return rest.SpecSchema(ctx, call, projects, method, spec)
	}
	at, err := room(ctx, call, tail)
	if err != nil {
		return err
	}
	answer, err := rest.Send(ctx, call, method, projects, at+path, body)
	if err != nil {
		return err
	}
	return answer.Print(call, show)
}

func savePrompt(ctx context.Context, call *handwritten.Call) error {
	return put(ctx, call, http.MethodPut, "/prompt-draft", specRoom+"/prompt-draft", "", draft(call))
}

func addImage(ctx context.Context, call *handwritten.Call) error {
	return put(ctx, call, http.MethodPost, "/prompt-attachments", specImages, "", image(call))
}

func replaceImage(ctx context.Context, call *handwritten.Call) error {
	return put(ctx, call, http.MethodPut, "/prompt-attachments/"+rest.Segment(rest.Option(call, "image")),
		specImages+"/{attachmentId}", "", image(call))
}

func image(call *handwritten.Call) func(any) {
	return func(value any) {
		i, _ := value.(entry)
		images(call, []entry{i})
	}
}

func images(call *handwritten.Call, list []entry) {
	var rows []rest.Row
	for _, i := range list {
		rows = append(rows, rest.Row{"id": i["id"], "label": i["label"], "source": i["source"], "type": i["mimeType"],
			"in use": i["inUse"], "added": i["createdAt"]})
	}
	rest.Table(call, rows, "id", "label", "source", "type", "in use", "added")
}

func listImages(ctx context.Context, call *handwritten.Call) error {
	answer, err := inRoom(ctx, call, http.MethodGet, "/prompt-attachments", nil)
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) { images(call, rest.Objects(value, "attachments")) })
}

const noDesigns = ", so it has no designs"

func design(ctx context.Context, call *handwritten.Call, method, path string) (rest.Answer, error) {
	at, err := room(ctx, call, noDesigns)
	if err != nil {
		return rest.Answer{}, err
	}
	return rest.Send(ctx, call, method, projects, at+"/designs"+path, nil)
}

func listDesigns(ctx context.Context, call *handwritten.Call) error {
	answer, err := design(ctx, call, http.MethodGet, "")
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) {
		var rows []rest.Row
		for _, d := range rest.Objects(value, "designs") {
			rows = append(rows, rest.Row{"id": d["id"], "title": d["title"], "version": d["version"], "bytes": d["htmlBytes"],
				"in dossier": d["inUse"], "updated": d["updatedAt"]})
		}
		rest.Table(call, rows, "id", "title", "version", "bytes", "in dossier", "updated")
	})
}

func showDesign(call *handwritten.Call) func(any) {
	return func(value any) {
		d, _ := value.(entry)
		rest.Fields(call, d, "id", "title", "version", "htmlBytes", "updatedAt")
	}
}

func getDesign(ctx context.Context, call *handwritten.Call) error {
	answer, err := design(ctx, call, http.MethodGet, "/"+rest.Segment(rest.Option(call, "design")))
	if err != nil {
		return err
	}
	return answer.Print(call, func(value any) {
		showDesign(call)(value)
		fmt.Fprintln(call.Out)
		rest.Lines(call, "", rest.Text(value, "html"))
	})
}

func putDesign(ctx context.Context, call *handwritten.Call) error {
	if id := rest.Option(call, "design"); id != "" {
		return put(ctx, call, http.MethodPut, "/designs/"+rest.Segment(id), specDesigns+"/{designId}", noDesigns, showDesign(call))
	}
	return put(ctx, call, http.MethodPost, "/designs", specDesigns, noDesigns, showDesign(call))
}

func deleteDesign(ctx context.Context, call *handwritten.Call) error {
	id := rest.Option(call, "design")
	answer, err := design(ctx, call, http.MethodDelete, "/"+rest.Segment(id))
	if err != nil {
		return err
	}
	return answer.Print(call, func(any) { rest.Say(call, "Deleted design %s.", id) })
}
