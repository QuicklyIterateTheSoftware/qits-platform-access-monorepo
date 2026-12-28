package deployments

import (
	"context"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const settings = "/deployments/api/settings"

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

// generated runs a command of the shipped index.
func generated(t *testing.T, s *testkit.Services, line string) commandtest.Outcome {
	t.Helper()
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	var out, errs strings.Builder
	p := &platform.Platform{Env: s.Env(), Err: &errs}
	app := &cli.App{In: strings.NewReader(""), Out: &out, Err: &errs, Platform: p, HandWritten: Commands(), Store: &index.Store{Platform: p, Shipped: shipped}}
	exit := app.Run(context.Background(), strings.Fields(line))
	return commandtest.Outcome{Out: out.String(), Err: errs.String(), Exit: exit}
}

// The databases are held, let go, or left as they are; the help says that they are deleted (qits-5690).
func TestARetirementHoldsTheDatabasesOnlyWhenAsked(t *testing.T) {
	const line, post = "deployments retire --application a --environment dev", "POST /deployments/api/applications/a/retire"
	s := testkit.NewServices(t, post, `{"applicationName":"a","environmentName":"dev","serviceName":"dev-a","previousStatus":"ACTIVE",
		"databaseNotice":"The database a is deleted for good after 2027-01-04T18:00:00Z, with its role."}`)
	for option, body := range map[string]string{"": "", " --keep-database": ` {"keepDatabase":true}`, " --no-keep-database": ` {"keepDatabase":false}`} {
		got := generated(t, s, line+option)
		if got.Exit != 0 || !strings.Contains(got.Out, "The database a is deleted for good after 2027-01-04T18:00:00Z") {
			t.Errorf("%q: %+v", option, got)
		}
		if asked := s.Asked(); len(asked) != 1 || asked[0] != post+"?environment=dev"+body {
			t.Errorf("%q: %q", option, asked)
		}
	}
	if help := strings.Join(strings.Fields(generated(t, s, "deployments retire --help").Out), " "); !strings.Contains(help, "DELETED FOR GOOD 7 days later") || !strings.Contains(help, "--keep-database") {
		t.Error(help)
	}
}

// A service from before qits-5690 ignores the flag, and would delete what the person wants to keep.
func TestAHoldThatTheServiceDoesNotKnowIsAnError(t *testing.T) {
	const line = "deployments retire --application a --environment dev"
	s := testkit.NewServices(t, "POST /deployments/api/applications/a/retire", `{"applicationName":"a","environmentName":"dev","serviceName":"dev-a","previousStatus":"ACTIVE"}`)
	for _, form := range []string{"", " -o json"} {
		got := generated(t, s, line+" --keep-database"+form)
		if got.Exit != 1 || !strings.Contains(got.Err, "The databases are NOT held") || !strings.Contains(got.Out, "dev-a") {
			t.Errorf("%+v", got)
		}
		for _, option := range []string{"", " --no-keep-database"} {
			if got := generated(t, s, line+option+form); got.Exit != 0 || got.Err != "" {
				t.Errorf("%q: %+v", option, got)
			}
		}
	}
}

// The applications table shows each application's rollback floor, and -o json includes the reason too (qits-5516).
func TestApplicationsShowRollbackFloor(t *testing.T) {
	s := testkit.NewServices(t, "GET /deployments/api/applications", `{"applications":[
		{"name":"floored","environmentName":"dev","repositoryName":"floored-repo","rollbackFloor":"2026.1228.13705","rollbackFloorReason":"needs newer release","branch":null,"createdAt":"2026-01-01T00:00:00Z"},
		{"name":"plain","environmentName":"dev","repositoryName":"plain-repo","rollbackFloor":null,"rollbackFloorReason":null,"branch":null,"createdAt":"2026-01-01T00:00:00Z"}
	]}`)
	table := generated(t, s, "deployments applications")
	if table.Exit != 0 || !strings.Contains(table.Out, "ROLLBACK FLOOR") || !strings.Contains(table.Out, "2026.1228.13705") {
		t.Errorf("table: %+v", table)
	}
	raw := generated(t, s, "deployments applications -o json")
	if raw.Exit != 0 || !strings.Contains(raw.Out, `"rollbackFloor" : "2026.1228.13705"`) || !strings.Contains(raw.Out, `"rollbackFloorReason" : "needs newer release"`) {
		t.Errorf("json: %+v", raw)
	}
	if help := strings.Join(strings.Fields(generated(t, s, "deployments rollback --help").Out), " "); !strings.Contains(help, "rollback floor") {
		t.Errorf("help: %s", help)
	}
}
