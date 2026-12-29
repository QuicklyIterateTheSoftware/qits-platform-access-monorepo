package adhoc

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

// entry is a line of a list in the heading.
type entry struct {
	id, status, text, page string
	ended                  bool // it needs nobody any more
	alarm                  bool // it needs somebody
	title                  bool // it only names those below it
	branch                 bool // the id is a branch
	wait                   bool // it is what the agent waits for
	act                    bool // Enter does it
	off                    bool // Enter would do it, but not now
}

// lists are what the heading shows.
type lists struct {
	work, requests []entry
	joined         []string // the ids of requests
	taken          []string // the branches of all open requests, each after its repository
	err            error
}

// source reads the platform for one agent.
type source struct {
	p          *platform.Platform
	name, slug string
	id         string // of the agent at the platform
	landing    string
	// Of an agent that the platform placed: the item it was made for.
	item   string
	pushes []push // the branches that the platform saw it push
	// The platform does not name its project, so slug is of another one: a name of a
	// repository says nothing then.
	unplaced bool
}

var (
	// What is off the agent's hands. VERIFIED is (qits-5853): the platform makes
	// it DONE by itself. An issue ends RESOLVED or OBSOLETE.
	endedWork     = []string{"VERIFIED", "DONE", "DROPPED", "RESOLVED", "OBSOLETE"}
	endedRequests = []string{"FINALIZED", "WITHDRAWN", "OBSOLETE"}
	failedStates  = []string{"FAILED", "REJECTED", "CONFLICTED"}
)

// workBranch is a branch that is named for a work item, as qits-workspaces
// reads it.
var workBranch = regexp.MustCompile(`(?s)^(?:ticket|epic|external)/([a-z][a-z0-9-]*?-[0-9]+)(?:-.+)?$`)

// mine says whether the branch is this agent's: named for one of its items,
// or for itself.
func (s source) mine(branch string, items []string) bool {
	if rest, ok := strings.CutPrefix(branch, "external/"+s.name); ok && (rest == "" || rest[0] == '-') {
		return true
	}
	m := workBranch.FindStringSubmatch(branch)
	return m != nil && slices.Contains(items, m[1])
}

// pushed says whether the agent pushed this branch. Others may have one of the
// same name in another repository.
func (s source) pushed(repo, branch string) bool {
	return !s.unplaced && slices.ContainsFunc(s.pushes, func(p push) bool { return p.branch == branch && (repo == "" || p.repo == repo) })
}

func ids(entries []entry) (out []string) {
	for _, e := range entries {
		out = append(out, e.id)
	}
	return out
}

// read reads both lists. known are the requests it took part in before, and
// shown is what the last read made of them.
func (s source) read(ctx context.Context, known []string, shown []entry) (out lists) {
	var assigned *answer.Value
	var err error
	if s.item != "" {
		assigned, err = answer.Get(ctx, s.p, "projects", answer.Path("/projects/api/work/{}", s.item))
	} else {
		assigned, err = resolve.Held(ctx, s.p, answer.Query("assigneeId", s.id))
	}
	if err != nil {
		return lists{err: err}
	}
	found := assigned.Items("entities")
	if s.item != "" {
		found = []*answer.Value{assigned}
	}
	for _, item := range found {
		status, id := item.Text("status"), item.Text("qualifiedId")
		one := entry{id: id, status: status, text: item.Text("title"),
			// A VERIFIED one that is blocked does not become DONE: somebody has to look.
			ended: slices.Contains(endedWork, status) && !(status == "VERIFIED" && item.True("blocked")),
			page:  s.landing + "/projects/" + url.PathEscape(cmp.Or(item.Text("projectSlug"), s.slug)) + "/work/detail/" + url.PathEscape(id)}
		if item.True("blocked") && !one.ended {
			one.alarm, one.text = true, "blocked · "+one.text
		}
		out.work = append(out.work, one)
	}
	items := ids(out.work)
	open, err := answer.Get(ctx, s.p, "release", answer.Path("/release/api/projects/{}/release-requests", s.slug))
	if err != nil {
		return lists{err: err}
	}
	left := slices.Clone(known)
	for _, request := range open.Items("requests") {
		id, repo, over := request.Text("qualifiedId"), request.Text("repoName"), slices.Contains(endedRequests, request.Text("state"))
		takesPart := slices.Contains(known, id)
		for _, source := range request.Items("sources") {
			branch := source.Text("name")
			takesPart = takesPart || s.mine(branch, items) || s.pushed(repo, branch)
			if !over {
				out.taken = append(out.taken, repo+" "+branch)
			}
		}
		if takesPart {
			out.requests = append(out.requests, s.request(request))
			left = slices.DeleteFunc(left, func(one string) bool { return one == id })
		}
	}
	for _, id := range left { // ended a while ago
		if !qualified.MatchString(id) {
			continue
		}
		if i := slices.IndexFunc(shown, func(e entry) bool { return e.id == id && e.ended }); i >= 0 {
			out.requests = append(out.requests, shown[i]) // it does not change any more
			continue
		}
		said, err := answer.Get(ctx, s.p, "release", answer.Path("/release/api/projects/{}/release-requests/{}", s.slug, id))
		var refused *failure.Error
		switch {
		case err == nil:
			out.requests = append(out.requests, s.request(said.At("request")))
		case !errors.As(err, &refused) || refused.Status != http.StatusNotFound:
			return lists{err: err} // the list before stays
		}
	}
	for _, list := range [][]entry{out.work, out.requests} {
		slices.SortStableFunc(list, func(a, b entry) int { return rank(a) - rank(b) })
	}
	out.joined = ids(out.requests)
	return out
}

