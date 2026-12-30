package nodes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

var addPublicEndpoint = handwritten.Command{
	NoMCP: "it prints a one-time enrollment token",
	Run:   createPublicEndpoint,
	Command: index.Command{
		Command: "nodes public-endpoint add",
		Summary: "Add a public-endpoint node and print the one-line install command to run on that machine.",
		Notes: []string{
			"A public endpoint runs the standalone public ingress without WireGuard, Docker, swarm or a node agent. The platform connects to it on its management port.",
			"THE OUTPUT HAS A ONE-TIME ENROLLMENT TOKEN IN IT AND IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. It works once, until it expires or is pinned.",
			"With --outside=false the public download door is not opened and an SSH fallback for day-0 or disaster recovery is printed instead.",
			"HTTP 409: the name is taken, the gateway limit is reached, or --outside is set when nodes-control has no public address.",
			"HTTP 503: no signed public-ingress release, management CA, or daemon signing keys are available.",
		},
		Examples: []string{
			"qits nodes public-endpoint add --name edge-eu --address 203.0.113.10",
			"qits nodes public-endpoint add --name edge-eu --address 203.0.113.10 --outside=false",
			"qits nodes public-endpoint add --name edge-eu --address 203.0.113.10 --management-port 8443 --ttl 30",
		},
		Method:   "POST",
		Path:     "/nodes/api/public-endpoints",
		Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
		BodyType: "application/json",
		Args: []index.Arg{
			{Key: "name", In: "body", Name: "name", Options: []string{"--name"}, Type: "string", Label: "name", Required: true, Description: "DNS label for the public endpoint (not a UUID)."},
			{Key: "addresses", In: "body", Name: "addresses", Options: []string{"--address"}, Type: "array", Items: "string", Label: "ipv4", Required: true, Description: "One or more public IPv4 addresses (repeat or comma-separate, at most 8)."},
			{Key: "managementPort", In: "body", Name: "managementPort", Options: []string{"--management-port"}, Type: "integer", Label: "port", Minimum: new(1.0), Maximum: new(65535.0), Description: "Port for public-ingress-mgmt/1 mTLS management. Default: 8443."},
			{Key: "ttlMinutes", In: "body", Name: "ttlMinutes", Options: []string{"--ttl"}, Type: "integer", Label: "minutes", Minimum: new(5.0), Maximum: new(1440.0), Description: "How many minutes the enrollment token works. Default: 60."},
			{Key: "outside", In: "body", Name: "outside", Options: []string{"--outside"}, Type: "boolean", Default: true, Description: "Open the public /join door and print a one-line install command. Use --outside=false for the SSH fallback."},
		},
	},
}

func createPublicEndpoint(ctx context.Context, call *handwritten.Call) error {
	made, err := operation.Ask(ctx, call, platform.Nodes)
	if err != nil {
		return err
	}
	if made.Text("enrollToken") == "" { // the answer is not quoted: a token could be in it
		return failure.Failedf("The service created the public endpoint, but its answer carries no enrollment token.")
	}
	return call.Print(made, func() {
		name := safetext.Line(made.Text("node.target"))
		ver := safetext.Line(made.Text("pinnedVersion"))
		until := safetext.Line(made.Text("enrollExpiresAt"))
		if line := safetext.Line(made.Text("line")); line != "" {
			call.Println(line)
			call.Warn("Paste this line on the machine of public endpoint %s (public-ingress %s): shown only this once. It works once, until %s.", name, ver, until)
			return
		}
		if fallback := safetext.Text(made.Text("sshFallback")); fallback != "" {
			call.Println(fallback)
			call.Warn("Run these SSH bootstrap commands from your workstation for public endpoint %s (public-ingress %s): shown only this once. The enrollment token works once, until %s.", name, ver, until)
			return
		}
		call.Println(made.Text("enrollToken"))
		call.Warn("Enrollment token for public endpoint %s (public-ingress %s): shown only this once. It works once, until %s.", name, ver, until)
	})
}

var removeNode = handwritten.Command{
	Run: remove,
	Command: index.Command{
		Command: "nodes remove",
		Summary: "Take a node out of the network at once, or delete a public endpoint from the list.",
		Notes: []string{
			"For an ordinary node: it loses its key, address, allowed ports, memory limit and join token. It stays in the list with its public addresses and its containers: `qits nodes delete` deletes it there. To bring it back, invite it again.",
			"For a public endpoint: it has no WireGuard key or containers, so it is deleted from the list cleanly without requiring --leave-behind.",
		},
		Examples: []string{"qits nodes remove --node buildbox", "qits nodes remove --node edge-eu"},
		Method:   "DELETE",
		Path:     "/nodes/api/nodes/{node}",
		Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
		Args:     []index.Arg{ofNode},
	},
}

func remove(ctx context.Context, call *handwritten.Call) error {
	v, err := operation.Ask(ctx, call, platform.Nodes)
	if err != nil {
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Status != http.StatusConflict || refused.Code != "public-endpoint-unsupported" {
			return err
		}
		deleted, err := answer.Call(ctx, call.Platform, platform.Request{
			App:    platform.Nodes,
			Method: http.MethodDelete,
			Path:   "/nodes/api/nodes/" + url.PathEscape(call.Text("node")) + "/entry",
		}, nil)
		if err != nil {
			return err
		}
		return call.Print(deleted, func() {
			showFields(call, deleted, []string{"target", "id", "volumes", "containers"})
		})
	}
	return call.Print(v, func() {
		showFields(call, v, []string{
			"target", "name", "nameProblem", "address", "joinedAt", "lastContactAt",
			"publicAddresses", "allowedPorts", "memoryLimitMb", "usableMemoryMb",
			"allotmentsApply", "maintenance.since", "maintenance.until",
			"health.reason", "report.agentVersion", "joinTokenExpiresAt", "id",
		})
	})
}

func showFields(call *handwritten.Call, v *answer.Value, columns []string) {
	longest := 0
	for _, c := range columns {
		longest = max(longest, len(c))
	}
	for _, c := range columns {
		call.Printf("%-*s  %s\n", longest, c, fieldCell(v.At(c)))
	}
}

func fieldCell(v *answer.Value) string {
	if v == nil || v.Null() {
		return "-"
	}
	if list := v.Elements(); list != nil {
		if len(list) == 0 {
			return "-"
		}
		if list[0].Object() || list[0].Elements() != nil {
			return fmt.Sprint(len(list))
		}
		var parts []string
		for _, item := range list {
			parts = append(parts, fieldCell(item))
		}
		return strings.Join(parts, ", ")
	}
	return operation.Cell(v)
}
