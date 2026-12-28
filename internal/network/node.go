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

// status is that of the companion's container, or "".
func (d docker) status(ctx context.Context) string {
	ran, err := d.try(ctx, dockerLimit, "", "inspect", "-f", "{{.State.Status}}", container)
	if err != nil || !ran.OK() {
		return ""
	}
	return strings.TrimSpace(ran.Out)
}

func (d docker) running(ctx context.Context) bool { return d.path != "" && d.status(ctx) == "running" }

func (d docker) stopped(ctx context.Context) bool {
	if d.path == "" {
		return false
	}
	said := d.status(ctx)
	return said == "exited" || said == "created" || said == "dead"
}

// nodeAt says whether the agent of a node has the port, and companionAt whether
// something else answers there.
func nodeAt(ctx context.Context, address string) bool {
	_, ok := access.Healthy(ctx, address).Node()
	return ok
}

func companionAt(ctx context.Context, address string) bool {
	health := access.Healthy(ctx, address)
	_, node := health.Node()
	return health.Status != 0 && !node
}

// wayBack are the commands that start the companion again without any answer of
// the platform. The agent has the port while its proxy serves. `status` then
// writes down that it is the companion again.
func wayBack(ctx context.Context, address string) string {
	start := line(startContainer)
	if nodeAt(ctx, address) {
		start = "sudo systemctl stop nodes-agent; " + start + "; sudo systemctl start nodes-agent"
	}
	return "`" + start + "; qits network-access status`"
}

