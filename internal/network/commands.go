// Package network brings this workstation onto the platform's private network,
// and off the platform: `qits network-access` and `offboarding`.
// A companion in Docker holds the WireGuard tunnel, with a proxy in front.
package network

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	onThisMachine = "it runs Docker on your machine"
	noDocker      = "Docker is missing or not running."
	notJoined     = "Used wrongly, not signed in, or not on a workstation (with --dry-run: inside the platform)."
)

// Groups are the texts of the groups.
var Groups = map[string]index.Group{
	"network-access": {
		Summary: "Reaches the platform's private apps from this workstation: `up` runs the network-access companion in Docker, a WireGuard tunnel to the platform's gateway with a proxy on 127.0.0.1:47813, and from then on every qits command, and a browser too, dials the platform's hosts through it.",
		Notes: []string{
			"The companion's state is the Docker volume qits-network-access-companion (its private key never leaves it) and $XDG_CONFIG_HOME/qits/access.json (the peer and the proxy).",
			"A browser reaches the same tunnel when its proxy auto-config URL is http://127.0.0.1:47813/proxy.pac; `qits network-access browser` sets that up on Windows (from WSL) and Linux.",
			"up, down and status are workstation commands, signed in as a person: with QITS_TOKEN or inside the platform they refuse. `up --dry-run` and `down --dry-run` also run with QITS_TOKEN: they only print the docker commands.",
			"QITS_NETWORK_ACCESS_PROXY=<url> names the companion's address instead of access.json's, and QITS_NETWORK_ACCESS_PROXY=off sends every call direct. A workspace container on a machine that needs the companion is told it the same way.",
			"Only https calls to hosts under the platform's domain go through the companion. When it does not answer, calls go direct with one warning.",
			"Git follows for the git host only, when `qits git-login --configure` set Git up for it; `qits session-daemon` and `qits git-credential` keep that line in step.",
		},
	},
}

// firstWay connects a computer that has no way to the platform yet, or no
// longer: `up` needs one itself. It has no step for the CLI (qits-5483).
const firstWay = "on a connected device, open Network access, Add device, Show a link, open the link in this computer's browser, and turn on the WireGuard config it gives"

var (
	nameOption = index.Arg{Key: "name", Options: []string{"--name"}, Type: "string", Label: "label", Description: "The device's name, a DNS label. Default: this machine's short host name."}
)

func dryRun(description string) index.Arg {
	return index.Arg{Key: "dry-run", Options: []string{"--dry-run"}, Type: "boolean", Description: description}
}

