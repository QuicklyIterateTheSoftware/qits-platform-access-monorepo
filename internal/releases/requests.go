// Package releases is `qits release-request`, `qits parity` and
// `qits signing-keys export`.
package releases

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

// body is what a call sends.
type body map[string]any

// add puts the option in the body, when it is given.
func (b body) add(call *handwritten.Call, keys ...string) body {
	for _, key := range keys {
		if text := call.Text(key); text != "" {
			b[key] = text
		}
	}
	return b
}

func get(ctx context.Context, call *handwritten.Call, path string) (*answer.Value, error) {
	return answer.Get(ctx, call.Platform, "release", path)
}

// send writes to the release service. A nil body sends none.
func send(ctx context.Context, call *handwritten.Call, method, path string, b body) (*answer.Value, error) {
	if b == nil {
		return post(ctx, call, method, path, nil)
	}
	return post(ctx, call, method, path, b)
}

func post(ctx context.Context, call *handwritten.Call, method, path string, with any) (*answer.Value, error) {
	return answer.Call(ctx, call.Platform, platform.Request{App: "release", Method: method, Path: path}, with)
}

// say puts words before the refusals of these statuses.
func say(err error, words map[int]string) error {
	var refused *failure.Error
	if errors.As(err, &refused) && words[refused.Status] != "" {
		return &failure.Error{Message: words[refused.Status] + " " + refused.Message, Exit: refused.Exit, Status: refused.Status}
	}
	return err
}

func status(err error) int {
	var refused *failure.Error
	if errors.As(err, &refused) {
		return refused.Status
	}
	return 0
}

// found is the release request that a command works on.
type found struct {
	project *answer.Value // nil when nobody asked for it
	repoID  string
	request *answer.Value
	name    string // its qualified id, else its uuid
}

// path is below the request: "/withdraw", with a value for each {}.
func (f found) path(below string, values ...string) string {
	return requestPath(f.repoID, f.request.Text("id"), below, values...)
}

func requestPath(repoID, requestID, below string, values ...string) string {
	return answer.Path("/release/api/repositories/{}/release-requests/{}"+below, append([]string{repoID, requestID}, values...)...)
}

func nameOf(request *answer.Value) string {
	if id := request.Text("qualifiedId"); id != "" {
		return id
	}
	return request.Text("id")
}

// find is the request --request names in --repository, else its only open one.
func find(ctx context.Context, call *handwritten.Call) (f found, err error) {
	project, repository, err := resolve.Both(ctx, call.Platform, call.Text("project"), call.Text("repository"))
	if err != nil {
		return f, err
	}
	if wanted := call.Text("request"); wanted != "" {
		f.request, err = resolve.Request(ctx, call.Platform, project, repository, wanted)
	} else {
		f.request, err = resolve.OpenRequest(ctx, call.Platform, repository)
	}
	f.project, f.repoID, f.name = project, repository.Text("id"), nameOf(f.request)
	return f, err
}

func projectID(ctx context.Context, call *handwritten.Call) (id, label string, err error) {
	project, err := resolve.Project(ctx, call.Platform, call.Text("project"))
	return project.Text("id"), resolve.Label(project), err
}

