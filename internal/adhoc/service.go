package adhoc

import (
	"context"
	"net/http"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// This file is all that knows the API of qits-workspaces for ad-hoc agents
// (qits-4755). That API is not released: the paths and the fields here are what
// this program expects of it.

// placed is an ad-hoc agent and where it is.
type placed struct {
	ID        string
	Name      string // also the assignee of its work items
	Project   string // slug or id
	Title     string // of its session
	Workspace string
	Lease     string // to claim; "" for a stopped workspace
	Host      string // the machine that had the workspace last
	Running   bool   // from its start until its stop
	Problem   string // why its harness did not start
	Used      time.Time
}

// workspaces are the calls.
type workspaces interface {
	// create makes an agent and starts it, in the workspace or in a new one.
	create(ctx context.Context, project, name, workspace string) (placed, error)
	// list has the caller's own agents, the stopped ones too.
	list(ctx context.Context) ([]placed, error)
	// start makes sure that the agent is to run and that its workspace has a
	// lease to claim. It may be called again at any time.
	start(ctx context.Context, agent string) (placed, error)
	// stop ends the agent's harness. Its worktree and its session stay.
	stop(ctx context.Context, agent string) error
	// remove deletes an agent that never ran.
	remove(ctx context.Context, agent string) error
}

// find is one of the caller's agents.
func find(ctx context.Context, all workspaces, agent string) (placed, error) {
	list, err := all.list(ctx)
	for _, one := range list {
		if one.ID == agent {
			return one, nil
		}
	}
	if err == nil {
		err = failure.Failedf("qits-workspaces does not know this agent any more.")
	}
	return placed{}, err
}

type service struct{ p *platform.Platform }

const adhocPath = "/workspaces/api/adhoc"

func (s service) call(ctx context.Context, method, path string, body any) (*answer.Value, error) {
	said, err := answer.Call(ctx, s.p, platform.Request{App: "workspaces", Method: method, Path: path}, body)
	if refused, ok := err.(*failure.Error); ok && path == adhocPath && (refused.Status == http.StatusNotFound || refused.Status == http.StatusMethodNotAllowed) && refused.Code == "" {
		return nil, failure.Failedf("This platform has no ad-hoc workspaces yet (%s). %s", refused.Message, withoutDocker)
	}
	return said, err
}

func placedOf(v *answer.Value) (placed, error) {
	line := func(name string) string { return safetext.Line(v.Text(name)) }
	used, _ := time.Parse(time.RFC3339, v.Text("lastActivityAt"))
	at := placed{ID: line("agentId"), Name: line("name"), Project: line("projectSlug"), Title: line("title"), Workspace: line("workspaceId"),
		Lease: line("leaseId"), Host: line("host"), Running: v.True("running"), Problem: line("problem"), Used: used}
	if at.ID == "" || at.Workspace == "" || !goodName.MatchString(at.Name) {
		return placed{}, failure.Failedf("qits-workspaces answered an ad-hoc agent that this qits cannot use.")
	}
	return at, nil
}

func (s service) create(ctx context.Context, project, name, workspace string) (placed, error) {
	said, err := s.call(ctx, http.MethodPost, adhocPath, struct {
		Project   string `json:"projectId"`
		Name      string `json:"name,omitempty"`
		Workspace string `json:"workspaceId,omitempty"`
	}{project, name, workspace})
	if err != nil {
		return placed{}, err
	}
	return placedOf(said)
}

func (s service) list(ctx context.Context) ([]placed, error) {
	said, err := s.call(ctx, http.MethodGet, adhocPath, nil)
	if err != nil {
		return nil, err
	}
	var out []placed
	for _, one := range said.Items("agents") {
		if at, err := placedOf(one); err == nil {
			out = append(out, at)
		}
	}
	return out, nil
}

func (s service) start(ctx context.Context, agent string) (placed, error) {
	said, err := s.call(ctx, http.MethodPost, answer.Path(adhocPath+"/{}/start", agent), nil)
	if err != nil {
		return placed{}, err
	}
	return placedOf(said)
}

func (s service) stop(ctx context.Context, agent string) error {
	_, err := s.call(ctx, http.MethodPost, answer.Path(adhocPath+"/{}/stop", agent), nil)
	return err
}

func (s service) remove(ctx context.Context, agent string) error {
	_, err := s.call(ctx, http.MethodDelete, answer.Path(adhocPath+"/{}", agent), nil)
	return err
}
