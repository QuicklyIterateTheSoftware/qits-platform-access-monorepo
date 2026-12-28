package checkout

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/repo"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Daemon is `qits checkout-daemon`. The projects daemon starts it in the
// container of a project's agent.
var Daemon = handwritten.Command{
	Command: index.Command{
		Command: "checkout-daemon",
		Summary: "Holds a local checkout at what a repository released, and keeps it there: the root detached at the release tag, and every submodule detached at the commit that release recorded.",
		Notes: []string{
			"It brings the checkout to the newest release at the start, then waits on the live event stream for a release request of the repository to be finalized (ReleaseRequestStateChanged to FINALIZED), never for the tag alone. After every connect it reads the newest one back, so none is missed, and an older release never moves it back.",
			"Notes go to stderr, and every release it moves the checkout to is one line on stdout. Stops on SIGINT or SIGTERM.",
			"A checkout with local changes is never touched: it is somebody's work. It says so and keeps watching; with --once that is exit code 1. It never stashes, resets or merges.",
			"Git authentication stays the credential helper's: run `qits git-login` on a workstation; in a container the image's helper answers.",
			"With QITS_PLATFORM set and no QITS_TOKEN it refuses at the start, before any git work.",
			"--repository is needed when the origin addresses the repository by its id (/git/<repository id>).",
		},
		Examples: []string{"qits checkout-daemon --path /workspace", "qits checkout-daemon --path /workspace --once",
			"qits checkout-daemon --path /srv/qits --repository qits-qits --no-submodules"},
		ExitCodes: []string{"Stopped by SIGINT or SIGTERM, --once is done, or stdout was closed.",
			"The platform refused the stream (401, 403 or another 4xx), or with --once the checkout has local changes or a git command failed.",
			"Used wrongly (the origin names no repository and --repository was not given), Git has no credential for the origin's host, not signed in, the session ended, or QITS_PLATFORM is set without QITS_TOKEN."},
		NoOutput: true,
		Args: []index.Arg{
			{Key: "path", Options: []string{"--path"}, Type: "string", Label: "dir", Default: ".", Description: "The checkout to hold. Default: the directory the command runs in."},
			{Key: "repository", Options: []string{"--repository"}, Type: "string", Label: "name", Description: "Whose releases to follow. Default: the repository the checkout's origin names."},
			{Key: "once", Options: []string{"--once"}, Type: "boolean", Description: "Bring the checkout to the newest release and exit; do not open the stream."},
			{Key: "submodules", Options: []string{"--no-submodules", "--submodules"}, Type: "boolean", Negate: true, Description: "Hold the root alone, or (the default) the submodules too."},
		},
	},
	NoMCP:   "it runs until it is stopped",
	Behaves: handwritten.Streaming,
	Run:     follow,
}

const event = "ReleaseRequestStateChanged"

// A test shortens them.
var (
	firstWait = time.Second
	mostWait  = 30 * time.Second
	// silence is three missed keepalives: the connection is dead.
	silence = 60 * time.Second
)

type follower struct {
	*handwritten.Call
	checkout held
	stream   string // the paths
	newest   string
	last     string // the version held
	closed   bool   // stdout
}

