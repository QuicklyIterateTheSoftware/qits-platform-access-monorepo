package network

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/gitconfig"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// A computer that is a node of the platform needs no companion: the node's
// agent serves the same proxy at the same address, once an admin has switched
// it on. While the companion has the port, the agent waits for it.

const (
	nodesLimit = 10 * time.Second // to ask about the nodes
	gitLimit   = 30 * time.Second
)

// node is this computer in the network of the nodes.
type node struct {
	id, name string
	proxy    bool // is switched on
}

// with is the platform with another proxy; "off" is none.
func (m machine) with(proxy string) *platform.Platform {
	env := maps.Clone(m.Platform.Env)
	env["QITS_NETWORK_ACCESS_PROXY"] = proxy
	return &platform.Platform{Env: env, Err: m.Platform.Err, AnswerLimit: m.Platform.AnswerLimit, Now: m.Platform.Now}
}

// either asks as every command does, and then without a proxy: the companion
// may run and lead nowhere.
func (m machine) either(ctx context.Context, path string) (all *answer.Value, err error) {
	for _, p := range []*platform.Platform{m.Platform, m.with("off")} {
		limited, cancel := context.WithTimeout(ctx, nodesLimit)
		all, err = answer.Get(limited, p, platform.Nodes, path)
		cancel()
		if err == nil {
			break
		}
	}
	return all, err
}

// node finds the one that has an address of this machine; nil is none.
func (m machine) node(ctx context.Context) (*node, error) {
	here, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	all, err := m.either(ctx, "/nodes/api/nodes")
	if err != nil {
		return nil, err
	}
	for _, one := range all.Elements() {
		at := net.ParseIP(one.Text("address"))
		if at != nil && slices.ContainsFunc(here, func(a net.Addr) bool { in, ok := a.(*net.IPNet); return ok && in.IP.Equal(at) }) {
			return &node{one.Text("id"), safetext.Line(one.Text("target")), one.True("proxy")}, nil
		}
	}
	return nil, nil
}

// way is nil when the node uses a shared network of the platform and that
// works.
func (m machine) way(ctx context.Context, n *node) error {
	all, err := m.either(ctx, "/nodes/api/shares")
	if err != nil {
		return err
	}
	why := "it uses no shared network"
	for _, share := range all.Items("shares") {
		for _, use := range share.Items("uses") {
			switch {
			case use.Text("node.id") != n.id:
			case use.Text("setting") != "on" || use.Text("state") != "on":
				why = "its use of " + share.Text("network") + " is not on yet"
			case use.Text("problem") != "":
				why = share.Text("network") + ": " + use.Text("problem")
			default:
				return nil
			}
		}
	}
	return failure.Failedf("%s", safetext.Line(why))
}

// proxyAt is where the companion, or the node's proxy, answers.
func (m machine) proxyAt(state *access.State) string {
	if state != nil && state.Proxy != "" {
		return state.Proxy
	}
	return m.address()
}

// stopped says whether the companion's container is there and does not run.
func (d docker) stopped(ctx context.Context) bool {
	ran, err := d.try(ctx, dockerLimit, "", "inspect", "-f", "{{.State.Status}}", container)
	said := strings.TrimSpace(ran.Out)
	return err == nil && ran.OK() && (said == "exited" || said == "created" || said == "dead")
}

// wayBack are the commands that start the companion again without any answer of
// the platform. The agent has the port while its proxy serves.
func wayBack(ctx context.Context, address string) string {
	if _, ok := access.Healthy(ctx, address).Node(); ok {
		return "`sudo systemctl stop nodes-agent; " + line(startContainer) + "; sudo systemctl start nodes-agent`"
	}
	return "`" + line(startContainer) + "`"
}

