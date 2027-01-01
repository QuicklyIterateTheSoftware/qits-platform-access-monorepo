package winsetup

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/tray"
)

func syntheticPEGUI(tag string) []byte {
	const peOffset = 0x80
	buf := make([]byte, peOffset+4+20+112+len(tag))
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[60:64], peOffset)
	copy(buf[peOffset:peOffset+4], "PE\x00\x00")
	binary.LittleEndian.PutUint16(buf[peOffset+4:peOffset+6], 0x8664)
	opt := peOffset + 24
	binary.LittleEndian.PutUint16(buf[opt:opt+2], 0x020b)
	binary.LittleEndian.PutUint16(buf[opt+68:opt+70], 2)
	copy(buf[peOffset+4+20+112:], tag)
	return buf
}

type fakeWinEnv struct {
	t           *testing.T
	home        string
	winInstall  string
	wslInstall  string
	registry    *testkit.Registry
	env         platform.Env
	userPath    string
	runRegValue string
	trayRunning bool
	launched    int
	stopped     int
}

func newFakeWinEnv(t *testing.T, trayVersion string, trayBytes []byte) *fakeWinEnv {
	t.Helper()
	home := testkit.SignIn(t, "https://idp.qits.example.org/idp", time.Hour, time.Hour)
	wslDir := filepath.Join(home, "mnt-c-localappdata-qits")
	reg := testkit.NewRegistry(t, "2027.101.100000", []byte("cli"))
	reg.ExtraDaemons = map[string]*testkit.Release{
		ArtifactName: {Latest: trayVersion, File: trayBytes},
	}
	return &fakeWinEnv{
		t:          t,
		home:       home,
		winInstall: `C:\Users\alice\AppData\Local\qits`,
		wslInstall: wslDir,
		registry:   reg,
		env: platform.Env{
			"XDG_CONFIG_HOME":    home,
			"WSL_DISTRO_NAME":    "Ubuntu-24.04",
			"QITS_ARTIFACTS_URL": reg.URL + "/",
		},
		userPath: `C:\Users\alice\bin`,
	}
}

func (f *fakeWinEnv) host() Host {
	return Host{
		Env:      f.env,
		ReadFile: os.ReadFile,
		Stat:     os.Stat,
		Find: func(_ map[string]string, name string) string {
			switch name {
			case "powershell.exe":
				return "/fake/powershell.exe"
			case "wslpath":
				return "/fake/wslpath"
			}
			return ""
		},
		Run: func(_ context.Context, cmd program.Command) (program.Result, error) {
			if len(cmd.Args) == 0 {
				return program.Result{Exit: 1}, nil
			}
			if cmd.Args[0] == "/fake/wslpath" && len(cmd.Args) == 3 && cmd.Args[1] == "-u" {
				if strings.EqualFold(cmd.Args[2], f.winInstall) {
					return program.Result{Out: f.wslInstall + "\n"}, nil
				}
				return program.Result{Out: filepath.Join(f.home, "custom-win-dir") + "\n"}, nil
			}
			if cmd.Args[0] == "/fake/powershell.exe" && len(cmd.Args) >= 4 {
				script := cmd.Args[len(cmd.Args)-1]
				return f.evalPowerShell(script), nil
			}
			return program.Result{Exit: 1, Err: "unexpected command"}, nil
		},
	}
}

