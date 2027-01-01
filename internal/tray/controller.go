package tray

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	defaultWSLBinary  = "wsl.exe"
	maintenanceReason = "Workstation tray"
)

// NodeAgentBackend identifies how the node agent runs inside WSL.
type NodeAgentBackend string

const (
	BackendNone    NodeAgentBackend = "none"
	BackendDocker  NodeAgentBackend = "docker"
	BackendSystemd NodeAgentBackend = "systemd"
)

// NodeAgentState describes the observed state of the node agent in WSL.
type NodeAgentState struct {
	Running       bool
	Backend       NodeAgentBackend
	Container     string
	HasDockerUnit bool
	Detail        string
}

// NodeShow is the subset of `qits nodes show --node <node> -o json` read by the tray.
type NodeShow struct {
	Target          string           `json:"target"`
	Name            string           `json:"name"`
	UsableMemoryMB  *int             `json:"usableMemoryMb"`
	MemoryLimitMB   *int             `json:"memoryLimitMb"`
	AllotmentsApply bool             `json:"allotmentsApply"`
	Maintenance     *NodeMaintenance `json:"maintenance"`
}

// NodeMaintenance is the maintenance object on `nodes show` and `nodes maintenance show`.
type NodeMaintenance struct {
	Since      string `json:"since"`
	Until      string `json:"until"`
	Reason     string `json:"reason"`
	Containers string `json:"containers"`
}

// AllotmentEntry is one row of `qits nodes allotments list --node <node> -o json`.
type AllotmentEntry struct {
	Service    string `json:"service"`
	Applies    bool   `json:"applies"`
	Percent    *int   `json:"percent"`
	AllottedMB int    `json:"allottedMb"`
	UsedMB     int    `json:"usedMb"`
}

// MaintenanceShow is the subset of `qits nodes maintenance show --node <node> -o json`.
type MaintenanceShow struct {
	Holds       bool             `json:"holds"`
	Maintenance *NodeMaintenance `json:"maintenance"`
}

// Snapshot captures the latest live state displayed in the tray menu and tooltip.
type Snapshot struct {
	Distro             string
	Node               string
	WSLRunning         bool
	NodeAgent          NodeAgentState
	NodeReachable      bool
	QuotasActive       bool
	AllotmentsApply    bool
	MaintenanceActive  bool
	UsableMemoryMB     *int
	ActiveAllotments   map[string]int
	DiscoveredServices []string
	LastError          string
}

// Controller executes tray refresh and action commands through wsl.exe.
type Controller struct {
	Config     Config
	ConfigPath string
	Runner     Runner
	WSLBinary  string
}

// NewController constructs a Controller with normalized configuration.
func NewController(cfg Config, configPath string, runner Runner) *Controller {
	return &Controller{
		Config:     cfg.Normalize(),
		ConfigPath: configPath,
		Runner:     runner,
		WSLBinary:  defaultWSLBinary,
	}
}

func (c *Controller) wslExe() string {
	if strings.TrimSpace(c.WSLBinary) != "" {
		return c.WSLBinary
	}
	return defaultWSLBinary
}

func (c *Controller) runWSL(ctx context.Context, args ...string) (RunResult, error) {
	if c.Runner == nil {
		return RunResult{}, errors.New("no command runner configured")
	}
	return c.Runner.Run(ctx, c.wslExe(), args...)
}

func (c *Controller) distroArgs(asRoot bool, command ...string) []string {
	var args []string
	if c.Config.Distro != "" {
		args = append(args, "-d", c.Config.Distro)
	}
	if asRoot {
		args = append(args, "-u", "root")
	}
	args = append(args, "--")
	args = append(args, command...)
	return args
}

func (c *Controller) runQits(ctx context.Context, qitsArgs ...string) (RunResult, error) {
	cmd := append([]string{"qits"}, qitsArgs...)
	res, err := c.runWSL(ctx, c.distroArgs(false, cmd...)...)
	if err != nil {
		return res, fmt.Errorf("qits %s failed: %w", strings.Join(qitsArgs, " "), err)
	}
	if !res.OK() {
		msg := strings.TrimSpace(DecodeWSLOutput(res.Stderr))
		if msg == "" {
			msg = strings.TrimSpace(DecodeWSLOutput(res.Stdout))
		}
		if msg == "" {
			msg = fmt.Sprintf("exit code %d", res.ExitCode)
		}
		return res, fmt.Errorf("qits %s: %s", strings.Join(qitsArgs, " "), msg)
	}
	return res, nil
}

