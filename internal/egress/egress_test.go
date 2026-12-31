package egress

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

// start runs the listener on a free port and returns its address.
func start(t *testing.T, door string) (address string, stop func() int, errs *commandtest.Text) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out commandtest.Text
	errs = &commandtest.Text{}
	done := make(chan int, 1)
	go func() {
		done <- commandtest.RunTo(ctx, Commands(), map[string]string{"QITS_TOKEN": "made-up", "QITS_EGRESS_URL": door}, "", &out, errs,
			"egress", "forward", "--listen", "127.0.0.1:0")
	}()
	stop = func() int { cancel(); return <-done }
	t.Cleanup(cancel)
	return until(t, errs, `listening on (\S+),`), stop, errs
}

func until(t *testing.T, text *commandtest.Text, pattern string) string {
	t.Helper()
	for range 5000 {
		if found := regexp.MustCompile(pattern).FindStringSubmatch(text.String()); found != nil {
			return found[len(found)-1]
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no %s in %q", pattern, text.String())
	return ""
}

func dial(t *testing.T, address string) *net.TCPConn {
	t.Helper()
	c, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	return c.(*net.TCPConn)
}

func TestForward(t *testing.T) {
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/egress/api/forward" || r.Header.Get("Authorization") != "Bearer made-up" {
			t.Error(r.URL.Path)
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		remote := websocket.NetConn(r.Context(), socket, websocket.MessageBinary)
		first := make([]byte, 4)
		if _, err := io.ReadFull(remote, first); err != nil {
			return
		}
		switch string(first) {
		case "ends":
			_, _ = remote.Write([]byte("bye"))
			_ = remote.Close()
		case "drop":
		case "text":
			_ = socket.Write(r.Context(), websocket.MessageText, []byte("no bytes"))
			_, _, _ = socket.Read(r.Context())
		default:
			_, _ = remote.Write(first)
			_, _ = io.Copy(remote, remote)
		}
	}))
	defer door.Close()
	address, stop, errs := start(t, door.URL)

	// Two connections at once, more bytes than one message holds.
	one, two := dial(t, address), dial(t, address)
	big := strings.Repeat("0123456789", 100_000)
	go func() { _, _ = io.WriteString(one, big) }()
	_, _ = io.WriteString(two, "hello")
	got := make([]byte, 5)
	if _, err := io.ReadFull(two, got); err != nil || string(got) != "hello" {
		t.Error(string(got), err)
	}
	all := make([]byte, len(big))
	if _, err := io.ReadFull(one, all); err != nil || string(all) != big {
		t.Error("the bytes are not the same", err)
	}
	one.Close()
	for sent, want := range map[string]string{"ends": "bye", "drop": "", "text": ""} {
		c := dial(t, address)
		_, _ = io.WriteString(c, sent)
		if got, err := io.ReadAll(c); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", sent, got, err)
		}
	}
	// Stopping closes what is open.
	if exit := stop(); exit != 0 || !strings.HasSuffix(errs.String(), "qits egress forward: stopped\n") {
		t.Error(exit, errs.String())
	}
	if _, err := two.Read(got); err == nil {
		t.Error("the connection is still open")
	}
}

// A refused connection is closed and named; the listener goes on.
func TestARefusedConnection(t *testing.T) {
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }))
	defer door.Close()
	address, stop, errs := start(t, door.URL)
	for range 2 {
		if got, err := io.ReadAll(dial(t, address)); err != nil || len(got) > 0 {
			t.Error(got, err)
		}
	}
	until(t, errs, `(?s)HTTP 403.*closed the connection from 127.*HTTP 403.*(closed)`)
	if strings.Contains(errs.String(), "made-up") {
		t.Error("the token is printed")
	}
	stop()
}

