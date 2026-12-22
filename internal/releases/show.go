package releases

import (
	"fmt"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// clean is a text somebody else wrote, whole and on one line.
func clean(text string) string { return safetext.Line(text) }

// joined are the texts of a field of the values, "-" for none.
func joined(by string, values []*answer.Value, field string) string {
	var texts []string
	for _, v := range values {
		if text := v.Text(field); text != "" {
			texts = append(texts, answer.Line(text))
		}
	}
	return answer.Dash(strings.Join(texts, by))
}

// about puts more after a text, if there is more.
func about(text, by, more string) string {
	if more == "" {
		return text
	}
	return text + by + more
}

// section is a titled table, or nothing without rows.
func section(call *handwritten.Call, title string, headings []string, table [][]string) {
	if len(table) > 0 {
		fmt.Fprintf(call.Out, "\n%s\n", title)
		call.Table(headings, table)
	}
}

// when is a service's time in the local zone, "" for none.
func when(v *answer.Value, path string) string { return answer.Line(v.Text(path)) }

// card shows one release request.
func card(call *handwritten.Call, r *answer.Value) {
	fmt.Fprintln(call.Out, "Release request "+clean(nameOf(r)))
	uuid := ""
	if r.Text("qualifiedId") != "" {
		uuid = r.Text("id")
	}
	waits, nodeNow, nowNow := "", "", ""
	if q := r.At("queue"); q.Object() {
		waits = about(queue(q), ": ", q.Text("reason"))
		if end := ends(q); end != "-" {
			waits += ", ends " + end
		}
	}
	if r.Text("placement.wait")+r.Text("placement.step") != "" {
		nodeNow, nowNow = node(r), now(r)
	}
	behind, next := label(r, "queuedBehind"), label(r, "queuedNext")
	if behind != "" {
		behind, next = "behind "+behind, ""
	}
	rest.Given(call, "uuid", uuid, "repository", r.Text("repoName"), "state", r.Text("state"), "queue", waits, "node", nodeNow, "now", nowNow,
		"freeze", freeze(r.At("featureFreeze")), "queued", behind, "next", next, "superseded by", label(r, "supersededBy"),
		"priority", r.Text("priority"), "participants", strings.Join(r.Texts("participants"), ", "), "approval", r.Text("approvalState"),
		"deploy hold", deployHold(r), "merged sha", r.Text("mergedSha"), "version", r.Text("version"), "detail", r.Text("detail"),
		"created", when(r, "createdAt"), "updated", when(r, "updatedAt"))
	if all := r.Items("items"); len(all) > 0 {
		fmt.Fprintln(call.Out, "\nItems:")
		for _, item := range all {
			line := item.Text("label")
			if id := item.Text("workItem.qualifiedId"); id != "" {
				line = id + " " + item.Text("workItem.title")
			} else if line == "" {
				line = item.Text("source")
			}
			fmt.Fprintln(call.Out, "  "+clean(line))
		}
	}
	var gates [][]string
	for _, g := range r.Items("qualityGates") {
		gates = append(gates, []string{g.Cell("kind"), g.Cell("position"), g.Cell("state"), g.Cell("detail")})
		for _, c := range g.Items("checks") {
			gates = append(gates, []string{"  " + c.Cell("name"), "", c.Cell("state"), c.Cell("detail")})
		}
	}
	section(call, "Quality gates:", []string{"KIND", "POSITION", "STATE", "DETAIL"}, gates)
	section(call, "Sources:", []string{"KIND", "NAME", "REF", "HOW", "FREEZE", "PRIORITY", "ADDED BY"}, rows(r.Items("sources"), func(s *answer.Value) []string {
		how, counts := "named", ""
		if s.True("implicit") {
			how = "implicit"
		}
		if s.True("feature") {
			counts = "counted"
		}
		if s.True("explicitJoin") {
			counts = strings.TrimPrefix(counts+", explicit join", ", ")
		}
		return []string{s.Cell("kind"), s.Cell("name"), s.Cell("ref"), how, answer.Dash(counts), s.Cell("priority"), s.Cell("addedBy")}
	}))
	section(call, "Moves:", []string{"BRANCH", "FROM", "TO", "BY", "AT", "REASON"}, rows(r.Items("sourceMoves"), func(m *answer.Value) []string {
		return []string{m.Cell("branch"), m.Cell("fromQualifiedId"), m.Cell("toQualifiedId"), m.Cell("movedBy"), m.Cell("movedAt"), m.Cell("reason")}
	}))
}

// label is the request that a field names, by its qualified id if known.
func label(r *answer.Value, field string) string {
	return resolve.RequestLabel(answer.Of(map[string]string{"qualifiedId": r.Text(field + "QualifiedId"), "id": r.Text(field)}))
}

// items are what a request releases, else its branches.
func items(r *answer.Value) string {
	if labels := joined("; ", r.Items("items"), "label"); labels != "-" {
		return labels
	}
	var branches []string
	for _, s := range r.Items("sources") {
		if name := s.Text("name"); name != "" && !slices.Contains(branches, name) {
			branches = append(branches, answer.Line(name))
		}
	}
	if len(branches) > 1 {
		branches = slices.DeleteFunc(branches, func(name string) bool { return name == "main" })
	}
	return answer.Dash(strings.Join(branches, "; "))
}

func deployHold(r *answer.Value) string {
	hold := r.At("deployHold")
	if hold.Null() {
		return ""
	}
	text := "off"
	if hold.String() == "true" {
		text = "on"
	}
	text = about(text, " by ", r.Text("deployHoldBy"))
	text = about(text, " at ", when(r, "deployHoldAt"))
	return about(text, ": ", r.Text("deployHoldReason"))
}

func freeze(f *answer.Value) string {
	if !f.Object() {
		return ""
	}
	text := "off"
	if threshold := f.Int("threshold"); threshold > 0 {
		text = fmt.Sprintf("%d of %d counted branches", f.Int("features"), threshold)
		if f.True("frozen") {
			text += ", frozen"
		}
	}
	switch source := strings.ToLower(f.Text("source")); source {
	case "":
	case "platform":
		text += " (platform default)"
	default:
		text += " (" + source + ")"
	}
	return text
}

func freezeCell(r *answer.Value) string {
	f := r.At("featureFreeze")
	switch {
	case label(r, "queuedBehind") != "":
		return "queued"
	case !f.Object():
		return "-"
	case f.Int("threshold") <= 0:
		return "off"
	}
	text := fmt.Sprintf("%d/%d", f.Int("features"), f.Int("threshold"))
	if f.True("frozen") {
		text += " frozen"
	}
	return text
}

func requirements(call *handwritten.Call, title string, r *answer.Value) {
	section(call, title, []string{"ID", "REASON", "ADMITS", "EXCLUDES AUTHORS", "SATISFIED", "SATISFIED BY"},
		rows(r.Items("approvalRequirements"), func(q *answer.Value) []string {
			by := "-"
			if s := q.At("satisfiedBy"); s.Object() {
				by = fmt.Sprintf("%s (%s) at %s", answer.Line(s.Text("approver")), strings.Join(s.Texts("roles"), ", "), when(s, "at"))
				by = about(by, ", ", s.Text("kind"))
				if given, fold := s.Text("mergedSha"), r.Text("mergedSha"); given != "" && fold != "" && given != fold {
					by += ", carried from " + short(given, 10)
				}
			}
			return []string{q.Cell("id"), q.Cell("reason"), strings.Join(q.Texts("admits"), ", "), answer.YesNo(q.True("excludesAuthors")), answer.YesNo(q.True("satisfied")), by}
		}))
}

func short(sha string, n int) string { return clean(sha[:min(n, len(sha))]) }

func showBuilds(call *handwritten.Call, folds []*answer.Value) {
	if len(folds) == 0 {
		fmt.Fprintln(call.Out, "No folds yet: the request has not folded onto a commit.")
		return
	}
	call.Table([]string{"FOLD", "CURRENT", "FOLDED", "BUILD", "RELEASE", "PHASES", "ATTEMPTS"}, rows(folds, func(f *answer.Value) []string {
		build := f.Cell("buildVerdict.state")
		if reason := f.Text("buildVerdict.reason"); reason != "" && build != "-" {
			build += " (" + answer.Line(reason) + ")"
		}
		release := answer.Line(strings.TrimSpace(f.Text("release.version") + " " + f.Text("release.stage")))
		if tries := f.Int("release.attempts"); tries > 1 && release != "" {
			release += fmt.Sprintf(" (%d tries)", tries)
		}
		var phases []string
		for _, p := range f.Items("phases") {
			phases = append(phases, answer.Line(p.Text("phase")+" "+p.Text("state")))
		}
		return []string{short(f.Text("foldSha"), 10), answer.YesNo(f.True("current")), f.Cell("foldedAt"), build, answer.Dash(release),
			answer.Dash(strings.Join(phases, ", ")), fmt.Sprint(len(f.Items("pipelines")))}
	}))
	for _, f := range folds {
		title := "Fold " + short(f.Text("foldSha"), 10)
		if f.True("current") {
			title += " (current)"
		}
		title = about(title, ": ", clean(f.Text("release.detail")))
		if len(f.Items("pipelines")) == 0 && f.Text("release.detail") != "" {
			fmt.Fprintln(call.Out, "\n"+title)
		}
		section(call, title, []string{"ATTEMPT", "WORKTREE", "KIND", "GEN", "SHA", "STEPS", "CREATED"}, rows(f.Items("pipelines"), func(p *answer.Value) []string {
			worktree := p.Cell("worktreeLabel")
			if worktree == "-" {
				worktree = p.Cell("worktreeName")
			}
			return []string{p.Cell("id"), worktree, p.Cell("worktreeKind"), p.Cell("generation"), answer.Dash(short(p.Text("sha"), 10)), counted(p), p.Cell("createdAt")}
		}))
	}
}

// counted says how many steps of a pipeline are in each state, and the first
// that did not do its work.
func counted(pipeline *answer.Value) string {
	var states []string
	counts := map[string]int{}
	first := ""
	for _, job := range pipeline.Items("jobs") {
		for _, step := range job.Items("steps") {
			state := step.Text("state")
			if counts[state]++; counts[state] == 1 {
				states = append(states, state)
			}
			if first == "" && state != "SUCCEEDED" && state != "SKIPPED" {
				first = "; " + step.Text("step") + " " + state
			}
		}
	}
	for i, state := range states {
		states[i] = fmt.Sprintf("%d %s", counts[state], state)
	}
	return answer.Dash(answer.Line(strings.Join(states, ", ") + first))
}
