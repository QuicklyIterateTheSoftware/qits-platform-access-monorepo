package adhoc

import (
	"cmp"
	"fmt"
	"net/url"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// wait is an event or a time that the agent told the platform to wake it at.
type wait struct {
	kind, subject, state, label, work, broken string
	since, until                              time.Time
}

func waitsOf(v *answer.Value) (out []wait) {
	for _, one := range v.Items("waits") {
		line := func(name string) string { return safetext.Line(one.Text(name)) }
		w := wait{kind: line("subjectKind"), subject: cmp.Or(line("subjectQualifiedId"), line("subjectRef")), state: line("subjectState"),
			label: line("label"), work: line("work"), broken: line("brokenReason")}
		w.since, _ = time.Parse(time.RFC3339, one.Text("createdAt"))
		w.until, _ = time.Parse(time.RFC3339, one.Text("expiresAt"))
		out = append(out, w)
	}
	return out
}

// entry is its line in the heading: what the agent waits for and how that
// stands, then since when, and how long at most. slug is "" for a project that
// is not known: then it has no page.
func (w wait) entry(landing, slug string) entry {
	page := func(rest string) string {
		if slug == "" {
			return ""
		}
		return landing + "/projects/" + url.PathEscape(slug) + rest + url.PathEscape(w.subject)
	}
	e := entry{status: cmp.Or(w.state, "-"), text: w.label, wait: true}
	switch {
	case w.kind == "TIMER":
		e.id = "timer"
	case w.kind == "BRANCH":
		e.id = "branch"
	case w.subject == "":
		e.id = "event"
	case w.kind == "RELEASE_REQUEST":
		e.id, e.page = w.subject, page("/release-requests/")
	case w.kind == "WORK_ITEM":
		e.id, e.page = w.subject, page("/work/detail/")
	case w.kind == "COMMENTS":
		e.id, e.page = "comments on "+w.subject, page("/work/detail/")
	case w.kind == "CI_RUN":
		e.id, e.page = "step "+w.subject, page("/releases/builds/")
	default:
		e.id = "event"
	}
	when := ""
	if !w.since.IsZero() {
		when = "since " + w.since.Local().Format("15:04")
	}
	if !w.until.IsZero() {
		when += map[bool]string{true: ", ", false: ""}[when != ""] + left(time.Until(w.until))
	}
	for _, more := range []string{e.text, w.work} {
		if more != "" && more != e.id {
			when += map[bool]string{true: " · ", false: ""}[when != ""] + more
		}
	}
	e.text = when
	if w.broken != "" {
		e.status, e.text, e.alarm = "broken", w.broken+" · "+e.text, true
	}
	return e
}

// left is the time until the platform wakes the agent anyway: a wait can last
// a day, so the time of the day says too little.
func left(d time.Duration) string {
	switch m := int(d.Round(time.Minute).Minutes()); {
	case m < 1:
		return "ends now"
	case m < 60:
		return fmt.Sprintf("%dm left", m)
	default:
		return fmt.Sprintf("%dh%02dm left", m/60, m%60)
	}
}

// layWaits puts the waits of the agent that is shown into the heading.
func (a *agent) layWaits(one placed) {
	a.head.waits, a.head.heard = nil, one.Heard
	slug := cmp.Or(a.source.slug, one.Project)
	if a.source.unplaced {
		slug = ""
	}
	for _, w := range one.Waits {
		a.head.waits = append(a.head.waits, w.entry(a.head.landing, slug))
	}
}