// IsWSLRunning checks whether the configured WSL distribution is running
// using `wsl.exe --list --running`, which never wakes a stopped distribution.
func (c *Controller) IsWSLRunning(ctx context.Context) (bool, error) {
	res, err := c.runWSL(ctx, "--list", "--running")
	if err != nil {
		return false, err
	}
	if !res.OK() {
		// wsl.exe exits non-zero on some builds when no distributions are running.
		out := strings.ToLower(DecodeWSLOutput(res.Stdout) + " " + DecodeWSLOutput(res.Stderr))
		if strings.Contains(out, "no running distributions") {
			return false, nil
		}
		return false, fmt.Errorf("wsl --list --running failed (exit %d): %s", res.ExitCode, strings.TrimSpace(out))
	}
	running := ParseWSLListOutput(res.Stdout)
	if c.Config.Distro == "" {
		return len(running) > 0, nil
	}
	for _, d := range running {
		if strings.EqualFold(d, c.Config.Distro) {
			return true, nil
		}
	}
	return false, nil
}

// InspectNodeAgent checks the node agent inside an already-running WSL distro.
// Callers must verify WSL is running first so a stopped distro is never woken.
func (c *Controller) InspectNodeAgent(ctx context.Context) NodeAgentState {
	mode := c.Config.Normalize().NodeAgentMode
	if mode == NodeAgentAuto || mode == NodeAgentDocker {
		if state, found := c.inspectDockerNodeAgent(ctx); found {
			return state
		}
		if mode == NodeAgentDocker {
			return NodeAgentState{Running: false, Backend: BackendDocker, Container: c.Config.NodeAgentContainer}
		}
	}
	return c.inspectSystemdNodeAgent(ctx)
}

func (c *Controller) inspectDockerNodeAgent(ctx context.Context) (NodeAgentState, bool) {
	res, err := c.runWSL(ctx, c.distroArgs(false, "docker", "ps", "-a", "--format", "{{.Names}}\t{{.Image}}\t{{.State}}")...)
	if err != nil || !res.OK() {
		return NodeAgentState{}, false
	}
	target := strings.TrimPrefix(strings.TrimSpace(c.Config.NodeAgentContainer), "/")
	type candidate struct {
		name    string
		running bool
	}
	var fallback *candidate
	text := strings.ReplaceAll(DecodeWSLOutput(res.Stdout), "\r\n", "\n")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		name := strings.TrimPrefix(strings.TrimSpace(parts[0]), "/")
		image := strings.TrimSpace(parts[1])
		state := strings.ToLower(strings.TrimSpace(parts[2]))
		isRunning := state == "running"

		if target != "" {
			if strings.EqualFold(name, target) {
				return NodeAgentState{
					Running:   isRunning,
					Backend:   BackendDocker,
					Container: name,
					Detail:    state,
				}, true
			}
			continue
		}
		if strings.Contains(strings.ToLower(name), "nodes-agent") || strings.Contains(strings.ToLower(image), "nodes-agent") {
			cand := candidate{name: name, running: isRunning}
			if fallback == nil || (cand.running && !fallback.running) {
				fallback = &cand
			}
		}
	}
	if fallback != nil {
		return NodeAgentState{
			Running:   fallback.running,
			Backend:   BackendDocker,
			Container: fallback.name,
		}, true
	}
	return NodeAgentState{}, false
}

func (c *Controller) inspectSystemdNodeAgent(ctx context.Context) NodeAgentState {
	res, err := c.runWSL(ctx, c.distroArgs(false, "systemctl", "is-active", "nodes-agent.service")...)
	if err != nil {
		return NodeAgentState{Running: false, Backend: BackendSystemd, Detail: err.Error()}
	}
	status := strings.TrimSpace(DecodeWSLOutput(res.Stdout))
	active := res.OK() && status == "active"

	hasDockerUnit := false
	if dres, derr := c.runWSL(ctx, c.distroArgs(false, "systemctl", "is-active", "nodes-agent-docker.service")...); derr == nil {
		dstatus := strings.TrimSpace(DecodeWSLOutput(dres.Stdout))
		if dstatus != "" && dstatus != "not-found" {
			// Check load state only if not active; active/inactive/activating/failed indicates unit exists.
			if dstatus == "active" || dstatus == "activating" || dstatus == "deactivating" || dstatus == "failed" {
				hasDockerUnit = true
			}
		}
	}
	return NodeAgentState{
		Running:       active,
		Backend:       BackendSystemd,
		HasDockerUnit: hasDockerUnit,
		Detail:        status,
	}
}