// Commands are those of this package.
var Commands = []handwritten.Command{
	{NoMCP: onThisMachine, Behaves: handwritten.Local, Run: up, Command: index.Command{
		Command: "network-access up",
		Summary: "Runs the network-access companion and sends this workstation's platform calls, and a browser's, through it.",
		Notes: []string{
			"It gets the image the platform names, makes the companion's key, registers it as a CLI connection of yours (once: a later `up` reuses it), hands it its tunnel and starts it, published on 127.0.0.1:47813 only. Running it again, or `status`, brings the companion onto the current config and image.",
			"The image: one already in Docker is used as it is; else, while a companion is running, this command fetches the image through it and hands it to `docker load`, since the Docker daemon itself never goes through the companion; else `docker pull`.",
			"Git follows for the git host, once `qits git-login --configure` set it up, and npm and Maven, once `qits registry-login --configure` set them up.",
			"A computer that is a node needs no companion, see `qits network-access down`. There `up` is the way back: it first switches the node's proxy off, which takes an admin and frees the port.",
			"--dry-run runs no docker, registers no device and writes no file. It needs no Docker, and runs with QITS_TOKEN too.",
			"Registering the device takes an admin or desk role; without one, stay on the WireGuard config of Add device. network-access is a private app: `up` reaches it through the companion already running, and makes all its calls before it replaces that companion. With none running: " + firstWay + ". Once `up` is done, that WireGuard connection may go.",
		},
		Examples: []string{"qits network-access up", "qits network-access up --name laptop", "qits network-access up --dry-run"},
		ExitCodes: []string{"The companion is up and healthy.", "The platform refused, docker failed, or the companion did not become healthy in 20 s.", notJoined,
			"Docker is missing or not running, or the registry refused the image: run `qits registry-login --configure`."},
		NoOutput: true, Args: []index.Arg{nameOption, dryRun("Run nothing and register nothing; print the docker commands `up` would run.")},
	}},
	{NoMCP: onThisMachine, Behaves: handwritten.Local, Run: down, Command: index.Command{
		Command: "network-access down",
		Summary: "Stops the network-access companion: platform calls go direct again, and so do Git, npm and Maven. The device and the companion's key stay, so the next `up` reuses them.",
		Notes: []string{
			"--revoke also revokes the device at the platform and deletes the key's volume and access.json. It takes an admin or desk role, and runs before the companion is removed.",
			"To leave the platform altogether, run `qits offboarding` instead: it does what --revoke does, then signs this machine out.",
			"On a computer that is a node, `down` moves it to the node's proxy: it checks that the node reaches the platform and tries a call and a `git ls-remote` without any proxy, switches the node's proxy on (an admin has to, by `qits nodes proxy`, when you are none), stops the companion, waits for the node's proxy at the same address, and tries both through it. When one of them fails, or you press Ctrl-C, it switches the node's proxy off and starts the companion again. When all is well the companion stays, stopped, as a way back that needs no platform; --revoke removes it. Browsers keep their setting; npm, Maven and Docker then go direct, by the node's routes. --dry-run does not ask about the node.",
			"It changes nothing and exits with 1 when it cannot ask whether this computer is a node, when the node's own way does not work, when an ad-hoc workspace runs that uses the companion, when a call without a proxy fails on a node, or when a `qits session-daemon` of another version runs there. --force goes on; where the node or its way is missing, it then only stops the companion and keeps it as the way back.",
			"--dry-run revokes nothing, runs no docker and deletes no file. It needs no Docker, and runs with QITS_TOKEN too.",
			"network-access is a private app: once the companion is down, a later `up` needs another way there: " + firstWay + ".",
			"When the Docker daemon's HTTPS proxy is still the companion, `down` says how to take it out: with the companion stopped, every pull would fail.",
		},
		Examples:  []string{"qits network-access down", "qits network-access down --revoke", "qits network-access down --revoke --dry-run"},
		ExitCodes: []string{"Done.", "It would leave something without a way to the platform (see --force), the platform refused the revoke, or docker or a file failed.", notJoined, noDocker},
		NoOutput:  true, Args: []index.Arg{
			{Key: "revoke", Options: []string{"--revoke"}, Type: "boolean", Description: "Also revoke the device and delete its key."},
			{Key: "force", Options: []string{"--force"}, Type: "boolean", Description: "Go on where it would refuse because something would lose its way to the platform."},
			dryRun("Revoke nothing and run nothing; print the docker commands `down` would run."),
		},
	}},
	{NoMCP: onThisMachine, Behaves: handwritten.Local, Run: showStatus, Command: index.Command{
		Command: "network-access status",
		Summary: "Shows the device from access.json, the companion container's state and its health check.",
		Notes: []string{
			"While the companion is healthy, it also asks network-access whether the companion is current: its config, its image, and the CLI that set it up. When one is not, it brings the companion current as `up` does, and says so first: the tunnel restarts for a few seconds. --no-refresh only reports.",
			"On a computer that uses the proxy of its node, it shows the node and the health of that proxy instead. When the companion was started again by hand, it brings the CLI, Git, npm and Maven back to it.",
			"It also marks the device as a CLI connection when it is not one yet, so the network-access page never asks you to download its config.",
		},
		Examples: []string{"qits network-access status", "qits network-access status --no-refresh"},
		ExitCodes: []string{"The companion is up, healthy and current (or was brought current).", "It is down, not set up, not healthy, or (with --no-refresh) not current.",
			"Used wrongly, or not on a workstation.", "It had to be brought current, and Docker is missing or not running."},
		NoOutput: true, Args: []index.Arg{{Key: "no-refresh", Options: []string{"--no-refresh"}, Type: "boolean", Description: "Only report whether the companion is current; never restart it."}},
	}},
	{NoMCP: onThisMachine, Behaves: handwritten.Local, Run: browser, Command: index.Command{
		Command: "network-access browser",
		Summary: "Connects your browser to the platform by setting the system proxy auto-config URL to the companion's PAC address.",
		Notes: []string{
			"Automatically detects macOS, Windows from WSL, Linux GNOME, Linux KDE Plasma, or unsupported/headless Linux.",
			"On Windows from WSL, sets HKCU AutoConfigURL via PowerShell and notifies running browsers (InternetSetOption 39 and 37). On GNOME it uses gsettings; on KDE Plasma it uses kreadconfig/kwriteconfig.",
			"Before setting, it checks that the proxy answers healthy. If a different auto-config URL is already set, it asks on the terminal or requires --yes.",
			"On macOS (tracked in qits-i-46) and unsupported Linux desktops, it prints the PAC URL and manual configuration steps.",
		},
		Examples: []string{"qits network-access browser", "qits network-access browser --status", "qits network-access browser --remove"},
		ExitCodes: []string{
			"The proxy auto-config URL is set (or already set), removed, or (with --status) active and pointing at qits.",
			"The proxy is unreachable, the system is unsupported, configuring failed, or (with --status) not set to qits.",
			"Used wrongly, not on a workstation, or another auto-config URL is set without a terminal and without --yes.",
		},
		NoOutput: true,
		Args: []index.Arg{
			{Key: "status", Options: []string{"--status"}, Type: "boolean", Description: "Report the detected system and current proxy auto-config URL without changing anything."},
			{Key: "remove", Options: []string{"--remove"}, Type: "boolean", Description: "Remove the qits proxy auto-config URL."},
			{Key: "yes", Options: []string{"--yes"}, Type: "boolean", Description: "Confirm overwriting or removing a different existing auto-config URL without prompting."},
		},
	}},
	offboarding,
}

