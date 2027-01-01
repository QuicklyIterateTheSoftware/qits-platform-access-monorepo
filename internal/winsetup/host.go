package winsetup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	hostLimit       = 30 * time.Second
	wslPowerShell   = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
	winRunRegPath   = `HKCU:\Software\Microsoft\Windows\CurrentVersion\Run`
	envNotifyScript = `$sig = '[DllImport("user32.dll", SetLastError=true, CharSet=CharSet.Auto)] public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint Msg, UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out UIntPtr lpdwResult);'
$u = Add-Type -MemberDefinition $sig -Name WinEnvNotify -Namespace Qits -PassThru
$out = [UIntPtr]::Zero
[void]$u::SendMessageTimeout([IntPtr]0xffff, 0x001A, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$out)`
)

// Host isolates WSL detection, wslpath, and PowerShell calls for testing.
type Host struct {
	Env      platform.Env
	ReadFile func(string) ([]byte, error)
	Stat     func(string) (os.FileInfo, error)
	Find     func(map[string]string, string) string
	Run      func(context.Context, program.Command) (program.Result, error)
}

// DefaultHost returns a Host wired to the real OS and program runner.
func DefaultHost(env platform.Env) Host {
	return Host{
		Env:      env,
		ReadFile: os.ReadFile,
		Stat:     os.Stat,
		Find:     program.Find,
		Run:      program.Run,
	}
}

// IsWSL reports whether this process is running inside Windows Subsystem for Linux.
func (h Host) IsWSL() bool {
	if strings.TrimSpace(h.Env["WSL_DISTRO_NAME"]) != "" || strings.TrimSpace(h.Env["WSL_INTEROP"]) != "" {
		return true
	}
	procVersion := "/proc/version"
	if override := strings.TrimSpace(h.Env["QITS_PROC_VERSION"]); override != "" {
		procVersion = override
	}
	kernel, err := h.ReadFile(procVersion)
	return err == nil && strings.Contains(strings.ToLower(string(kernel)), "microsoft")
}

// FindPowerShell locates powershell.exe on PATH or at its standard WSL mount path.
func (h Host) FindPowerShell() string {
	if found := h.Find(h.Env, "powershell.exe"); found != "" {
		return found
	}
	if info, err := h.Stat(wslPowerShell); err == nil && !info.IsDir() {
		return wslPowerShell
	}
	return ""
}

// FindWSLPath locates wslpath on PATH.
func (h Host) FindWSLPath() string {
	if found := h.Find(h.Env, "wslpath"); found != "" {
		return found
	}
	if info, err := h.Stat("/usr/bin/wslpath"); err == nil && !info.IsDir() {
		return "/usr/bin/wslpath"
	}
	return ""
}

func (h Host) runPowerShell(ctx context.Context, script string) (program.Result, error) {
	psPath := h.FindPowerShell()
	if psPath == "" {
		return program.Result{}, failure.Failedf("powershell.exe was not found on PATH or at %s.", wslPowerShell)
	}
	ran, err := h.Run(ctx, program.Command{
		Args:  []string{psPath, "-NoProfile", "-NonInteractive", "-Command", script},
		Env:   h.Env,
		Limit: hostLimit,
	})
	if err != nil {
		if h.isWSLInteropFailure(err, "") {
			return program.Result{}, failure.Failedf("Cannot run powershell.exe: WSLInterop is not registered or failed (%s). Run `sudo systemctl restart systemd-binfmt` and try again.", safetext.Line(err.Error()))
		}
		return program.Result{}, failure.Failedf("Cannot run powershell.exe: %v", err)
	}
	if !ran.OK() {
		if h.isWSLInteropFailure(nil, ran.Said()) {
			return program.Result{}, failure.Failedf("Cannot run powershell.exe: WSLInterop is not registered or failed (%s). Run `sudo systemctl restart systemd-binfmt` and try again.", ran.Said())
		}
		return program.Result{}, failure.Failedf("powershell.exe failed: %s", ran.Said())
	}
	return ran, nil
}