func TestListen(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	env := map[string]string{"QITS_TOKEN": "made-up", "QITS_EGRESS_URL": "http://127.0.0.1:1"}
	for listen, exit := range map[string]int{"x": 2, ":80": 2, "::1:80": 2, "127.0.0.1:x": 2, "127.0.0.1:65536": 2, "no-such.invalid:1": 2, taken.Addr().String(): 1} {
		if got := commandtest.Run(Commands(), env, "", "egress", "forward", "--listen", listen); got.Exit != exit {
			t.Errorf("%s: %+v", listen, got)
		}
	}
	if got := commandtest.Run(Commands(), map[string]string{"QITS_PLATFORM": "true"}, "", "egress", "forward"); got.Exit != 2 {
		t.Errorf("without a credential: %+v", got)
	}
}

func startWithMedia(t *testing.T, door, mediaListen string) (proxyAddr, mediaAddr string, stop func() int, errs *commandtest.Text) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out commandtest.Text
	errs = &commandtest.Text{}
	done := make(chan int, 1)
	go func() {
		done <- commandtest.RunTo(ctx, Commands(), map[string]string{"QITS_TOKEN": "made-up", "QITS_EGRESS_URL": door}, "", &out, errs,
			"egress", "forward", "--listen", "127.0.0.1:0", "--media-listen", mediaListen)
	}()
	stop = func() int { cancel(); return <-done }
	t.Cleanup(cancel)
	proxyAddr = until(t, errs, `listening on (\S+),`)
	mediaAddr = until(t, errs, `listening for media on (\S+) \(udp\+tcp\),`)
	return proxyAddr, mediaAddr, stop, errs
}

func dialUDP(t *testing.T, address string) *net.UDPConn {
	t.Helper()
	c, err := net.Dial("udp4", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	return c.(*net.UDPConn)
}

func fakeSTUNBindingRequest(ufrag string) []byte {
	attrVal := []byte(ufrag)
	padded := (len(attrVal) + 3) &^ 3
	pkt := make([]byte, 20+4+padded)
	binary.BigEndian.PutUint16(pkt[0:2], 0x0001)                  // Binding Request
	binary.BigEndian.PutUint16(pkt[2:4], uint16(4+padded))        // message length
	binary.BigEndian.PutUint32(pkt[4:8], 0x2112A442)              // RFC 5389 magic cookie
	binary.BigEndian.PutUint16(pkt[20:22], 0x0006)                // USERNAME attribute
	binary.BigEndian.PutUint16(pkt[22:24], uint16(len(attrVal)))  // attribute length
	copy(pkt[24:], attrVal)
	return pkt
}

func TestForwardHelpIncludesMediaListen(t *testing.T) {
	var all []index.Command
	for _, c := range Commands() {
		all = append(all, c.Command)
	}
	tree := command.NewTree(all, nil)
	line, err := tree.Parse([]string{"egress", "forward", "--help"})
	if err != nil {
		t.Fatalf("parse --help: %v", err)
	}
	if !line.Help {
		t.Fatal("expected line.Help to be true")
	}
	var out strings.Builder
	line.Node.Help(&out)
	help := out.String()
	if !strings.Contains(help, "Usage: qits egress forward") {
		t.Errorf("help missing Usage line:\n%s", help)
	}
	if !strings.Contains(help, "--media-listen") {
		t.Errorf("help missing --media-listen:\n%s", help)
	}
}

func TestMediaListenValidation(t *testing.T) {
	takenTCP, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer takenTCP.Close()
	takenUDP, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer takenUDP.Close()

	env := map[string]string{"QITS_TOKEN": "made-up", "QITS_EGRESS_URL": "http://127.0.0.1:1"}
	cases := map[string]int{
		"x":                             2,
		":3129":                         2,
		"127.0.0.1:x":                   2,
		"127.0.0.1:65536":               2,
		"0.0.0.0:3129":                  2,
		"192.0.2.1:3129":                2,
		"[::1]:3129":                    2,
		"::1:3129":                      2,
		"no-such.invalid:3129":          2,
		takenTCP.Addr().String():        1,
		takenUDP.LocalAddr().String():   1,
	}
	for listen, exit := range cases {
		if got := commandtest.Run(Commands(), env, "", "egress", "forward", "--listen", "127.0.0.1:0", "--media-listen", listen); got.Exit != exit {
			t.Errorf("--media-listen %s: want exit %d, got %+v", listen, exit, got)
		}
	}

	// localhost resolves to IPv4 loopback and starts cleanly.
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }))
	defer door.Close()
	_, mediaAddr, stop, _ := startWithMedia(t, door.URL, "localhost:0")
	if !strings.HasPrefix(mediaAddr, "127.") {
		t.Errorf("expected IPv4 loopback media address, got %q", mediaAddr)
	}
	if exit := stop(); exit != 0 {
		t.Errorf("localhost stop exit=%d", exit)
	}
}

