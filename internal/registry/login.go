package registry

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/update"
)

const idpAnswer = 20 * time.Second

// goPrefix names what the platform's own Go modules start with, where their
// sources carry another domain than the platform's. The rule is that of the
// services (qits-4823).
const goPrefix = "QITS_GO_MODULE_PREFIX"

var goPrefixRule = regexp.MustCompile(`^qits(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?){2,}$`)

func fileOption(name, description string) index.Arg {
	return index.Arg{Key: name, Options: []string{"--" + name}, Type: "string", Label: "file", Description: description}
}

// Login is `qits registry-login`.
var Login = handwritten.Command{
	Command: index.Command{
		Command: "registry-login",
		Summary: "Gives npm, Maven, Go and Docker on this workstation a login for the platform's registries: the access token of `qits login`, in blocks that qits owns, and for Docker a credential helper that hands it the same token.",
		Notes: []string{
			"--configure sets it up: it asks the platform which npm registries there are, writes the blocks, and records the setup in $XDG_CONFIG_HOME/qits/registries.json. From then on `qits session-daemon` writes each new token into the blocks, and refreshes at least 5 minutes before expiry. Without --configure it writes the current token once into the recorded files.",
			"A one-off login: --npmrc, --maven-settings, --go-env, --netrc and --docker-config without --configure write the current token once into the files they name, and only those, and record nothing. Use this form for scratch files. --configure refuses a path inside a temporary directory, because the daemon would renew the scratch files instead of the real ones.",
			"The files: a block of ~/.npmrc, blocks of ~/.m2/settings.xml (the mirror `qits-maven-host` for the repository `qits-maven`, and servers for both ids), a block of the go env file (GOPROXY, GONOSUMDB, GOAUTH=netrc) and one of ~/.netrc. Only the blocks change. Each file is replaced in one step, with mode 0600; a symbolic link stays one.",
			"The platform's own Go modules start with qits.<domain>. On a platform whose sources carry another domain, run --configure with QITS_GO_MODULE_PREFIX set to the prefix in their go.mod files, such as qits.example.org: GONOSUMDB then names both.",
			"While $XDG_CONFIG_HOME/qits/access.json names the network-access companion's proxy, the blocks also send npm and Maven through it. A proxy setting of your own stays, with a warning that says which one wins. Go reads its proxy only from HTTPS_PROXY, so the command prints that setting.",
			"For Docker, --configure sets credHelpers[\"registry.qits.<domain>\"] to \"qits\" in ~/.docker/config.json and writes docker-credential-qits beside the qits binary. Docker runs it for each pull and push, so no token is stored for Docker. Docker's daemon never goes through the companion: --configure prints the setting for that and writes none of it.",
			"--dry-run prints a unified diff per file, or \"No changes\". Every secret shows as <token>, and lines outside the blocks show only when they change.",
			"--install-daemon leaves an existing unit file as it is. Without a systemd user manager it writes nothing and says how to start the daemon by hand.",
			"A workstation command: inside the platform, or with QITS_TOKEN, the container has its own registry setup.",
			"To stop: delete registries.json and the blocks, and the qits entry of the Docker config's credHelpers. `qits offboarding` does so.",
		},
		Examples: []string{
			"qits registry-login --configure --remove-stale --dry-run",
			"qits registry-login --configure --remove-stale",
			"qits registry-login",
			"qits registry-login --configure --install-daemon --dry-run",
			"qits registry-login --maven-settings /tmp/build/settings.xml --npmrc /tmp/build/npmrc",
		},
		ExitCodes: []string{"Done, or nothing to change.",
			"A file cannot be read or written, the session cannot be refreshed, or systemctl failed.",
			"Used wrongly, not signed in, not set up, or not on a workstation."},
		NoOutput: true,
		Args: []index.Arg{
			{Key: "configure", Options: []string{"--configure"}, Type: "boolean", Description: "Set up the blocks (again), with the registries the platform lists now."},
			{Key: "remove-stale", Options: []string{"--remove-stale"}, Type: "boolean", Description: "Also drop the old *.dev.localhost registries and duplicates of the blocks' entries, and with --configure the Docker config's auths logins for those and the platform's registry. Without it they stay, with a warning."},
			{Key: "dry-run", Options: []string{"--dry-run"}, Type: "boolean", Description: "Write nothing; print the changes as a redacted unified diff."},
			fileOption("npmrc", "The npm user config. Default with --configure: NPM_CONFIG_USERCONFIG, else ~/.npmrc. Without --configure: a one-off login into this file."),
			fileOption("maven-settings", "The Maven user settings. Default with --configure: ~/.m2/settings.xml. Without --configure: a one-off login into this file."),
			fileOption("go-env", "The go env file. Default with --configure: GOENV, else $XDG_CONFIG_HOME/go/env, else ~/.config/go/env. Without --configure: a one-off login into this file."),
			fileOption("netrc", "The netrc that go reads the token from. Default with --configure: NETRC, else ~/.netrc. Without --configure: a one-off login into this file."),
			fileOption("docker-config", "The Docker client config. Default with --configure: $DOCKER_CONFIG/config.json, else ~/.docker/config.json. Without --configure: a one-off login into this file."),
			{Key: "install-daemon", Options: []string{"--install-daemon"}, Type: "boolean", Description: "With --configure: install and start `qits session-daemon` as a systemd user service, unless its unit file exists."},
		},
	},
	NoMCP:   "it changes files on your machine",
	Behaves: handwritten.Local,
	Run:     login,
}

