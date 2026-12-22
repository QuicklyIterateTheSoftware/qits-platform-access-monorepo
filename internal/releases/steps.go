package releases

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

// queue is where a request or a step stands: RUNNING, NEXT #n, WAITING, FINISHED.
func queue(q *answer.Value) string {
	group := strings.ToUpper(q.Cell("group"))
	if group == "NEXT" && !q.At("position").Null() {
		return group + " #" + q.Text("position")
	}
	return group
}

func ends(q *answer.Value) string {
	if at := when(q, "predictedFinishAt"); at != "" {
		return "~" + at
	}
	return "-"
}

// node is where a request runs, with the release memory it holds and asks for.
func node(request *answer.Value) string {
	p := request.At("placement")
	name := p.Text("node")
	if name == "" {
		name = p.Text("targetId")
	}
	held, asked := p.Int("memoryMb"), p.Int("requestedMb")
	switch {
	case asked > held:
		name += fmt.Sprintf(" %d->%d MB", held, asked)
	case !p.At("memoryMb").Null():
		name += fmt.Sprintf(" %d MB", held)
	}
	return answer.Dash(answer.Line(name))
}

// now is what a request runs or waits for.
func now(request *answer.Value) string {
	p := request.At("placement")
	text := p.Text("wait")
	if text != "" {
		text = about(about(text, " on ", p.Text("waitNode")), ": ", p.Text("detail"))
	} else if text = stepName(p); text != "" {
		text = about(text, " since ", when(p, "since"))
	} else {
		text = request.Text("queue.reason")
	}
	return answer.Dash(answer.Line(text))
}

// stepName is PHASE/step.
func stepName(step *answer.Value) string {
	return strings.Trim(step.Text("phase")+"/"+step.Text("step"), "/")
}

func ended(step *answer.Value) bool {
	if group := step.Text("queue.group"); group != "" {
		return strings.EqualFold(group, "FINISHED")
	}
	return step.Text("finishedAt") != ""
}

func stepState(step *answer.Value) string {
	if attempt := step.Int("attempt"); attempt > 1 {
		return fmt.Sprintf("%s #%d", step.Text("state"), attempt)
	}
	return step.Text("state")
}

func stepTarget(step *answer.Value) string {
	if name := step.Text("targetName"); name != "" {
		return name
	}
	return step.Text("targetId")
}

// stepMemory is held/asked.
func stepMemory(step *answer.Value) string {
	if step.At("memoryMb").Null() {
		return "-"
	}
	return fmt.Sprintf("%d/%s", step.Int("memoryHeldMb"), step.Text("memoryMb"))
}

func took(step *answer.Value) string {
	usual := ""
	if !step.At("expectedSeconds").Null() {
		usual = "~" + duration(step.Int("expectedSeconds"))
	}
	if step.At("durationSeconds").Null() {
		if usual == "" {
			return "-"
		}
		return usual + " usually"
	}
	text := duration(step.Int("durationSeconds"))
	if !ended(step) {
		text += " so far"
	}
	return about(text, " / ", usual)
}

func duration(seconds int64) string {
	seconds = max(0, seconds)
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%dm%02ds", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%dh%02dm", seconds/3600, seconds%3600/60)
}

// reason is why a step waits, was skipped or failed.
func reason(step *answer.Value) string {
	text := step.Text("queue.reason")
	switch {
	case text != "":
	case step.Text("state") == "SKIPPED":
		text = step.Text("detail")
	default:
		text = step.Text("failure")
		if step.True("oomKilled") && text != "MEMORY" {
			text = strings.TrimPrefix(text+", killed for memory", ", ")
		}
	}
	return answer.Dash(answer.Line(text))
}

func job(step *answer.Value) string {
	text := step.Text("jobId")
	if text == "" {
		return "-"
	}
	kind := step.Text("worktreeKind")
	switch kind {
	case "FOLD", "RELEASE", "RELEASE_COMMIT":
		text += " " + strings.ToLower(strings.ReplaceAll(kind, "_", " "))
	default:
		text = about(text, " ", step.Text("worktree"))
	}
	return answer.Line(about(text, " in ", strings.ToLower(step.Text("place"))))
}

