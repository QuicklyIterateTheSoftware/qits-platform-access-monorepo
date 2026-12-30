package deployments

import (
	"context"
	"io"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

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

func TestSettingTerminalPrompt(t *testing.T) {
	const line = "deployments settings set --application a --environment dev --key K"
	const put = "PUT " + settings + "/a/dev/K"

	for _, secret := range []bool{false, true} {
		s := testkit.NewServices(t, put, `{"application":"a","environment":"dev","key":"K","value":"HUSH","secret":true,"updatedBy":"jordan"}`)
		var out, errs strings.Builder
		p := &platform.Platform{Env: s.Env(), Err: &errs}
		app := &cli.App{
			In:          strings.NewReader("HUSH\n"),
			Terminal:    true,
			Out:         &out,
			Err:         &errs,
			Platform:    p,
			HandWritten: Commands(),
			Store:       &index.Store{Platform: p},
		}
		args := strings.Fields(line)
		if secret {
			args = append(args, "--secret")
		}
		exit := app.Run(context.Background(), args)
		if exit != 0 {
			t.Fatalf("secret=%v: exit=%d out=%q err=%q", secret, exit, out.String(), errs.String())
		}
		if strings.Contains(out.String()+errs.String(), "HUSH") {
			t.Errorf("secret=%v: value leaked in output: out=%q err=%q", secret, out.String(), errs.String())
		}
		if !strings.Contains(out.String(), "********") {
			t.Errorf("secret=%v: expected masked table: %q", secret, out.String())
		}
		if secret && !strings.Contains(errs.String(), "input hidden") {
			t.Errorf("expected hidden prompt on stderr, got %q", errs.String())
		}
		if !secret && !strings.Contains(errs.String(), "Enter value for K:") {
			t.Errorf("expected plain prompt on stderr, got %q", errs.String())
		}
		wantSecret := "false"
		if secret {
			wantSecret = "true"
		}
		if asked := s.Asked(); len(asked) != 1 || asked[0] != put+` {"secret":`+wantSecret+`,"value":"HUSH"}` {
			t.Errorf("secret=%v: asked=%v", secret, asked)
		}
	}

	// Empty input on a terminal exits 2 and sends nothing.
	s := testkit.NewServices(t, put, `{}`)
	var out, errs strings.Builder
	p := &platform.Platform{Env: s.Env(), Err: &errs}
	app := &cli.App{
		In:          strings.NewReader("\n"),
		Terminal:    true,
		Out:         &out,
		Err:         &errs,
		Platform:    p,
		HandWritten: Commands(),
		Store:       &index.Store{Platform: p},
	}
	if exit := app.Run(context.Background(), strings.Fields(line+" --secret")); exit != 2 || len(s.Asked()) != 0 || !strings.Contains(errs.String(), "Nothing was entered") {
		t.Errorf("empty terminal: exit=%d asked=%v err=%q", exit, s.Asked(), errs.String())
	}
}

func TestSettingSecretRealPTYNoEchoAndRestoresEcho(t *testing.T) {
	const line = "deployments settings set --application a --environment dev --key API_TOKEN --secret"
	const put = "PUT " + settings + "/a/dev/API_TOKEN"

	for _, tc := range []struct {
		name     string
		resp     string
		wantExit int
		secret   string
	}{
		{"stored", `{"application":"a","environment":"dev","key":"API_TOKEN","value":"ignored","secret":true,"updatedBy":"jordan"}`, 0, "zxq-hidden-secret-123"},
		{"api-error", `400 {"error":"bad"}`, 1, "zxq-error-secret-456"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testkit.NewServices(t, put, tc.resp)
			person, program, err := testkit.PseudoTerminal(100, 30)
			if err != nil {
				t.Fatal(err)
			}
			defer person.Close()
			defer program.Close()

			before, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}

			p := &platform.Platform{Env: s.Env(), Err: program}
			app := &cli.App{
				In:          program,
				Terminal:    true,
				Out:         program,
				Err:         program,
				Platform:    p,
				HandWritten: Commands(),
				Store:       &index.Store{Platform: p},
			}

			exitCh := make(chan int, 1)
			go func() {
				exitCh <- app.Run(context.Background(), strings.Fields(line))
			}()

			buf := make([]byte, 256)
			var seen strings.Builder
			for !strings.Contains(seen.String(), "(input hidden): ") {
				n, err := person.Read(buf)
				if err != nil {
					t.Fatal(err)
				}
				seen.Write(buf[:n])
			}
			if _, err := io.WriteString(person, tc.secret+"\r"); err != nil {
				t.Fatal(err)
			}

			if exit := <-exitCh; exit != tc.wantExit {
				t.Errorf("exit=%d want %d", exit, tc.wantExit)
			}

			after, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
			if err != nil {
				t.Fatal(err)
			}
			if *after != *before {
				t.Errorf("terminal mode not restored: got %+v want %+v", *after, *before)
			}

			_ = program.Close()
			for {
				n, err := person.Read(buf)
				if n > 0 {
					seen.Write(buf[:n])
				}
				if err != nil {
					break
				}
			}
			output := seen.String()
			for n := 3; n <= len(tc.secret); n++ {
				if strings.Contains(output, tc.secret[:n]) {
					t.Fatalf("secret prefix %q leaked in PTY output: %q", tc.secret[:n], output)
				}
			}
			for _, l := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
				if _, afterPrompt, ok := strings.Cut(l, "(input hidden):"); ok && strings.TrimSpace(afterPrompt) != "" {
					t.Fatalf("text echoed after hidden prompt: %q", l)
				}
			}
		})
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