var fileOptions = []string{"npmrc", "maven-settings", "go-env", "netrc", "docker-config"}

func cannotUpdate(err error) error {
	return failure.Failedf("Cannot update the registry logins: %v", err)
}

// setup is one run of the command.
type setup struct {
	*handwritten.Call
	env       platform.Env
	configure bool
	oneOff    bool
	files     map[string]string // the path options given, absolute
	signedIn  *session.Session

	unit             unit
	running, systemd bool // a daemon runs; systemd could run one
}

func login(ctx context.Context, call *handwritten.Call) error {
	p := call.Platform
	if err := p.Env.OnWorkstation("qits registry-login is for a workstation. Inside the platform the container has its own registry setup."); err != nil {
		return err
	}
	s := setup{Call: call, env: p.Env, configure: call.On("configure"), files: map[string]string{}, unit: unitOf(p.Env)}
	for _, name := range fileOptions {
		if given := call.Text(name); given != "" {
			path, err := filepath.Abs(given)
			if err != nil {
				return cannotUpdate(err)
			}
			if in := inside(path, temporaryFolders(s.env)); s.configure && in != "" {
				return failure.Usagef("--configure records --%s %s for `qits session-daemon` to renew, and it is inside the temporary directory %s. For a one-off login into scratch files, drop --configure: the path options then write the token once and record nothing.", name, given, in)
			}
			s.files[name] = path
		}
	}
	s.oneOff = !s.configure && len(s.files) > 0
	if !s.configure && call.On("install-daemon") {
		return failure.Usagef("--install-daemon needs --configure.")
	}
	if err := private.Allowed(home(s.env)); err != nil && !s.oneOff {
		return cannotUpdate(err)
	}
	logins := Logins{p.Store().Dir}
	saved, err := logins.State()
	switch {
	case s.oneOff || s.configure: // an unreadable one is written anew
	case err != nil:
		return failure.Failedf("%v", err)
	case saved == nil:
		return failure.Usagef("Registry logins are not set up — run `qits registry-login --configure`.")
	}

	// npm and Maven should get a token with time to run. When it cannot be
	// refreshed now, one that is still good will do.
	store, http := p.Store(), p.HTTP(idpAnswer)
	store.RefreshIfDue(ctx, http, p.Time, Margin)
	if s.signedIn, err = store.Current(ctx, http, p.Time); err != nil {
		return err
	}
	s.running = store.DaemonRuns()
	if !s.oneOff && !s.unit.exists() && (call.On("install-daemon") || !s.running) {
		s.systemd = s.unit.systemd(ctx)
	}

	state := saved
	registryHost, executable := "", ""
	var docker, script *file
	if s.configure || s.oneOff {
		var artifacts string
		if state, artifacts, err = s.discover(ctx); err != nil {
			return err
		}
		if state.DockerConfig != "" {
			if registryHost, err = host(artifacts); err != nil {
				return failure.Usagef("Cannot tell the registry's host: %v", err)
			}
			// Read before any file is written: one that cannot be read
			// changes nothing.
			planned, err := dockerConfig(state.DockerConfig, registryHost, call.On("remove-stale"))
			if err != nil {
				return cannotUpdate(err)
			}
			docker = &planned
			if executable = update.Installed(); executable != "" {
				planned, err := shim(called(s.env, os.Args[0], executable))
				if err != nil {
					return cannotUpdate(err)
				}
				script = &planned
			} else {
				call.Warn("Warning: this is not the qits binary, so %s was not written. Docker needs it on PATH: run `qits registry-login --configure` with the installed qits binary, or run install.sh again.", shimName)
			}
		}
	}

	dryRun := call.On("dry-run")
	changes, err := logins.Apply(*state, s.signedIn.AccessToken, call.On("remove-stale"), dryRun)
	if err != nil {
		return cannotUpdate(err)
	}
	Warn(call, changes)
	if docker != nil {
		for _, warning := range docker.warnings {
			call.Warn("%s", warning)
		}
	}
	if dryRun {
		s.dryRun(changes, docker, script, executable)
		s.replaced("Would replace", saved, state)
		s.lasts(state)
		return nil
	}

	written := false
	if docker != nil && docker.changed() {
		if err := writeDocker(*docker); err != nil {
			return cannotUpdate(err)
		}
	}
	if script != nil {
		if written, err = writeShim(*script); err != nil {
			return cannotUpdate(err)
		}
	}
	if s.configure {
		if err := logins.save(*state); err != nil {
			return cannotUpdate(err)
		}
		s.replaced("Replaced", saved, state)
	}
	Report(call, changes)
	if docker != nil {
		report(call, docker.changed(), docker.path)
		for _, name := range docker.removed {
			call.Printf("Removed the stored login for %s from %s.\n", name, docker.path)
		}
	}
	if script != nil {
		report(call, written, script.path)
	}
	// Last: a unit that does not start leaves the files written.
	if call.On("install-daemon") {
		if text := s.unitToInstall(executable); text != "" {
			if err := s.unit.install(ctx, text, s.running); err != nil {
				return err
			}
			later := ""
			if s.running {
				later = "; it starts at the next login, since a qits session-daemon is running now"
			}
			call.Printf("Installed %s\nEnabled %s%s\n", s.unit.path, unitName, later)
			s.running = true
		}
	}
	s.summary(ctx, state, logins.proxy(), registryHost)
	return nil
}