func (h Host) isWSLInteropFailure(err error, output string) bool {
	if errors.Is(err, syscall.ENOEXEC) {
		return true
	}
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "exec format error") {
		return true
	}
	if output != "" && strings.Contains(strings.ToLower(output), "exec format error") {
		return true
	}
	_, err1 := h.Stat("/proc/sys/fs/binfmt_misc/WSLInterop")
	_, err2 := h.Stat("/proc/sys/fs/binfmt_misc/WSLInterop-late")
	return errors.Is(err1, fs.ErrNotExist) && errors.Is(err2, fs.ErrNotExist)
}

// ResolveDefaultInstallDir returns %LOCALAPPDATA%\qits resolved via PowerShell.
func (h Host) ResolveDefaultInstallDir(ctx context.Context) (string, error) {
	ran, err := h.runPowerShell(ctx, `[Console]::Write([System.IO.Path]::Combine([Environment]::GetFolderPath('LocalApplicationData'), 'qits'))`)
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(ran.Out)
	if dir == "" {
		return "", failure.Failedf("PowerShell returned an empty LocalApplicationData path.")
	}
	return dir, nil
}

// ToWSLPath converts a Windows path (such as C:\Users\alice\AppData\Local\qits)
// to a WSL path using `wslpath -u`.
func (h Host) ToWSLPath(ctx context.Context, winPath string) (string, error) {
	wslpath := h.FindWSLPath()
	if wslpath == "" {
		return "", failure.Failedf("wslpath was not found on PATH.")
	}
	ran, err := h.Run(ctx, program.Command{
		Args:  []string{wslpath, "-u", winPath},
		Env:   h.Env,
		Limit: hostLimit,
	})
	if err != nil {
		return "", failure.Failedf("Cannot run wslpath: %v", err)
	}
	if !ran.OK() {
		return "", failure.Failedf("wslpath failed for %s: %s", safetext.Line(winPath), ran.Said())
	}
	out := strings.TrimSpace(ran.Out)
	if out == "" {
		return "", failure.Failedf("wslpath returned an empty path for %s.", safetext.Line(winPath))
	}
	return out, nil
}

// EnsureUserPath idempotently adds winDir to Windows User PATH and broadcasts
// WM_SETTINGCHANGE. It returns true when it added the entry.
func (h Host) EnsureUserPath(ctx context.Context, winDir string) (bool, error) {
	escaped := psSingleQuote(winDir)
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$target = '%s'.TrimEnd('\')
$current = [Environment]::GetEnvironmentVariable('Path', 'User')
$parts = @()
if ($current) { $parts = $current.Split(';') | Where-Object { $_ -ne '' } }
$exists = $false
foreach ($p in $parts) {
  if ($p.TrimEnd('\').Equals($target, [StringComparison]::OrdinalIgnoreCase)) { $exists = $true; break }
}
if ($exists) {
  Write-Output 'present'
} else {
  $updated = ($parts + $target) -join ';'
  [Environment]::SetEnvironmentVariable('Path', $updated, 'User')
  %s
  Write-Output 'added'
}`, escaped, envNotifyScript)
	ran, err := h.runPowerShell(ctx, script)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(ran.Out), "added"), nil
}

// RemoveUserPath removes winDir from Windows User PATH if present.
func (h Host) RemoveUserPath(ctx context.Context, winDir string) error {
	escaped := psSingleQuote(winDir)
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$target = '%s'.TrimEnd('\')
$current = [Environment]::GetEnvironmentVariable('Path', 'User')
if (-not $current) { exit 0 }
$parts = $current.Split(';') | Where-Object { $_ -ne '' }
$kept = @()
$changed = $false
foreach ($p in $parts) {
  if ($p.TrimEnd('\').Equals($target, [StringComparison]::OrdinalIgnoreCase)) { $changed = $true }
  else { $kept += $p }
}
if ($changed) {
  [Environment]::SetEnvironmentVariable('Path', ($kept -join ';'), 'User')
  %s
}`, escaped, envNotifyScript)
	_, err := h.runPowerShell(ctx, script)
	return err
}

// HasUserPath reports whether winDir is present in Windows User PATH.
func (h Host) HasUserPath(ctx context.Context, winDir string) (bool, error) {
	escaped := psSingleQuote(winDir)
	script := fmt.Sprintf(`$target = '%s'.TrimEnd('\')
$current = [Environment]::GetEnvironmentVariable('Path', 'User')
$parts = @()
if ($current) { $parts = $current.Split(';') | Where-Object { $_ -ne '' } }
foreach ($p in $parts) {
  if ($p.TrimEnd('\').Equals($target, [StringComparison]::OrdinalIgnoreCase)) { Write-Output 'yes'; exit 0 }
}
Write-Output 'no'`, escaped)
	ran, err := h.runPowerShell(ctx, script)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(ran.Out), "yes"), nil
}

// SetAutoStart registers HKCU\Software\Microsoft\Windows\CurrentVersion\Run\QitsTray.
func (h Host) SetAutoStart(ctx context.Context, winExe string) error {
	escaped := psSingleQuote(`"` + winExe + `"`)
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$p = '%s'
if (-not (Test-Path $p)) { New-Item -Path $p -Force | Out-Null }
Set-ItemProperty -Path $p -Name '%s' -Value '%s'`, winRunRegPath, RunKeyName, escaped)
	_, err := h.runPowerShell(ctx, script)
	return err
}

// RemoveAutoStart removes the QitsTray HKCU Run registry value if present.
func (h Host) RemoveAutoStart(ctx context.Context) error {
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Remove-ItemProperty -Path '%s' -Name '%s' -ErrorAction SilentlyContinue`, winRunRegPath, RunKeyName)
	_, err := h.runPowerShell(ctx, script)
	return err
}