func (f *fakeWinEnv) evalPowerShell(script string) program.Result {
	switch {
	case strings.Contains(script, "GetFolderPath('LocalApplicationData')"):
		return program.Result{Out: f.winInstall}
	case strings.Contains(script, "Write-Output 'added'"):
		if strings.Contains(strings.ToLower(f.userPath), strings.ToLower(f.winInstall)) {
			return program.Result{Out: "present\n"}
		}
		if f.userPath != "" {
			f.userPath += ";" + f.winInstall
		} else {
			f.userPath = f.winInstall
		}
		return program.Result{Out: "added\n"}
	case strings.Contains(script, "$kept += $p"):
		var kept []string
		for _, p := range strings.Split(f.userPath, ";") {
			if !strings.EqualFold(strings.TrimRight(p, `\`), strings.TrimRight(f.winInstall, `\`)) && p != "" {
				kept = append(kept, p)
			}
		}
		f.userPath = strings.Join(kept, ";")
		return program.Result{}
	case strings.Contains(script, "Write-Output 'yes'; exit 0"):
		if strings.Contains(strings.ToLower(f.userPath), strings.ToLower(f.winInstall)) {
			return program.Result{Out: "yes\n"}
		}
		return program.Result{Out: "no\n"}
	case strings.Contains(script, "Set-ItemProperty") && strings.Contains(script, RunKeyName):
		f.runRegValue = `"` + JoinWinPath(f.winInstall, BinaryName) + `"`
		return program.Result{}
	case strings.Contains(script, "Remove-ItemProperty") && strings.Contains(script, RunKeyName):
		f.runRegValue = ""
		return program.Result{}
	case strings.Contains(script, "Get-ItemProperty") && strings.Contains(script, RunKeyName):
		return program.Result{Out: f.runRegValue + "\n"}
	case strings.Contains(script, "Write-Output 'not-running'"):
		if !f.trayRunning {
			return program.Result{Out: "not-running\n"}
		}
		f.trayRunning = false
		f.stopped++
		return program.Result{Out: "stopped\n"}
	case strings.Contains(script, "Write-Output 'running'"):
		if f.trayRunning {
			return program.Result{Out: "running\n"}
		}
		return program.Result{Out: "stopped\n"}
	case strings.Contains(script, "Start-Process -FilePath"):
		f.trayRunning = true
		f.launched++
		return program.Result{}
	default:
		f.t.Fatalf("unhandled PowerShell script: %s", script)
		return program.Result{Exit: 1}
	}
}

func (f *fakeWinEnv) runCmd(values map[string]any) (string, error) {
	f.t.Helper()
	var out strings.Builder
	if values == nil {
		values = map[string]any{}
	}
	call := &handwritten.Call{
		Line:     &command.Line{Values: values},
		Out:      &out,
		Err:      &out,
		Platform: &platform.Platform{Env: f.env, Err: &out},
	}
	err := run(context.Background(), call, f.host())
	if strings.Contains(out.String(), "access-0") {
		f.t.Error("token leaked in output")
	}
	return out.String(), err
}

func TestInstallStatusAndRemoveFlow(t *testing.T) {
	pe := syntheticPEGUI("v1")
	f := newFakeWinEnv(t, "2027.101.120000", pe)

	// Install
	out, err := f.runCmd(map[string]any{"node": "workstation"})
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Installed qits-tray-windows-amd64 2027.101.120000") {
		t.Fatalf("unexpected install output:\n%s", out)
	}
	if !f.trayRunning || f.launched != 1 {
		t.Fatalf("expected tray launched once, running=%v launched=%d", f.trayRunning, f.launched)
	}
	if f.runRegValue == "" {
		t.Fatal("expected HKCU Run key to be registered")
	}
	if !strings.Contains(f.userPath, f.winInstall) {
		t.Fatalf("expected user PATH to contain %s, got %s", f.winInstall, f.userPath)
	}

	// Verify installed binary and tray.json (zero tokens!)
	exePath := filepath.Join(f.wslInstall, BinaryName)
	if err := tray.ValidatePE32PlusGUIFile(exePath); err != nil {
		t.Fatalf("installed binary is not valid PE32+ GUI: %v", err)
	}
	trayRaw, err := os.ReadFile(filepath.Join(f.wslInstall, tray.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(trayRaw), "access-0") {
		t.Fatal("tray.json must never contain QITS tokens")
	}
	trayCfg, err := tray.LoadConfig(filepath.Join(f.wslInstall, tray.ConfigFileName))
	if err != nil || trayCfg.Distro != "Ubuntu-24.04" || trayCfg.Node != "workstation" {
		t.Fatalf("unexpected tray.json: %+v err=%v", trayCfg, err)
	}

	// Verify windows-integration.json permissions and fields
	cfgDir := filepath.Join(f.home, "qits")
	info, err := os.Stat(StateFile(cfgDir))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 windows-integration.json, err=%v mode=%v", err, info.Mode())
	}
	st, err := ReadState(cfgDir)
	if err != nil || st == nil || st.Version != "2027.101.120000" || !st.AddedToPath || !st.AutoStart {
		t.Fatalf("unexpected state: %+v err=%v", st, err)
	}

	// Re-install is idempotent on PATH and stops running tray before replacing.
	out, err = f.runCmd(map[string]any{"node": "workstation", "no-launch": true})
	if err != nil {
		t.Fatalf("re-install failed: %v", err)
	}
	if f.stopped != 1 || f.trayRunning {
		t.Fatalf("expected previous tray stopped and --no-launch honored: stopped=%d running=%v", f.stopped, f.trayRunning)
	}
	if strings.Count(f.userPath, f.winInstall) != 1 {
		t.Fatalf("PATH entry duplicated: %s", f.userPath)
	}

	// Status
	statusOut, err := f.runCmd(map[string]any{"status": true})
	if err != nil {
		t.Fatalf("--status failed: %v\n%s", err, statusOut)
	}
	for _, want := range []string{"installed   yes", "version     2027.101.120000", "distro      Ubuntu-24.04", "path        yes", "running     no"} {
		if !strings.Contains(statusOut, want) {
			t.Errorf("--status missing %q:\n%s", want, statusOut)
		}
	}

	// Remove
	removeOut, err := f.runCmd(map[string]any{"remove": true})
	if err != nil {
		t.Fatalf("--remove failed: %v\n%s", err, removeOut)
	}
	if f.runRegValue != "" {
		t.Fatalf("Run key not removed: %s", f.runRegValue)
	}
	if strings.Contains(f.userPath, f.winInstall) {
		t.Fatalf("PATH entry not cleaned: %s", f.userPath)
	}
	if _, err := os.Stat(exePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("qits-tray.exe still exists: %v", err)
	}
	if st, err := ReadState(cfgDir); err != nil || st != nil {
		t.Fatalf("state still exists: %+v err=%v", st, err)
	}

	// Status after remove exits 1
	_, err = f.runCmd(map[string]any{"status": true})
	var failed *failure.Error
	if !errors.As(err, &failed) || failed.Exit != failure.Failed {
		t.Fatalf("expected exit 1 on --status after remove, got %v", err)
	}
}

func TestDownloadVerificationProtectsExistingBinary(t *testing.T) {
	good := syntheticPEGUI("good")
	f := newFakeWinEnv(t, "2027.101.120000", good)
	if _, err := f.runCmd(map[string]any{"no-launch": true}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		mutate func(r *testkit.Release)
		want   string
	}{
		{
			name:   "bad digest",
			mutate: func(r *testkit.Release) { r.Digest = "sha256:" + strings.Repeat("b", 64) },
			want:   "sha256 digest",
		},
		{
			name:   "wrong size",
			mutate: func(r *testkit.Release) { r.Size = len(good) + 10 },
			want:   "not the",
		},
		{
			name:   "not a PE GUI executable",
			mutate: func(r *testkit.Release) { r.File = []byte("#!/bin/sh\necho nope\n") },
			want:   "not a valid Windows GUI executable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f.registry.Set(func(r *testkit.Release) {
				rel := &testkit.Release{Latest: "2027.101.130000", File: good}
				tc.mutate(rel)
				r.ExtraDaemons[ArtifactName] = rel
			})
			_, err := f.runCmd(map[string]any{"no-launch": true})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want substring %q", err, tc.want)
			}
			got, _ := os.ReadFile(filepath.Join(f.wslInstall, BinaryName))
			if string(got) != string(good) {
				t.Fatal("existing qits-tray.exe was modified despite failed verification")
			}
		})
	}
}

func TestRefusals(t *testing.T) {
	f := newFakeWinEnv(t, "2027.101.120000", syntheticPEGUI("v1"))

	// Both --status and --remove
	_, err := f.runCmd(map[string]any{"status": true, "remove": true})
	var failed *failure.Error
	if !errors.As(err, &failed) || failed.Exit != failure.Usage {
		t.Fatalf("expected usage error for --status + --remove, got %v", err)
	}

	// Non-WSL
	delete(f.env, "WSL_DISTRO_NAME")
	f.env["QITS_PROC_VERSION"] = filepath.Join(f.home, "non-wsl-proc-version")
	_ = os.WriteFile(f.env["QITS_PROC_VERSION"], []byte("Linux version 6.8.0-generic"), 0o600)
	_, err = f.runCmd(nil)
	if !errors.As(err, &failed) || failed.Exit != failure.Usage || !strings.Contains(failed.Message, "WSL") {
		t.Fatalf("expected non-WSL refusal, got %v", err)
	}

	// Workspace token
	f.env["WSL_DISTRO_NAME"] = "Ubuntu"
	f.env["QITS_TOKEN"] = "agent-token"
	_, err = f.runCmd(nil)
	if !errors.As(err, &failed) || failed.Exit != failure.Usage {
		t.Fatalf("expected workspace refusal, got %v", err)
	}
}
