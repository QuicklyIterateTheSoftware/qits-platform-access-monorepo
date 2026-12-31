package egress

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	voiceMediaUDPPath       = "/egress/api/voice-media?proto=udp"
	voiceMediaTCPPath       = "/egress/api/voice-media?proto=tcp"
	maxMediaDatagram        = 64 * 1024
	defaultMediaMaxUDPFlows = 16
	defaultMediaUDPIdle     = 60 * time.Second
	mediaUDPQueueDepth      = 64
)

// mediaListenAddress validates --media-listen: empty disables media forwarding;
// otherwise it must be an IPv4 loopback host:port (such as 127.0.0.1:3129).
func mediaListenAddress(text string) (string, error) {
	if text == "" {
		return "", nil
	}
	host, port, err := net.SplitHostPort(text)
	if n, wrong := strconv.ParseUint(port, 10, 16); err != nil || wrong != nil || host == "" || n > 65535 {
		return "", failure.Usagef("--media-listen takes loopback host:port, such as 127.0.0.1:3129, not '%s'.", text)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if !addr.IsLoopback() || !addr.Is4() {
			return "", failure.Usagef("--media-listen must be an IPv4 loopback address, such as 127.0.0.1:3129, not '%s'.", text)
		}
		return net.JoinHostPort(addr.String(), port), nil
	}
	hosts, err := net.LookupHost(host)
	if err != nil {
		return "", failure.Usagef("--media-listen names a host that does not resolve: '%s'.", host)
	}
	var v4 netip.Addr
	for _, h := range hosts {
		addr, err := netip.ParseAddr(h)
		if err != nil || !addr.IsLoopback() {
			return "", failure.Usagef("--media-listen must be a loopback address, such as 127.0.0.1:3129, not '%s'.", text)
		}
		if addr.Is4() && !v4.IsValid() {
			v4 = addr
		}
	}
	if !v4.IsValid() {
		return "", failure.Usagef("--media-listen must resolve to an IPv4 loopback address, such as 127.0.0.1:3129, not '%s'.", text)
	}
	return net.JoinHostPort(v4.String(), port), nil
}

// bindMedia opens UDP and TCP listeners on the same IPv4 loopback address.
// When port 0 is requested, both listeners share the allocated ephemeral port.
func bindMedia(address string) (net.PacketConn, net.Listener, error) {
	_, port, _ := net.SplitHostPort(address)
	attempts := 1
	if port == "0" {
		attempts = 8
	}
	var lastErr error
	for range attempts {
		udpConn, err := net.ListenPacket("udp4", address)
		if err != nil {
			return nil, nil, err
		}
		tcpListener, err := net.Listen("tcp4", udpConn.LocalAddr().String())
		if err == nil {
			return udpConn, tcpListener, nil
		}
		udpConn.Close()
		lastErr = err
	}
	return nil, nil, lastErr
}

// serveMediaTCP accepts local TCP WebRTC media connections and splices each
// onto /egress/api/voice-media?proto=tcp.
func serveMediaTCP(ctx context.Context, p *platform.Platform, listener net.Listener, open *sync.WaitGroup, say func(string)) {
	for {
		client, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
			return
		}
		if err != nil { // too many open files: this one is lost, the listener is not
			say("cannot accept a media tcp connection: " + err.Error())
			time.Sleep(100 * time.Millisecond)
			continue
		}
		open.Go(func() {
			if err := carryPath(ctx, p, client, voiceMediaTCPPath); err != nil {
				message := strings.ReplaceAll(err.Error(), "\n", " ")
				say(safetext.Line(message) + "; closed media tcp connection from " + client.RemoteAddr().String())
			}
		})
	}
}

// udpForwarder multiplexes loopback UDP source addresses onto individual
// /egress/api/voice-media?proto=udp WebSockets, preserving datagram boundaries.
type udpForwarder struct {
	platform    *platform.Platform
	conn        net.PacketConn
	say         func(string)
	maxFlows    int
	idleTimeout time.Duration

	mu              sync.Mutex
	flows           map[string]*udpFlow
	lastLimitNotice time.Time
}

