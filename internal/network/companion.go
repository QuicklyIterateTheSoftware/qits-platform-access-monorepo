package network

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/gitconfig"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/registry"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	companionEntrypoint = "/work/companion/qits-access-companion"
	companionUser       = "65532:65532"
	registryAnswer      = 30 * time.Second
)

// How long the companion may take to become healthy.
var (
	healthLimit = 20 * time.Second
	healthPoll  = 500 * time.Millisecond
)

var (
	word      = regexp.MustCompile(`^[A-Za-z0-9._:/@+][A-Za-z0-9._:/@+-]*$`)
	userForm  = regexp.MustCompile(`^[a-z0-9_][a-z0-9_-]*(:[a-z0-9_][a-z0-9_-]*)?$`)
	label     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	publicKey = regexp.MustCompile(`^[A-Za-z0-9+/]{43}=$`)
	noLogin   = regexp.MustCompile(`(?i)unauthorized|denied|authentication required|credentials required|\b401\b|no basic auth credentials`)
)

// companion is the image that runs, and how.
type companion struct{ image, version, entrypoint, user string }

func (c companion) String() string { return c.image + ":" + c.version }

// companionOf reads GET /companion. What it says goes on a docker command line,
// so nothing that could be read as an option passes.
func companionOf(said *answer.Value) (companion, error) {
	c := companion{}
	for _, field := range []struct {
		name string
		form *regexp.Regexp
		into *string
	}{{"image", word, &c.image}, {"version", word, &c.version}, {"entrypoint", word, &c.entrypoint}, {"user", userForm, &c.user}} {
		*field.into = strings.TrimSpace(said.Text(field.name))
		if !field.form.MatchString(*field.into) {
			return c, failure.Failedf("GET /network-access/api/companion answered no usable %s.", field.name)
		}
	}
	return c, nil
}

// run is a docker run of the companion in one of its modes.
func (c companion) run(mode string, options ...string) []string {
	return append(append([]string{"run"}, options...), "--user", c.user, "--entrypoint", c.entrypoint, "-v", volume+":/state", c.String(), mode)
}

func (c companion) keygen() []string    { return c.run("keygen", "--rm") }
func (c companion) configure() []string { return c.run("configure", "--rm", "-i") }

func (c companion) start(mtu int) []string {
	options := []string{"-d", "--name", container, "--restart", "unless-stopped", "-p", publish}
	if mtu > 0 {
		options = append(options, "-e", fmt.Sprintf("QITS_COMPANION_LINK_MTU=%d", mtu))
	}
	return c.run("run", options...)
}

var (
	createVolume    = []string{"volume", "create", volume}
	removeVolume    = []string{"volume", "rm", volume}
	removeContainer = []string{"rm", "-f", container}
	stopContainer   = []string{"stop", container}
	startContainer  = []string{"start", container}
)

// machine is this workstation in the private network.
type machine struct {
	*handwritten.Call
	dir string // of the session
	at  string // where the companion is to answer; "" is as the environment says
}

const elsewhere = "qits network-access is for a workstation: host containers reach the platform's services over the overlay."

func machineOf(call *handwritten.Call) machine {
	return machine{Call: call, dir: call.Platform.Store().Dir}
}

func (m machine) state() (*access.State, error) {
	state, err := access.Read(m.dir)
	if err != nil {
		return nil, failure.Failedf("%v", err)
	}
	return state, nil
}

func (m machine) signedIn() bool {
	read, err := m.Platform.Store().Read()
	return err == nil && read != nil
}

// address is where the companion answers on this machine.
func (m machine) address() string {
	if m.at != "" {
		return m.at
	}
	told := strings.TrimSpace(m.Platform.Env["QITS_NETWORK_ACCESS_PROXY"])
	if told == "" || strings.EqualFold(told, "off") {
		return access.DefaultProxy
	}
	return told
}

func browsers(address string) string {
	return "browsers: set the proxy auto-config URL to " + strings.TrimRight(strings.TrimSpace(address), "/") + "/proxy.pac"
}

// ask calls qits-network-access. It is a private app: when nothing answers, the
// message says how to join without it.
func (m machine) ask(ctx context.Context, method, template string, body any, values ...string) (*answer.Value, error) {
	said, err := answer.Call(ctx, m.Platform, platform.Request{App: "network-access", Method: method, Path: "/network-access/api" + answer.Path(template, values...)}, body)
	return said, unreached(err)
}

func unreached(err error) error {
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == 0 && strings.HasPrefix(refused.Message, "Cannot reach ") {
		return failure.Failedf("%s\nnetwork-access answers only through the private network; to join without it, see the network-access README \"Joining by hand\"", refused.Message)
	}
	return err
}

