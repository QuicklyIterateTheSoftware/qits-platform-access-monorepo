package work

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

// Block sources that carry a distinct label in work list and work details.
const (
	agentWaiting = "AGENT_WAITING"
	unmetNeeds   = "UNMET_NEEDS"
)

// table shows a row an item. A column that no item uses is left out.
func table(call *handwritten.Call, items []*answer.Value) {
	var rows [][]string
	for _, i := range items {
		var needs []string
		for _, need := range i.Items("needs") {
			if !need.True("met") {
				needs = append(needs, shortNeed(need))
			}
		}
		if count := i.Int("unmetNeeds"); len(needs) == 0 && count > 0 {
			needs = append(needs, fmt.Sprint(count, " unmet"))
		}
		blocked := rest.Yes(i.True("blocked"))
		if blocked != "" {
			switch i.Text("blockSource") {
			case agentWaiting:
				blocked = "waiting"
			case unmetNeeds:
				blocked = "needs"
			}
		}
		rows = append(rows, []string{label(i), i.Text("archetype"), state(i), blocked, strings.Join(needs, ", "), tags(i),
			i.Text("assignee"), i.Text("title"), i.Text("updatedAt")})
	}
	rest.Table(call, []string{"ID", "ARCHETYPE", "STATUS", "?BLOCKED", "?NEEDS", "?TAGS", "?ASSIGNEE", "TITLE", "UPDATED"}, rows)
}

// The kinds of a need that have no qualified id, and the state of one that
// will never be met.
const (
	needBranch     = "BRANCH"
	needDate       = "DATE"
	needImpossible = "IMPOSSIBLE"
)

// needed names what an item waits for.
func needed(need *answer.Value) string {
	switch need.Text("kind") {
	case needBranch:
		return need.Text("project") + "/" + need.Text("repository") + ":" + need.Text("branch")
	case needDate:
		return answer.Dash(answer.Line(need.Text("at"))) // as every time is shown
	}
	return need.Text("qualifiedId") // an item or a release request
}

// shortNeed is a need in the column of the list.
func shortNeed(need *answer.Value) string {
	text := needed(need)
	if need.Text("kind") != needDate {
		text += "@" + need.Text("status")
	}
	if need.Text("state") == needImpossible {
		text += " (cannot be met)"
	}
	return text
}

// fullNeed is a need in a line of its own.
func fullNeed(need *answer.Value) string {
	text := needed(need)
	if need.Text("kind") == needDate {
		if need.True("met") {
			return text + " (passed)"
		}
		return text
	}
	text += " at " + need.Text("status")
	now := need.Text("currentStatus")
	switch {
	case need.Text("state") == needImpossible:
		text += " (can no longer be met: " + need.Text("reason") + ")"
	case now != "":
		text += " (now " + now + ")"
	case need.Text("kind") == needBranch:
		text += " (in no release request yet)"
	}
	return text
}

func label(i *answer.Value) string { return i.Text("qualifiedId") }

// state is the status, with why a dropped item was dropped.
func state(i *answer.Value) string {
	if outcome := i.Text("outcome"); outcome != "" {
		return i.Text("status") + " (" + outcome + ")"
	}
	return i.Text("status")
}

func tags(i *answer.Value) string {
	return strings.ToLower(strings.ReplaceAll(strings.Join(i.Texts("tags"), ", "), "_", " "))
}

func block(i *answer.Value) string {
	source := i.Text("blockSource")
	hasUnmetNeeds := slices.Contains(i.Texts("blockSources"), unmetNeeds)
	switch {
	case i.At("blocked").Null():
		return ""
	case !i.True("blocked"):
		return "no"
	case source == unmetNeeds:
		return "yes (unmet needs)"
	case source == agentWaiting:
		if hasUnmetNeeds {
			return "yes (agent waiting), unmet needs"
		}
		return "yes (agent waiting)"
	}
	text := "yes"
	if reason := i.Text("blockReason"); reason != "" {
		text += ": " + reason
	}
	if by := i.Text("blockedBy"); by != "" {
		text += " (by " + by + ")"
	}
	if source == "BOTH" {
		text += ", agent waiting"
	}
	if hasUnmetNeeds {
		text += ", unmet needs"
	}
	return text
}

func ideaLink(i *answer.Value) string {
	id := i.Text("inspiredByQualifiedId")
	if id == "" {
		return ""
	}
	if relation := i.Text("ideaRelation"); relation != "" {
		return id + " (" + relation + ")"
	}
	return id
}

var supersededBy = map[string]string{"DUPLICATE": "?duplicate of", "RESOLVED_ELSEWHERE": "?resolved by"}

