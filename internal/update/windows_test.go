package update

import (
	"context"
	bin "encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/winsetup"
)

func syntheticTrayPE(tag string) []byte {
	const peOffset = 0x80
	buf := make([]byte, peOffset+4+20+112+len(tag))
	buf[0], buf[1] = 'M', 'Z'
	bin.LittleEndian.PutUint32(buf[60:64], peOffset)
	copy(buf[peOffset:peOffset+4], "PE\x00\x00")
	bin.LittleEndian.PutUint16(buf[peOffset+4:peOffset+6], 0x8664)
	opt := peOffset + 24
	bin.LittleEndian.PutUint16(buf[opt:opt+2], 0x020b)
	bin.LittleEndian.PutUint16(buf[opt+68:opt+70], 2)
	copy(buf[peOffset+4+20+112:], tag)
	return buf
}

type fakeTrayHost struct {
	running  bool
	stopped  int
	launched int
}

func (f *fakeTrayHost) host(env platform.Env) *winsetup.Host {
	h := winsetup.Host{
		Env:      env,
		ReadFile: os.ReadFile,
		Stat:     os.Stat,
		Find: func(_ map[string]string, name string) string {
			if name == "powershell.exe" {
				return "/fake/powershell.exe"
			}
			return ""
		},
		Run: func(_ context.Context, cmd program.Command) (program.Result, error) {
			script := cmd.Args[len(cmd.Args)-1]
			switch {
			case strings.Contains(script, "Write-Output 'not-running'"):
				if !f.running {
					return program.Result{Out: "not-running\n"}, nil
				}
				f.running = false
				f.stopped++
				return program.Result{Out: "stopped\n"}, nil
			case strings.Contains(script, "Start-Process -FilePath"):
				f.running = true
				f.launched++
				return program.Result{}, nil
			default:
				return program.Result{Exit: 1}, nil
			}
		},
	}
	return &h
}

func (w *world) runWithHost(host *winsetup.Host, options ...string) (string, error) {
	w.t.Helper()
	var out strings.Builder
	line := &command.Line{Values: map[string]any{}}
	for _, option := range options {
		line.Values[option] = true
	}
	err := runWithHost(context.Background(), &handwritten.Call{
		Line:     line,
		Out:      &out,
		Err:      &out,
		Platform: &platform.Platform{Env: w.env, Err: &out},
		Version:  w.version,
	}, w.installed, host)
	return out.String(), err
}

