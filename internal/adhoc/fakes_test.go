package adhoc

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// box is a container of the fake Docker.
type box struct {
	body    map[string]any
	running bool
	exit    int
	oom     bool
	id      string // its name when empty
	stuck   bool   // a process in it outlives SIGKILL
	ip      string
	said    string // its output
}

// docker is a fake Docker on a socket of its own. A volume is a folder of
// files by their path in the container.
type docker struct {
	mu        sync.Mutex
	boxes     map[string]*box
	volumes   map[string]map[string][]byte
	images    map[string]bool
	pulls     []string // the images that were obtained for a replacement
	pull      error    // refuses each of them
	port      string   // of the daemon in each container
	probe     func(command []string) int
	refuse    map[string]string // the start of "METHOD path" to a message
	asked     []string
	execs     [][]string
	started   int
	ended     func()                       // a container stopped
	runs      []string                     // the command lines in each container
	came      int64                        // the bytes each container received
	loose     map[string][]byte            // files in no volume
	host      string                       // the file system of the machine that Docker runs on
	named     map[string]string            // the directory that a volume names
	volLabels map[string]map[string]string // the labels of each volume
	helped    []string                     // the helper containers that ran
	helpUser  map[string]string            // container name -> User
	helpMount map[string][]string          // container name -> mounted host device paths
	exits     []int                        // of the next fillings, which then do nothing
	real      bool                         // host has a mirror; else what runs as helper only succeeds
}

func newDocker(t *testing.T) (*docker, string) {
	t.Helper()
	d := &docker{boxes: map[string]*box{}, volumes: map[string]map[string][]byte{}, images: map[string]bool{testImage: true}, refuse: map[string]string{}, port: "1", loose: map[string][]byte{}, host: t.TempDir(), named: map[string]string{}, volLabels: map[string]map[string]string{}, helpUser: map[string]string{}, helpMount: map[string][]string{}}
	d.mirror()
	folder, err := os.MkdirTemp("", "adhoc") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	listener, err := net.Listen("unix", filepath.Join(folder, "s"))
	if err != nil {
		t.Fatal(err)
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: d}}
	server.Start()
	t.Cleanup(server.Close)
	return d, "unix://" + listener.Addr().String()
}

const mirrorBox, mirrorOf = "qits-system-runner-mirror-0a1b2c3d", "registry.test/qits/mirror:1"

// mirror runs a git mirror.
func (d *docker) mirror() {
	d.boxes[mirrorBox] = &box{running: true, body: map[string]any{"Image": mirrorOf, "HostConfig": map[string]any{"Mounts": []any{map[string]any{"Source": "state", "Target": mirrorData}}}}}
}

func idOf(name string, b *box) string { return cmp.Or(b.id, name) }

func mountsOf(b *box) (out []map[string]any) {
	host, _ := b.body["HostConfig"].(map[string]any)
	all, _ := host["Mounts"].([]any)
	for _, one := range all {
		out = append(out, one.(map[string]any))
	}
	return out
}

func isHelper(b *box) bool {
	host, _ := b.body["HostConfig"].(map[string]any)
	return host["NetworkMode"] == "none"
}

// help runs the command of a container that has directories of the machine,
// for real, on those of the test. It says what Docker does when one is missing.
func (d *docker) help(name string, b *box) string {
	if !d.real {
		if at := strings.TrimSuffix(name, "-look"); at != name && d.named[at+"-files"] == "" {
			return "failed to mount local volume: no such file or directory"
		}
		return ""
	}
	words := []string{}
	for _, word := range b.body["Entrypoint"].([]any) {
		words = append(words, word.(string))
	}
	var swap, devices []string
	for _, m := range mountsOf(b) {
		options, _ := m["VolumeOptions"].(map[string]any)
		driver, _ := options["DriverConfig"].(map[string]any)
		of, _ := driver["Options"].(map[string]any)
		device := of["device"].(string)
		devices = append(devices, device)
		path := d.host + device
		if _, err := os.Stat(path); err != nil {
			return "error while mounting volume '/v': failed to mount local volume: mount " + device + ":/v, flags: 0x1000: no such file or directory"
		}
		swap = append(swap, m["Target"].(string), path)
	}
	for i := range words {
		words[i] = strings.NewReplacer(swap...).Replace(words[i])
	}
	d.helped = append(d.helped, name)
	d.helpUser[name], _ = b.body["User"].(string)
	d.helpMount[name] = devices
	if strings.HasSuffix(name, "-fill") && len(d.exits) > 0 {
		b.exit, d.exits = d.exits[0], d.exits[1:]
		return ""
	}
	command := exec.Command(words[0], words[1:]...)
	said, _ := command.CombinedOutput()
	b.said, b.exit = string(said), command.ProcessState.ExitCode()
	return ""
}

// at is the volume a path is in, and its files.
func (d *docker) at(b *box, file string) map[string][]byte {
	host, _ := b.body["HostConfig"].(map[string]any)
	mounts, _ := host["Mounts"].([]any)
	for _, one := range mounts {
		m := one.(map[string]any)
		if strings.HasPrefix(file, m["Target"].(string)) {
			name := m["Source"].(string)
			if d.volumes[name] == nil {
				d.volumes[name] = map[string][]byte{}
			}
			return d.volumes[name]
		}
	}
	return d.loose
}