func status(err error) int {
	var refused *failure.Error
	if errors.As(err, &refused) {
		return refused.Status
	}
	return 0
}

// peer is the peer, or nil when there is none with that id.
func (m machine) peer(ctx context.Context, id string) (*answer.Value, error) {
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	peer, err := m.ask(ctx, http.MethodGet, "/peers/{}", nil, id)
	if status(err) == http.StatusNotFound {
		return nil, nil
	}
	return peer, err
}

// management is who keeps a peer's config current: PLATFORM, CLI or MANUAL. An
// older service does not say. CLIENT is a newer name of CLI.
func management(peer *answer.Value) string {
	switch said := peer.Text("management"); {
	case said == "CLIENT":
		return "CLI"
	case said != "":
		return said
	case peer.Text("kind") == "NODE":
		return "PLATFORM"
	}
	return "MANUAL"
}

// claimed is the peer, marked as one that a qits client keeps current. A
// refusal is a warning: the tunnel works either way.
func (m machine) claimed(ctx context.Context, peer *answer.Value) *answer.Value {
	if management(peer) == "CLI" {
		return peer
	}
	id := peer.Text("id")
	claimed, err := m.ask(ctx, http.MethodPost, "/peers/{}/claim", nil, id)
	if err != nil {
		m.Warn("warning: could not mark peer %s as a CLI connection: %s; the next run tries again", safetext.Line(id), safetext.Line(err.Error()))
		return peer
	}
	m.Printf("peer %s is now a CLI connection: this CLI keeps its config current\n", safetext.Line(id))
	return claimed
}

// enrolled is the peer of the companion's key.
type enrolled struct {
	id, name, ip string
	tunnel       *answer.Value // what the companion's configure takes
}

// register is the enrollment of `up`: the saved peer while it is active with
// this key, else a new one of the signed-in person.
func (m machine) register(device string) func(context.Context, string) (enrolled, error) {
	return func(ctx context.Context, key string) (enrolled, error) {
		state, err := m.state()
		if err != nil {
			return enrolled{}, err
		}
		var peer *answer.Value
		if state != nil {
			if peer, err = m.peer(ctx, state.PeerID); err != nil {
				return enrolled{}, err
			}
		}
		if peer != nil && peer.Text("status") == "ACTIVE" && peer.Text("publicKey") == key {
			peer = m.claimed(ctx, peer)
		} else {
			// CLI: each release of network-access knows this name.
			peer, err = m.ask(ctx, http.MethodPost, "/peers", struct {
				Name       string `json:"name"`
				PublicKey  string `json:"publicKey"`
				Management string `json:"management"`
			}{device, key, "CLI"})
			if status(err) == http.StatusConflict {
				page, _ := m.Platform.Base("network-access")
				return enrolled{}, failure.Failedf("%v\nThis companion's key, or the name %s, is already an active device. Revoke that device at %s/, or pass another --name.", err, device, page)
			}
			if err != nil {
				return enrolled{}, err
			}
		}
		id := peer.Text("id")
		if id == "" {
			return enrolled{}, failure.Failedf("The network-access service answered a peer with no id.")
		}
		tunnel, err := m.ask(ctx, http.MethodGet, "/peers/{}/tunnel", nil, id)
		return enrolled{id, cmp.Or(peer.Text("name"), device), cmp.Or(tunnel.Text("tunnelIp"), peer.Text("tunnelIp")), tunnel}, err
	}
}