func (w *world) setupWindowsIntegration(version string, initialPE []byte) string {
	w.t.Helper()
	wslDir := filepath.Join(w.env["XDG_CONFIG_HOME"], "win-qits")
	if err := winsetup.InstallBinary(wslDir, initialPE); err != nil {
		w.t.Fatal(err)
	}
	w.env["WSL_DISTRO_NAME"] = "Ubuntu"
	err := winsetup.WriteState(w.config(), winsetup.State{
		Version:           version,
		WindowsDir:        `C:\Users\alice\AppData\Local\qits`,
		WSLDir:            wslDir,
		BinaryWindowsPath: `C:\Users\alice\AppData\Local\qits\qits-tray.exe`,
		BinaryWSLPath:     filepath.Join(wslDir, winsetup.BinaryName),
		Distro:            "Ubuntu",
		Node:              "workstation",
		AutoStart:         true,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return filepath.Join(wslDir, winsetup.BinaryName)
}

func TestUpdateWithoutWindowsIntegrationMakesNoExtraCalls(t *testing.T) {
	w := newWorld(t)
	w.registry.Set(func(r *testkit.Release) {
		r.ExtraDaemons = map[string]*testkit.Release{
			winsetup.ArtifactName: {Latest: latest, File: syntheticTrayPE("new")},
		}
	})
	out, err := w.run()
	if err != nil || out != "Updated qits from "+running+" to "+latest+".\n" {
		t.Fatalf("unexpected result: %q %v", out, err)
	}
	// Exactly 3 calls: GET daemons list, HEAD cli, GET cli (zero calls for tray).
	if calls := strings.Join(w.registry.Calls(), " "); calls != "GET HEAD GET" {
		t.Fatalf("unexpected registry calls: %s", calls)
	}
}

func TestUpdateDualBinaryCheckAndInstall(t *testing.T) {
	w := newWorld(t)
	oldPE := syntheticTrayPE("old")
	newPE := syntheticTrayPE("new")
	trayPath := w.setupWindowsIntegration(running, oldPE)
	w.registry.Set(func(r *testkit.Release) {
		r.ExtraDaemons = map[string]*testkit.Release{
			winsetup.ArtifactName: {Latest: latest, File: newPE},
		}
	})

	fake := &fakeTrayHost{running: true}
	checkOut, err := w.runWithHost(fake.host(w.env), "check")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(checkOut, "qits "+latest+" is released") || !strings.Contains(checkOut, "qits-tray-windows-amd64 "+latest+" is released") {
		t.Fatalf("unexpected --check output:\n%s", checkOut)
	}

	out, err := w.runWithHost(fake.host(w.env))
	if err != nil {
		t.Fatalf("dual update failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Updated qits from "+running+" to "+latest+".") ||
		!strings.Contains(out, "Updated qits-tray-windows-amd64 from "+running+" to "+latest+".") {
		t.Fatalf("unexpected update output:\n%s", out)
	}
	w.is(latest)
	gotPE, _ := os.ReadFile(trayPath)
	if string(gotPE) != string(newPE) {
		t.Fatal("qits-tray.exe was not updated")
	}
	if fake.stopped != 1 || fake.launched != 1 || !fake.running {
		t.Fatalf("expected running tray to be stopped and relaunched: %+v", fake)
	}
	st, err := winsetup.ReadState(w.config())
	if err != nil || st == nil || st.Version != latest {
		t.Fatalf("windows-integration.json version not updated: %+v err=%v", st, err)
	}
}

func TestUpdateTrayOnlyWhenCLIIsCurrent(t *testing.T) {
	w := newWorld(t)
	w.version = latest
	w.write(w.installed, script(latest), 0o755)
	oldPE := syntheticTrayPE("old")
	newPE := syntheticTrayPE("new")
	trayPath := w.setupWindowsIntegration(running, oldPE)
	w.registry.Set(func(r *testkit.Release) {
		r.ExtraDaemons = map[string]*testkit.Release{
			winsetup.ArtifactName: {Latest: latest, File: newPE},
		}
	})

	fake := &fakeTrayHost{running: false}
	out, err := w.runWithHost(fake.host(w.env))
	if err != nil {
		t.Fatalf("tray-only update failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "qits is up to date ("+latest+").") ||
		!strings.Contains(out, "Updated qits-tray-windows-amd64 from "+running+" to "+latest+".") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	gotPE, _ := os.ReadFile(trayPath)
	if string(gotPE) != string(newPE) {
		t.Fatal("qits-tray.exe was not updated")
	}
	if fake.launched != 0 || fake.running {
		t.Fatalf("stopped tray should not be relaunched: %+v", fake)
	}
}

func TestUpdateBadTrayDownloadLeavesExistingExeIntact(t *testing.T) {
	w := newWorld(t)
	w.version = latest
	w.write(w.installed, script(latest), 0o755)
	oldPE := syntheticTrayPE("old")
	trayPath := w.setupWindowsIntegration(running, oldPE)
	w.registry.Set(func(r *testkit.Release) {
		r.ExtraDaemons = map[string]*testkit.Release{
			winsetup.ArtifactName: {Latest: latest, File: []byte("not-a-pe-executable")},
		}
	})

	fake := &fakeTrayHost{running: true}
	_, err := w.runWithHost(fake.host(w.env))
	if err == nil || !strings.Contains(err.Error(), "not a valid Windows GUI executable") {
		t.Fatalf("expected PE validation error, got %v", err)
	}
	gotPE, _ := os.ReadFile(trayPath)
	if string(gotPE) != string(oldPE) {
		t.Fatal("existing qits-tray.exe was modified on bad download")
	}
	if fake.stopped != 0 {
		t.Fatalf("tray should not have been stopped before verification passed: stopped=%d", fake.stopped)
	}
}