// `deployments homes list` shows storage layout and unmoved Docker volumes so
// services not yet moved to /srv/<project>/<component>/ stand out (qits-5999).
func TestHomesListShowsStorageAndUnmovedVolumes(t *testing.T) {
	s := testkit.NewServices(t, "GET /deployments/api/service-homes", `{"services":[
		{"service":"dev-qits-artifacts","applicationName":"qits-artifacts","environmentName":"dev","home":"nodes","node":"n1","storage":"docker-volume","unmovedVolumes":["qits-artifacts-goservice-data"],"nodesId":"00000000-0000-4000-8000-000000000001","problem":null,"changedAt":"2026-12-30T18:00:00Z","changedBy":"op"},
		{"service":"dev-qits-certs","applicationName":"qits-certs","environmentName":"dev","home":"nodes","node":"n1","storage":"directory","nodesId":"00000000-0000-4000-8000-000000000002","problem":null,"changedAt":"2026-12-30T18:00:00Z","changedBy":"op"},
		{"service":"dev-qits-ci","applicationName":"qits-ci","environmentName":"dev","home":"nodes","node":"n1","nodesId":"00000000-0000-4000-8000-000000000003","problem":null,"changedAt":"2026-12-30T18:00:00Z","changedBy":"op"}
	]}`)
	table := generated(t, s, "deployments homes list")
	if table.Exit != 0 {
		t.Fatalf("table exit=%d err=%q", table.Exit, table.Err)
	}
	for _, want := range []string{"STORAGE", "UNMOVED VOLUMES", "docker-volume", "qits-artifacts-goservice-data", "directory"} {
		if !strings.Contains(table.Out, want) {
			t.Errorf("table missing %q:\n%s", want, table.Out)
		}
	}
	raw := generated(t, s, "deployments homes list -o json")
	if raw.Exit != 0 {
		t.Fatalf("json exit=%d err=%q", raw.Exit, raw.Err)
	}
	for _, want := range []string{`"storage" : "docker-volume"`, `"unmovedVolumes" : [ "qits-artifacts-goservice-data" ]`, `"storage" : "directory"`} {
		if !strings.Contains(raw.Out, want) {
			t.Errorf("json missing %q:\n%s", want, raw.Out)
		}
	}
}

// `deployments redeploy --cutover-storage` sends cutoverStorage=true (qits-5999).
func TestRedeployCutoverStorage(t *testing.T) {
	const post = "POST /deployments/api/applications/a/redeploy"
	s := testkit.NewServices(t, post, `{"applicationName":"a","environmentName":"dev","version":"2026.1230.180000","deploymentId":"00000000-0000-4000-8000-000000000002"}`)

	got := generated(t, s, "deployments redeploy --application a --environment dev")
	if got.Exit != 0 {
		t.Fatalf("plain redeploy: %+v", got)
	}
	if asked := s.Asked(); len(asked) != 1 || asked[0] != post+"?environment=dev" {
		t.Errorf("plain redeploy asked=%q", asked)
	}

	got = generated(t, s, "deployments redeploy --application a --environment dev --cutover-storage")
	if got.Exit != 0 {
		t.Fatalf("cutover redeploy: %+v", got)
	}
	if asked := s.Asked(); len(asked) != 1 || asked[0] != post+"?cutoverStorage=true&environment=dev" {
		t.Errorf("cutover redeploy asked=%q", asked)
	}

	help := strings.Join(strings.Fields(generated(t, s, "deployments redeploy --help").Out), " ")
	if !strings.Contains(help, "--cutover-storage") {
		t.Errorf("help missing --cutover-storage: %s", help)
	}
}