// show writes one item in full: its fields, its texts, its thread, its
// children and what it closes.
func show(call *handwritten.Call, i *answer.Value, comments, children, closes []*answer.Value, known bool) {
	rest.Say(call, "%s %s", i.Text("archetype"), label(i))
	repository := "?repository"
	if i.Text("archetype") == "TASK" { // it always has one, but its name is not always known
		repository = "repository"
	}
	fields := []string{"title", i.Text("title"), "status", state(i), "?blocked", block(i)}
	for _, met := range []bool{false, true} {
		name := map[bool]string{false: "needs", true: "needs met"}[met]
		for _, need := range i.Items("needs") {
			if need.True("met") != met {
				continue
			}
			fields = append(fields, name, fullNeed(need))
			name = "" // once
		}
	}
	rest.Fields(call, append(fields, "?tags", tags(i), "?ticket type", i.Text("ticketType"), "?impetus", i.Text("impetus"),
		"?assignee", i.Text("assignee"), "?parent", i.Text("parentQualifiedId"), "?position", i.Text("position"),
		repository, i.Text("repositoryName"), "?idea", ideaLink(i),
		"?error issue", i.Text("errorIssue"), cmp.Or(supersededBy[i.Text("outcome")], "?superseded by"), i.Text("supersededByQualifiedId"),
		"?implemented", i.Text("implementedAt"), "created by", creator(i), "created", i.Text("createdAt"),
		"updated", i.Text("updatedAt"))...)
	fmt.Fprintln(call.Out, "Description:")
	rest.Lines(call, "  ", cmp.Or(strings.TrimRight(i.Text("description"), "\n"), "(none)"))
	if criteria := i.Texts("acceptanceCriteria"); len(criteria) > 0 {
		fmt.Fprintln(call.Out, "Acceptance criteria:")
		for n, text := range criteria {
			rest.Say(call, "  %d. %s", n+1, text)
		}
	}
	if given := i.Items("givenUpBranches"); len(given) > 0 {
		rest.Say(call, "Given-up branches (%d):", len(given))
		var rows [][]string
		for _, b := range given {
			rows = append(rows, []string{b.Text("repository"), b.Text("branch"), b.Text("commit"), b.Text("by"), b.Text("at"), b.Text("reason")})
		}
		rest.Table(call, []string{"REPOSITORY", "BRANCH", "COMMIT", "BY", "AT", "REASON"}, rows)
	}
	if attachments := i.Items("attachments"); len(attachments) > 0 {
		rest.Say(call, "Attachments (%d):", len(attachments))
		entityID := cmp.Or(label(i), i.Text("id"))
		for _, a := range attachments {
			size := humanSize(int64(a.Int("size")))
			if a.True("large") || a.Int("size") > largeAttachmentBytes {
				rest.Say(call, "  %s  %s  %s  %s  [large — search in it or read parts, do not read whole]",
					a.Text("id"), a.Text("filename"), a.Text("mimeType"), size)
			} else {
				rest.Say(call, "  %s  %s  %s  %s",
					a.Text("id"), a.Text("filename"), a.Text("mimeType"), size)
			}
			rest.Say(call, "    download: qits work attachments download --entity %s --attachment %s --output <file>",
				entityID, a.Text("id"))
		}
	}
	if len(comments) == 0 {
		fmt.Fprintln(call.Out, "Comments: none.")
	} else {
		rest.Say(call, "Comments (%d):", len(comments))
	}
	for _, comment := range comments {
		author := cmp.Or(comment.Text("authorName"), comment.Text("author"))
		if of := comment.Text("authorAgentOf"); of != "" {
			author = of + "'s agent"
		}
		rest.Say(call, "  %s  %s", comment.Cell("createdAt"), answer.Dash(author))
		rest.Lines(call, "    ", comment.Text("body"))
	}
	section(call, "Children", children)
	if !known {
		fmt.Fprintln(call.Out, "Closes: could not be read.")
		return
	}
	section(call, "Closes", closes)
}

func section(call *handwritten.Call, name string, items []*answer.Value) {
	if len(items) == 0 {
		rest.Say(call, "%s: none.", name)
		return
	}
	rest.Say(call, "%s (%d):", name, len(items))
	table(call, items)
}

// creator is who created i, as people know it; empty when the platform knows
// no name, since an id says nothing to a reader.
func creator(i *answer.Value) string {
	by := cmp.Or(i.Text("createdByName"), i.Text("createdBy"))
	if resolve.IsUUID(by) {
		return ""
	}
	return by
}
