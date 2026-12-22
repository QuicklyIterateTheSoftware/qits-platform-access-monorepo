// Package network brings this workstation onto the platform's private network,
// and off the platform: `qits network-access`, `onboarding` and `offboarding`.
// A companion in Docker holds the WireGuard tunnel, with a proxy in front.
package network

import (
	"context"
	"net/http"
	"slices"
	"strings"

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
			"A browser reaches the same tunnel when its proxy auto-config URL is http://127.0.0.1:47813/proxy.pac.",
			"up, down and status are workstation commands, signed in as a person: with QITS_TOKEN or inside the platform they refuse. `up --dry-run` and `down --dry-run` also run with QITS_TOKEN: they only print the docker commands.",
			"QITS_NETWORK_ACCESS_PROXY=<url> names the companion's address instead of access.json's, and QITS_NETWORK_ACCESS_PROXY=off sends every call direct. A workspace container on a machine that needs the companion is told it the same way.",
			"Only https calls to hosts under the platform's domain go through the companion. When it does not answer, calls go direct with one warning.",
			"Git follows for the git host only, when `qits git-login --configure` set Git up for it; `qits session-daemon` and `qits git-credential` keep that line in step.",
		},
	},
	"onboarding tokens": {Summary: "The one-time onboarding tokens: mint one, list them, revoke one that is still active."},
}

