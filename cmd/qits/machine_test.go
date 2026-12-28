package main

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

// The commands that change the person's machine, as scenes on a machine of
// their own. machine_java_test.go plays them with the Java CLI too, and compares
// output, exit code, calls, started programs and every file.

type machineStep struct {
	stdin string
	args  string // split at spaces
	exit  int
	says  string // in stdout or stderr
}

type machineScene struct {
	name  string
	setup func(*machine.Machine)
	steps []machineStep
	// before changes the machine before the step of that number, and look says
	// after each step what files() does not see.
	before map[int]func(*machine.Machine)
	look   func(*machine.Machine) string
	// differs are lines that Java says otherwise, and why.
	differs string
}

const gitHost = "https://githost.qits.example.test"

// goBinary builds qits in a folder of its own: the Docker helper goes there.
func goBinary(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "qits")
	args := []string{"build", "-ldflags", "-X main.version=2026.1222.95213"}
	if os.Getenv("GOCOVERDIR") != "" {
		args = append(args, "-cover", "-coverpkg=qits.wohlben.eu/qits-platform-access-monorepo/...")
	}
	if out, err := exec.Command("go", append(args, "-o", path, ".")...).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return path
}

func signedIn(m *machine.Machine) { m.SignIn(time.Hour) }

func registries(m *machine.Machine) {
	signedIn(m)
	m.Answers["GET /artifacts/api/repositories"] = `200 {"repositories":[{"name":"npm","type":"npm-packages"},{"name":"maven","type":"maven-packages"},{"name":"other","type":"npm-packages"}]}`
	m.Answers["GET /artifacts/api/mirror/repositories"] = `200 {"repositories":[{"name":"npmjs","type":"npm-proxy"}]}`
}

const (
	companionAnswer = `200 {"image":"registry.example.test/qits/companion","version":"2026.1.1","entrypoint":"/work/companion/qits-access-companion","user":"65532:65532"}`
	tunnelAnswer    = `200 {"peerId":"p1","tunnelIp":"10.0.0.5","edge":{"domain":"example.test","publicAddress":"127.0.0.1","listenPort":51820,"mtu":1420}}`
)

func networked(m *machine.Machine) {
	signedIn(m)
	m.Env["QITS_NETWORK_ACCESS_PROXY"] = m.URL
	m.Answers["GET /nodes/api/nodes"] = "200 []" // this machine is none
	m.Answers["GET /network-access/api/companion"] = companionAnswer
	m.Answers["POST /network-access/api/peers"] = `201 {"id":"p1","name":"lap","status":"ACTIVE","management":"CLI","publicKey":"` + machine.Key + `","tunnelIp":"10.0.0.5"}`
	m.Answers["GET /network-access/api/peers/p1"] = `200 {"id":"p1","name":"lap","status":"ACTIVE","management":"CLIENT","publicKey":"` + machine.Key + `"}`
	m.Answers["GET /network-access/api/peers/p1/tunnel"] = tunnelAnswer
	m.Answers["POST /network-access/api/peers/p1/revoke"] = `200 {"id":"p1","status":"REVOKED"}`
	m.Answers["POST /network-access/api/peers/p1/claim"] = `200 {"id":"p1","name":"lap","status":"ACTIVE","management":"CLI"}`
}

func joined(m *machine.Machine) {
	networked(m)
	m.Write("home/.config/qits/access.json", `{"peerId":"p1","proxy":"`+m.URL+`","image":"registry.example.test/qits/companion","version":"2026.1.1","cli":"2026.1222.95213","domain":"example.test"}`, 0o600)
}

func everything(m *machine.Machine) {
	joined(m)
	registries(m)
	m.SignInGit(gitHost, time.Hour)
	m.Write("home/.gitconfig", "# mine\n[user]\n\tname = Me\n[credential]\n\thelper = store\n[credential \""+gitHost+"\"]\n\thelper = \n\thelper = !/x/qits git-credential\n", 0o600)
}

