package egress

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestResolveSecretName(t *testing.T) {
	for _, tc := range []struct {
		secret, project string
		wantFull        string
		wantKey         string
		wantErr         bool
	}{
		{"HETZNER_DNS", "", "HETZNER_DNS", "QITS_EGRESS_SECRET_HETZNER_DNS", false},
		{"GITHUB_BACKUP", "qits", "PROJECT_QITS_GITHUB_BACKUP", "QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP", false},
		{"github_backup", "my-app", "PROJECT_MY_APP_GITHUB_BACKUP", "QITS_EGRESS_SECRET_PROJECT_MY_APP_GITHUB_BACKUP", false},
		{"PROJECT_QITS_GITHUB_BACKUP", "", "PROJECT_QITS_GITHUB_BACKUP", "QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP", false},
		{"PROJECT_QITS_GITHUB_BACKUP", "qits", "PROJECT_QITS_GITHUB_BACKUP", "QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP", false},
		{"QITS_EGRESS_SECRET_HETZNER_DNS", "", "HETZNER_DNS", "QITS_EGRESS_SECRET_HETZNER_DNS", false},
		{"QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP", "qits", "PROJECT_QITS_GITHUB_BACKUP", "QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP", false},
		{"PROJECT_OTHER_GITHUB_BACKUP", "qits", "", "", true},
		{"PROJECT_QITS_", "qits", "", "", true},
		{"../escape", "", "", "", true},
		{"", "", "", "", true},
		{"GITHUB_BACKUP", "../bad", "", "", true},
	} {
		full, key, err := resolveSecretName(tc.secret, tc.project)
		if (err != nil) != tc.wantErr {
			t.Errorf("resolveSecretName(%q, %q): err=%v wantErr=%v", tc.secret, tc.project, err, tc.wantErr)
			continue
		}
		if full != tc.wantFull || key != tc.wantKey {
			t.Errorf("resolveSecretName(%q, %q) = (%q, %q), want (%q, %q)", tc.secret, tc.project, full, key, tc.wantFull, tc.wantKey)
		}
	}
}

func TestSecretsSetPipedAcceptedAndStored(t *testing.T) {
	const (
		secret = "ghp_super_secret_token_xyz"
		test   = "POST /egress/api/secrets/PROJECT_QITS_GITHUB_BACKUP/test"
		put    = "PUT /deployments/api/settings/qits-egress-goservice/dev/QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP"
	)
	w := clitest.New(t, Commands(),
		test, `{"accepted":true,"status":200,"target":"https://api.github.com/rate_limit","detail":"accepted (HTTP 200)","expiresAt":"2027-12-28T00:00:00Z"}`,
		put, `{"application":"qits-egress-goservice","environment":"dev","key":"QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP","secret":true,"value":null,"updatedBy":"jordan"}`,
	)

	asked := w.Want(secret+"\n", "egress secrets set GITHUB_BACKUP --project qits", 0,
		"Accepted by https://api.github.com/rate_limit (HTTP 200), expires 2027-12-28T00:00:00Z.",
		"Stored QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP for qits-egress-goservice (dev) as ********.",
		"redeploys qits-egress-goservice automatically",
		"!"+secret,
	)
	if len(asked) != 2 {
		t.Fatalf("expected 2 requests, got %v", asked)
	}
	if asked[0] != test+` {"value":"`+secret+`"}` {
		t.Errorf("first request = %q", asked[0])
	}
	if asked[1] != put+` {"secret":true,"value":"`+secret+`"}` {
		t.Errorf("second request = %q", asked[1])
	}

	// JSON output also never leaks the secret.
	w.Want(secret+"\r\n", "egress secrets set GITHUB_BACKUP --project qits -o json", 0,
		`"secret" : "PROJECT_QITS_GITHUB_BACKUP"`,
		`"settingKey" : "QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP"`,
		`"accepted" : true`,
		`"stored" : true`,
		"!"+secret,
	)
}

