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
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/winsetup"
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
	return runWithHost(ctx, call, installed, nil)
}

func runWithHost(ctx context.Context, call *handwritten.Call, installed string, trayHost *winsetup.Host) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	env := call.Platform.Env
	refused := refusal(env)
	dir := session.StoreOf(env).Dir
	u := &updater{
		store:     store{call.Platform},
		running:   call.Version,
		installed: installed,
		staging:   env.CacheHome(),
		configDir: dir,
		trayHost:  trayHost,
	}
	// So that a file somebody else replaces from now on is noticed.
	u.before, _ = os.Stat(installed)
	if call.On("background") {
		if refused == "" && isRelease(u.running) && u.before != nil {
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

func (u *updater) winHost() winsetup.Host {
	if u.trayHost != nil {
		return *u.trayHost
	}
	return winsetup.DefaultHost(u.store.platform.Env)
}

func (u *updater) loadWinState() *winsetup.State {
	st, err := winsetup.ReadState(u.configDir)
	if err != nil || st == nil {
		return nil
	}
	return st
}

func (u *updater) foreground(ctx context.Context, checkOnly bool) (string, error) {
	if !isRelease(u.running) {
		return "", failure.Failedf("This build of qits does not know its version, so it does not update itself.")
	}
	cliLatest, trayLatest, err := u.store.latestVersions(ctx)
	if err != nil {
		return "", err
	}
	winState := u.loadWinState()
	cliNeeds := newer(cliLatest, u.running)

	if winState == nil {
		switch {
		case !cliNeeds:
			return fmt.Sprintf("qits is up to date (%s).", u.running), nil
		case checkOnly:
			return fmt.Sprintf("qits %s is released; this is %s. Run `qits update` to install it.", cliLatest, u.running), nil
		case u.before == nil:
			return "", failure.Failedf("qits %s is released, but this process does not run from an installed qits, so it does not replace itself.", cliLatest)
		}
		return u.install(ctx, cliLatest)
	}

	trayNeeds := trayLatest != "" && (winState.Version == "" || newer(trayLatest, winState.Version))
	if checkOnly {
		var lines []string
		if cliNeeds {
			lines = append(lines, fmt.Sprintf("qits %s is released; this is %s. Run `qits update` to install it.", cliLatest, u.running))
		} else {
			lines = append(lines, fmt.Sprintf("qits is up to date (%s).", u.running))
		}
		if trayNeeds {
			if winState.Version != "" {
				lines = append(lines, fmt.Sprintf("%s %s is released; installed is %s. Run `qits update` to install it.", winsetup.ArtifactName, trayLatest, winState.Version))
			} else {
				lines = append(lines, fmt.Sprintf("%s %s is released. Run `qits update` to install it.", winsetup.ArtifactName, trayLatest))
			}
		} else if trayLatest != "" {
			lines = append(lines, fmt.Sprintf("%s is up to date (%s).", winsetup.ArtifactName, winState.Version))
		}
		return strings.Join(lines, "\n"), nil
	}

	var lines []string
	if cliNeeds {
		if u.before == nil {
			return "", failure.Failedf("qits %s is released, but this process does not run from an installed qits, so it does not replace itself.", cliLatest)
		}
		cliMsg, err := u.install(ctx, cliLatest)
		if err != nil {
			return "", err
		}
		lines = append(lines, cliMsg)
	} else {
		lines = append(lines, fmt.Sprintf("qits is up to date (%s).", u.running))
	}

	if trayNeeds {
		trayMsg, err := u.updateTray(ctx, winState, trayLatest)
		if err != nil {
			return "", err
		}
		lines = append(lines, trayMsg)
	} else if trayLatest != "" {
		lines = append(lines, fmt.Sprintf("%s is up to date (%s).", winsetup.ArtifactName, winState.Version))
	}
	return strings.Join(lines, "\n"), nil
}

func (u *updater) updateTray(ctx context.Context, st *winsetup.State, version string) (string, error) {
	data, err := winsetup.DownloadVersion(ctx, u.store.platform, version)
	if err != nil {
		return "", err
	}
	host := u.winHost()
	wasRunning, err := host.StopTray(ctx, st.BinaryWindowsPath)
	if err != nil {
		return "", err
	}
	if err := winsetup.InstallBinary(st.WSLDir, data); err != nil {
		return "", failure.Failedf("%v", err)
	}
	prev := st.Version
	st.Version = version
	if err := winsetup.WriteState(u.configDir, *st); err != nil {
		return "", failure.Failedf("Cannot update %s: %v", winsetup.StateFile(u.configDir), err)
	}
	if wasRunning {
		if err := host.LaunchTray(ctx, st.BinaryWindowsPath); err != nil {
			return "", err
		}
	}
	if prev != "" {
		return fmt.Sprintf("Updated %s from %s to %s.", winsetup.ArtifactName, prev, version), nil
	}
	return fmt.Sprintf("Updated %s to %s.", winsetup.ArtifactName, version), nil
}

// background says nothing but the failure to keep for the next command: one
// line, or "".
func (u *updater) background(ctx context.Context) string {
	cliLatest, trayLatest, err := u.store.latestVersions(ctx)
	if err == nil && newer(cliLatest, u.running) {
		if !u.writable() {
			// No download each hour for a person who has not asked.
			return fmt.Sprintf("qits %s is released, but %s is not writable, so qits %s cannot replace itself. Run `qits update` to see how to install it.",
				cliLatest, filepath.Dir(u.installed), u.running)
		}
		_, err = u.install(ctx, cliLatest)
	}
	if err == nil {
		if winState := u.loadWinState(); winState != nil && trayLatest != "" && (winState.Version == "" || newer(trayLatest, winState.Version)) && u.winHost().IsWSL() {
			_, err = u.updateTray(ctx, winState, trayLatest)
		}
	}
	if err == nil {
		return ""
	}
	line, _, _ := strings.Cut(err.Error(), "\n")
	return "qits could not update itself: " + strings.TrimSuffix(strings.TrimSpace(line), ".") + ". Run `qits update` to try again."
}
