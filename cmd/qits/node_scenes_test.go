package main

import (
	"encoding/json"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

const (
	healthOfNode = `200 {"node":"lap","address":"100.97.0.2","domain":"example.test","networks":["10.231.0.0/20"]}`
	companion    = `200 {"peerId":"peer-1","tunnelIp":"100.96.0.2","lastHandshake":"2026-12-28T10:00:00Z","endpoint":"203.0.113.7:51820"}`
	aCommit      = "0123456789012345678901234567890123456789"
)

// onNode is a machine with a companion that is a node, too: 127.0.0.1 is an
// address of every machine.
func onNode(proxy, use string) func(*machine.Machine) {
	return func(m *machine.Machine) {
		joined(m)
		m.Env["QITS_GIT_HOST_URL"] = m.URL
		m.Write("home/.gitconfig", "[credential \""+m.URL+"\"]\n\thelper = !qits git-credential\n", 0o600)
		m.Write("home/.config/qits/registries.json", `{"npmrc":"<root>/home/.npmrc","mavenSettings":"<root>/home/s.xml","npmRegistries":["//a/"],"mavenUrl":"http://x"}`, 0o600)
		m.Write("home/.npmrc", "# >>> qits >>>\n# <<< qits <<<\n", 0o600)
		m.Answers["GET /nodes/api/nodes"] = `200 [{"id":"n1","target":"other","address":"192.0.2.1","proxy":true},{"id":"n2","target":"lap","address":"127.0.0.1","proxy":` + proxy + `},{"id":"n3","target":"new","address":null,"proxy":false}]`
		m.Answers["GET /nodes/api/shares"] = `200 {"shares":[{"network":"apps","uses":[{"node":{"id":"n1"},"setting":"on","state":"on","problem":null},{"node":{"id":"n2"},` + use + `}]}]}`
		m.Answers["GET /healthz"] = healthOfNode
		m.Answers["GET /githost/api/repository-records"] = `200 {"repositories":[{"name":"x","cloneUrl":"https://elsewhere.test/git/a/x"},{"name":"b","cloneUrl":"<url>/git/a/b"}]}`
		m.Answers["PUT /nodes/api/nodes/n2/proxy"] = "200 {}"
		m.Answers["GET /git/a/b/info/refs"] = "200 " + aCommit + "\trefs/heads/main\n"
		m.Answers["GET /git/a/b/HEAD"] = "200 ref: refs/heads/main\n"
	}
}

const works = `"setting":"on","state":"on","problem":null`

// A computer that is a node leaves its companion for the node's proxy (qits-5485).
func TestDownOnANode(t *testing.T) {
	program := goBinary(t)
	start := func(t *testing.T, setup func(*machine.Machine)) *machine.Machine {
		m := machine.New(t, program)
		setup(m)
		return m
	}
	run := func(t *testing.T, m *machine.Machine, exit int, args string, says ...string) machine.Result {
		t.Helper()
		ran := m.Run("", strings.Fields(args)...)
		for _, text := range says {
			if !strings.Contains(ran.Out+ran.Err, text) {
				t.Errorf("%s does not say %q", args, text)
			}
		}
		if ran.Exit != exit || t.Failed() {
			t.Fatalf("%s: exit %d\n%s%s\n%s", args, ran.Exit, ran.Out, ran.Err, strings.Join(ran.Started, "\n"))
		}
		return ran
	}
	docker := func(ran machine.Result) string {
		var out []string
		for _, one := range ran.Started {
			if args, ok := strings.CutPrefix(one, "docker|"); ok && !strings.HasPrefix(args, "info|") && !strings.HasPrefix(args, "inspect|") {
				out = append(out, strings.Split(args, "|")[0])
			}
		}
		return strings.Join(out, " ")
	}
	access := func(m *machine.Machine) string {
		var state map[string]any
		_ = json.Unmarshal([]byte(m.Read("home/.config/qits/access.json")), &state)
		raw, _ := json.Marshal(state)
		return string(raw)
	}

	t.Run("it moves", func(t *testing.T) {
		m := start(t, onNode("true", works))
		m.Answers["GET /healthz"], m.AfterStop = companion, healthOfNode
		m.Write(adHocFiles+"ws-2.json", `{"companion":"172.17.0.4","ended":"over"}`, 0o600)
		m.Write(adHocFiles+"ws-3.json", `{"companion":""}`, 0o600)
		ran := run(t, m, 0, "network-access down", "a call works without a proxy", "git ls-remote works without a proxy", "a call works, but not through the node's proxy", "git ls-remote works through the node's proxy", "goes through its node lap", "/proxy.pac",
			"stays as the way back", "sudo systemctl stop nodes-agent; docker start qits-network-access-companion; sudo systemctl start nodes-agent")
		if got := docker(ran); got != "stop" {
			t.Errorf("docker %s", got)
		}
		if got := access(m); !strings.Contains(got, `"node":"lap"`) || !strings.Contains(got, `"proxy":"`+m.URL) || !strings.Contains(got, `"peerId":"p1"`) {
			t.Error(got)
		}
		if got := m.Read("home/.gitconfig"); !strings.Contains(got, "proxy = "+m.URL) {
			t.Error("Git does not use the proxy: " + got)
		}
		for _, file := range []string{"home/.npmrc", "home/s.xml"} {
			if got := m.Read(file); got == "" || strings.Contains(got, "proxy") {
				t.Errorf("%s sends every host through the node's proxy, or was not written: %s", file, got)
			}
		}
		run(t, m, 0, "network-access status", "node       lap", "HTTP 200")
		if ran := run(t, m, 0, "network-access down --revoke", "peer p1 revoked"); docker(ran) != "rm volume" {
			t.Error(ran.Started)
		}
		if got := access(m); strings.Contains(got, "p1") || !strings.Contains(got, `"node":"lap"`) {
			t.Error(got)
		}
		// And back: `up` takes the port from the agent.
		if ran := run(t, m, 0, "network-access up --name lap", "the proxy of the node lap is off now", "companion"); !strings.Contains(strings.Join(ran.Requests, "\n"), `PUT /nodes/api/nodes/n2/proxy`) {
			t.Error(ran.Requests)
		}
		if got := access(m); strings.Contains(got, `"node"`) || !strings.Contains(got, `"proxy":"`+m.URL) {
			t.Error(got)
		}
		m.ProxyOff, m.AfterStop = true, ""
		m.Answers["GET /healthz"] = healthOfNode
		m.Answers["GET /nodes/api/nodes"] = "503 {}"
		run(t, m, 1, "network-access up --name lap", "cannot be asked to switch its proxy off", "sudo systemctl stop nodes-agent; docker start")
	})
	// The agent has the port only from the stop on, and never beside a companion that is to run.
	t.Run("the proxy is off before", func(t *testing.T) {
		m := start(t, onNode("false", works))
		m.Answers["GET /healthz"], m.AfterStop, m.ProxyOff = companion, healthOfNode, true
		m.Answers["PUT /nodes/api/nodes/n2/proxy"] = "403 {}"
		if ran := run(t, m, 1, "network-access down", "could not be switched on", "qits nodes proxy --node lap --state on", "Nothing was changed"); docker(ran) != "" {
			t.Error(ran.Started)
		}
		m.Answers["PUT /nodes/api/nodes/n2/proxy"] = "200 {}"
		m.Broken = "/githost/api/repository-records"
		if ran := run(t, m, 1, "network-access down", "The companion runs again, as before."); docker(ran) != "stop start" || !m.ProxyOff {
			t.Error(ran.Started, m.ProxyOff)
		}
		m.Broken = ""
		if ran := run(t, m, 0, "network-access down", "goes through its node lap"); docker(ran) != "stop" || m.ProxyOff {
			t.Error(ran.Started, m.ProxyOff)
		}
	})
	// Who answers at the port counts, and not what the file says.
	t.Run("the companion was started by hand", func(t *testing.T) {
		stuck := func() *machine.Machine {
			m := start(t, onNode("true", works))
			m.Answers["GET /healthz"], m.AfterStop = companion, healthOfNode
			m.Write("home/.config/qits/access.json", `{"peerId":"p1","proxy":"`+m.URL+`","node":"lap","image":"registry.example.test/qits/companion","version":"2026.1.1","cli":"2026.1222.95213","domain":"example.test"}`, 0o600)
			return m
		}
		m := stuck()
		run(t, m, 1, "network-access status --no-refresh", "the settings of this computer do not name it")
		run(t, m, 0, "network-access status", "the companion was started again", "peer       p1")
		if got := access(m); strings.Contains(got, `"node"`) || !strings.Contains(m.Read("home/.npmrc")+m.Read("home/s.xml"), "proxy") {
			t.Error(got, m.Read("home/.npmrc"))
		}
		if ran := run(t, stuck(), 0, "network-access down", "goes through its node lap"); docker(ran) != "stop" {
			t.Error(ran.Started)
		}
		run(t, stuck(), 0, "network-access up --name lap", "the proxy of the node lap is off now")
		// After --force without a node the file names no proxy at all.
		m = stuck()
		m.Write("home/.config/qits/access.json", `{"peerId":"p1","image":"registry.example.test/qits/companion","version":"2026.1.1","cli":"2026.1222.95213","domain":"example.test"}`, 0o600)
		m.Write("state/docker.inspect", "0\nrunning\n", 0o644)
		run(t, m, 0, "network-access status", "the companion was started again")
	})
	t.Run("another program has the port", func(t *testing.T) {
		m := start(t, onNode("true", works))
		run(t, m, 0, "network-access down")
		before := access(m) + m.Read("home/.npmrc")
		for _, stranger := range []string{"200 hello", "404 {}", `200 {"ok":true}`} {
			m.Answers["GET /healthz"] = stranger
			if ran := run(t, m, 1, "network-access status", "node       lap"); access(m)+m.Read("home/.npmrc") != before || strings.Contains(ran.Out, "started again") {
				t.Error(stranger, ran.Out, access(m))
			}
		}
	})
	// Whatever goes wrong, the companion is there again, and the files are as they were.
	for name, c := range map[string]struct {
		use    string
		change func(*machine.Machine)
		docker string
		says   string
	}{
		"the node has no way":     {`"setting":"trial","state":"passed","problem":null`, func(*machine.Machine) {}, "", "its use of apps is not on yet"},
		"its way is broken":       {`"setting":"on","state":"on","problem":"no answer"`, func(*machine.Machine) {}, "", "apps: no answer"},
		"a call fails":            {works, func(m *machine.Machine) { m.Answers["GET /githost/api/repository-records"] = "403 {}" }, "", "A call without a proxy failed"},
		"Git fails":               {works, func(m *machine.Machine) { m.Answers["GET /git/a/b/info/refs"] = "404 {}" }, "", "`git ls-remote` without a proxy failed"},
		"the proxy never came":    {works, func(*machine.Machine) {}, "stop start", "did not serve"},
		"the proxy leads nowhere": {works, throughProxy, "stop start", "A call through the node's proxy failed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := start(t, onNode("true", c.use))
			m.Answers["GET /healthz"] = companion // the companion, until it is stopped
			c.change(m)
			if c.docker == "" {
				c.says += "|Nothing was changed"
			} else {
				c.says += "|The companion runs again, as before."
			}
			before := []string{access(m), m.Read("home/.gitconfig"), m.Read("home/.npmrc")}
			ran := run(t, m, 1, "network-access down", strings.Split(c.says, "|")...)
			if got := docker(ran); got != c.docker {
				t.Errorf("docker %s", got)
			}
			if access(m) != before[0] || m.Read("home/.gitconfig") != before[1] || m.Read("home/.npmrc") != before[2] {
				t.Error("a file has changed")
			}
		})
	}
	t.Run("the platform cannot switch the proxy off", func(t *testing.T) {
		m := start(t, onNode("true", works))
		m.Answers["GET /healthz"] = companion
		throughProxy(m)
		m.Answers["PUT /nodes/api/nodes/n2/proxy"] = "503 {}"
		run(t, m, 1, "network-access down", "THE COMPANION IS STOPPED", "`sudo systemctl stop nodes-agent; docker start qits-network-access-companion; sudo systemctl start nodes-agent; qits network-access status`")
		// Again: it says what it found, and goes on from there.
		m.Write("state/docker.inspect", "0\nexited\n", 0o644)
		m.Answers["GET /healthz"], m.AfterStop = healthOfNode, ""
		m.Answers["GET /nodes/api/nodes"] = "503 {}"
		if ran := run(t, m, 1, "network-access down", "Could not ask", "The companion is stopped", "sudo systemctl stop nodes-agent"); docker(ran) != "" {
			t.Error(ran.Started)
		}
		onNode("true", works)(m)
		m.Write("state/docker.inspect", "0\nexited\n", 0o644)
		m.Broken = ""
		if ran := run(t, m, 0, "network-access down", "The companion was stopped already", "goes through its node lap"); docker(ran) != "" {
			t.Error(ran.Started)
		}
	})
	// Also with QITS_NETWORK_ACCESS_PROXY=off, which would try the way without it twice.
	t.Run("the call goes through the proxy", func(t *testing.T) {
		m := start(t, onNode("true", works))
		m.Answers["GET /healthz"], m.AfterStop = companion, healthOfNode
		m.SignIn(time.Hour)
		m.Write("home/.config/qits/t.json", strings.ReplaceAll(m.Read("home/.config/qits/t.json"), m.URL+"/idp", "https://idp.qits.example.test/idp"), 0o600)
		m.Env["QITS_GITHOST_URL"] = "https://githost.qits.example.test"
		m.Env["QITS_NETWORK_ACCESS_PROXY"] = "off"
		ran := run(t, m, 1, "network-access down --force", "A call through the node's proxy failed", "The companion runs again")
		if !strings.Contains(strings.Join(ran.Requests, "\n"), "CONNECT") {
			t.Error(ran.Requests)
		}
	})
	t.Run("Ctrl-C", func(t *testing.T) {
		m := start(t, onNode("true", works))
		m.Answers["GET /healthz"] = companion // the agent never comes
		command := m.Command("network-access", "down")
		var out strings.Builder
		command.Stdout, command.Stderr = &out, &out
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		for range 200 {
			if strings.Contains(m.Read("state/log"), "docker|stop|") {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		_ = command.Process.Signal(syscall.SIGINT)
		_ = command.Wait()
		if !strings.Contains(m.Read("state/log"), "docker|start|") || !strings.Contains(out.String(), "Interrupted.\nThe companion runs again") {
			t.Errorf("%s\n%s", out.String(), m.Read("state/log"))
		}
	})
	// Without --force nothing loses its way to the platform.
	for name, c := range map[string]struct {
		change func(*machine.Machine)
		says   string
		docker string // with --force
	}{
		"it cannot ask":         {func(m *machine.Machine) { m.Answers["GET /nodes/api/nodes"] = "503 {}" }, "Could not ask whether this computer is a node", "stop"},
		"its way does not work": {onNode("true", `"setting":"trial","state":"passed","problem":null`), "its use of apps is not on yet", "stop"},
		"a workspace uses the companion": {func(m *machine.Machine) {
			m.Write(adHocFiles+"ws-1.json", `{"companion":"172.17.0.4"}`, 0o600)
		}, "ws-1. Without it Claude, Antigravity, Git, npm, Maven and curl in them stop", "stop"},
		"names are hidden": {func(m *machine.Machine) { m.Answers["GET /git/a/b/info/refs"] = "404 {}" }, "without a proxy failed", "stop start"},
	} {
		t.Run(name, func(t *testing.T) {
			m := start(t, onNode("true", works))
			c.change(m)
			m.Answers["GET /healthz"], m.AfterStop = companion, healthOfNode
			before := access(m)
			if ran := run(t, m, 1, "network-access down", c.says, "Nothing was changed", "--force"); docker(ran) != "" || access(m) != before {
				t.Errorf("%v %s", ran.Started, access(m))
			}
			exit := 0
			if strings.Contains(c.docker, "start") {
				exit = 1
			}
			if ran := run(t, m, exit, "network-access down --force", c.says, "--force goes on"); docker(ran) != c.docker || !strings.Contains(ran.Out+ran.Err, "as the way back: ") && exit == 0 && !strings.Contains(ran.Out, "goes through its node") {
				t.Error(ran.Started, ran.Out)
			}
		})
	}
	t.Run("an old session daemon", func(t *testing.T) {
		m := start(t, onNode("true", works))
		m.Answers["GET /healthz"], m.AfterStop = companion, healthOfNode
		raw, err := os.ReadFile(program)
		if err != nil {
			t.Fatal(err)
		}
		m.Write("old/qits", string(raw), 0o755)
		daemon := m.Command("session-daemon")
		daemon.Path = m.Path("old/qits")
		var out strings.Builder
		daemon.Stderr = &out
		if err := daemon.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = daemon.Process.Kill(); _ = daemon.Wait() }()
		held := m.Path("home/.config/qits/session-daemon.lock")
		for range 200 {
			if pid, _ := private.Holder(held); pid != 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if ran := run(t, m, 1, "network-access down", "of another version runs", "systemctl --user restart qits-session-daemon"); docker(ran) != "" {
			t.Error(ran.Started)
		}
	})
}

const adHocFiles = "home/.local/state/qits/adhoc/workspaces/"

// throughProxy: the platform answers without a proxy, and not through the node's.
func throughProxy(m *machine.Machine) {
	m.AfterStop, m.Broken = healthOfNode, "/githost/api/repository-records"
}

// The first sign-in on a computer that has just joined: its node names the platform.
func TestLoginOnANode(t *testing.T) {
	m := machine.New(t, goBinary(t))
	m.Env["QITS_NETWORK_ACCESS_PROXY"] = m.URL
	m.Answers["GET /healthz"] = healthOfNode
	if ran := m.Run("", "login", "--no-browser"); !strings.Contains(ran.Out+ran.Err, "https://idp.qits.example.test/idp") {
		t.Errorf("%+v", ran)
	}
	for _, other := range []string{companion, `200 {"domain":"example.test"}`, `200 {"node":"lap","domain":"evil/x"}`} {
		m.Answers["GET /healthz"] = other
		if ran := m.Run("", "login", "--no-browser"); ran.Exit != 2 || !strings.Contains(ran.Err, "No platform named") {
			t.Errorf("%s: %+v", other, ran)
		}
	}
}