func onboard(m *machine.Machine) {
	m.Env["QITS_ONBOARDING_PUBLIC_BASE"] = m.URL + "/onboarding/"
	m.Env["QITS_NETWORK_ACCESS_PROXY"] = m.URL
	m.Env["QITS_ONBOARDING_TOKEN"] = "qits_onb_d_" + strings.Repeat("x", 43)
	m.Answers["GET /artifacts/public/companion/latest.json"] = `200 {"reference":"registry.example.test/qits/companion:2026.1.1","sha256":"` +
		"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" + `","sizeBytes":3,"url":"<url>/artifacts/public/companion/latest"}`
	m.Answers["GET /artifacts/public/companion/latest"] = "200 abc"
	m.Answers["POST /onboarding/redeem"] = `201 {"kind":"DEVICE","peerId":"p9","tunnelIp":"10.0.0.9","edge":{"domain":"example.test"},"next":{}}`
}

const npmrcOfMine = `; my file
//registry.dev.localhost:8080/:_authToken=old
proxy=http://corp:3128
registry=https://registry.npmjs.org/
//other/:_authToken=mine

`

const settingsOfMine = `<?xml version="1.0"?>
<!-- <mirror><id>qits-maven</id></mirror> -->
<settings>
    <mirrors>
        <mirror><id>stale</id><url>http://mirror.dev.localhost/x</url></mirror>
        <mirror><id>central</id><url>https://repo.example/&amp;x</url></mirror>
    </mirrors>
  <servers/>
  <proxies><proxy><id>corp</id><active>true</active><host>corp</host></proxy></proxies>
  <profiles>ä</profiles></settings>
`

