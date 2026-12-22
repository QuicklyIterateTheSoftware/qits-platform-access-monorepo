package deployments

import (
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const (
	apps     = "/deployments/api/applications"
	settings = "/deployments/api/settings"
	listed   = `{"applications":[{"id":"e2:a","name":"a","environmentName":"prod"},{"id":"e1:a","name":"a","environmentName":"dev"}]}`
)

func run(s *testkit.Services, stdin, line string) commandtest.Outcome {
	return commandtest.Run(Commands(), s.Env(), stdin, strings.Fields(line)...)
}

// The value of a setting reaches the service and nothing else.
func TestASettingIsNeverPrinted(t *testing.T) {
	line := "deployments settings set --application a --environment dev --key K"
	put := "PUT " + settings + "/a/dev/K"
	for _, flag := range []string{"", " --secret"} {
		s := testkit.NewServices(t, put, `{"application":"a","key":"K","value":"HUSH","secret":false}`)
		for _, form := range []string{"", " -o json"} {
			got := run(s, "HUSH\n", line+flag+form)
			if got.Exit != 0 || strings.Contains(got.Out+got.Err, "HUSH") || !strings.Contains(got.Out, map[string]string{"": "********", " -o json": `"value" : null`}[form]) {
				t.Errorf("%+v", got)
			}
		}
		if want := put + ` {"secret":` + map[string]string{"": "false", " --secret": "true"}[flag] + `,"value":"HUSH"}`; s.Asked()[1] != want {
			t.Error("not", want)
		}
	}
	s := testkit.NewServices(t, put, "400 {}")
	if got := run(s, "HUSH", line); got.Exit != 1 || strings.Contains(got.Err, "HUSH") {
		t.Errorf("%+v", got)
	}
	s.Asked()
	if got := run(s, "\n", line); got.Exit != 2 || len(s.Asked()) > 0 || !strings.HasPrefix(got.Err, "Nothing on stdin") {
		t.Errorf("%+v", got)
	}
	// A refused line does not repeat what may be a secret typed at the wrong place.
	for _, c := range Commands() {
		if c.Command.Command == "deployments settings set" && c.Stdin != "body.value" {
			t.Error("the value must come from stdin")
		}
	}
}

func TestPreview(t *testing.T) {
	path := "GET " + settings + "/preview/a/dev"
	s := testkit.NewServices(t, path, `{"application":"a","environment":"dev","added":[{"key":"A","value":"1"},{"key":"S","value":"HUSH","secret":true}],`+
		`"removed":[{"key":"R"}],"changed":[{"key":"C","from":"1","to":"2"}],"kept":[{"key":"K","value":"k"}],"unchanged":4}`, path, `{"unchanged":1}`)
	want := "+ A=1\n+ S=********\n- R=********\n~ C 1 -> 2\n= K=k\n4 unchanged.\nApply it now with: qits deployments redeploy --application a --environment dev\n"
	if got := run(s, "", "deployments settings preview --application a --environment dev"); got.Out != want {
		t.Errorf("%+v", got)
	}
	if got := run(s, "", "deployments settings preview --application a --environment dev --include-extras"); got.Out != "1 unchanged.\n" {
		t.Errorf("%+v", got)
	}
	if asked := s.Asked(); !slices.Equal(asked, []string{path, path + "?extras=include"}) {
		t.Errorf("%q", asked)
	}
}

func TestApplications(t *testing.T) {
	answer := `{"applicationName":"a","environmentId":"e1","version":"2","deploymentId":"d","serviceName":"s","previousStatus":"ACTIVE","fromVersion":"2","toVersion":"1"}`
	at := func(verb string) string { return "POST " + apps + "/e1%3Aa/" + verb }
	s := testkit.NewServices(t, "GET "+apps, listed, at("redeploy"), answer, at("retire"), answer, at("rollback"), answer,
		at("decommission"), `{"applicationName":"a","removedArtifacts":[{"type":"docker","name":"qits/a","versions":["1","2"]}]}`, at("decommission"), answer,
		"GET "+apps+"/e1%3Aa/decommissions", `{"decommissions":[{"decommissionedAt":"w","repositories":["r"],"removed":[{"type":"docker","name":"n","versions":["1"]}]},{"actor":"me","removed":[]},{"failureDetail":"oops"}]}`)
	for _, c := range []struct {
		line, out string
		asked     []string
	}{
		{"redeploy --application a --environment dev", "Redeploying a@2 in dev (queued as deployment d)\n", []string{"GET " + apps, at("redeploy")}},
		{"redeploy --application e1:a", "Redeploying a@2 in e1 (", []string{at("redeploy")}},
		{"retire --application e1:a", "Retiring a in e1 (queued; removes service s, was ACTIVE)\n", []string{at("retire")}},
		{"rollback --application e1:a --version 1 --reason bad", "Rolling a in e1 back from 2 to 1 (queued; replaces deployment d)\n", []string{at("rollback") + ` {"reason":"bad","version":"1"}`}},
		{"decommission --application e1:a --repository r", "Decommissioned a in - (was -)\nDeleted for good:\nTYPE    REPOSITORY  NAME    VERSIONS\ndocker  -           qits/a  1, 2\n", []string{at("decommission") + ` {"repositories":["r"]}`}},
		{"decommission --application e1:a", "Decommissioned a in e1 (was ACTIVE)\nNo published artifact was left to delete.\n", []string{at("decommission") + ` {}`}},
		{"decommissions --application e1:a", "WHEN  ACTOR        OUTCOME  REPOSITORIES  REMOVED\nw     an operator  -        r             docker n 1\n-     me           -        -             nothing left\n-     an operator  -        -             failed: oops\n",
			[]string{"GET " + apps + "/e1%3Aa/decommissions"}},
	} {
		if got := run(s, "", "deployments "+c.line); got.Exit != 0 || !strings.HasPrefix(got.Out, c.out) {
			t.Errorf("%s: %+v", c.line, got)
		}
		if asked := s.Asked(); !slices.Equal(asked, c.asked) {
			t.Errorf("%s: %q", c.line, asked)
		}
	}
	if got := run(s, "", "deployments retire --application a"); got.Exit != 2 || len(s.Asked()) > 0 {
		t.Errorf("%+v", got)
	}
	if got := run(s, "", "deployments retire --application a --environment nope"); got.Exit != 1 || got.Err != "qits-deployments lists no application a in nope." {
		t.Errorf("%+v", got)
	}
	if got := run(testkit.NewServices(t), "", "deployments retire --application a --environment dev"); got.Exit != 1 {
		t.Errorf("%+v", got)
	}
}

func TestGrants(t *testing.T) {
	s := testkit.NewServices(t, "GET /deployments/api/egress-grants",
		`{"routes":[{"principal":"project:p","name":"one","methods":["GET","PUT"]},{"application":"a","name":"two"}],"refused":[{"application":"b","reason":"bad"}]}`)
	if got := run(s, "", "egress grants list"); !strings.Contains(got.Out, "GET, PUT") || !strings.Contains(got.Out, "application:a") || !strings.Contains(got.Out, "\nRefused:\n") {
		t.Errorf("%+v", got)
	}
	if got := run(s, "", "egress grants list --application a"); strings.Contains(got.Out, "one") || !strings.Contains(got.Out, "two") {
		t.Errorf("%+v", got)
	}
	if got := run(s, "", "egress grants list --application a --principal b"); got.Exit != 2 {
		t.Errorf("%+v", got)
	}
}