func TestSecretsSetTerminalShowsHintAndPrompts(t *testing.T) {
	const (
		secret = "ghp_terminal_secret_456"
		list   = "GET /egress/api/secrets"
		test   = "POST /egress/api/secrets/PROJECT_QITS_GITHUB_BACKUP/test"
		put    = "PUT /deployments/api/settings/qits-egress-goservice/dev/QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP"
	)
	w := clitest.New(t, Commands(),
		list, `{"secrets":[{"name":"PROJECT_QITS_GITHUB_BACKUP","description":"Backup pushes to GitHub","createTokenUrl":"https://github.com/settings/personal-access-tokens/new?target_name=QuicklyIterateTheSoftware","createTokenNote":"Choose All repositories on GitHub (GitHub cannot preselect it)."}]}`,
		test, `{"accepted":true,"status":200,"target":"https://api.github.com/rate_limit","detail":"accepted (HTTP 200)","expiresAt":null}`,
		put, `{"application":"qits-egress-goservice","environment":"dev","key":"QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP","secret":true,"value":null,"updatedBy":"jordan"}`,
	)
	w.Terminal = true

	asked := w.Want(secret+"\n", "egress secrets set GITHUB_BACKUP --project qits", 0,
		"Backup pushes to GitHub",
		"Create a token: https://github.com/settings/personal-access-tokens/new?target_name=QuicklyIterateTheSoftware",
		"Note: Choose All repositories on GitHub (GitHub cannot preselect it).",
		"Enter value for PROJECT_QITS_GITHUB_BACKUP (input hidden):",
		"Accepted by https://api.github.com/rate_limit (HTTP 200).",
		"!"+secret,
	)
	if len(asked) != 3 || asked[0] != list {
		t.Fatalf("asked=%v", asked)
	}

	// If GET /egress/api/secrets fails, the command still prompts, tests, and stores.
	w2 := clitest.New(t, Commands(),
		list, `500 {"error":"unavailable"}`,
		test, `{"accepted":true,"status":200,"target":"https://api.github.com/rate_limit","detail":"accepted (HTTP 200)","expiresAt":null}`,
		put, `{"application":"qits-egress-goservice","environment":"dev","key":"QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP","secret":true,"value":null,"updatedBy":"jordan"}`,
	)
	w2.Terminal = true
	w2.Want(secret+"\n", "egress secrets set GITHUB_BACKUP --project qits", 0,
		"Enter value for PROJECT_QITS_GITHUB_BACKUP (input hidden):",
		"Stored QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP",
		"!"+secret,
	)
}

func TestSecretsSetRefusedDoesNotStore(t *testing.T) {
	const (
		secret = "bad_token_value_never_print"
		test   = "POST /egress/api/secrets/HETZNER_DNS/test"
		put    = "PUT /deployments/api/settings/qits-egress-goservice/dev/QITS_EGRESS_SECRET_HETZNER_DNS"
	)
	w := clitest.New(t, Commands(),
		test, `{"accepted":false,"status":401,"target":"https://api.hetzner.cloud/v1/zones?per_page=1","detail":"upstream returned HTTP 401","expiresAt":null}`,
		put, `{}`,
	)
	asked := w.Want(secret+"\n", "egress secrets set HETZNER_DNS", 1,
		"The target https://api.hetzner.cloud/v1/zones?per_page=1 refused the secret (HTTP 401: upstream returned HTTP 401). Nothing was stored.",
		"!"+secret,
	)
	if len(asked) != 1 || asked[0] != test+` {"value":"`+secret+`"}` {
		t.Fatalf("must not call deployments PUT on refusal; asked=%v", asked)
	}
}

func TestSecretsSetTestErrorsDoNotStore(t *testing.T) {
	const secret = "candidate_token_789"
	for _, tc := range []struct {
		status string
		want   string
	}{
		{"404", "is not declared in qits-egress's grant table"},
		{"502", "Could not reach the target"},
		{"403", "Nothing was stored."},
	} {
		w := clitest.New(t, Commands(),
			"POST /egress/api/secrets/HETZNER_DNS/test", tc.status+` {"error":"nope"}`,
			"PUT /deployments/api/settings/qits-egress-goservice/dev/QITS_EGRESS_SECRET_HETZNER_DNS", `{}`,
		)
		asked := w.Want(secret+"\n", "egress secrets set HETZNER_DNS", 1, tc.want, "!"+secret)
		if len(asked) != 1 {
			t.Errorf("status=%s: must not store; asked=%v", tc.status, asked)
		}
	}
}

