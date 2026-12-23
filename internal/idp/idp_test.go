package idp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTokens(t *testing.T) {
	status, body, asked := 200, "", ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		asked = r.URL.Path + " " + string(raw)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	now := time.Date(2026, 1, 2, 3, 4, 5, 999, time.UTC)
	client := Client{URL: " " + server.URL + "/idp/ ", ID: CLI, HTTP: http.DefaultClient, Now: func() time.Time { return now }}
	good := `{"access_token":"a","expires_in":60,"refresh_token":"r","refresh_expires_in":120}`
	body = good
	p := NewPKCE()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // a refresh that began is not cut short
	token, err := client.Exchange(ctx, "a b&c", p, client.Pasted())
	if err != nil || token.Access != "a" || !token.AccessExpires.Equal(now.Truncate(time.Second).Add(time.Minute)) {
		t.Fatal(token, err)
	}
	if !strings.HasPrefix(asked, "/idp/token grant_type=authorization_code&client_id=qits-cli&code=a+b%26c&") || !strings.HasSuffix(asked, "&code_verifier="+p.verifier) {
		t.Error(asked)
	}
	digest := sha256.Sum256([]byte(p.verifier))
	if p.Challenge != base64.RawURLEncoding.EncodeToString(digest[:]) || strings.Contains(client.SignIn(p, "x", "state", "s"), p.verifier) {
		t.Error("the challenge")
	}
	if text := fmt.Sprintf("%v %+v", token, p); strings.Contains(text, p.verifier) || strings.Contains(text, "{a") {
		t.Error("a secret shows:", text)
	}
	if _, err := client.Refresh(ctx, "r", "x"); err != nil || !strings.HasSuffix(asked, "refresh_token=r&audience=x") {
		t.Error(asked, err)
	}
	for _, c := range []struct {
		status     int
		body, want string
		kind       Kind
	}{
		{500, "", "answered HTTP 500", Unreachable},
		{400, `{"error":"invalid_grant","error_description":"spent"}`, "(HTTP 400, invalid_grant: spent)", InvalidGrant},
		{400, "<html>", "(HTTP 400)", Refused},
		{302, "", "answered HTTP 302", Unreachable},
		{404, `{"error":"x"}`, "answered HTTP 404", Unreachable},
		{429, "", "answered HTTP 429", Unreachable},
		{401, `{"error":"invalid_client"}`, "(HTTP 401, invalid_client)", Refused},
		{200, "secret", "is not valid JSON", Refused},
		{200, `{"access_token":"secret"}`, "missing a field", Refused},
	} {
		status, body = c.status, c.body
		if _, err := client.Refresh(ctx, "r", ""); err == nil || !strings.Contains(err.Error(), c.want) || !Is(err, c.kind) || strings.Contains(err.Error(), "secret") {
			t.Error(c, err)
		}
	}
	server.Close()
	if _, err := client.Refresh(ctx, "r", ""); !Is(err, Unreachable) {
		t.Error(err)
	}
	if _, err := (Client{HTTP: http.DefaultClient, URL: "nonsense"}).Refresh(ctx, "r", ""); !Is(err, Refused) {
		t.Error(err)
	}
}
