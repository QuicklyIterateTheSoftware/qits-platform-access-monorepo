package platform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

const (
	agentRole       = "qits:agent"
	adminAgentRole  = "qits:admin-agent"
	agentIsReadOnly = "403 - this credential is qits:agent, which reads but does not write"
	nothingHanded   = "There is no credential in this environment: in the platform (QITS_PLATFORM) a command calls" +
		" with the credential the process running it hands it, and none was handed. A workspace's own token is QITS_TOKEN."
	tokenDeleted = "401 - the workspace token (QITS_TOKEN) was not accepted: it has been deleted," +
		" which happens when the workspace's container is deleted or recreated"
)

// bearer is the token for one call. Handed is the caller's token when the
// program runs for somebody else, and wins everywhere.
func (p *Platform) bearer(ctx context.Context) (string, error) {
	if p.Handed != "" {
		return p.Handed, nil
	}
	switch p.Env.Mode() {
	case WorkspaceToken:
		return p.workspaceToken()
	case InPlatform:
		return "", failure.Usagef(nothingHanded)
	}
	signedIn, err := session.StoreOf(p.Env).Current(ctx, p.client(0), p.now)
	if err != nil {
		return "", err
	}
	return signedIn.AccessToken, nil
}

// workspaceToken is QITS_TOKEN, else the content of QITS_TOKEN_FILE. A file
// that cannot be read never falls back to the session.
func (p *Platform) workspaceToken() (string, error) {
	if token := p.Env.get("QITS_TOKEN"); token != "" {
		return token, nil
	}
	path := p.Env.get("QITS_TOKEN_FILE")
	content, err := os.ReadFile(path)
	if err != nil {
		why := "it is not a readable file"
		switch {
		case errors.Is(err, fs.ErrNotExist):
			why = "no such file"
		case errors.Is(err, fs.ErrPermission):
			why = "permission denied"
		}
		return "", failure.Usagef("The workspace token file %s (QITS_TOKEN_FILE) cannot be read: %s", path, why)
	}
	token := strings.TrimSpace(string(content))
	if token == "" {
		return "", failure.Usagef("The workspace token file %s (QITS_TOKEN_FILE) is empty.", path)
	}
	return token, nil
}

// explain is what the credential adds to a refusal, or "". roles are those
// the operation takes: when an agent is among them, its role is not the
// reason for a 403.
func (p *Platform) explain(status int, roles []string) string {
	agent, unauthorized := p.Env.Mode() == WorkspaceToken, tokenDeleted
	var c claims
	switch {
	case p.Handed != "":
		c = claimsOf(p.Handed)
		agent = slices.Contains(c.Groups, agentRole)
		audience := strings.Join(c.Audience, ",")
		if slices.Contains(c.Audience, "qits-platform") {
			audience = "qits-platform"
		}
		unauthorized = "401 - this service did not accept the workspace credential, which asked the idp for the audience " + audience
	case agent:
		token, _ := p.workspaceToken() // without one the call has failed before
		c = claimsOf(token)
	}
	switch {
	case agent && status == 401:
		return unauthorized
	case agent && status == 403 && !slices.Contains(roles, agentRole) && !slices.Contains(c.Groups, adminAgentRole):
		return agentIsReadOnly
	}
	return ""
}

// claims are what this program reads from a token, for a person to read; it
// checks nothing.
type claims struct {
	Groups   list `json:"groups"`
	Audience list `json:"aud"`
}

// claimsOf reads a token's claims; what cannot be read says nothing.
func claimsOf(token string) claims {
	var c claims
	if parts := strings.Split(token, "."); len(parts) > 1 {
		payload, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
		_ = json.Unmarshal(payload, &c)
	}
	return c
}

// list is a claim that is one text or several.
type list []string

func (l *list) UnmarshalJSON(raw []byte) error {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		*l = list{one}
		return nil
	}
	return json.Unmarshal(raw, (*[]string)(l))
}
