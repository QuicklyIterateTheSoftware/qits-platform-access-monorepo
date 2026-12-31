// Package egress is `qits egress forward`: a local listener whose connections
// go to the egress proxy, each over a WebSocket of its own.
package egress

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/stream"
)

const app = "egress"

// grace is for the last bytes after one side has closed.
const grace = 10 * time.Second

// Commands are all of this package.
func Commands() []handwritten.Command {
	return []handwritten.Command{
		{Command: forwardText, NoMCP: "it listens on your machine until it is stopped", Behaves: handwritten.Streaming, Run: forward},
		{Command: secretsSetText, NoMCP: "it reads a secret interactively and must not receive secrets in MCP tool arguments", Behaves: handwritten.Terminal, Run: setSecret},
	}
}

// listenAddress checks host:port; an IPv6 host stands in brackets.
func listenAddress(text string) (string, error) {
	host, port, err := net.SplitHostPort(text)
	if n, wrong := strconv.ParseUint(port, 10, 16); err != nil || wrong != nil || host == "" || n > 65535 {
		return "", failure.Usagef("--listen takes host:port, such as 127.0.0.1:3128, not '%s'.", text)
	}
	if _, err := net.LookupHost(host); err != nil {
		return "", failure.Usagef("--listen names a host that does not resolve: '%s'.", host)
	}
	return text, nil
}

func forward(ctx context.Context, call *handwritten.Call) error {
	address, err := listenAddress(call.Text("listen"))
	if err != nil {
		return err
	}
	mediaAddress, err := mediaListenAddress(call.Text("media-listen"))
	if err != nil {
		return err
	}
	// Without a credential it fails at once, not on the first connection.
	if err := call.Platform.Ready(ctx, app); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return failure.Failedf("Cannot listen on %s: %v", address, err)
	}
	var mediaUDP net.PacketConn
	var mediaTCP net.Listener
	if mediaAddress != "" {
		mediaUDP, mediaTCP, err = bindMedia(mediaAddress)
		if err != nil {
			listener.Close()
			return failure.Failedf("Cannot listen for media on %s: %v", mediaAddress, err)
		}
	}
	ctx, stop := stream.Stoppable(ctx)
	defer stop()
	defer context.AfterFunc(ctx, func() {
		listener.Close()
		if mediaTCP != nil {
			mediaTCP.Close()
		}
		if mediaUDP != nil {
			mediaUDP.Close()
		}
	})()
	var mu sync.Mutex
	say := func(text string) {
		mu.Lock()
		defer mu.Unlock()
		stream.Note(call, "egress forward", text)
	}
	say("listening on " + listener.Addr().String() + ", forwarding to qits-egress")
	var open sync.WaitGroup
	if mediaTCP != nil && mediaUDP != nil {
		say("listening for media on " + mediaTCP.Addr().String() + " (udp+tcp), forwarding to qits-egress")
		udp := &udpForwarder{
			platform: call.Platform,
			conn:     mediaUDP,
			say:      say,
		}
		open.Go(func() { serveMediaTCP(ctx, call.Platform, mediaTCP, &open, say) })
		open.Go(func() { udp.serve(ctx, &open) })
	}
	for {
		client, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			break
		}
		if err != nil { // too many open files: this one is lost, the listener is not
			say("cannot accept a connection: " + err.Error())
			time.Sleep(100 * time.Millisecond)
			continue
		}
		open.Go(func() {
			if err := carry(ctx, call.Platform, client); err != nil {
				message := strings.ReplaceAll(err.Error(), "\n", " ")
				say(safetext.Line(message) + "; closed the connection from " + client.RemoteAddr().String())
			}
		})
	}
	open.Wait()
	say("stopped")
	return nil
}

// carry copies both ways until one side ends. Its error is that no WebSocket
// was opened.
func carry(ctx context.Context, p *platform.Platform, client net.Conn) error {
	return carryPath(ctx, p, client, "/egress/api/forward")
}

// carryPath splices a local TCP connection onto a binary WebSocket at path.
func carryPath(ctx context.Context, p *platform.Platform, client net.Conn, path string) error {
	defer client.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	socket, err := p.Socket(ctx, platform.Request{App: app, Path: path})
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer socket.CloseNow()
	defer context.AfterFunc(ctx, func() { client.Close() })()
	socket.SetReadLimit(-1)
	// Only binary messages are bytes of the connection; a text ends it.
	remote := websocket.NetConn(ctx, socket, websocket.MessageBinary)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(client, remote)
		client.Close() // ends the copy below
	}()
	_, _ = io.Copy(remote, client)
	timer := time.AfterFunc(grace, cancel)
	_ = socket.Close(websocket.StatusNormalClosure, "")
	timer.Stop()
	_ = socket.CloseNow()
	cancel()
	<-done
	return nil
}
