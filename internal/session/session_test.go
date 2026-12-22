package session

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// TestMain: as a child process it prints the current access token.
func TestMain(m *testing.M) {
	if home := os.Getenv("PRINT_CURRENT"); home != "" {
		s, err := storeAt(home).Current(context.Background(), http.DefaultClient, time.Now)
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println(s.AccessToken)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func storeAt(home string) Store { return StoreOf(map[string]string{"XDG_CONFIG_HOME": home}) }

func current(home string) (*Session, error) {
	return storeAt(home).Current(context.Background(), http.DefaultClient, time.Now)
}

func TestStoreOf(t *testing.T) {
	for want, env := range map[string]map[string]string{
		"/x/qits":         {"XDG_CONFIG_HOME": "/x", "HOME": "/h"},
		"/h/.config/qits": {"XDG_CONFIG_HOME": "relative", "HOME": "/h"},
	} {
		if got := StoreOf(env).Dir; got != want {
			t.Errorf("%s, not %s", got, want)
		}
	}
	if got := StoreOf(nil).Dir; !filepath.IsAbs(got) {
		t.Error(got)
	}
}

func TestAGoodTokenIsNotRefreshed(t *testing.T) {
	idp := testkit.NewIdp(t)
	s, err := current(testkit.SignIn(t, idp.URL+"/idp", time.Minute, time.Hour))
	if err != nil || s.AccessToken != "access-0" || idp.Refreshes != 0 {
		t.Fatal(s, err, idp.Refreshes)
	}
}

func TestRefreshWritesTheNextSession(t *testing.T) {
	idp := testkit.NewIdp(t)
	home := testkit.SignIn(t, idp.URL+"/idp/", 20*time.Second, time.Hour)
	s, err := current(home)
	if err != nil || s.AccessToken != "access-1" {
		t.Fatal(s, err)
	}
	read, err := storeAt(home).Read()
	if err != nil || read.RefreshToken != "refresh-1" || read.ClientID != "qits-cli" || time.Until(read.AccessExpiresAt) < 10*time.Minute {
		t.Fatal(read, err)
	}
	info, _ := os.Stat(filepath.Join(home, "qits", "t.json"))
	if info.Mode().Perm() != 0o600 {
		t.Error(info.Mode())
	}
}

// Goroutines and processes refresh at the same time: one spends the token.
func TestOneRefreshAtATime(t *testing.T) {
	idp := testkit.NewIdp(t)
	home := testkit.SignIn(t, idp.URL+"/idp", -time.Minute, time.Hour)
	var wait sync.WaitGroup
	for range 6 {
		wait.Go(func() {
			child := exec.Command(os.Args[0])
			child.Env = append(os.Environ(), "PRINT_CURRENT="+home)
			if out, err := child.Output(); err != nil || string(out) != "access-1\n" {
				t.Errorf("%s %v", out, err)
			}
		})
		wait.Go(func() {
			if s, err := current(home); err != nil || s.AccessToken != "access-1" {
				t.Error(s, err)
			}
		})
	}
	wait.Wait()
	if refreshes, replays := idp.Counts(); refreshes != 1 || replays != 0 {
		t.Fatalf("%d refreshes, %d replays", refreshes, replays)
	}
}

func TestACancelledCallerDoesNotLoseTheRefreshedSession(t *testing.T) {
	idp := testkit.NewIdp(t)
	home := testkit.SignIn(t, idp.URL+"/idp", -time.Minute, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if s, err := storeAt(home).Current(ctx, http.DefaultClient, time.Now); err != nil || s.AccessToken != "access-1" {
		t.Fatal(s, err)
	}
}

func TestNoUsableSession(t *testing.T) {
	good := `{"idpUrl":"http://x","accessToken":"secret-a","accessExpiresAt":"2026-01-01T00:00:00Z","refreshToken":"secret-r","refreshExpiresAt":"%s"}`
	for name, c := range map[string]struct {
		content, message string
		exit             int
	}{
		"none":    {"", "Not signed in — run `qits login`.", 2},
		"ended":   {fmt.Sprintf(good, "2026-01-02T00:00:00Z"), "Session ended — run `qits login`.", 2},
		"no JSON": {`{"accessToken":"secret-a"`, "is not a valid session file", 1},
		"field":   {`{"accessToken":"secret-a"}`, "is missing a field", 1},
	} {
		home := t.TempDir()
		os.MkdirAll(filepath.Join(home, "qits"), 0o700)
		if c.content != "" {
			os.WriteFile(filepath.Join(home, "qits", "t.json"), []byte(c.content), 0o600)
		}
		_, err := current(home)
		check(t, name, err, c.message, c.exit)
	}
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "qits", "t.json"), 0o700)
	if _, err := storeAt(home).Read(); err == nil {
		t.Error("read a folder")
	}
}

func check(t *testing.T, name string, err error, message string, exit int) {
	t.Helper()
	failed, ok := err.(*failure.Error)
	if !ok || !strings.Contains(failed.Message, message) || failed.Exit != exit {
		t.Errorf("%s: %#v", name, err)
	}
	if ok && (strings.Contains(failed.Message, "secret") || strings.Contains(failed.Message, "refresh-0")) {
		t.Errorf("%s: the message holds a token", name)
	}
}

func TestTheIdpRefuses(t *testing.T) {
	idp := testkit.NewIdp(t)
	answer := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); fmt.Fprint(w, body) }
	}
	for name, c := range map[string]struct {
		answer  http.HandlerFunc
		message string
		exit    int
	}{
		"refused": {answer(400, `{"error":"invalid_grant","error_description":"Spent."}`),
			"Session ended — run `qits login`. (the idp refused the request (HTTP 400, invalid_grant: Spent.))", 2},
		"down":     {answer(503, ``), "Cannot refresh the session: " + idp.URL + "/idp/token answered HTTP 503", 1},
		"no JSON":  {answer(200, `<html>`), "token answer is not valid JSON", 2},
		"field":    {answer(200, `{"access_token":"secret"}`), "token answer is missing a field", 2},
		"redirect": {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/else", 307) }, "HTTP 307", 2},
	} {
		idp.Answer = c.answer
		home := testkit.SignIn(t, idp.URL+"/idp", -time.Minute, time.Hour)
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		_, err := storeAt(home).Current(context.Background(), client, time.Now)
		check(t, name, err, c.message, c.exit)
	}
	_, err := current(testkit.SignIn(t, "http://127.0.0.1:1/idp", -time.Minute, time.Hour))
	check(t, "unreachable", err, "Cannot refresh the session: cannot reach http://127.0.0.1:1/idp/token: ", 1)
	_, err = current(testkit.SignIn(t, "http://a b", -time.Minute, time.Hour))
	check(t, "address", err, "not usable", 2)
}

func TestPrintingASessionShowsNoToken(t *testing.T) {
	s := Session{IdpURL: "http://x", AccessToken: "secret", RefreshToken: "secret"}
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if text := fmt.Sprintf(format, s); strings.Contains(text, "secret") || !strings.Contains(text, "http://x") {
			t.Error(text)
		}
	}
}
