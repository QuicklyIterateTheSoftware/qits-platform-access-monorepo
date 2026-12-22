package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

// apps are the services a command may call. One that is missing here has the
// address <app>.qits.no-platform.invalid, which cannot exist.
var apps = []string{"agents", "certificates", "ci", "configuration", "containers", "database", "deployments", "dns", "docs",
	"egress", "events", "gateway", "git-host", "githost", "idp", "landing", "maintenance", "mirror", "network-access",
	"observability", "onboarding", "orchestrator", "projects", "public", "registry", "release", "stt", "system", "toggles",
	"userflows", "workspaces"}

const nowhere = "no-platform.invalid"

// program is the Go or the Java CLI.
type program struct {
	name, path string
}

type outcome struct {
	exit     int
	out, err string
	requests []string
	wrong    []string
}

// run runs the line in an environment of its own: an empty home with a made-up
// session, no PATH, and every service at the host. Nothing of the caller's
// environment is passed on. host nil is for a line that calls nothing.
func (p program) run(h *host, stdin string, args ...string) (outcome, error) {
	home, err := os.MkdirTemp("", "compare-")
	if err != nil {
		return outcome{}, err
	}
	defer os.RemoveAll(home)
	// Java finds the idp in the session, not in the environment.
	address, idp := "http://127.0.0.1:1", "https://idp.qits."+nowhere // nothing listens there
	if h != nil {
		address, idp = h.URL, h.URL
	}
	if err := signIn(home, idp+"/idp"); err != nil {
		return outcome{}, err
	}
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "TMPDIR=" + home, "TZ=UTC", "LANG=C.UTF-8", "COLUMNS=80",
		"QITS_AUTO_UPDATE=off", "QITS_NETWORK_ACCESS_PROXY=off",
		"XDG_CACHE_HOME=/dev/null/none"} // no cache: Go would replace its commands
	for _, app := range apps {
		env = append(env, platform.Variable(app)+"="+address)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, p.path, args...)
	var out, errs bytes.Buffer
	command.Env, command.Dir, command.Stdout, command.Stderr = env, home, &out, &errs
	command.Stdin = strings.NewReader(stdin)
	command.WaitDelay = time.Second
	err = command.Run()
	var failed *exec.ExitError
	if ctx.Err() != nil {
		return outcome{}, fmt.Errorf("%s did not end: %s", p.name, strings.Join(args, " "))
	}
	if err != nil && !errors.As(err, &failed) {
		return outcome{}, err
	}
	result := outcome{exit: command.ProcessState.ExitCode(), out: out.String(), err: said(errs.String(), address)}
	if strings.Contains(errs.String(), nowhere) {
		result.wrong = append(result.wrong, "it calls a service without a fake: "+result.err)
	}
	if h != nil {
		h.mu.Lock()
		result.requests = h.requests
		result.wrong = append(result.wrong, h.wrong...)
		h.mu.Unlock()
	}
	return result, nil
}

func signIn(home, idp string) error {
	in := func(d time.Duration) time.Time { return time.Now().UTC().Add(d).Truncate(time.Second) }
	raw, err := json.Marshal(session.Session{IdpURL: idp, ClientID: "qits-cli",
		AccessToken: madeUp, AccessExpiresAt: in(time.Hour), RefreshToken: "made-up-refresh", RefreshExpiresAt: in(2 * time.Hour)})
	if err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(home, "qits"), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "qits", "t.json"), raw, 0o600)
}

var placeholder = regexp.MustCompile(`<[A-Za-z][^<>\n]*>`)

// said is stderr without what differs by design: the address of the fake, the
// names of placeholders, and the help after a usage error.
func said(text, address string) string {
	text, _, _ = strings.Cut("\n"+text, "\nUsage: ")
	text = placeholder.ReplaceAllString(text, "<>")
	text = strings.ReplaceAll(text, strings.Replace(address, "http", "ws", 1), address) // Java names a socket so
	return strings.TrimSpace(strings.ReplaceAll(text, address, "<address>"))
}