var (
	nameOption   = index.Arg{Key: "name", Options: []string{"--name"}, Type: "string", Label: "label", Description: "The device's name, a DNS label. Default: this machine's short host name."}
	peersOutput  = []string{"name", "tunnelIp", "ownerUserId", "status"}
	peerHeadings = []string{"NAME", "TUNNEL IP", "OWNER", "STATUS", "CONFIG", "ID"}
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
			"--dry-run runs no docker, registers no device and writes no file. It needs no Docker, and runs with QITS_TOKEN too.",
			"Registering the device takes qits:admin. network-access is a private app: `up` reaches it through the companion already running, and makes all its calls before it replaces that companion. With none running, see qits-network-access-service's README, \"Joining by hand\".",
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
			"--revoke also revokes the device at the platform and deletes the key's volume and access.json. It takes qits:admin, and runs before the companion is removed.",
			"To leave the platform altogether, run `qits offboarding` instead: it does what --revoke does, then signs this machine out.",
			"--dry-run revokes nothing, runs no docker and deletes no file. It needs no Docker, and runs with QITS_TOKEN too.",
			"network-access is a private app: once the companion is down, a later `up` needs a running tunnel, or see qits-network-access-service's README, \"Joining by hand\".",
			"When the Docker daemon's HTTPS proxy is still the companion, `down` says how to take it out: with the companion stopped, every pull would fail.",
		},
		Examples:  []string{"qits network-access down", "qits network-access down --revoke", "qits network-access down --revoke --dry-run"},
		ExitCodes: []string{"Done.", "The platform refused the revoke, or docker or a file failed.", notJoined, noDocker},
		NoOutput:  true, Args: []index.Arg{
			{Key: "revoke", Options: []string{"--revoke"}, Type: "boolean", Description: "Also revoke the device and delete its key."},
			dryRun("Revoke nothing and run nothing; print the docker commands `down` would run."),
		},
	}},
	{NoMCP: onThisMachine, Behaves: handwritten.Local, Run: showStatus, Command: index.Command{
		Command: "network-access status",
		Summary: "Shows the device from access.json, the companion container's state and its health check.",
		Notes: []string{
			"While the companion is healthy, it also asks network-access whether the companion is current: its config, its image, and the CLI that set it up. When one is not, it brings the companion current as `up` does, and says so first: the tunnel restarts for a few seconds. --no-refresh only reports.",
			"It also marks the device as a CLI connection when it is not one yet, so the network-access page never asks you to download its config.",
		},
		Examples: []string{"qits network-access status", "qits network-access status --no-refresh"},
		ExitCodes: []string{"The companion is up, healthy and current (or was brought current).", "It is down, not set up, not healthy, or (with --no-refresh) not current.",
			"Used wrongly, or not on a workstation.", "It had to be brought current, and Docker is missing or not running."},
		NoOutput: true, Args: []index.Arg{{Key: "no-refresh", Options: []string{"--no-refresh"}, Type: "boolean", Description: "Only report whether the companion is current; never restart it."}},
	}},
	{Reads: true, Run: peers, Command: index.Command{
		Command:  "network-access peers",
		Summary:  "Lists the network's peers you may see in three lists, by who keeps each one's config current: platform managed (joined nodes), qits clients (the qits CLI on that machine or the qits app) and managed by hand (a config a person downloaded).",
		Notes:    []string{"Only a peer managed by hand asks a person to download its config again.", "-o json prints the same three lists as {platform, cli, manual}."},
		Examples: []string{"qits network-access peers", "qits network-access peers -o json"},
	}},
	{Reads: true, Run: config, Command: index.Command{
		Command:  "network-access config",
		Summary:  "Prints a device peer's WireGuard config, for a device that joins without the companion. Put the device's own private key where it says <PRIVATE_KEY>: the service never holds it.",
		Examples: []string{"qits network-access config --peer 3f0c... > qits.conf", "qits network-access config --peer 3f0c... --app"},
		ExitCodes: []string{"Done.", "The platform refused (for example your roles or another person's device, HTTP 403, or no such peer, HTTP 404), or cannot be reached.",
			"Used wrongly (for example no --peer), not signed in, or the session ended."},
		NoOutput: true, Args: []index.Arg{
			{Key: "peer", Options: []string{"--peer"}, Type: "string", Required: true, Label: "peer", Completes: "network-access peers", Description: "The device peer: its id."},
			{Key: "app", Options: []string{"--app"}, Type: "boolean", Description: "The form for the WireGuard apps: plain DNS, no wg-quick hooks."},
		},
	}},
	onboarding, mint, tokens, offboarding,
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
	if err != nil {
		return err
	}
	c, err := companionOf(said)
	if err != nil {
		return err
	}
	if !dry {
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
	// Before the revoke: a machine that cannot remove its companion keeps its
	// peer.
	d, err := dockerOf(env)
	if err != nil {
		return err
	}
	if revoke && state != nil && state.PeerID != "" {
		if err := m.revoke(ctx, state.PeerID); err != nil {
			return err
		}
	}
	if err := m.removeCompanion(ctx, d, state, revoke); err != nil {
		return err
	}
	m.Println("the companion is stopped; platform calls go direct")
	m.gitFollows(ctx, "")
	m.registryFollows(ctx)
	m.remind(ctx, state)
	if !revoke {
		m.Println("a later `up` needs a running tunnel to reach network-access, or the by-hand path: see qits-network-access-service's README, \"Joining by hand\"")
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

func peers(ctx context.Context, call *handwritten.Call) error {
	m := machineOf(call)
	all, err := m.ask(ctx, http.MethodGet, "/peers", nil)
	if err != nil {
		return err
	}
	list := answer.Of(map[string]any{"all": all}).Items("all")
	lists := answer.Of(struct{}{})
	kinds := []struct{ management, key, heading string }{
		{"PLATFORM", "platform", "Platform managed (nodes; their runner keeps the config current)"},
		{"CLI", "cli", "qits clients (the qits CLI or the qits app keeps the config current)"},
		{"MANUAL", "manual", "Managed by hand (download the config again when it is not current)"},
	}
	for _, kind := range kinds {
		lists.Set(kind.key, answer.List(slices.DeleteFunc(slices.Clone(list), func(p *answer.Value) bool { return management(p) != kind.management })))
	}
	return m.Print(lists, func() {
		for i, kind := range kinds {
			if i > 0 {
				m.Println()
			}
			m.Println(kind.heading)
			var rows [][]string
			for _, p := range lists.Items(kind.key) {
				var row []string
				for _, field := range peersOutput {
					row = append(row, p.Cell(field))
				}
				rows = append(rows, append(row, configOf(p, kind.management), p.Cell("id")))
			}
			if len(rows) == 0 {
				m.Println("  none")
			} else {
				m.Table(peerHeadings, rows)
			}
		}
	})
}

// configOf says whether a peer's config is current, and who acts when not.
func configOf(peer *answer.Value, management string) string {
	switch {
	case peer.Text("status") != "" && peer.Text("status") != "ACTIVE":
		return "-"
	case peer.Text("configCurrent") != "false":
		return "current"
	case management == "PLATFORM":
		return "not current: its runner updates it"
	case management == "CLI":
		return "not current: the qits client on that machine updates it (the CLI at its next up or status)"
	}
	return "not current: download it again"
}
