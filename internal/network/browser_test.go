package network

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

type fakeFileInfo struct{ name string }

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return 0 }
func (f fakeFileInfo) Mode() fs.FileMode  { return 0o755 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return false }
func (f fakeFileInfo) Sys() any           { return nil }

func newBrowserCall(t *testing.T, env platform.Env, values map[string]any, stdin string, terminal bool) (*handwritten.Call, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	if env == nil {
		env = platform.Env{}
	}
	if _, ok := env["XDG_CONFIG_HOME"]; !ok {
		env["XDG_CONFIG_HOME"] = t.TempDir()
	}
	var out, errBuf bytes.Buffer
	call := &handwritten.Call{
		Line:     &command.Line{Values: values},
		In:       strings.NewReader(stdin),
		Terminal: terminal,
		Out:      &out,
		Err:      &errBuf,
		Platform: &platform.Platform{Env: env},
	}
	return call, &out, &errBuf
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var fe *failure.Error
	if errors.As(err, &fe) {
		return fe.Exit
	}
	return 1
}

func baseBrowserHost(env platform.Env) browserHost {
	return browserHost{
		goos:     "linux",
		env:      env,
		readFile: func(string) ([]byte, error) { return []byte("Linux version 6.8.0-generic"), nil },
		stat:     func(string) (os.FileInfo, error) { return nil, fs.ErrNotExist },
		find:     func(map[string]string, string) string { return "" },
		run:      func(context.Context, program.Command) (program.Result, error) { return program.Result{}, nil },
		healthy: func(context.Context, string) access.Health {
			return access.Health{Status: 200, Body: `{"peerId":"p1"}`}
		},
	}
}

