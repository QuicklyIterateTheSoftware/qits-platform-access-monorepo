package main

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

// peerIs changes what network-access says about the peer.
func peerIs(fields string) func(*machine.Machine) {
	return func(m *machine.Machine) {
		joined(m)
		m.Answers["GET /network-access/api/peers/p1"] = `200 {"id":"p1","name":"lap",` + fields + `,"publicKey":"` + machine.Key + `"}`
	}
}

// moreScenes are played in Java too.
var moreScenes = []machineScene{
	{name: "status, the companion is ill", setup: func(m *machine.Machine) { joined(m); m.Answers["GET /healthz"] = "503 no handshake" }, steps: []machineStep{
		{"", "network-access status", 1, "HTTP 503"},
	}},
	{name: "status, the companion is silent", setup: func(m *machine.Machine) {
		joined(m)
		m.Write("home/.config/qits/access.json", `{"peerId":"p1","proxy":"http://127.0.0.1:1","image":"registry.example.test/qits/companion","version":"2026.1.1"}`, 0o600)
	}, steps: []machineStep{{"", "network-access status", 1, "no answer"}}},
	{name: "status, network-access refuses", setup: func(m *machine.Machine) {
		joined(m)
		m.Answers["GET /network-access/api/companion"] = "403 {}"
	}, steps: []machineStep{{"", "network-access status", 0, "could not ask network-access"}}, differs: "could not ask"},
	{name: "status, another companion and an older qits", setup: func(m *machine.Machine) {
		joined(m)
		m.Answers["GET /network-access/api/companion"] = strings.Replace(companionAnswer, "2026.1.1", "2026.2.2", 1)
		m.Write("home/.config/qits/access.json", `{"peerId":"p1","proxy":"`+m.URL+`","image":"registry.example.test/qits/companion","version":"2026.1.1","cli":"2026.1.1"}`, 0o600)
	}, steps: []machineStep{{"", "network-access status --no-refresh", 1, "the platform names the companion"}}},
	{name: "status, managed by hand", setup: peerIs(`"status":"ACTIVE","management":"MANUAL","configCurrent":true`), steps: []machineStep{
		{"", "network-access status --no-refresh", 0, "managed"},
	}},
	{name: "status, managed in a new way", setup: peerIs(`"status":"ACTIVE","management":"ROBOT"`), steps: []machineStep{
		{"", "network-access status --no-refresh", 0, "managed"},
	}},
	{name: "a broken access.json", setup: func(m *machine.Machine) {
		networked(m)
		m.Write("home/.config/qits/access.json", "{", 0o600)
	}, steps: []machineStep{{"", "network-access status", 1, "is not valid"}, {"", "network-access down", 1, "is not valid"}}},
	{name: "a broken gitconfig", setup: func(m *machine.Machine) {
		everything(m)
		m.Write("home/.gitconfig", "[credential\n", 0o600)
	}, steps: []machineStep{{"", "network-access down", 0, "could not"}}, differs: "could not keep Git's proxy"}, // Java says that git is not on the PATH
	{name: "onboarding, a refused request", setup: func(m *machine.Machine) {
		onboard(m)
		m.Answers["POST /onboarding/redeem"] = `400 {"error":"bad","detail":"no name"}`
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "The token was not used"}}},
	{name: "onboarding, an odd answer", setup: func(m *machine.Machine) {
		onboard(m)
		m.Answers["POST /onboarding/redeem"] = `201 {"kind":"DEVICE"}`
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "without a tunnel"}}},
	{name: "onboarding, no companion to download", setup: func(m *machine.Machine) {
		onboard(m)
		m.Answers["GET /artifacts/public/companion/latest.json"] = `404 {}`
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "HTTP 404"}}},
	{name: "onboarding, an odd companion", setup: func(m *machine.Machine) {
		onboard(m)
		m.Answers["GET /artifacts/public/companion/latest.json"] = `200 {"reference":"x"}`
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "no usable companion"}}},
	{name: "onboarding, a companion of another host", setup: func(m *machine.Machine) {
		onboard(m)
		m.Write("state/docker.inspect", "1\n", 0o644)
		m.Answers["GET /artifacts/public/companion/latest.json"] = strings.Replace(m.Answers["GET /artifacts/public/companion/latest.json"], "<url>", "http://evil.test", 1)
	}, steps: []machineStep{{"", "onboarding --name lap", 1, "another host"}}},
}

func init() { machineScenes = append(machineScenes, moreScenes...) }