// Refresh inspects WSL, the node agent, and (when WSL is running) the target
// node's allotments and maintenance state via `qits nodes`. It never wakes a
// stopped WSL distribution.
func (c *Controller) Refresh(ctx context.Context) Snapshot {
	cfg := c.Config.Normalize()
	snap := Snapshot{
		Distro:           cfg.Distro,
		Node:             cfg.Node,
		ActiveAllotments: map[string]int{},
	}
	running, err := c.IsWSLRunning(ctx)
	if err != nil {
		snap.LastError = err.Error()
		snap.DiscoveredServices = sortedServiceNames(cfg.Allotments, nil)
		return snap
	}
	snap.WSLRunning = running
	if !running {
		snap.NodeAgent = NodeAgentState{Running: false, Backend: BackendNone, Detail: "WSL stopped"}
		snap.DiscoveredServices = sortedServiceNames(cfg.Allotments, nil)
		return snap
	}

	snap.NodeAgent = c.InspectNodeAgent(ctx)

	var errs []string
	var nodeShow NodeShow
	if res, err := c.runQits(ctx, "nodes", "show", "--node", cfg.Node, "-o", "json"); err != nil {
		errs = append(errs, err.Error())
	} else if err := json.Unmarshal(res.Stdout, &nodeShow); err != nil {
		errs = append(errs, fmt.Errorf("parse nodes show: %w", err).Error())
	} else {
		snap.NodeReachable = true
		snap.AllotmentsApply = nodeShow.AllotmentsApply
		snap.UsableMemoryMB = nodeShow.UsableMemoryMB
		if nodeShow.Maintenance != nil {
			snap.MaintenanceActive = true
		}
	}

	var entries []AllotmentEntry
	if res, err := c.runQits(ctx, "nodes", "allotments", "list", "--node", cfg.Node, "-o", "json"); err != nil {
		errs = append(errs, err.Error())
	} else if err := json.Unmarshal(res.Stdout, &entries); err != nil {
		errs = append(errs, fmt.Errorf("parse allotments list: %w", err).Error())
	} else {
		for _, entry := range entries {
			if entry.Percent != nil {
				snap.ActiveAllotments[entry.Service] = *entry.Percent
			}
		}
	}

	var maint MaintenanceShow
	if res, err := c.runQits(ctx, "nodes", "maintenance", "show", "--node", cfg.Node, "-o", "json"); err != nil {
		errs = append(errs, err.Error())
	} else if err := json.Unmarshal(res.Stdout, &maint); err != nil {
		errs = append(errs, fmt.Errorf("parse maintenance show: %w", err).Error())
	} else {
		snap.MaintenanceActive = maint.Holds || maint.Maintenance != nil
	}

	snap.QuotasActive = snap.AllotmentsApply && len(snap.ActiveAllotments) > 0
	snap.DiscoveredServices = sortedServiceNames(cfg.Allotments, entries)
	if len(errs) > 0 {
		snap.LastError = strings.Join(errs, "; ")
	}
	return snap
}

func sortedServiceNames(saved map[string]int, entries []AllotmentEntry) []string {
	seen := make(map[string]struct{}, len(saved)+len(entries))
	for svc := range saved {
		if svc != "" {
			seen[svc] = struct{}{}
		}
	}
	for _, e := range entries {
		if e.Service != "" {
			seen[e.Service] = struct{}{}
		}
	}
	names := make([]string, 0, len(seen))
	for svc := range seen {
		names = append(names, svc)
	}
	slices.Sort(names)
	return names
}

