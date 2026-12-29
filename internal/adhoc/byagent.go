package adhoc

import (
	"context"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// This file is `qits agents adhoc` for an admin agent (qits-5614). It has
// neither Docker nor a terminal, and the files of a workspace are its person's
// to keep. So each command is only the call to qits-workspaces, which refuses
// every caller but a person and an admin agent in its own workspace.

// byAgent says whether an agent calls, or anybody else with a handed credential.
func byAgent(call *handwritten.Call) bool { return call.Platform.Env.Mode() != platform.Workstation }

// personOnly refuses the options that are about the person's machine.
func personOnly(call *handwritten.Call, keys ...string) error {
	for _, key := range keys {
		if call.On(key) || call.Text(key) != "" && call.Text(key) != "false" {
			return failure.Usagef("--%s is for a person: an agent uses only the workspace it runs in itself, and that container is made already.", key)
		}
	}
	return nil
}

// free says whether nobody has the item yet, so that the new agent gets it.
func free(ctx context.Context, call *handwritten.Call, item string) (bool, error) {
	if item == "" {
		return false, nil
	}
	found, err := answer.Get(ctx, call.Platform, "projects", answer.Path("/projects/api/work/{}", item))
	if err != nil {
		return false, err
	}
	if other := found.Text("assignee"); other != "" { // also one of this name: the agent is new, so it is another
		call.Warn("%s stays assigned to %s.", item, safetext.Line(other))
		return false, nil
	}
	return true, nil
}

// assign gives the item to the new agent: the tile and the notices follow the assignee.
func assign(ctx context.Context, call *handwritten.Call, item string, at placed) {
	if _, err := answer.Call(ctx, call.Platform, platform.Request{App: "projects", Method: http.MethodPatch, Path: answer.Path("/projects/api/work/{}", item),
		Header: http.Header{"Content-Type": {"application/merge-patch+json"}}}, map[string]any{"assigneeType": "AGENT", "assigneeId": at.ID, "expectedAssigneeId": nil}); err != nil {
		call.Warn("%s is not assigned to %s: %v", item, at.called(), err)
	}
}

func startByAgent(ctx context.Context, call *handwritten.Call, name string) error {
	if err := personOnly(call, "docker", "kvm", "memory", "workspace"); err != nil {
		return err
	}
	from, err := prepare(ctx, call, name, call.Text("project"))
	if err != nil {
		return err
	}
	item := call.Text("work")
	mine, err := free(ctx, call, item)
	if err != nil {
		return err
	}
	at, err := service{call.Platform}.create(ctx, wanted{Project: from.slug, Name: name, Work: item, Harness: strings.ToUpper(call.Text("harness")), Admin: call.On("admin")})
	if err != nil {
		return err
	}
	if mine {
		assign(ctx, call, item, at)
	}
	call.Println(at.Name, at.ID)
	call.Warn("It starts in this workspace, %s. Prompt it with: qits agents prompt %s '<text>'\nRemove it when it is done: qits agents adhoc remove %s", at.Workspace, at.ID, at.Name)
	return nil
}

func restoreByAgent(ctx context.Context, call *handwritten.Call) error {
	if err := personOnly(call, "docker", "kvm", "memory", "refill", "update"); err != nil {
		return err
	}
	wanted := call.Text("agent")
	if wanted == "" {
		return failure.Usagef("Name the agent: the list to pick from needs a person's terminal. `qits agents adhoc list` shows them.")
	}
	at, err := service{call.Platform}.start(ctx, wanted)
	if err != nil {
		return err
	}
	call.Println(at.Name, at.ID)
	return nil
}

func stopByAgent(ctx context.Context, call *handwritten.Call) error {
	all := service{call.Platform}
	at, err := all.get(ctx, call.Text("agent"))
	if err != nil {
		return err
	}
	if !at.Running {
		call.Warn("%s does not run.", at.called())
		return nil
	}
	again, err := all.stop(ctx, at.ID, at.Command)
	if err != nil {
		return err
	}
	if again {
		call.Warn("%s was started again meanwhile, and goes on.", at.called())
		return nil
	}
	call.Warn("%s is stopped. Start it again with: qits agents adhoc restore %s", at.called(), at.Name)
	return nil
}

func removeByAgent(ctx context.Context, call *handwritten.Call) error {
	all := service{call.Platform}
	at, err := all.get(ctx, call.Text("agent"))
	if err != nil {
		return err
	}
	if _, err := all.remove(ctx, at.ID, call.On("force")); codeOf(err) == codeLeftoverWork {
		return workLeft(at, err)
	} else if err != nil {
		return err
	}
	call.Warn("%s is removed. Workspace %s stays for its other agents.", at.full(), at.Workspace)
	return nil
}

func workLeft(at placed, err error) error {
	return failure.Failedf("%s has work that is nowhere else, or its workspace cannot be asked: %v\nRestore it and push the work, or add --force to lose it.", at.full(), err)
}
