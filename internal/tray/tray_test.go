package tray

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

// makeSyntheticPE builds a minimal valid PE32+ executable header with the given
// machine, optional header magic, and subsystem for testing.
func makeSyntheticPE(machine, optMagic, subsystem uint16) []byte {
	const peOffset = 0x80
	buf := make([]byte, peOffset+4+20+112)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[60:64], peOffset)
	copy(buf[peOffset:peOffset+4], "PE\x00\x00")
	binary.LittleEndian.PutUint16(buf[peOffset+4:peOffset+6], machine)
	opt := peOffset + 24
	binary.LittleEndian.PutUint16(buf[opt:opt+2], optMagic)
	binary.LittleEndian.PutUint16(buf[opt+68:opt+70], subsystem)
	return buf
}

func encodeUTF16LE(s string, bom bool) []byte {
	u16 := utf16.Encode([]rune(s))
	out := make([]byte, 0, len(u16)*2+2)
	if bom {
		out = append(out, 0xFF, 0xFE)
	}
	for _, v := range u16 {
		out = binary.LittleEndian.AppendUint16(out, v)
	}
	return out
}

type recordedCall struct {
	name string
	args []string
}

type fakeRunner struct {
	calls   []recordedCall
	handler func(name string, args []string) (RunResult, error)
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (RunResult, error) {
	cp := append([]string(nil), args...)
	f.calls = append(f.calls, recordedCall{name: name, args: cp})
	if f.handler != nil {
		return f.handler(name, cp)
	}
	return RunResult{ExitCode: 0}, nil
}

func TestValidatePE32PlusGUI(t *testing.T) {
	valid := makeSyntheticPE(peMachineAMD64, peOptionalMagicPE32Plus, peSubsystemWindowsGUI)
	if err := ValidatePE32PlusGUI(valid); err != nil {
		t.Fatalf("expected valid PE32+ GUI, got %v", err)
	}

	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"too short", []byte("MZ"), "too short"},
		{"no MZ", make([]byte, 256), "MZ"},
		{"console subsystem", makeSyntheticPE(peMachineAMD64, peOptionalMagicPE32Plus, 3), "subsystem 3"},
		{"pe32 not pe32+", makeSyntheticPE(peMachineAMD64, 0x010b, peSubsystemWindowsGUI), "magic 0x010b"},
		{"wrong machine", makeSyntheticPE(0x014c, peOptionalMagicPE32Plus, peSubsystemWindowsGUI), "machine 0x014c"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePE32PlusGUI(tc.data)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestConfigPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tray.json")

	// Missing file returns defaults.
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Node != DefaultNode || cfg.NodeAgentMode != NodeAgentAuto {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	mem := 16384
	cfg.Distro = "Ubuntu-24.04"
	cfg.Node = "workstation"
	cfg.UsableMemoryMB = &mem
	cfg.Allotments = map[string]int{"dev-qits-release": 60, "qits-workspaces": 30}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Distro != "Ubuntu-24.04" || loaded.Node != "workstation" || loaded.UsableMemoryMB == nil || *loaded.UsableMemoryMB != 16384 {
		t.Fatalf("unexpected loaded config: %+v", loaded)
	}
	if !reflect.DeepEqual(loaded.Allotments, cfg.Allotments) {
		t.Fatalf("allotments mismatch: got %+v, want %+v", loaded.Allotments, cfg.Allotments)
	}

	bad := cfg.Clone()
	bad.Allotments["dev-qits-release"] = 101
	if err := SaveConfig(path, bad); err == nil {
		t.Fatal("expected validation error for allotment > 100")
	}
}

func TestParseWSLListOutput(t *testing.T) {
	listText := "Windows Subsystem for Linux Distributions:\r\nUbuntu-24.04 (Default)\r\n* Debian\r\n"

	for _, tc := range []struct {
		name string
		raw  []byte
		want []string
	}{
		{"utf16le no bom", encodeUTF16LE(listText, false), []string{"Ubuntu-24.04", "Debian"}},
		{"utf16le with bom", encodeUTF16LE(listText, true), []string{"Ubuntu-24.04", "Debian"}},
		{"utf8 fallback", []byte(listText), []string{"Ubuntu-24.04", "Debian"}},
		{"utf8 bom", append([]byte{0xEF, 0xBB, 0xBF}, []byte("Ubuntu\n")...), []string{"Ubuntu"}},
		{"none running", encodeUTF16LE("There are no running distributions.\r\n", false), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseWSLListOutput(tc.raw)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestRefreshDoesNotWakeStoppedWSL(t *testing.T) {
	runner := &fakeRunner{
		handler: func(name string, args []string) (RunResult, error) {
			if strings.Join(args, " ") == "--list --running" {
				return RunResult{Stdout: encodeUTF16LE("There are no running distributions.\r\n", false)}, nil
			}
			t.Fatalf("unexpected command that would wake WSL: %s %v", name, args)
			return RunResult{}, nil
		},
	}
	ctrl := NewController(Config{Distro: "Ubuntu", Node: "workstation"}, "", runner)
	snap := ctrl.Refresh(context.Background())

	if snap.WSLRunning {
		t.Fatal("expected WSLRunning=false")
	}
	if snap.NodeAgent.Running {
		t.Fatal("expected NodeAgent.Running=false")
	}
	if len(runner.calls) != 1 {
		t.Fatalf("expected exactly 1 wsl.exe --list --running call, got %d: %+v", len(runner.calls), runner.calls)
	}
}

func TestRefreshRunningWSLAndNodeAgentDetection(t *testing.T) {
	t.Run("docker container detected in auto mode", func(t *testing.T) {
		runner := &fakeRunner{
			handler: func(_ string, args []string) (RunResult, error) {
				joined := strings.Join(args, " ")
				switch joined {
				case "--list --running":
					return RunResult{Stdout: encodeUTF16LE("Windows Subsystem for Linux Distributions:\r\nUbuntu (Default)\r\n", false)}, nil
				case "-d Ubuntu -- docker ps -a --format {{.Names}}\t{{.Image}}\t{{.State}}":
					return RunResult{Stdout: []byte("other\tnginx\trunning\nqits-nodes-agent\tregistry/nodes-agent:latest\trunning\n")}, nil
				case "-d Ubuntu -- qits nodes show --node workstation -o json":
					return RunResult{Stdout: []byte(`{"target":"workstation","usableMemoryMb":16384,"allotmentsApply":true,"maintenance":null}`)}, nil
				case "-d Ubuntu -- qits nodes allotments list --node workstation -o json":
					return RunResult{Stdout: []byte(`[{"service":"dev-qits-release","applies":true,"percent":50},{"service":"qits-workspaces","applies":true,"percent":null}]`)}, nil
				case "-d Ubuntu -- qits nodes maintenance show --node workstation -o json":
					return RunResult{Stdout: []byte(`{"holds":true,"maintenance":{"reason":"Workstation tray"}}`)}, nil
				default:
					t.Fatalf("unexpected command: %s", joined)
					return RunResult{}, nil
				}
			},
		}
		ctrl := NewController(Config{Distro: "Ubuntu", Node: "workstation"}, "", runner)
		snap := ctrl.Refresh(context.Background())

		if !snap.WSLRunning || !snap.NodeReachable {
			t.Fatalf("expected running WSL and reachable node: %+v", snap)
		}
		if snap.NodeAgent.Backend != BackendDocker || !snap.NodeAgent.Running || snap.NodeAgent.Container != "qits-nodes-agent" {
			t.Fatalf("unexpected node agent: %+v", snap.NodeAgent)
		}
		if !snap.QuotasActive || !snap.MaintenanceActive {
			t.Fatalf("expected QuotasActive=true and MaintenanceActive=true: %+v", snap)
		}
		if snap.UsableMemoryMB == nil || *snap.UsableMemoryMB != 16384 {
			t.Fatalf("unexpected usable memory: %v", snap.UsableMemoryMB)
		}
		if snap.ActiveAllotments["dev-qits-release"] != 50 || len(snap.ActiveAllotments) != 1 {
			t.Fatalf("unexpected active allotments: %+v", snap.ActiveAllotments)
		}
	})

	t.Run("systemd fallback when docker has no nodes-agent container", func(t *testing.T) {
		runner := &fakeRunner{
			handler: func(_ string, args []string) (RunResult, error) {
				joined := strings.Join(args, " ")
				switch joined {
				case "--list --running":
					return RunResult{Stdout: encodeUTF16LE("Ubuntu\r\n", false)}, nil
				case "-d Ubuntu -- docker ps -a --format {{.Names}}\t{{.Image}}\t{{.State}}":
					return RunResult{ExitCode: 1, Stderr: []byte("docker not running")}, nil
				case "-d Ubuntu -- systemctl is-active nodes-agent.service":
					return RunResult{Stdout: []byte("active\n")}, nil
				case "-d Ubuntu -- systemctl is-active nodes-agent-docker.service":
					return RunResult{Stdout: []byte("active\n")}, nil
				case "-d Ubuntu -- qits nodes show --node workstation -o json":
					return RunResult{Stdout: []byte(`{"target":"workstation","allotmentsApply":true,"maintenance":null}`)}, nil
				case "-d Ubuntu -- qits nodes allotments list --node workstation -o json":
					return RunResult{Stdout: []byte(`[{"service":"dev-qits-release","applies":true,"percent":null}]`)}, nil
				case "-d Ubuntu -- qits nodes maintenance show --node workstation -o json":
					return RunResult{Stdout: []byte(`{"holds":false,"maintenance":null}`)}, nil
				default:
					t.Fatalf("unexpected command: %s", joined)
					return RunResult{}, nil
				}
			},
		}
		ctrl := NewController(Config{Distro: "Ubuntu", Node: "workstation"}, "", runner)
		snap := ctrl.Refresh(context.Background())

		if snap.NodeAgent.Backend != BackendSystemd || !snap.NodeAgent.Running || !snap.NodeAgent.HasDockerUnit {
			t.Fatalf("unexpected systemd node agent: %+v", snap.NodeAgent)
		}
		// allotmentsApply is true, but zero non-null percents -> QuotasActive is false!
		if snap.QuotasActive {
			t.Fatal("expected QuotasActive=false when no service has a non-null percent")
		}
	})
}

func TestQuotasActiveToggleSemantics(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "tray.json")
	saved := Config{
		Distro:     "Ubuntu",
		Node:       "workstation",
		Allotments: map[string]int{"dev-qits-release": 45, "qits-workspaces": 30},
	}
	if err := SaveConfig(cfgPath, saved); err != nil {
		t.Fatal(err)
	}

	t.Run("turn OFF clears active allotments while keeping switch ON and preserving tray.json", func(t *testing.T) {
		runner := &fakeRunner{
			handler: func(_ string, args []string) (RunResult, error) {
				if strings.Join(args, " ") == "-d Ubuntu -- qits nodes allotments list --node workstation -o json" {
					return RunResult{Stdout: []byte(`[{"service":"dev-qits-release","percent":45},{"service":"qits-workspaces","percent":30}]`)}, nil
				}
				return RunResult{}, nil
			},
		}
		ctrl := NewController(saved, cfgPath, runner)
		if err := ctrl.SetQuotasActive(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		var cmds []string
		for _, c := range runner.calls {
			cmds = append(cmds, strings.Join(c.args, " "))
		}
		want := []string{
			"-d Ubuntu -- qits nodes allotments list --node workstation -o json",
			"-d Ubuntu -- qits nodes allotments clear --node workstation --service dev-qits-release",
			"-d Ubuntu -- qits nodes allotments clear --node workstation --service qits-workspaces",
			"-d Ubuntu -- qits nodes allotments switch --node workstation --state on",
		}
		if !reflect.DeepEqual(cmds, want) {
			t.Fatalf("commands mismatch:\ngot:  %#v\nwant: %#v", cmds, want)
		}
		after, err := LoadConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(after.Allotments, saved.Allotments) {
			t.Fatalf("tray.json saved percentages were lost: %+v", after.Allotments)
		}
	})

	t.Run("turn ON reapplies saved allotments and switches ON", func(t *testing.T) {
		runner := &fakeRunner{}
		ctrl := NewController(saved, cfgPath, runner)
		if err := ctrl.SetQuotasActive(context.Background(), true); err != nil {
			t.Fatal(err)
		}
		var cmds []string
		for _, c := range runner.calls {
			cmds = append(cmds, strings.Join(c.args, " "))
		}
		want := []string{
			"-d Ubuntu -- qits nodes allotments set --node workstation --service dev-qits-release --percent 45",
			"-d Ubuntu -- qits nodes allotments set --node workstation --service qits-workspaces --percent 30",
			"-d Ubuntu -- qits nodes allotments switch --node workstation --state on",
		}
		if !reflect.DeepEqual(cmds, want) {
			t.Fatalf("commands mismatch:\ngot:  %#v\nwant: %#v", cmds, want)
		}
	})
}

func TestMaintenanceAndSettingsAndWSLControls(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "tray.json")
	runner := &fakeRunner{}
	ctrl := NewController(Config{Distro: "Ubuntu", Node: "workstation"}, cfgPath, runner)

	if err := ctrl.SetMaintenance(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.SetMaintenance(context.Background(), false); err != nil {
		t.Fatal(err)
	}

	mem := 12288
	next := Config{
		Distro:         "Ubuntu",
		Node:           "workstation",
		UsableMemoryMB: &mem,
		Allotments:     map[string]int{"dev-qits-release": 55},
	}
	if err := ctrl.ApplySettings(context.Background(), next, []string{"dev-qits-release", "old-service"}); err != nil {
		t.Fatal(err)
	}

	if err := ctrl.StartWSL(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.StopWSL(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.ShutdownWSL(context.Background()); err != nil {
		t.Fatal(err)
	}

	var cmds []string
	for _, c := range runner.calls {
		cmds = append(cmds, strings.Join(c.args, " "))
	}
	want := []string{
		"-d Ubuntu -- qits nodes maintenance start --node workstation --reason Workstation tray",
		"-d Ubuntu -- qits nodes maintenance end --node workstation",
		"-d Ubuntu -- qits nodes usable-memory set --node workstation --memory 12288",
		"-d Ubuntu -- qits nodes allotments clear --node workstation --service old-service",
		"-d Ubuntu -- qits nodes allotments set --node workstation --service dev-qits-release --percent 55",
		"-d Ubuntu -- qits nodes allotments switch --node workstation --state on",
		"-d Ubuntu -- true",
		"--terminate Ubuntu",
		"--shutdown",
	}
	if !reflect.DeepEqual(cmds, want) {
		t.Fatalf("commands mismatch:\ngot:  %#v\nwant: %#v", cmds, want)
	}
}

func TestNodeAgentStartAndStop(t *testing.T) {
	t.Run("stop when WSL is stopped does not wake WSL", func(t *testing.T) {
		runner := &fakeRunner{
			handler: func(_ string, args []string) (RunResult, error) {
				if strings.Join(args, " ") == "--list --running" {
					return RunResult{Stdout: encodeUTF16LE("There are no running distributions.\r\n", false)}, nil
				}
				t.Fatalf("unexpected command: %v", args)
				return RunResult{}, nil
			},
		}
		ctrl := NewController(Config{Distro: "Ubuntu", Node: "workstation"}, "", runner)
		if err := ctrl.StopNodeAgent(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(runner.calls) != 1 {
			t.Fatalf("expected 1 call, got %d", len(runner.calls))
		}
	})

	t.Run("start when WSL is stopped wakes WSL and runs root systemctl without sudo", func(t *testing.T) {
		runner := &fakeRunner{
			handler: func(_ string, args []string) (RunResult, error) {
				switch strings.Join(args, " ") {
				case "--list --running":
					return RunResult{Stdout: encodeUTF16LE("There are no running distributions.\r\n", false)}, nil
				case "-d Ubuntu -- true":
					return RunResult{}, nil
				case "-d Ubuntu -- docker ps -a --format {{.Names}}\t{{.Image}}\t{{.State}}":
					return RunResult{ExitCode: 1}, nil
				case "-d Ubuntu -- systemctl is-active nodes-agent.service":
					return RunResult{ExitCode: 3, Stdout: []byte("inactive\n")}, nil
				case "-d Ubuntu -- systemctl is-active nodes-agent-docker.service":
					return RunResult{ExitCode: 3, Stdout: []byte("inactive\n")}, nil
				case "-d Ubuntu -- systemctl list-unit-files nodes-agent-docker.service":
					return RunResult{Stdout: []byte("nodes-agent-docker.service enabled\n")}, nil
				case "-d Ubuntu -u root -- systemctl start nodes-agent-docker.service nodes-agent.service":
					return RunResult{}, nil
				default:
					t.Fatalf("unexpected command: %v", args)
					return RunResult{}, nil
				}
			},
		}
		ctrl := NewController(Config{Distro: "Ubuntu", Node: "workstation"}, "", runner)
		if err := ctrl.StartNodeAgent(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestMenuModelAndAllotmentsParsing(t *testing.T) {
	snap := Snapshot{
		Distro:            "Ubuntu",
		Node:              "workstation",
		WSLRunning:        true,
		QuotasActive:      true,
		MaintenanceActive: false,
		NodeAgent:         NodeAgentState{Running: true, Backend: BackendDocker, Container: "nodes-agent"},
	}
	menu := BuildMenu(snap)
	if len(menu.Items) != 8 {
		t.Fatalf("expected 8 top-level menu items, got %d", len(menu.Items))
	}
	if menu.Items[0].Label != "Settings..." || menu.Items[0].ID != CmdSettings {
		t.Fatalf("unexpected first item: %+v", menu.Items[0])
	}
	if !menu.Items[1].Checked || menu.Items[1].Label != "Quotas active" {
		t.Fatalf("unexpected quotas item: %+v", menu.Items[1])
	}
	if menu.Items[2].Checked || menu.Items[2].Label != "Maintenance mode" {
		t.Fatalf("unexpected maintenance item: %+v", menu.Items[2])
	}
	if menu.Items[4].Label != "WSL (Ubuntu): Running" || len(menu.Items[4].Submenu) != 4 {
		t.Fatalf("unexpected WSL submenu: %+v", menu.Items[4])
	}
	if menu.Items[5].Label != "Node Agent (nodes-agent): Running" || len(menu.Items[5].Submenu) != 2 {
		t.Fatalf("unexpected Node Agent submenu: %+v", menu.Items[5])
	}
	if tip := Tooltip(snap); !strings.Contains(tip, "Quotas on") || !strings.Contains(tip, "Agent on") {
		t.Fatalf("unexpected tooltip: %q", tip)
	}

	formatted := FormatAllotmentsText(map[string]int{"dev-qits-release": 40}, []string{"qits-workspaces"})
	parsed, err := ParseAllotmentsText(formatted)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parsed, map[string]int{"dev-qits-release": 40}) {
		t.Fatalf("unexpected parsed allotments: %+v", parsed)
	}
	if _, err := ParseAllotmentsText("bad-line"); err == nil {
		t.Fatal("expected parse error for missing =")
	}
}