func TestSecretsSetSkipTestAndEnvironment(t *testing.T) {
	const (
		secret = "hetzner_token_skip_test"
		put    = "PUT /deployments/api/settings/qits-egress-goservice/prod/QITS_EGRESS_SECRET_HETZNER_DNS"
	)
	w := clitest.New(t, Commands(),
		put, `{"application":"qits-egress-goservice","environment":"prod","key":"QITS_EGRESS_SECRET_HETZNER_DNS","secret":true,"value":null,"updatedBy":"jordan"}`,
	)
	asked := w.Want(secret, "egress secrets set HETZNER_DNS --environment prod --skip-test", 0,
		"Skipped target test (--skip-test).",
		"Stored QITS_EGRESS_SECRET_HETZNER_DNS for qits-egress-goservice (prod) as ********.",
		"!"+secret,
	)
	if len(asked) != 1 || asked[0] != put+` {"secret":true,"value":"`+secret+`"}` {
		t.Fatalf("asked=%v", asked)
	}
}

func TestSecretsSetEmptyInputAndNoMCP(t *testing.T) {
	w := clitest.New(t, Commands())
	if asked := w.Want("\n", "egress secrets set HETZNER_DNS", 2, "Nothing on stdin"); len(asked) != 0 {
		t.Errorf("piped empty should send nothing: %v", asked)
	}
	w.Terminal = true
	if asked := w.Want("\n", "egress secrets set HETZNER_DNS", 2, "Nothing was entered"); len(asked) != 0 && !strings.HasPrefix(asked[0], "GET /egress/api/secrets") {
		t.Errorf("terminal empty should not test or store: %v", asked)
	}
	for _, c := range Commands() {
		if c.Command.Command == "egress secrets set" && c.NoMCP == "" {
			t.Error("egress secrets set must set NoMCP")
		}
	}
}

