// Package testkit has the fakes the tests share.
package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Idp rotates refresh tokens as the real one does: a spent token that is
// shown again ends the session.
type Idp struct {
	*httptest.Server
	mu        sync.Mutex
	good      int
	Refreshes int
	Replays   int
	// Answer, when set, answers in place of the idp.
	Answer http.HandlerFunc
	// AnyClient takes the refresh tokens of other clients too.
	AnyClient bool
	// Lives is how long an access token lives, in seconds.
	Lives int
}

func NewIdp(t *testing.T) *Idp {
	idp := &Idp{Lives: 900}
	idp.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if idp.Answer != nil {
			idp.Answer(w, r)
			return
		}
		idp.mu.Lock()
		defer idp.mu.Unlock()
		time.Sleep(20 * time.Millisecond) // a window for a second refresh
		if r.URL.Path != "/idp/token" || !idp.AnyClient && r.PostFormValue("client_id") != "qits-cli" ||
			r.PostFormValue("grant_type") != "refresh_token" || r.PostFormValue("refresh_token") != fmt.Sprintf("refresh-%d", idp.good) {
			idp.Replays++
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"invalid_grant","error_description":"The refresh token was used before."}`)
			return
		}
		idp.good++
		idp.Refreshes++
		fmt.Fprintf(w, `{"access_token":"access-%d","expires_in":%d,"refresh_token":"refresh-%d","refresh_expires_in":86400}`, idp.good, idp.Lives, idp.good)
	}))
	t.Cleanup(idp.Close)
	return idp
}

// Counts are the refreshes and the replays so far.
func (i *Idp) Counts() (refreshes, replays int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.Refreshes, i.Replays
}

// SetLives changes Lives while the idp runs.
func (i *Idp) SetLives(seconds int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.Lives = seconds
}

// Reset makes refresh-0 the good token again.
func (i *Idp) Reset() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.good, i.Refreshes, i.Replays = 0, 0, 0
}

// Log is the output of a program that still runs.
type Log struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *Log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// Wait waits for the text.
func (l *Log) Wait(t *testing.T, text string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(l.String(), text); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in\n%s", text, l)
		}
	}
}

// SignIn writes a session with access-0 and refresh-0 as the Java CLI does,
// and returns XDG_CONFIG_HOME.
func SignIn(t *testing.T, idpURL string, access, refresh time.Duration) string {
	t.Helper()
	home := t.TempDir()
	at := func(in time.Duration) string { return time.Now().Add(in).UTC().Format("2006-01-02T15:04:05Z") }
	raw, err := json.MarshalIndent(map[string]string{
		"idpUrl": idpURL, "clientId": "qits-cli",
		"accessToken": "access-0", "accessExpiresAt": at(access),
		"refreshToken": "refresh-0", "refreshExpiresAt": at(refresh),
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "qits"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "qits", "t.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}