// TestReads are the commands whose tables differ from Java's: cmd/compare
// compares what they send.
func TestReads(t *testing.T) {
	const phone = `{"id":"p2","name":"phone","ownerUsername":"kim","status":"ACTIVE","management":"MANUAL","configCurrent":false,"tunnelIp":"10.0.0.6"}`
	program := goBinary(t)
	for _, scene := range []machineScene{
		{name: "peers", setup: func(m *machine.Machine) {
			signedIn(m)
			m.Answers["GET /network-access/api/peers"] = `200 [` + phone + `,{"id":"n","name":"node","status":"ACTIVE","management":"PLATFORM","configCurrent":false},` +
				`{"id":"c","name":"cli","status":"ACTIVE","management":"CLI","configCurrent":false},{"id":"r","name":"old","status":"REVOKED"},{"id":"g","name":"good\u001b[31m","status":"ACTIVE","management":"CLI"}]`
			m.Answers["GET /network-access/api/peers/p2/config"] = "200 [Interface]\r\nDNS = \x1b[31m1\n"
			m.Answers["GET /network-access/api/peers/p2/app-config"] = "200 app\n"
		}, steps: []machineStep{
			{"", "network-access peers", 0, "not current: download it again"},
			{"", "network-access peers", 0, "not current: its runner updates it"},
			{"", "network-access peers", 0, "not current: the qits client"},
			{"", "network-access peers -o json", 0, `"phone"`},
			{"", "network-access config --peer p2", 0, "[Interface]\nDNS = "},
			{"", "network-access config --peer p2 --app", 0, "app\n"},
			{"", "network-access config --peer x", 1, "HTTP 404"},
		}},
		{name: "peers are refused", setup: signedIn, steps: []machineStep{{"", "network-access peers", 1, "HTTP 404"}}},
		{name: "tokens", setup: func(m *machine.Machine) {
			signedIn(m)
			m.Answers["GET /onboarding/api/tokens"] = `200 {"tokens":[{"id":"t1","label":"a","kind":"DEVICE","state":"REDEEMED","peerName":"lap"},{"id":"t2","label":"b","peerId":"p7"}]}`
			m.Answers["POST /onboarding/api/tokens"] = `201 {"id":"t1","kind":"DEVICE","token":"secret-once","page":"https://x/#t=1","line":"curl x"}`
		}, steps: []machineStep{
			{"", "onboarding tokens list --state REDEEMED --kind device --limit 5", 0, "p7"},
			{"", "onboarding tokens mint --kind device --label a --ttl 24h", 0, "secret-once"},
			{"", "onboarding tokens mint --kind target --label a", 2, "--target-id goes with"},
		}},
		{name: "no tokens", setup: func(m *machine.Machine) {
			signedIn(m)
			m.Answers["GET /onboarding/api/tokens"] = `200 {"tokens":[]}`
			m.Answers["POST /onboarding/api/tokens"] = `201 {"id":"t1"}`
		}, steps: []machineStep{
			{"", "onboarding tokens list", 0, "No onboarding tokens."},
			{"", "onboarding tokens mint --kind device --label a", 1, "carries none"},
		}},
		{name: "the platform of an onboarding", setup: func(m *machine.Machine) {
			onboard(m)
			delete(m.Env, "QITS_ONBOARDING_PUBLIC_BASE")
		}, steps: []machineStep{
			{"", "onboarding --name lap", 2, "QITS_ONBOARDING_PUBLIC_BASE"},
			{"", "onboarding --name lap", 2, "not a usable public address"},
			{"", "onboarding --name lap", 1, "Cannot reach"},
		}, before: map[int]func(*machine.Machine){
			1: func(m *machine.Machine) { m.Env["QITS_ONBOARDING_PUBLIC_BASE"] = "no address" },
			2: func(m *machine.Machine) { m.Env["QITS_ONBOARDING_PUBLIC_BASE"] = "http://127.0.0.1:1/onboarding" },
		}},
		{name: "git-login", steps: []machineStep{
			{"", "git-login", 2, "No platform named"},
			{"", "git-login --timeout 0", 2, "at least 1 second"},
			{"", "git-login --git-host ftp://x", 2, "http:// or https://"},
			{"", "git-login --timeout 1 --no-browser", 1, "did not come back within 1 s"},
			{"", "git-login --timeout 1 --no-browser", 2, "Cannot tell the git host"},
		}, before: map[int]func(*machine.Machine){
			1: func(m *machine.Machine) { m.Env["QITS_IDP_URL"] = m.URL + "/idp" },
			4: func(m *machine.Machine) { delete(m.Env, "QITS_GIT_HOST_URL"); delete(m.Env, "QITS_GITHOST_URL") },
		}},
	} {
		t.Run(scene.name, func(t *testing.T) { t.Parallel(); playMachine(t, program, scene) })
	}
}