func up(ctx context.Context, call *handwritten.Call) error {
	m, env, dry := machineOf(call), call.Platform.Env, call.On("dry-run")
	if mode := env.Mode(); mode != platform.Workstation && !(dry && mode == platform.WorkspaceToken) {
		return failure.Usagef(elsewhere)
	}
	device, err := m.deviceName()
	if err != nil {
		return err
	}
	var d docker
	if !dry {
		if d, err = ready(ctx, env); err != nil {
			return err
		}
	}
	said, err := m.ask(ctx, http.MethodGet, "/companion", nil)
	if at := m.proxyAt(m.quietly()); err != nil && !dry && nodeAt(ctx, at) {
		return failure.Failedf("%v\nIf `down` has left the companion here, this starts it: %s.", err, wayBack(ctx, at))
	}
	if err != nil {
		return err
	}
	c, err := companionOf(said)
	if err != nil {
		return err
	}
	if !dry {
		// The agent of a node wants the same port, and may take it later. One
		// that cannot be asked about does not stop anybody, unless it has it.
		at := m.proxyAt(m.quietly())
		n, err := m.node(ctx)
		if err != nil && nodeAt(ctx, at) {
			return failure.Failedf("The agent of this computer's node has the port of the companion, and the platform cannot be asked to switch its proxy off: %v\nIf `down` has left the companion here, this starts it: %s.", err, wayBack(ctx, at))
		}
		if err == nil && n != nil {
			if err := m.portFree(ctx, n, at); err != nil {
				return err
			}
			m.at = m.address()
			m.Platform = m.with("off") // the proxy that calls went through is gone
			if companionAt(ctx, at) {
				m.Platform = m.with(at)
			}
		}
		return m.connect(ctx, d, c, m.register(device))
	}
	through := m.address()
	if env.Mode() == platform.Workstation {
		if proxy := access.Quietly(m.dir).Proxy; proxy != "" {
			through = proxy
		}
	}
	m.Printf("dry run: nothing ran; up would run these docker commands, in order, and register the device %s between keygen and configure:\n", device)
	m.Printf("# if %[1]s is absent: fetch it through the companion at %[2]s and docker load it, else docker pull %[1]s\n", c, safetext.Line(through))
	for _, args := range [][]string{createVolume, c.keygen(), c.configure(), removeContainer, c.start(0)} {
		m.Println(line(args))
	}
	m.Println("up also passes -e QITS_COMPANION_LINK_MTU=<MTU of the host interface toward the gateway> to the run container")
	return nil
}

