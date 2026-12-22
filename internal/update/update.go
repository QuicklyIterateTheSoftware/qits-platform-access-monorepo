// Package update replaces the installed qits by the newest release: `qits
// update`, and the automatic update in the background.
package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

// Command is `qits update`.
var Command = handwritten.Command{
	Command: index.Command{
		Command: "update",
		Summary: "Updates qits on this workstation to the newest released version, and says what it did.",
		Notes: []string{
			"It downloads the newest version with the session of `qits login` and checks its length, its sha256 digest and that it answers `-V` with that version. Then it replaces the installed file in one step. Any failure leaves the installed qits as it was.",
			"qits also does this by itself: a signed-in qits on a workstation checks at most once an hour, in the background, so no command waits for it. The next command prints a failure once, on stderr.",
			"QITS_AUTO_UPDATE=false (or 0, off, no) turns the automatic update off; `qits update` still works.",
			"Where the folder of qits is not writable, it leaves the checked download in $XDG_CACHE_HOME/qits/ (default ~/.cache/qits/) and prints the command that installs it (`sudo install -m 755 ...`).",
			"Only on a workstation: inside the platform, in a workspace with QITS_TOKEN and in the MCP service the image decides which qits there is, and this refuses.",
		},
		Examples: []string{"qits update", "qits update --check", "QITS_AUTO_UPDATE=false qits projects list"},
		ExitCodes: []string{
			"Up to date, updated, or (with --check) a newer version reported.",
			"Not updated. The message says why.",
			"Used wrongly, not on a workstation, not signed in, or the session ended (run `qits login`).",
		},
		NoOutput: true,
		Args: []index.Arg{
			{Key: "check", Options: []string{"--check"}, Type: "boolean",
				Description: "Only say whether a newer version is released; download nothing."},
			{Key: "background", Options: []string{"--background"}, Type: "boolean", Hidden: true},
		},
	},
	NoMCP: "it replaces a file on your machine",
	Run: func(ctx context.Context, call *handwritten.Call) error {
		return run(ctx, call, Installed())
	},
}

// limit is for a whole update: a download that hangs does not stay for ever.
const limit = 30 * time.Minute

func run(ctx context.Context, call *handwritten.Call, installed string) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	env := call.Platform.Env
	refused := refusal(env)
	u := &updater{store: store{call.Platform}, running: call.Version, installed: installed, staging: env.CacheHome()}
	// So that a file somebody else replaces from now on is noticed.
	u.before, _ = os.Stat(installed)
	if call.On("background") {
		if refused == "" && isRelease(u.running) && u.before != nil {
			dir := session.StoreOf(env).Dir
			lock, err := private.TryAcquire(lockFile(dir))
			if err != nil || lock == nil {
				return nil // another run does it
			}
			defer lock.Release()
			said := u.background(ctx)
			_ = state{time.Now(), said}.write(dir) // the next command checks again
		}
		return nil
	}
	if refused != "" {
		return failure.Usagef("%s", refused)
	}
	message, err := u.foreground(ctx, call.On("check"))
	if err == nil {
		fmt.Fprintln(call.Out, message)
	}
	return err
}

func (u *updater) foreground(ctx context.Context, checkOnly bool) (string, error) {
	if !isRelease(u.running) {
		return "", failure.Failedf("This build of qits does not know its version, so it does not update itself.")
	}
	latest, err := u.store.latest(ctx)
	switch {
	case err != nil:
		return "", err
	case !newer(latest, u.running):
		return fmt.Sprintf("qits is up to date (%s).", u.running), nil
	case checkOnly:
		return fmt.Sprintf("qits %s is released; this is %s. Run `qits update` to install it.", latest, u.running), nil
	case u.before == nil:
		return "", failure.Failedf("qits %s is released, but this process does not run from an installed qits, so it does not replace itself.", latest)
	}
	return u.install(ctx, latest)
}

// background says nothing but the failure to keep for the next command: one
// line, or "".
func (u *updater) background(ctx context.Context) string {
	latest, err := u.store.latest(ctx)
	if err == nil && newer(latest, u.running) {
		if !u.writable() {
			// No download each hour for a person who has not asked.
			return fmt.Sprintf("qits %s is released, but %s is not writable, so qits %s cannot replace itself. Run `qits update` to see how to install it.",
				latest, filepath.Dir(u.installed), u.running)
		}
		_, err = u.install(ctx, latest)
	}
	if err == nil {
		return ""
	}
	line, _, _ := strings.Cut(err.Error(), "\n")
	return "qits could not update itself: " + strings.TrimSuffix(strings.TrimSpace(line), ".") + ". Run `qits update` to try again."
}