// toNode moves this machine from the companion to the proxy of its node, which
// it switches on right before the stop: otherwise the agent could take the port
// after a restart of the machine, with the companion's settings still in force.
// When it does not work, the companion runs again. Until it is stopped, nothing
// changes; then no signal ends this halfway.
func (m machine) toNode(ctx context.Context, state *access.State, n *node, revoke bool, d docker, noDocker error) error {
	address := m.proxyAt(state)
	// The file may say otherwise, after the way back by hand.
	runs := companionAt(ctx, address) || d.running(ctx)
	moved := state != nil && state.Node != "" && !runs
	if state != nil && !moved {
		before := *state
		before.Node = ""
		state = &before
	}
	stopped := d.stopped(ctx)
	if !moved {
		if err := m.mayMove(ctx); err != nil {
			return err
		}
		if noDocker != nil && state != nil && state.Image != "" {
			return noDocker
		}
		if stopped {
			m.Println("The companion was stopped already: an earlier `down` was interrupted, or somebody stopped it. Going on from there.")
		}
	}
	switched := false
	if !n.proxy {
		if err := m.proxy(ctx, n, "on"); err != nil {
			return m.unchanged(ctx, fmt.Sprintf("The proxy of the node could not be switched on: %v\nAn admin has to: `qits nodes proxy --node %s --state on`. Run this again right after it.", err, n.name))
		}
		switched = true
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
		return m.back(context.WithoutCancel(ctx), why, d, state, n, switched, address)
	}
	if ctx.Err() != nil {
		return back(ctx.Err())
	}
	if restore && !stopped {
		// To its end: a stop that goes on would end a companion that was started again.
		ran, err := d.try(context.WithoutCancel(ctx), dockerLimit, "", stopContainer...)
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
			m.Printf("the companion is stopped and stays as the way back: `qits network-access up`, or when the platform does not answer %s. `qits network-access down --revoke` removes it.\n", wayBack(ctx, address))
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
func (m machine) mayMove(ctx context.Context) error {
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
		return failure.Failedf("%s\nNothing was changed. The companion is stopped: an earlier `down` was interrupted, or somebody stopped it. This starts it again: %s.", why, wayBack(ctx, m.proxyAt(m.quietly())))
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
// the stop, so its proxy is switched off first where it was not on before, or
// has the port.
func (m machine) back(ctx context.Context, why error, d docker, state *access.State, n *node, switched bool, address string) error {
	var err error
	if state != nil {
		err = state.Write(m.dir)
	} else {
		err = access.Delete(m.dir)
	}
	if err != nil {
		m.Warn("warning: cannot put %s back: %v", access.Path(m.dir), err)
	}
	note, taken := "", nodeAt(ctx, address)
	off := fmt.Sprintf("`qits nodes proxy --node %s --state off`", n.name)
	if switched || taken {
		refused := m.proxy(ctx, n, "off")
		switch {
		case refused != nil && taken:
			return failure.Failedf("%v\nTHE COMPANION IS STOPPED. The node's proxy has its port, and could not be switched off (%v). This starts the companion again, without the platform: %s. Then, once the platform answers, an admin runs %s, or the agent takes the port after a restart of this computer.", why, refused, wayBack(ctx, address), off)
		case refused != nil:
			note = fmt.Sprintf(" The node's proxy is still on (%v): an admin has to run %s, or the agent takes the port after a restart of this computer.", refused, off)
		case !switched:
			note = " The node's proxy is off now; `down` switches it on again."
		}
	}
	for deadline := time.Now().Add(healthLimit); ; time.Sleep(healthPoll) {
		if !nodeAt(ctx, address) {
			if _, err = d.must(ctx, "", startContainer...); err == nil {
				break
			}
		}
		if (!switched && !taken) || time.Now().After(deadline) {
			return failure.Failedf("%v\nTHE COMPANION IS STOPPED and could not be started again (%v). This starts it: %s.%s", why, err, wayBack(ctx, address), note)
		}
	}
	if !m.awaitHealthy(ctx, address) {
		return failure.Failedf("%v\nThe companion is started again, but it is not healthy yet: see `qits network-access status`.%s", why, note)
	}
	return failure.Failedf("%v\nThe companion runs again, as before.%s", why, note)
}

// proxy switches that of the node "on" or "off".
func (m machine) proxy(ctx context.Context, n *node, to string) (err error) {
	for _, p := range []*platform.Platform{m.Platform, m.with("off")} {
		limited, cancel := context.WithTimeout(ctx, nodesLimit)
		_, err = answer.Call(limited, p, platform.Request{App: platform.Nodes, Method: http.MethodPut, Path: answer.Path("/nodes/api/nodes/{}/proxy", n.id)}, map[string]string{"state": to})
		cancel()
		if err == nil {
			break
		}
	}
	return err
}

// portFree takes the port from the agent for a companion that `up` starts.
func (m machine) portFree(ctx context.Context, n *node, address string) error {
	if n.proxy {
		if err := m.proxy(ctx, n, "off"); err != nil {
			return failure.Failedf("This computer is the node %[1]s, whose proxy takes the companion's port, and it could not be switched off (%[2]v). An admin has to: `qits nodes proxy --node %[1]s --state off`. If the platform does not answer and `down` has left the companion here, this starts it: %[3]s.", n.name, err, wayBack(ctx, address))
		}
		m.Printf("the proxy of the node %s is off now: the companion takes its place\n", n.name)
	}
	for deadline := time.Now().Add(healthLimit); nodeAt(ctx, address); time.Sleep(healthPoll) {
		if time.Now().After(deadline) {
			return failure.Failedf("The agent of the node still serves its proxy at %s: `sudo nodes-agent status` may say why.", address)
		}
	}
	return nil
}

// again writes down that the companion is the proxy, after somebody started it
// by hand, and brings npm, Maven and Git in step.
func (m machine) again(ctx context.Context, state *access.State) error {
	address := m.proxyAt(state)
	state.Node, state.Proxy = "", address
	if err := state.Write(m.dir); err != nil {
		return failure.Failedf("Cannot write %s: %v", access.Path(m.dir), err)
	}
	m.Println("the companion was started again: platform calls, Git, npm and Maven go through it")
	m.gitFollows(ctx, address)
	m.registryFollows(ctx)
	return nil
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