func steps(ctx context.Context, call *handwritten.Call) error {
	id, label, err := projectID(ctx, call)
	if err != nil {
		return err
	}
	all, err := get(ctx, call, answer.Path("/release/api/projects/{}/steps", id)+answer.Query(
		"state", strings.ToUpper(strings.ReplaceAll(call.Text("state"), " ", "")), "repository", call.Text("repository"),
		"request", call.Text("request"), "limit", call.Text("limit")))
	if err != nil {
		return say(err, map[int]string{400: "The release service does not know that --state or --limit (HTTP 400)."})
	}
	return call.Print(all, func() {
		if len(all.Items("steps")) == 0 {
			fmt.Fprintf(call.Out, "No steps of project %s match.\n", label)
			return
		}
		// The TUI offers the first column as the step ids.
		call.Table([]string{"ID", "QUEUE", "REQUEST", "REPOSITORY", "STEP", "STATE", "EXIT", "TARGET", "MEMORY MB", "SINCE", "TOOK", "ENDS", "REASON", "JOB"},
			rows(all.Items("steps"), func(s *answer.Value) []string {
				since, end := s.Cell("startedAt"), ends(s.At("queue"))
				if since == "-" {
					since = s.Cell("queuedAt")
				}
				if ended(s) {
					end = s.Cell("finishedAt")
				}
				return []string{s.Cell("id"), queue(s.At("queue")), s.Cell("requestQualifiedId"), s.Cell("repository"), answer.Dash(answer.Line(stepName(s))),
					answer.Line(stepState(s)), s.Cell("exitCode"), answer.Dash(answer.Line(stepTarget(s))), stepMemory(s), since, took(s), end, reason(s), job(s)}
			}))
		if counts := all.At("counts"); counts.Object() {
			stopped := ""
			if !counts.At("stopped").Null() {
				stopped = counts.Text("stopped") + " stopped, "
			}
			fmt.Fprintf(call.Out, "\n%d running, %d next, %d waiting, %s%d finished shown.\n",
				counts.Int("running"), counts.Int("next"), counts.Int("waiting"), stopped, counts.Int("finished"))
		}
	})
}

// run is one step run of the project.
type run struct {
	call      *handwritten.Call
	projectID string
	project   string // its label
	id        string
	answer    *answer.Value
}

func (r *run) step() *answer.Value { return r.answer.At("step") }

func (r *run) path(below string) string {
	return requestPath(r.step().Text("repoId"), r.step().Text("requestId"), "/steps/{}"+below, r.id)
}

// read asks for the step again.
func (r *run) read(ctx context.Context) (err error) {
	r.answer, err = get(ctx, r.call, answer.Path("/release/api/projects/{}/steps/{}", r.projectID, r.id))
	return err
}

func findStep(ctx context.Context, call *handwritten.Call) (*run, error) {
	number, err := strconv.ParseInt(call.Text("step-id"), 10, 64)
	if err != nil || number < 1 {
		return nil, failure.Usagef("A step id is a whole number, as `steps` shows it in its ID column; '%s' is not one.", call.Text("step-id"))
	}
	r := &run{call: call, id: fmt.Sprint(number)}
	if r.projectID, r.project, err = projectID(ctx, call); err != nil {
		return nil, err
	}
	err = r.read(ctx)
	if status(err) == http.StatusNotFound {
		return nil, failure.Failedf("Project %[1]s has no step %[2]s (HTTP 404). `qits release-request --project %[1]s steps` lists them.", r.project, r.id)
	}
	return r, err
}

func showStep(call *handwritten.Call, s *answer.Value) {
	fmt.Fprintf(call.Out, "Step %s  %s\n", clean(s.Text("id")), clean(stepName(s)))
	killed, target, held := "", s.Text("targetName"), strings.TrimPrefix(stepMemory(s), "-")
	if s.True("oomKilled") {
		killed = "yes"
	}
	if id := s.Text("targetId"); target == "" {
		target = id
	} else if id != "" {
		target += " (" + id + ")"
	}
	if held != "" {
		held += " (held/asked)"
	}
	worktree := strings.TrimSpace(s.Text("worktreeKind") + " " + s.Text("worktree"))
	if move := s.Text("generation"); move != "" {
		worktree += " (move " + move + ")"
	}
	rest.Given(call, "queue", strings.TrimPrefix(queue(s.At("queue")), "-"), "waits for", s.Text("queue.reason"), "state", stepState(s), "exit code", s.Text("exitCode"),
		"killed for memory", killed, "failure", s.Text("failure"), "detail", s.Text("detail"),
		"request", fmt.Sprintf("%s %s (%s)", s.Text("requestQualifiedId"), s.Text("requestState"), s.Text("requestId")),
		"repository", s.Text("repository"), "worktree", worktree, "job", strings.TrimPrefix(job(s), "-"), "position", s.Text("position"), "owner", s.Text("owner"),
		"commit", s.Text("sha"), "target", target, "memory MB", held, "queued", when(s, "queuedAt"), "started", when(s, "startedAt"),
		"finished", when(s, "finishedAt"), "took", strings.TrimPrefix(took(s), "-"), "predicted start", when(s, "queue.predictedStartAt"),
		"predicted end", when(s, "queue.predictedFinishAt"), "log", s.Text("logPath"))
}