var machineScenes = []machineScene{
	{name: "login", setup: func(m *machine.Machine) { m.Env["QITS_IDP_URL"] = m.URL + "/idp/" }, steps: []machineStep{
		{"", "login --no-browser", 1, "No code given"},
		{"bad\n\n  good \n", "login", 0, "Signed in to"},
		{"bad\n", "login --no-browser", 1, "expired, used or mistyped"},
	}},
	{name: "login refused", setup: func(m *machine.Machine) {
		m.Env["QITS_IDP_URL"] = m.URL + "/idp"
		m.Answers["POST /idp/token"] = `400 {"error":"invalid_client","error_description":"no"}`
	}, steps: []machineStep{{"good\n", "login --no-browser", 1, "HTTP 400, invalid_client: no"}}},
	{name: "login without a platform", steps: []machineStep{{"", "login", 2, "No platform named"}},
		differs: "No platform named"}, // --idp-url is gone
	{name: "git-credential", setup: func(m *machine.Machine) { m.SignInGit(gitHost, time.Hour) }, steps: []machineStep{
		{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 0, "password=access-0"},
		{"protocol=https\nhost=github.com\n\n", "git-credential get", 0, ""},
		{"protocol=ssh\nhost=githost.qits.example.test\n\n", "git-credential get", 0, ""},
		{"nonsense", "git-credential get", 0, ""},
		{"protocol=https\nhost=githost.qits.example.test\npassword=x\n\n", "git-credential store", 0, ""},
		{"protocol=https\nhost=githost.qits.example.test\npassword=other\n\n", "git-credential erase", 0, ""},
		{"protocol=https\nhost=GitHost.qits.example.test:443\npassword=access-0\n\n", "git-credential erase", 0, ""},
		{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 0, "password=access-1"},
	}},
	{name: "git-credential ended", setup: func(m *machine.Machine) {
		m.SignInGit(gitHost, -time.Minute)
		m.Answers["POST /idp/token"] = `400 {"error":"invalid_grant"}`
	}, steps: []machineStep{{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 0, "Git sign-in ended"}}},
	{name: "git-credential idp down", setup: func(m *machine.Machine) {
		m.SignInGit(gitHost, -time.Minute)
		m.Answers["POST /idp/token"] = `502 x`
	}, steps: []machineStep{{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 0, "Cannot refresh"}}},
	{name: "git-credential broken file", setup: func(m *machine.Machine) {
		m.Write("home/.config/qits/git.json", `{"credentials":{"x":{"refreshToken":"secret"}}}`, 0o600)
	},
		steps: []machineStep{{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 1, "is missing a field"}}},
	{name: "git-credential in a workspace", setup: func(m *machine.Machine) {
		m.Env["QITS_TOKEN"], m.Env["QITS_DOMAIN"] = "workspace-token", "example.test"
	}, steps: []machineStep{
		{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 0, "password=workspace-token"},
		{"protocol=https\nhost=evil.example\n\n", "git-credential get", 0, ""},
		{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential erase", 0, ""},
	}},
	{name: "git-credential in the platform", setup: func(m *machine.Machine) {
		m.SignInGit(gitHost, time.Hour)
		m.Env["QITS_PLATFORM"] = "true"
	}, steps: []machineStep{{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 0, ""}}},
	{name: "git-credential repairs the proxy", setup: everything, steps: []machineStep{
		{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 0, "password="},
		{"protocol=https\nhost=githost.qits.example.test\n\n", "git-credential get", 0, "password="},
	}},
	{name: "docker-credential", setup: signedIn, steps: []machineStep{
		{"<host>", "docker-credential get", 0, `"Secret":"access-0"`},
		{"http://<host>/v2/\n", "docker-credential get", 0, `"Username":"oauth2"`},
		{"https://index.docker.io/v1/", "docker-credential get", 1, "credentials not found"},
		{"", "docker-credential get", 1, "credentials not found"},
		{"x", "docker-credential store", 0, ""}, {"x", "docker-credential erase", 0, ""},
		{"", "docker-credential list", 0, "{}"}, {"", "docker-credential nonsense", 2, "Unknown action"},
	}},
	{name: "docker-credential refreshes", setup: func(m *machine.Machine) { m.SignIn(4 * time.Minute) }, steps: []machineStep{
		{"<host>", "docker-credential get", 0, `"Secret":"access-1"`}}},
	{name: "docker-credential idp down", setup: func(m *machine.Machine) {
		m.SignIn(4 * time.Minute)
		m.Answers["POST /idp/token"] = `500 x`
	}, steps: []machineStep{{"<host>", "docker-credential get", 1, "Cannot refresh the qits session"}}},
	{name: "docker-credential ended", setup: func(m *machine.Machine) {
		m.SignIn(time.Minute)
		m.Answers["POST /idp/token"] = `400 {"error":"invalid_grant"}`
	}, steps: []machineStep{{"<host>", "docker-credential get", 1, "The qits session has ended"}}},
	{name: "docker-credential signed out", steps: []machineStep{{"<host>", "docker-credential get", 1, "credentials not found"}}},

	{name: "registry-login on a fresh machine", setup: registries, steps: []machineStep{
		{"", "registry-login", 2, "not set up"},
		{"", "registry-login --configure --dry-run", 0, "_authToken=<token>"},
		{"", "registry-login --configure", 0, "Docker: <host>"},
		{"", "registry-login --configure --dry-run", 0, "No changes"},
		{"", "registry-login", 0, "Up to date"},
	}},
	{name: "registry-login keeps what is mine", setup: func(m *machine.Machine) {
		registries(m)
		m.Write("home/dot/npmrc", npmrcOfMine, 0o644)
		os.Symlink("dot/npmrc", m.Path("home/.npmrc"))
		m.Write("home/.m2/settings.xml", settingsOfMine, 0o664)
		m.Write("home/.config/go/env", "GOPROXY=direct\r\nGOFLAGS=-mod=mod\n", 0o644)
		m.Write("home/.netrc", "machine 127.0.0.1 login a password b\nmachine other login c password d", 0o600)
		m.Write("home/.docker/config.json", `{"auths":{"<root>":{},"x.dev.localhost:5000":{"auth":"c2VjcmV0"},"index.docker.io":{"auth":"bWluZQ=="}},"psFormat":"a\u0007<ä>/","n":10,"list":[1,{"a":[]}],"credHelpers":{"gcr.io":"gcloud"}}`, 0o644)
	}, steps: []machineStep{
		{"", "registry-login --configure --dry-run", 0, "outside the qits block"},
		{"", "registry-login --configure --remove-stale --dry-run", 0, "-machine 127.0.0.1"},
		{"", "registry-login --configure", 0, "Updated"},
		{"", "registry-login --configure --remove-stale", 0, "Removed the stored login for x.dev.localhost:5000"},
	}},
	{name: "registry-login with a companion", setup: func(m *machine.Machine) {
		joined(m)
		registries(m)
		m.Write("home/.npmrc", "https-proxy=http://a\nnoproxy=b\n", 0o600)
		m.Write("state/docker.info", "0\nDebian GNU/Linux\n", 0o644)
	}, steps: []machineStep{
		{"", "registry-login --configure", 0, "sudo tee /etc/systemd"},
		{"", "network-access down", 0, "Updated <root>/home/.npmrc"},
		{"", "registry-login", 0, "Proxy: none"},
	}},
	{name: "registry-login one-off", setup: registries, steps: []machineStep{
		{"", "registry-login --npmrc <root>/tmp/npmrc --maven-settings <root>/tmp/m/settings.xml", 0, "One-off login"},
		{"", "registry-login --netrc rel/netrc --go-env rel/env --dry-run", 0, "+GOAUTH=netrc"},
		{"", "registry-login --docker-config <root>/tmp/d.json", 0, "Docker:"},
		{"", "registry-login --configure --npmrc <root>/tmp/npmrc", 2, "inside the temporary directory"},
		{"", "registry-login --install-daemon", 2, "needs --configure"},
	}},
	{name: "registry-login names what it replaces", setup: func(m *machine.Machine) {
		registries(m)
		m.Write("home/.config/qits/registries.json", `{"npmrc":"/gone/a","mavenSettings":"/gone/b","npmRegistries":[],"mavenUrl":"http://x"}`, 0o600)
	}, steps: []machineStep{{"", "registry-login --configure", 0, "Replaced the recorded npm user config /gone/a"}}},
	{name: "registry-login installs the daemon", setup: registries, steps: []machineStep{
		{"", "registry-login --configure --install-daemon --dry-run", 0, "Would run: systemctl --user enable --now"},
		{"", "registry-login --configure --install-daemon", 0, "Enabled qits-session-daemon"},
		{"", "registry-login --configure --install-daemon", 0, "exists; left as it is"},
	}},
	{name: "registry-login without systemd", setup: func(m *machine.Machine) {
		registries(m)
		m.Write("state/systemctl.show-environment", "1\nno bus\n", 0o644)
	}, steps: []machineStep{{"", "registry-login --configure --install-daemon", 0, "no systemd user manager"}}},
	{name: "registry-login, systemctl fails", setup: func(m *machine.Machine) {
		registries(m)
		m.Write("state/systemctl.enable", "3\nno such unit\n", 0o644)
		m.Env["XDG_CONFIG_HOME"] = "<root>/home/with space%"
		m.Write("home/with space%/qits/t.json", m.Read("home/.config/qits/t.json"), 0o600)
	}, steps: []machineStep{{"", "registry-login --configure --install-daemon", 1, "failed (exit code 3): no such unit"}}},
	{name: "registry-login, no lists and no module prefix", setup: func(m *machine.Machine) {
		signedIn(m)
		delete(m.Env, "QITS_URL_LANDING")
	}, steps: []machineStep{{"", "registry-login --configure", 0, "using the default registries"}}},
	{name: "registry-login, GOENV=off and other places", setup: func(m *machine.Machine) {
		registries(m)
		m.Env["GOENV"], m.Env["NPM_CONFIG_USERCONFIG"], m.Env["DOCKER_CONFIG"] = "off", "<root>/home/elsewhere/npmrc", "<root>/home/docker"
	}, steps: []machineStep{{"", "registry-login --configure", 0, "GOENV=off"}}},
	{name: "registry-login refuses a broken Docker file", setup: func(m *machine.Machine) {
		registries(m)
		m.Write("home/.docker/config.json", `{"auths": secret`, 0o600)
	}, steps: []machineStep{{"", "registry-login --configure", 1, "is not valid JSON"}}},
	{name: "registry-login refuses a broken settings.xml", setup: func(m *machine.Machine) {
		registries(m)
		m.Write("home/.m2/settings.xml", `<project/>`, 0o600)
	}, steps: []machineStep{{"", "registry-login --configure", 1, "is not a Maven settings file"}}},
	{name: "registry-login signed out", steps: []machineStep{{"", "registry-login --configure", 2, "Not signed in"}}},

	{name: "network-access", setup: networked, steps: []machineStep{
		{"", "network-access status", 1, "not set up"},
		{"", "network-access up --name lap --dry-run", 0, "keygen"},
		{"", "network-access up --name lap", 0, "platform calls now go through the companion"},
		{"", "network-access up --name lap", 0, "peer p1"},
		{"", "network-access status --no-refresh", 0, "the companion is current"},
		{"", "network-access down --dry-run", 0, "docker rm -f"},
		{"", "network-access down --revoke --dry-run", 0, "docker volume rm"},
		{"", "network-access down", 0, "a later `up`"},
		{"", "network-access status", 1, "none: platform calls go direct"},
		{"", "network-access up --name lap", 0, "peer p1"},
		{"", "network-access down --revoke", 0, "peer p1 revoked"},
		{"", "network-access up --name Bad_Name", 2, "DNS label"},
	}},
	{name: "network-access follows Git and the registries", setup: func(m *machine.Machine) {
		networked(m)
		m.Write("home/.gitconfig", "[credential \""+gitHost+"\"]\n\thelper = !qits git-credential\n", 0o600)
		m.Write("home/.config/qits/registries.json", `{"npmrc":"<root>/home/.npmrc","mavenSettings":"<root>/home/s.xml","npmRegistries":["//a/"],"mavenUrl":"http://x"}`, 0o600)
	}, steps: []machineStep{
		{"", "network-access up --name lap", 0, "goes through the companion at"},
		{"", "network-access down", 0, "goes direct again"},
	}},
	{name: "network-access peer of an older qits", setup: func(m *machine.Machine) {
		joined(m)
		m.Answers["GET /network-access/api/peers/p1"] = `200 {"id":"p1","name":"lap","status":"ACTIVE","configCurrent":false,"publicKey":"` + machine.Key + `"}`
		m.Answers["POST /network-access/api/peers/p1/claim"] = `200 {"id":"p1","name":"lap","status":"ACTIVE","management":"CLI","configCurrent":false}`
	}, steps: []machineStep{
		{"", "network-access status --no-refresh", 1, "is now a CLI connection"},
		{"", "network-access status", 0, "bringing the companion current"},
	}},
	{name: "network-access peer is gone", setup: func(m *machine.Machine) {
		joined(m)
		m.Answers["GET /network-access/api/peers/p1"] = "404 {}"
		m.Answers["POST /network-access/api/peers/p1/revoke"] = "404 {}"
	}, steps: []machineStep{{"", "network-access status --no-refresh", 1, "revoked or gone"}, {"", "network-access down --revoke", 0, "is gone already"}}},
	{name: "network-access refusals", setup: func(m *machine.Machine) {
		joined(m)
		m.Answers["POST /network-access/api/peers/p1/claim"] = "403 {}"
		m.Answers["GET /network-access/api/peers/p1"] = `200 {"id":"p1","status":"REVOKED"}`
		m.Answers["POST /network-access/api/peers"] = `409 {"message":"taken"}`
		m.Answers["POST /network-access/api/peers/p1/revoke"] = `403 {"message":"not yours"}`
	}, steps: []machineStep{{"", "network-access up --name lap", 1, "already an active device"}, {"", "network-access down --revoke", 1, "HTTP 403"}}},
	{name: "network-access bad companion", setup: func(m *machine.Machine) {
		networked(m)
		m.Answers["GET /network-access/api/companion"] = `200 {"image":"--privileged","version":"1","entrypoint":"/x","user":"0"}`
	}, steps: []machineStep{{"", "network-access up --name lap", 1, "companion"}}, differs: "GET /network-access/api/companion"},
	{name: "network-access without docker", setup: func(m *machine.Machine) { joined(m); m.Remove("bin/docker") }, steps: []machineStep{
		{"", "network-access up --name lap", 3, "There is no docker on PATH"}, {"", "network-access down --revoke", 3, "There is no docker"},
		{"", "network-access status", 0, "unknown (no docker on PATH)"},
	}},
	{name: "network-access docker fails", setup: func(m *machine.Machine) {
		networked(m)
		m.Write("state/docker.keygen", "125\nboom\n", 0o644)
	}, steps: []machineStep{{"", "network-access up --name lap", 1, "failed (exit code 125): boom"}}},
	{name: "network-access docker is down", setup: func(m *machine.Machine) {
		networked(m)
		m.Write("state/docker.version", "1\nCannot connect\n", 0o644)
	}, steps: []machineStep{{"", "network-access up --name lap", 3, "Docker does not answer"}}},
	{name: "network-access pulls", setup: func(m *machine.Machine) {
		networked(m)
		m.Write("state/docker.inspect", "1\n", 0o644)
	}, steps: []machineStep{{"", "network-access up --name lap", 0, "peer p1"}}},
	{name: "network-access pull refused", setup: func(m *machine.Machine) {
		networked(m)
		m.Write("state/docker.inspect", "1\n", 0o644)
		m.Write("state/docker.pull", "1\nunauthorized\n", 0o644)
	}, steps: []machineStep{{"", "network-access up --name lap", 3, "The registry refused to pull"}}},
	{name: "network-access pull fails", setup: func(m *machine.Machine) {
		networked(m)
		m.Write("state/docker.inspect", "1\n", 0o644)
		m.Write("state/docker.pull", "1\nno route\n", 0o644)
	}, steps: []machineStep{{"", "network-access up --name lap", 1, "Joining by hand"}}},
	{name: "network-access in a workspace", setup: func(m *machine.Machine) {
		networked(m)
		m.Env["QITS_TOKEN"], m.Env["QITS_DOMAIN"] = "x", "example.test"
	}, steps: []machineStep{
		{"", "network-access up", 2, "is for a workstation"}, {"", "network-access up --dry-run --name a", 0, "dry run"}, {"", "network-access down --dry-run", 0, "dry run"},
		{"", "network-access status", 2, "is for a workstation"}, {"", "offboarding --yes", 2, "is for a workstation"},
		{"", "registry-login --configure", 2, "is for a workstation"}, {"x", "docker-credential get", 1, "not found"},
	}},
	{name: "the Docker daemon still has the proxy", setup: func(m *machine.Machine) {
		joined(m)
		m.Write("state/docker.info", "0\n"+m.URL+"\n", 0o644)
	}, steps: []machineStep{{"", "network-access down", 0, "still sends every pull"}}},

	{name: "onboarding", setup: onboard, steps: []machineStep{
		{"", "onboarding --name lap", 0, "Signed in? Run `qits login"},
		{"", "onboarding --name lap", 2, "has joined already"},
	}, differs: "Signed in? Run"}, // Java names the idp
	{name: "onboarding downloads the companion", setup: func(m *machine.Machine) {
		onboard(m)
		m.Write("state/docker.inspect", "1\n", 0o644)
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "does not find"}}},
	{name: "onboarding, a wrong digest", setup: func(m *machine.Machine) {
		onboard(m)
		m.Write("state/docker.inspect", "1\n", 0o644)
		m.Answers["GET /artifacts/public/companion/latest"] = "200 abd"
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "does not match its sha256"}}},
	{name: "onboarding, a short download", setup: func(m *machine.Machine) {
		onboard(m)
		m.Write("state/docker.inspect", "1\n", 0o644)
		m.Answers["GET /artifacts/public/companion/latest"] = "200 ab"
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "still unused"}}},
	{name: "onboarding with another image", setup: onboard, steps: []machineStep{
		{"", "onboarding --name lap --companion-image x", 2, "must be <image>:<version>"},
		{"", "onboarding --name lap --companion-image localhost:5000/a/b:1", 0, "companion localhost:5000/a/b:1"},
	}, differs: "Signed in? Run"},
	{name: "onboarding, the token", setup: onboard, steps: []machineStep{
		{"", "onboarding --token nonsense", 2, "That is not an onboarding token"},
		{"", "onboarding --token qits_onb_t_" + strings.Repeat("x", 43), 2, "a target's token"},
	}},
	{name: "onboarding without a token", steps: []machineStep{{"", "onboarding", 2, "No onboarding token"}}},
	{name: "onboarding is refused", setup: func(m *machine.Machine) {
		onboard(m)
		m.Answers["POST /onboarding/redeem"] = `403 {"error":"used"}`
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "The onboarding token was refused (HTTP 403, used)"}}},
	{name: "onboarding, the name is taken", setup: func(m *machine.Machine) {
		onboard(m)
		m.Answers["POST /onboarding/redeem"] = `409 {}`
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "pass another --name"}}},
	{name: "onboarding, the platform is busy", setup: func(m *machine.Machine) {
		onboard(m)
		m.Answers["POST /onboarding/redeem"] = `503 {"detail":"x"}`
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "try again in 7 s"}}},
	{name: "onboarding, the token is spent and docker fails", setup: func(m *machine.Machine) {
		onboard(m)
		m.Write("state/docker.configure", "1\nboom\n", 0o644)
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "The token is spent"}}},

	{name: "offboarding", setup: everything, steps: []machineStep{
		{"", "registry-login --configure", 0, ""},
		{"", "offboarding", 2, "asks before it removes anything"},
		{"", "offboarding --dry-run", 0, "take the qits block out of"},
		{"", "offboarding --yes", 0, "This workstation has left the platform."},
		{"", "offboarding --yes", 0, "Nothing to leave"},
	}},
	{name: "offboarding is refused", setup: func(m *machine.Machine) {
		everything(m)
		m.Answers["POST /network-access/api/peers/p1/revoke"] = `403 {}`
	}, steps: []machineStep{
		{"", "offboarding --yes", 1, "Nothing was removed"},
		{"", "offboarding --yes --force", 0, "STILL ACTIVE"},
	}},
	{name: "offboarding without docker", setup: func(m *machine.Machine) { joined(m); m.Remove("bin/docker") }, steps: []machineStep{
		{"", "offboarding --yes", 3, "cannot be removed without Docker"},
		{"", "offboarding --yes --force", 0, "container and volume stay"},
	}},
	{name: "offboarding with a daemon", setup: func(m *machine.Machine) {
		signedIn(m)
		m.Write("home/.config/systemd/user/qits-session-daemon.service", "mine", 0o644)
	}, steps: []machineStep{{"", "offboarding --dry-run", 0, "stop and disable"}, {"", "offboarding --yes", 0, "stopped and disabled"}}},
	{name: "a second session-daemon option", steps: []machineStep{{"", "session-daemon --margin 301", 2, "margin"}}, differs: "margin"},
}

