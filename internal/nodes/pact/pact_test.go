// Package pact records what `qits nodes invite`, `qits nodes public-endpoint add`, `qits nodes remove`, `qits nodes resources`, `show`, `start` and `schedule add` of `qits nodes maintenance` ask qits-nodes-control. It is a package of its own because it links the native pact library.
package pact

import (
	"context"
	"errors"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-integrations-golib/contracts"

	nodescontrol "qits.wohlben.eu/qits-platform-access-monorepo/internal/contracts/foreign/nodes-control-goservice"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/nodes"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const consumer = "qits-platform-access-monorepo"

// TestOwnPacts writes the pact with QITS_GOLDEN_UPDATE=true, else it compares it.
func TestOwnPacts(t *testing.T) {
	contracts.MustReadGoldenMasters(t, nodescontrol.FS, "nodes-control-goservice").Pact(t, consumer, nil,
		row("a target that has not joined, asked by an admin", "--ttl", "60", "--memory", "256"),
		row("a target that has not joined, asked by an admin for a machine outside", "--outside"),
		publicEndpointAdd("a signed public-ingress release, asked by an admin"),
		removeNode("nodes, asked by an admin"),
		resources("the resources of nodes, asked by an agent of the platform"),
		maintenance("getNodeMaintenance", "show"),
		maintenance("putNodeMaintenance", "start", "--yes"),
		schedule(),
		backupShow("a Docker node configured as backup host and restore-test node, asked by an admin"),
		backupRole("qits nodes backup host set", "putNodeBackupStore", "a Docker node ready for backup roles, asked by an admin", "host", "set"),
		backupRole("qits nodes backup restore-test set", "putNodeRestoreTest", "a Docker node ready for backup roles, asked by an admin", "restore-test", "set"),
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

func publicEndpointAdd(state string) contracts.GoldenRow {
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits nodes public-endpoint add"},
		State:          state,
		OperationID:    "createPublicEndpoint",
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes:       []string{"enrollToken", "enrollExpiresAt", "pinnedVersion", "line", "node.target"},
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			said := commandtest.Run(nodes.Commands, map[string]string{"QITS_TOKEN": token, "QITS_NODES_URL": base}, "",
				"nodes", "public-endpoint", "add", "--name", "edge-eu", "--address", "203.0.113.10")
			if said.Exit != 0 {
				return errors.New(said.Err)
			}
			return nil
		},
	}
}

func removeNode(state string) contracts.GoldenRow {
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits nodes remove"},
		State:          state,
		OperationID:    "removeNode",
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes:       []string{"target", "name", "nameProblem", "address", "joinedAt", "lastContactAt", "memoryLimitMb", "usableMemoryMb", "allotmentsApply", "joinTokenExpiresAt", "id"},
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			said := commandtest.Run(nodes.Commands, map[string]string{"QITS_TOKEN": token, "QITS_NODES_URL": base}, "",
				"nodes", "remove", "--node", recorded.Params["node"])
			if said.Exit != 0 {
				return errors.New(said.Err)
			}
			return nil
		},
	}
}

func backupShow(state string) contracts.GoldenRow {
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits nodes backup show"},
		State:          state,
		OperationID:    "getBackup",
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes: []string{
			"backupHost.nodeId", "backupHost.target", "backupHost.url", "backupHost.path",
			"backupHost.state", "backupHost.certNotAfter", "backupHost.problem", "backupHost.reportedAt",
			"restoreTestNodes[].nodeId", "restoreTestNodes[].target", "restoreTestNodes[].online", "restoreTestNodes[].dockerReady",
		},
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			said := commandtest.Run(nodes.Commands, map[string]string{"QITS_TOKEN": token, "QITS_NODES_URL": base}, "", "nodes", "backup", "show")
			if said.Exit != 0 {
				return errors.New(said.Err)
			}
			return nil
		},
	}
}

func backupRole(trigger, operation, state, sub, verb string) contracts.GoldenRow {
	return contracts.GoldenRow{
		Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: trigger},
		State:          state,
		OperationID:    operation,
		RequestHeaders: map[string]string{"Authorization": "{authorization}"},
		Consumes:       []string{"id", "kind", "target", "backup.store", "backup.restoreTest"},
		Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
			token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
			said := commandtest.Run(nodes.Commands, map[string]string{"QITS_TOKEN": token, "QITS_NODES_URL": base}, "",
				"nodes", "backup", sub, verb, "--node", recorded.Params["node"])
			if said.Exit != 0 {
				return errors.New(said.Err)
			}
			return nil
		},
	}
}
