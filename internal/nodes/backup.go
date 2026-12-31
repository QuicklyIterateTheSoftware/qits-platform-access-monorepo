package nodes

import (
	"context"
	"net/http"
	"net/url"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

var backupShow = operation.Command(platform.Nodes, index.Command{
	Command: "nodes backup show",
	Summary: "Show the backup store host and the nodes eligible for off-host restore tests.",
	Notes: []string{
		"The backup store host runs the managed :443 mTLS backup store container on an ordinary Docker node, storing snapshots in /srv/qits/orchestrator/backup.",
		"Restore-test nodes are ordinary Docker nodes eligible to run off-host restore tests.",
		"-o json prints the raw service response with backupHost and restoreTestNodes.",
	},
	Examples: []string{
		"qits nodes backup show",
		"qits nodes backup show -o json",
	},
	Method:     "GET",
	Path:       "/nodes/api/backup",
	AnswerType: "application/json",
	Roles:      []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:agent"},
}, nil, showBackup)

var backupHostSet = backupRoleCommand(
	"nodes backup host set",
	"Configure a Docker node as the platform backup store host.",
	"backup-store",
	true,
	[]string{
		"At most one ordinary Docker node may host the managed :443 mTLS backup store. Disable the current backup host first before moving it.",
		"HTTP 409: another node is already the backup host (backup-host-conflict), port 443 is already in use on the node (port-443-in-use), the node lacks Docker (no-docker), or it is a public-endpoint (public-endpoint-unsupported).",
	},
	[]string{
		"qits nodes backup host set --node buildbox",
		"qits nodes backup host set --node buildbox -o json",
	},
)

var backupHostOff = backupRoleCommand(
	"nodes backup host off",
	"Disable a node as the platform backup store host.",
	"backup-store",
	false,
	[]string{
		"Clears the backup store host role on the node without deleting existing files in /srv/qits/orchestrator/backup.",
		"HTTP 409: the node is a public-endpoint (public-endpoint-unsupported).",
	},
	[]string{
		"qits nodes backup host off --node buildbox",
		"qits nodes backup host off --node buildbox -o json",
	},
)

var backupRestoreTestSet = backupRoleCommand(
	"nodes backup restore-test set",
	"Enable a Docker node for off-host restore tests.",
	"restore-test",
	true,
	[]string{
		"Marks an ordinary node with Docker as eligible for off-host restore tests (Swarm is not required).",
		"HTTP 409: the node lacks Docker (no-docker) or is a public-endpoint (public-endpoint-unsupported).",
	},
	[]string{
		"qits nodes backup restore-test set --node buildbox",
		"qits nodes backup restore-test set --node buildbox -o json",
	},
)

var backupRestoreTestOff = backupRoleCommand(
	"nodes backup restore-test off",
	"Disable a node for off-host restore tests.",
	"restore-test",
	false,
	[]string{
		"Removes restore-test eligibility from the node.",
		"HTTP 409: the node is a public-endpoint (public-endpoint-unsupported).",
	},
	[]string{
		"qits nodes backup restore-test off --node buildbox",
		"qits nodes backup restore-test off --node buildbox -o json",
	},
)

func backupRoleCommand(cmd, summary, suffix string, enabled bool, notes, examples []string) handwritten.Command {
	return handwritten.Command{
		Run: setBackupRole(suffix, enabled),
		Command: index.Command{
			Command:    cmd,
			Summary:    summary,
			Notes:      notes,
			Examples:   examples,
			Method:     "PUT",
			Path:       "/nodes/api/nodes/{node}/" + suffix,
			AnswerType: "application/json",
			Roles:      []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
			Args:       []index.Arg{ofNode},
		},
	}
}

func showBackup(call *handwritten.Call, v *answer.Value) {
	host := v.At("backupHost")
	if host == nil || host.Null() {
		call.Println("backupHost  none")
	} else {
		showFields(call, host, []string{"target", "nodeId", "url", "path", "state", "certNotAfter", "problem", "reportedAt"})
	}
	nodes := v.Items("restoreTestNodes")
	call.Println()
	if len(nodes) == 0 {
		call.Println("No restore-test nodes configured.")
		return
	}
	operation.Table(call, nodes,
		operation.Column{Heading: "TARGET", Path: "target"},
		operation.Column{Heading: "ONLINE", Path: "online"},
		operation.Column{Heading: "DOCKER READY", Path: "dockerReady"},
		operation.Column{Heading: "NODE ID", Path: "nodeId"},
	)
}

func setBackupRole(suffix string, enabled bool) func(context.Context, *handwritten.Call) error {
	return func(ctx context.Context, call *handwritten.Call) error {
		node := call.Text("node")
		if node == "" {
			return failure.Usagef("Missing required option: --node")
		}
		v, err := answer.Call(ctx, call.Platform, platform.Request{
			App:    platform.Nodes,
			Method: http.MethodPut,
			Path:   "/nodes/api/nodes/" + url.PathEscape(node) + "/" + suffix,
		}, map[string]any{"enabled": enabled})
		if err != nil {
			return err
		}
		return call.Print(v, func() {
			showFields(call, v, []string{"target", "kind", "backup.store", "backup.restoreTest", "id"})
		})
	}
}