func TestDetectBrowserSystem(t *testing.T) {
	ctx := t.Context()

	t.Run("macOS", func(t *testing.T) {
		h := baseBrowserHost(platform.Env{})
		h.goos = "darwin"
		sys := h.detectSystem(ctx)
		if sys.kind != systemMacOS || sys.name != "macOS" {
			t.Fatalf("got %+v, want macOS", sys)
		}
	})

	t.Run("WSL via env", func(t *testing.T) {
		for _, key := range []string{"WSL_DISTRO_NAME", "WSL_INTEROP"} {
			env := platform.Env{key: "Ubuntu"}
			h := baseBrowserHost(env)
			h.find = func(_ map[string]string, name string) string {
				if name == "powershell.exe" {
					return "/usr/bin/powershell.exe"
				}
				return ""
			}
			sys := h.detectSystem(ctx)
			if sys.kind != systemWSL || sys.psPath != "/usr/bin/powershell.exe" {
				t.Fatalf("%s: got %+v", key, sys)
			}
		}
	})

	t.Run("WSL via /proc/version and fallback powershell path", func(t *testing.T) {
		h := baseBrowserHost(platform.Env{})
		h.readFile = func(path string) ([]byte, error) {
			if path == "/proc/version" {
				return []byte("Linux version 5.15.146.1-microsoft-standard-WSL2"), nil
			}
			return nil, fs.ErrNotExist
		}
		h.stat = func(path string) (os.FileInfo, error) {
			if path == wslPowerShell {
				return fakeFileInfo{"powershell.exe"}, nil
			}
			return nil, fs.ErrNotExist
		}
		sys := h.detectSystem(ctx)
		if sys.kind != systemWSL || sys.psPath != wslPowerShell {
			t.Fatalf("got %+v, want WSL with fallback psPath", sys)
		}
	})

	t.Run("QITS_PROC_VERSION overrides /proc/version", func(t *testing.T) {
		h := baseBrowserHost(platform.Env{
			"XDG_CURRENT_DESKTOP": "ubuntu:GNOME",
			"QITS_PROC_VERSION":   "/fake/proc/version",
		})
		h.readFile = func(path string) ([]byte, error) {
			if path == "/proc/version" {
				return []byte("Linux version 5.15.146.1-microsoft-standard-WSL2"), nil
			}
			if path == "/fake/proc/version" {
				return []byte("Linux version 6.8.0-generic"), nil
			}
			return nil, fs.ErrNotExist
		}
		h.find = func(_ map[string]string, name string) string {
			if name == "gsettings" {
				return "/usr/bin/gsettings"
			}
			return ""
		}
		sys := h.detectSystem(ctx)
		if sys.kind != systemGNOME || sys.gsettings != "/usr/bin/gsettings" {
			t.Fatalf("got %+v, want GNOME", sys)
		}
	})

	t.Run("GNOME via XDG_CURRENT_DESKTOP", func(t *testing.T) {
		h := baseBrowserHost(platform.Env{"XDG_CURRENT_DESKTOP": "ubuntu:GNOME"})
		h.find = func(_ map[string]string, name string) string {
			if name == "gsettings" {
				return "/usr/bin/gsettings"
			}
			return ""
		}
		sys := h.detectSystem(ctx)
		if sys.kind != systemGNOME || sys.gsettings != "/usr/bin/gsettings" {
			t.Fatalf("got %+v, want GNOME", sys)
		}
	})

	t.Run("GNOME via gsettings schema fallback", func(t *testing.T) {
		h := baseBrowserHost(platform.Env{})
		h.find = func(_ map[string]string, name string) string {
			if name == "gsettings" {
				return "/usr/bin/gsettings"
			}
			return ""
		}
		h.run = func(_ context.Context, cmd program.Command) (program.Result, error) {
			if len(cmd.Args) == 2 && cmd.Args[1] == "list-schemas" {
				return program.Result{Exit: 0, Out: "org.gnome.desktop.interface\norg.gnome.system.proxy\n"}, nil
			}
			return program.Result{Exit: 1}, nil
		}
		sys := h.detectSystem(ctx)
		if sys.kind != systemGNOME {
			t.Fatalf("got %+v, want GNOME", sys)
		}
	})

	t.Run("KDE Plasma prefers kreadconfig6 over gsettings", func(t *testing.T) {
		h := baseBrowserHost(platform.Env{"XDG_CURRENT_DESKTOP": "KDE"})
		h.find = func(_ map[string]string, name string) string {
			switch name {
			case "gsettings", "kreadconfig6", "kwriteconfig6":
				return "/usr/bin/" + name
			}
			return ""
		}
		sys := h.detectSystem(ctx)
		if sys.kind != systemKDE || sys.kread != "/usr/bin/kreadconfig6" || sys.kwrite != "/usr/bin/kwriteconfig6" {
			t.Fatalf("got %+v, want KDE with v6 tools", sys)
		}
	})

	t.Run("KDE Plasma falls back to kreadconfig5", func(t *testing.T) {
		h := baseBrowserHost(platform.Env{"XDG_CURRENT_DESKTOP": "KDE"})
		h.find = func(_ map[string]string, name string) string {
			switch name {
			case "kreadconfig5", "kwriteconfig5":
				return "/usr/bin/" + name
			}
			return ""
		}
		sys := h.detectSystem(ctx)
		if sys.kind != systemKDE || sys.kread != "/usr/bin/kreadconfig5" || sys.kwrite != "/usr/bin/kwriteconfig5" {
			t.Fatalf("got %+v, want KDE with v5 tools", sys)
		}
	})

	t.Run("unsupported headless Linux", func(t *testing.T) {
		h := baseBrowserHost(platform.Env{})
		sys := h.detectSystem(ctx)
		if sys.kind != systemUnsupported {
			t.Fatalf("got %+v, want unsupported", sys)
		}
	})
}