func (d *docker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked = append(d.asked, r.Method+" "+r.URL.Path)
	fail := func(status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
	}
	for start, message := range d.refuse {
		if strings.HasPrefix(r.Method+" "+r.URL.Path, start) {
			fail(500, message)
			return
		}
	}
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/version":
		answer(map[string]string{"Version": "1"})
		return
	case parts[0] == "images":
		if !d.images[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/images/"), "/json")] {
			fail(404, "no such image")
		}
		return
	case parts[0] == "volumes":
		if r.Method == http.MethodPost {
			var body struct {
				Name       string
				DriverOpts map[string]string
				Labels     map[string]string
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			d.volumes[body.Name], d.named[body.Name], d.volLabels[body.Name] = map[string][]byte{}, body.DriverOpts["device"], body.Labels
			answer(map[string]string{"Name": body.Name})
		} else if d.volumes[parts[1]] == nil {
			fail(404, "no such volume")
		} else if r.Method == http.MethodDelete {
			delete(d.volumes, parts[1])
			delete(d.named, parts[1])
			delete(d.volLabels, parts[1])
		} else if path := d.named[parts[1]]; path != "" {
			answer(map[string]any{"Name": parts[1], "Options": map[string]string{"device": path}, "Labels": d.volLabels[parts[1]]})
		} else {
			answer(map[string]any{"Name": parts[1], "Options": nil, "Labels": d.volLabels[parts[1]]})
		}
		return
	case r.URL.Path == "/containers/json":
		all := []any{}
		for name, b := range d.boxes {
			var mounts []any
			for _, m := range mountsOf(b) {
				mounts = append(mounts, map[string]any{"Destination": m["Target"]})
			}
			state := "exited"
			if b.running {
				state = "running"
			}
			labels, _ := b.body["Labels"].(map[string]any)
			all = append(all, map[string]any{"Id": idOf(name, b), "Names": []string{"/" + name}, "State": state, "Image": b.body["Image"], "Labels": labels, "Mounts": mounts})
		}
		answer(all)
		return
	case r.URL.Path == "/containers/create":
		name := r.URL.Query().Get("name")
		if d.boxes[name] != nil {
			fail(409, "the name is taken")
			return
		}
		b := &box{ip: "172.17.0.9"}
		_ = json.NewDecoder(r.Body).Decode(&b.body)
		d.boxes[name] = b
		if !isHelper(b) {
			d.at(b, workspaceFolder)
			d.at(b, claudeHome)
		}
		w.WriteHeader(201)
		answer(map[string]string{"Id": name})
		return
	case parts[0] == "exec" && parts[2] == "start":
		said := []byte("done")
		frame := binary.BigEndian.AppendUint32([]byte{1, 0, 0, 0}, uint32(len(said)))
		_, _ = w.Write(append(frame, said...))
		return
	case parts[0] == "exec":
		answer(map[string]int{"ExitCode": 0})
		return
	}
	b := d.boxes[parts[1]]
	for name, one := range d.boxes {
		if one.id != "" && one.id == parts[1] {
			b, parts[1] = one, name
		}
	}
	if b == nil {
		fail(404, "no such container")
		return
	}
	file := r.URL.Query().Get("path")
	switch verb := parts[len(parts)-1]; {
	case b.stuck && (r.Method == http.MethodDelete || verb == "stop"):
		fail(500, "cannot stop container: "+parts[1]+": tried to kill container, but did not receive an exit event")
	case r.Method == http.MethodDelete:
		delete(d.boxes, parts[1])
	case verb == "rename":
		delete(d.boxes, parts[1])
		d.boxes[r.URL.Query().Get("name")] = b
	case verb == "json":
		labels, _ := b.body["Labels"].(map[string]any)
		host, _ := b.body["HostConfig"].(map[string]any)
		size := func(name string) int64 { n, _ := host[name].(float64); return int64(n) }
		answer(map[string]any{"Id": idOf(parts[1], b), "State": map[string]any{"Running": b.running, "ExitCode": b.exit, "OOMKilled": b.oom}, "Config": map[string]any{"Image": b.body["Image"], "Labels": labels, "Env": b.body["Env"]}, "HostConfig": map[string]any{"Memory": size("Memory"), "MemorySwap": size("MemorySwap")},
			"NetworkSettings": map[string]any{"Networks": map[string]any{"bridge": map[string]string{"IPAddress": b.ip}},
				"Ports": map[string]any{daemonPort: []any{map[string]string{"HostIp": "127.0.0.1", "HostPort": d.port}}}}})
	case verb == "start" && isHelper(b):
		if refused := d.help(parts[1], b); refused != "" {
			fail(500, refused)
		}
	case verb == "logs":
		_, _ = w.Write(append(binary.BigEndian.AppendUint32([]byte{1, 0, 0, 0}, uint32(len(b.said))), b.said...))
	case verb == "start":
		b.running = true
		d.started++
		if strings.HasSuffix(parts[1], "-probe") {
			b.running = false
			var command []string
			for _, word := range b.body["Cmd"].([]any) {
				command = append(command, word.(string))
			}
			if d.probe != nil {
				b.exit = d.probe(command)
			}
		}
	case verb == "top":
		var all [][]string
		for i, command := range d.runs {
			all = append(all, []string{fmt.Sprint(i + 1), command})
		}
		answer(map[string]any{"Titles": []string{"PID", "COMMAND"}, "Processes": all})
	case verb == "stats":
		answer(map[string]any{"networks": map[string]any{"eth0": map[string]int64{"rx_bytes": d.came}}})
	case verb == "wait":
		answer(map[string]int{"StatusCode": b.exit})
	case verb == "stop":
		b.running = false
		if d.ended != nil {
			d.ended()
		}
	case verb == "update":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		for name, value := range body {
			b.body["HostConfig"].(map[string]any)[name] = value
		}
		answer(map[string]any{})
	case verb == "exec":
		var body struct{ Cmd []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		d.execs = append(d.execs, body.Cmd)
		if body.Cmd[0] == "mv" {
			files := d.at(b, body.Cmd[2])
			files[body.Cmd[3]] = files[body.Cmd[2]]
			delete(files, body.Cmd[2])
		}
		answer(map[string]string{"Id": "x"})
	case verb == "archive" && r.Method == http.MethodPut:
		unpack := tar.NewReader(r.Body)
		for {
			header, err := unpack.Next()
			if err != nil {
				break
			}
			if header.Typeflag == tar.TypeReg {
				raw, _ := io.ReadAll(unpack)
				name := path.Join(file, header.Name)
				d.at(b, name)[name] = raw
			}
		}
	case verb == "archive":
		raw, there := d.at(b, file)[file]
		if !there {
			fail(404, "no such file")
			return
		}
		w.Header().Set("X-Docker-Container-Path-Stat", base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "%d %.99s", len(raw), raw)))
		if r.Method == http.MethodHead {
			return
		}
		pack := tar.NewWriter(w)
		_ = pack.WriteHeader(&tar.Header{Name: path.Base(file), Mode: 0o600, Size: int64(len(raw))})
		_, _ = pack.Write(raw)
		_ = pack.Close()
	default:
		fail(501, "the fake does not know "+r.Method+" "+r.URL.Path)
	}
}

func (d *docker) do(f func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f()
}

func (d *docker) box(name string) *box {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.boxes[name]
}

func (d *docker) file(volume, name string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return string(d.volumes[volume][name])
}

const (
	testImage = "registry.test/qits/workspace:1"
	secret    = "made-up-secret"
	gitBase   = "https://githost.test/git"
)

