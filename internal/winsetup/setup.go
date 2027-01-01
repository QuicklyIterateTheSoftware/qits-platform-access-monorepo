package winsetup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/tray"
)

// Groups describes the `setup` command group.
var Groups = map[string]index.Group{
	"setup": {
		Summary: "Configures optional host integrations for this workstation.",
		Notes: []string{
			"`qits setup windows-integration` installs the Windows system tray binary from WSL and keeps it updated alongside `qits update`.",
		},
	},
}

const (
	noMCPReason = "it installs and configures the Windows system tray binary on your machine"
	elsewhere   = "qits setup windows-integration is only for a WSL workstation: workspace and in-platform containers do not host a Windows desktop."
)

// said ends a command with exit code 1 when stdout already explained the status.
var said = &failure.Error{Exit: failure.Failed}

// Commands lists all handwritten commands exported by package winsetup.
var Commands = []handwritten.Command{WindowsIntegration}

// WindowsIntegration is `qits setup windows-integration`.
var WindowsIntegration = handwritten.Command{
	NoMCP:   noMCPReason,
	Behaves: handwritten.Local,
	Run: func(ctx context.Context, call *handwritten.Call) error {
		return run(ctx, call, DefaultHost(call.Platform.Env))
	},
	Command: index.Command{
		Command: "setup windows-integration",
		Summary: "Installs and configures the Windows system tray binary (qits-tray.exe) from WSL.",
		Notes: []string{
			"Downloads the newest qits-tray-windows-amd64 binary from qits-artifacts, verifies its length, sha256 digest, and PE32+ Windows GUI header, and installs it into the Windows target directory.",
			"Writes tray.json with your WSL distro and target node (zero QITS tokens are stored on Windows), adds the directory to Windows User PATH, registers HKCU login auto-start unless --no-autostart is given, and launches qits-tray.exe unless --no-launch is given.",
			"Records state in $XDG_CONFIG_HOME/qits/windows-integration.json so `qits update` keeps both qits and qits-tray.exe up to date.",
		},
		Examples: []string{
			"qits setup windows-integration",
			"qits setup windows-integration --node workstation --distro Ubuntu",
			"qits setup windows-integration --status",
			"qits setup windows-integration --remove",
		},
		ExitCodes: []string{
			"Installed, removed, or (with --status) configured and present.",
			"Failed to download, verify, or configure, or (with --status) not configured or incomplete.",
			"Used wrongly, not on a workstation, not inside WSL, or not signed in.",
		},
		NoOutput: true,
		Args: []index.Arg{
			{Key: "node", Options: []string{"--node"}, Type: "string", Default: tray.DefaultNode, Completes: "nodes list",
				Description: "Target node managed by the tray."},
			{Key: "distro", Options: []string{"--distro"}, Type: "string",
				Description: "WSL distribution name invoked from Windows (default: $WSL_DISTRO_NAME)."},
			{Key: "install-dir", Options: []string{"--install-dir"}, Type: "string",
				Description: `Windows directory to install qits-tray.exe into (default: %LOCALAPPDATA%\qits).`},
			{Key: "node-container", Options: []string{"--node-container"}, Type: "string",
				Description: "Optional Docker container name running nodes-agent inside WSL."},
			{Key: "no-autostart", Options: []string{"--no-autostart"}, Type: "boolean",
				Description: "Do not register qits-tray.exe in HKCU Run for Windows login auto-start."},
			{Key: "no-launch", Options: []string{"--no-launch"}, Type: "boolean",
				Description: "Do not start qits-tray.exe immediately after installing."},
			{Key: "status", Options: []string{"--status"}, Type: "boolean",
				Description: "Show current Windows tray integration status without changing anything."},
			{Key: "remove", Options: []string{"--remove"}, Type: "boolean",
				Description: "Stop and remove qits-tray.exe, auto-start registration, PATH entry, and local integration state."},
		},
	},
}