func TestBrowserWSLBackend(t *testing.T) {
	ctx := t.Context()
	env := platform.Env{"WSL_DISTRO_NAME": "Ubuntu"}

	var currentURL string
	var ranScripts []string

	makeHost := func() browserHost {
		h := baseBrowserHost(env)
		h.find = func(_ map[string]string, name string) string {
			if name == "powershell.exe" {
				return "/usr/bin/powershell.exe"
			}
			return ""
		}
		h.run = func(_ context.Context, cmd program.Command) (program.Result, error) {
			if len(cmd.Args) < 5 || cmd.Args[0] != "/usr/bin/powershell.exe" || cmd.Args[1] != "-NoProfile" || cmd.Args[2] != "-NonInteractive" || cmd.Args[3] != "-Command" {
				t.Fatalf("unexpected powershell args: %v", cmd.Args)
			}
			script := cmd.Args[4]
			ranScripts = append(ranScripts, script)
			switch {
			case strings.Contains(script, "Get-ItemProperty"):
				return program.Result{Exit: 0, Out: currentURL + "\r\n"}, nil
			case strings.Contains(script, "Set-ItemProperty"):
				if !strings.Contains(script, "InternetSetOption([IntPtr]::Zero, 39, [IntPtr]::Zero, 0)") ||
					!strings.Contains(script, "InternetSetOption([IntPtr]::Zero, 37, [IntPtr]::Zero, 0)") {
					t.Errorf("missing InternetSetOption 39/37 in script: %s", script)
				}
				currentURL = access.DefaultProxy + "/proxy.pac"
				return program.Result{Exit: 0}, nil
			case strings.Contains(script, "Remove-ItemProperty"):
				if !strings.Contains(script, "InternetSetOption([IntPtr]::Zero, 39, [IntPtr]::Zero, 0)") ||
					!strings.Contains(script, "InternetSetOption([IntPtr]::Zero, 37, [IntPtr]::Zero, 0)") {
					t.Errorf("missing InternetSetOption 39/37 in remove script: %s", script)
				}
				currentURL = ""
				return program.Result{Exit: 0}, nil
			}
			return program.Result{Exit: 1, Err: "unknown script"}, nil
		}
		return h
	}

	// Set when unset
	call, out, _ := newBrowserCall(t, env, map[string]any{}, "", false)
	if err := runBrowser(ctx, call, makeHost()); err != nil {
		t.Fatalf("set failed: %v", err)
	}
	if !strings.Contains(out.String(), "browser proxy set to http://127.0.0.1:47813/proxy.pac (Windows (WSL))") {
		t.Errorf("unexpected output: %s", out.String())
	}

	// Idempotent set when already set
	ranScripts = nil
	call, out, _ = newBrowserCall(t, env, map[string]any{}, "", false)
	if err := runBrowser(ctx, call, makeHost()); err != nil {
		t.Fatalf("idempotent set failed: %v", err)
	}
	if !strings.Contains(out.String(), "already set") || len(ranScripts) != 1 {
		t.Errorf("expected idempotent read-only run, got %d scripts, out=%q", len(ranScripts), out.String())
	}

	// Status when active
	call, out, _ = newBrowserCall(t, env, map[string]any{"status": true}, "", false)
	if err := runBrowser(ctx, call, makeHost()); err != nil {
		t.Fatalf("status failed: %v", err)
	}
	if !strings.Contains(out.String(), "Windows (WSL)") || !strings.Contains(out.String(), "(active)") {
		t.Errorf("unexpected status output: %s", out.String())
	}

	// Remove works even when proxy is down
	h := makeHost()
	h.healthy = func(context.Context, string) access.Health { return access.Health{} }
	call, out, _ = newBrowserCall(t, env, map[string]any{"remove": true}, "", false)
	if err := runBrowser(ctx, call, h); err != nil {
		t.Fatalf("remove failed: %v", err)
	}
	if !strings.Contains(out.String(), "browser proxy removed") {
		t.Errorf("unexpected remove output: %s", out.String())
	}

	// Idempotent remove when already unset
	ranScripts = nil
	call, out, _ = newBrowserCall(t, env, map[string]any{"remove": true}, "", false)
	if err := runBrowser(ctx, call, h); err != nil {
		t.Fatalf("idempotent remove failed: %v", err)
	}
	if !strings.Contains(out.String(), "is not set") || len(ranScripts) != 1 {
		t.Errorf("expected idempotent remove, got %d scripts, out=%q", len(ranScripts), out.String())
	}

	// Status when unset returns exit 1
	call, out, _ = newBrowserCall(t, env, map[string]any{"status": true}, "", false)
	if err := runBrowser(ctx, call, h); exitCodeOf(err) != 1 {
		t.Fatalf("expected exit 1 for unset status, got %v", err)
	}
	if !strings.Contains(out.String(), "not set") {
		t.Errorf("unexpected unset status output: %s", out.String())
	}
}

