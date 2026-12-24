// Package platform calls the platform's services: where they are, with which
// credential, and what a refusal says.
package platform

import (
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

// Env is the environment of the process.
type Env map[string]string

func ProcessEnv() Env {
	env := Env{}
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		env[name] = value
	}
	env.settle(func() (string, error) {
		me, err := user.LookupId(strconv.Itoa(os.Getuid())) // not Current, which believes HOME
		if err != nil {
			return "", err
		}
		return me.HomeDir, nil
	})
	return env
}

// settle makes HOME absolute, for a cron job or a hook may have none: it is
// then the one of the system's list of users, else it is not there at all. A
// relative XDG folder is invalid by the standard, and is dropped. So nobody
// writes a token into the current folder.
func (e Env) settle(listed func() (string, error)) {
	for name, value := range e {
		if strings.HasPrefix(name, "XDG_") && (strings.HasSuffix(name, "_HOME") || name == "XDG_RUNTIME_DIR") && !filepath.IsAbs(value) {
			delete(e, name)
		}
	}
	if filepath.IsAbs(e["HOME"]) {
		return
	}
	delete(e, "HOME")
	if home, err := listed(); err == nil && filepath.IsAbs(home) {
		e["HOME"] = home
	}
}

func (e Env) get(name string) string { return strings.TrimSpace(e[name]) }

// Mode is where the program runs. It decides the credential, and the three
// are never mixed: only a workstation reads the session file.
type Mode int

const (
	// Workstation: the session of `qits login`.
	Workstation Mode = iota
	// InPlatform: for somebody else, whose credential the host hands over.
	InPlatform
	// WorkspaceToken: a workspace with a token of its own.
	WorkspaceToken
)

// Mode: a token decides ahead of QITS_PLATFORM.
func (e Env) Mode() Mode {
	switch {
	case e.get("QITS_TOKEN") != "" || e.get("QITS_TOKEN_FILE") != "":
		return WorkspaceToken
	case strings.EqualFold(e.get("QITS_PLATFORM"), "true"):
		return InPlatform
	}
	return Workstation
}

// Prefix is the first path segment of an app's API. It is the app's host
// name, but for qits-artifacts, which answers on the host `registry`.
func Prefix(app string) string {
	if app == "registry" {
		return "artifacts"
	}
	return app
}

// Nodes is the service with a host outside qits.<domain>: nodes.<domain>.
const Nodes = "nodes"

// host is the app's host beside `platform`, the platform's own: qits.<domain>.
// It is "" when that cannot be told.
func host(app, platform string) string {
	if app != Nodes {
		return app + "." + platform
	}
	domain, ok := strings.CutPrefix(platform, "qits.")
	if !ok {
		return ""
	}
	return Nodes + "." + domain
}

// Variable names the app's address: QITS_ORCHESTRATOR_URL.
func Variable(app string) string { return "QITS_" + envName(Prefix(app)) + "_URL" }

func envName(app string) string { return strings.ToUpper(strings.ReplaceAll(app, "-", "_")) }

// override is the app's address as the environment states it, or "".
func (e Env) override(app string) string {
	for _, name := range []string{Variable(app), "QITS_URL_" + envName(app)} {
		if stated := e.get(name); stated != "" {
			stated = strings.TrimRight(stated, "/")
			if app == "idp" { // `qits login` takes QITS_IDP_URL with its path
				stated = strings.TrimSuffix(stated, "/idp")
			}
			return stated
		}
	}
	return ""
}

// domain is QITS_DOMAIN. One that cannot be public is refused: *.localhost
// would be the workspace's own container.
func (e Env) domain() (string, error) {
	domain := strings.TrimRight(e.get("QITS_DOMAIN"), ".")
	if strings.Contains(domain, ".") && !strings.HasSuffix(strings.ToLower(domain), ".localhost") {
		return domain, nil
	}
	is := "not set"
	if domain != "" {
		is = "'" + domain + "'"
	}
	return "", failure.Usagef("QITS_DOMAIN is %s, which is not a platform domain. A workspace token (QITS_TOKEN)"+
		" reaches the platform at https://<app>.qits.<QITS_DOMAIN>.", is)
}

// Base is the app's address without its path prefix. It reads the session
// file on a workstation, and never refreshes it.
func (p *Platform) Base(app string) (string, error) {
	if stated := p.Env.override(app); stated != "" {
		return stated, nil
	}
	if p.Env.Mode() != Workstation {
		domain, err := p.Env.domain()
		if err != nil {
			return "", err
		}
		return "https://" + host(app, "qits."+domain), nil
	}
	signedIn, err := session.StoreOf(p.Env).Read()
	if err != nil {
		return "", failure.Failedf("%v", err)
	}
	if signedIn == nil {
		return "", failure.Usagef("Not signed in — run `qits login`.")
	}
	idp, err := url.Parse(strings.TrimSpace(signedIn.IdpURL))
	at := ""
	if err == nil && idp.Scheme != "" {
		if platform, ok := strings.CutPrefix(idp.Host, "idp."); ok {
			at = host(app, platform)
		}
	}
	if at == "" {
		return "", failure.Usagef("Cannot tell the %s address from the idp address %s. Set %s.",
			app, signedIn.IdpURL, Variable(app))
	}
	return idp.Scheme + "://" + at, nil
}

// bearerDomain is the domain whose hosts may get the token: the session's on
// a workstation, else QITS_DOMAIN. "." is no domain; "" would make
// trust.BearerAllowed read the environment itself.
func (p *Platform) bearerDomain() string {
	if p.Env.Mode() != Workstation {
		if domain, err := p.Env.domain(); err == nil {
			return domain
		}
		return "."
	}
	if signedIn, err := session.StoreOf(p.Env).Read(); err == nil && signedIn != nil {
		if idp, err := url.Parse(strings.TrimSpace(signedIn.IdpURL)); err == nil {
			if domain, ok := strings.CutPrefix(idp.Hostname(), "idp.qits."); ok && domain != "" {
				return domain
			}
		}
	}
	return "."
}

// Landing is the landing app, which a person's browser opens: the platform's
// bare domain. It uses no network.
func (p *Platform) Landing() (string, error) {
	if stated := p.Env.override("landing"); stated != "" {
		return stated, nil
	}
	base, err := p.Base("landing")
	return strings.Replace(base, "://landing.", "://", 1), err
}