// connect gets the image, makes the key, enrolls it, and starts the companion
// with its tunnel. `up`, `status` and `onboarding` share it.
func (m machine) connect(ctx context.Context, d docker, c companion, enroll func(context.Context, string) (enrolled, error)) error {
	// Before any call that replaces the companion: the image may come through
	// it.
	if err := m.obtain(ctx, d, c); err != nil {
		return err
	}
	if _, err := d.must(ctx, "", createVolume...); err != nil {
		return err
	}
	made, err := d.must(ctx, "", c.keygen()...)
	if err != nil {
		return err
	}
	printed := strings.Split(strings.TrimSpace(made.Out), "\n")
	key := strings.TrimSpace(printed[len(printed)-1])
	if !publicKey.MatchString(key) {
		return failure.Failedf("`%s` printed no public key.", line(c.keygen()))
	}
	peer, err := enroll(ctx, key)
	if err != nil {
		return err
	}
	mtu := m.linkMTU(peer.tunnel)
	tunnel, err := json.Marshal(peer.tunnel)
	if err != nil {
		return failure.Failedf("cannot write the tunnel answer")
	}
	if _, err := d.must(ctx, string(tunnel), c.configure()...); err != nil {
		return err
	}
	// All calls to network-access are made: they may have gone through the
	// companion that goes now. The first `up` has none.
	if _, err := d.try(ctx, dockerLimit, "", removeContainer...); err != nil {
		return err
	}
	if _, err := d.must(ctx, "", c.start(mtu)...); err != nil {
		return err
	}
	address := m.address()
	healthy := m.awaitHealthy(ctx, address)
	state := access.State{PeerID: peer.id, Image: c.image, Version: c.version, Domain: strings.TrimSpace(peer.tunnel.Text("edge.domain"))}
	if m.Version != "unknown" {
		state.CLI = m.Version
	}
	if healthy {
		state.Proxy = address
	}
	if err := state.Write(m.dir); err != nil {
		return failure.Failedf("Cannot write %s: %v", access.Path(m.dir), err)
	}
	m.Printf("peer %s (%s), tunnel IP %s\ncompanion %s on %s\n%s\n", safetext.Line(peer.id), safetext.Line(peer.name), safetext.Line(peer.ip), c, address, browsers(address))
	if !healthy {
		return failure.Failedf("The companion did not answer healthy within %d s; platform calls stay direct. `docker logs %s` says why.", int(healthLimit.Seconds()), container)
	}
	m.Println("platform calls now go through the companion")
	if m.signedIn() { // not yet, right after an onboarding
		m.gitFollows(ctx, address)
		m.registryFollows(ctx)
	}
	return nil
}