func list(ctx context.Context, call *handwritten.Call) error {
	state, repository, last := call.Text("state"), call.Text("repository"), call.On("last")
	if last && state != "" {
		return failure.Usagef("--last takes no --state: it shows each repository's last release request.")
	}
	var all *answer.Value
	var err error
	scope := ""
	wanted := func(*answer.Value) bool { return true }
	if repository == "" || last {
		id, label, failed := projectID(ctx, call)
		if failed != nil {
			return failed
		}
		scope = "project " + label
		if last {
			all, err = get(ctx, call, answer.Path("/release/api/projects/{}/last-releases", id))
			if repository != "" {
				scope = repository
				wanted = func(r *answer.Value) bool { return r.Text("repoName") == repository || r.Text("repoId") == repository }
			}
		} else {
			all, err = get(ctx, call, answer.Path("/release/api/projects/{}/release-requests", id)+answer.Query("state", state))
		}
	} else {
		_, in, failed := resolve.Both(ctx, call.Platform, call.Text("project"), repository)
		if failed != nil {
			return failed
		}
		scope = in.Text("name")
		all, err = get(ctx, call, answer.Path("/release/api/repositories/{}/release-requests", in.Text("id"))+answer.Query("state", state))
		if state == "" { // the service adds the last 10 of them
			wanted = func(r *answer.Value) bool { return !strings.EqualFold(r.Text("state"), "FINALIZED") }
		}
	}
	if err != nil {
		return err
	}
	limit := len(all.Items("requests"))
	if call.Text("limit") != "" {
		fmt.Sscan(call.Text("limit"), &limit)
	}
	all.Keep("requests", func(r *answer.Value) bool {
		if limit == 0 || !wanted(r) {
			return false
		}
		limit--
		return true
	})
	return call.Print(all, func() {
		requests := all.Items("requests")
		switch {
		case len(requests) > 0 && last:
			call.Table([]string{"ID", "REPOSITORY", "STATE", "VERSION", "ITEMS", "UPDATED"}, rows(requests, func(r *answer.Value) []string {
				return []string{answer.Line(resolve.RequestLabel(r)), r.Cell("repoName"), r.Cell("state"), r.Cell("version"), items(r), r.Cell("updatedAt")}
			}))
		case len(requests) > 0:
			// Who runs and who waits is what a person asks first.
			call.Table([]string{"ID", "REPOSITORY", "QUEUE", "NODE", "NOW", "ENDS", "STATE", "FREEZE", "APPROVAL", "PRIORITY", "ITEMS", "VERSION", "UPDATED"},
				rows(requests, func(r *answer.Value) []string {
					return []string{answer.Line(resolve.RequestLabel(r)), r.Cell("repoName"), queue(r.At("queue")), node(r), now(r), ends(r.At("queue")),
						r.Cell("state"), freezeCell(r), r.Cell("approvalState"), r.Cell("priority"), items(r), r.Cell("version"), r.Cell("updatedAt")}
				}))
		case last:
			fmt.Fprintf(call.Out, "No release requests for %s.\n", scope)
		case state == "":
			fmt.Fprintf(call.Out, "No open release requests for %s.\n", scope)
		default:
			fmt.Fprintf(call.Out, "No release requests in state %s for %s.\n", state, scope)
		}
	})
}

func rows(values []*answer.Value, row func(*answer.Value) []string) (out [][]string) {
	for _, v := range values {
		out = append(out, row(v))
	}
	return out
}

// sources is the body that puts a branch on a request.
func sources(call *handwritten.Call) body {
	b := body{"branch": call.Text("branch")}
	if priority := call.Text("priority"); priority != "" {
		b["priority"] = strings.ToUpper(priority)
	}
	return b
}

// placed prints where the platform put the branch, and the request.
func placed(call *handwritten.Call, said *answer.Value) error {
	return call.Print(said, func() {
		if detail := said.Text("placement.detail"); detail != "" {
			fmt.Fprintln(call.Out, clean(detail))
		}
		card(call, said.At("request"))
	})
}

func create(ctx context.Context, call *handwritten.Call) error {
	_, repository, err := resolve.Both(ctx, call.Platform, call.Text("project"), call.Text("repository"))
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, answer.Path("/release/api/repositories/{}/release-requests", repository.Text("id")), sources(call))
	if err != nil {
		return err
	}
	return placed(call, said)
}

func join(ctx context.Context, call *handwritten.Call) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, f.path("/sources"), sources(call))
	if err != nil {
		words := map[int]string{404: "No such request or branch."}
		if resolve.Closed(f.request) {
			words[409] = fmt.Sprintf("Release request %s is %s and takes no more branches (HTTP 409). Join the next request the platform names, or use `qits release-request create`.",
				f.name, strings.ToUpper(f.request.Text("state")))
		}
		return say(err, words)
	}
	return placed(call, said)
}

func withdraw(ctx context.Context, call *handwritten.Call) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, f.path("/withdraw"), body{}.add(call, "reason"))
	if status(err) == http.StatusConflict {
		state := "RELEASED, FINALIZED, WITHDRAWN or OBSOLETE"
		if resolve.Closed(f.request) {
			state = strings.ToUpper(f.request.Text("state"))
		}
		return failure.Failedf("Release request %s is %s already and cannot be withdrawn (HTTP 409).", f.name, state)
	}
	if err != nil {
		return say(err, map[int]string{404: "No such request."})
	}
	return printed(call, said)
}

// printed is an answer that holds the request.
func printed(call *handwritten.Call, said *answer.Value) error {
	return call.Print(said, func() { card(call, said.At("request")) })
}