func rank(e entry) int {
	switch {
	case e.alarm:
		return 0
	case e.ended:
		return 2
	}
	return 1
}

func (s source) request(r *answer.Value) entry {
	id, state := r.Text("qualifiedId"), r.Text("state")
	text := r.Text("repoName")
	if detail := r.Text("detail"); detail != "" && !slices.Contains(endedRequests, state) {
		text += " · " + detail
	}
	return entry{id: id, status: state, text: text, page: s.landing + "/projects/" + url.PathEscape(s.slug) + "/release-requests/" + url.PathEscape(id),
		ended: slices.Contains(endedRequests, state), alarm: slices.Contains(failedStates, state)}
}

// followed are the events that change what the heading shows.
var followed = []string{"BranchDeliveryChanged", "ReleaseRequestStateChanged", "EntityAssigned", "EntityTransitioned", "EntityBlockChanged"}

// event is one of the platform's.
type event struct {
	name    string
	at      time.Time
	payload *answer.Value
}

func eventOf(v *answer.Value) event {
	payload := v.At("payload")
	if payload.IsText() {
		payload, _ = answer.Parse([]byte(v.Text("payload")))
	}
	at, _ := time.Parse(time.RFC3339, v.Text("occurredAt"))
	return event{v.Text("name"), at, payload}
}

const (
	// oldest: news of yesterday is noise, as in qits-workspaces.
	oldest    = 24 * time.Hour
	pageSize  = 200
	mostPages = 20
	silence   = time.Minute
)

// missed reads the events after since from the log, the oldest first. Of too
// many it has the newest.
func (s source) missed(ctx context.Context, since time.Time) ([]event, error) {
	if limit := time.Now().Add(-oldest); since.Before(limit) {
		since = limit
	}
	var out []event
	cursor := ""
	for range mostPages {
		page, err := answer.Get(ctx, s.p, "events", "/events/api/events"+answer.Query("name", strings.Join(followed, ","),
			"since", operation.Instant(since.Add(time.Microsecond)), "order", "desc", "limit", answer.Of(pageSize).String(), "cursor", cursor))
		if err != nil {
			return nil, err
		}
		for _, one := range page.Items("events") {
			out = append(out, eventOf(one))
		}
		next := page.Text("nextCursor")
		if next == "" || next == cursor {
			break
		}
		cursor = next
	}
	slices.Reverse(out)
	return out, nil
}