func TestSecretsSetRealPTYPasteDuringPlatformQuery(t *testing.T) {
	const secret = "ghp_early_paste_during_query_999"

	hintStarted := make(chan struct{})
	releaseHint := make(chan struct{})
	var (
		mu    sync.Mutex
		asked []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+string(body)))
		mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /egress/api/secrets":
			close(hintStarted)
			<-releaseHint
			_, _ = io.WriteString(w, `{"secrets":[{"name":"HETZNER_DNS","description":"DNS records","createTokenUrl":"https://console.hetzner.cloud/"}]}`)
		case "POST /egress/api/secrets/HETZNER_DNS/test":
			_, _ = io.WriteString(w, `{"accepted":true,"status":200,"target":"https://api.hetzner.cloud/v1/zones?per_page=1","detail":"ok","expiresAt":null}`)
		case "PUT /deployments/api/settings/qits-egress-goservice/dev/QITS_EGRESS_SECRET_HETZNER_DNS":
			_, _ = io.WriteString(w, `{"application":"qits-egress-goservice","environment":"dev","key":"QITS_EGRESS_SECRET_HETZNER_DNS","secret":true,"value":null,"updatedBy":"jordan"}`)
		default:
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	defer srv.Close()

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

	env := map[string]string{
		"QITS_TOKEN":           "made-up",
		"QITS_EGRESS_URL":      srv.URL,
		"QITS_DEPLOYMENTS_URL": srv.URL,
	}
	p := &platform.Platform{Env: env, Err: program}
	app := &cli.App{
		In:          program,
		Terminal:    true,
		Out:         program,
		Err:         program,
		Platform:    p,
		HandWritten: Commands(),
		Store:       &index.Store{Platform: p},
	}

	outCh := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(person)
		outCh <- string(raw)
	}()

	exitCh := make(chan int, 1)
	go func() {
		exitCh <- app.Run(context.Background(), []string{"egress", "secrets", "set", "HETZNER_DNS"})
	}()

	// Wait until GET /egress/api/secrets is in flight (before prompt is printed).
	select {
	case <-hintStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for GET /egress/api/secrets")
	}

	// Echo MUST already be off while the platform query is running.
	during, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	if during.Lflag&unix.ECHO != 0 {
		t.Error("expected ECHO off during GET /egress/api/secrets")
	}

	// Paste the full secret right now, while the HTTP call is still blocked.
	if _, err := io.WriteString(person, secret+"\r"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	close(releaseHint)

	exit := <-exitCh
	if exit != 0 {
		_ = program.Close()
		t.Fatalf("expected exit 0, got %d; output=%q", exit, <-outCh)
	}

	after, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	if *after != *before {
		t.Errorf("terminal mode not restored: got %+v want %+v", *after, *before)
	}

	_ = program.Close()
	got := <-outCh
	assertNoSecretLeak(t, got, secret)
	if !strings.Contains(got, "Stored QITS_EGRESS_SECRET_HETZNER_DNS") {
		t.Errorf("missing success output: %q", got)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 3 || !strings.Contains(asked[1], secret) || !strings.Contains(asked[2], secret) {
		t.Errorf("unexpected requests: %v", asked)
	}
}

func TestSecretsSetRealPTYRightAfterPromptAndRefusalError(t *testing.T) {
	for _, tc := range []struct {
		name     string
		testResp string
		wantExit int
		wantPUT  bool
		secret   string
	}{
		{
			name:     "accepted-after-prompt",
			testResp: `{"accepted":true,"status":200,"target":"https://api.hetzner.cloud/v1/zones?per_page=1","detail":"ok","expiresAt":null}`,
			wantExit: 0,
			wantPUT:  true,
			secret:   "ghp_prompt_accepted_token_111",
		},
		{
			name:     "refused-401-restores-echo",
			testResp: `{"accepted":false,"status":401,"target":"https://api.hetzner.cloud/v1/zones?per_page=1","detail":"upstream returned HTTP 401","expiresAt":null}`,
			wantExit: 1,
			wantPUT:  false,
			secret:   "ghp_prompt_refused_token_222",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testkit.NewServices(t,
				"GET /egress/api/secrets", `{"secrets":[{"name":"HETZNER_DNS","description":"DNS records"}]}`,
				"POST /egress/api/secrets/HETZNER_DNS/test", tc.testResp,
				"PUT /deployments/api/settings/qits-egress-goservice/dev/QITS_EGRESS_SECRET_HETZNER_DNS", `{"application":"qits-egress-goservice","environment":"dev","key":"QITS_EGRESS_SECRET_HETZNER_DNS","secret":true,"value":null,"updatedBy":"jordan"}`,
			)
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
				exitCh <- app.Run(context.Background(), []string{"egress", "secrets", "set", "HETZNER_DNS"})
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

			exit := <-exitCh
			if exit != tc.wantExit {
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
			assertNoSecretLeak(t, seen.String(), tc.secret)

			asked := s.Asked()
			hasPUT := false
			for _, req := range asked {
				if strings.HasPrefix(req, "PUT ") {
					hasPUT = true
				}
			}
			if hasPUT != tc.wantPUT {
				t.Errorf("hasPUT=%v want %v; asked=%v", hasPUT, tc.wantPUT, asked)
			}
		})
	}
}

func assertNoSecretLeak(t *testing.T, output, secret string) {
	t.Helper()
	if strings.Contains(output, secret) {
		t.Fatalf("full secret leaked in PTY output: %q", output)
	}
	for n := 3; n <= len(secret); n++ {
		if strings.Contains(output, secret[:n]) {
			t.Fatalf("secret prefix %q leaked in PTY output: %q", secret[:n], output)
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		if _, after, ok := strings.Cut(line, "(input hidden):"); ok && strings.TrimSpace(after) != "" {
			t.Fatalf("text echoed after hidden prompt: %q", line)
		}
	}
}
