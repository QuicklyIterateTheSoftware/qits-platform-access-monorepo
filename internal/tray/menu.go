package tray

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// CommandID identifies a clickable action in the tray popup menu.
type CommandID uint16

const (
	CmdNone CommandID = iota
	CmdSettings
	CmdToggleQuotas
	CmdToggleMaintenance
	CmdWSLStart
	CmdWSLStop
	CmdWSLShutdown
	CmdNodeAgentStart
	CmdNodeAgentStop
	CmdExit
)

// MenuItem is a platform-independent entry in the tray popup menu.
type MenuItem struct {
	ID        CommandID
	Label     string
	Checked   bool
	Disabled  bool
	Separator bool
	Submenu   []MenuItem
}

// MenuModel holds the complete right-click menu tree for a Snapshot.
type MenuModel struct {
	Items []MenuItem
}

// BuildMenu constructs the tray right-click menu for snap.
func BuildMenu(snap Snapshot) MenuModel {
	wslLabel := "WSL: " + runningWord(snap.WSLRunning)
	if snap.Distro != "" {
		wslLabel = fmt.Sprintf("WSL (%s): %s", snap.Distro, runningWord(snap.WSLRunning))
	}
	agentLabel := "Node Agent: " + runningWord(snap.NodeAgent.Running)
	if snap.NodeAgent.Backend == BackendDocker && snap.NodeAgent.Container != "" {
		agentLabel = fmt.Sprintf("Node Agent (%s): %s", snap.NodeAgent.Container, runningWord(snap.NodeAgent.Running))
	}

	return MenuModel{
		Items: []MenuItem{
			{ID: CmdSettings, Label: "Settings..."},
			{ID: CmdToggleQuotas, Label: "Quotas active", Checked: snap.QuotasActive},
			{ID: CmdToggleMaintenance, Label: "Maintenance mode", Checked: snap.MaintenanceActive},
			{Separator: true},
			{
				Label: wslLabel,
				Submenu: []MenuItem{
					{ID: CmdWSLStart, Label: "Started", Checked: snap.WSLRunning},
					{ID: CmdWSLStop, Label: "Stopped", Checked: !snap.WSLRunning},
					{Separator: true},
					{ID: CmdWSLShutdown, Label: "Shutdown all WSL"},
				},
			},
			{
				Label: agentLabel,
				Submenu: []MenuItem{
					{ID: CmdNodeAgentStart, Label: "Started", Checked: snap.NodeAgent.Running},
					{ID: CmdNodeAgentStop, Label: "Stopped", Checked: !snap.NodeAgent.Running},
				},
			},
			{Separator: true},
			{ID: CmdExit, Label: "Exit"},
		},
	}
}

// Tooltip formats a concise Windows tray tooltip (max 127 UTF-16 code units).
func Tooltip(snap Snapshot) string {
	node := snap.Node
	if node == "" {
		node = DefaultNode
	}
	if !snap.WSLRunning {
		return clampTooltip(fmt.Sprintf("QITS (%s) - WSL stopped", node))
	}
	parts := []string{fmt.Sprintf("QITS (%s)", node)}
	if snap.MaintenanceActive {
		parts = append(parts, "Maintenance")
	} else if snap.QuotasActive {
		parts = append(parts, "Quotas on")
	} else {
		parts = append(parts, "Quotas off")
	}
	if snap.NodeAgent.Running {
		parts = append(parts, "Agent on")
	} else {
		parts = append(parts, "Agent off")
	}
	return clampTooltip(strings.Join(parts, " | "))
}

func runningWord(running bool) string {
	if running {
		return "Running"
	}
	return "Stopped"
}

func clampTooltip(s string) string {
	if len(s) > 120 {
		return s[:120]
	}
	return s
}

// FormatAllotmentsText formats per-service allotments as "service=percent" lines
// for the Settings dialog text area.
func FormatAllotmentsText(allotments map[string]int, discovered []string) string {
	seen := map[string]int{}
	for svc, pct := range allotments {
		seen[svc] = pct
	}
	names := make([]string, 0, len(seen)+len(discovered))
	present := map[string]bool{}
	for svc := range seen {
		names = append(names, svc)
		present[svc] = true
	}
	for _, svc := range discovered {
		if svc != "" && !present[svc] {
			names = append(names, svc)
			present[svc] = true
		}
	}
	if len(names) == 0 {
		return "dev-qits-release=50"
	}
	slices.Sort(names)
	lines := make([]string, 0, len(names))
	for _, svc := range names {
		if pct, ok := seen[svc]; ok {
			lines = append(lines, fmt.Sprintf("%s=%d", svc, pct))
		} else {
			lines = append(lines, svc+"=")
		}
	}
	return strings.Join(lines, "\r\n")
}

// ParseAllotmentsText parses lines of "service=percent" from the Settings dialog.
// Blank lines and lines with empty percentage ("service=") are skipped (cleared).
func ParseAllotmentsText(text string) (map[string]int, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	out := map[string]int{}
	for i, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		svc, val, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected service=percent, got %q", i+1, line)
		}
		svc = strings.TrimSpace(svc)
		val = strings.TrimSpace(val)
		if svc == "" {
			return nil, fmt.Errorf("line %d: service name is empty", i+1)
		}
		if val == "" {
			continue
		}
		pct, err := strconv.Atoi(val)
		if err != nil || pct < 0 || pct > 100 {
			return nil, fmt.Errorf("line %d: invalid percent %q for %s (want 0..100)", i+1, val, svc)
		}
		out[svc] = pct
	}
	return out, nil
}