// follow passes on every event after since until the context ends. The live
// stream has no replay, so each connection first reads what it missed.
func (s source) follow(ctx context.Context, since time.Time, out chan<- event, connected func(error)) {
	wait := time.Second
	for ctx.Err() == nil {
		err := s.connect(ctx, &since, out, func() { wait = time.Second; connected(nil) })
		if ctx.Err() != nil {
			return
		}
		connected(cmp.Or(err, errors.New("the event stream ended")))
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		wait = min(2*wait, 30*time.Second)
	}
}

func (s source) connect(ctx context.Context, since *time.Time, out chan<- event, alive func()) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quiet := time.AfterFunc(silence, cancel) // the body never ends
	defer quiet.Stop()
	response, err := s.p.Do(ctx, platform.Request{App: "events", Method: http.MethodGet, Path: "/events/api/stream?names=" + strings.Join(followed, ","),
		Header: http.Header{"Accept": {"text/event-stream"}}, Stream: true, Timeout: silence})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	pass := func(e event) {
		if e.payload.Object() && e.at.After(*since) {
			*since = e.at
			select {
			case out <- e:
			case <-ctx.Done():
			}
		}
	}
	// The stream is open, so nothing falls between it and the log.
	before, err := s.missed(ctx, *since)
	if err != nil {
		return err
	}
	for _, e := range before {
		pass(e)
	}
	alive()
	lines := bufio.NewReader(response.Body)
	var data []string
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			return failure.Failedf("the event stream dropped (%v)", err)
		}
		quiet.Reset(silence)
		line = strings.TrimRight(line, "\r\n")
		if text, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(text, " "))
		} else if line == "" && data != nil {
			if one, err := answer.Parse([]byte(strings.Join(data, "\n"))); err == nil {
				pass(eventOf(one))
			}
			data = nil
		}
	}
}

// takesPart is the request that the event shows the agent to take part in, or
// "". So one that came and went while no terminal was open is known too.
func (s source) takesPart(e event, items []string) string {
	id, branches := "", []string(nil)
	switch e.name {
	case "BranchDeliveryChanged":
		id, branches = e.payload.Text("qualifiedId"), []string{e.payload.Text("branch")}
	case "ReleaseRequestStateChanged":
		id, branches = e.payload.Text("releaseRequestQualifiedId"), e.payload.Texts("branches")
	}
	if qualified.MatchString(id) && slices.ContainsFunc(branches, func(branch string) bool { return s.mine(branch, items) }) {
		return id
	}
	return ""
}

// qualified is the form of the id of a work item or a release request.
var qualified = regexp.MustCompile(`^[a-z][a-z0-9-]{0,60}-[0-9]{1,12}$`)

// branchForm is that of a branch which is safe to give to the prompt.
var branchForm = regexp.MustCompile(`^[a-z]+/[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)

// under says whether the page is one of the platform whose landing app this
// is: an https address of its host, or of one below that.
func under(landing, page string) bool {
	home, err := url.Parse(landing)
	if err != nil || home.Hostname() == "" {
		return false
	}
	at, err := url.Parse(page)
	if err != nil || at.Scheme != "https" || at.User != nil {
		return false
	}
	host, own := strings.ToLower(at.Hostname()), strings.ToLower(home.Hostname())
	return host == own || strings.HasSuffix(host, "."+own)
}

// changes says whether the lists are old after the event. The platform itself
// tells the agent of it.
func (s source) changes(e event, items, requests []string) bool {
	p := e.payload
	switch e.name {
	case "BranchDeliveryChanged":
		branch := p.Text("branch")
		return s.mine(branch, items) || slices.Contains(requests, p.Text("qualifiedId")) || s.pushed(p.Text("repoName"), branch)
	case "ReleaseRequestStateChanged":
		return slices.Contains(requests, p.Text("releaseRequestQualifiedId")) ||
			slices.ContainsFunc(p.Texts("branches"), func(branch string) bool { return s.mine(branch, items) })
	case "EntityTransitioned":
		return slices.ContainsFunc(p.Items("entities"), func(one *answer.Value) bool { return slices.Contains(items, one.Text("qualifiedId")) })
	case "EntityAssigned":
		return (p.Text("assignee") == s.name) != slices.Contains(items, p.Text("qualifiedId"))
	case "EntityBlockChanged":
		return slices.Contains(items, p.Text("qualifiedId"))
	}
	return false
}