func TestBrowserWSLInteropFailureHint(t *testing.T) {
	ctx := t.Context()
	env := platform.Env{"WSL_DISTRO_NAME": "Ubuntu"}
	h := baseBrowserHost(env)
	h.find = func(_ map[string]string, name string) string {
		if name == "powershell.exe" {
			return "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
		}
		return ""
	}
	h.run = func(context.Context, program.Command) (program.Result, error) {
		return program.Result{}, &os.PathError{Op: "fork/exec", Path: wslPowerShell, Err: syscall.ENOEXEC}
	}

	call, _, _ := newBrowserCall(t, env, map[string]any{}, "", false)
	err := runBrowser(ctx, call, h)
	if exitCodeOf(err) != 1 {
		t.Fatalf("expected exit 1, got %v", err)
	}
	if !strings.Contains(err.Error(), "sudo systemctl restart systemd-binfmt") ||
		!strings.Contains(err.Error(), "http://127.0.0.1:47813/proxy.pac") {
		t.Errorf("expected binfmt hint and PAC URL, got: %v", err)
	}
}

func TestBrowserGNOMEBackend(t *testing.T) {
	ctx := t.Context()
	env := platform.Env{"XDG_CURRENT_DESKTOP": "GNOME"}
	mode, url := "none", ""

	h := baseBrowserHost(env)
	h.find = func(_ map[string]string, name string) string {
		if name == "gsettings" {
			return "/usr/bin/gsettings"
		}
		return ""
	}
	h.run = func(_ context.Context, cmd program.Command) (program.Result, error) {
		if cmd.Args[1] == "get" {
			if cmd.Args[3] == "mode" {
				return program.Result{Out: "'" + mode + "'\n"}, nil
			}
			return program.Result{Out: "'" + url + "'\n"}, nil
		}
		if cmd.Args[1] == "set" {
			if cmd.Args[3] == "mode" {
				mode = cmd.Args[4]
			} else if cmd.Args[3] == "autoconfig-url" {
				url = cmd.Args[4]
			}
			return program.Result{}, nil
		}
		return program.Result{Exit: 1}, nil
	}

	call, out, _ := newBrowserCall(t, env, map[string]any{}, "", false)
	if err := runBrowser(ctx, call, h); err != nil {
		t.Fatalf("gnome set failed: %v", err)
	}
	if mode != "auto" || url != "http://127.0.0.1:47813/proxy.pac" || !strings.Contains(out.String(), "Linux (GNOME)") {
		t.Fatalf("mode=%q url=%q out=%q", mode, url, out.String())
	}

	call, _, _ = newBrowserCall(t, env, map[string]any{"remove": true}, "", false)
	if err := runBrowser(ctx, call, h); err != nil {
		t.Fatalf("gnome remove failed: %v", err)
	}
	if mode != "none" || url != "" {
		t.Fatalf("expected mode=none url='', got mode=%q url=%q", mode, url)
	}
}

