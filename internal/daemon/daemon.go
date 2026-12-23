// Package daemon is `qits session-daemon`: it keeps the session of `qits
// login` fresh, and with it the registry logins and Git's proxy.
package daemon

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/gitconfig"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/registry"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

var least, most = 0.0, 300.0

// Command is `qits session-daemon`.
var Command = handwritten.Command{
	Command: index.Command{
		Command: "session-daemon",
		Summary: "Keeps the session from `qits login` fresh for as long as this runs. Start it once per workstation and leave it running.",
		Notes: []string{
			"It refreshes the access token shortly before it expires and writes the new pair to $XDG_CONFIG_HOME/qits/t.json. It logs one line per event to stderr, and stops on SIGTERM or SIGINT.",
			"`qits registry-login --configure --install-daemon` installs and starts the systemd user unit. Only one daemon runs at a time; a second one exits with 1.",
			"When the session ends (revoked or expired), it says so, keeps running, and carries on after the next `qits login`.",
			"Without it, a command refreshes an access token that is about to expire before it calls the platform.",
			"After `qits registry-login --configure` it also writes each new token into the registry blocks, and refreshes at least 5 minutes before expiry.",
			"While `qits network-access up` has the companion set up, it keeps Git's proxy for the git host (http.<git host>.proxy in your --global Git config) pointing at the companion; after `network-access down` it removes the line. Only where `qits git-login --configure` set Git up for the git host.",
		},
		Examples:  []string{"qits session-daemon &", "systemctl --user enable --now qits-session-daemon"},
		ExitCodes: []string{"Stopped by SIGTERM or SIGINT.", "Another qits session-daemon is running.", "--margin is not between 0 and 300."},
		NoOutput:  true,
		Args: []index.Arg{{Key: "margin", Options: []string{"--margin"}, Type: "integer", Label: "seconds", Minimum: &least, Maximum: &most, Default: 30.0,
			Description: "Refresh this many seconds before the access token expires, 0 to 300."}},
	},
	NoMCP:   "it runs until it is stopped",
	Behaves: handwritten.Streaming,
	Run: func(ctx context.Context, call *handwritten.Call) error {
		ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, os.Interrupt)
		defer stop()
		return New(call.Platform, call.Err, time.Duration(call.Int("margin"))*time.Second).Run(ctx)
	},
}

const (
	// step is the longest sleep. Short steps on the wall clock, for a laptop
	// that slept past the expiry refreshes at once.
	step         = 15 * time.Second
	poll         = 2 * time.Second // for a new session file
	firstBackoff = time.Second
	mostBackoff  = time.Minute
	idpAnswer    = 20 * time.Second
)

// Daemon keeps one session.
type Daemon struct {
	p      *platform.Platform
	store  session.Store
	http   *http.Client
	log    io.Writer
	margin time.Duration
	logins registry.Logins
	// Sleep waits; false when the context ended first. A test has its own.
	Sleep func(context.Context, time.Duration) bool

	latest    *session.Session
	announced time.Time
	handed    string // the token the registry files have
	companion watch
}