// toNode moves this machine from the companion to the proxy of its node. When
// that does not work, the companion runs again. Until it is stopped, nothing
// changes; then no signal ends this halfway.
func (m machine) toNode(ctx context.Context, state *access.State, n *node, revoke bool, d docker, noDocker error) error {
	address := m.proxyAt(state)
	moved := state != nil && state.Node != ""
	stopped := noDocker == nil && d.stopped(ctx)
	if !moved {
		if err := m.mayMove(ctx, n); err != nil {
			return err
		}
		if noDocker != nil && state != nil && state.Image != "" {
			return noDocker
		}
	}
	if stopped && !moved {
		m.Println("The companion was stopped already: an earlier `down` was interrupted, or somebody stopped it. Going on from there.")
	}
	// Whether the companion is to run again if this fails.
	restore := !moved && noDocker == nil
	back := func(why error) error {
		if ctx.Err() != nil {
			why = failure.Failedf("Interrupted.")
		}
		if !restore {
			return why
		}
		return m.back(context.WithoutCancel(ctx), why, state, n, address)
	}
	if restore && !stopped {
		ran, err := d.try(ctx, dockerLimit, "", stopContainer...)
		switch {
		case err != nil:
			return back(err)
		case absent(ran):
			restore = false
		case !ran.OK():
			return back(failed(stopContainer, ran))
		}
	}
	said, ok := m.awaitNode(ctx, address)
	if !ok {
		return back(failure.Failedf("The proxy of the node %s did not serve at %s within %d s. `qits nodes show --node %s` and, on this computer, `sudo nodes-agent status` say why.", n.name, address, int(healthLimit.Seconds()), n.name))
	}
	if err := m.tried(ctx, address); err != nil {
		return back(err)
	}
	if ctx.Err() != nil {
		return back(ctx.Err())
	}
	ctx = context.WithoutCancel(ctx) // it works: the rest is only written down
	now := access.State{Proxy: address, Node: n.name}
	if access.Trusted(address) {
		now.Domain = said.Domain
	}
	if state != nil { // the device stays known, so that --revoke can end it later
		now.PeerID, now.Image, now.Version, now.CLI = state.PeerID, state.Image, state.Version, state.CLI
		if state.Domain != "" {
			now.Domain = state.Domain
		}
	}
	if err := now.Write(m.dir); err != nil {
		return back(failure.Failedf("Cannot write %s: %v", access.Path(m.dir), err))
	}

	m.Printf("this computer goes through its node %s at %s\n%s\n", n.name, address, browsers(address))
	m.gitFollows(ctx, address)
	m.registryFollows(ctx)
	m.remind(ctx, &now)
	if !revoke {
		if restore {
			m.Printf("the companion is stopped and stays as the way back, also when the platform does not answer: %s. `qits network-access down --revoke` removes it.\n", wayBack(ctx, address))
		}
		return nil
	}
	if now.PeerID != "" {
		if err := m.revoke(ctx, now.PeerID); err != nil {
			return err
		}
		now.PeerID, now.Image, now.Version, now.CLI = "", "", "", ""
		if err := now.Write(m.dir); err != nil {
			return failure.Failedf("Cannot write %s: %v", access.Path(m.dir), err)
		}
	}
	if noDocker != nil {
		return nil
	}
	return m.removeContainers(ctx, d, true)
}

// mayMove tries the way of the node while the companion still runs.
func (m machine) mayMove(ctx context.Context, n *node) error {
	if err := m.way(ctx, n); err != nil {
		return m.unchanged(ctx, "This computer is the node "+n.name+", but its own way to the platform does not work yet: "+err.Error())
	}
	if pid := oldDaemon(m.Platform); pid != 0 {
		if err := m.refuse(ctx, fmt.Sprintf("A `qits session-daemon` of another version runs (process %d). It would send npm and Maven through the node's proxy, which takes only hosts of the platform. Restart it: `systemctl --user restart qits-session-daemon`, or end it and start it again where you started it.", pid)); err != nil {
			return err
		}
	}
	// npm, Maven, Docker and the containers have no other way afterwards.
	if err := m.tried(ctx, ""); err != nil {
		if ctx.Err() != nil {
			return m.unchanged(ctx, "Interrupted.")
		}
		return m.refuse(ctx, err.Error()+"\nnpm, Maven, Docker and ad-hoc workspaces go this way once the companion is gone. If only the names are missing, the router hides private addresses.")
	}
	return nil
}