func move(ctx context.Context, call *handwritten.Call) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	branch := call.Text("branch")
	said, err := send(ctx, call, http.MethodPost, f.path("/sources/move"), body{"branch": branch, "reason": call.Text("reason")})
	if err != nil {
		err = say(err, map[int]string{
			400: "A move says why: give --reason a sentence (HTTP 400).",
			403: fmt.Sprintf("You may not move %s (HTTP 403): an agent moves only its own branch. Ask the branch's own agent or the delivery desk.", branch),
			404: fmt.Sprintf("No such request, or %s is not a source of %s (HTTP 404).", branch, f.name),
			409: fmt.Sprintf("Release request %s cannot give up %s (HTTP 409).", f.name, branch),
		})
		var refused *failure.Error
		if errors.As(err, &refused) && refused.Status == http.StatusBadRequest {
			refused.Exit = failure.Usage
		}
		return err
	}
	return call.Print(said, func() {
		fmt.Fprintf(call.Out, "%s moved from %s to %s\n", branch, clean(nameOf(said.At("from"))), clean(nameOf(said.At("to"))))
		card(call, said.At("to"))
	})
}

func override(ctx context.Context, call *handwritten.Call) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, f.path("/upstream-overrides"),
		body{"upstreamRequestId": call.Text("upstream")}.add(call, "note"))
	if err != nil {
		return err
	}
	return printed(call, said)
}

func approve(ctx context.Context, call *handwritten.Call) error {
	return decide(ctx, call, "approve", "Approved")
}

func decline(ctx context.Context, call *handwritten.Call) error {
	return decide(ctx, call, "decline", "Declined")
}

// decide judges the fold of --sha, else the one the request is on now.
func decide(ctx context.Context, call *handwritten.Call, verb, done string) error {
	id, _, err := projectID(ctx, call)
	if err != nil {
		return err
	}
	read, err := get(ctx, call, answer.Path("/release/api/projects/{}/release-requests/{}", id, call.Text("request")))
	if err != nil {
		return err
	}
	request := read.At("request")
	f := found{repoID: request.Text("repoId"), request: request, name: nameOf(request)}
	fold := call.Text("sha")
	if fold == "" {
		fold = request.Text("mergedSha")
	}
	if fold == "" {
		return failure.Failedf("Release request %s has not been folded yet, so there is no fold to %s.", f.name, verb)
	}
	if !call.Line.JSON {
		requirements(call, "Requirements before "+verb+":", request)
	}
	// The service says itself who may decide: no general sentence before it.
	said, err := answer.Call(ctx, call.Platform, platform.Request{App: "release", Method: http.MethodPost, Path: f.path("/" + verb),
		Roles: []string{"qits:agent"}}, body{"mergedSha": fold}.add(call, "note", "kind"))
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		holds := ""
		if call.Text("kind") == "REQUEST" {
			holds = " and every later fold of the request"
		}
		fmt.Fprintf(call.Out, "%s %s at %s%s.\n", done, f.name, fold, holds)
		card(call, said.At("request"))
		requirements(call, "Requirements after "+verb+":", said.At("request"))
	})
}

const kinds = "entity-diagram, entity-exposure, screenshot-baselines, cli-tapes, dependency-bump, estate-pins, golden-recordings-maven and golden-recordings-npm"

func regenerate(ctx context.Context, call *handwritten.Call) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	kind, label := strings.ToLower(call.Text("kind")), resolve.RequestLabel(f.request)
	said, err := send(ctx, call, http.MethodPost, f.path("/automations/{}/runs", kind), nil)
	if err != nil {
		return say(err, map[int]string{
			404: fmt.Sprintf("The platform knows no kind '%s' or no release request %s (HTTP 404). The kinds are %s.", kind, f.name, kinds),
			409: fmt.Sprintf("The platform will not run %s on release request %s now (HTTP 409): a run of it may be active already, the request may not be open or have no fold, or bumping may be off. `qits maintenance automations --request %s` shows the kind's state.", kind, f.name, label),
			503: "qits-maintenance cannot be reached or is not set up, so nothing ran (HTTP 503). Try again later.",
			504: fmt.Sprintf("qits-maintenance did not answer in time, so whether %s was started on release request %s is unknown (HTTP 504). `qits maintenance automations --request %s` shows it; do not press again until it says.", kind, f.name, label),
		})
	}
	return call.Print(said, func() {
		fmt.Fprintf(call.Out, "Asked for %s on release request %s: automation job %s\n", kind, f.name, clean(said.Text("id")))
		fmt.Fprintf(call.Out, "The request folds again when the output is committed to maintenance/automations/%s/%s; QA then runs again.\n", kind, f.request.Text("id"))
		fmt.Fprintf(call.Out, "`qits release-request steps --request %[1]s` lists its steps.\n`qits wait release-request %[1]s` waits for the re-fold.\n", f.name)
	})
}