// line is the step's arguments for this machine.
func (s machineStep) run(m *machine.Machine) machine.Result {
	fill := strings.NewReplacer("<host>", strings.TrimPrefix(m.URL, "http://"), "<root>", m.Root).Replace
	return m.Run(fill(s.stdin), strings.Fields(fill(s.args))...)
}

func playMachine(t *testing.T, program string, scene machineScene) (results []machine.Result) {
	t.Helper()
	m := machine.New(t, program)
	if scene.setup != nil {
		scene.setup(m)
	}
	for i, step := range scene.steps {
		if before := scene.before[i]; before != nil {
			before(m)
		}
		result := step.run(m)
		if scene.look != nil {
			result.Files["look"] = m.Plain(scene.look(m))
		}
		said := result.Out + result.Err
		if result.Exit != step.exit || !strings.Contains(said, step.says) {
			t.Errorf("%s: exit %d, want %d and %q\n%s", step.args, result.Exit, step.exit, step.says, said)
		}
		// Only the two helpers print a token, and only on stdout.
		if !strings.Contains(step.args, "-credential get") && secretText.MatchString(result.Out) || secretText.MatchString(result.Err) {
			t.Errorf("%s prints a token:\n%s", step.args, said)
		}
		for _, started := range result.Started {
			if secretText.MatchString(started) {
				t.Errorf("%s gives a token as an argument: %s", step.args, started)
			}
		}
		results = append(results, result)
	}
	return results
}

