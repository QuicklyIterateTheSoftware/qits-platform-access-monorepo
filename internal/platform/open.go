package platform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

// What commands written in Go need besides Do.

// HTTP is a client for a call without the caller's token. It goes through the
// companion as all calls do, and follows no redirect.
func (p *Platform) HTTP(answer time.Duration) *http.Client { return p.client(answer) }

// Bearer is the caller's token, refreshed first when it is about to expire.
func (p *Platform) Bearer(ctx context.Context) (string, error) { return p.bearer(ctx) }

// Time is the clock.
func (p *Platform) Time() time.Time { return p.now() }

// Store is the folder of the session.
func (p *Platform) Store() session.Store { return session.StoreOf(p.Env) }

// Companion is the companion's address when a call to the host goes through
// it, else "".
func (p *Platform) Companion(host string) string {
	p.client(0)
	if p.companion == nil {
		return ""
	}
	proxy, _ := p.companion.choose(&http.Request{URL: &url.URL{Scheme: "https", Host: host}})
	if proxy == nil {
		return ""
	}
	return proxy.String()
}

// Stated is the variable's value without blanks and slashes at the end, or "".
func (e Env) Stated(name string) string { return strings.TrimRight(e.get(name), "/") }

// Domain is QITS_DOMAIN; one that cannot be public is an error.
func (e Env) Domain() (string, error) { return e.domain() }

// GitHost is where Git pushes to.
func (p *Platform) GitHost() (string, error) {
	if stated := p.Env.Stated("QITS_GIT_HOST_URL"); stated != "" {
		return stated, nil
	}
	return p.Base("githost")
}

// Landing is the address people open in a browser: https://qits.<domain>.
func (p *Platform) Landing() (string, error) {
	if stated := p.Env.override("landing"); stated != "" {
		return stated, nil
	}
	if p.Env.Mode() != Workstation {
		domain, err := p.Env.domain()
		return "https://qits." + domain, err
	}
	base, err := p.Base("landing")
	return strings.Replace(base, "://landing.", "://", 1), err
}

// OnWorkstation refuses with the message when this is no workstation.
func (e Env) OnWorkstation(refusal string) error {
	if e.Mode() != Workstation {
		return failure.Usagef("%s", refusal)
	}
	return nil
}

// Claims are what the token of the caller this process runs for says of the
// caller, or nil. The MCP server has checked it.
func (p *Platform) Claims() map[string]any {
	parts := strings.Split(p.Handed, ".")
	if len(parts) < 2 {
		return nil
	}
	var claims map[string]any
	payload, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	_ = json.Unmarshal(payload, &claims) // what cannot be read says nothing
	return claims
}
