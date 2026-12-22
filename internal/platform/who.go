package platform

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

// Who says as whom this program calls, for a person to read. It uses no
// network and checks nothing.
func (p *Platform) Who() string {
	switch p.Env.Mode() {
	case WorkspaceToken:
		return "agent (" + agentRole + ") via token " + cmp.Or(p.Env.get("QITS_TOKEN_SUBJECT"), "workspace")
	case InPlatform:
		return "not signed in"
	}
	signedIn, err := session.StoreOf(p.Env).Read()
	if err != nil || signedIn == nil || !p.now().Before(signedIn.RefreshExpiresAt) {
		return "not signed in"
	}
	var claims struct {
		Username string `json:"preferred_username"`
		Name     string `json:"name"`
		Subject  string `json:"sub"`
	}
	if parts := strings.Split(signedIn.AccessToken, "."); len(parts) > 1 {
		payload, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
		_ = json.Unmarshal(payload, &claims)
	}
	if name := cmp.Or(claims.Username, claims.Name, claims.Subject); name != "" {
		return "signed in as " + name
	}
	return "signed in"
}

// Home is where the platform is: qits.<QITS_DOMAIN>.
func (p *Platform) Home() string {
	base, err := p.Base("idp")
	if err != nil {
		return "no session"
	}
	at, err := url.Parse(base)
	if err != nil || at.Hostname() == "" {
		return "no session"
	}
	return strings.TrimPrefix(at.Hostname(), "idp.")
}
