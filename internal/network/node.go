package network

import (
	"context"
	"encoding/json"
	"net"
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

// node finds the one that has an address of this machine; nil is none.
func (m machine) node(ctx context.Context) (*node, error) {
	here, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, nodesLimit)
	defer cancel()
	all, err := answer.Get(ctx, m.Platform, platform.Nodes, "/nodes/api/nodes")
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
	ctx, cancel := context.WithTimeout(ctx, nodesLimit)
	defer cancel()
	all, err := answer.Get(ctx, m.Platform, platform.Nodes, "/nodes/api/shares")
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

// toNode moves this machine from the companion to the proxy of its node. When
// that does not work, all is as it was.
func (m machine) toNode(ctx context.Context, state *access.State, n *node, revoke bool) error {
	address := m.address()
	if state != nil && state.Proxy != "" {
		address = state.Proxy
	}
	_, already := access.Healthy(ctx, address).Node()
	d, noDocker := dockerOf(m.Platform.Env)
	if !already {
		if err := m.way(ctx, n); err != nil {
			return failure.Failedf("The companion stays: this computer is the node %s, but its own way to the platform does not work yet: %v", n.name, err)
		}
		if noDocker != nil {
			return noDocker
		}
		m.workspaces()
		// Stopped and not removed: it is the way back.
		if ran, err := d.try(ctx, dockerLimit, "", stopContainer...); err != nil {
			return err
		} else if !ran.OK() && !absent(ran) {
			return failed(stopContainer, ran)
		}
	}
	back := func(why error) error {
		ctx := context.WithoutCancel(ctx) // also after Ctrl-C
		var err error
		if state != nil {
			err = state.Write(m.dir)
		} else {
			err = access.Delete(m.dir)
		}
		if already {
			return why
		}
		if ran, started := d.try(ctx, dockerLimit, "", startContainer...); started != nil {
			err = started
		} else if !ran.OK() {
			err = failed(startContainer, ran)
		}
		if err != nil {
			return failure.Failedf("%v\nThe companion could not be started again either (%v): run `%s`.", why, err, line(startContainer))
		}
		if !m.awaitHealthy(ctx, address) {
			return failure.Failedf("%v\nThe companion is started again, but it is not healthy yet: see `qits network-access status`.", why)
		}
		return failure.Failedf("%v\nThe companion runs again, as before.", why)
	}
	said, ok := m.awaitNode(ctx, address)
	if !ok {
		return back(failure.Failedf("The proxy of the node %s did not serve at %s within %d s. `qits nodes show --node %s` and, on this computer, `sudo nodes-agent status` say why.", n.name, address, int(healthLimit.Seconds()), n.name))
	}
	now := access.State{Proxy: address, Node: n.name, Domain: said.Domain}
	if state != nil { // the device stays known, so that --revoke can end it later
		now.PeerID, now.Image, now.Version, now.CLI = state.PeerID, state.Image, state.Version, state.CLI
		if state.Domain != "" {
			now.Domain = state.Domain
		}
	}
	if err := now.Write(m.dir); err != nil {
		return back(failure.Failedf("Cannot write %s: %v", access.Path(m.dir), err))
	}
	if err := m.tried(ctx, address); err != nil {
		return back(err)
	}

	m.Printf("this computer goes through its node %s at %s\n%s\n", n.name, address, browsers(address))
	m.gitFollows(ctx, address)
	m.registryFollows(ctx)
	m.remind(ctx, &now)
	if revoke && now.PeerID != "" {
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
	return m.removeContainers(ctx, d, revoke)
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

// tried makes a call, and a call of Git where qits has set Git up.
func (m machine) tried(ctx context.Context, address string) error {
	all, err := answer.Get(ctx, m.Platform, "githost", "/githost/api/repository-records")
	if err != nil {
		return failure.Failedf("A call through the node failed: %v", err)
	}
	m.Println("a call through the node works")
	host, err := m.Platform.GitHost()
	if err != nil {
		return err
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
		m.Println("Git was not tried: `qits git-login --configure` has not set it up here, or there is no repository")
		return nil
	}
	env := platform.Env{}
	for name, value := range m.Platform.Env {
		env[name] = value
	}
	env["GIT_TERMINAL_PROMPT"] = "0"
	ran, err := program.Run(ctx, program.Command{Args: []string{"git", "-c", "http." + origin + ".proxy=" + address, "ls-remote", "--", repository, "HEAD"}, Env: env, Limit: gitLimit})
	if err != nil {
		return failure.Failedf("`git ls-remote` through the node failed: %v", err)
	}
	if !ran.OK() {
		return failure.Failedf("`git ls-remote` through the node failed: %s", safetext.Line(ran.Said()))
	}
	m.Println("git ls-remote through the node works")
	return nil
}

// workspaces warns of ad-hoc workspaces that were told the companion's
// address: they keep it until they end.
func (m machine) workspaces() {
	state := m.Platform.Env["XDG_STATE_HOME"]
	if !filepath.IsAbs(state) {
		state = filepath.Join(m.Platform.Env["HOME"], ".local", "state")
	}
	files, _ := filepath.Glob(filepath.Join(state, "qits", "adhoc", "workspaces", "*.json"))
	for _, file := range files {
		var kept struct{ Companion, Ended string }
		if raw, err := os.ReadFile(file); err == nil && json.Unmarshal(raw, &kept) == nil && kept.Companion != "" && kept.Ended == "" {
			m.Warn("warning: the ad-hoc workspace %s was set up to use the companion. Without it, it goes direct; if it no longer reaches the platform, start it again.", safetext.Line(strings.TrimSuffix(filepath.Base(file), ".json")))
		}
	}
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