// GetAutoStart returns the current HKCU Run value for QitsTray, or "".
func (h Host) GetAutoStart(ctx context.Context) (string, error) {
	script := fmt.Sprintf(`(Get-ItemProperty -Path '%s' -Name '%s' -ErrorAction SilentlyContinue).%s`, winRunRegPath, RunKeyName, RunKeyName)
	ran, err := h.runPowerShell(ctx, script)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(ran.Out), nil
}

// IsTrayRunning reports whether qits-tray.exe is currently running on Windows.
func (h Host) IsTrayRunning(ctx context.Context) (bool, error) {
	script := `if (Get-Process -Name 'qits-tray' -ErrorAction SilentlyContinue) { Write-Output 'running' } else { Write-Output 'stopped' }`
	ran, err := h.runPowerShell(ctx, script)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(ran.Out), "running"), nil
}

// StopTray gracefully stops any running qits-tray.exe via `--quit`, falling back
// to Stop-Process if the process is still alive. Returns whether a tray process
// was running beforehand.
func (h Host) StopTray(ctx context.Context, winExe string) (bool, error) {
	escaped := psSingleQuote(winExe)
	script := fmt.Sprintf(`$ErrorActionPreference = 'SilentlyContinue'
$running = Get-Process -Name 'qits-tray' -ErrorAction SilentlyContinue
if (-not $running) {
  Write-Output 'not-running'
  exit 0
}
$exe = '%s'
if ($exe -and (Test-Path $exe)) {
  Start-Process -FilePath $exe -ArgumentList '--quit' -WindowStyle Hidden -Wait
}
for ($i = 0; $i -lt 20; $i++) {
  if (-not (Get-Process -Name 'qits-tray' -ErrorAction SilentlyContinue)) { break }
  Start-Sleep -Milliseconds 150
}
$still = Get-Process -Name 'qits-tray' -ErrorAction SilentlyContinue
if ($still) {
  $still | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 300
}
Write-Output 'stopped'`, escaped)
	ran, err := h.runPowerShell(ctx, script)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(ran.Out), "stopped"), nil
}

// LaunchTray starts qits-tray.exe detached on Windows with no console window.
func (h Host) LaunchTray(ctx context.Context, winExe string) error {
	escaped := psSingleQuote(winExe)
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Start-Process -FilePath '%s' -WindowStyle Hidden`, escaped)
	_, err := h.runPowerShell(ctx, script)
	return err
}

// JoinWinPath joins a Windows directory path and filename using backslashes.
func JoinWinPath(dir, name string) string {
	dir = strings.TrimRight(strings.TrimSpace(dir), `\/`)
	if dir == "" {
		return name
	}
	return dir + `\` + name
}

func psSingleQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