// SetQuotasActive toggles node allotments on or off.
//
// Turning ON applies all saved allotments from tray.json and switches
// allotments on (`--state on`).
// Turning OFF clears every active service allotment while keeping
// `allotments switch --state on`, so nodes-control denies new containers to
// services with no allotment while preserving saved percentages in tray.json.
func (c *Controller) SetQuotasActive(ctx context.Context, active bool) error {
	cfg := c.Config.Normalize()
	if active {
		if len(cfg.Allotments) == 0 {
			return errors.New("no saved allotments in tray.json; open Settings to configure service percentages")
		}
		services := slices.Sorted(maps.Keys(cfg.Allotments))
		for _, svc := range services {
			pct := cfg.Allotments[svc]
			if _, err := c.runQits(ctx, "nodes", "allotments", "set", "--node", cfg.Node, "--service", svc, "--percent", strconv.Itoa(pct)); err != nil {
				return err
			}
		}
		_, err := c.runQits(ctx, "nodes", "allotments", "switch", "--node", cfg.Node, "--state", "on")
		return err
	}

	// Turning OFF: discover currently active allotments so we clear all of them,
	// preserving saved percentages in tray.json for later re-enabling.
	toClear := map[string]struct{}{}
	liveSaved := map[string]int{}
	if res, err := c.runQits(ctx, "nodes", "allotments", "list", "--node", cfg.Node, "-o", "json"); err == nil {
		var entries []AllotmentEntry
		if json.Unmarshal(res.Stdout, &entries) == nil {
			for _, e := range entries {
				if e.Percent != nil && e.Service != "" {
					toClear[e.Service] = struct{}{}
					liveSaved[e.Service] = *e.Percent
				}
			}
		}
	}
	if len(cfg.Allotments) == 0 && len(liveSaved) > 0 {
		c.Config.Allotments = liveSaved
		if c.ConfigPath != "" {
			_ = SaveConfig(c.ConfigPath, c.Config)
		}
	}
	if len(toClear) == 0 {
		for svc := range cfg.Allotments {
			toClear[svc] = struct{}{}
		}
	}
	services := slices.Sorted(maps.Keys(toClear))
	for _, svc := range services {
		if _, err := c.runQits(ctx, "nodes", "allotments", "clear", "--node", cfg.Node, "--service", svc); err != nil {
			return err
		}
	}
	_, err := c.runQits(ctx, "nodes", "allotments", "switch", "--node", cfg.Node, "--state", "on")
	return err
}

// SetMaintenance enables or ends manual node maintenance on the configured node.
func (c *Controller) SetMaintenance(ctx context.Context, active bool) error {
	cfg := c.Config.Normalize()
	if active {
		_, err := c.runQits(ctx, "nodes", "maintenance", "start", "--node", cfg.Node, "--reason", maintenanceReason)
		return err
	}
	_, err := c.runQits(ctx, "nodes", "maintenance", "end", "--node", cfg.Node)
	return err
}

// ApplySettings validates and persists next to tray.json, and applies usable
// memory and allotment changes to the configured node via qits.
func (c *Controller) ApplySettings(ctx context.Context, next Config, previousServices []string) error {
	n := next.Normalize()
	if err := n.Validate(); err != nil {
		return err
	}
	if c.ConfigPath != "" {
		if err := SaveConfig(c.ConfigPath, n); err != nil {
			return err
		}
	}
	c.Config = n

	if n.UsableMemoryMB != nil {
		if _, err := c.runQits(ctx, "nodes", "usable-memory", "set", "--node", n.Node, "--memory", strconv.Itoa(*n.UsableMemoryMB)); err != nil {
			return err
		}
	} else {
		if _, err := c.runQits(ctx, "nodes", "usable-memory", "clear", "--node", n.Node); err != nil {
			return err
		}
	}

	// Clear any previously configured service removed from the settings list.
	removed := map[string]struct{}{}
	for _, svc := range previousServices {
		svc = strings.TrimSpace(svc)
		if svc == "" {
			continue
		}
		if _, stillPresent := n.Allotments[svc]; !stillPresent {
			removed[svc] = struct{}{}
		}
	}
	for _, svc := range slices.Sorted(maps.Keys(removed)) {
		if _, err := c.runQits(ctx, "nodes", "allotments", "clear", "--node", n.Node, "--service", svc); err != nil {
			return err
		}
	}

	for _, svc := range slices.Sorted(maps.Keys(n.Allotments)) {
		pct := n.Allotments[svc]
		if _, err := c.runQits(ctx, "nodes", "allotments", "set", "--node", n.Node, "--service", svc, "--percent", strconv.Itoa(pct)); err != nil {
			return err
		}
	}
	if len(n.Allotments) > 0 {
		if _, err := c.runQits(ctx, "nodes", "allotments", "switch", "--node", n.Node, "--state", "on"); err != nil {
			return err
		}
	}
	return nil
}

// StartWSL wakes the configured WSL distribution.
func (c *Controller) StartWSL(ctx context.Context) error {
	res, err := c.runWSL(ctx, c.distroArgs(false, "true")...)
	if err != nil {
		return fmt.Errorf("start WSL: %w", err)
	}
	if !res.OK() {
		return fmt.Errorf("start WSL failed (exit %d): %s", res.ExitCode, strings.TrimSpace(DecodeWSLOutput(res.Stderr)))
	}
	return nil
}

