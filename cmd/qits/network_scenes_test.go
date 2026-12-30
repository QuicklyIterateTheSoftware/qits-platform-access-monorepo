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

func TestNetworkAccessBrowser(t *testing.T) {
	prog := goBinary(t)

	t.Run("WSL set, status, custom URL guard, and remove", func(t *testing.T) {
		t.Parallel()
		m := machine.New(t, prog)
		joined(m)
		m.Env["WSL_DISTRO_NAME"] = "Ubuntu"
		m.Write("bin/powershell.exe", `#!/bin/sh
state="$FAKES/win.pac"
cmd=""
for a in "$@"; do cmd="$a"; done
printf '%s\n' "powershell|$cmd" >> "$FAKES/log"
case "$cmd" in
  *Get-ItemProperty*)
    [ -f "$state" ] && cat "$state"
    ;;
  *Set-ItemProperty*)
    val="${cmd#*-Value \'}"
    val="${val%%\'*}"
    printf '%s\n' "$val" > "$state"
    ;;
  *Remove-ItemProperty*)
    : > "$state"
    ;;
esac
exit 0
`, 0o755)

		res := m.Run("", "network-access", "browser")
		if res.Exit != 0 || !strings.Contains(res.Out, "Windows (WSL)") || !strings.Contains(res.Out, "/proxy.pac") {
			t.Fatalf("set: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}
		if !strings.Contains(strings.Join(res.Started, "\n"), "InternetSetOption([IntPtr]::Zero, 39") {
			t.Errorf("expected InternetSetOption 39 in powershell call, got %v", res.Started)
		}

		res = m.Run("", "network-access", "browser", "--status")
		if res.Exit != 0 || !strings.Contains(res.Out, "(active)") {
			t.Fatalf("status: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}

		// Custom PAC URL without --yes refuses with exit 2.
		m.Write("state/win.pac", "http://corp.example/proxy.pac\n", 0o644)
		res = m.Run("", "network-access", "browser")
		if res.Exit != 2 || !strings.Contains(res.Err, "corp.example") {
			t.Fatalf("custom without --yes: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}

		// With --yes replaces it.
		res = m.Run("", "network-access", "browser", "--yes")
		if res.Exit != 0 || !strings.Contains(res.Out, "browser proxy set") {
			t.Fatalf("custom with --yes: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}

		// Remove succeeds even when proxy is unreachable.
		m.Write("home/.config/qits/access.json", `{"peerId":"p1","proxy":"http://127.0.0.1:1"}`, 0o600)
		m.Write("state/win.pac", "http://127.0.0.1:1/proxy.pac\n", 0o644)
		res = m.Run("", "network-access", "browser", "--remove")
		if res.Exit != 0 || !strings.Contains(res.Out, "browser proxy removed") {
			t.Fatalf("remove: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}
	})

	t.Run("GNOME set, status, and remove", func(t *testing.T) {
		t.Parallel()
		m := machine.New(t, prog)
		joined(m)
		m.Env["XDG_CURRENT_DESKTOP"] = "ubuntu:GNOME"
		m.Write("state/gnome.mode", "'none'\n", 0o644)
		m.Write("state/gnome.url", "''\n", 0o644)
		m.Write("bin/gsettings", `#!/bin/sh
if [ "$1" = "get" ]; then
  if [ "$3" = "mode" ]; then cat "$FAKES/gnome.mode"; else cat "$FAKES/gnome.url"; fi
elif [ "$1" = "set" ]; then
  if [ "$3" = "mode" ]; then printf "'%s'\n" "$4" > "$FAKES/gnome.mode"; else printf "'%s'\n" "$4" > "$FAKES/gnome.url"; fi
fi
exit 0
`, 0o755)

		res := m.Run("", "network-access", "browser")
		if res.Exit != 0 || !strings.Contains(res.Out, "Linux (GNOME)") {
			t.Fatalf("gnome set: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}
		res = m.Run("", "network-access", "browser", "--status")
		if res.Exit != 0 || !strings.Contains(res.Out, "(active)") {
			t.Fatalf("gnome status: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}
		res = m.Run("", "network-access", "browser", "--remove")
		if res.Exit != 0 || strings.TrimSpace(m.Read("state/gnome.mode")) != "'none'" {
			t.Fatalf("gnome remove: exit=%d mode=%q out=%q err=%q", res.Exit, m.Read("state/gnome.mode"), res.Out, res.Err)
		}
	})

	t.Run("KDE set, status, and remove", func(t *testing.T) {
		t.Parallel()
		m := machine.New(t, prog)
		joined(m)
		m.Env["XDG_CURRENT_DESKTOP"] = "KDE"
		m.Write("state/kde.type", "0\n", 0o644)
		m.Write("state/kde.url", "\n", 0o644)
		m.Write("bin/kreadconfig6", `#!/bin/sh
if [ "$6" = "ProxyType" ]; then cat "$FAKES/kde.type"; else cat "$FAKES/kde.url"; fi
exit 0
`, 0o755)
		m.Write("bin/kwriteconfig6", `#!/bin/sh
if [ "$6" = "ProxyType" ]; then
  printf '%s\n' "$7" > "$FAKES/kde.type"
elif [ "$7" = "--delete" ]; then
  : > "$FAKES/kde.url"
else
  printf '%s\n' "$7" > "$FAKES/kde.url"
fi
exit 0
`, 0o755)

		res := m.Run("", "network-access", "browser")
		if res.Exit != 0 || !strings.Contains(res.Out, "Linux (KDE Plasma)") {
			t.Fatalf("kde set: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}
		res = m.Run("", "network-access", "browser", "--status")
		if res.Exit != 0 || !strings.Contains(res.Out, "(active)") {
			t.Fatalf("kde status: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}
		res = m.Run("", "network-access", "browser", "--remove")
		if res.Exit != 0 || strings.TrimSpace(m.Read("state/kde.type")) != "0" {
			t.Fatalf("kde remove: exit=%d type=%q out=%q err=%q", res.Exit, m.Read("state/kde.type"), res.Out, res.Err)
		}
	})

	t.Run("unhealthy proxy and non-workstation refusal", func(t *testing.T) {
		t.Parallel()
		m := machine.New(t, prog)
		joined(m)
		m.Answers["GET /healthz"] = "503 down"
		res := m.Run("", "network-access", "browser")
		if res.Exit != 1 || !strings.Contains(res.Err, "not healthy") {
			t.Fatalf("unhealthy: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}

		m.Env["QITS_TOKEN"] = "tok-part-1"
		res = m.Run("", "network-access", "browser")
		if res.Exit != 2 || !strings.Contains(res.Err, "is for a workstation") {
			t.Fatalf("non-workstation: exit=%d out=%q err=%q", res.Exit, res.Out, res.Err)
		}
	})
}
