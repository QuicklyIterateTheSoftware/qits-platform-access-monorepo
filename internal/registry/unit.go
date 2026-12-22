package registry

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

const unitName = "qits-session-daemon"

var (
	probe       = []string{"systemctl", "--user", "show-environment"}
	reload      = []string{"systemctl", "--user", "daemon-reload"}
	enable      = []string{"systemctl", "--user", "enable", "--now", unitName}
	enableLater = []string{"systemctl", "--user", "enable", unitName}
	disable     = []string{"systemctl", "--user", "disable", "--now", unitName}
)

// unit is the systemd user unit that keeps `qits session-daemon` running. One
// that is there is the person's, and is never replaced.
type unit struct {
	env  platform.Env
	path string
}

func home(env platform.Env) string { return cmp.Or(env["HOME"], private.Nowhere) }

func configHome(env platform.Env) string { return filepath.Dir(session.StoreOf(env).Dir) }

func unitOf(env platform.Env) unit {
	return unit{env, filepath.Join(configHome(env), "systemd", "user", unitName+".service")}
}

// exists: something is there, a link to nothing too.
func (u unit) exists() bool {
	_, err := os.Lstat(u.path)
	return err == nil
}

// systemd says whether a user manager answers.
func (u unit) systemd(ctx context.Context) bool {
	ran, err := program.Run(ctx, program.Command{Args: probe, Env: u.env})
	return err == nil && ran.OK()
}

// text is the unit for the executable; "" is the path that install.sh uses.
func (u unit) text(executable string) string {
	word := "%h/.local/bin/qits"
	if executable != "" { // systemd expands % and $
		word = unitWord(strings.NewReplacer("%", "%%", "$", "$$").Replace(executable))
	}
	config := ""
	if at := configHome(u.env); at != filepath.Join(home(u.env), ".config") {
		// The daemon finds the session with it, and a user manager does not
		// have the shell's.
		config = "Environment=" + unitWord("XDG_CONFIG_HOME="+strings.ReplaceAll(at, "%", "%%")) + "\n"
	}
	return "[Unit]\nDescription=Keep the qits session fresh\n\n[Service]\nExecStart=" + word + " session-daemon\n" +
		config + "Restart=on-failure\nRestartSec=30\n\n[Install]\nWantedBy=default.target\n"
}

func unitWord(word string) string {
	if !strings.ContainsAny(word, " \t\n\r\v\f\"'\\") {
		return word
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(word) + `"`
}

// starts are the commands after the unit is written. Beside a daemon that runs
// a second one would only end again and again.
func starts(running bool) [][]string {
	if running {
		return [][]string{reload, enableLater}
	}
	return [][]string{reload, enable}
}

func (u unit) install(ctx context.Context, text string, running bool) error {
	err := private.Allowed(u.path)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(u.path), 0o777)
	}
	if err == nil {
		var file *os.File
		// O_EXCL: one written since the look is not replaced either.
		if file, err = os.OpenFile(u.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err == nil {
			_, err = file.WriteString(text)
			if err == nil {
				err = file.Chmod(0o644)
			}
			if closed := file.Close(); err == nil {
				err = closed
			}
		}
	}
	if err != nil {
		return failure.Failedf("Cannot write %s: %v", u.path, err)
	}
	for _, args := range starts(running) {
		ran, err := program.Run(ctx, program.Command{Args: args, Env: u.env})
		if err != nil {
			return failure.Failedf("Cannot run `%s`: %v", program.Line(args...), err)
		}
		if !ran.OK() {
			return failure.Failedf("`%s` failed %s", program.Line(args...), exitOf(ran))
		}
	}
	return nil
}

func exitOf(ran program.Result) string {
	text := fmt.Sprintf("(exit code %d)", ran.Exit)
	if said := ran.Said(); said != "" {
		text += ": " + said
	}
	return text
}

// advice is how to get a daemon to run here.
func (u unit) advice(systemd bool) string {
	switch {
	case u.exists():
		return "Start it: `" + program.Line(enable...) + "`."
	case systemd:
		return "Install it as a systemd user service: `qits registry-login --configure --install-daemon`."
	}
	return "There is no systemd user manager here, so start it by hand: `qits session-daemon &` (or `nohup qits session-daemon >> ~/.local/state/qits-session-daemon.log 2>&1 &`), and again after every reboot."
}

// DaemonPlan is what StopDaemon would do, or "".
func DaemonPlan(env platform.Env) string {
	switch {
	case unitOf(env).exists():
		return "stop and disable the " + unitName + " user service (`" + program.Line(disable...) + "`)"
	case session.StoreOf(env).DaemonRuns():
		return "say that the qits session-daemon started by hand still runs"
	}
	return ""
}

// StopDaemon stops the user service; its file stays. A daemon that was started
// by hand is only named: without a session it waits and changes nothing. ok is
// false when it could not be stopped.
func StopDaemon(ctx context.Context, env platform.Env) (said string, ok bool) {
	u := unitOf(env)
	if u.exists() {
		line := program.Line(disable...)
		ran, err := program.Run(ctx, program.Command{Args: disable, Env: env})
		switch {
		case err != nil:
			return "warning: cannot run `" + line + "`: " + err.Error() + "; run it yourself", false
		case !ran.OK():
			return "warning: `" + line + "` failed " + exitOf(ran) + "; run it yourself", false
		}
		return "stopped and disabled the " + unitName + " user service (" + u.path + " stays; delete it if you like)", true
	}
	if session.StoreOf(env).DaemonRuns() {
		return "a qits session-daemon started by hand still runs: stop it (with no session it only waits)", true
	}
	return "", true
}
