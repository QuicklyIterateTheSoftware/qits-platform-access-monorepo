package releases

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testcount"
)

// queue is where a request or a step stands: RUNNING, NEXT #n, WAITING, FINISHED.
func queue(q *answer.Value) string {
	group := strings.ToUpper(q.Cell("group"))
	if group == "NEXT" && !q.At("position").Null() {
		return group + " #" + q.Text("position")
	}
	return group
}

// stepName is PHASE/step.
func stepName(step *answer.Value) string {
	return strings.Trim(step.Text("phase")+"/"+step.Text("step"), "/")
}

func ended(step *answer.Value) bool { return !testcount.Live(step) }

// tests is how many tests the step ran, "" when none were counted.
func tests(step *answer.Value) string { return testcount.Text(step.At("tests"), !ended(step)) }

func stepState(step *answer.Value) string {
	if attempt := step.Int("attempt"); attempt > 1 {
		return fmt.Sprintf("%s #%d", step.Text("state"), attempt)
	}
	return step.Text("state")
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

// run is one step run of the project.
type run struct {
	call    *handwritten.Call
	project string // as the user named it
	id      string
	answer  *answer.Value
}

func (r *run) step() *answer.Value { return r.answer.At("step") }

// path names the step alone: its id is unique on the platform, and the - stand
// for its repository and request. The repository's name in the step is that of
// the time the request opened, which leads nowhere after a rename.
func (r *run) path(below string) string {
	return answer.Path("/release/api/repositories/-/release-requests/-/steps/{}"+below, r.id)
}

// read asks for the step again. After an error the last answer stays.
func (r *run) read(ctx context.Context) error {
	now, err := get(ctx, r.call, answer.Path("/release/api/projects/{}/steps/{}", r.project, r.id))
	if err == nil {
		r.answer = now
	}
	return err
}

func findStep(ctx context.Context, call *handwritten.Call) (*run, error) {
	number, err := strconv.ParseInt(call.Text("step-id"), 10, 64)
	if err != nil || number < 1 {
		return nil, failure.Usagef("A step id is a whole number, as `steps` shows it in its ID column; '%s' is not one.", call.Text("step-id"))
	}
	r := &run{call: call, project: call.Text("project"), id: fmt.Sprint(number)}
	return r, r.read(ctx)
}

func showStep(call *handwritten.Call, s *answer.Value) {
	fmt.Fprintf(call.Out, "Step %s  %s\n", clean(s.Text("id")), clean(stepName(s)))
	killed, held := "", strings.TrimPrefix(stepMemory(s), "-")
	if s.True("oomKilled") {
		killed = "yes"
	}
	if held != "" {
		held += " (held/asked)"
	}
	worktree := strings.TrimSpace(s.Text("worktreeKind") + " " + s.Text("worktree"))
	if move := s.Text("generation"); move != "" {
		worktree += " (move " + move + ")"
	}
	rest.Given(call, "queue", strings.TrimPrefix(queue(s.At("queue")), "-"), "waits for", s.Text("queue.reason"), "state", stepState(s), "tests", tests(s), "exit code", s.Text("exitCode"),
		"killed for memory", killed, "failure", s.Text("failure"), "detail", s.Text("detail"),
		"request", strings.TrimSpace(s.Text("requestQualifiedId")+" "+s.Text("requestState")),
		"repository", s.Text("repository"), "worktree", worktree, "job", strings.TrimPrefix(job(s), "-"), "position", s.Text("position"), "owner", s.Text("owner"),
		"commit", s.Text("sha"), "target", s.Text("targetName"), "memory MB", held, "queued", when(s, "queuedAt"), "started", when(s, "startedAt"),
		"finished", when(s, "finishedAt"), "took", strings.TrimPrefix(took(s), "-"), "predicted start", when(s, "queue.predictedStartAt"),
		"predicted end", when(s, "queue.predictedFinishAt"), "log", s.Text("logPath"))
	names, more := testcount.Failed(s.At("tests"))
	if len(names) == 0 {
		return
	}
	fmt.Fprintln(call.Out, "\nFailed tests:")
	for _, name := range names {
		fmt.Fprintln(call.Out, "  "+clean(name))
	}
	if more > 0 {
		fmt.Fprintf(call.Out, "  and %d more\n", more)
	}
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