func New(p *platform.Platform, log io.Writer, margin time.Duration) *Daemon {
	store := p.Store()
	return &Daemon{p: p, store: store, http: p.HTTP(idpAnswer), log: log, margin: margin,
		logins: registry.Logins{Dir: store.Dir}, Sleep: sleep}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// now is the wall clock: without the monotonic one, which stops in a suspend.
func (d *Daemon) now() time.Time { return d.p.Time().Round(0) }

func (d *Daemon) say(format string, args ...any) {
	fmt.Fprintf(d.log, "%s qits session-daemon: %s\n", d.now().Truncate(time.Second).Local().Format(time.RFC3339),
		safetext.Line(fmt.Sprintf(format, args...)))
}

// Run ends when ctx does, or with exit code 1 when another daemon runs.
func (d *Daemon) Run(ctx context.Context) error {
	lock, err := d.store.DaemonLock()
	if err != nil {
		return failure.Failedf("%v", err)
	}
	if lock == nil {
		d.say("another qits session-daemon holds %s; exiting", d.store.DaemonLockPath())
		return &failure.Error{Exit: failure.Failed} // it is said
	}
	defer lock.Release()
	d.say("started; session file %s, refresh %d s before expiry", d.store.Path(), int(d.margin.Seconds()))
	for backoff := firstBackoff; ctx.Err() == nil; {
		backoff = d.turn(ctx, backoff)
	}
	d.say("stopped")
	return nil
}

// turn waits for the next refresh or the next session. It returns the pause
// after the next failure.
func (d *Daemon) turn(ctx context.Context, backoff time.Duration) time.Duration {
	seen := d.store.Print()
	read, err := d.store.Read()
	switch {
	case err != nil:
		d.say("%v; waiting for a new session file", err)
		d.waitForChange(ctx, seen)
		return backoff
	case read == nil:
		d.say("no session at %s; waiting for `qits login`", d.store.Path())
		d.waitForChange(ctx, seen)
		return backoff
	case !d.now().Before(read.RefreshExpiresAt):
		d.ended("the session end " + session.Local(read.RefreshExpiresAt) + " has passed")
		d.waitForChange(ctx, seen)
		return backoff
	}
	d.hand(read)
	d.latest = read
	d.look(ctx, true)
	margin := d.margin
	if d.logins.Configured() {
		margin = max(margin, registry.Margin)
	}
	due := read.AccessExpiresAt.Add(-margin)
	if !read.AccessExpiresAt.Equal(d.announced) {
		d.announced = read.AccessExpiresAt
		d.say("access token valid until %s; next refresh at %s", session.Local(read.AccessExpiresAt), session.Local(due))
	}
	if !d.sleepUntil(ctx, due) {
		return backoff
	}
	switch outcome := d.store.RefreshIfDue(ctx, d.http, d.now, margin); outcome.State {
	case session.Refreshed:
		next := outcome.Session
		d.announced = next.AccessExpiresAt
		d.say("refreshed; access token valid until %s, session ends %s; next refresh at %s", session.Local(next.AccessExpiresAt),
			session.Local(next.RefreshExpiresAt), session.Local(next.AccessExpiresAt.Add(-margin)))
		d.hand(next)
		d.latest = next
		return firstBackoff
	case session.Unreadable:
		d.say("%s", outcome.Why)
		d.Sleep(ctx, poll)
	case session.Ended:
		d.ended(outcome.Why)
		d.waitForChange(ctx, outcome.Seen)
		return firstBackoff
	case session.Retry:
		// Trouble with the network is a reason to wait, until the session ends.
		d.say("%s; trying again in %d s", outcome.Why, int(backoff.Seconds()))
		until := d.now().Add(backoff)
		if end := outcome.Session.RefreshExpiresAt; end.Before(until) {
			until = end
		}
		d.sleepUntil(ctx, until)
		return min(2*backoff, mostBackoff)
	}
	// NotDue and None: somebody changed the file, and the next turn reads it.
	return backoff
}

// hand gives the registry files a token they do not have, whoever refreshed.
func (d *Daemon) hand(s *session.Session) {
	if s.AccessToken == d.handed || !d.now().Before(s.AccessExpiresAt) {
		return
	}
	said, err := d.follow(s.AccessToken)
	if err != nil {
		d.say("cannot update the registry logins: %v", err)
		return
	}
	d.handed = s.AccessToken
	if said != "" {
		d.say("%s", said)
	}
}

func (d *Daemon) follow(token string) (string, error) {
	written, err := d.logins.Follow(token)
	if err != nil || len(written) == 0 {
		return "", err
	}
	return "registry logins updated in " + strings.Join(written, " and "), nil
}

func (d *Daemon) ended(why string) {
	d.say("session ended (revoked or expired) — run `qits login` (%s)", why)
	d.announced = time.Time{}
}

// sleepUntil is false when the daemon was stopped first.
func (d *Daemon) sleepUntil(ctx context.Context, until time.Time) bool {
	for {
		left := until.Sub(d.now())
		if left <= 0 {
			return ctx.Err() == nil
		}
		if !d.Sleep(ctx, min(max(left, time.Millisecond), step)) {
			return false
		}
		d.look(ctx, false)
	}
}

func (d *Daemon) waitForChange(ctx context.Context, seen session.Print) {
	for d.Sleep(ctx, poll) {
		if d.store.Print() != seen {
			d.say("session file changed")
			return
		}
	}
}

// watch is what the daemon knows of the companion.
type watch struct {
	at       time.Time // of the last look
	followed string    // access.json as the registry files have it
	seen     string    // and as Git's proxy has it
	started  bool
	healthy  bool
	warned   bool
}

// look brings npm, Maven and Git in step with the companion, at most once a
// step: the files follow access.json, and Git's proxy is written again also
// when the companion is healthy again after it was not.
func (d *Daemon) look(ctx context.Context, now bool) {
	w, at := &d.companion, d.now()
	if d.latest == nil || !now && at.Sub(w.at) < step {
		return
	}
	w.at = at
	raw, err := os.ReadFile(access.Path(d.store.Dir))
	state := "-" + string(raw)
	if err != nil {
		state = ""
	}
	if state != w.followed {
		// Once for a change, also when it fails: the next token writes the
		// blocks again anyway.
		w.followed = state
		said, err := d.follow(d.latest.AccessToken)
		if err != nil {
			said = "warning: could not bring the registry logins in step with the companion: " + err.Error()
		}
		if said != "" {
			d.say("%s", said)
		}
	}
	proxy := access.Quietly(d.store.Dir).Proxy
	healthy := proxy != "" && access.Healthy(ctx, proxy).OK()
	again := healthy && !w.healthy
	w.healthy = healthy
	if w.started && state == w.seen && !again {
		return
	}
	host, err := d.p.GitHost()
	if err != nil {
		return // the session may name it later
	}
	origin, err := gitconfig.Origin(host)
	if err != nil {
		return
	}
	w.started, w.seen = true, state
	said, err := gitconfig.Follow(ctx, d.p.Env, origin, proxy)
	switch {
	case err != nil && !w.warned:
		d.say("%v", err)
	case said != "":
		d.say("%s", said)
	}
	w.warned = err != nil
}
