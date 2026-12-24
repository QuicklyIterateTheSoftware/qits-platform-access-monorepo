package adhoc

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// push is a branch that the platform saw the agent push.
type push struct{ repo, branch string } // repo is the name of one of the agent's project, or "" while the platform cannot tell it

func pushesOf(v *answer.Value) (out []push) {
	for _, one := range v.Items("branches") {
		p := push{safetext.Line(one.Text("repositoryName")), one.Text("branch")}
		if p.branch != "" && p.branch != "main" && !strings.HasPrefix(p.repo, "archived_") && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// distance is how far a branch is from the main branch.
type distance struct{ ahead, behind int64 }

// board has the branches of a repository as the git host last told them.
type board struct {
	at     map[string]distance
	err    error
	asked  time.Time
	lasted time.Duration
}

const (
	boardLasts   = 20 * time.Second
	boardPause   = 30 // so many times as long as it took to ask, for the git host counts each branch
	boardsAtOnce = 4
)

func (b board) old() bool { return time.Since(b.asked) > max(boardLasts, boardPause*b.lasted) }

// told is one answer. key is "" after the last one.
type told struct {
	key   string
	board board
}

// key is a repository of the agent's project among those of all projects, for two projects can
// have one of the same name.
func (s source) key(repo string) string { return s.slug + "/" + repo }

// boards asks the git host for these repositories of the agent's project.
func (s source) boards(ctx context.Context, repos []string, out chan<- told) {
	say := func(t told) {
		select {
		case out <- t:
		case <-ctx.Done():
		}
	}
	turns, done := make(chan struct{}, boardsAtOnce), make(chan struct{})
	for _, repo := range repos {
		go func() {
			defer func() { done <- struct{}{} }()
			turns <- struct{}{}
			defer func() { <-turns }()
			if ctx.Err() != nil {
				return
			}
			began := time.Now()
			b := board{at: map[string]distance{}}
			found, err := answer.Get(ctx, s.p, "githost", answer.Path("/githost/api/repositories/{}/branches", repo)+answer.Query("project", s.slug))
			for _, one := range found.Items("branches") {
				if one.At("ahead").Null() {
					continue
				}
				b.at[one.Text("name")] = distance{one.Int("ahead"), one.Int("behind")}
			}
			b.err, b.asked, b.lasted = err, time.Now(), time.Since(began)
			say(told{s.key(repo), b})
		}()
	}
	for range repos {
		<-done
	}
	say(told{})
}

// loose are the pushed branches that no open request has.
func (a *agent) loose() (out []push) {
	for _, p := range a.source.pushes {
		if !slices.Contains(a.head.lists.taken, p.repo+" "+p.branch) {
			out = append(out, p)
		}
	}
	return out
}

// askBranches asks for the numbers that the open list shows, when they are old.
func (a *agent) askBranches(ctx context.Context, out chan<- told) {
	if a.head.open != requestTile || a.asking || !a.head.loaded || a.source.unplaced {
		return
	}
	var repos []string
	for _, p := range a.loose() {
		if p.repo != "" && !slices.Contains(repos, p.repo) && a.boards[a.source.key(p.repo)].old() {
			repos = append(repos, p.repo)
		}
	}
	if len(repos) > 0 {
		a.asking = true
		go a.source.boards(ctx, repos, out)
	}
}

// layBranches puts the branches without a request into the heading.
func (a *agent) layBranches() {
	a.head.branches, a.head.branchNote, a.head.pushes = nil, "", a.crew != nil
	loose := a.loose()
	if a.source.unplaced && len(loose) > 0 {
		a.head.branchNote = "not known, for the platform does not name the agent's project"
		return
	}
	waits, failed, nameless := 0, 0, 0
	seen := map[string]bool{}
	for _, p := range loose {
		if p.repo == "" {
			nameless++
			continue
		}
		b, known := a.boards[a.source.key(p.repo)]
		switch {
		case !known && !seen[p.repo]:
			waits++
		case b.err != nil && !seen[p.repo]:
			failed++
		}
		seen[p.repo] = true
		if d, there := b.at[p.branch]; there && d.ahead > 0 { // else it is released or deleted
			a.head.branches = append(a.head.branches, entry{id: safetext.Line(p.branch), status: fmt.Sprintf("-%d +%d", d.behind, d.ahead), text: p.repo,
				page: a.source.landing + "/projects/" + url.PathEscape(a.source.slug) + "/components/" + url.PathEscape(p.repo) + "/commits" + answer.Query("branch", p.branch), branch: true})
		}
	}
	slices.Reverse(a.head.branches) // the newest push first
	switch {
	case waits > 0:
		a.head.branchNote = fmt.Sprintf("counting in %d repositories …", waits)
		if waits == 1 {
			a.head.branchNote = "counting in 1 repository …"
		}
	case failed > 0:
		a.head.branchNote = fmt.Sprintf("the git host did not answer for %d of %d repositories", failed, len(seen))
	case nameless > 0:
		a.head.branchNote = fmt.Sprintf("the repository of %d is not known", nameless)
	case len(a.head.branches) == 0:
		a.head.branchNote = "none"
	}
}