// Report says which files changed.
func Report(call *handwritten.Call, changes []Change) {
	for _, change := range changes {
		report(call, change.Changed, change.Path)
	}
}

func report(call *handwritten.Call, changed bool, path string) {
	if changed {
		call.Println("Updated " + path)
	} else {
		call.Println("Up to date: " + path)
	}
}

// Warn prints the warnings, each once.
func Warn(call *handwritten.Call, changes []Change) {
	var said []string
	for _, change := range changes {
		for _, warning := range change.Warnings {
			if !slices.Contains(said, warning) {
				said = append(said, warning)
				call.Warn("%s", warning)
			}
		}
	}
}

// discover is the state for the files of this run, with the registries that
// the platform lists.
func (s *setup) discover(ctx context.Context) (state *State, artifacts string, err error) {
	p := s.Platform
	if artifacts, err = p.Base("registry"); err != nil {
		return nil, "", err
	}
	mirrorApp, mirror := "registry", artifacts
	if stated := s.env.Stated("QITS_MIRROR_URL"); stated != "" {
		mirrorApp, mirror = "mirror", stated
	}
	npm := append(s.npmRegistries(ctx, "registry", artifacts, "/artifacts/api/repositories", "npm-packages", "npm"),
		s.npmRegistries(ctx, mirrorApp, mirror, "/artifacts/api/mirror/repositories", "npm-proxy", "npmjs")...)
	state = &State{NpmRegistries: npm, MavenURL: artifacts + "/artifacts/maven/maven"}

	path := func(name, fallback string) string {
		if given := s.files[name]; given != "" || s.oneOff {
			return given
		}
		absolute, err := filepath.Abs(fallback)
		if err != nil {
			return fallback
		}
		return absolute
	}
	at := home(s.env)
	stated := func(names ...string) string {
		for _, name := range names {
			if value := strip(s.env[name]); value != "" {
				return value
			}
		}
		return ""
	}
	or := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	state.Npmrc = path("npmrc", or(stated("NPM_CONFIG_USERCONFIG", "npm_config_userconfig"), filepath.Join(at, ".npmrc")))
	state.MavenSettings = path("maven-settings", filepath.Join(at, ".m2", "settings.xml"))
	state.DockerConfig = path("docker-config", filepath.Join(or(stated("DOCKER_CONFIG"), filepath.Join(at, ".docker")), "config.json"))
	if s.oneOff && s.files["go-env"] == "" && s.files["netrc"] == "" {
		return state, artifacts, nil
	}
	if s.files["go-env"] == "" && stated("GOENV") == "off" {
		s.Warn("Warning: GOENV=off, so go reads no env file and Go was not set up. Pass --go-env to name one.")
		return state, artifacts, nil
	}
	prefix := strip(s.env[goPrefix])
	if prefix != "" && !goPrefixRule.MatchString(prefix) {
		return nil, "", failure.Usagef("%s '%s' is not a module prefix such as qits.example.org.", goPrefix, safetext.Line(prefix))
	}
	landing, _ := p.Landing()
	module, err := url.Parse(landing)
	own := ""
	if err == nil {
		own = module.Hostname()
	}
	if own == "" && prefix == "" {
		s.Warn("Warning: the platform's Go module prefix (qits.<domain>) cannot be told from the idp address %s, so Go was not set up. Set QITS_URL_LANDING to https://qits.<domain>.", s.signedIn.IdpURL)
		return state, artifacts, nil
	}
	state.GoEnv = path("go-env", or(stated("GOENV"), filepath.Join(configHome(s.env), "go", "env")))
	state.Netrc = path("netrc", or(stated("NETRC"), filepath.Join(at, ".netrc")))
	state.GoProxy = artifacts + "/artifacts/go/go," + mirror + "/artifacts/go/golang,off"
	// The platform's own domain stays beside another prefix, so no private
	// name leaves the platform.
	state.GoNoSumDB = strings.Join(slices.Compact(slices.DeleteFunc([]string{prefix, own}, isBlank)), ",")
	return state, artifacts, nil
}