func down(ctx context.Context, call *handwritten.Call) error {
	m, env, dry, revoke := machineOf(call), call.Platform.Env, call.On("dry-run"), call.On("revoke")
	if mode := env.Mode(); mode != platform.Workstation && !(dry && mode == platform.WorkspaceToken) {
		return failure.Usagef(elsewhere)
	}
	if dry {
		if revoke {
			m.Printf("dry run: nothing ran; down --revoke would revoke the device access.json names, run these docker commands, in order, and delete access.json:\n%s\n%s\n", line(removeContainer), line(removeVolume))
		} else {
			m.Printf("dry run: nothing ran; down would run this docker command:\n%s\n", line(removeContainer))
		}
		return nil
	}
	state, err := m.state()
	if err != nil {
		return err
	}
	// Without the companion this machine may reach nothing, so a closed
	// terminal must not leave it stopped.
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) // nor an output that is gone
	d, noDocker := dockerOf(env)
	d.apart = true
	n, err := m.node(ctx)
	why := ""
	switch {
	case ctx.Err() != nil:
		return m.unchanged(ctx, "Interrupted.")
	case err != nil:
		why = "Could not ask whether this computer is a node of the platform, and so has another way there: " + safetext.Line(err.Error())
	case n != nil:
		if err := m.way(ctx, n); err != nil {
			why = "This computer is the node " + n.name + ", but its own way to the platform does not work yet: " + err.Error()
		}
	}
	if why != "" {
		if err := m.refuse(ctx, why); err != nil {
			return err
		}
	}
	if noDocker == nil {
		if using := m.workspaces(ctx, d); len(using) > 0 {
			if err := m.refuse(ctx, "Ad-hoc workspaces run that use the companion for all HTTPS: "+strings.Join(using, ", ")+". Without it Claude, Antigravity, Git, npm, Maven and curl in them stop. Stop each and restore it while the companion still runs: its new container goes without the companion if that works on this machine. If `restore` says that it goes through the companion again, containers need the companion here."); err != nil {
				return err
			}
		}
	}
	if n != nil && why == "" {
		return m.toNode(ctx, state, n, revoke, d, noDocker)
	}
	// Before the revoke: a machine that cannot remove its companion keeps its
	// peer.
	if noDocker != nil {
		return noDocker
	}
	if revoke && state != nil && state.PeerID != "" {
		if err := m.revoke(ctx, state.PeerID); err != nil {
			return err
		}
	}
	// Where --force went on, it may be the only way: it stays, stopped.
	kept := why != "" && !revoke
	if err := m.removeCompanion(ctx, d, state, revoke, kept); err != nil {
		return err
	}
	m.Println("the companion is stopped; platform calls go direct")
	if kept {
		m.Printf("it stays as the way back: %s\n", wayBack(ctx, m.proxyAt(state)))
	}
	m.gitFollows(ctx, "")
	m.registryFollows(ctx)
	m.remind(ctx, state)
	if !revoke && !kept {
		m.Println("a later `up` needs another way to network-access: " + firstWay)
	}
	return nil
}

// said ends a command with exit code 1 when stdout says why.
var said = &failure.Error{Exit: failure.Failed}