// cloud is qits-workspaces and all else that the platform has,
// with one lease after the other.
type cloud struct {
	*httptest.Server
	config        string // the person's session of this platform: XDG_CONFIG_HOME
	mu            sync.Mutex
	leases        map[string]string // id to state
	lacks         int               // qits-workspaces refuses each call for a lease with this status and no code
	claimant      string
	removed       map[string]string           // the workspaces that their leader removed, by lease
	tells         func(w http.ResponseWriter) // answers the question for them in another way
	questions     int                         // how often that was asked
	agents        map[string]*placed
	commands      map[string]string // agent to command, once its harness runs
	runs          map[string]int    // how often it was started
	nameless      bool              // the service is of before qits-5470: a stop ends any run
	stops         []string          // the query of each stop that arrived
	reports       []string
	claims        int
	code          string // refuses each call for a lease with this code
	status        int
	down          bool
	problem       string
	spec          map[string]any
	calls         []string
	reading       atomic.Int32 // what the lists ask, without an answer yet
	silent        bool         // agents get no harness
	stopping      int          // so often the last container still stops
	leftover      bool         // removing an agent would lose work
	resolves      bool         // the platform can have an agent resolve that (qits-5852)
	assignee      any
	patched       []string
	requests      []any
	ended         map[string]any    // those that the list leaves out; nil is out of order
	alone         []string          // the ids that were read one by one
	events        []any             // the log
	live          string            // the stream, before it stays quiet
	items         map[string]string // to status, besides qits-1
	placed        []any             // the agents of the platform; nil is refused
	proxied       func(agent string, w http.ResponseWriter, r *http.Request)
	audioProxied  func(agent string, w http.ResponseWriter, r *http.Request)
	daemon        string                                                       // the version of the connected daemon, "" for none
	image         string                                                       // the version of a new lease
	refusal       int                                                          // the status that refuses each replacement, 0 for none
	why           string                                                       // its code
	unforced      bool                                                         // the service is of before qits-5151: it ignores force
	forced        int                                                          // how often it was asked with force
	replaced      int                                                          // how often it was asked to replace
	machine       string                                                       // the name of the target of the platform's workspaces
	before        bool                                                         // qits-workspaces is that of before qits-5065
	harnesses      []map[string]any                                             // served at /projects/api/agent-capabilities when non-empty
	quotas         []map[string]any                                             // served at /workspaces/api/quotas
	quotaHarnesses []map[string]any                                             // harnesses[] served at /workspaces/api/quotas
	onTargets      func(at *placed) (targets []map[string]any, status int, msg string) // overrides GET /workspaces/api/agents/{id}/transition/targets when set
	created        []string                                                     // harnesses requested on POST adhocPath
	agyEgressHeld        bool     // served at /egress/api/agy-credential
	claudeEgressHeld     bool     // served at /egress/api/claude-credential
	claudeEgressUnusable bool     // when true with claudeEgressHeld, serves held: true, usable: false
	claudeEgressScopes   []string // optional scopes; defaults to ["user:inference", "user:voice"] when held
	claudeEgressSub      string   // optional subscriptionType
	claudeEgressTier     string   // optional rateLimitTier
	claudeEgressStatus   int      // non-zero overrides HTTP status for /egress/api/claude-credential
	first         func(w http.ResponseWriter, r *http.Request) (answered bool) // sees each request first; set before the first one
}

func newCloud(t *testing.T) *cloud {
	c := &cloud{leases: map[string]string{}, agents: map[string]*placed{}, commands: map[string]string{}, runs: map[string]int{}, status: 409, machine: "ws-proof",
		spec: map[string]any{"image": testImage, "user": "1000", "limits": map[string]any{"memory": "4g", "memorySwap": "5g", "pidsLimit": 100, "cpus": "2", "oomScoreAdj": 5},
			"env": map[string]any{"QITS_TOKEN": secret, "QITS_WORKSPACE_DAEMON_URL": "wss://workspaces.test/x", "QITS_TRUST_ANCHORS": "two\nlines", "QITS_WORKSPACE_DAEMON_GIT_BASE_URL": gitBase,
				"QITS_WORKSPACE_DAEMON_API_TOKEN": "local-token", "QITS_WORKSPACE_DAEMON_API_BASE_PATH": "/workspaces/container/7/"}}}
	c.Server = httptest.NewServer(c)
	t.Cleanup(c.Close)
	c.config = testkit.SignIn(t, c.URL+"/idp", time.Hour, 2*time.Hour)
	return c
}

// env is that of a person's machine: a session, and no token of an agent.
func (c *cloud) env(home string) platform.Env {
	env := platform.Env{"XDG_CONFIG_HOME": c.config, "HOME": home, "XDG_STATE_HOME": filepath.Join(home, "state"), "QITS_ARTIFACTS_URL": "https://registry.test", "QITS_LANDING_URL": "https://qits.test"}
	for _, app := range []string{"PROJECTS", "RELEASE", "SYSTEM", "WORKSPACES", "EVENTS", "GITHOST", "EGRESS"} {
		env["QITS_"+app+"_URL"] = c.URL
	}
	return env
}

func (c *cloud) view(at *placed) map[string]any {
	text := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	state, status := "STOPPED", "STOPPED"
	if at.Running {
		state, status = "RUNNING", "QUEUED"
	}
	var removal any
	if at.Asked {
		removal = map[string]any{"askedAt": at.AskedAt.Format(time.RFC3339Nano), "keptBecause": at.Kept}
	}
	var transition any
	if tr := at.Transition; tr != nil {
		trMap := map[string]any{
			"status":      tr.Status,
			"requestedAt": tr.RequestedAt.Format(time.RFC3339Nano),
			"requestedBy": cmp.Or(tr.RequestedBy, "person"),
			"automatic":   tr.Automatic,
		}
		if tr.TargetHarness != "" {
			trMap["targetHarness"] = tr.TargetHarness
		}
		if tr.TargetID != "" {
			trMap["targetId"] = tr.TargetID
		}
		if tr.TargetLabel != "" {
			trMap["targetLabel"] = tr.TargetLabel
		}
		if tr.TargetKind != "" {
			trMap["targetKind"] = tr.TargetKind
		}
		if tr.TargetAdmin != nil {
			trMap["targetAdmin"] = *tr.TargetAdmin
		}
		if tr.Reason != "" {
			trMap["reason"] = tr.Reason
		}
		if tr.Handover != "" {
			trMap["handover"] = tr.Handover
		}
		if !tr.HandoverAt.IsZero() {
			trMap["handoverAt"] = tr.HandoverAt.Format(time.RFC3339Nano)
		}
		if tr.ReplacementAgentID != "" {
			trMap["replacementAgentId"] = tr.ReplacementAgentID
		}
		if tr.FailureReason != "" {
			trMap["failureReason"] = tr.FailureReason
		}
		if !tr.CompletedAt.IsZero() {
			trMap["completedAt"] = tr.CompletedAt.Format(time.RFC3339Nano)
		}
		transition = trMap
	}
	return map[string]any{"removal": removal, "transition": transition, "messageHeldReason": text(at.HeldBy), "agentId": at.ID, "name": at.Name, "displayName": text(at.Shown), "sessionName": text(at.Title), "projectSlug": at.Project, "harness": text(at.Harness), "sessionId": text(at.Session), "admin": at.Admin, "runState": state, "createdAt": at.Created.Format(time.RFC3339Nano), "lastActivityAt": nil,
		"commandId": text(c.commands[at.ID]), "activity": text(at.Activity), "phase": "PROVISIONING", "startRefusal": text(c.problem), "workItems": []any{},
		"workspace": map[string]any{"id": 7, "workspaceId": at.Workspace, "leaseId": text(at.Lease), "runtimeStatus": status, "runtimeError": nil, "host": text(at.Host), "daemonConnected": c.daemon != "",
			"daemonVersion": text(c.daemon), "imageVersion": c.image, "daemonOutdated": c.daemon != "" && c.daemon != c.image}}
}

