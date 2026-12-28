package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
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
	// Without a home nothing is read or written, in the current folder least of all.
	t.Chdir(t.TempDir())
	for _, env := range []map[string]string{nil, {"HOME": "", "XDG_CONFIG_HOME": "x"}, {"HOME": "here"}} {
		store := StoreOf(env)
		if read, err := store.Read(); read != nil || err != nil {
			t.Error(env, read, err)
		}
		one := Session{IdpURL: "x", AccessToken: "x", RefreshToken: "x"}
		if err := store.Save(one); !errors.Is(err, private.ErrNoHome) {
			t.Error(env, err)
		}
		if err := store.SaveGit(GitSignIn{GitOrigin: "x"}); !errors.Is(err, private.ErrNoHome) {
			t.Error(env, err)
		}
		if token, why, err := store.GitToken(context.Background(), nil, time.Now, "x"); token+why != "" || err != nil {
			t.Error(env, why, err)
		}
	}
	if left, _ := os.ReadDir("."); len(left) != 0 {
		t.Error("written into the current folder:", left)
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

// heldIdp is an idp that holds a refresh: asked closes when the request is there,
// and the answer goes out once answer is closed.
func heldIdp(t *testing.T) (idp *testkit.Idp, asked, answer chan struct{}) {
	idp = testkit.NewIdp(t)
	asked, answer = make(chan struct{}), make(chan struct{})
	idp.Answer = func(w http.ResponseWriter, _ *http.Request) {
		close(asked)
		<-answer
		fmt.Fprint(w, `{"access_token":"access-1","expires_in":900,"refresh_token":"refresh-1","refresh_expires_in":86400}`)
	}
	return idp, asked, answer
}

// A program that takes the place of this process waits for a refresh: only its
// answer has the new token.
func TestStillWaitsForARefresh(t *testing.T) {
	idp, asked, answer := heldIdp(t)
	home := testkit.SignIn(t, idp.URL+"/idp", -time.Minute, time.Hour)
	go func() { _, _ = current(home) }()
	<-asked
	found := make(chan string, 1)
	go func() {
		_ = storeAt(home).Still(func() error {
			s, err := storeAt(home).Read()
			if err != nil {
				return err
			}
			found <- s.RefreshToken
			return nil
		})
	}()
	select {
	case got := <-found:
		close(answer)
		t.Fatal("it did not wait:", got)
	case <-time.After(50 * time.Millisecond):
	}
	close(answer)
	if got := <-found; got != "refresh-1" {
		t.Error("the new token is not written:", got)
	}
}

// The Git sign-in has a lock and a refresh of its own.
func TestStillWaitsForARefreshOfTheGitSignIn(t *testing.T) {
	const origin = "https://g.example"
	idp, asked, answer := heldIdp(t)
	store := storeAt(t.TempDir())
	due := GitSignIn{IdpURL: idp.URL + "/idp", GitOrigin: origin, RefreshToken: "refresh-0", RefreshExpiresAt: time.Now().Add(time.Hour)}
	if err := store.SaveGit(due); err != nil {
		t.Fatal(err)
	}
	go func() { _, _, _ = store.GitToken(context.Background(), http.DefaultClient, time.Now, origin) }()
	<-asked
	found := make(chan string, 1)
	go func() {
		_ = store.Still(func() error {
			all, err := store.readGit()
			found <- all[origin].RefreshToken
			return err
		})
	}()
	select {
	case got := <-found:
		close(answer)
		t.Fatal("it did not wait:", got)
	case <-time.After(50 * time.Millisecond):
	}
	close(answer)
	if got := <-found; got != "refresh-1" {
		t.Error("the new token is not written:", got)
	}
}

// While do runs, nobody can start a refresh of either file.
func TestStillHoldsBothLocks(t *testing.T) {
	store := storeAt(testkit.SignIn(t, "http://x", time.Hour, time.Hour))
	if err := store.SaveGit(GitSignIn{GitOrigin: "x"}); err != nil {
		t.Fatal(err)
	}
	locks := []string{store.Path() + ".lock", store.GitPath() + ".lock"}
	free := func() (n int) {
		for _, path := range locks {
			lock, err := private.TryAcquire(path)
			if err != nil {
				t.Fatal(err)
			}
			if lock != nil {
				lock.Release()
				n++
			}
		}
		return n
	}
	failed := errors.New("of do")
	if err := store.Still(func() error {
		if n := free(); n != 0 {
			t.Error(n, "locks are free")
		}
		return failed
	}); err != failed {
		t.Error(err)
	}
	if n := free(); n != 2 {
		t.Error("only", n, "locks are given back")
	}
}

// Without a sign-in there is nothing to wait for, and nothing is made: neither
// the folder nor, in one that is there, a lock file. In a workspace that folder
// is .config/qits of the repository.
func TestStillMakesNothingWithoutASignIn(t *testing.T) {
	home := t.TempDir()
	ran := false
	if err := storeAt(home).Still(func() error { ran = true; return nil }); err != nil || !ran {
		t.Error(ran, err)
	}
	if found, _ := os.ReadDir(home); len(found) != 0 {
		t.Error("made:", found)
	}
	if err := os.Mkdir(filepath.Join(home, "qits"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = storeAt(home).Still(func() error { return nil })
	if found, _ := os.ReadDir(filepath.Join(home, "qits")); len(found) != 0 {
		t.Error("made:", found)
	}
}

// A session that ends during a refresh stays ended: the refresh does not write
// the file back.
func TestDeleteWaitsForARefresh(t *testing.T) {
	idp, asked, answer := heldIdp(t)
	home := testkit.SignIn(t, idp.URL+"/idp", -time.Minute, time.Hour)
	refreshed := make(chan Outcome, 1)
	go func() {
		refreshed <- storeAt(home).RefreshIfDue(context.Background(), http.DefaultClient, time.Now, Margin)
	}()
	<-asked
	deleted := make(chan error, 1)
	go func() { deleted <- storeAt(home).Delete() }()
	select {
	case err := <-deleted:
		close(answer)
		t.Fatal("it did not wait:", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(answer)
	if outcome := <-refreshed; outcome.State != Refreshed {
		t.Error("not refreshed:", outcome.State, outcome.Why)
	}
	if err := <-deleted; err != nil {
		t.Error(err)
	}
	if read, err := storeAt(home).Read(); read != nil || err != nil {
		t.Error("a session is left:", read, err)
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
		if name == "ended" && err.Error() != c.message { // the time needs no reason
			t.Error(err)
		}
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
		"no JSON":  {answer(200, `<html>`), "token answer is not valid JSON", 1},
		"field":    {answer(200, `{"access_token":"secret"}`), "token answer is missing a field", 1},
		"redirect": {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/else", 307) }, "HTTP 307", 1},
		"deploy":   {answer(404, `{"error":"x"}`), "Cannot refresh the session: " + idp.URL + "/idp/token answered HTTP 404", 1},
		"busy":     {answer(429, ``), "Cannot refresh the session: ", 1},
		"client":   {answer(401, `{"error":"invalid_client"}`), "Cannot refresh the session: ", 1},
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
	check(t, "address", err, "not usable", 1)
}

// Only invalid_grant ends a Git sign-in too.
func TestTheIdpRefusesGit(t *testing.T) {
	idp := testkit.NewIdp(t)
	store := Store{filepath.Join(t.TempDir(), "qits")}
	old := time.Now().Add(-time.Minute)
	if err := store.SaveGit(GitSignIn{IdpURL: idp.URL + "/idp", GitOrigin: "https://g", AccessToken: "a", AccessExpiresAt: old, RefreshToken: "refresh-0", RefreshExpiresAt: old.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for status, want := range map[int]string{404: "Cannot refresh", 429: "Cannot refresh", 302: "Cannot refresh", 401: "Cannot refresh", 400: gitEnded} {
		idp.Answer = func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, map[int]string{400: `{"error":"invalid_grant"}`}[status])
		}
		token, why, err := store.GitToken(context.Background(), http.DefaultClient, time.Now, "https://g")
		if token != "" || err != nil || !strings.HasPrefix(why, want) {
			t.Error(status, why, err)
		}
	}
}

// A signal waits until the new session is saved, and ends the program then.
func TestASignalDoesNotLoseTheRefreshedSession(t *testing.T) {
	for _, one := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		idp := testkit.NewIdp(t)
		asked, answer := make(chan struct{}), make(chan struct{})
		idp.Answer = func(w http.ResponseWriter, _ *http.Request) {
			close(asked)
			<-answer
			fmt.Fprint(w, `{"access_token":"access-1","expires_in":900,"refresh_token":"refresh-1","refresh_expires_in":900}`)
		}
		home := testkit.SignIn(t, idp.URL+"/idp", -time.Minute, time.Hour)
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "PRINT_CURRENT="+home)
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		<-asked
		child.Process.Signal(one)
		time.Sleep(50 * time.Millisecond) // a program that dies of it is dead by then
		close(answer)
		err := child.Wait()
		if status := child.ProcessState.Sys().(syscall.WaitStatus); !status.Signaled() || status.Signal() != one {
			t.Error(one, "did not end it:", err)
		}
		if read, err := storeAt(home).Read(); err != nil || read.AccessToken != "access-1" {
			t.Error(one, "lost the session:", read, err)
		}
	}
}

func TestPrintingASessionShowsNoToken(t *testing.T) {
	s := Session{IdpURL: "http://x", AccessToken: "secret", RefreshToken: "secret"}
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if text := fmt.Sprintf(format, s); strings.Contains(text, "secret") || !strings.Contains(text, "http://x") {
			t.Error(text)
		}
	}
}