// StopWSL terminates the configured WSL distribution.
func (c *Controller) StopWSL(ctx context.Context) error {
	if c.Config.Distro == "" {
		return c.ShutdownWSL(ctx)
	}
	res, err := c.runWSL(ctx, "--terminate", c.Config.Distro)
	if err != nil {
		return fmt.Errorf("terminate WSL %s: %w", c.Config.Distro, err)
	}
	if !res.OK() {
		return fmt.Errorf("terminate WSL %s failed (exit %d): %s", c.Config.Distro, res.ExitCode, strings.TrimSpace(DecodeWSLOutput(res.Stderr)))
	}
	return nil
}

// ShutdownWSL shuts down all running WSL distributions.
func (c *Controller) ShutdownWSL(ctx context.Context) error {
	res, err := c.runWSL(ctx, "--shutdown")
	if err != nil {
		return fmt.Errorf("shutdown WSL: %w", err)
	}
	if !res.OK() {
		return fmt.Errorf("shutdown WSL failed (exit %d): %s", res.ExitCode, strings.TrimSpace(DecodeWSLOutput(res.Stderr)))
	}
	return nil
}

// StartNodeAgent wakes WSL if stopped and starts the node agent (Docker
// container or systemd unit without sudo prompts).
func (c *Controller) StartNodeAgent(ctx context.Context) error {
	running, err := c.IsWSLRunning(ctx)
	if err != nil {
		return err
	}
	if !running {
		if err := c.StartWSL(ctx); err != nil {
			return err
		}
	}
	state := c.InspectNodeAgent(ctx)
	if state.Backend == BackendDocker && state.Container != "" {
		res, err := c.runWSL(ctx, c.distroArgs(false, "docker", "start", state.Container)...)
		if err != nil {
			return fmt.Errorf("docker start %s: %w", state.Container, err)
		}
		if !res.OK() {
			return fmt.Errorf("docker start %s failed (exit %d): %s", state.Container, res.ExitCode, strings.TrimSpace(DecodeWSLOutput(res.Stderr)))
		}
		return nil
	}
	units := []string{"nodes-agent.service"}
	if state.HasDockerUnit || c.systemdUnitExists(ctx, "nodes-agent-docker.service") {
		units = []string{"nodes-agent-docker.service", "nodes-agent.service"}
	}
	cmd := append([]string{"systemctl", "start"}, units...)
	res, err := c.runWSL(ctx, c.distroArgs(true, cmd...)...)
	if err != nil {
		return fmt.Errorf("systemctl start: %w", err)
	}
	if !res.OK() {
		return fmt.Errorf("systemctl start failed (exit %d): %s", res.ExitCode, strings.TrimSpace(DecodeWSLOutput(res.Stderr)))
	}
	return nil
}

// StopNodeAgent stops the node agent inside WSL. If WSL is already stopped, it
// returns nil without waking WSL.
func (c *Controller) StopNodeAgent(ctx context.Context) error {
	running, err := c.IsWSLRunning(ctx)
	if err != nil {
		return err
	}
	if !running {
		return nil
	}
	state := c.InspectNodeAgent(ctx)
	if state.Backend == BackendDocker && state.Container != "" {
		res, err := c.runWSL(ctx, c.distroArgs(false, "docker", "stop", state.Container)...)
		if err != nil {
			return fmt.Errorf("docker stop %s: %w", state.Container, err)
		}
		if !res.OK() {
			return fmt.Errorf("docker stop %s failed (exit %d): %s", state.Container, res.ExitCode, strings.TrimSpace(DecodeWSLOutput(res.Stderr)))
		}
		return nil
	}
	units := []string{"nodes-agent.service"}
	if state.HasDockerUnit || c.systemdUnitExists(ctx, "nodes-agent-docker.service") {
		units = []string{"nodes-agent.service", "nodes-agent-docker.service"}
	}
	cmd := append([]string{"systemctl", "stop"}, units...)
	res, err := c.runWSL(ctx, c.distroArgs(true, cmd...)...)
	if err != nil {
		return fmt.Errorf("systemctl stop: %w", err)
	}
	if !res.OK() {
		return fmt.Errorf("systemctl stop failed (exit %d): %s", res.ExitCode, strings.TrimSpace(DecodeWSLOutput(res.Stderr)))
	}
	return nil
}

func (c *Controller) systemdUnitExists(ctx context.Context, unit string) bool {
	res, err := c.runWSL(ctx, c.distroArgs(false, "systemctl", "list-unit-files", unit)...)
	if err != nil || !res.OK() {
		return false
	}
	return strings.Contains(DecodeWSLOutput(res.Stdout), unit)
}
