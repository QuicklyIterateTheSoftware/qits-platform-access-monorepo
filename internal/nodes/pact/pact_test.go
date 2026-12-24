// Package pact records what `qits nodes invite` asks qits-nodes-control. It is a
// package of its own because it links the native pact library.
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