func TestBrowserKDEBackend(t *testing.T) {
	ctx := t.Context()
	env := platform.Env{"XDG_CURRENT_DESKTOP": "KDE"}
	proxyType, scriptURL := "0", ""
	notified := false

	h := baseBrowserHost(env)
	h.find = func(_ map[string]string, name string) string {
		switch name {
		case "kreadconfig6", "kwriteconfig6", "dbus-send":
			return "/usr/bin/" + name
		}
		return ""
	}
	h.run = func(_ context.Context, cmd program.Command) (program.Result, error) {
		switch cmd.Args[0] {
		case "/usr/bin/kreadconfig6":
			if cmd.Args[6] == kdeProxyTypeKey {
				return program.Result{Out: proxyType + "\n"}, nil
			}
			return program.Result{Out: scriptURL + "\n"}, nil
		case "/usr/bin/kwriteconfig6":
			key := cmd.Args[6]
			val := cmd.Args[7]
			if key == kdeProxyTypeKey {
				proxyType = val
			} else if key == kdeProxyScriptKey {
				if val == "--delete" {
					scriptURL = ""
				} else {
					scriptURL = val
				}
			}
			return program.Result{}, nil
		case "/usr/bin/dbus-send":
			notified = true
			return program.Result{}, nil
		}
		return program.Result{Exit: 1}, nil
	}

	call, out, _ := newBrowserCall(t, env, map[string]any{}, "", false)
	if err := runBrowser(ctx, call, h); err != nil {
		t.Fatalf("kde set failed: %v", err)
	}
	if proxyType != "2" || scriptURL != "http://127.0.0.1:47813/proxy.pac" || !notified || !strings.Contains(out.String(), "Linux (KDE Plasma)") {
		t.Fatalf("proxyType=%q scriptURL=%q notified=%v out=%q", proxyType, scriptURL, notified, out.String())
	}

	notified = false
	call, _, _ = newBrowserCall(t, env, map[string]any{"remove": true}, "", false)
	if err := runBrowser(ctx, call, h); err != nil {
		t.Fatalf("kde remove failed: %v", err)
	}
	if proxyType != "0" || scriptURL != "" || !notified {
		t.Fatalf("expected proxyType=0 scriptURL='' notified=true, got %q %q %v", proxyType, scriptURL, notified)
	}
}

func TestBrowserCustomURLProtection(t *testing.T) {
	ctx := t.Context()
	env := platform.Env{"XDG_CURRENT_DESKTOP": "GNOME"}
	const customPAC = "http://corp.example/proxy.pac"

	makeHost := func(mode, url *string) browserHost {
		h := baseBrowserHost(env)
		h.find = func(_ map[string]string, name string) string {
			if name == "gsettings" {
				return "/usr/bin/gsettings"
			}
			return ""
		}
		h.run = func(_ context.Context, cmd program.Command) (program.Result, error) {
			if cmd.Args[1] == "get" {
				if cmd.Args[3] == "mode" {
					return program.Result{Out: "'" + *mode + "'\n"}, nil
				}
				return program.Result{Out: "'" + *url + "'\n"}, nil
			}
			if cmd.Args[1] == "set" {
				if cmd.Args[3] == "mode" {
					*mode = cmd.Args[4]
				} else {
					*url = cmd.Args[4]
				}
				return program.Result{}, nil
			}
			return program.Result{Exit: 1}, nil
		}
		return h
	}

	// Non-terminal without --yes: exit 2, unchanged
	mode, url := "auto", customPAC
	call, _, _ := newBrowserCall(t, env, map[string]any{}, "", false)
	if err := runBrowser(ctx, call, makeHost(&mode, &url)); exitCodeOf(err) != failure.Usage {
		t.Fatalf("expected exit 2, got %v", err)
	}
	if url != customPAC {
		t.Fatalf("custom URL was modified: %q", url)
	}

	// Terminal with "no": exit 1, unchanged
	call, out, _ := newBrowserCall(t, env, map[string]any{}, "no\n", true)
	if err := runBrowser(ctx, call, makeHost(&mode, &url)); exitCodeOf(err) != failure.Failed {
		t.Fatalf("expected exit 1, got %v", err)
	}
	if url != customPAC || !strings.Contains(out.String(), customPAC) {
		t.Fatalf("url=%q out=%q", url, out.String())
	}

	// Terminal with "yes": replaces
	call, _, _ = newBrowserCall(t, env, map[string]any{}, "yes\n", true)
	if err := runBrowser(ctx, call, makeHost(&mode, &url)); err != nil {
		t.Fatalf("expected success with terminal yes, got %v", err)
	}
	if url != "http://127.0.0.1:47813/proxy.pac" {
		t.Fatalf("url was not updated: %q", url)
	}

	// Remove with custom URL: non-terminal without --yes refuses (exit 2); with --yes succeeds
	mode, url = "auto", customPAC
	call, _, _ = newBrowserCall(t, env, map[string]any{"remove": true}, "", false)
	if err := runBrowser(ctx, call, makeHost(&mode, &url)); exitCodeOf(err) != failure.Usage {
		t.Fatalf("expected exit 2 on remove without --yes, got %v", err)
	}
	call, _, _ = newBrowserCall(t, env, map[string]any{"remove": true, "yes": true}, "", false)
	if err := runBrowser(ctx, call, makeHost(&mode, &url)); err != nil {
		t.Fatalf("expected remove --yes to succeed, got %v", err)
	}
	if mode != "none" || url != "" {
		t.Fatalf("expected cleared state, got mode=%q url=%q", mode, url)
	}
}

