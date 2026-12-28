// Package signin has the commands that sign a person in, and the helper that
// Git asks for the token. Nothing here prints a token, a code or a verifier,
// but `git-credential get`, whose protocol is that.
package signin

import (
	"bufio"
	"cmp"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/idp"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

const (
	// codeLives is how long the idp takes a code. The first one a person pastes
	// is older, so no code of a sign-in lives longer after the first paste.
	codeLives = 5 * time.Minute
	answer    = 20 * time.Second
	noBrowser = "Only print the sign-in address; do not start a browser."
)

// Login is `qits login`.
var Login = handwritten.Command{
	Command: index.Command{
		Command: "login",
		Summary: "Signs you in through the browser and stores the session. Run it first, and again when a command says `Not signed in` or `Session ended`.",
		Notes: []string{
			"The session goes to $XDG_CONFIG_HOME/qits/t.json (default ~/.config/qits/t.json).",
			"The page shows a code: paste it at `Paste the code:`. The codes of one sign-in last 5 minutes.",
			"The platform is the one of QITS_IDP_URL (https://idp.qits.<domain>/idp), else of QITS_DOMAIN, else the one this machine signed in to or joined before.",
			"Over SSH, use --no-browser and open the printed address on a machine with a browser.",
		},
		Examples: []string{"qits login", "QITS_DOMAIN=<domain> qits login", "qits login --no-browser"},
		ExitCodes: []string{"Signed in; the session is stored.", "The sign-in did not complete.",
			"Used wrongly, or no platform is named (no QITS_IDP_URL or QITS_DOMAIN)."},
		NoOutput: true,
		Args:     []index.Arg{{Key: "no-browser", Options: []string{"--no-browser"}, Type: "boolean", Description: noBrowser}},
	},
	NoMCP:   "it signs in the person at this machine",
	Behaves: handwritten.Browser,
	Run:     login,
}

func login(ctx context.Context, call *handwritten.Call) error {
	address, err := Idp(call.Platform, false)
	if err != nil {
		return err
	}
	client := idp.Client{URL: address, ID: idp.CLI, HTTP: call.Platform.HTTP(answer), Now: call.Platform.Time}
	store := call.Platform.Store()
	if err := store.Writable(); err != nil {
		return failure.Failedf("Cannot save a session: %v.", err)
	}
	pkce := idp.NewPKCE()
	page := client.SignIn(pkce, client.Pasted())
	call.Printf("Open this address in your browser and sign in:\n\n  %s\n\n", page)
	if !call.On("no-browser") {
		browse(call.Platform.Env, page)
	}
	call.Println("The page then shows a code.")

	in := bufio.NewReader(call.In)
	var deadline time.Time
	for {
		code := ""
		for code == "" {
			call.Printf("Paste the code: ")
			line, err := in.ReadString('\n')
			if code = strings.TrimSpace(line); code == "" && err != nil {
				call.Println()
				return failure.Failedf("No code given. Nothing was saved.")
			}
		}
		if deadline.IsZero() {
			deadline = call.Platform.Time().Add(codeLives)
		}
		token, err := client.Exchange(ctx, code, pkce, client.Pasted())
		again := call.Platform.Time().Before(deadline)
		switch {
		case idp.Is(err, idp.InvalidGrant) && again:
			call.Warn("The idp did not accept that code: it is expired, used or mistyped. Paste it again.")
			continue
		case idp.Is(err, idp.InvalidGrant):
			return failure.Failedf("The idp did not accept that code, and the codes of this sign-in have expired. Run `qits login` again.")
		case idp.Is(err, idp.Unreachable) && again:
			call.Warn("%v\nPaste the code again to try again.", err)
			continue
		case idp.Is(err, idp.Unreachable):
			return failure.Failedf("%v\nRun `qits login` again.", err)
		case err != nil:
			return failure.Failedf("%v", err)
		}
		signedIn := session.From(idp.Base(address), token)
		if err := store.Save(signedIn); err != nil {
			return failure.Failedf("Cannot save the session: %v", err)
		}
		call.Printf("Signed in to %s.\nSession saved to %s.\n", signedIn.IdpURL, store.Path())
		call.Printf("Access token valid until %s.\n", session.Local(signedIn.AccessExpiresAt))
		call.Printf("Session ends %s unless it is refreshed before then (`qits session-daemon` does that).\n",
			session.Local(signedIn.RefreshExpiresAt))
		return nil
	}
}

// Idp is the address of the idp to sign in to. sessionFirst: the session's
// wins over QITS_DOMAIN.
func Idp(p *platform.Platform, sessionFirst bool) (string, error) {
	if stated := p.Env.Stated("QITS_IDP_URL"); stated != "" {
		return stated, nil
	}
	signedIn := ""
	if read, err := p.Store().Read(); err == nil && read != nil {
		signedIn = idp.Base(read.IdpURL)
	}
	if sessionFirst && signedIn != "" {
		return signedIn, nil
	}
	if p.Env.Stated("QITS_DOMAIN") != "" {
		domain, err := p.Env.Domain()
		return "https://idp.qits." + domain + "/idp", err
	}
	if signedIn != "" {
		return signedIn, nil
	}
	if domain := access.Quietly(p.Store().Dir).Domain; domain != "" {
		return "https://idp.qits." + strings.TrimSpace(domain) + "/idp", nil
	}
	// A computer that has just joined as a node: its agent knows the platform.
	// Anybody on this machine could answer at that port, and name an idp of
	// their own; an address that the person states is theirs to know.
	if at := p.Env.Stated("QITS_NETWORK_ACCESS_PROXY"); !strings.EqualFold(at, "off") && (at != "" || access.Trusted(access.DefaultProxy)) {
		if node, ok := access.Healthy(context.Background(), cmp.Or(at, access.DefaultProxy)).Node(); ok && node.Domain != "" {
			return "https://idp.qits." + node.Domain + "/idp", nil
		}
	}
	return "", failure.Usagef("No platform named: set QITS_IDP_URL or QITS_DOMAIN (the idp is https://idp.qits.<QITS_DOMAIN>/idp).")
}

// opening is how long an opener has to fail. One that still runs then opens
// the page and is not waited for.
var opening = 3 * time.Second

// Browse opens the page for another package.
func Browse(env platform.Env, page string) { browse(env, page) }

// browse tries to open the page. The address is on the screen already, so no
// opener, or one that fails, is no error.
func browse(env platform.Env, page string) {
	openers := []string{"xdg-open"}
	if kernel, _ := os.ReadFile("/proc/version"); strings.TrimSpace(env["WSL_DISTRO_NAME"]) != "" ||
		strings.Contains(strings.ToLower(string(kernel)), "microsoft") {
		openers = []string{"wslview", "xdg-open"}
	}
	for _, name := range openers {
		path := program.Find(env, name)
		if path == "" {
			continue
		}
		process := exec.Command(path, page)
		process.Env = program.Environ(env)
		if process.Start() != nil {
			continue
		}
		ended := make(chan error, 1)
		go func() { ended <- process.Wait() }()
		select {
		case err := <-ended:
			if err == nil {
				return
			}
		case <-time.After(opening):
			return
		}
	}
}