// npmRegistries are the registries of the type that a listing has, as npm
// names them. When it cannot be read, it is the one every platform has.
func (s *setup) npmRegistries(ctx context.Context, app, base, path, kind, fallback string) []string {
	_, key, _ := strings.Cut(base, "://")
	key = "//" + strings.TrimRight(key, "/") + "/artifacts/npm/"
	listed, err := answer.Get(ctx, s.Platform, app, path)
	if err != nil || listed.At("repositories").Null() {
		why := ""
		if err != nil {
			why = " (" + err.Error() + ")"
		}
		s.Warn("Cannot read the registry list at %s%s%s; using the default registries.", base, path, why)
		return []string{key + fallback + "/"}
	}
	var keys []string
	for _, one := range listed.Items("repositories") {
		switch name := one.Text("name"); {
		case one.Text("type") != kind:
		case !repositoryName.MatchString(name):
			s.Warn("Skipping the registry '%s': its name has characters that no registry's has.", safetext.Line(name))
		default:
			keys = append(keys, key+name+"/")
		}
	}
	return keys
}

func (s *setup) dryRun(changes []Change, docker, script *file, executable string) {
	out := ""
	for _, change := range changes {
		out += change.Diff
	}
	if docker != nil {
		out += dockerDiff(*docker)
	}
	if script != nil {
		out += diff(script.path, script.before, script.after, asItIs, allLines(script.after))
	}
	if s.On("install-daemon") {
		if text := s.unitToInstall(executable); text != "" {
			out += diff(s.unit.path, "", text, asItIs, allLines(text))
			for _, args := range starts(s.running) {
				out += "Would run: " + program.Line(args...) + "\n"
			}
		}
	}
	if out == "" {
		out = "No changes\n"
	}
	s.Printf("%s", out)
}

// unitToInstall is the text of the unit, or "" after it said why there is none.
func (s *setup) unitToInstall(executable string) string {
	switch {
	case s.unit.exists():
		s.Println(s.unit.path + " exists; left as it is")
	case !s.systemd:
		s.Warn("Warning: no systemd user manager answers `%s`, so %s was not written.", program.Line(probe...), s.unit.path)
	case executable == "":
		s.Warn("Warning: this is not the qits binary, so %s was not written. To install it yourself, write this there, with ExecStart naming the installed qits binary, then run `%s` and `%s`:\n\n%s",
			s.unit.path, program.Line(reload...), program.Line(enable...), s.unit.text(""))
	default:
		return s.unit.text(executable)
	}
	return ""
}

