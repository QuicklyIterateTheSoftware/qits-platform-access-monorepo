package main

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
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
}

func init() { machineScenes = append(machineScenes, moreScenes...) }

// A computer that left comes back with a link of Add device (qits-5483).
func TestOffboardingNamesTheWayBack(t *testing.T) {
	playMachine(t, goBinary(t), machineScene{setup: everything, steps: []machineStep{{"", "offboarding --yes", 0,
		"Show a link, open the link in this computer's browser, and turn on the WireGuard config it gives. Then sign in: QITS_DOMAIN=example.test qits login"}}})
}

// TestReads are the commands whose tables differ from Java's: cmd/compare
// compares what they send.
func TestReads(t *testing.T) {
	program := goBinary(t)
	for _, scene := range []machineScene{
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

// qits-onboarding is retired (qits-5483): no command asks it.
func TestNoOnboarding(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	generated, _ := index.Commands(shipped.Services, index.Index{})
	var names []string
	for _, c := range generated {
		names = append(names, c.Command)
	}
	for _, c := range handWritten {
		names = append(names, c.Command.Command)
	}
	for _, name := range names {
		if strings.HasPrefix(name, "onboarding") {
			t.Error("still there:", name)
		}
	}
}