func rerun(ctx context.Context, call *handwritten.Call) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, f.path("/pipeline/{}/rerun", strings.ToUpper(call.Text("phase"))), nil)
	if err != nil {
		return say(err, map[int]string{400: "The phase must be QA, PUBLISH or DEPLOY (HTTP 400).", 404: noRequest(f)})
	}
	return printed(call, said)
}

func noRequest(f found) string { return "No such release request " + f.name + " (HTTP 404)." }

func holdDeploy(ctx context.Context, call *handwritten.Call) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	hold := !call.On("off")
	said, err := send(ctx, call, http.MethodPut, f.path("/deploy-hold"), body{"hold": hold}.add(call, "reason"))
	if err != nil {
		return say(err, map[int]string{404: noRequest(f)})
	}
	return call.Print(said, func() {
		if !said.At("request.deployHold").Null() {
			hold = said.True("request.deployHold")
		}
		if hold {
			fmt.Fprintf(call.Out, "The deploy of %s is held: once it releases, its deployment waits for `qits deployments requests approve`.\n", f.name)
		} else {
			fmt.Fprintf(call.Out, "The deploy of %s is not held: it deploys as soon as it releases.\n", f.name)
		}
		card(call, said.At("request"))
	})
}

func relocate(ctx context.Context, call *handwritten.Call) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	b := body{}.add(call, "target")
	if call.On("force") {
		b["force"] = true
	}
	said, err := send(ctx, call, http.MethodPost, f.path("/relocate"), b)
	if err != nil {
		return say(err, map[int]string{404: noRequest(f), 409: f.name + " does not move now (HTTP 409)."})
	}
	return call.Print(said, func() {
		when := "now"
		if said.True("waitsForStep") {
			when = "once the step that runs ended"
		}
		fmt.Fprintf(call.Out, "%s moves from %s to %s %s.\n", f.name, clean(said.Text("from")), clean(said.Text("to")), when)
		if detail := said.Text("detail"); detail != "" {
			fmt.Fprintln(call.Out, clean(detail))
		}
		fmt.Fprintf(call.Out, "Follow it:  qits release-request --project %s steps --request %s\n", resolve.Label(f.project), f.name)
	})
}

// read is a command that shows one document of the request.
func read(ctx context.Context, call *handwritten.Call, below string, show func(found, *answer.Value)) error {
	f, err := find(ctx, call)
	if err != nil {
		return err
	}
	said, err := get(ctx, call, f.path(below))
	if err != nil {
		return err
	}
	return call.Print(said, func() { show(f, said) })
}

func dependencies(ctx context.Context, call *handwritten.Call) error {
	return read(ctx, call, "/dependency-changes", func(_ found, said *answer.Value) {
		var table [][]string
		for _, d := range said.Items("dependencies") {
			row := []string{d.Cell("manifestPath"), d.Cell("name"), d.Cell("from") + " → " + d.Cell("to")}
			versions := d.Items("versions")
			if len(versions) == 0 {
				table = append(table, append(row, "-", "-", "-"))
			}
			for _, v := range versions {
				tickets := "(unread)"
				if v.Text("ticketsRead") != "false" {
					tickets = joined(" ", v.Items("tickets"), "qualifiedId")
				}
				table = append(table, append(slices.Clone(row), v.Cell("version"), v.Cell("releaseRequestQualifiedId"), tickets))
			}
		}
		if len(table) == 0 {
			fmt.Fprintln(call.Out, "No dependency changes on this release request's fold.")
		} else {
			call.Table([]string{"MANIFEST", "DEPENDENCY", "FROM → TO", "VERSION", "RELEASE REQUEST", "TICKETS"}, table)
		}
		if detail := said.Text("detail"); detail != "" {
			fmt.Fprintln(call.Out, clean(detail))
		}
	})
}

func builds(ctx context.Context, call *handwritten.Call) error {
	return read(ctx, call, "/builds", func(_ found, said *answer.Value) { showBuilds(call, said.Items("folds")) })
}

func parity(ctx context.Context, call *handwritten.Call) error {
	return read(ctx, call, "/reports", func(f found, said *answer.Value) { parityReport(call, resolve.RequestLabel(f.request), said) })
}