var secretText = regexp.MustCompile(`access-\d|refresh-\d|c2VjcmV0|bWluZQ|qits_onb_[a-z]_x`)

func init() { machineScenes = append(machineScenes, gitScenes...) }

func TestTheMachine(t *testing.T) {
	program := goBinary(t)
	for _, scene := range machineScenes {
		t.Run(scene.name, func(t *testing.T) { t.Parallel(); playMachine(t, program, scene) })
	}
}

// signInGit plays the browser of `qits git-login`.
func signInGit(t *testing.T, java bool, m *machine.Machine, change func(url.Values), args ...string) (string, int) {
	t.Helper()
	command := m.Command(append([]string{"git-login"}, args...)...)
	out := &strings.Builder{}
	command.Stdout, command.Stderr = out, out
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		_, page, ok := strings.Cut(m.Read("state/log"), "|")
		if page, _, ended := strings.Cut(page, "\n"); ok && ended {
			at, err := url.Parse(page)
			if err != nil {
				t.Fatal(err)
			}
			asked := at.Query()
			answer := url.Values{"code": {"good"}, "state": {asked.Get("state")}}
			change(answer)
			if asked.Get("client_id") != "qits-git-workstation" || asked.Get("audience") != "qits-platform" {
				t.Error(page)
			}
			response, err := http.Get(asked.Get("redirect_uri") + "?" + answer.Encode())
			if !java && (err != nil || response.StatusCode != 200) { // Java may end before it sent its page
				t.Error(response, err)
			}
			break
		}
	}
	command.Wait()
	return out.String(), command.ProcessState.ExitCode()
}

