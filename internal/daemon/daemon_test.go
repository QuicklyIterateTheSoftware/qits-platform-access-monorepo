package daemon

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// clock is a clock that a sleep moves.
type clock struct {
	at     time.Time
	sleeps []time.Duration
	// on is called at each sleep; false stops the daemon.
	on func(n int) bool
}

func start(t *testing.T, left time.Duration, on func(d *Daemon, n int) bool) (*testkit.Idp, *clock, string) {
	idp := testkit.NewIdp(t)
	home := testkit.SignIn(t, idp.URL+"/idp", left, 24*time.Hour)
	c := &clock{at: time.Now()}
	log := &testkit.Log{}
	p := &platform.Platform{Env: platform.Env{"XDG_CONFIG_HOME": home, "HOME": home, "QITS_GIT_HOST_URL": "https://githost.example"}, Err: log, Now: func() time.Time { return c.at }}
	d := New(p, log, 30*time.Second)
	ctx, stop := context.WithCancel(context.Background())
	d.Sleep = func(ctx context.Context, pause time.Duration) bool {
		c.sleeps = append(c.sleeps, pause)
		c.at = c.at.Add(pause)
		if !on(d, len(c.sleeps)) {
			stop()
		}
		return ctx.Err() == nil
	}
	if err := d.Run(ctx); err != nil {
		t.Fatal(err)
	}
	return idp, c, log.String()
}

func TestItRefreshesInTime(t *testing.T) {
	began := time.Now()
	idp, c, log := start(t, 2*time.Minute, func(d *Daemon, n int) bool { return d.p.Now().Sub(began) < 40*time.Minute })
	if refreshes, replays := idp.Counts(); refreshes != 3 || replays != 0 {
		t.Error(refreshes, replays, log)
	}
	for _, pause := range c.sleeps {
		if pause > step {
			t.Error("a long sleep:", pause)
		}
	}
}

// A laptop that slept past the expiry refreshes at once.
func TestAfterASuspend(t *testing.T) {
	idp, _, log := start(t, time.Hour, func(d *Daemon, n int) bool {
		if n == 2 {
			d.p.Now = func() time.Time { return time.Now().Add(3 * time.Hour) }
		}
		return n < 4
	})
	if refreshes, _ := idp.Counts(); refreshes != 1 {
		t.Error(refreshes, log)
	}
}

func TestTroubleAtTheIdp(t *testing.T) {
	var idp *testkit.Idp
	down := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }
	home := ""
	idp = testkit.NewIdp(t)
	home = testkit.SignIn(t, idp.URL+"/idp", time.Second, time.Hour)
	idp.Answer = down
	c := &clock{at: time.Now()}
	log := &testkit.Log{}
	d := New(&platform.Platform{Env: platform.Env{"XDG_CONFIG_HOME": home}, Err: log, Now: func() time.Time { return c.at }}, log, 0)
	ctx, stop := context.WithCancel(context.Background())
	d.Sleep = func(context.Context, time.Duration) bool {
		c.at = c.at.Add(step)
		text := log.String()
		switch {
		case strings.Contains(text, "in 60 s") && idp.Answer != nil && !strings.Contains(text, "invalid_grant"):
			idp.Answer = func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":"invalid_grant"}`))
			}
		case strings.Contains(text, "waiting for a new session file"):
			stop()
			return false
		case strings.Contains(text, "invalid_grant"):
			os.WriteFile(d.store.Path(), []byte("refresh-0"), 0o600)
		}
		return true
	}
	if err := d.Run(ctx); err != nil {
		t.Fatal(err)
	}
	text := log.String()
	for _, want := range []string{"answered HTTP 503; trying again in 1 s", "in 2 s", "in 32 s", "in 60 s", "session ended (revoked or expired)", "session file changed", "is not a valid session file"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "refresh-0") || strings.Contains(text, "access-") {
		t.Error("a token in the log", text)
	}
}

// An idp that is being deployed answers something else for a while. The session
// is good after it.
func TestADeployOfTheIdpEndsNoSession(t *testing.T) {
	idp := testkit.NewIdp(t)
	home := testkit.SignIn(t, idp.URL+"/idp", time.Second, time.Hour)
	answers := []int{404, 302, 429, 502}
	idp.Answer = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(answers[0])
		if answers = answers[1:]; len(answers) == 0 {
			idp.Answer = nil
		}
	}
	now, log := time.Now(), &testkit.Log{}
	d := New(&platform.Platform{Env: platform.Env{"XDG_CONFIG_HOME": home}, Err: log, Now: func() time.Time { return now }}, log, 0)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	d.Sleep = func(_ context.Context, pause time.Duration) bool {
		now = now.Add(pause)
		if refreshes, _ := idp.Counts(); refreshes == 1 || strings.Contains(log.String(), "session ended") {
			stop()
			return false
		}
		return true
	}
	if err := d.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if text := log.String(); strings.Contains(text, "session ended") || !strings.Contains(text, "HTTP 502; trying again in 8 s") || !strings.Contains(text, "refreshed;") {
		t.Error(text)
	}
}

func TestASessionThatEnded(t *testing.T) {
	home := testkit.SignIn(t, "http://x", -time.Hour, -time.Minute)
	log := &testkit.Log{}
	d := New(&platform.Platform{Env: platform.Env{"XDG_CONFIG_HOME": home}, Err: log}, log, 0)
	ctx, stop := context.WithCancel(context.Background())
	d.Sleep = func(context.Context, time.Duration) bool { stop(); return false }
	if err := d.Run(ctx); err != nil || !strings.Contains(log.String(), "has passed") {
		t.Error(err, log)
	}
	if session.StoreOf(map[string]string{"XDG_CONFIG_HOME": home}).DaemonRuns() {
		t.Error("the lock is still held")
	}
}
