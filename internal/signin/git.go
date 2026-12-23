package signin

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/gitconfig"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/idp"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/update"
)

// GitLogin is `qits git-login`.
var GitLogin = handwritten.Command{
	Command: index.Command{
		Command: "git-login",
		Summary: "Signs this workstation in for Git pushes to the platform's git host, through the browser. Run it once; afterwards Git gets its token from `qits git-credential`.",
		Notes: []string{
			"The sign-in may push branches under refs/heads/external/ and nothing else. It is stored in $XDG_CONFIG_HOME/qits/git.json, apart from the session of `qits login`.",
			"The git host refuses a push to any other ref, main included. A push releases nothing: ask for a release with `qits release-request`.",
			"--configure sets the credential helper for the git host only; a global helper (for example for GitHub) stays.",
			"The git host is a private app. While `qits network-access up` has the companion running, --configure also sets the git host's http.<origin>.proxy to it; `network-access up` and `down` keep that line in step later.",
		},
		Examples: []string{"qits git-login --configure", "git push <remote> HEAD:refs/heads/external/log-view"},
		ExitCodes: []string{"Signed in.",
			"The sign-in did not complete (the browser did not come back in time, or the idp refused).",
			"Used wrongly, or the git host cannot be worked out."},
		NoOutput: true,
		Args: []index.Arg{
			{Key: "configure", Options: []string{"--configure"}, Type: "boolean", Description: "Also run the `git config --global` commands that make Git ask `qits git-credential` for this git host (and no other), and, while the network-access companion runs, send that host through it."},
			{Key: "git-host", Options: []string{"--git-host"}, Type: "string", Label: "url", Description: "The git host's address. Default: QITS_GIT_HOST_URL, else https://githost.qits.<domain of the session>."},
			{Key: "no-browser", Options: []string{"--no-browser"}, Type: "boolean", Description: noBrowser},
			{Key: "timeout", Options: []string{"--timeout"}, Type: "integer", Label: "seconds", Default: 300.0, Description: "How long to wait for the browser to come back."},
		},
	},
	NoMCP:   "it signs in the person at this machine",
	Behaves: handwritten.Browser,
	Run:     gitLogin,
}

func gitLogin(ctx context.Context, call *handwritten.Call) error {
	seconds := call.Int("timeout")
	if seconds < 1 {
		return failure.Usagef("--timeout must be at least 1 second.")
	}
	limit := time.Duration(seconds) * time.Second
	p := call.Platform
	address, err := Idp(p, true)
	if err != nil {
		return err
	}
	host := call.Text("git-host")
	if host == "" {
		if host, err = gitHost(p, address); err != nil {
			return err
		}
	}
	origin, err := gitconfig.Origin(host)
	if err != nil {
		return failure.Usagef("The git host must be an http:// or https:// address, not '%s'.", host)
	}

	if err := p.Store().Writable(); err != nil {
		return failure.Failedf("Cannot save a sign-in: %v.", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return failure.Failedf("Cannot complete the sign-in: %v", err)
	}
	back := "http://" + listener.Addr().String() + "/callback"
	answers := make(chan url.Values, 1)
	server := &http.Server{Handler: callback(answers), ReadHeaderTimeout: 10 * time.Second}
	go server.Serve(listener)
	defer func() {
		closing, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		server.Shutdown(closing) // the page is on its way to the browser
	}()

	client := idp.Client{URL: address, ID: idp.Git, HTTP: p.HTTP(answer), Now: p.Time}
	pkce, state := idp.NewPKCE(), idp.Random(32)
	page := client.SignIn(pkce, back, "audience", session.GitAudience, "state", state)
	call.Printf("Open this address in your browser and sign in:\n\n  %s\n\n", page)
	if !call.On("no-browser") {
		browse(p.Env, page)
	}
	call.Printf("Waiting up to %d s for the browser to come back to %s.\n", seconds, back)

	var said url.Values
	select {
	case said = <-answers:
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(limit):
		return failure.Failedf("The browser did not come back within %d s. Nothing was saved. Run `qits git-login` again.", seconds)
	}
	if refused := said.Get("error"); strings.TrimSpace(refused) != "" {
		if more := said.Get("error_description"); strings.TrimSpace(more) != "" {
			refused += ": " + more
		}
		return failure.Failedf("The idp did not sign you in (%s). Nothing was saved.", safetext.Line(refused))
	}
	if said.Get("state") != state {
		return failure.Failedf("The answer that came back is not for this sign-in: its state differs. Nothing was saved.")
	}
	if strings.TrimSpace(said.Get("code")) == "" {
		return failure.Failedf("The answer that came back holds no code. Nothing was saved.")
	}
	token, err := client.Exchange(ctx, said.Get("code"), pkce, back)
	if err != nil {
		return failure.Failedf("%v. Nothing was saved. Run `qits git-login` again.", err)
	}
	signedIn := session.GitFrom(idp.Base(address), idp.Git, origin, token)
	if err := p.Store().SaveGit(signedIn); err != nil {
		return failure.Failedf("Cannot complete the sign-in: %v", err)
	}
	call.Printf("Signed in for Git pushes to %s: branches under refs/heads/external/ only.\nSaved to %s.\n", origin, p.Store().GitPath())
	call.Printf("The sign-in lasts until %s. `qits git-credential` refreshes the access token when Git needs one.\n\n",
		session.Local(signedIn.RefreshExpiresAt))

	executable := update.Installed()
	if executable == "" {
		executable = "qits"
	}
	commands := gitconfig.Helper(origin, executable)
	proxy := access.Quietly(p.Store().Dir).Proxy
	if proxy != "" {
		commands = append(commands, gitconfig.Proxy(origin, proxy))
	}
	if call.On("configure") {
		if err := gitconfig.Run(ctx, p.Env, commands...); err != nil {
			return err
		}
		call.Printf("Git is set up: it asks `qits git-credential` for %s and for no other host.\n", origin)
		if proxy != "" {
			call.Printf("It reaches %s through the network-access companion at %s.\n", origin, proxy)
		}
		return nil
	}
	call.Printf("Set Git up once, for this host only (the empty value clears its helper list first):\n\n")
	for _, args := range commands {
		call.Println("  " + program.Line(args...))
	}
	call.Printf("\nOr run `qits git-login --configure`, which runs them.\n")
	return nil
}

// gitHost is the git host of the idp's platform.
func gitHost(p *platform.Platform, idpURL string) (string, error) {
	if read, err := p.Store().Read(); p.Env.Mode() != platform.Workstation || p.Env.Stated("QITS_GIT_HOST_URL") != "" || err == nil && read != nil && idp.Base(read.IdpURL) == idpURL {
		return p.GitHost()
	}
	at, err := url.Parse(idpURL) // signed out, or in to another platform
	if err != nil || !strings.HasPrefix(at.Host, "idp.") {
		return "", failure.Usagef("Cannot tell the git host from the idp address %s. Pass --git-host or set QITS_GIT_HOST_URL.", idpURL)
	}
	return at.Scheme + "://githost" + strings.TrimPrefix(at.Host, "idp"), nil
}

func callback(answers chan<- url.Values) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		select {
		case answers <- r.URL.Query():
		default: // the first answer counts
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "qits git-login has the answer. Go back to the terminal; you can close this page.")
	})
	return mux
}