func step(ctx context.Context, call *handwritten.Call) error {
	logs, follows := call.On("logs"), call.On("follow")
	switch {
	case follows && call.Line.JSON:
		return failure.Usagef("--follow prints log lines; it takes no -o json. Use --logs -o json.")
	case follows && call.Platform.Handed != "":
		return failure.Usagef("--follow runs until the step ends, and a tool call cannot stream: use --logs, or run --follow in a terminal.")
	}
	r, err := findStep(ctx, call)
	if err != nil {
		return err
	}
	if call.Line.JSON {
		if logs {
			var text strings.Builder
			source, cut, err := r.log(ctx, func(page string) { text.WriteString(page) })
			if err != nil {
				return err
			}
			log := answer.Of(map[string]any{})
			log.Set("source", source)
			log.Set("text", text.String())
			log.Set("cut", cut)
			r.answer.Set("log", log)
		}
		return call.Print(r.answer, nil)
	}
	showStep(call, r.step())
	switch {
	case follows:
		return follow(ctx, r)
	case logs:
		return r.printLog(ctx)
	case strings.EqualFold(r.step().Text("state"), "FAILED"):
		r.printTail(ctx)
	}
	return nil
}

func cancelStep(ctx context.Context, call *handwritten.Call) error {
	r, err := findStep(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, r.path("/cancel"), body{}.add(call, "reason"))
	if status(err) == http.StatusServiceUnavailable {
		return failure.Failedf("The checkout of step %s's request is busy; ask again in a moment (HTTP 503).", r.id)
	}
	if err != nil {
		return say(err, map[int]string{409: "Step " + r.id + " has ended, or is a publish step, which is left to finish (HTTP 409).", 404: noStep(r)})
	}
	return call.Print(said, func() {
		fmt.Fprintf(call.Out, "Step %s is cancelled.\n", r.id)
		showStep(call, said.At("step"))
	})
}

func noStep(r *run) string { return "No such step " + r.id + " (HTTP 404)." }

func rerunStep(ctx context.Context, call *handwritten.Call) error {
	r, err := findStep(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, r.path("/rerun"), nil)
	if err != nil {
		return say(err, map[int]string{409: "Step " + r.id + " cannot run again now (HTTP 409).", 404: noStep(r)})
	}
	return call.Print(said, func() {
		fmt.Fprintf(call.Out, "Step %s runs again: scope %s.%s\n", r.id, clean(said.Text("scope")), about("", " ", clean(said.Text("detail"))))
		fmt.Fprintf(call.Out, "Follow it:  qits release-request --project %s steps --request %s\n", r.project, clean(r.step().Text("requestQualifiedId")))
		showStep(call, said.At("step"))
	})
}

func preparers(ctx context.Context, call *handwritten.Call) error {
	all, err := get(ctx, call, "/release/api/preparers")
	if err != nil {
		return say(err, map[int]string{503: "The release service cannot read the preparers now; ask again in a moment (HTTP 503)."})
	}
	return call.Print(all, func() {
		if len(all.Items("preparers")) == 0 {
			fmt.Fprintln(call.Out, "No release preparers.")
			return
		}
		call.Table([]string{"TARGET", "STATE", "MEMORY MB", "LIMIT MB", "RUNNING", "WAITING", "NOW / LAST"}, rows(all.Items("preparers"), func(p *answer.Value) []string {
			target := p.Cell("targetName")
			if target == "-" {
				target = short(p.Text("targetId"), 8)
			}
			running, waiting := commandsIn(p, "RUNNING"), commandsIn(p, "WAITING")
			return []string{target, p.Cell("state"), fmt.Sprintf("%d/%d", p.Int("memoryHeldMb"), p.Int("memoryAskedMb")), p.Cell("memoryLimitMb"),
				fmt.Sprint(len(running)), fmt.Sprint(len(waiting)), answer.Dash(answer.Line(doing(p, running, waiting, operation.Now(call))))}
		}))
	})
}

func commandsIn(preparer *answer.Value, state string) (out []*answer.Value) {
	for _, c := range preparer.Items("commands") {
		if c.Text("state") == state {
			out = append(out, c)
		}
	}
	return out
}

// doing is what a preparer runs or waits for now, else what it did last.
func doing(p *answer.Value, running, waiting []*answer.Value, now time.Time) string {
	name := func(c *answer.Value) string { return c.Text("requestQualifiedId") + " " + stepName(c) }
	since := func(c *answer.Value, end time.Time) string {
		start, err := time.Parse(time.RFC3339, c.Text("startedAt"))
		if err != nil || end.IsZero() {
			return ""
		}
		return ", " + duration(int64(end.Sub(start).Seconds()))
	}
	detail := p.Text("detail")
	last := p.At("lastCommand")
	switch {
	case len(running) > 0:
		var texts []string
		for _, c := range running {
			texts = append(texts, name(c)+since(c, now))
		}
		return "now: " + strings.Join(texts, "; ")
	case len(waiting) > 0:
		if detail == "" {
			detail = waiting[0].Text("detail")
		}
		return about("waiting: "+name(waiting[0]), ": ", detail)
	case p.Int("memoryHeldMb") > 0:
		return fmt.Sprintf("busy: holds %d MB for work not listed here, such as an image push", p.Int("memoryHeldMb"))
	case detail != "" || !last.Object():
		return detail
	}
	end, _ := time.Parse(time.RFC3339, last.Text("finishedAt"))
	text := "last: " + name(last) + since(last, end)
	if state := last.Text("state"); state != "SUCCEEDED" {
		text = about(text, ", ", state)
	}
	return text
}