// ready gives the agent a lease that can be claimed.
func (c *cloud) ready(at *placed) {
	if state := c.leases[at.Lease]; state != "QUEUED" && state != "GRANTED" && state != stateRunning {
		at.Lease = fmt.Sprintf("lease-%d", len(c.leases)+1)
		c.leases[at.Lease] = "QUEUED"
		for _, other := range c.agents {
			if other.Workspace == at.Workspace {
				other.Lease = at.Lease
			}
		}
	}
	at.Running = true
	if !c.silent && c.commands[at.ID] == "" {
		c.commands[at.ID] = "command-" + at.ID
		if c.runs[at.ID]++; c.runs[at.ID] > 1 { // no two runs have the same
			c.commands[at.ID] += fmt.Sprint("-", c.runs[at.ID])
		}
	}
}

// ofLists are the calls that end. The stream does not, and the lease is asked
// for again and again.
var ofLists = regexp.MustCompile("^/(projects/api/work|release/|events/api/events)")

func (c *cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if ofLists.MatchString(r.URL.Path) {
		c.reading.Add(1)
		defer c.reading.Add(-1)
	}
	if c.first != nil && c.first(w, r) {
		return
	}
	if strings.HasSuffix(r.URL.Path, "/api/stream") {
		_, _ = io.WriteString(w, c.live)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return
	}
	if agent, ok := strings.CutPrefix(r.URL.Path, "/workspaces/agent/"); ok {
		if id, audio := strings.CutSuffix(agent, "/audio"); audio {
			if c.audioProxied != nil {
				c.audioProxied(id, w, r)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		c.proxied(strings.TrimSuffix(agent, "/terminal"), w, r)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	c.calls = append(c.calls, r.Method+" "+r.URL.Path)
	answer := func(status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	if c.down {
		answer(503, map[string]string{"message": "down"})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/workspaces/api/adhoc/leases/removed":
		var body struct {
			Claimant string
			LeaseIDs []string
		}
		_ = json.Unmarshal(raw, &body)
		c.questions++
		if c.tells != nil {
			c.tells(w)
			return
		}
		all := []any{}
		for _, id := range body.LeaseIDs {
			if where := c.removed[id]; where != "" && body.Claimant == c.claimant {
				all = append(all, map[string]string{"leaseId": id, "workspaceId": where})
			}
		}
		answer(200, map[string]any{"removed": all})
	case strings.HasPrefix(r.URL.Path, "/workspaces/api/adhoc/leases/"):
		id, verb := parts[len(parts)-2], parts[len(parts)-1]
		if c.lacks != 0 {
			w.WriteHeader(c.lacks)
			_, _ = io.WriteString(w, "404 page not found")
			return
		}
		var body struct {
			Claimant, State, Detail string
			ExitCode                *int
		}
		_ = json.Unmarshal(raw, &body)
		state := c.leases[id]
		refuse := func(status int, code string) { answer(status, map[string]string{"code": code, "message": "no"}) }
		switch {
		case c.code != "":
			code := c.code
			if code == codeNotClaimed { // once
				c.code = ""
			}
			refuse(c.status, code)
			return
		case state == "":
			refuse(404, codeNoLease)
			return
		case state == stateEnded:
			refuse(410, codeEnded)
			return
		case c.claimant != "" && c.claimant != body.Claimant:
			refuse(409, codeClaimed)
			return
		case verb == "claim" && state == stateEnding:
			refuse(409, codeEnding)
			return
		case verb == "claim" && (state == stateExited || state == stateFailed):
			refuse(409, codeNotRunning)
			return
		}
		if verb == "claim" {
			c.claims++
			c.claimant = body.Claimant
			if state == "QUEUED" {
				c.leases[id] = "GRANTED"
			}
			answer(200, map[string]any{"lease": map[string]string{"id": id, "state": c.leases[id]}, "spec": c.spec})
			return
		}
		c.reports = append(c.reports, strings.TrimSpace(id+" "+body.State+" "+body.Detail))
		if state == stateEnding && body.State != stateRunning {
			c.leases[id] = stateEnded
		} else if state != stateEnding && state != stateExited && state != stateFailed { // a late report changes no end
			c.leases[id] = body.State
		}
		answer(200, map[string]string{"id": id, "state": c.leases[id]})
	case r.URL.Path == "/projects/api/agent-capabilities":
		answer(200, map[string]any{"harnesses": c.harnesses})
	case r.URL.Path == "/workspaces/api/quotas":
		quotas := c.quotas
		if quotas == nil {
			quotas = []map[string]any{}
		}
		harnesses := c.quotaHarnesses
		if harnesses == nil {
			harnesses = []map[string]any{}
		}
		answer(200, map[string]any{"quotas": quotas, "harnesses": harnesses})
	case r.URL.Path == adhocPath && r.Method == http.MethodPost:
		var body struct {
			ProjectID, Name, WorkspaceID, WorkID, Harness string
			Admin                                         bool
		}
		_ = json.Unmarshal(raw, &body)
		if c.stopping > 0 {
			c.stopping--
			answer(409, map[string]string{"code": codeStillStopping, "message": "still stopping"})
			return
		}
		if body.Name == "" {
			body.Name = "made-up"
			if c.agents["agent-made-up"] != nil {
				body.Name = "made-up-" + strings.Repeat("again", len(c.agents)-1) // no digits: goodName
			}
		}
		c.created = append(c.created, body.Harness)
		harness := body.Harness
		if harness == "" {
			harness = "CLAUDE"
		}
		at := &placed{Created: time.Now(), ID: "agent-" + body.Name, Name: body.Name, Project: "qits", Harness: harness, Workspace: body.WorkspaceID, Admin: body.Admin && !c.before}
		if at.Workspace == "" {
			at.Workspace = fmt.Sprintf("ws-%d", 7+len(c.agents))
		}
		for _, other := range c.agents {
			if other.Workspace == at.Workspace {
				at.Lease = other.Lease
			}
		}
		c.agents[at.ID] = at
		c.ready(at)
		answer(200, c.view(at))
	case r.URL.Path == adhocPath:
		var all []any
		for _, at := range c.agents {
			all = append(all, c.view(at))
		}
		answer(200, map[string]any{"agents": all})
	case strings.HasPrefix(r.URL.Path, adhocPath+"/"):
		at := c.agents[parts[4]]
		for _, other := range c.agents {
			if other.Name == parts[4] {
				at = other
			}
		}
		if at == nil {
			answer(404, map[string]string{"message": "Ad-hoc agent not found: " + parts[4]})
			return
		}
		switch verb := parts[len(parts)-1]; {
		case verb == "removal" && !c.resolves:
			answer(404, map[string]string{"message": "404 page not found"})
		case verb == "removal" && r.Method == http.MethodDelete:
			at.Asked, at.Kept = false, ""
			answer(200, c.view(at))
		case verb == "removal" && c.leftover:
			at.Asked, at.Kept, at.AskedAt = true, "", time.Now()
			answer(200, map[string]any{"agent": c.view(at)})
		case verb == "removal":
			delete(c.agents, at.ID)
			answer(200, map[string]any{"removed": map[string]any{"agentId": at.ID, "workspaceId": at.Workspace, "workspaceRemoved": len(c.agents) == 0}})
		case verb == "transition" && r.Method == http.MethodDelete:
			c.handleCancelTransition(at, answer)
		case verb == "transition" && r.Method == http.MethodPost:
			c.handleStartTransition(at, raw, answer)
		case verb == "replace":
			if c.refusal != 0 {
				c.replaced++
				if c.why == codeStillStopping && c.leases[at.Lease] != stateEnded {
					c.leases[at.Lease] = stateEnding
				}
				answer(c.refusal, map[string]string{"code": c.why, "message": "no"})
				return
			}
			old, force := at.Lease, r.URL.Query().Get("force") == "true"
			if force {
				c.forced++
			}
			if c.leases[old] == stateRunning && (!force || c.unforced) {
				for _, other := range c.agents {
					if other.Workspace == at.Workspace && other.Running && other.Activity == "BUSY" {
						answer(409, map[string]string{"code": codeAgentBusy, "message": "The agent " + other.Name + " is BUSY."})
						return
					}
				}
			}
			if state := c.leases[old]; state == "QUEUED" || state == "GRANTED" { // it was replaced, and the caller did not hear of it
				answer(200, c.view(at))
				return
			}
			if c.leases[old] != stateEnded { // until the machine says that the container is gone
				c.leases[old] = stateEnding
				answer(409, map[string]string{"code": codeStillStopping, "message": "still stopping"})
				return
			}
			c.replaced++
			c.daemon = c.image
			next := fmt.Sprintf("lease-%d", len(c.leases)+1)
			c.leases[next] = "QUEUED"
			for _, other := range c.agents {
				if other.Workspace == at.Workspace && other.Lease == old {
					other.Lease = next
					if c.commands[other.ID] != "" { // the new daemon resumes its session
						c.commands[other.ID] = "resumed-" + other.ID
					}
				}
			}
			answer(200, c.view(at))
		case verb == "start":
			c.ready(at)
			at.Session = "a session"
			answer(200, c.view(at))
		case verb == "stop":
			c.stops = append(c.stops, r.URL.RawQuery)
			// One whose harness has just ended has no command here, and is still that run.
			if command, now := r.URL.Query().Get("command"), c.commands[at.ID]; command != "" && now != "" && command != now && at.Running && !c.nameless {
				answer(409, map[string]string{"code": codeOtherRun, "message": "The agent was started again."})
				return
			}
			at.Running = false
			delete(c.commands, at.ID)
			answer(200, c.view(at))
		case r.Method == http.MethodGet:
			answer(200, c.view(at))
		case c.leftover && r.URL.Query().Get("force") != "true":
			answer(409, map[string]string{"code": codeLeftoverWork, "message": "2 commits are not pushed"})
		default:
			delete(c.agents, at.ID)
			last := true
			for _, other := range c.agents {
				last = last && other.Workspace != at.Workspace
			}
			answer(200, map[string]any{"agentId": at.ID, "workspaceId": at.Workspace, "workspaceRemoved": last})
		}
	case r.URL.Path == agentsPath:
		if c.placed == nil {
			answer(403, map[string]string{"message": "not for you"})
			return
		}
		answer(200, map[string]any{"agents": c.placed})
	case strings.HasPrefix(r.URL.Path, agentsPath+"/"):
		if len(parts) == 6 && parts[4] == "transition" && parts[5] == "targets" && r.Method == http.MethodGet {
			at := c.agents[parts[3]]
			if at == nil {
				answer(404, map[string]string{"message": "Agent not found: " + parts[3]})
				return
			}
			c.handleTransitionTargets(at, answer)
			return
		}
		if len(parts) == 5 && parts[4] == "transition" {
			at := c.agents[parts[3]]
			if at == nil {
				answer(404, map[string]string{"message": "Agent not found: " + parts[3]})
				return
			}
			switch r.Method {
			case http.MethodPost:
				c.handleStartTransition(at, raw, answer)
			case http.MethodDelete:
				c.handleCancelTransition(at, answer)
			default:
				answer(405, map[string]string{"message": "method not allowed"})
			}
			return
		}
		state := "STOPPED"
		if c.commands[parts[3]] != "" {
			state = "RUNNING"
		}
		answer(200, map[string]any{"agentId": parts[3], "runState": state})
	case r.URL.Path == "/githost/api/projects/qits/repositories":
		answer(200, map[string]any{"entries": []any{}, "wrapper": map[string]string{"repositoryName": "qits-qits"}})
	case strings.HasPrefix(r.URL.Path, "/githost/api/repositories/"):
		if parts[3] == "service-b" {
			answer(503, map[string]string{"message": "later"})
			return
		}
		one := func(name string, ahead, behind any) map[string]any {
			return map[string]any{"name": name, "ahead": ahead, "behind": behind}
		}
		if r.URL.Query().Get("project") != "qits" { // its repositories have the same names
			answer(200, map[string]any{"branches": []any{one("ticket/loose", 7, 8)}})
			return
		}
		answer(200, map[string]any{"branches": []any{one("main", nil, nil), one("ticket/loose", 4, 2), one("ticket/asked", 1, 0), one("ticket/done", 0, 9), one("ticket/of-others", 7, 7)}})
	case strings.HasPrefix(r.URL.Path, "/workspaces/api/workspaces/"):
		answer(200, map[string]any{"workspace": map[string]string{"targetName": c.machine}})
	case r.URL.Path == "/projects/api/work/qits-9":
		answer(200, map[string]any{"qualifiedId": "qits-9", "status": "IMPLEMENTING", "title": "The ninth"})
	case r.URL.Path == "/projects/api/work/qits-5":
		if r.Method == http.MethodPatch {
			c.patched = append(c.patched, r.Header.Get("Content-Type")+" "+string(raw))
		}
		answer(200, map[string]any{"qualifiedId": "qits-5", "assignee": c.assignee})
	case r.Method == http.MethodGet && r.URL.Path == "/projects/api/work": // of every project
		item := func(id, status string) any {
			status, blocked := strings.CutSuffix(status, " blocked")
			return map[string]any{"qualifiedId": id, "status": status, "blocked": blocked, "title": "A title", "assigneeType": "AGENT", "assigneeId": r.URL.Query().Get("assigneeId")}
		}
		answer(200, map[string]any{"entities": append([]any{item("qits-1", "IMPLEMENTING")}, c.more(item)...)})
	case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/projects/api/work/"):
		c.patched = append(c.patched, parts[3]+" "+string(raw))
		answer(200, map[string]any{})
	case strings.HasPrefix(r.URL.Path, "/projects/api/projects"):
		answer(200, map[string]any{"entries": []any{map[string]any{"project": map[string]string{"id": "p1", "slug": "qits", "name": "qits"}}}})
	case strings.HasPrefix(r.URL.Path, "/release/") && !strings.HasPrefix(r.URL.Path, "/release/api/projects/qits/"): // a project is its slug
		answer(501, map[string]string{"message": r.URL.Path})
	case strings.Contains(r.URL.Path, "/release-requests/"): // one is wrapped, those of a list are not
		c.alone = append(c.alone, path.Base(r.URL.Path))
		switch found, there := c.ended[path.Base(r.URL.Path)]; {
		case there && found == nil:
			answer(503, map[string]string{"message": "later"})
		case there:
			answer(200, map[string]any{"request": found})
		default:
			answer(404, map[string]string{"message": "no such request"})
		}
	case strings.HasPrefix(r.URL.Path, "/release/"):
		answer(200, map[string]any{"requests": append([]any{}, c.requests...)})
	case r.URL.Path == "/egress/api/agy-credential":
		if c.agyEgressHeld {
			answer(200, map[string]any{"held": true, "usable": true, "authMethod": "gcp", "idTokenEmail": "egress@example.test"})
		} else {
			answer(200, map[string]any{"held": false, "usable": false})
		}
	case r.URL.Path == "/egress/api/claude-credential":
		switch {
		case c.claudeEgressStatus != 0:
			answer(c.claudeEgressStatus, map[string]string{"message": "egress unavailable"})
		case c.claudeEgressHeld:
			scopes := c.claudeEgressScopes
			if scopes == nil {
				scopes = []string{"user:inference", "user:voice"}
			}
			body := map[string]any{
				"held":   true,
				"usable": !c.claudeEgressUnusable,
				"scopes": scopes,
			}
			if c.claudeEgressSub != "" {
				body["subscriptionType"] = c.claudeEgressSub
			}
			if c.claudeEgressTier != "" {
				body["rateLimitTier"] = c.claudeEgressTier
			}
			answer(200, body)
		default:
			answer(200, map[string]any{"held": false, "usable": false})
		}
	case strings.HasPrefix(r.URL.Path, "/events/"):
		answer(200, map[string]any{"events": append([]any{}, c.events...)})
	default:
		answer(501, map[string]string{"message": r.URL.Path})
	}
}

// more are the items besides qits-1.
func (c *cloud) harnessDisplayName(id string) string {
	for _, h := range c.harnesses {
		if name, _ := h["harness"].(string); strings.EqualFold(name, id) {
			if disp, _ := h["displayName"].(string); disp != "" {
				return disp
			}
		}
	}
	switch strings.ToUpper(id) {
	case "AGY":
		return "Antigravity"
	case "CLAUDE":
		return "Claude Code"
	default:
		return strings.ToUpper(id)
	}
}

func (c *cloud) handleTransitionTargets(at *placed, answer func(int, any)) {
	if c.onTargets != nil {
		targets, status, msg := c.onTargets(at)
		if status != 0 && status != http.StatusOK {
			answer(status, map[string]string{"message": msg})
			return
		}
		if targets == nil {
			targets = []map[string]any{}
		}
		answer(200, map[string]any{"targets": targets})
		return
	}
	if !at.Running || (at.Transition != nil && (at.Transition.Status == "HANDOVER" || at.Transition.Status == "REPLACING")) {
		answer(200, map[string]any{"targets": []map[string]any{}})
		return
	}
	var harnesses []harnessOption
	for _, h := range c.harnesses {
		id, _ := h["harness"].(string)
		if id == "" || strings.EqualFold(id, at.Harness) {
			continue
		}
		label, _ := h["displayName"].(string)
		if label == "" {
			label = id
		}
		harnesses = append(harnesses, harnessOption{ID: strings.ToUpper(id), Label: label})
	}
	slices.SortFunc(harnesses, func(a, b harnessOption) int {
		if d := strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	targets := make([]map[string]any, 0, len(harnesses)+1)
	for _, h := range harnesses {
		targets = append(targets, map[string]any{
			"id":          "harness:" + h.ID,
			"label":       h.Label,
			"kind":        "HARNESS",
			"description": "Switch coding-agent harness to " + h.Label,
		})
	}
	if at.Admin {
		targets = append(targets, map[string]any{
			"id":          "bearer:NORMAL",
			"label":       "Normal",
			"kind":        "BEARER",
			"description": "Switch bearer permissions to Normal (drop qits:admin-agent)",
		})
	} else {
		targets = append(targets, map[string]any{
			"id":          "bearer:ADMIN",
			"label":       "Admin",
			"kind":        "BEARER",
			"description": "Switch bearer permissions to Admin (qits:admin-agent)",
		})
	}
	answer(200, map[string]any{"targets": targets})
}

func (c *cloud) handleStartTransition(at *placed, raw []byte, answer func(int, any)) {
	var body struct {
		Target  string `json:"target"`
		Harness string `json:"harness"`
		Reason  string `json:"reason"`
	}
	_ = json.Unmarshal(raw, &body)
	if body.Target != "" && body.Harness != "" {
		answer(400, map[string]string{"code": "INVALID_REQUEST", "message": "Specify either target or harness, not both."})
		return
	}
	if !at.Running || (at.Transition != nil && (at.Transition.Status == "HANDOVER" || at.Transition.Status == "REPLACING")) {
		answer(409, map[string]string{"code": "ADHOC_CANNOT_TRANSITION", "message": "Agent cannot transition in its current state."})
		return
	}
	target := strings.TrimSpace(body.Target)
	if target == "" && body.Harness != "" {
		target = "harness:" + strings.ToUpper(strings.TrimSpace(body.Harness))
	}
	tr := &agentTransition{
		Status:      "HANDOVER",
		RequestedAt: time.Now().UTC(),
		RequestedBy: "person",
		Reason:      body.Reason,
	}
	switch {
	case target == "":
		// Handover-only decommission.
	case strings.HasPrefix(target, "harness:"):
		h := strings.ToUpper(strings.TrimPrefix(target, "harness:"))
		if strings.EqualFold(h, at.Harness) {
			answer(409, map[string]string{"code": "ADHOC_SAME_HARNESS", "message": "Agent already runs " + h + "."})
			return
		}
		admin := at.Admin
		tr.TargetHarness = h
		tr.TargetID = "harness:" + h
		tr.TargetLabel = c.harnessDisplayName(h)
		tr.TargetKind = "HARNESS"
		tr.TargetAdmin = &admin
	case target == "bearer:ADMIN":
		if at.Admin {
			answer(409, map[string]string{"code": "ADHOC_SAME_BEARER", "message": "Agent already holds Admin permissions."})
			return
		}
		admin := true
		tr.TargetHarness = at.Harness
		tr.TargetID = "bearer:ADMIN"
		tr.TargetLabel = "Admin"
		tr.TargetKind = "BEARER"
		tr.TargetAdmin = &admin
	case target == "bearer:NORMAL":
		if !at.Admin {
			answer(409, map[string]string{"code": "ADHOC_SAME_BEARER", "message": "Agent already holds Normal permissions."})
			return
		}
		admin := false
		tr.TargetHarness = at.Harness
		tr.TargetID = "bearer:NORMAL"
		tr.TargetLabel = "Normal"
		tr.TargetKind = "BEARER"
		tr.TargetAdmin = &admin
	default:
		answer(400, map[string]string{"code": "INVALID_TARGET", "message": "Unknown transition target: " + target})
		return
	}
	at.Transition = tr
	answer(200, c.view(at))
}

func (c *cloud) handleCancelTransition(at *placed, answer func(int, any)) {
	if at.Transition != nil && at.Transition.Status == "HANDOVER" {
		at.Transition.Status = "CANCELLED"
	}
	answer(200, c.view(at))
}

func (c *cloud) more(item func(id, status string) any) (out []any) {
	for id, status := range c.items {
		out = append(out, item(id, status))
	}
	return out
}

func (c *cloud) do(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

func (c *cloud) state(id string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.leases[id]
}

// inside is the daemon in the container: terminals by their command.
type inside struct {
	*httptest.Server
	c      *cloud
	mu     sync.Mutex
	serve       func(command string, s *websocket.Conn)
	audioServe  func(agent string, w http.ResponseWriter, r *http.Request)
	imagesServe func(agent, imageID string, w http.ResponseWriter, r *http.Request)
	frames      []map[string]any
	dials  []string
	open   []*websocket.Conn
	sized  map[*websocket.Conn]bool
	image  func(agent, kind string, image []byte) (status int, body string) // nil is a daemon from before
}

func newInside(t *testing.T, c *cloud, serve func(command string, s *websocket.Conn)) *inside {
	i := &inside{c: c, serve: serve, sized: map[*websocket.Conn]bool{}}
	i.Server = httptest.NewServer(i)
	t.Cleanup(i.Close)
	return i
}

func (i *inside) port() string {
	at, _ := url.Parse(i.URL)
	return at.Port()
}

func (i *inside) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, "/workspaces/container/7/")
	if !ok || r.Header.Get("Authorization") != "Bearer local-token" {
		w.WriteHeader(401)
		return
	}
	if agent, ok := strings.CutSuffix(strings.TrimPrefix(rest, "agent-worktrees/"), "/images"); ok && i.image != nil && r.Method == http.MethodPost {
		raw, _ := io.ReadAll(r.Body)
		status, body := i.image(agent, r.Header.Get("Content-Type"), raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
		return
	}
	if sub, ok := strings.CutPrefix(rest, "agent-worktrees/"); ok && i.imagesServe != nil {
		if agent, ok := strings.CutSuffix(sub, "/images"); ok && !strings.Contains(agent, "/") {
			i.imagesServe(agent, "", w, r)
			return
		}
		if agent, imageRest, ok := strings.Cut(sub, "/images/"); ok && !strings.Contains(agent, "/") && imageRest != "" {
			i.imagesServe(agent, imageRest, w, r)
			return
		}
	}
	if agent, ok := strings.CutPrefix(rest, "agent-worktrees/"); ok {
		i.c.mu.Lock()
		command := i.c.commands[agent]
		i.c.mu.Unlock()
		if command == "" {
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"commandId": command, "harnessRunning": true})
		return
	}
	if agent, ok := strings.CutPrefix(rest, "audio/agent-worktrees/"); ok {
		if i.audioServe != nil {
			i.audioServe(agent, w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	command := strings.TrimPrefix(rest, "terminal/commands/")
	s, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	i.mu.Lock()
	i.dials, i.open = append(i.dials, command), append(i.open, s)
	i.mu.Unlock()
	i.serve(command, s)
	_ = s.CloseNow()
}

// read keeps what comes until the text comes as data.
func (i *inside) read(s *websocket.Conn, until string) bool {
	for {
		_, raw, err := s.Read(context.Background())
		if err != nil {
			return false
		}
		var frame map[string]any
		_ = json.Unmarshal(raw, &frame)
		i.mu.Lock()
		i.frames = append(i.frames, frame)
		if frame["type"] == "resize" {
			i.sized[s] = true
		}
		i.mu.Unlock()
		if until != "" && frame["data"] == until {
			return true
		}
	}
}

func (i *inside) data() (out []string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, frame := range i.frames {
		if text, ok := frame["data"].(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func tell(s *websocket.Conn, text string) {
	_ = s.Write(context.Background(), websocket.MessageText, []byte(text))
}

// bench is a machine with a fake Docker, a fake platform and a fake daemon.
type bench struct {
	docker *docker
	cloud  *cloud
	inside *inside
	home   string
	call   *handwritten.Call
	errs   *bytes.Buffer
}

// connectedAfter says whether a connection dialed at or after before has sent
// its own resize frame. A client sends one only once it holds its socket, so
// keys typed afterwards reach that agent rather than being dropped or
// satisfied by an earlier connection's delayed redraw.
func (b *bench) connectedAfter(before int) bool {
	b.inside.mu.Lock()
	defer b.inside.mu.Unlock()
	for _, s := range b.inside.open[min(before, len(b.inside.open)):] {
		if b.inside.sized[s] {
			return true
		}
	}
	return false
}

// fast makes the waits short, for all tests and once, before the first of them.
// Nothing may set them back: qits does not wait for an opening that the person
// has left, so one of an earlier test may still read them (qits-5590).
func fast() {
	waitReport, waitRetry, waitLook, waitRenew = 40*time.Millisecond, 20*time.Millisecond, 10*time.Millisecond, 10*time.Millisecond
	relaunch, waitHarness, waitStart, waitProgress = 100*time.Millisecond, 10*time.Millisecond, 10*time.Millisecond, 5*time.Millisecond
}

func newBench(t *testing.T, serve func(b *bench, command string, s *websocket.Conn)) *bench {
	t.Helper()
	b := &bench{cloud: newCloud(t), home: t.TempDir(), errs: &bytes.Buffer{}}
	b.inside = newInside(t, b.cloud, func(command string, s *websocket.Conn) { serve(b, command, s) })
	var address string
	b.docker, address = newDocker(t)
	b.docker.port = b.inside.port()
	b.docker.ended = func() {
		b.inside.mu.Lock()
		defer b.inside.mu.Unlock()
		for _, s := range b.inside.open {
			_ = s.CloseNow()
		}
	}
	bin := t.TempDir()
	if err := os.Symlink("/bin/true", filepath.Join(bin, "docker")); err != nil {
		t.Fatal(err)
	}
	env := b.cloud.env(b.home)
	env["DOCKER_HOST"], env["PATH"] = address, bin
	b.call = &handwritten.Call{Out: io.Discard, Err: b.errs, Platform: &platform.Platform{Env: env, Err: io.Discard}}
	before := obtain
	obtain = func(_ context.Context, _ *platform.Platform, _ io.Writer, image string) (err error) {
		b.docker.do(func() {
			b.docker.pulls, err = append(b.docker.pulls, image), b.docker.pull
			if err == nil {
				b.docker.images[image] = true
			}
		})
		return err
	}
	t.Cleanup(func() { obtain = before })
	b.signIn(t, "one", time.Hour)
	return b
}

// signIn writes a made-up login of Claude that lasts so long.
func (b *bench) signIn(t *testing.T, name string, left time.Duration) {
	t.Helper()
	folder := filepath.Join(b.home, ".claude")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(folder, "next") // as Claude does it
	if err := os.WriteFile(next, loginNamed(name, left), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, filepath.Join(folder, loginName)); err != nil {
		t.Fatal(err)
	}
}

func loginNamed(name string, left time.Duration) []byte {
	return fmt.Appendf(nil, `{"claudeAiOauth":{"accessToken":"access-%s","refreshToken":"refresh-%s","refreshTokenExpiresAt":9,"newSecret":"unknown-%s","scopes":["a"],"expiresAt":%d},"mcpOAuth":{"mine":"mcp-secret"}}`,
		name, name, name, time.Now().Add(left).UnixMilli())
}

func (b *bench) workspace(t *testing.T, id, lease string) *workspace {
	t.Helper()
	s, err := storeOf(b.call.Platform.Env)
	if err != nil {
		t.Fatal(err)
	}
	e, err := engineOf(t.Context(), b.call.Platform.Env)
	if err != nil {
		t.Fatal(err)
	}
	w, err := workspaceOf(b.call.Platform, e, s, id, lease)
	if err != nil {
		t.Fatal(err)
	}
	b.cloud.do(func() {
		if b.cloud.leases[lease] == "" {
			b.cloud.leases[lease] = "QUEUED"
		}
	})
	return w
}

func (b *bench) wsKey(id string) string {
	plat, _ := platformID(b.call.Platform)
	return scopedKey(id, plat)
}

func (b *bench) boxName(id string) string { return prefix + b.wsKey(id) }

// failsAfter is the most that eventually waits. It is less than the 30 s that qits
// gives an answer: TestOnlyTheWorkspaceThatIsShownIsRead sees by it that a read
// was broken off, and did not just run out of time. A test whose fakes may be
// slow gives itself more (qits-5548).
var failsAfter = 20 * time.Second

func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for until := time.Now().Add(failsAfter); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			stacks := make([]byte, 4<<20) // what everything waits for
			t.Fatalf("never: %s\n%s", what, stacks[:runtime.Stack(stacks, true)])
		}
	}
}

// result waits for the end of a run, but not without a limit.
func result(t *testing.T, run <-chan error) error {
	t.Helper()
	eventually(t, "the end of the run", func() bool { return len(run) > 0 })
	return <-run
}

func has(list []string, want string) bool {
	return slices.ContainsFunc(list, func(one string) bool { return strings.Contains(one, want) })
}

// holds keeps the workspace until the context or the test ends.
func holds(t *testing.T, ctx context.Context, w *workspace) chan struct{} {
	gone := make(chan struct{})
	go func() { w.hold(ctx); close(gone) }()
	t.Cleanup(func() { <-gone })
	return gone
}
