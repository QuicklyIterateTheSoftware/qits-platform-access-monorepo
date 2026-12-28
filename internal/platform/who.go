package platform

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

// Who says as whom this program calls, for a person to read. It uses no
// network and checks nothing.
func (p *Platform) Who() string {
	switch p.Env.Mode() {
	case WorkspaceToken:
		kind := "agent (" + agentRole + ")"
		if token, _ := p.workspaceToken(); slices.Contains(claimsOf(token).Groups, adminAgentRole) {
			kind = "admin agent (" + adminAgentRole + ")"
		}
		return kind + " via token " + cmp.Or(p.Env.get("QITS_TOKEN_SUBJECT"), "workspace")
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

// Caller tells the callers and the addresses of two processes apart, for a
// cache. It is "" when a call would have no credential. It may hold a token:
// store only its hash.
func (p *Platform) Caller() string {
	who := ""
	switch p.Env.Mode() {
	case WorkspaceToken:
		token, err := p.workspaceToken()
		if err != nil {
			return ""
		}
		who = token + " " + p.Env.get("QITS_DOMAIN")
	case Workstation:
		signedIn, err := session.StoreOf(p.Env).Read()
		if err != nil || signedIn == nil || !p.now().Before(signedIn.RefreshExpiresAt) {
			return ""
		}
		who = p.Who() + " " + signedIn.IdpURL
	default:
		return ""
	}
	for _, name := range slices.Sorted(maps.Keys(p.Env)) {
		if strings.HasPrefix(name, "QITS_") && (strings.HasSuffix(name, "_URL") || strings.HasPrefix(name, "QITS_URL_")) {
			who += " " + name + "=" + p.Env[name]
		}
	}
	return who
}