var gitLogins = []struct {
	name, args string
	change     func(url.Values)
	exit       int
	says       string
}{
	{"good", "--configure", func(url.Values) {}, 0, "Git is set up"},
	{"only shown", "", func(url.Values) {}, 0, "Or run `qits git-login --configure`"},
	{"another state", "", func(v url.Values) { v.Set("state", "x") }, 1, "its state differs"},
	{"refused", "", func(v url.Values) { v.Set("error", "access_denied") }, 1, "access_denied"},
	{"no code", "", func(v url.Values) { v.Del("code") }, 1, "holds no code"},
	{"a bad code", "", func(v url.Values) { v.Set("code", "bad") }, 1, "Nothing was saved"},
}

func playGitLogin(t *testing.T, program string, java bool) {
	for _, c := range gitLogins {
		t.Run(c.name, func(t *testing.T) {
			m := machine.New(t, program)
			joined(m)
			m.Write("home/.gitconfig", "# mine\n[user]\n\tname = Me ; x\n[credential]\n\thelper = store\n", 0o600)
			os.Rename(m.Path("home/.gitconfig"), m.Path("home/dotgit"))
			os.Symlink("dotgit", m.Path("home/.gitconfig"))
			said, exit := signInGit(t, java, m, c.change, strings.Fields(c.args)...)
			if exit != c.exit || !strings.Contains(said, c.says) || secretText.MatchString(said) {
				t.Errorf("exit %d\n%s", exit, said)
			}
			config := m.Read("home/.gitconfig")
			if set := strings.Contains(config, "git-credential"); set != (c.args != "") || !strings.HasPrefix(config, "# mine\n") {
				t.Error(config)
			}
			if set := strings.Contains(m.Read("home/.config/qits/git.json"), "access-1"); set != (c.exit == 0) {
				t.Error(m.Read("home/.config/qits/git.json"))
			}
		})
	}
}

func TestGitLogin(t *testing.T) { playGitLogin(t, goBinary(t), false) }
