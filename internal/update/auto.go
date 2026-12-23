package update

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

const interval = time.Hour

// quiet are the first words that never start a check: another program reads
// their output or waits for them. The Java CLI's commands are among them.
var quiet = []string{"update", "session-daemon", "checkout-daemon", "git-credential", "docker-credential", "agents", "help", "mcp", "completions"}

// Before runs ahead of each command. It returns the last background failure,
// to be printed once, and at most once an hour starts `qits update
// --background` without waiting for it. It never uses the network.
func Before(env platform.Env, args []string, installed string, now time.Time, spawn func(...string)) (failure string) {
	if !wanted(args) || refusal(env) != "" || disabled(env) || installed == "" || spawn == nil {
		return ""
	}
	dir := session.StoreOf(env).Dir
	if _, err := os.Stat(filepath.Join(dir, "t.json")); err != nil {
		return ""
	}
	last := readState(dir)
	if !isDue(last.checkedAt, now) && last.failure == "" {
		return ""
	}
	// Of commands that start together one does this; the others go on.
	lock, err := private.TryAcquire(lockFile(dir))
	switch {
	case err != nil: // a folder that is read-only, or somebody else's
		return last.failure
	case lock == nil:
		return ""
	}
	last = readState(dir)
	next := state{checkedAt: last.checkedAt}
	due := isDue(last.checkedAt, now)
	if due {
		next.checkedAt = now
	}
	// Without a record each command would start a check.
	start := next != last && next.write(dir) == nil && due
	lock.Release() // the check takes it
	if start {
		spawn("update", "--background")
	}
	return last.failure
}

// lockFile: who has it checks for an update, or runs one in the background.
func lockFile(dir string) string { return filepath.Join(dir, "update.lock") }

// isDue: a time in the future is a clock that was set back. One a moment ahead
// is that of a command that started together with this one.
func isDue(checkedAt, now time.Time) bool {
	return now.Sub(checkedAt) >= interval || checkedAt.After(now.Add(time.Minute))
}

func wanted(args []string) bool {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") || slices.Contains(quiet, args[0]) {
		return false
	}
	return !slices.ContainsFunc(args, func(arg string) bool {
		return arg == "-h" || arg == "--help" || arg == "-V" || arg == "--version"
	})
}

func disabled(env platform.Env) bool {
	return slices.Contains([]string{"false", "0", "off", "no"}, strings.ToLower(strings.TrimSpace(env["QITS_AUTO_UPDATE"])))
}

// refusal is why qits never updates itself here, or "" on a workstation.
func refusal(env platform.Env) string {
	if _, mcp := env["QITS_MCP_SERVICE"]; mcp {
		return "qits does not update itself in the MCP service."
	}
	switch env.Mode() {
	case platform.InPlatform:
		return "qits does not update itself inside the platform: the container's image decides which qits it has."
	case platform.WorkspaceToken:
		return "qits does not update itself in a workspace with QITS_TOKEN: the workspace's image decides which qits it has."
	}
	return ""
}

// Installed is the file this process runs from, symlinks resolved, or "" when
// that is no installed qits: another name, a test binary, or a file that has
// been replaced since the start.
func Installed() string {
	path, err := filepath.EvalSymlinks("/proc/self/exe")
	if err != nil || !isInstallation(path) {
		return ""
	}
	return path
}

func isInstallation(path string) bool {
	name := filepath.Base(path)
	return strings.HasPrefix(name, "qits") && !strings.HasSuffix(name, ".test")
}