// unchanged refuses, and says how things are.
func (m machine) unchanged(ctx context.Context, why string) error {
	ctx = context.WithoutCancel(ctx)
	if d, err := dockerOf(m.Platform.Env); err == nil && d.stopped(ctx) {
		return failure.Failedf("%s\nNothing was changed. The companion is stopped: an earlier `down` was interrupted, or somebody stopped it. %s starts it again.", why, wayBack(ctx, m.proxyAt(m.quietly())))
	}
	return failure.Failedf("%s\nNothing was changed: the companion stays.", why)
}

func (m machine) quietly() *access.State { state := access.Quietly(m.dir); return &state }

// refuse is unchanged, unless --force goes on.
func (m machine) refuse(ctx context.Context, why string) error {
	if m.On("force") {
		m.Warn("warning: %s\n--force goes on.", why)
		return nil
	}
	err := m.unchanged(ctx, why)
	return failure.Failedf("%v --force goes on anyway.", err)
}

// back starts the companion again. The agent takes the port within seconds of
// the stop, so its proxy may have to be switched off first.
func (m machine) back(ctx context.Context, why error, state *access.State, n *node, address string) error {
	var err error
	if state != nil {
		err = state.Write(m.dir)
	} else {
		err = access.Delete(m.dir)
	}
	if err != nil {
		m.Warn("warning: cannot put %s back: %v", access.Path(m.dir), err)
	}
	d, err := dockerOf(m.Platform.Env)
	if err != nil {
		return failure.Failedf("%v\n%v", why, err)
	}
	start := func() error {
		_, err := d.must(ctx, "", startContainer...)
		return err
	}
	off := ""
	if err = start(); err != nil {
		if _, taken := access.Healthy(ctx, address).Node(); taken {
			if refused := m.proxyOff(ctx, n); refused != nil {
				return failure.Failedf("%v\nTHE COMPANION IS STOPPED. The node's proxy has its port, and could not be switched off (%v). This starts it again, without the platform: %s. Then, once the platform answers: `qits nodes proxy --node %s --state off`.", why, refused, wayBack(ctx, address), n.name)
			}
			off = fmt.Sprintf(" The node's proxy is off now: `qits nodes proxy --node %s --state on` before the next try.", n.name)
			for deadline := time.Now().Add(healthLimit); err != nil && time.Now().Before(deadline); {
				time.Sleep(healthPoll)
				if _, taken := access.Healthy(ctx, address).Node(); !taken {
					err = start()
				}
			}
		}
	}
	if err != nil {
		return failure.Failedf("%v\nTHE COMPANION IS STOPPED and could not be started again (%v): %s starts it.%s", why, err, wayBack(ctx, address), off)
	}
	if !m.awaitHealthy(ctx, address) {
		return failure.Failedf("%v\nThe companion is started again, but it is not healthy yet: see `qits network-access status`.%s", why, off)
	}
	return failure.Failedf("%v\nThe companion runs again, as before.%s", why, off)
}

// proxyOff takes the port from the agent.
func (m machine) proxyOff(ctx context.Context, n *node) (err error) {
	for _, p := range []*platform.Platform{m.Platform, m.with("off")} {
		limited, cancel := context.WithTimeout(ctx, nodesLimit)
		_, err = answer.Call(limited, p, platform.Request{App: platform.Nodes, Method: http.MethodPut, Path: answer.Path("/nodes/api/nodes/{}/proxy", n.id)}, map[string]string{"state": "off"})
		cancel()
		if err == nil {
			break
		}
	}
	return err
}

// oldDaemon is the process of a session daemon that is not this program, or 0.
func oldDaemon(p *platform.Platform) int {
	pid, err := private.Holder(p.Store().DaemonLockPath())
	if err != nil || pid == 0 {
		return 0
	}
	its, failed := os.Stat(fmt.Sprintf("/proc/%d/exe", pid))
	mine, err := os.Stat("/proc/self/exe")
	if failed != nil || err != nil || !os.SameFile(its, mine) {
		return pid
	}
	return 0
}

// awaitNode waits until the agent has the port.
func (m machine) awaitNode(ctx context.Context, address string) (access.Node, bool) {
	for deadline := time.Now().Add(healthLimit); ; {
		health := access.Healthy(ctx, address)
		if said, ok := health.Node(); ok && health.OK() {
			return said, true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return access.Node{}, false
		}
		time.Sleep(healthPoll)
	}
}