func TestMediaForwardUDPMuxAndTCP(t *testing.T) {
	var udpSockets atomic.Int32
	var tcpSockets atomic.Int32
	var proxySockets atomic.Int32

	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer made-up" {
			t.Errorf("missing or wrong bearer on %s", r.URL.String())
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()

		switch {
		case r.URL.Path == "/egress/api/forward":
			proxySockets.Add(1)
			remote := websocket.NetConn(r.Context(), socket, websocket.MessageBinary)
			_, _ = io.Copy(remote, remote)

		case r.URL.Path == "/egress/api/voice-media" && r.URL.Query().Get("proto") == "udp":
			id := udpSockets.Add(1)
			for {
				typ, data, err := socket.Read(r.Context())
				if err != nil {
					return
				}
				if typ != websocket.MessageBinary {
					t.Errorf("udp expected binary WS frame, got %v", typ)
					return
				}
				if bytes.Equal(data, []byte("close-me")) {
					_ = socket.Close(websocket.StatusPolicyViolation, "session ended")
					return
				}
				// Tag response with server-side socket ID so client verifies 1-to-1 flow multiplexing.
				reply := append([]byte{byte(id)}, data...)
				if err := socket.Write(r.Context(), websocket.MessageBinary, reply); err != nil {
					return
				}
			}

		case r.URL.Path == "/egress/api/voice-media" && r.URL.Query().Get("proto") == "tcp":
			tcpSockets.Add(1)
			remote := websocket.NetConn(r.Context(), socket, websocket.MessageBinary)
			_, _ = io.Copy(remote, remote)

		default:
			t.Errorf("unexpected WS path/query: %s", r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer door.Close()

	proxyAddr, mediaAddr, stop, errs := startWithMedia(t, door.URL, "127.0.0.1:0")

	// Primary HTTP proxy forwarder still works alongside media forwarding.
	proxyConn := dial(t, proxyAddr)
	if _, err := io.WriteString(proxyConn, "ping"); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(proxyConn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("proxy echo: %q %v", buf, err)
	}
	proxyConn.Close()

	// Two concurrent UDP peers get two distinct WS flows preserving datagram boundaries.
	udp1 := dialUDP(t, mediaAddr)
	udp2 := dialUDP(t, mediaAddr)

	stun1 := fakeSTUNBindingRequest("rem1:loc1")
	stun2 := fakeSTUNBindingRequest("rem2:loc2")
	if _, err := udp1.Write(stun1); err != nil {
		t.Fatal(err)
	}
	if _, err := udp2.Write(stun2); err != nil {
		t.Fatal(err)
	}

	readUDP := func(c *net.UDPConn) []byte {
		b := make([]byte, 2048)
		n, err := c.Read(b)
		if err != nil {
			t.Fatalf("udp read: %v", err)
		}
		return b[:n]
	}

	r1 := readUDP(udp1)
	r2 := readUDP(udp2)
	if !bytes.Equal(r1[1:], stun1) {
		t.Fatalf("udp1 payload mismatch")
	}
	if !bytes.Equal(r2[1:], stun2) {
		t.Fatalf("udp2 payload mismatch")
	}
	if r1[0] == r2[0] {
		t.Fatalf("expected distinct WS flows for distinct UDP peers, both got socket id %d", r1[0])
	}

	// Second datagram on udp1 reuses the same WS flow (same socket ID) and preserves datagram boundaries.
	if _, err := udp1.Write([]byte("dtls-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := udp1.Write([]byte("srtp-2")); err != nil {
		t.Fatal(err)
	}
	d1 := readUDP(udp1)
	d2 := readUDP(udp1)
	if d1[0] != r1[0] || string(d1[1:]) != "dtls-1" {
		t.Fatalf("udp1 follow-up 1: id=%d payload=%q (want id=%d)", d1[0], d1[1:], r1[0])
	}
	if d2[0] != r1[0] || string(d2[1:]) != "srtp-2" {
		t.Fatalf("udp1 follow-up 2: id=%d payload=%q (want id=%d)", d2[0], d2[1:], r1[0])
	}

	// Server-side WS close tears down udp1's flow; a later datagram opens a fresh WS.
	if _, err := udp1.Write([]byte("close-me")); err != nil {
		t.Fatal(err)
	}
	// Retry briefly until the closed flow is cleaned up and a fresh socket ID answers.
	deadline := time.Now().Add(3 * time.Second)
	var reopened byte
	for time.Now().Before(deadline) {
		_ = udp1.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		_, _ = udp1.Write([]byte("fresh"))
		b := make([]byte, 256)
		n, err := udp1.Read(b)
		if err == nil && n > 1 && string(b[1:n]) == "fresh" && b[0] != r1[0] {
			reopened = b[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if reopened == 0 {
		t.Fatal("udp1 flow did not reopen on a fresh WebSocket after server close")
	}

	// TCP media forwarding on the same loopback address carries RFC 4571 framed STUN + payload.
	tcpConn := dial(t, mediaAddr)
	var framed bytes.Buffer
	_ = binary.Write(&framed, binary.BigEndian, uint16(len(stun1)))
	framed.Write(stun1)
	framed.WriteString("media-tcp-payload")
	if _, err := tcpConn.Write(framed.Bytes()); err != nil {
		t.Fatal(err)
	}
	gotTCP := make([]byte, framed.Len())
	if _, err := io.ReadFull(tcpConn, gotTCP); err != nil || !bytes.Equal(gotTCP, framed.Bytes()) {
		t.Fatalf("tcp media echo mismatch: err=%v", err)
	}

	// Stopping closes listeners and active media sockets cleanly.
	if exit := stop(); exit != 0 || !strings.HasSuffix(errs.String(), "qits egress forward: stopped\n") {
		t.Fatalf("stop: exit=%d errs=%q", exit, errs.String())
	}
	if _, err := tcpConn.Read(buf); err == nil {
		t.Error("media TCP connection is still open after stop")
	}
	if proxySockets.Load() < 1 || udpSockets.Load() < 3 || tcpSockets.Load() != 1 {
		t.Errorf("unexpected socket counts: proxy=%d udp=%d tcp=%d", proxySockets.Load(), udpSockets.Load(), tcpSockets.Load())
	}
}

func TestMediaForwardRefused(t *testing.T) {
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer door.Close()
	_, mediaAddr, stop, errs := startWithMedia(t, door.URL, "127.0.0.1:0")

	// Refused TCP media connection closes cleanly and logs HTTP 403.
	if got, err := io.ReadAll(dial(t, mediaAddr)); err != nil || len(got) > 0 {
		t.Errorf("refused media tcp: %q %v", got, err)
	}
	until(t, errs, `HTTP 403.*closed media tcp connection from 127\.`)

	// Refused UDP media flow logs HTTP 403 without leaking the token.
	udp := dialUDP(t, mediaAddr)
	if _, err := udp.Write(fakeSTUNBindingRequest("a:b")); err != nil {
		t.Fatal(err)
	}
	until(t, errs, `HTTP 403.*closed media udp flow from 127\.`)
	if strings.Contains(errs.String(), "made-up") {
		t.Error("the token was printed")
	}
	if exit := stop(); exit != 0 {
		t.Errorf("stop exit=%d", exit)
	}
}

func TestMediaUDPIdleCleanupAndFlowCap(t *testing.T) {
	var opened atomic.Int32
	var closed atomic.Int32
	var sendKeepalive atomic.Bool

	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/egress/api/voice-media" || r.URL.Query().Get("proto") != "udp" || r.Header.Get("Authorization") != "Bearer made-up" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		opened.Add(1)
		defer func() {
			socket.CloseNow()
			closed.Add(1)
		}()

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		if sendKeepalive.Load() {
			go func() {
				ticker := time.NewTicker(30 * time.Millisecond)
				defer ticker.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
						if err := socket.Write(ctx, websocket.MessageBinary, []byte("ka")); err != nil {
							return
						}
					}
				}
			}()
		}
		for {
			typ, data, err := socket.Read(ctx)
			if err != nil {
				return
			}
			if err := socket.Write(ctx, typ, data); err != nil {
				return
			}
		}
	}))
	defer door.Close()

	udpConn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udpConn.Close()

	var logMu sync.Mutex
	var logs strings.Builder
	fwd := &udpForwarder{
		platform: &platform.Platform{
			Env: platform.Env{"QITS_TOKEN": "made-up", "QITS_EGRESS_URL": door.URL},
		},
		conn:        udpConn,
		maxFlows:    2,
		idleTimeout: 120 * time.Millisecond,
		say: func(s string) {
			logMu.Lock()
			logs.WriteString(s + "\n")
			logMu.Unlock()
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer context.AfterFunc(ctx, func() { udpConn.Close() })()
	var wg sync.WaitGroup
	wg.Go(func() { fwd.serve(ctx, &wg) })

	addr := udpConn.LocalAddr().String()
	p1 := dialUDP(t, addr)
	p2 := dialUDP(t, addr)
	p3 := dialUDP(t, addr)

	// Open 2 flows (at cap).
	for _, p := range []*net.UDPConn{p1, p2} {
		if _, err := p.Write([]byte("hi")); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 16)
		n, err := p.Read(b)
		if err != nil || string(b[:n]) != "hi" {
			t.Fatalf("echo: %q %v", b[:n], err)
		}
	}
	if got := fwd.activeFlows(); got != 2 {
		t.Fatalf("want 2 active flows, got %d", got)
	}

	// 3rd flow is dropped while at maxFlows=2.
	if _, err := p3.Write([]byte("blocked")); err != nil {
		t.Fatal(err)
	}
	_ = p3.SetReadDeadline(time.Now().Add(60 * time.Millisecond))
	b := make([]byte, 16)
	if n, err := p3.Read(b); err == nil {
		t.Fatalf("expected 3rd flow to be dropped, got %q", b[:n])
	}
	if opened.Load() != 2 {
		t.Fatalf("expected 2 WS dials while capped, got %d", opened.Load())
	}

	// Wait for idle cleanup to reclaim both flows.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fwd.activeFlows() == 0 && closed.Load() == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if fwd.activeFlows() != 0 || closed.Load() != 2 {
		t.Fatalf("idle cleanup did not reclaim flows: active=%d closed=%d", fwd.activeFlows(), closed.Load())
	}

	// Once slots are freed, p3 succeeds; server-only downstream traffic keeps it alive past idleTimeout.
	sendKeepalive.Store(true)
	_ = p3.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := p3.Write([]byte("now-ok")); err != nil {
		t.Fatal(err)
	}
	n, err := p3.Read(b)
	if err != nil || string(b[:n]) != "now-ok" {
		t.Fatalf("p3 after idle cleanup: %q %v", b[:n], err)
	}
	// Drain downstream keepalives across 2x idleTimeout and verify the flow stays open.
	stayUntil := time.Now().Add(260 * time.Millisecond)
	kaCount := 0
	for time.Now().Before(stayUntil) {
		n, err := p3.Read(b)
		if err != nil {
			t.Fatalf("keepalive read failed (flow closed prematurely): %v", err)
		}
		if string(b[:n]) == "ka" {
			kaCount++
		}
	}
	if kaCount < 2 || fwd.activeFlows() != 1 {
		t.Fatalf("expected downstream traffic to keep flow alive: kaCount=%d active=%d", kaCount, fwd.activeFlows())
	}

	cancel()
	wg.Wait()
	if fwd.activeFlows() != 0 {
		t.Fatalf("expected 0 active flows after shutdown, got %d", fwd.activeFlows())
	}
	logMu.Lock()
	gotLogs := logs.String()
	logMu.Unlock()
	if !strings.Contains(gotLogs, "media udp flow limit reached") {
		t.Errorf("expected flow limit log, got %q", gotLogs)
	}
}
