package manual

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// run is what `qits help ...` prints, and the error.
func run(t *testing.T, env platform.Env, handed string, args ...string) (out, errs string, err error) {
	t.Helper()
	skill := Skill(func() (*catalog.Command, error) {
		return &catalog.Command{Name: "qits", Description: []string{`Say "it".`}}, nil
	})
	line, err := command.NewTree([]index.Command{Guide.Command, skill.Command}, nil).Parse(append([]string{"help"}, args...))
	if err != nil {
		return "", "", err
	}
	var stdout, stderr strings.Builder
	call := &handwritten.Call{Line: line, Out: &stdout, Err: &stderr, Platform: &platform.Platform{Env: env, Handed: handed, Err: &stderr}}
	which := Guide
	if args[0] == "skill" {
		which = skill
	}
	err = which.Run(context.Background(), call)
	return stdout.String(), stderr.String(), err
}

func TestGuide(t *testing.T) {
	answer := `{"hash":"abc","markdown":"# Guide\n"}`
	status := 200
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	}))
	defer server.Close()
	env := platform.Env{"QITS_TOKEN": "x", "QITS_PROJECTS_URL": server.URL}
	inPlatform := platform.Env{"QITS_PLATFORM": "true", "QITS_PROJECTS_URL": server.URL}

	for _, c := range []struct{ args, out, asked string }{
		{"guide", "guide-hash: abc\n# Guide\n", "/projects/api/guide"},
		{"guide --for Desk", "guide-hash: abc\n# Guide\n", "/projects/api/guide?for=desk"},
		{"guide --hash-only", "guide-hash: abc\n", "/projects/api/guide"},
	} {
		for _, home := range []platform.Env{env, inPlatform} {
			out, errs, err := run(t, home, "token", strings.Fields(c.args)...)
			if err != nil || out != c.out || errs != "" || asked != c.asked {
				t.Errorf("%s: %q %q %v %s", c.args, out, errs, err, asked)
			}
		}
	}
	adhocAgent := platform.Env{"QITS_TOKEN": "x", "QITS_PROJECTS_URL": server.URL, "QITS_GUIDE_VARIANT": "adhoc"}
	for args, want := range map[string]string{
		"guide":            "/projects/api/guide?for=adhoc",
		"guide --for desk": "/projects/api/guide?for=desk",
	} {
		if _, _, err := run(t, adhocAgent, "", strings.Fields(args)...); err != nil || asked != want {
			t.Errorf("an ad-hoc agent's %s: %s %v", args, asked, err)
		}
	}
	for args, want := range map[string]string{
		"guide --list --for desk":   "Give --list or --for, not both.",
		"guide --list --hash-only":  "Give --list or --hash-only, not both.",
		"guide --for me":            "--for must be one of workstation, agent, project-agent, desk, refinement, adhoc, not 'me'.",
		"guide --projects-url x --": "--projects-url is gone",
	} {
		if _, _, err := run(t, env, "", strings.Fields(args)...); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}

	answer = `{"variants":[{"name":"desk","description":"The desk."},{"name":"project-agent","description":"An agent."}]}`
	if out, _, err := run(t, env, "", "guide", "--list"); err != nil ||
		out != "VARIANT        WHAT IT IS FOR\ndesk           The desk.\nproject-agent  An agent.\n" {
		t.Errorf("%q %v", out, err)
	}
	answer = `{"markdown":"old"}`
	if out, _, err := run(t, env, "", "guide"); err != nil || out != "old\n" {
		t.Errorf("%q %v", out, err)
	}
	if _, _, err := run(t, env, "", "guide", "--hash-only"); err == nil || !strings.Contains(err.Error(), "no guide-hash") {
		t.Error(err)
	}
	answer = `<html>`
	if _, _, err := run(t, env, "", "guide"); err == nil || !strings.Contains(err.Error(), "not JSON") {
		t.Error(err)
	}
	// A refusal is no missing network: the copy would hide it.
	status = 403
	if out, _, err := run(t, env, "", "guide", "--for", "workstation"); err == nil || out != "" {
		t.Errorf("%q %v", out, err)
	}
}

func TestTheGuideThatComesWithQits(t *testing.T) {
	signedOut := platform.Env{"XDG_CONFIG_HOME": t.TempDir()}
	out, errs, err := run(t, signedOut, "", "guide")
	if err != nil || out != shipped || !strings.HasPrefix(errs, "Not signed in") || !strings.Contains(errs, "built with") {
		t.Errorf("%q %v", errs, err)
	}
	if !strings.HasPrefix(shipped, "guide-hash: ") || !strings.Contains(shipped, "qits login") {
		t.Error("the copy is not the workstation guide")
	}
	offline := platform.Env{"QITS_TOKEN": "x", "QITS_PROJECTS_URL": "http://127.0.0.1:1"}
	if out, _, err := run(t, offline, "", "guide", "--for", "workstation"); err != nil || out != shipped {
		t.Error(err)
	}
	// There is no copy of the others, and an old hash would be wrong.
	for _, args := range []string{"guide --for desk", "guide --hash-only", "guide --list"} {
		out, _, err := run(t, signedOut, "", strings.Fields(args)...)
		if refused, _ := err.(*failure.Error); refused == nil || refused.Exit != failure.Usage || out != "" {
			t.Errorf("%s: %q %v", args, out, err)
		}
	}
}

func TestSkill(t *testing.T) {
	out, _, err := run(t, platform.Env{}, "", "skill")
	if want := "---\nname: qits\ndescription: \"Say \\\"it\\\".\"\n---\n\n# qits\n"; err != nil || out != want {
		t.Errorf("%q %v", out, err)
	}
}