// GitCredential is `qits git-credential`.
var GitCredential = handwritten.Command{
	Command: index.Command{
		Command: "git-credential",
		Summary: "Git's credential helper for the platform's git host. Git runs it; a person does not.",
		Notes: []string{
			"On a workstation `qits git-login` sets it up: get prints that sign-in's access token, and refreshes it first when needed. store is ignored. erase drops the cached access token and keeps the sign-in.",
			"With a workspace token (QITS_TOKEN) get answers the git host only, https://githost.qits.<QITS_DOMAIN>, with that token; store and erase do nothing.",
			"With QITS_PLATFORM set and no QITS_TOKEN it answers nothing, so Git asks its other helpers.",
			"The example shows the setup. Do not run `get` yourself: it prints a token on stdout, because that is Git's helper protocol.",
		},
		Examples: []string{"git config --global --get-all credential.https://githost.qits.<QITS_DOMAIN>.helper"},
		ExitCodes: []string{
			"Done. For a host without a sign-in it prints nothing, and Git asks its other helpers. A credential that cannot be had says why on stderr and still exits 0, so Git carries on.",
			"The sign-in file cannot be read or written.", "No action named."},
		NoOutput: true,
		Args:     []index.Arg{{Key: "action", Type: "string", Position: 1, Required: true, Label: "get|store|erase", Description: "What Git asks for."}},
	},
	NoMCP:   "its answer is a token",
	Behaves: handwritten.Local,
	Run:     gitCredential,
}

func gitCredential(ctx context.Context, call *handwritten.Call) error {
	asked := map[string]string{}
	for in := bufio.NewReader(call.In); ; {
		line, err := in.ReadString('\n')
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if name, value, ok := strings.Cut(line, "="); ok && name != "" {
			asked[name] = value
		}
		if line == "" || err != nil {
			break
		}
	}
	origin, err := gitconfig.Origin(asked["protocol"] + "://" + asked["host"])
	if err != nil {
		return nil // no HTTP host
	}
	p, action := call.Platform, call.Text("action")
	hand := func(token string) {
		if strings.ContainsFunc(token, unicode.IsControl) { // a line break would add fields to the answer
			call.Warn("The token has characters that no token has; Git gets none.")
			return
		}
		call.Printf("username=oauth2\npassword=%s\n\n", token)
	}
	switch p.Env.Mode() {
	case platform.InPlatform:
		return nil
	case platform.WorkspaceToken:
		// Git may ask for any remote, so the host is checked before the token
		// is touched.
		domain, err := p.Env.Domain()
		if err != nil || action != "get" || origin != "https://githost.qits."+strings.ToLower(domain) {
			return nil
		}
		token, err := p.Bearer(ctx)
		if err != nil {
			call.Warn("%v", err)
			return nil
		}
		hand(token)
		return nil
	}
	store := p.Store()
	switch action {
	case "get":
		token, why, err := store.GitToken(ctx, p.HTTP(answer), p.Time, origin)
		if err != nil {
			return failure.Failedf("%v", err)
		}
		if why != "" {
			call.Warn("%s", safetext.Line(why))
		}
		if token != "" {
			hand(token)
			repair(ctx, p, origin)
		}
	case "erase":
		if err := store.ForgetGit(origin, asked["password"]); err != nil {
			return failure.Failedf("%v", err)
		}
	}
	return nil // store: only `qits git-login` stores a sign-in
}

// repair puts Git's proxy for the origin back in step with the companion. It
// is quiet: the answer is given, and the next fetch tries again.
func repair(ctx context.Context, p *platform.Platform, origin string) {
	dir := p.Store().Dir
	if _, err := os.Stat(access.Path(dir)); err == nil {
		_, _ = gitconfig.Follow(ctx, p.Env, origin, access.Quietly(dir).Proxy)
	}
}