func follow(ctx context.Context, call *handwritten.Call) error {
	p := call.Platform
	if p.Env.Mode() == platform.InPlatform {
		return failure.Usagef("checkout-daemon does not run in the platform (QITS_PLATFORM): it follows releases with a workspace token, so give it QITS_TOKEN, or run it on a workstation after `qits git-login`.")
	}
	in := repo.Repo{Dir: call.Text("path"), Env: p.Env}
	o, err := originOf(ctx, in, call.Text("repository"))
	if err != nil {
		return err
	}
	if err := requireHelper(ctx, in, o); err != nil {
		return err
	}
	if _, err := p.Bearer(ctx); err != nil {
		return err
	}
	f := &follower{Call: call, stream: "/events/api/stream?names=" + event}
	f.checkout = held{Repo: in, origin: o, submodules: call.Line.Values["submodules"] != false, note: f.note}
	f.newest = "/events/api/events?name=" + event + "&attr=reponame=" + answer.Path("{}", o.name) + "&attr=state=finalized"
	if o.project != "" {
		f.newest += "&attr=projectid=" + answer.Path("{}", o.project)
	}
	f.newest += "&order=desc&limit=1"

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A closed stdout is an error of the write then, and no longer the end of
	// the program in the middle of a move.
	pipe := make(chan os.Signal, 1)
	signal.Notify(pipe, syscall.SIGPIPE)
	defer signal.Stop(pipe)

	if call.On("once") {
		version, err := f.read(ctx)
		if err == nil && version != "" {
			err = f.apply(version)
		}
		return f.end(err)
	}
	return f.watch(ctx)
}

func (f *follower) note(format string, args ...any) {
	f.Warn("%s qits checkout-daemon: %s", f.Platform.Time().Truncate(time.Second).Local().Format(time.RFC3339), safetext.Line(fmt.Sprintf(format, args...)))
}

// end notes the error and keeps its exit code.
func (f *follower) end(err error) error {
	if err == nil {
		return nil
	}
	f.note("%v", err)
	exit := failure.Failed
	var refused *failure.Error
	if errors.As(err, &refused) {
		exit = refused.Exit
	}
	return &failure.Error{Exit: exit}
}

// passing says whether another try may help: the network, or a 5xx.
func passing(err error) bool {
	var refused *failure.Error
	return !errors.As(err, &refused) || refused.Exit == failure.Failed && (refused.Status == 0 || refused.Status >= 500)
}

func (f *follower) watch(ctx context.Context) error {
	// Before the first connect: a stream that does not open must not leave
	// the checkout behind too.
	if err := f.reconcile(ctx); err != nil && ctx.Err() == nil {
		if !passing(err) {
			return f.end(err)
		}
		f.note("%v", err)
	}
	connected := false
	for wait := firstWait; ctx.Err() == nil && !f.closed; {
		opened, err := f.connect(ctx, connected)
		if opened {
			connected, wait = true, firstWait
		}
		if ctx.Err() != nil || f.closed {
			break
		}
		if !passing(err) {
			return f.end(err)
		}
		gap := ""
		if connected {
			gap = " — a release in the gap is read back when it connects again"
		}
		f.note("%v; reconnecting in %d s%s", err, int(wait.Seconds()), gap)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		wait = min(2*wait, mostWait)
	}
	if f.closed {
		f.note("stdout is closed; stopped")
	} else {
		f.note("stopped")
	}
	return nil
}

// connect reads one connection to its end, and says why it ended. The stream
// has no replay, so with it open the newest release is read once more.
func (f *follower) connect(ctx context.Context, again bool) (opened bool, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	response, err := f.Platform.Do(ctx, platform.Request{App: "events", Method: http.MethodGet, Path: f.stream,
		Header: http.Header{"Accept": {"text/event-stream"}}, Stream: true})
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	word := "connected to "
	if again {
		word = "connected again to "
	}
	f.note("%s%s", word, response.Request.URL)
	if err := f.reconcile(ctx); err != nil {
		return true, err
	}
	silent := failure.Failedf("the stream sent nothing, not even a keepalive, for %d s", int(silence.Seconds()))
	watchdog := time.AfterFunc(silence, func() { cancel(silent) })
	defer watchdog.Stop()
	lines, data := bufio.NewReader(response.Body), []string(nil)
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			if context.Cause(ctx) == silent {
				return true, silent
			}
			return true, failure.Failedf("the stream ended (%v)", err)
		}
		// Not while git runs: that is not the stream's silence.
		watchdog.Stop()
		switch line = strings.TrimRight(line, "\r\n"); {
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		case line == "" && data != nil:
			err := f.frame(ctx, strings.Join(data, "\n"))
			data = nil
			if err != nil || f.closed {
				return true, err
			}
		}
		watchdog.Reset(silence)
	}
}

