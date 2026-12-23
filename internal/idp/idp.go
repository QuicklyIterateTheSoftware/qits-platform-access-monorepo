// Package idp gets tokens from the idp's /token, as a public client: its id is
// in the form, and there is no secret. No message here holds a token or a code.
package idp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// CLI is the client of `qits login`.
	CLI = "qits-cli"
	// Git is the client of `qits git-login`: its token pushes to
	// refs/heads/external/ and nowhere else.
	Git = "qits-git-workstation"

	timeout = 20 * time.Second
)

// Client is one client of one idp.
type Client struct {
	URL  string // https://idp.qits.<domain>/idp
	ID   string
	HTTP *http.Client // must not follow redirects: the form holds a token
	Now  func() time.Time
}

// Token is the idp's answer. The times are rounded down, so nobody claims more
// time than the idp gave.
type Token struct {
	Access, Refresh               string
	AccessExpires, RefreshExpires time.Time
}

// Format leaves the tokens out.
func (t Token) Format(f fmt.State, _ rune) { fmt.Fprintf(f, "Token[until %s]", t.AccessExpires) }

// Kind of an Error: three kinds need three answers.
type Kind int

const (
	// Unreachable: the network, or an answer of no idp, as during a deploy: a
	// redirect, a 404, 429 or 5xx. Try again later.
	Unreachable Kind = iota
	// InvalidGrant: the code or the refresh token is spent, expired or wrong.
	InvalidGrant
	// Refused is any other refusal, or an answer without a usable token.
	Refused
)

type Error struct {
	Kind    Kind
	Message string
}

func (e *Error) Error() string { return e.Message }

// Is says whether the error is of that kind.
func Is(err error, kind Kind) bool {
	var failed *Error
	return errors.As(err, &failed) && failed.Kind == kind
}

// Base is an idp address without blanks and slashes at its end.
func Base(address string) string { return strings.TrimRight(strings.TrimSpace(address), "/") }

// Pasted is the redirect target that shows a person the code to paste.
func (c Client) Pasted() string { return Base(c.URL) + "/connect/cli" }

// SignIn is the address to open in the browser. extra are names and values.
func (c Client) SignIn(p PKCE, redirect string, extra ...string) string {
	return Base(c.URL) + "/authorize?" + form(append([]string{
		"response_type", "code", "client_id", c.ID, "redirect_uri", redirect,
		"code_challenge", p.Challenge, "code_challenge_method", "S256"}, extra...)...)
}

// Exchange spends the code.
func (c Client) Exchange(ctx context.Context, code string, p PKCE, redirect string) (Token, error) {
	return c.post(ctx, form("grant_type", "authorization_code", "client_id", c.ID, "code", code,
		"redirect_uri", redirect, "code_verifier", p.verifier))
}

// Refresh spends the refresh token. audience "" is the client's own.
func (c Client) Refresh(ctx context.Context, token, audience string) (Token, error) {
	fields := []string{"grant_type", "refresh_token", "client_id", c.ID, "refresh_token", token}
	if audience != "" {
		fields = append(fields, "audience", audience)
	}
	return c.post(ctx, form(fields...))
}

func form(fields ...string) string {
	var out strings.Builder
	for i := 0; i < len(fields); i += 2 {
		if i > 0 {
			out.WriteByte('&')
		}
		out.WriteString(url.QueryEscape(fields[i]) + "=" + url.QueryEscape(fields[i+1]))
	}
	return out.String()
}

func (c Client) post(ctx context.Context, body string) (Token, error) {
	address := Base(c.URL) + "/token"
	fail := func(kind Kind, format string, args ...any) (Token, error) {
		return Token{}, &Error{kind, fmt.Sprintf(format, args...)}
	}
	// Never cut short: an answer nobody reads holds the only good refresh token.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(body))
	if err != nil || request.URL.Host == "" {
		return fail(Refused, "the idp address is not usable")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := c.HTTP.Do(request)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return fail(Unreachable, "cannot reach %s: %v", address, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return fail(Unreachable, "cannot read the answer of %s", address)
	}
	if status := response.StatusCode; status >= 500 || status == http.StatusNotFound || status == http.StatusTooManyRequests || status >= 300 && status < 400 {
		return fail(Unreachable, "%s answered HTTP %d", address, response.StatusCode)
	}
	var answer struct {
		AccessToken      string `json:"access_token"`
		ExpiresIn        *int64 `json:"expires_in"`
		RefreshToken     string `json:"refresh_token"`
		RefreshExpiresIn *int64 `json:"refresh_expires_in"`
		Error            string `json:"error"`
		Description      string `json:"error_description"`
	}
	valid := json.Unmarshal(raw, &answer) == nil
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		why, kind := fmt.Sprintf("the idp refused the request (HTTP %d", response.StatusCode), Refused
		if answer.Error != "" {
			why += ", " + answer.Error
		}
		if answer.Description != "" {
			why += ": " + answer.Description
		}
		if answer.Error == "invalid_grant" {
			kind = InvalidGrant
		}
		return fail(kind, "%s)", why)
	}
	if !valid {
		return fail(Refused, "the idp's token answer is not valid JSON")
	}
	if answer.AccessToken == "" || answer.RefreshToken == "" || answer.ExpiresIn == nil || answer.RefreshExpiresIn == nil {
		return fail(Refused, "the idp's token answer is missing a field")
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	at := now().UTC().Truncate(time.Second)
	return Token{answer.AccessToken, answer.RefreshToken,
		at.Add(time.Duration(*answer.ExpiresIn) * time.Second), at.Add(time.Duration(*answer.RefreshExpiresIn) * time.Second)}, nil
}

// PKCE makes a code worthless to anybody who does not have the verifier.
type PKCE struct{ verifier, Challenge string }

// Format leaves the verifier out.
func (p PKCE) Format(f fmt.State, _ rune) { fmt.Fprintf(f, "PKCE[%s]", p.Challenge) }

func NewPKCE() PKCE {
	verifier := Random(48)
	digest := sha256.Sum256([]byte(verifier))
	return PKCE{verifier, base64.RawURLEncoding.EncodeToString(digest[:])}
}

// Random are n random bytes as text for an address.
func Random(n int) string {
	raw := make([]byte, n)
	rand.Read(raw) // never fails
	return base64.RawURLEncoding.EncodeToString(raw)
}