type udpFlow struct {
	key          string
	peer         net.Addr
	ctx          context.Context
	cancel       context.CancelFunc
	send         chan []byte
	lastActivity atomic.Int64
}

func (f *udpForwarder) serve(ctx context.Context, open *sync.WaitGroup) {
	if f.maxFlows <= 0 {
		f.maxFlows = defaultMediaMaxUDPFlows
	}
	if f.idleTimeout <= 0 {
		f.idleTimeout = defaultMediaUDPIdle
	}
	f.mu.Lock()
	if f.flows == nil {
		f.flows = make(map[string]*udpFlow)
	}
	f.mu.Unlock()

	buf := make([]byte, maxMediaDatagram)
	for {
		n, from, err := f.conn.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
			return
		}
		if err != nil {
			f.say("cannot read media udp datagram: " + err.Error())
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if n == 0 {
			continue
		}
		pkt := make([]byte, n)
		copy(pkt, buf[:n])
		f.dispatch(ctx, open, from, pkt)
	}
}

func (f *udpForwarder) dispatch(ctx context.Context, open *sync.WaitGroup, from net.Addr, pkt []byte) {
	key := from.String()
	f.mu.Lock()
	flow, ok := f.flows[key]
	if ok && flow.ctx.Err() != nil {
		delete(f.flows, key)
		ok = false
	}
	if !ok {
		if len(f.flows) >= f.maxFlows {
			now := time.Now()
			shouldLog := now.Sub(f.lastLimitNotice) >= time.Second
			if shouldLog {
				f.lastLimitNotice = now
			}
			f.mu.Unlock()
			if shouldLog {
				f.say("media udp flow limit reached; dropped packet from " + key)
			}
			return
		}
		flowCtx, cancel := context.WithCancel(ctx)
		flow = &udpFlow{
			key:    key,
			peer:   from,
			ctx:    flowCtx,
			cancel: cancel,
			send:   make(chan []byte, mediaUDPQueueDepth),
		}
		flow.lastActivity.Store(time.Now().UnixNano())
		flow.send <- pkt
		f.flows[key] = flow
		f.mu.Unlock()
		open.Go(func() {
			f.runFlow(flow)
		})
		return
	}
	f.mu.Unlock()
	select {
	case flow.send <- pkt:
	default:
	}
}

func (f *udpForwarder) runFlow(flow *udpFlow) {
	defer flow.cancel()
	defer func() {
		f.mu.Lock()
		if f.flows[flow.key] == flow {
			delete(f.flows, flow.key)
		}
		f.mu.Unlock()
	}()

	socket, err := f.platform.Socket(flow.ctx, platform.Request{App: app, Path: voiceMediaUDPPath})
	if err != nil {
		if flow.ctx.Err() == nil {
			message := strings.ReplaceAll(err.Error(), "\n", " ")
			f.say(safetext.Line(message) + "; closed media udp flow from " + flow.key)
		}
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(maxMediaDatagram)

	touch := func() {
		flow.lastActivity.Store(time.Now().UnixNano())
	}

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		defer flow.cancel()
		for {
			typ, data, err := socket.Read(flow.ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageBinary || len(data) == 0 || len(data) > maxMediaDatagram {
				return
			}
			touch()
			if _, err := f.conn.WriteTo(data, flow.peer); err != nil {
				return
			}
		}
	}()

	idle := time.NewTimer(f.idleTimeout)
	defer idle.Stop()
	for {
		select {
		case <-flow.ctx.Done():
			_ = socket.CloseNow()
			<-readDone
			return
		case pkt := <-flow.send:
			touch()
			if err := socket.Write(flow.ctx, websocket.MessageBinary, pkt); err != nil {
				flow.cancel()
				_ = socket.CloseNow()
				<-readDone
				return
			}
		case <-idle.C:
			elapsed := time.Since(time.Unix(0, flow.lastActivity.Load()))
			if elapsed >= f.idleTimeout {
				flow.cancel()
				_ = socket.CloseNow()
				<-readDone
				return
			}
			idle.Reset(f.idleTimeout - elapsed)
		}
	}
}

func (f *udpForwarder) activeFlows() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.flows)
}
