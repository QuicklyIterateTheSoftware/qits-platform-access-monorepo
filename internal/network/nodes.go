package network

import (
	"context"
	"net"
	"net/http"
	"slices"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// What this package asks qits-nodes-control. internal/nodes/pact records it.

// Node is this computer in the network of the nodes.
type Node struct {
	id, name string
	proxy    bool // is switched on
}

// NodeHere finds the one that has an address of this machine; nil is none.
func NodeHere(ctx context.Context, p *platform.Platform) (*Node, error) {
	here, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	all, err := answer.Get(ctx, p, platform.Nodes, "/nodes/api/nodes")
	if err != nil {
		return nil, err
	}
	for _, one := range all.Elements() {
		at := net.ParseIP(one.Text("address"))
		if at != nil && slices.ContainsFunc(here, func(a net.Addr) bool { in, ok := a.(*net.IPNet); return ok && in.IP.Equal(at) }) {
			return &Node{one.Text("id"), safetext.Line(one.Text("target")), one.True("proxy")}, nil
		}
	}
	return nil, nil
}

// Way is "" when the node uses a shared network of the platform and that
// works, else why not.
func (n *Node) Way(ctx context.Context, p *platform.Platform) (why string, err error) {
	all, err := answer.Get(ctx, p, platform.Nodes, "/nodes/api/shares")
	if err != nil {
		return "", err
	}
	why = "it uses no shared network"
	for _, share := range all.Items("shares") {
		for _, use := range share.Items("uses") {
			switch {
			case use.Text("node.id") != n.id:
			case use.Text("setting") != "on" || use.Text("state") != "on":
				why = "its use of " + share.Text("network") + " is not on yet"
			case use.Text("problem") != "":
				why = share.Text("network") + ": " + use.Text("problem")
			default:
				return "", nil
			}
		}
	}
	return safetext.Line(why), nil
}

// Switch turns the proxy of the node "on" or "off".
func (n *Node) Switch(ctx context.Context, p *platform.Platform, to string) error {
	_, err := answer.Call(ctx, p, platform.Request{App: platform.Nodes, Method: http.MethodPut, Path: answer.Path("/nodes/api/nodes/{}/proxy", n.id)}, map[string]string{"state": to})
	return err
}

// NodeOf is one whose id is known.
func NodeOf(id string) *Node { return &Node{id: id} }
