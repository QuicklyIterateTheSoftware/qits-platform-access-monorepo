// Package nodes has the command of `qits nodes` that is not generated: it
// prints a secret.
package nodes

import (
	"context"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Commands is `nodes invite`.
var Commands = []handwritten.Command{{NoMCP: "it prints a one-time token", Run: invite, Command: index.Command{
	Command: "nodes invite",
	Summary: "Print the line that joins the machine of a target to the network of the nodes: paste it there.",
	Notes: []string{
		"THE LINE HAS A ONE-TIME TOKEN IN IT AND IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. It works once, for this target. Lost, `qits nodes invite` makes a new one.",
		"On the machine it needs sudo and asks nothing else. At the end it says whether the node works, and whether anything else on the machine changed.",
		"An earlier token of the target stops working. A node that is in the network stays in it until the new token is used: it then gets the new key and keeps its address.",
		"With --outside the line is for a machine that has no way to the private network: it joins at the public address. Machines that matter join at the private one.",
		"HTTP 409: a machine outside cannot join now, because one of the public addresses does not answer. No token was made, and an earlier one still works.",
		"HTTP 404: qits-system has no such target. HTTP 503: the target is not known here yet, and qits-system does not answer.",
	},
	Examples: []string{"qits nodes invite --node buildbox", "qits nodes invite --node buildbox --ttl 15 --memory 256", "qits nodes invite --node buildbox --outside"},
	Method:   "POST", Path: "/nodes/api/join-tokens",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "node", In: "body", Name: "target", Options: []string{"--node"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target the node is, by its name or id."},
		{Key: "ttl", In: "body", Name: "ttlMinutes", Options: []string{"--ttl"}, Type: "integer", Label: "minutes", Minimum: new(5.0), Maximum: new(1440.0), Description: "How many minutes the token works. Default: the service's, 60."},
		{Key: "memory", In: "body", Name: "memoryLimitMb", Options: []string{"--memory"}, Type: "integer", Label: "MB", Minimum: new(64.0), Maximum: new(4096.0), Description: "The memory in MiB that the node's agent may use, from this join on. Default: what the node has, at first 128."},
		{Key: "outside", In: "body", Name: "outside", Options: []string{"--outside"}, Type: "boolean", Description: "The machine has no way to the private network: the line joins at the public address."},
	},
}}}

func invite(ctx context.Context, call *handwritten.Call) error {
	made, err := operation.Ask(ctx, call, platform.Nodes)
	if err != nil {
		return err
	}
	if made.Text("token") == "" { // the answer is not quoted: a token could be in it
		return failure.Failedf("The service made a join token, but its answer carries none.")
	}
	return call.Print(made, func() {
		what, line := "Paste this line on the machine of node", safetext.Line(made.Text("line"))
		if line == "" { // a service from before it had one
			what, line = "Join token for node", made.Text("token")
		}
		call.Println(line)
		call.Warn(what+" %s: shown only this once. It works once, until %s. Lost, `qits nodes invite` makes a new one; `qits nodes revoke-invite` takes it back.",
			safetext.Line(made.Text("node.target")), safetext.Line(made.Text("expiresAt")))
	})
}