func run(ctx context.Context, call *handwritten.Call, host Host) error {
	if err := call.Platform.Env.OnWorkstation(elsewhere); err != nil {
		return err
	}
	statusMode, removeMode := call.On("status"), call.On("remove")
	if statusMode && removeMode {
		return failure.Usagef("--status and --remove cannot be used together.")
	}
	if !host.IsWSL() {
		return failure.Usagef("qits setup windows-integration must be run inside WSL on Windows.")
	}

	configDir := session.StoreOf(call.Platform.Env).Dir
	if statusMode {
		return runStatus(ctx, call, host, configDir)
	}
	if removeMode {
		return runRemove(ctx, call, host, configDir)
	}
	return runInstall(ctx, call, host, configDir)
}

func runInstall(ctx context.Context, call *handwritten.Call, host Host, configDir string) error {
	existing, _ := ReadState(configDir)

	distro := call.Text("distro")
	if distro == "" {
		distro = strings.TrimSpace(call.Platform.Env["WSL_DISTRO_NAME"])
	}
	if distro == "" && existing != nil {
		distro = existing.Distro
	}
	if distro == "" {
		return failure.Usagef("Cannot determine the WSL distribution name ($WSL_DISTRO_NAME is empty). Pass --distro <name>.")
	}

	node := call.Text("node")
	if node == "" {
		if existing != nil && existing.Node != "" {
			node = existing.Node
		} else {
			node = tray.DefaultNode
		}
	}

	winDir := call.Text("install-dir")
	if winDir == "" {
		if existing != nil && existing.WindowsDir != "" {
			winDir = existing.WindowsDir
		} else {
			resolved, err := host.ResolveDefaultInstallDir(ctx)
			if err != nil {
				return err
			}
			winDir = resolved
		}
	}
	wslDir, err := host.ToWSLPath(ctx, winDir)
	if err != nil {
		return err
	}
	winExe := JoinWinPath(winDir, BinaryName)
	wslExe := filepath.Join(wslDir, BinaryName)

	version, data, err := downloadLatestTray(ctx, call)
	if err != nil {
		return err
	}

	// Stop any running instance before replacing the Windows executable.
	if _, err := host.StopTray(ctx, winExe); err != nil {
		return err
	}
	if err := InstallBinary(wslDir, data); err != nil {
		return failure.Failedf("%v", err)
	}

	// Write or preserve tray.json with zero QITS tokens.
	trayCfgPath := filepath.Join(wslDir, tray.ConfigFileName)
	trayCfg, err := tray.LoadConfig(trayCfgPath)
	if err != nil {
		trayCfg = tray.DefaultConfig()
	}
	trayCfg.Distro = distro
	trayCfg.Node = node
	if container := call.Text("node-container"); container != "" {
		trayCfg.NodeAgentContainer = container
		trayCfg.NodeAgentMode = tray.NodeAgentDocker
	}
	if err := tray.SaveConfig(trayCfgPath, trayCfg); err != nil {
		return failure.Failedf("Cannot write %s: %v", trayCfgPath, err)
	}

	addedPath, err := host.EnsureUserPath(ctx, winDir)
	if err != nil {
		return err
	}
	if existing != nil && existing.AddedToPath {
		addedPath = true
	}

	autoStart := !call.On("no-autostart")
	if autoStart {
		if err := host.SetAutoStart(ctx, winExe); err != nil {
			return err
		}
	}

	st := State{
		Version:            version,
		WindowsDir:         winDir,
		WSLDir:             wslDir,
		BinaryWindowsPath:  winExe,
		BinaryWSLPath:      wslExe,
		Distro:             distro,
		Node:               node,
		NodeAgentContainer: trayCfg.NodeAgentContainer,
		AutoStart:          autoStart,
		AddedToPath:        addedPath,
	}
	if err := WriteState(configDir, st); err != nil {
		return failure.Failedf("Cannot write %s: %v", StateFile(configDir), err)
	}

	launched := false
	if !call.On("no-launch") {
		if err := host.LaunchTray(ctx, winExe); err != nil {
			return err
		}
		launched = true
	}

	call.Printf("Installed %s %s\n", ArtifactName, version)
	call.Printf("  windowsPath %s\n", safetext.Line(winExe))
	call.Printf("  wslPath     %s\n", safetext.Line(wslExe))
	call.Printf("  distro      %s\n", safetext.Line(distro))
	call.Printf("  node        %s\n", safetext.Line(node))
	if autoStart {
		call.Printf("  autostart   registered (%s)\n", RunKeyName)
	} else {
		call.Printf("  autostart   skipped (--no-autostart)\n")
	}
	if launched {
		call.Printf("  tray        started\n")
	} else {
		call.Printf("  tray        not started (--no-launch)\n")
	}
	return nil
}

