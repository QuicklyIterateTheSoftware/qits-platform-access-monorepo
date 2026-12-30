package main

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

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
		m.Write("state/proc.version", "Linux version 6.8.0-generic\n", 0o644)
		m.Env["QITS_PROC_VERSION"] = m.Path("state/proc.version")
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
		m.Write("state/proc.version", "Linux version 6.8.0-generic\n", 0o644)
		m.Env["QITS_PROC_VERSION"] = m.Path("state/proc.version")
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