// tried makes a call, and a call of Git where qits has set Git up: through the
// proxy at the address, or with "" without any.
func (m machine) tried(ctx context.Context, address string) error {
	p, how := m.with("off"), "without a proxy"
	if address != "" {
		p, how = m.with(address), "through the node's proxy"
	}
	all, err := answer.Get(ctx, p, "githost", "/githost/api/repository-records")
	if err != nil {
		return failure.Failedf("A call %s failed: %v", how, err)
	}
	host, err := p.GitHost()
	if err != nil {
		return err
	}
	base, err := p.Base("githost")
	if err != nil {
		return err
	}
	if at, err := url.Parse(base); address != "" && (err != nil || p.Companion(at.Hostname()) == "") {
		m.Println("a call works, but not through the node's proxy: the git host is not at the platform's own address")
	} else {
		m.Println("a call works " + how)
	}
	origin, err := gitconfig.Origin(host)
	if err != nil {
		return failure.Failedf("The git host %s is %v.", safetext.Line(host), err)
	}
	repository := ""
	for _, one := range all.Items("repositories") {
		if at := one.Text("cloneUrl"); strings.HasPrefix(at, origin+"/") {
			repository = at
			break
		}
	}
	if repository == "" || !gitconfig.Helped(ctx, m.Platform.Env, origin) {
		if address != "" { // once is enough
			m.Println("Git was not tried: `qits git-login --configure` has not set it up here, or there is no repository")
		}
		return nil
	}
	env := maps.Clone(m.Platform.Env)
	env["GIT_TERMINAL_PROMPT"] = "0"
	// An empty proxy is none, whatever the files and the environment say.
	ran, err := program.Run(ctx, program.Command{Args: []string{"git", "-c", "http." + origin + ".proxy=" + address, "ls-remote", "--", repository, "HEAD"}, Env: env, Limit: gitLimit})
	if err != nil {
		return failure.Failedf("`git ls-remote` %s failed: %v", how, err)
	}
	if !ran.OK() {
		return failure.Failedf("`git ls-remote` %s failed: %s", how, safetext.Line(ran.Said()))
	}
	m.Println("git ls-remote works " + how)
	return nil
}

// AdHoc begins the name of each ad-hoc workspace's container.
const AdHoc = "qits-adhoc-"

// workspaces are the ad-hoc workspaces that run and were told the companion's
// address. It is their proxy for every host, not only for the platform's.
func (m machine) workspaces(ctx context.Context, d docker) (names []string) {
	state := m.Platform.Env["XDG_STATE_HOME"]
	if !filepath.IsAbs(state) {
		state = filepath.Join(m.Platform.Env["HOME"], ".local", "state")
	}
	files, _ := filepath.Glob(filepath.Join(state, "qits", "adhoc", "workspaces", "*.json"))
	for _, file := range files {
		var kept struct{ Companion, Ended string }
		if raw, err := os.ReadFile(file); err != nil || json.Unmarshal(raw, &kept) != nil || kept.Companion == "" || kept.Ended != "" {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		ran, err := d.try(ctx, dockerLimit, "", "inspect", "-f", "{{.State.Running}}", AdHoc+name)
		if err != nil || ran.OK() && strings.TrimSpace(ran.Out) != "false" || !ran.OK() && !absent(ran) {
			names = append(names, safetext.Line(name))
		}
	}
	return names
}

// showNode is `status` on a computer that uses its node.
func (m machine) showNode(ctx context.Context, state *access.State) error {
	m.Printf("node       %s\nproxy      %s\n%s\n", safetext.Line(state.Node), safetext.Line(state.Proxy), browsers(safetext.Line(state.Proxy)))
	health := access.Healthy(ctx, state.Proxy)
	if health.Status == 0 {
		m.Println("health     no answer: is the proxy of the node still on? `sudo nodes-agent status` says so")
		return said
	}
	m.Printf("health     HTTP %d %s\n", health.Status, safetext.Line(strings.TrimSpace(health.Body)))
	if _, ok := health.Node(); !ok || !health.OK() {
		return said
	}
	return nil
}