func downloadLatestTray(ctx context.Context, call *handwritten.Call) (string, []byte, error) {
	version, err := LatestVersion(ctx, call.Platform)
	if err != nil {
		return "", nil, err
	}
	data, err := DownloadVersion(ctx, call.Platform, version)
	if err != nil {
		return "", nil, err
	}
	return version, data, nil
}

func runStatus(ctx context.Context, call *handwritten.Call, host Host, configDir string) error {
	st, err := ReadState(configDir)
	if err != nil {
		return failure.Failedf("%v", err)
	}
	if st == nil {
		call.Println("Windows integration is not configured.")
		return said
	}

	_, statErr := host.Stat(st.BinaryWSLPath)
	binaryPresent := statErr == nil

	inPath, pathErr := host.HasUserPath(ctx, st.WindowsDir)
	autoStartVal, autoErr := host.GetAutoStart(ctx)
	running, runErr := host.IsTrayRunning(ctx)

	call.Printf("installed   %s\n", yesNo(binaryPresent))
	call.Printf("version     %s\n", safetext.Line(st.Version))
	call.Printf("windowsPath %s\n", safetext.Line(st.BinaryWindowsPath))
	call.Printf("wslPath     %s\n", safetext.Line(st.BinaryWSLPath))
	call.Printf("distro      %s\n", safetext.Line(st.Distro))
	call.Printf("node        %s\n", safetext.Line(st.Node))
	if pathErr != nil {
		call.Printf("path        unknown (%s)\n", safetext.Line(pathErr.Error()))
	} else {
		call.Printf("path        %s\n", yesNo(inPath))
	}
	if autoErr != nil {
		call.Printf("autostart   unknown (%s)\n", safetext.Line(autoErr.Error()))
	} else if autoStartVal != "" {
		call.Printf("autostart   %s\n", safetext.Line(autoStartVal))
	} else {
		call.Printf("autostart   not set\n")
	}
	if runErr != nil {
		call.Printf("running     unknown (%s)\n", safetext.Line(runErr.Error()))
	} else {
		call.Printf("running     %s\n", yesNo(running))
	}

	if !binaryPresent {
		return said
	}
	return nil
}

func runRemove(ctx context.Context, call *handwritten.Call, host Host, configDir string) error {
	st, err := ReadState(configDir)
	if err != nil {
		return failure.Failedf("%v", err)
	}

	winDir := call.Text("install-dir")
	var winExe, wslExe string
	addedToPath := false
	if st != nil {
		if winDir == "" {
			winDir = st.WindowsDir
		}
		winExe = st.BinaryWindowsPath
		wslExe = st.BinaryWSLPath
		addedToPath = st.AddedToPath
	}
	if winDir == "" {
		if resolved, rerr := host.ResolveDefaultInstallDir(ctx); rerr == nil {
			winDir = resolved
		}
	}
	if winExe == "" && winDir != "" {
		winExe = JoinWinPath(winDir, BinaryName)
	}
	if wslExe == "" && winDir != "" {
		if wslDir, werr := host.ToWSLPath(ctx, winDir); werr == nil {
			wslExe = filepath.Join(wslDir, BinaryName)
		}
	}

	if _, err := host.StopTray(ctx, winExe); err != nil {
		return err
	}
	if err := host.RemoveAutoStart(ctx); err != nil {
		return err
	}
	if wslExe != "" {
		if err := os.Remove(wslExe); err != nil && !errors.Is(err, os.ErrNotExist) {
			return failure.Failedf("Cannot remove %s: %v", wslExe, err)
		}
	}
	if addedToPath && winDir != "" {
		if err := host.RemoveUserPath(ctx, winDir); err != nil {
			return err
		}
	}
	if err := RemoveState(configDir); err != nil {
		return failure.Failedf("Cannot remove %s: %v", StateFile(configDir), err)
	}

	call.Println("Removed qits Windows tray integration.")
	return nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
