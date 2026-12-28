package main

import (
	"encoding/json"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

const (
	healthOfNode = `200 {"node":"lap","address":"100.97.0.2","domain":"example.test","networks":["10.231.0.0/20"]}`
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
			if args, ok := strings.CutPrefix(one, "docker|"); ok && !strings.HasPrefix(args, "info|") {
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
		m.Answers["GET /healthz"], m.AfterStop = "200 up", healthOfNode
		m.Write("home/.local/state/qits/adhoc/workspaces/ws-1.json", `{"companion":"172.17.0.4"}`, 0o600)
		m.Write("home/.local/state/qits/adhoc/workspaces/ws-2.json", `{"companion":"172.17.0.4","ended":"over"}`, 0o600)
		ran := run(t, m, 0, "network-access down", "a call through the node works", "git ls-remote through the node works", "goes through its node lap", "/proxy.pac", "ad-hoc workspace ws-1")
		if strings.Contains(ran.Out+ran.Err, "ws-2") {
			t.Error("it warns of a workspace that has ended")
		}
		if got := docker(ran); got != "stop rm" {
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
		m.Answers["GET /healthz"], m.AfterStop = healthOfNode, ""
		run(t, m, 0, "network-access status", "node       lap", "HTTP 200")
		run(t, m, 1, "network-access up --name lap", "needs no companion", "qits nodes proxy --node lap --state off")
		if ran := run(t, m, 0, "network-access down --revoke", "peer p1 revoked"); docker(ran) != "rm volume" {
			t.Error(ran.Started)
		}
		if got := access(m); strings.Contains(got, "p1") || !strings.Contains(got, `"node":"lap"`) {
			t.Error(got)
		}
		m.Answers["GET /healthz"] = "503 {}"
		run(t, m, 1, "network-access status", "HTTP 503")
	})
	// Whatever goes wrong, the companion is there again, and the files are as they were.
	for name, c := range map[string]struct {
		use    string
		change func(*machine.Machine)
		docker string
		says   string
	}{
		"the node has no way":  {`"setting":"trial","state":"passed","problem":null`, func(*machine.Machine) {}, "", "its use of apps is not on yet"},
		"its way is broken":    {`"setting":"on","state":"on","problem":"no answer"`, func(*machine.Machine) {}, "", "apps: no answer"},
		"a call fails":         {works, func(m *machine.Machine) { m.Answers["GET /githost/api/repository-records"] = "403 {}" }, "stop start", "A call through the node failed"},
		"Git fails":            {works, func(m *machine.Machine) { m.Answers["GET /git/a/b/info/refs"] = "404 {}" }, "stop start", "`git ls-remote` through the node failed"},
		"the proxy never came": {works, func(m *machine.Machine) { m.Answers["GET /healthz"] = "200 up" }, "stop start", "did not serve"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := start(t, onNode("true", c.use))
			m.Answers["GET /healthz"] = "200 up" // the companion, until it is stopped
			c.change(m)
			before := []string{access(m), m.Read("home/.gitconfig"), m.Read("home/.npmrc")}
			if c.docker != "" && name != "the proxy never came" {
				m.AfterStop = healthOfNode
			}
			ran := run(t, m, 1, "network-access down", c.says)
			if got := docker(ran); got != c.docker {
				t.Errorf("docker %s", got)
			}
			if access(m) != before[0] || m.Read("home/.gitconfig") != before[1] || m.Read("home/.npmrc") != before[2] {
				t.Error("a file has changed")
			}
		})
	}
	t.Run("its proxy is off", func(t *testing.T) {
		m := start(t, onNode("false", works))
		run(t, m, 0, "network-access down", "its proxy is off", "the companion is stopped; platform calls go direct")
		if got := access(m); strings.Contains(got, `"proxy"`) || strings.Contains(got, `"node"`) {
			t.Error(got)
		}
	})
}

// The first sign-in on a computer that has just joined: its node names the platform.
func TestLoginOnANode(t *testing.T) {
	m := machine.New(t, goBinary(t))
	m.Env["QITS_NETWORK_ACCESS_PROXY"] = m.URL
	m.Answers["GET /healthz"] = healthOfNode
	if ran := m.Run("", "login", "--no-browser"); !strings.Contains(ran.Out+ran.Err, "https://idp.qits.example.test/idp") {
		t.Errorf("%+v", ran)
	}
	for _, companion := range []string{"200 up", `200 {"domain":"example.test"}`, `200 {"node":"lap","domain":"evil/x"}`} {
		m.Answers["GET /healthz"] = companion
		if ran := m.Run("", "login", "--no-browser"); ran.Exit != 2 || !strings.Contains(ran.Err, "No platform named") {
			t.Errorf("%s: %+v", companion, ran)
		}
	}
}