func showStatus(ctx context.Context, call *handwritten.Call) error {
	m, env := machineOf(call), call.Platform.Env
	if err := env.OnWorkstation(elsewhere); err != nil {
		return err
	}
	state, err := m.state()
	if err != nil {
		return err
	}
	if state == nil {
		m.Println("not set up: run `qits network-access up`")
		return said
	}
	if d, err := dockerOf(env); state.Node != "" && companionAt(ctx, state.Proxy) || state.Proxy == "" && err == nil && d.running(ctx) {
		if m.On("no-refresh") {
			m.Println("the companion runs, but the settings of this computer do not name it: run `qits network-access status`")
			return said
		}
		if err := m.again(ctx, state); err != nil {
			return err
		}
	}
	if state.Node != "" {
		return m.showNode(ctx, state)
	}
	running := "unknown (no docker on PATH)"
	if program.Find(env, "docker") != "" {
		d, err := dockerOf(env)
		if err != nil {
			return err
		}
		ran, err := d.try(ctx, dockerLimit, "", "inspect", "-f", "{{.State.Status}}", container)
		if err != nil {
			return err
		}
		if running = "absent"; ran.OK() {
			running = safetext.Line(strings.TrimSpace(ran.Out))
		}
	}
	m.Printf("peer       %s\ncompanion  %s\ncontainer  %s\n", answer.Dash(safetext.Line(state.PeerID)), safetext.Line(state.Image+":"+state.Version), running)
	if state.Proxy == "" {
		m.Printf("proxy      none: platform calls go direct (run `qits network-access up`)\n%s\n", browsers(m.address()))
		return said
	}
	m.Printf("proxy      %s\n%s\n", safetext.Line(state.Proxy), browsers(safetext.Line(state.Proxy)))
	health := access.Healthy(ctx, state.Proxy)
	if health.Status == 0 {
		m.Println("health     no answer")
	} else {
		m.Printf("health     HTTP %d %s\n", health.Status, safetext.Line(strings.TrimSpace(health.Body)))
	}
	if !health.OK() {
		return said
	}
	return m.current(ctx, state)
}

// current says whether the healthy companion is current, and brings it so
// unless --no-refresh.
func (m machine) current(ctx context.Context, state *access.State) error {
	named, err := m.ask(ctx, http.MethodGet, "/companion", nil)
	var c companion
	if err == nil {
		c, err = companionOf(named)
	}
	var peer *answer.Value
	if err == nil {
		peer, err = m.peer(ctx, state.PeerID)
	}
	if err != nil { // the tunnel itself is healthy
		m.Warn("warning: could not ask network-access whether the companion is current: %s", safetext.Line(err.Error()))
		return nil
	}
	var stale []string
	if peer == nil || peer.Text("status") != "ACTIVE" {
		stale = append(stale, "the peer is revoked or gone: a new one is registered")
	} else {
		peer = m.claimed(ctx, peer)
		who := map[string]string{"PLATFORM": "platform managed", "CLI": "a qits client (this CLI or the qits app)", "MANUAL": "managed by hand"}[management(peer)]
		if who == "" {
			who = safetext.Line(management(peer))
		}
		m.Println("managed    " + who)
		if peer.Text("configCurrent") == "false" {
			m.Println("config     not current")
			stale = append(stale, "the private network changed since the companion got its config")
		} else {
			m.Println("config     current")
		}
	}
	if c.image != state.Image || c.version != state.Version {
		stale = append(stale, "the platform names the companion "+c.String())
	}
	if m.Version != "unknown" && m.Version != state.CLI {
		by := "an older qits"
		if state.CLI != "" {
			by = "qits " + safetext.Line(state.CLI)
		}
		stale = append(stale, "the companion was set up by "+by+", this is qits "+m.Version)
	}
	if len(stale) == 0 {
		m.Println("the companion is current")
		return nil
	}
	for _, reason := range stale {
		m.Println("not current: " + reason)
	}
	if m.On("no-refresh") {
		m.Println("run `qits network-access status` or `qits network-access up` to bring it current")
		return said
	}
	m.Println("bringing the companion current, as `up` does: the tunnel restarts for a few seconds")
	d, err := ready(ctx, m.Platform.Env)
	if err != nil {
		return err
	}
	device := peer.Text("name")
	if !label.MatchString(device) {
		device = machineName()
	}
	return m.connect(ctx, d, c, m.register(device))
}
