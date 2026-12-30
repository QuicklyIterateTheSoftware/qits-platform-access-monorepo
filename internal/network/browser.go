package network

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Groups are the texts of the network-access group.
var Groups = map[string]index.Group{
	"network-access": {
		Summary: "Connects this workstation's browser to the platform's private apps through the local proxy on 127.0.0.1:47813.",
		Notes: []string{
			"A browser reaches the platform's private apps when its proxy auto-config URL is http://127.0.0.1:47813/proxy.pac; `qits network-access browser` sets that up on Windows (from WSL) and Linux.",
			"QITS_NETWORK_ACCESS_PROXY=<url> names the proxy's address instead of access.json's.",
		},
	},
}

const (
	onThisMachine = "it configures browser proxy settings on your machine"
	elsewhere     = "qits network-access is for a workstation: host containers reach the platform's services over the overlay."
)

// said ends a command with exit code 1 when stdout says why.
var said = &failure.Error{Exit: failure.Failed}

var browserCommand = handwritten.Command{NoMCP: onThisMachine, Behaves: handwritten.Local, Run: browser, Command: index.Command{
	Command: "network-access browser",
	Summary: "Connects your browser to the platform by setting the system proxy auto-config URL to the platform proxy's PAC address.",
	Notes: []string{
		"Automatically detects macOS, Windows from WSL, Linux GNOME, Linux KDE Plasma, or unsupported/headless Linux.",
		"On Windows from WSL, sets HKCU AutoConfigURL via PowerShell and notifies running browsers (InternetSetOption 39 and 37). On GNOME it uses gsettings; on KDE Plasma it uses kreadconfig/kwriteconfig.",
		"Before setting, it checks that the proxy answers healthy. If a different auto-config URL is already set, it asks on the terminal or requires --yes.",
		"On macOS (tracked in qits-i-46) and unsupported Linux desktops, it prints the PAC URL and manual configuration steps.",
	},
	Examples: []string{"qits network-access browser", "qits network-access browser --status", "qits network-access browser --remove"},
	ExitCodes: []string{
		"The proxy auto-config URL is set (or already set), removed, or (with --status) active and pointing at qits.",
		"The proxy is unreachable, the system is unsupported, configuring failed, or (with --status) not set to qits.",
		"Used wrongly, not on a workstation, or another auto-config URL is set without a terminal and without --yes.",
	},
	NoOutput: true,
	Args: []index.Arg{
		{Key: "status", Options: []string{"--status"}, Type: "boolean", Description: "Report the detected system and current proxy auto-config URL without changing anything."},
		{Key: "remove", Options: []string{"--remove"}, Type: "boolean", Description: "Remove the qits proxy auto-config URL."},
		{Key: "yes", Options: []string{"--yes"}, Type: "boolean", Description: "Confirm overwriting or removing a different existing auto-config URL without prompting."},
	},
}}