// replaced names each recorded file that --configure records differently now.
func (s *setup) replaced(word string, saved, now *State) {
	if !s.configure || saved == nil {
		return
	}
	for _, one := range [][3]string{{"npm user config", saved.Npmrc, now.Npmrc}, {"Maven settings", saved.MavenSettings, now.MavenSettings},
		{"go env file", saved.GoEnv, now.GoEnv}, {"netrc", saved.Netrc, now.Netrc}, {"Docker config", saved.DockerConfig, now.DockerConfig}} {
		if one[1] != "" && one[2] != "" && one[1] != one[2] {
			s.Printf("%s the recorded %s %s with %s.\n", word, one[0], one[1], one[2])
		}
	}
}

// lasts says how long the token in the files is good, when nothing renews it.
func (s *setup) lasts(state *State) {
	until := session.Local(s.signedIn.AccessExpiresAt)
	if s.oneOff {
		files := slices.DeleteFunc([]string{state.Npmrc, state.MavenSettings, state.Netrc}, func(path string) bool { return path == "" })
		token := ""
		if len(files) > 0 {
			token = " The token in " + strings.Join(files, " and ") + " stops working at " + until + "; run this again for a new one."
		}
		s.Println("One-off login: nothing recorded, and `qits session-daemon` does not renew it." + token)
		return
	}
	if !s.running {
		inGo := ""
		if state.Go() {
			inGo = " and the Go token in " + state.Netrc
		}
		s.Warn("Warning: no qits session-daemon is running, so the npm and Maven token in %s and %s%s stops working at %s. %s",
			state.Npmrc, state.MavenSettings, inGo, until, s.unit.advice(s.systemd))
	}
}

func (s *setup) summary(ctx context.Context, state *State, proxy, registryHost string) {
	if state.Npmrc != "" {
		s.Println("npm registries: " + strings.Join(state.NpmRegistries, ", "))
	}
	if state.MavenSettings != "" {
		s.Println("Maven: " + state.MavenURL)
	}
	hasGo := state.GoProxy != "" && (state.GoEnv != "" || state.Netrc != "")
	if hasGo {
		token := ""
		if state.Netrc != "" {
			token = "; the token for go in " + state.Netrc
		}
		s.Printf("Go: GOPROXY=%s, GONOSUMDB=%s%s\n", state.GoProxy, state.GoNoSumDB, token)
	}
	if proxy == "" {
		s.Println("Proxy: none (no network-access companion)")
	} else {
		s.Println("Proxy: " + proxy + " (the network-access companion)")
		if hasGo {
			s.Printf("Go reads no proxy from a file. While the companion runs, run go with HTTPS_PROXY=%s and NO_PROXY=%s.\n", proxy, npmNoProxy)
		}
	}
	if registryHost != "" {
		s.Println("Docker: " + registryHost + " via " + shimName)
		if proxy != "" {
			for _, line := range daemonAdvice(ctx, s.env, proxy) {
				s.Println(line)
			}
		}
	}
	s.lasts(state)
	if s.oneOff {
		return
	}
	renewed := ""
	if s.running {
		renewed = " `qits session-daemon` is running and renews it."
	}
	s.Printf("The token is good until %s.%s\n", session.Local(s.signedIn.AccessExpiresAt), renewed)
}

func temporaryFolders(env platform.Env) []string {
	var out []string
	for _, dir := range []string{strip(env["TMPDIR"]), "/tmp", "/var/tmp"} {
		if filepath.IsAbs(dir) && !slices.Contains(out, filepath.Clean(dir)) {
			out = append(out, filepath.Clean(dir))
		}
	}
	return out
}

// inside is the folder the file is in, with links followed on both sides, or "".
func inside(path string, folders []string) string {
	below := func(path, folder string) bool {
		return path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, "/")+"/")
	}
	for _, folder := range folders {
		for _, a := range []string{path, real(path)} {
			for _, b := range []string{folder, real(folder)} {
				if below(a, b) {
					return folder
				}
			}
		}
	}
	return ""
}

// real is the path with the links of the part that exists resolved.
func real(path string) string {
	existing, rest := path, ""
	for {
		if _, err := os.Stat(existing); err == nil {
			if resolved, err := filepath.EvalSymlinks(existing); err == nil {
				return filepath.Join(resolved, rest)
			}
			return path
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return path
		}
		existing, rest = parent, filepath.Join(filepath.Base(existing), rest)
	}
}