func TestBrowserGuardsAndUnsupported(t *testing.T) {
	ctx := t.Context()

	t.Run("unhealthy proxy refuses before setting", func(t *testing.T) {
		env := platform.Env{"XDG_CURRENT_DESKTOP": "GNOME"}
		h := baseBrowserHost(env)
		h.healthy = func(context.Context, string) access.Health { return access.Health{Status: 503, Body: "no handshake"} }
		call, _, _ := newBrowserCall(t, env, map[string]any{}, "", false)
		err := runBrowser(ctx, call, h)
		if exitCodeOf(err) != 1 || !strings.Contains(err.Error(), "sudo nodes-agent status") {
			t.Fatalf("expected unhealthy error with guidance, got %v", err)
		}
	})

	t.Run("unreachable proxy refuses before setting", func(t *testing.T) {
		env := platform.Env{"XDG_CURRENT_DESKTOP": "GNOME"}
		h := baseBrowserHost(env)
		h.healthy = func(context.Context, string) access.Health { return access.Health{} }
		call, _, _ := newBrowserCall(t, env, map[string]any{}, "", false)
		err := runBrowser(ctx, call, h)
		if exitCodeOf(err) != 1 || !strings.Contains(err.Error(), "QITS_NETWORK_ACCESS_PROXY") {
			t.Fatalf("expected unreachable error with guidance, got %v", err)
		}
	})

	t.Run("macOS prints PAC URL and manual steps", func(t *testing.T) {
		env := platform.Env{}
		h := baseBrowserHost(env)
		h.goos = "darwin"
		call, out, _ := newBrowserCall(t, env, map[string]any{}, "", false)
		if err := runBrowser(ctx, call, h); exitCodeOf(err) != 1 {
			t.Fatalf("expected exit 1 on macOS, got %v", err)
		}
		if !strings.Contains(out.String(), "qits-i-46") || !strings.Contains(out.String(), "http://127.0.0.1:47813/proxy.pac") {
			t.Errorf("unexpected macOS output: %s", out.String())
		}
	})

	t.Run("unsupported Linux prints PAC URL and manual steps", func(t *testing.T) {
		env := platform.Env{}
		h := baseBrowserHost(env)
		call, out, _ := newBrowserCall(t, env, map[string]any{}, "", false)
		if err := runBrowser(ctx, call, h); exitCodeOf(err) != 1 {
			t.Fatalf("expected exit 1 on unsupported Linux, got %v", err)
		}
		if !strings.Contains(out.String(), "http://127.0.0.1:47813/proxy.pac") {
			t.Errorf("unexpected unsupported Linux output: %s", out.String())
		}
	})

	t.Run("mutually exclusive flags exit 2", func(t *testing.T) {
		env := platform.Env{}
		call, _, _ := newBrowserCall(t, env, map[string]any{"status": true, "remove": true}, "", false)
		if err := runBrowser(ctx, call, baseBrowserHost(env)); exitCodeOf(err) != failure.Usage {
			t.Fatalf("expected exit 2, got %v", err)
		}
	})

	t.Run("refuses with QITS_TOKEN", func(t *testing.T) {
		env := platform.Env{"QITS_TOKEN": "tok-part-1"}
		call, _, _ := newBrowserCall(t, env, map[string]any{}, "", false)
		if err := runBrowser(ctx, call, baseBrowserHost(env)); exitCodeOf(err) != failure.Usage {
			t.Fatalf("expected exit 2 with QITS_TOKEN, got %v", err)
		}
	})
}