const (
	browserLimit        = 15 * time.Second
	wslPowerShell       = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
	gnomeProxySchema    = "org.gnome.system.proxy"
	kdeProxyFile        = "kioslaverc"
	kdeProxyGroup       = "Proxy Settings"
	kdeProxyTypeKey     = "ProxyType"
	kdeProxyScriptKey   = "Proxy Config Script"
	winInternetSettings = `HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	winAutoConfigKey    = "AutoConfigURL"
)

// browserHost isolates OS/desktop detection and external commands for tests.
type browserHost struct {
	goos     string
	env      platform.Env
	readFile func(string) ([]byte, error)
	stat     func(string) (os.FileInfo, error)
	find     func(map[string]string, string) string
	run      func(context.Context, program.Command) (program.Result, error)
	healthy  func(context.Context, string) access.Health
}

func defaultBrowserHost(env platform.Env) browserHost {
	return browserHost{
		goos:     runtime.GOOS,
		env:      env,
		readFile: os.ReadFile,
		stat:     os.Stat,
		find:     program.Find,
		run:      program.Run,
		healthy:  access.Healthy,
	}
}

type browserSystemKind int

const (
	systemUnsupported browserSystemKind = iota
	systemMacOS
	systemWSL
	systemGNOME
	systemKDE
)

type browserSystem struct {
	kind      browserSystemKind
	name      string
	psPath    string
	gsettings string
	kread     string
	kwrite    string
}

type pacState struct {
	active bool
	mode   string
	url    string
}

func browser(ctx context.Context, call *handwritten.Call) error {
	return runBrowser(ctx, call, defaultBrowserHost(call.Platform.Env))
}

func browserProxyAt(env platform.Env, state *access.State) string {
	if state != nil && state.Proxy != "" {
		return state.Proxy
	}
	told := strings.TrimSpace(env["QITS_NETWORK_ACCESS_PROXY"])
	if told == "" || strings.EqualFold(told, "off") {
		return access.DefaultProxy
	}
	return told
}

func runBrowser(ctx context.Context, call *handwritten.Call, host browserHost) error {
	if err := call.Platform.Env.OnWorkstation(elsewhere); err != nil {
		return err
	}
	statusMode, removeMode := call.On("status"), call.On("remove")
	if statusMode && removeMode {
		return failure.Usagef("--status and --remove cannot be used together.")
	}
	state, err := access.Read(call.Platform.Store().Dir)
	if err != nil {
		return failure.Failedf("%v", err)
	}
	proxy := browserProxyAt(call.Platform.Env, state)
	pacURL := strings.TrimRight(strings.TrimSpace(proxy), "/") + "/proxy.pac"

	sys := host.detectSystem(ctx)

	if statusMode {
		return browserStatus(ctx, call, host, sys, pacURL)
	}
	if removeMode {
		return browserRemove(ctx, call, host, sys, pacURL)
	}

	// Default mode: verify the proxy is healthy before touching browser settings.
	health := host.healthy(ctx, proxy)
	if !health.OK() {
		if health.Status == 0 {
			return failure.Failedf("The proxy at %s did not answer.\nMake sure the platform proxy is running (on a node: check `sudo nodes-agent status`), or set QITS_NETWORK_ACCESS_PROXY to its address.", safetext.Line(proxy))
		}
		return failure.Failedf("The proxy at %s is not healthy (HTTP %d %s).\nCheck the platform proxy (on a node: `sudo nodes-agent status`).", safetext.Line(proxy), health.Status, safetext.Line(strings.TrimSpace(health.Body)))
	}
	return browserSet(ctx, call, host, sys, pacURL)
}

func (h browserHost) detectSystem(ctx context.Context) browserSystem {
	if h.goos == "darwin" {
		return browserSystem{kind: systemMacOS, name: "macOS"}
	}
	if h.isWSL() {
		return browserSystem{kind: systemWSL, name: "Windows (WSL)", psPath: h.findPowerShell()}
	}
	xdg := h.env["XDG_CURRENT_DESKTOP"]
	if desktopHas(xdg, "KDE") {
		if kr, kw := h.findKDEConfig(); kr != "" && kw != "" {
			return browserSystem{kind: systemKDE, name: "Linux (KDE Plasma)", kread: kr, kwrite: kw}
		}
	}
	if desktopHas(xdg, "GNOME") {
		if gs := h.find(h.env, "gsettings"); gs != "" {
			return browserSystem{kind: systemGNOME, name: "Linux (GNOME)", gsettings: gs}
		}
	}
	if gs := h.find(h.env, "gsettings"); gs != "" && h.hasGNOMEProxySchema(ctx, gs) {
		return browserSystem{kind: systemGNOME, name: "Linux (GNOME)", gsettings: gs}
	}
	return browserSystem{kind: systemUnsupported, name: "Linux (unsupported desktop)"}
}

func (h browserHost) isWSL() bool {
	if strings.TrimSpace(h.env["WSL_DISTRO_NAME"]) != "" || strings.TrimSpace(h.env["WSL_INTEROP"]) != "" {
		return true
	}
	procVersion := "/proc/version"
	if override := strings.TrimSpace(h.env["QITS_PROC_VERSION"]); override != "" {
		procVersion = override
	}
	kernel, err := h.readFile(procVersion)
	return err == nil && strings.Contains(strings.ToLower(string(kernel)), "microsoft")
}

func (h browserHost) findPowerShell() string {
	if found := h.find(h.env, "powershell.exe"); found != "" {
		return found
	}
	if info, err := h.stat(wslPowerShell); err == nil && !info.IsDir() {
		return wslPowerShell
	}
	return ""
}

func (h browserHost) findKDEConfig() (string, string) {
	for _, ver := range []string{"6", "5"} {
		kr := h.find(h.env, "kreadconfig"+ver)
		kw := h.find(h.env, "kwriteconfig"+ver)
		if kr != "" && kw != "" {
			return kr, kw
		}
	}
	return "", ""
}

func (h browserHost) hasGNOMEProxySchema(ctx context.Context, gs string) bool {
	ran, err := h.run(ctx, program.Command{Args: []string{gs, "list-schemas"}, Env: h.env, Limit: browserLimit})
	if err != nil || !ran.OK() {
		return false
	}
	for _, line := range strings.Split(ran.Out, "\n") {
		if strings.TrimSpace(line) == gnomeProxySchema {
			return true
		}
	}
	return false
}

func desktopHas(xdg, want string) bool {
	for _, part := range strings.Split(xdg, ":") {
		if strings.EqualFold(strings.TrimSpace(part), want) || strings.Contains(strings.ToUpper(part), strings.ToUpper(want)) {
			return true
		}
	}
	return false
}

func browserStatus(ctx context.Context, call *handwritten.Call, host browserHost, sys browserSystem, pacURL string) error {
	call.Printf("system     %s\n", sys.name)
	switch sys.kind {
	case systemMacOS:
		call.Printf("pac        unsupported on macOS (expected %s)\n", safetext.Line(pacURL))
		call.Println(manualMacOS(pacURL))
		return said
	case systemUnsupported:
		call.Printf("pac        unsupported desktop (expected %s)\n", safetext.Line(pacURL))
		call.Println(manualLinux(pacURL))
		return said
	}
	cur, err := host.readPAC(ctx, sys, pacURL)
	if err != nil {
		return err
	}
	switch {
	case cur.active && cur.url == pacURL:
		call.Printf("pac        %s (active)\n", safetext.Line(cur.url))
		return nil
	case cur.active:
		call.Printf("pac        %s (not qits; expected %s)\n", safetext.Line(cur.url), safetext.Line(pacURL))
		return said
	default:
		call.Printf("pac        not set (expected %s)\n", safetext.Line(pacURL))
		return said
	}
}

func browserSet(ctx context.Context, call *handwritten.Call, host browserHost, sys browserSystem, pacURL string) error {
	switch sys.kind {
	case systemMacOS:
		call.Println("Automatic browser configuration on macOS is not yet implemented (tracked in qits-i-46).")
		call.Println(manualMacOS(pacURL))
		return said
	case systemUnsupported:
		call.Println("Automatic browser configuration is not supported on this Linux desktop.")
		call.Println(manualLinux(pacURL))
		return said
	}
	cur, err := host.readPAC(ctx, sys, pacURL)
	if err != nil {
		return err
	}
	if cur.active && cur.url == pacURL {
		call.Printf("browser proxy already set to %s (%s)\n", safetext.Line(pacURL), sys.name)
		return nil
	}
	if cur.url != "" && cur.url != pacURL {
		if err := confirmDifferentPAC(call, "replace", cur.url); err != nil {
			return err
		}
	}
	if err := host.setPAC(ctx, sys, pacURL); err != nil {
		return err
	}
	call.Printf("browser proxy set to %s (%s)\n", safetext.Line(pacURL), sys.name)
	return nil
}

func browserRemove(ctx context.Context, call *handwritten.Call, host browserHost, sys browserSystem, pacURL string) error {
	switch sys.kind {
	case systemMacOS:
		call.Println("Automatic browser configuration on macOS is not yet implemented (tracked in qits-i-46).")
		call.Println("Remove it manually in System Settings -> Network -> Proxies -> Automatic proxy configuration.")
		return said
	case systemUnsupported:
		call.Println("Automatic browser configuration is not supported on this Linux desktop.")
		call.Printf("Remove %s manually in your browser or desktop proxy settings.\n", safetext.Line(pacURL))
		return said
	}
	cur, err := host.readPAC(ctx, sys, pacURL)
	if err != nil {
		return err
	}
	if !cur.active && cur.url == "" {
		call.Printf("browser proxy is not set (%s)\n", sys.name)
		return nil
	}
	if cur.url != "" && cur.url != pacURL {
		if err := confirmDifferentPAC(call, "remove", cur.url); err != nil {
			return err
		}
	}
	if err := host.removePAC(ctx, sys, cur, pacURL); err != nil {
		return err
	}
	call.Printf("browser proxy removed (%s)\n", sys.name)
	return nil
}

func confirmDifferentPAC(call *handwritten.Call, action, existing string) error {
	if call.On("yes") {
		return nil
	}
	if !call.Terminal {
		return failure.Usagef("Another proxy auto-config URL is currently set (%s). Pass --yes to %s it without a terminal.", safetext.Line(existing), action)
	}
	call.Printf("Another proxy auto-config URL is currently set: %s\nType yes to %s it: ", safetext.Line(existing), action)
	typed, _ := bufio.NewReader(call.In).ReadString('\n')
	if !strings.EqualFold(strings.TrimSpace(typed), "yes") {
		return failure.Failedf("Nothing was changed.")
	}
	return nil
}

func (h browserHost) readPAC(ctx context.Context, sys browserSystem, pacURL string) (pacState, error) {
	switch sys.kind {
	case systemWSL:
		return h.wslReadPAC(ctx, sys.psPath, pacURL)
	case systemGNOME:
		return h.gnomeReadPAC(ctx, sys.gsettings)
	case systemKDE:
		return h.kdeReadPAC(ctx, sys.kread)
	default:
		return pacState{}, failure.Failedf("Unsupported system: %s.", sys.name)
	}
}

func (h browserHost) setPAC(ctx context.Context, sys browserSystem, pacURL string) error {
	switch sys.kind {
	case systemWSL:
		return h.wslSetPAC(ctx, sys.psPath, pacURL)
	case systemGNOME:
		return h.gnomeSetPAC(ctx, sys.gsettings, pacURL)
	case systemKDE:
		return h.kdeSetPAC(ctx, sys.kwrite, pacURL)
	default:
		return failure.Failedf("Unsupported system: %s.", sys.name)
	}
}

func (h browserHost) removePAC(ctx context.Context, sys browserSystem, cur pacState, pacURL string) error {
	switch sys.kind {
	case systemWSL:
		return h.wslRemovePAC(ctx, sys.psPath, pacURL)
	case systemGNOME:
		return h.gnomeRemovePAC(ctx, sys.gsettings, cur)
	case systemKDE:
		return h.kdeRemovePAC(ctx, sys.kwrite, cur)
	default:
		return failure.Failedf("Unsupported system: %s.", sys.name)
	}
}

// ---- Windows from WSL -------------------------------------------------------

const winInetNotify = `$sig = '[DllImport("wininet.dll", SetLastError=true)] public static extern bool InternetSetOption(IntPtr hInternet, int dwOption, IntPtr lpBuffer, int dwBufferLength);'
$wininet = Add-Type -MemberDefinition $sig -Name WinInet -Namespace Qits -PassThru
[void]$wininet::InternetSetOption([IntPtr]::Zero, 39, [IntPtr]::Zero, 0)
[void]$wininet::InternetSetOption([IntPtr]::Zero, 37, [IntPtr]::Zero, 0)`

func (h browserHost) runPowerShell(ctx context.Context, psPath, script, pacURL string) (program.Result, error) {
	if psPath == "" {
		return program.Result{}, failure.Failedf("powershell.exe was not found on PATH or at %s.\n%s", wslPowerShell, manualWindows(pacURL))
	}
	ran, err := h.run(ctx, program.Command{
		Args:  []string{psPath, "-NoProfile", "-NonInteractive", "-Command", script},
		Env:   h.env,
		Limit: browserLimit,
	})
	if err != nil {
		if h.isWSLInteropFailure(err, "") {
			return program.Result{}, failure.Failedf("Cannot run powershell.exe: WSLInterop is not registered or failed (%s).\nRun `sudo systemctl restart systemd-binfmt` and try again.\n%s", safetext.Line(err.Error()), manualWindows(pacURL))
		}
		return program.Result{}, failure.Failedf("Cannot run powershell.exe: %v\n%s", err, manualWindows(pacURL))
	}
	if !ran.OK() {
		if h.isWSLInteropFailure(nil, ran.Said()) {
			return program.Result{}, failure.Failedf("Cannot run powershell.exe: WSLInterop is not registered or failed (%s).\nRun `sudo systemctl restart systemd-binfmt` and try again.\n%s", ran.Said(), manualWindows(pacURL))
		}
		return program.Result{}, failure.Failedf("powershell.exe failed: %s\n%s", ran.Said(), manualWindows(pacURL))
	}
	return ran, nil
}

func (h browserHost) isWSLInteropFailure(err error, output string) bool {
	if errors.Is(err, syscall.ENOEXEC) {
		return true
	}
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "exec format error") {
		return true
	}
	if output != "" && strings.Contains(strings.ToLower(output), "exec format error") {
		return true
	}
	return h.wslInteropMissing()
}

func (h browserHost) wslInteropMissing() bool {
	_, err1 := h.stat("/proc/sys/fs/binfmt_misc/WSLInterop")
	_, err2 := h.stat("/proc/sys/fs/binfmt_misc/WSLInterop-late")
	return errors.Is(err1, fs.ErrNotExist) && errors.Is(err2, fs.ErrNotExist)
}

func (h browserHost) wslReadPAC(ctx context.Context, psPath, pacURL string) (pacState, error) {
	script := fmt.Sprintf(`$p = '%s'; (Get-ItemProperty -Path $p -Name %s -ErrorAction SilentlyContinue).%s`,
		winInternetSettings, winAutoConfigKey, winAutoConfigKey)
	ran, err := h.runPowerShell(ctx, psPath, script, pacURL)
	if err != nil {
		return pacState{}, err
	}
	url := strings.TrimSpace(ran.Out)
	return pacState{active: url != "", url: url}, nil
}

func (h browserHost) wslSetPAC(ctx context.Context, psPath, pacURL string) error {
	escaped := strings.ReplaceAll(pacURL, "'", "''")
	script := fmt.Sprintf("$ErrorActionPreference = 'Stop'\n$p = '%s'\nSet-ItemProperty -Path $p -Name %s -Value '%s'\n%s",
		winInternetSettings, winAutoConfigKey, escaped, winInetNotify)
	_, err := h.runPowerShell(ctx, psPath, script, pacURL)
	return err
}

func (h browserHost) wslRemovePAC(ctx context.Context, psPath, pacURL string) error {
	script := fmt.Sprintf("$ErrorActionPreference = 'Stop'\n$p = '%s'\nRemove-ItemProperty -Path $p -Name %s -ErrorAction SilentlyContinue\n%s",
		winInternetSettings, winAutoConfigKey, winInetNotify)
	_, err := h.runPowerShell(ctx, psPath, script, pacURL)
	return err
}

// ---- Linux GNOME ------------------------------------------------------------

func (h browserHost) gnomeReadPAC(ctx context.Context, gs string) (pacState, error) {
	modeRan, err := h.run(ctx, program.Command{Args: []string{gs, "get", gnomeProxySchema, "mode"}, Env: h.env, Limit: browserLimit})
	if err != nil {
		return pacState{}, failure.Failedf("Cannot run gsettings: %v", err)
	}
	if !modeRan.OK() {
		return pacState{}, failure.Failedf("gsettings failed: %s", modeRan.Said())
	}
	urlRan, err := h.run(ctx, program.Command{Args: []string{gs, "get", gnomeProxySchema, "autoconfig-url"}, Env: h.env, Limit: browserLimit})
	if err != nil {
		return pacState{}, failure.Failedf("Cannot run gsettings: %v", err)
	}
	if !urlRan.OK() {
		return pacState{}, failure.Failedf("gsettings failed: %s", urlRan.Said())
	}
	mode := unquoteGSetting(modeRan.Out)
	url := unquoteGSetting(urlRan.Out)
	return pacState{active: mode == "auto" && url != "", mode: mode, url: url}, nil
}

func (h browserHost) gnomeSetPAC(ctx context.Context, gs, pacURL string) error {
	for _, args := range [][]string{
		{gs, "set", gnomeProxySchema, "autoconfig-url", pacURL},
		{gs, "set", gnomeProxySchema, "mode", "auto"},
	} {
		ran, err := h.run(ctx, program.Command{Args: args, Env: h.env, Limit: browserLimit})
		if err != nil {
			return failure.Failedf("Cannot run gsettings: %v", err)
		}
		if !ran.OK() {
			return failure.Failedf("gsettings failed: %s", ran.Said())
		}
	}
	return nil
}

func (h browserHost) gnomeRemovePAC(ctx context.Context, gs string, cur pacState) error {
	steps := [][]string{{gs, "set", gnomeProxySchema, "autoconfig-url", ""}}
	if cur.mode == "auto" {
		steps = append(steps, []string{gs, "set", gnomeProxySchema, "mode", "none"})
	}
	for _, args := range steps {
		ran, err := h.run(ctx, program.Command{Args: args, Env: h.env, Limit: browserLimit})
		if err != nil {
			return failure.Failedf("Cannot run gsettings: %v", err)
		}
		if !ran.OK() {
			return failure.Failedf("gsettings failed: %s", ran.Said())
		}
	}
	return nil
}

func unquoteGSetting(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return s
}

// ---- Linux KDE Plasma -------------------------------------------------------

func (h browserHost) kdeReadPAC(ctx context.Context, kread string) (pacState, error) {
	typeRan, err := h.run(ctx, program.Command{Args: []string{kread, "--file", kdeProxyFile, "--group", kdeProxyGroup, "--key", kdeProxyTypeKey}, Env: h.env, Limit: browserLimit})
	if err != nil {
		return pacState{}, failure.Failedf("Cannot run %s: %v", kread, err)
	}
	if !typeRan.OK() {
		return pacState{}, failure.Failedf("%s failed: %s", kread, typeRan.Said())
	}
	urlRan, err := h.run(ctx, program.Command{Args: []string{kread, "--file", kdeProxyFile, "--group", kdeProxyGroup, "--key", kdeProxyScriptKey}, Env: h.env, Limit: browserLimit})
	if err != nil {
		return pacState{}, failure.Failedf("Cannot run %s: %v", kread, err)
	}
	if !urlRan.OK() {
		return pacState{}, failure.Failedf("%s failed: %s", kread, urlRan.Said())
	}
	mode := strings.TrimSpace(typeRan.Out)
	url := strings.TrimSpace(urlRan.Out)
	return pacState{active: mode == "2" && url != "", mode: mode, url: url}, nil
}

func (h browserHost) kdeSetPAC(ctx context.Context, kwrite, pacURL string) error {
	for _, args := range [][]string{
		{kwrite, "--file", kdeProxyFile, "--group", kdeProxyGroup, "--key", kdeProxyScriptKey, pacURL},
		{kwrite, "--file", kdeProxyFile, "--group", kdeProxyGroup, "--key", kdeProxyTypeKey, "2"},
	} {
		ran, err := h.run(ctx, program.Command{Args: args, Env: h.env, Limit: browserLimit})
		if err != nil {
			return failure.Failedf("Cannot run %s: %v", kwrite, err)
		}
		if !ran.OK() {
			return failure.Failedf("%s failed: %s", kwrite, ran.Said())
		}
	}
	h.kdeNotify(ctx)
	return nil
}

func (h browserHost) kdeRemovePAC(ctx context.Context, kwrite string, cur pacState) error {
	steps := [][]string{{kwrite, "--file", kdeProxyFile, "--group", kdeProxyGroup, "--key", kdeProxyScriptKey, "--delete"}}
	if cur.mode == "2" {
		steps = append(steps, []string{kwrite, "--file", kdeProxyFile, "--group", kdeProxyGroup, "--key", kdeProxyTypeKey, "0"})
	}
	for _, args := range steps {
		ran, err := h.run(ctx, program.Command{Args: args, Env: h.env, Limit: browserLimit})
		if err != nil {
			return failure.Failedf("Cannot run %s: %v", kwrite, err)
		}
		if !ran.OK() {
			return failure.Failedf("%s failed: %s", kwrite, ran.Said())
		}
	}
	h.kdeNotify(ctx)
	return nil
}

// kdeNotify asks KIO to reload proxy settings when dbus-send or qdbus is available.
// Non-fatal if absent or if D-Bus does not answer.
func (h browserHost) kdeNotify(ctx context.Context) {
	if dbus := h.find(h.env, "dbus-send"); dbus != "" {
		_, _ = h.run(ctx, program.Command{
			Args:  []string{dbus, "--type=signal", "/KIO/Scheduler", "org.kde.KIO.Scheduler.reparseSlaveConfiguration", "string:"},
			Env:   h.env,
			Limit: browserLimit,
		})
		return
	}
	for _, name := range []string{"qdbus6", "qdbus"} {
		if qdbus := h.find(h.env, name); qdbus != "" {
			_, _ = h.run(ctx, program.Command{
				Args:  []string{qdbus, "org.kde.klauncher5", "/KIO/Scheduler", "reparseSlaveConfiguration", ""},
				Env:   h.env,
				Limit: browserLimit,
			})
			return
		}
	}
}

// ---- Manual instructions ----------------------------------------------------

func manualWindows(pacURL string) string {
	return fmt.Sprintf("Set the proxy auto-config URL manually in Windows:\n  Settings -> Network & internet -> Proxy -> Use setup script -> %s", safetext.Line(pacURL))
}

func manualMacOS(pacURL string) string {
	return fmt.Sprintf("Set the proxy auto-config URL manually on macOS:\n  System Settings -> Network -> <interface> -> Details -> Proxies -> Automatic proxy configuration -> %s", safetext.Line(pacURL))
}

func manualLinux(pacURL string) string {
	return fmt.Sprintf("Set the proxy auto-config URL manually in your browser or desktop proxy settings:\n  Automatic proxy configuration URL: %s", safetext.Line(pacURL))
}