func (m machine) awaitHealthy(ctx context.Context, address string) bool {
	for deadline := time.Now().Add(healthLimit); ; {
		if access.Healthy(ctx, address).OK() {
			return true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		time.Sleep(healthPoll)
	}
}

// obtain brings the image into Docker: it is there, or it comes through the
// companion that runs, or the daemon pulls it.
func (m machine) obtain(ctx context.Context, d docker, c companion) error {
	there, err := d.has(ctx, c.String())
	if err != nil || there {
		return err
	}
	host, _, _ := strings.Cut(c.image, "/")
	if via := m.Platform.Companion(host); via != "" {
		token, err := m.Platform.Bearer(ctx)
		if err != nil {
			return err
		}
		return d.fetch(ctx, m.Err, &source{client: m.Platform.HTTP(registryAnswer), base: &url.URL{Scheme: "https", Host: host}, via: via, image: c.String(), token: token})
	}
	pull := []string{"pull", c.String()}
	pulled, err := d.try(ctx, pullLimit, "", pull...)
	switch {
	case err != nil || pulled.OK():
		return err
	case noLogin.MatchString(pulled.Said()):
		return &failure.Error{Exit: notReady, Message: "The registry refused to pull " + c.String() + ": run `qits registry-login --configure` so Docker gets its login from your qits session, then run `qits network-access up` again."}
	}
	return failure.Failedf("%v\nNo network-access companion is running to fetch the image through. Either start the old one (`docker start %s`) and run `qits network-access up` again, or load the image by hand as qits-network-access-service's README, \"Joining by hand\", says, e.g. `ssh <server> docker save %s | docker load`, then run `qits network-access up` again.",
		failed(pull, pulled), container, c)
}

// linkMTU is the MTU of the link to the gateway as this machine has it. Inside
// the container it cannot be seen: under WSL a VPN of Windows lowers it. 0 is
// unknown, and then the companion takes the gateway's.
func (m machine) linkMTU(tunnel *answer.Value) int {
	host, port := safetext.Line(tunnel.Text("edge.publicAddress")), tunnel.Int("edge.listenPort")
	unknown := func(why string) int {
		m.Warn("warning: could not measure the host link toward %s: %s; the companion uses the gateway's MTU", host, safetext.Line(why))
		return 0
	}
	if host == "" || port <= 0 {
		return unknown("the tunnel named no gateway address")
	}
	// This sends nothing: it asks the kernel for the route.
	socket, err := net.Dial("udp", net.JoinHostPort(host, fmt.Sprint(port)))
	if err != nil {
		return unknown(err.Error())
	}
	defer socket.Close()
	local := socket.LocalAddr().(*net.UDPAddr).IP
	links, _ := net.Interfaces()
	for _, link := range links {
		addresses, _ := link.Addrs()
		for _, address := range addresses {
			if in, ok := address.(*net.IPNet); ok && in.IP.Equal(local) {
				m.Printf("companion mtu: host link %s %d\n", safetext.Line(link.Name), link.MTU)
				return link.MTU
			}
		}
	}
	return unknown("no network interface answers to " + local.String())
}

// gitFollows sends Git's calls to the git host through the proxy; "" is direct
// again. It never fails the command.
func (m machine) gitFollows(ctx context.Context, proxy string) {
	host, err := m.Platform.GitHost()
	origin := ""
	if err == nil {
		origin, err = gitconfig.Origin(host)
	}
	if err != nil {
		m.Warn("warning: could not tell the git host to keep Git's proxy in step with the companion: %s", safetext.Line(err.Error()))
		return
	}
	said, err := gitconfig.Follow(ctx, m.Platform.Env, origin, proxy)
	if err != nil {
		m.Warn("%v", err)
	} else if said != "" {
		m.Println(said)
	}
}

// registryFollows writes the registry blocks again, for they name the companion
// while access.json does. It never fails the command.
func (m machine) registryFollows(ctx context.Context) {
	logins := registry.Logins{Dir: m.dir}
	state, err := logins.State()
	if err == nil && state == nil {
		return
	}
	var changes []registry.Change
	if err == nil {
		var token string
		if token, err = m.Platform.Bearer(ctx); err == nil {
			changes, err = logins.Apply(*state, token, false, false)
		}
	}
	if err != nil {
		m.Warn("warning: could not bring npm and Maven in step with the companion: %s; `qits registry-login` writes them again", safetext.Line(err.Error()))
		return
	}
	registry.Warn(m.Call, changes)
	registry.Report(m.Call, changes)
}

// revoke revokes the peer, through the companion that is about to go. One that
// is unknown is gone already.
func (m machine) revoke(ctx context.Context, id string) error {
	_, err := m.ask(ctx, http.MethodPost, "/peers/{}/revoke", nil, id)
	if status(err) == http.StatusNotFound {
		m.Printf("peer %s is gone already\n", safetext.Line(id))
		return nil
	}
	if err == nil {
		m.Printf("peer %s revoked\n", safetext.Line(id))
	}
	return err
}

// removeCompanion removes the container. With forget its key and access.json go
// too; without it the next `up` has the same peer. With stopped the container stays.
func (m machine) removeCompanion(ctx context.Context, d docker, state *access.State, forget, stopped bool) error {
	var err error
	if stopped {
		var ran program.Result
		if ran, err = d.try(ctx, dockerLimit, "", stopContainer...); err == nil && !ran.OK() && !absent(ran) {
			err = failed(stopContainer, ran)
		}
	} else {
		err = m.removeContainers(ctx, d, forget)
	}
	if err != nil {
		return err
	}
	if forget {
		err = access.Delete(m.dir)
	} else if state != nil {
		kept := *state
		kept.Proxy, kept.Node = "", ""
		err = kept.Write(m.dir)
	}
	if err != nil {
		return failure.Failedf("Cannot update %s: %v", access.Path(m.dir), err)
	}
	return nil
}

func absent(ran program.Result) bool {
	said := strings.ToLower(ran.Said())
	return strings.Contains(said, "no such container") || strings.Contains(said, "no such volume")
}

// removeContainers removes the container, and with key its volume.
func (m machine) removeContainers(ctx context.Context, d docker, key bool) error {
	remove := [][]string{removeContainer}
	if key {
		remove = append(remove, removeVolume)
	}
	for _, args := range remove {
		ran, err := d.try(ctx, dockerLimit, "", args...)
		if err != nil {
			return err
		}
		if !ran.OK() && !absent(ran) {
			return failed(args, ran)
		}
	}
	return nil
}

// remind says how to take the companion out of the Docker daemon's settings.
func (m machine) remind(ctx context.Context, state *access.State) {
	proxy := m.address()
	if state != nil && state.Proxy != "" {
		proxy = state.Proxy
	}
	if said := registry.DaemonReminder(ctx, m.Platform.Env, proxy, state != nil && state.Node != ""); said != "" {
		m.Println(said)
	}
}

// machineName is the short name of this machine as a DNS label.
func machineName() string {
	name, _ := os.Hostname()
	return labelOf(name)
}

var notInLabel = regexp.MustCompile(`[^a-z0-9]+`)

func labelOf(host string) string {
	short, _, _ := strings.Cut(strings.TrimSpace(host), ".")
	short = notInLabel.ReplaceAllLiteralString(strings.ToLower(short), "-")
	return cmp.Or(strings.Trim(short[:min(63, len(short))], "-"), "workstation")
}

// deviceName is --name, else the machine's.
func (m machine) deviceName() (string, error) {
	name := cmp.Or(m.Text("name"), machineName())
	if !label.MatchString(name) {
		return "", failure.Usagef("--name must be a DNS label: lower-case letters, digits and inner dashes, at most 63.")
	}
	return name, nil
}
