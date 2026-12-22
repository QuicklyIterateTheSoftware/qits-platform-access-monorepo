package work

import (
	"cmp"
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

// entry is one item or another object of an answer.
type entry = map[string]any

// table shows a row an item. A column that no item uses is left out.
func table(call *handwritten.Call, items []entry) {
	var rows []rest.Row
	for _, i := range items {
		needs := []string{}
		for _, need := range unmet(i) {
			needs = append(needs, rest.Text(need, "qualifiedId")+"@"+rest.Text(need, "status"))
		}
		if count := rest.Text(i, "unmetNeeds"); len(needs) == 0 && count != "" && count != "0" {
			needs = append(needs, count+" unmet")
		}
		blocked := ""
		if rest.On(i, "blocked") {
			blocked = "yes"
			if rest.Text(i, "blockSource") == agentWaiting {
				blocked = "waiting"
			}
		}
		rows = append(rows, rest.Row{"id": label(i), "archetype": i["archetype"], "status": state(i), "blocked": blocked,
			"needs": strings.Join(needs, ", "), "tags": tags(i), "assignee": i["assignee"], "title": i["title"], "updated": i["updatedAt"]})
	}
	rest.Table(call, rows, "id", "archetype", "status", "?blocked", "?needs", "?tags", "?assignee", "title", "updated")
}

// agentWaiting is a block that is only an agent waiting for a person.
const agentWaiting = "AGENT_WAITING"

// one shows the answer of a write.
func one(call *handwritten.Call) func(any) {
	return func(value any) {
		if i, ok := value.(entry); ok {
			table(call, []entry{i})
		}
	}
}

func label(i entry) string { return cmp.Or(rest.Text(i, "qualifiedId"), rest.Text(i, "id")) }

// state is the status, with why a dropped item was dropped.
func state(i entry) string {
	if outcome := rest.Text(i, "outcome"); outcome != "" {
		return rest.Text(i, "status") + " (" + outcome + ")"
	}
	return rest.Text(i, "status")
}

func tags(i entry) string {
	return strings.ToLower(strings.ReplaceAll(strings.Join(rest.Texts(i, "tags"), ", "), "_", " "))
}

func unmet(i entry) (out []entry) {
	for _, need := range rest.Objects(i, "needs") {
		if !rest.On(need, "met") {
			out = append(out, need)
		}
	}
	return out
}

func block(i entry) string {
	source := rest.Text(i, "blockSource")
	switch {
	case i["blocked"] == nil:
		return ""
	case !rest.On(i, "blocked"):
		return "no"
	case source == agentWaiting:
		return "yes (agent waiting)"
	}
	text := "yes"
	if reason := rest.Text(i, "blockReason"); reason != "" {
		text += ": " + reason
	}
	if by := rest.Text(i, "blockedBy"); by != "" {
		text += " (by " + by + ")"
	}
	if source == "BOTH" {
		text += ", agent waiting"
	}
	return text
}

var supersededBy = map[string]string{"DUPLICATE": "duplicate of", "RESOLVED_ELSEWHERE": "resolved by"}

// show writes one item in full: its fields, its texts, its thread, its
// children and what it closes.
func show(call *handwritten.Call, entity any, comments, children, closes []entry, known bool) {
	i, _ := entity.(entry)
	rest.Say(call, "%s %s  (%s)", rest.Text(i, "archetype"), label(i), rest.Text(i, "id"))
	row := rest.Row{"status": state(i), "blocked": block(i), "tags": tags(i),
		"inspired by": cmp.Or(rest.Text(i, "inspiredByQualifiedId"), rest.Text(i, "inspiredBy"))}
	columns := []string{"title", "status", "?blocked"}
	for n, need := range rest.Objects(i, "needs") {
		name := fmt.Sprintf("needs %d", n+1)
		text := rest.Text(need, "qualifiedId") + " at " + rest.Text(need, "status")
		if now := rest.Text(need, "currentStatus"); now != "" {
			text += " (now " + now + ")"
		}
		if rest.On(need, "met") {
			text += ", met"
		}
		row[name] = text
		columns = append(columns, name)
	}
	columns = append(columns, "?tags")
	for _, field := range [][2]string{{"title", "title"}, {"ticket type", "ticketType"}, {"impetus", "impetus"},
		{"assignee", "assignee"}, {"parent", "parent"}, {"position", "position"}, {"repository", "repositoryId"},
		{"inspired by", ""}, {"error issue", "errorIssue"},
		{cmp.Or(supersededBy[rest.Text(i, "outcome")], "superseded by"), "supersededBy"},
		{"implemented", "implementedAt"}, {"created by", "createdBy"}, {"created", "createdAt"}, {"updated", "updatedAt"}} {
		if field[1] != "" {
			row[field[0]] = i[field[1]]
		}
		if field[0] != "title" {
			columns = append(columns, "?"+field[0])
		}
	}
	rest.Fields(call, row, columns...)
	fmt.Fprintln(call.Out, "Description:")
	rest.Lines(call, "  ", cmp.Or(strings.TrimRight(rest.Text(i, "description"), "\n"), "(none)"))
	if criteria := rest.Texts(i, "acceptanceCriteria"); len(criteria) > 0 {
		fmt.Fprintln(call.Out, "Acceptance criteria:")
		for n, text := range criteria {
			rest.Say(call, "  %d. %s", n+1, text)
		}
	}
	section := func(name string, items []entry) {
		if len(items) == 0 {
			rest.Say(call, "%s: none.", name)
			return
		}
		rest.Say(call, "%s (%d):", name, len(items))
		table(call, items)
	}
	if len(comments) == 0 {
		fmt.Fprintln(call.Out, "Comments: none.")
	} else {
		rest.Say(call, "Comments (%d):", len(comments))
		for _, comment := range comments {
			author := rest.Text(comment, "author")
			if of := rest.Text(comment, "authorAgentOf"); of != "" {
				author = of + "'s agent"
			}
			rest.Say(call, "  %s  %s", rest.Time(rest.Text(comment, "createdAt")), author)
			rest.Lines(call, "    ", rest.Text(comment, "body"))
		}
	}
	section("Children", children)
	if !known {
		fmt.Fprintln(call.Out, "Closes: could not be read.")
		return
	}
	section("Closes", closes)
}
