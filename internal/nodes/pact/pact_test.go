// Package pact records what `qits nodes invite`, `qits nodes resources`, `show`, `start` and `schedule add` of `qits nodes maintenance` and, on a
// node, `qits network-access` ask qits-nodes-control. It is a package of its own because it links the native pact library.
package pact

import (
	"context"
	"errors"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-integrations-golib/contracts"

	nodescontrol "qits.wohlben.eu/qits-platform-access-monorepo/internal/contracts/foreign/nodes-control-goservice"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/network"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/nodes"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const consumer = "qits-platform-access-monorepo"

// TestOwnPacts writes the pact with QITS_GOLDEN_UPDATE=true, else it compares it.
func TestOwnPacts(t *testing.T) {
	contracts.MustReadGoldenMasters(t, nodescontrol.FS, "nodes-control-goservice").Pact(t, consumer, nil,
		row("a target that has not joined, asked by an admin", "--ttl", "60", "--memory", "256"),
		row("a target that has not joined, asked by an admin for a machine outside", "--outside"),
		access("nodes, asked by an admin", "listNodes", func(ctx context.Context, p *platform.Platform, _ *network.Node) error {
			_, err := network.NodeHere(ctx, p)
			return err
		}, "[].id", "[].target", "[].address", "[].proxy"),
		access("a shared network that a node uses, asked by an admin", "listShares", func(ctx context.Context, p *platform.Platform, n *network.Node) error {
			_, err := n.Way(ctx, p)
			return err
		}, "shares[].network", "shares[].uses[].node.id", "shares[].uses[].setting", "shares[].uses[].state", "shares[].uses[].problem"),
		access("nodes, asked by an admin", "putProxy", func(ctx context.Context, p *platform.Platform, n *network.Node) error {
			return n.Switch(ctx, p, "on")
		}),
		resources("the resources of nodes, asked by an agent of the platform"),
		maintenance("getNodeMaintenance", "show"),
		maintenance("putNodeMaintenance", "start", "--yes"),
		schedule(),
	).Run(t)
}

func row(state string, options ...string) contracts.GoldenRow {
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits nodes invite"},
		State:          state,
		OperationID:    "createJoinToken",
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes:       []string{"token", "line", "expiresAt", "node.target"},
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			said := commandtest.Run(nodes.Commands, map[string]string{"QITS_TOKEN": token, "QITS_NODES_URL": base}, "",
				append([]string{"nodes", "invite", "--node", recorded.Params["node"]}, options...)...)
			if said.Exit != 0 {
				return errors.New(said.Err)
			}
			return nil
		},
	}
}

// resources consumes what the table shows. The list is kept element by element,
// for its nodes differ: one has no values, one no busyPercent.
func resources(state string) contracts.GoldenRow {
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits nodes resources"},
		State:          state,
		OperationID:    "listNodeResources",
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes: []string{"[].target", "[].state", "[].ageSeconds",
			"[].memory.usedBytes", "[].memory.totalBytes", "[].cpu.busyPercent", "[].cpu.cores",
			"[].load.seconds", "[].load.average.oneMinute", "[].load.average.cpus", "[].load.average.of", "[].load.busy.percent", "[].load.busy.of",
			"[].load.waiting.cpuPercent", "[].load.waiting.ioPercent", "[].load.waiting.allIoPercent", "[].load.waiting.of",
			"[].fileSystems[].mountPoint", "[].fileSystems[].usedBytes", "[].fileSystems[].sizeBytes", "[].fileSystems[].availableBytes",
			"[].unmeasurableMountPoints[]"},
		KeepsElements: []string{"$"},
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			said := commandtest.Run(nodes.Commands, map[string]string{"QITS_TOKEN": token, "QITS_NODES_URL": base}, "", "nodes", "resources")
			if said.Exit != 0 {
				return errors.New(said.Err)
			}
			return nil
		},
	}
}

// maintenance consumes what the table shows.
func maintenance(operation, command string, options ...string) contracts.GoldenRow {
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits nodes maintenance " + command},
		State:          "a node in maintenance, asked by an admin",
		OperationID:    operation,
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes: []string{"node.target", "holds", "maintenance.since", "maintenance.until", "maintenance.reason", "maintenance.containers", "nextStartsAt",
			"window.startsAt", "window.until", "window.reason", "window.containers", "window.setBy", "window.holds",
			"schedules[].id", "stopped[].consumer", "stopped[].reference", "stopped[].memoryMb"},
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			line := []string{"nodes", "maintenance", command, "--node", recorded.Params["node"]}
			if operation == "putNodeMaintenance" {
				line = append(line, "--until", "2h", "--reason", "kernel upgrade", "--containers", "stop")
			}
			said := commandtest.Run(nodes.Commands, map[string]string{"QITS_TOKEN": token, "QITS_NODES_URL": base}, "", append(line, options...)...)
			if said.Exit != 0 {
				return errors.New(said.Err)
			}
			return nil
		},
	}
}

func schedule() contracts.GoldenRow {
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits nodes maintenance schedule add"},
		State:          "a node in maintenance, asked by an admin",
		OperationID:    "addMaintenanceSchedule",
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes:       []string{"id", "days[]", "start", "end", "zone", "containers", "reason", "holds", "nextStartsAt", "createdBy"},
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			said := commandtest.Run(nodes.Commands, map[string]string{"QITS_TOKEN": token, "QITS_NODES_URL": base}, "", "nodes", "maintenance", "schedule", "add",
				"--node", recorded.Params["node"], "--days", "SAT,SUN", "--start", "22:00", "--end", "06:00", "--zone", "Europe/Berlin", "--reason", "backups")
			if said.Exit != 0 {
				return errors.New(said.Err)
			}
			return nil
		},
	}
}

// access is a call of `down`, which is no command by itself: `up` makes the first and the last, too.
func access(state, operation string, ask func(context.Context, *platform.Platform, *network.Node) error, consumes ...string) contracts.GoldenRow {
	var keeps []string
	if operation == "listNodes" { // one that has not joined has no address
		keeps = []string{"$"}
	}
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits network-access down"},
		State:          state,
		OperationID:    operation,
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes:       consumes,
		KeepsElements:  keeps,
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			return ask(ctx, &platform.Platform{Env: platform.Env{"QITS_TOKEN": token, "QITS_NODES_URL": base}}, network.NodeOf(recorded.Params["node"]))
		},
	}
}