// frame is one event. All but a finalized request of this repository are
// somebody else's.
func (f *follower) frame(ctx context.Context, data string) error {
	envelope, err := answer.Parse([]byte(data))
	if err != nil || envelope.Text("name") != "" && envelope.Text("name") != event {
		return nil
	}
	payload := payloadOf(envelope)
	version := f.finalized(payload)
	if version == "" {
		return nil
	}
	if project := f.checkout.origin.project; project != "" && payload.Text("projectSlug") != project {
		// The origin of an old checkout may name the project by its uuid. Or it
		// is another one with a repository of this name. The query can tell.
		return f.reconcile(ctx)
	}
	f.tryApply(version)
	return nil
}

// payloadOf is the payload, which travels as a text of JSON.
func payloadOf(envelope *answer.Value) *answer.Value {
	if text := envelope.Text("payload"); text != "" {
		payload, _ := answer.Parse([]byte(text))
		return payload
	}
	return envelope.At("payload")
}

// finalized is the version, when the payload is a finalized release request of
// this repository. Its commit is not read: a release may tag another one.
func (f *follower) finalized(payload *answer.Value) string {
	name := ""
	for _, field := range []string{"repoName", "repositoryName", "repository"} {
		if name == "" {
			name = payload.Text(field)
		}
	}
	if payload.Text("state") != "FINALIZED" || name != f.checkout.origin.name {
		return ""
	}
	return strings.TrimSpace(payload.Text("version"))
}

// read is the newest release, or "" after a note.
func (f *follower) read(ctx context.Context) (string, error) {
	found, err := answer.Get(ctx, f.Platform, "events", f.newest)
	if err != nil {
		return "", err
	}
	name, events := f.checkout.origin.name, found.Items("events")
	if len(events) == 0 {
		f.note("nothing is released yet for %s; the checkout was not touched", name)
		return "", nil
	}
	version := f.finalized(payloadOf(events[0]))
	if version == "" {
		f.note("the newest FINALIZED release does not name %s; the checkout was not touched", name)
	}
	return version, nil
}

// reconcile holds the newest release. Its error is the read's.
func (f *follower) reconcile(ctx context.Context) error {
	version, err := f.read(ctx)
	if err == nil && version != "" {
		f.tryApply(version)
	}
	return err
}

// tryApply notes a refusal: it is about this release, and the next one or the
// next connect tries again.
func (f *follower) tryApply(version string) {
	if err := f.apply(version); err != nil {
		f.note("%v", err)
	}
}

// apply holds the version, but not again, and not an older one: release
// requests finish in any order.
func (f *follower) apply(version string) error {
	if version == f.last {
		return nil
	}
	if !versionForm.MatchString(version) { // it goes on git's command line
		return failure.Failedf("'%s' is no version of a release; the checkout was not touched", safetext.Line(version))
	}
	if older(version, f.last) {
		f.note("%s is older than %s; the checkout was not touched", version, f.last)
		return nil
	}
	// A stop waits for git: a half-done move would look like local changes.
	moved, err := f.checkout.hold(context.Background(), version)
	if err != nil {
		return err
	}
	f.last = version
	if moved {
		if _, err := fmt.Fprintln(f.Out, version); err != nil {
			f.closed = true
		}
	}
	return nil
}

var (
	versionForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	calver      = regexp.MustCompile(`^(\d{1,9})\.(\d{1,9})\.(\d{1,9})$`)
)

// older compares 2026.1020.72749 with 2026.1020.103656 as numbers. Other
// versions have no order.
func older(version, than string) bool {
	a, b := calver.FindStringSubmatch(version), calver.FindStringSubmatch(than)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i < 4; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x < y
		}
	}
	return false
}
