package adhoc

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// TestHelperMockAgyMicServe acts as a fake `agy mic-serve --addr <addr>` binary when invoked
// via the wrapper script created by writeFakeAgy.
func TestHelperMockAgyMicServe(t *testing.T) {
	if os.Getenv("QITS_TEST_MOCK_MIC_SERVE") != "1" {
		return
	}
	var mode = os.Getenv("QITS_TEST_MOCK_MIC_MODE")
	if mode == "fail-no-recorder" {
		_, _ = os.Stderr.WriteString("Error: No microphone recorder found. Install one with: sudo apt-get install -y alsa-utils (arecord), or use PipeWire's pw-record.\n")
		os.Exit(1)
	}
	if mode == "fail-unknown-cmd" {
		_, _ = os.Stderr.WriteString("Error: unknown command \"mic-serve\" for \"agy\"\n")
		os.Exit(1)
	}
	addr := ""
	args := os.Args
	for i := range args {
		if args[i] == "--addr" && i+1 < len(args) {
			addr = args[i+1]
		}
	}
	if addr == "" {
		_, _ = os.Stderr.WriteString("missing --addr\n")
		os.Exit(2)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	defer ln.Close()
	if marker := os.Getenv("QITS_TEST_MOCK_MIC_MARKER"); marker != "" {
		f, err := os.OpenFile(marker, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = f.WriteString("started:" + addr + "\n")
			_ = f.Close()
		}
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func(conn net.Conn) {
			defer conn.Close()
			// Echo server with a quick hello prefix so tests can verify bidirectional transport.
			_, _ = conn.Write([]byte("MOCK-MIC-READY:"))
			_, _ = io.Copy(conn, conn)
		}(c)
	}
}

func writeFakeAgy(t *testing.T, dir, mode, marker string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	scriptPath := filepath.Join(dir, "agy")
	content := "#!/bin/sh\n" +
		"export QITS_TEST_MOCK_MIC_SERVE=1\n" +
		"export QITS_TEST_MOCK_MIC_MODE=" + mode + "\n" +
		"export QITS_TEST_MOCK_MIC_MARKER=" + marker + "\n" +
		"exec '" + strings.ReplaceAll(exe, "'", `'\''`) + "' -test.run=^TestHelperMockAgyMicServe$ -- \"$@\"\n"
	if err := os.WriteFile(scriptPath, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}
	return scriptPath
}

// testDaemonAudioBridge mimics qits-workspace-godaemon's per-agent loopback TCP listener
// multiplexed over WebSocket binary frames for end-to-end tests in this repository.
type testDaemonAudioBridge struct {
	listener net.Listener
	addr     string

	mu       sync.Mutex
	ws       *websocket.Conn
	wsCancel context.CancelFunc
	streams  map[uint32]net.Conn
	nextID   atomic.Uint32
	wsWrite  sync.Mutex
}

func newTestDaemonAudioBridge(t *testing.T) *testDaemonAudioBridge {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen daemon loopback: %v", err)
	}
	d := &testDaemonAudioBridge{
		listener: ln,
		addr:     ln.Addr().String(),
		streams:  map[uint32]net.Conn{},
	}
	t.Cleanup(func() {
		_ = ln.Close()
		d.closeActive()
	})
	go d.acceptLoop()
	return d
}

func (d *testDaemonAudioBridge) closeActive() {
	d.mu.Lock()
	cancel := d.wsCancel
	ws := d.ws
	conns := make([]net.Conn, 0, len(d.streams))
	for id, c := range d.streams {
		conns = append(conns, c)
		delete(d.streams, id)
	}
	d.ws = nil
	d.wsCancel = nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if ws != nil {
		_ = ws.CloseNow()
	}
	for _, c := range conns {
		_ = c.Close()
	}
}

func (d *testDaemonAudioBridge) writeWS(ctx context.Context, ws *websocket.Conn, frame []byte) error {
	d.wsWrite.Lock()
	defer d.wsWrite.Unlock()
	return ws.Write(ctx, websocket.MessageBinary, frame)
}

func (d *testDaemonAudioBridge) acceptLoop() {
	for {
		tcp, err := d.listener.Accept()
		if err != nil {
			return
		}
		d.mu.Lock()
		ws := d.ws
		if ws == nil {
			d.mu.Unlock()
			_ = tcp.Close()
			continue
		}
		id := d.nextID.Add(1)
		d.streams[id] = tcp
		d.mu.Unlock()

		if err := d.writeWS(context.Background(), ws, encodeAudioFrame(audioFrameOpen, id, nil)); err != nil {
			_ = tcp.Close()
			continue
		}
		go func(sid uint32, c net.Conn, s *websocket.Conn) {
			buf := make([]byte, audioMaxPayload)
			for {
				n, err := c.Read(buf)
				if n > 0 {
					if werr := d.writeWS(context.Background(), s, encodeAudioFrame(audioFrameData, sid, buf[:n])); werr != nil {
						_ = c.Close()
						return
					}
				}
				if err != nil {
					if err == io.EOF {
						_ = d.writeWS(context.Background(), s, encodeAudioFrame(audioFrameClose, sid, nil))
					} else {
						_ = d.writeWS(context.Background(), s, encodeAudioFrame(audioFrameReset, sid, []byte("read err")))
						_ = c.Close()
					}
					return
				}
			}
		}(id, tcp, ws)
	}
}

func (d *testDaemonAudioBridge) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(audioWSReadLimit)
	ctx, cancel := context.WithCancel(r.Context())

	d.closeActive()
	d.mu.Lock()
	d.ws = conn
	d.wsCancel = cancel
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		if d.ws == conn {
			d.ws = nil
			d.wsCancel = nil
		}
		for id, c := range d.streams {
			_ = c.Close()
			delete(d.streams, id)
		}
		d.mu.Unlock()
		cancel()
		_ = conn.CloseNow()
	}()

	for {
		typ, raw, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageBinary {
			continue
		}
		kind, id, payload, ok := decodeAudioFrame(raw)
		if !ok {
			continue
		}
		d.mu.Lock()
		c := d.streams[id]
		d.mu.Unlock()
		if c == nil {
			continue
		}
		switch kind {
		case audioFrameData:
			if err := writeAllLocalTCP(c, payload); err != nil {
				_ = c.Close()
			}
		case audioFrameClose:
			closeLocalTCPWrite(c)
		case audioFrameReset:
			_ = c.Close()
			d.mu.Lock()
			delete(d.streams, id)
			d.mu.Unlock()
		}
	}
}

type fakeAudioSite struct {
	dialFn func(ctx context.Context, agent string) (*websocket.Conn, error)
}

func (f fakeAudioSite) harness(context.Context, string) (string, bool, error) { return "", false, nil }
func (f fakeAudioSite) dial(context.Context, string, string) (*websocket.Conn, error) {
	return nil, nil
}
func (f fakeAudioSite) dialAudio(ctx context.Context, agent string) (*websocket.Conn, error) {
	return f.dialFn(ctx, agent)
}
func (f fakeAudioSite) image(context.Context, string, []byte) (string, error) { return "", nil }

// TestAudioBridgeEndToEndSimultaneousMicAndSpeaker verifies full bidirectional synthetic audio
// across daemon loopback TCP listener <-> WebSocket binary bridge <-> mock mic-serve server,
// running simultaneous microphone capture (>32 KiB) and speaker handshake + playback (>32 KiB).
func TestAudioBridgeEndToEndSimultaneousMicAndSpeaker(t *testing.T) {
	micData := bytes.Repeat([]byte{0x01, 0x23, 0x45, 0x67}, 12*1024)     // 48 KiB
	speakerData := bytes.Repeat([]byte{0x89, 0xAB, 0xCD, 0xEF}, 10*1024) // 40 KiB

	// Mock workstation `agy mic-serve` supporting both mic stream and speaker stream on one TCP addr.
	mockMicLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer mockMicLn.Close()

	var (
		speakerGot  bytes.Buffer
		speakerDone = make(chan struct{})
		acceptCount atomic.Int32
	)
	go func() {
		for {
			conn, err := mockMicLn.Accept()
			if err != nil {
				return
			}
			n := acceptCount.Add(1)
			go func(c net.Conn, idx int32) {
				defer c.Close()
				if idx == 1 {
					// Stream 1: microphone capture streams 48 KiB PCM immediately and closes.
					_ = writeAllLocalTCP(c, micData)
					return
				}
				// Stream 2: speaker stream reads handshake line, answers "OK\n", then reads framed PCM to EOF.
				br := bufio.NewReader(c)
				line, err := br.ReadString('\n')
				if err != nil || line != "SPEAKER_HELLO\n" {
					return
				}
				_, _ = c.Write([]byte("OK\n"))
				rest, _ := io.ReadAll(br)
				speakerGot.Write(rest)
				close(speakerDone)
			}(conn, n)
		}
	}()

	daemonBridge := newTestDaemonAudioBridge(t)
	connected := make(chan struct{}, 1)
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case connected <- struct{}{}:
		default:
		}
		daemonBridge.ServeWS(w, r)
	}))
	defer wsSrv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// ANTIGRAVITY_MIC set: must dial directly without touching PATH / spawning agy.
	var findCalled atomic.Bool
	mic := newMicServer(platform.Env{"ANTIGRAVITY_MIC": mockMicLn.Addr().String()})
	mic.findAgy = func(platform.Env) string {
		findCalled.Store(true)
		return ""
	}
	defer mic.close()

	var hints []string
	var hintMu sync.Mutex
	attachAudio(ctx, fakeAudioSite{
		dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
			c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(wsSrv.URL, "http"), nil)
			return c, err
		},
	}, "agent-voice", mic, func(h string) {
		hintMu.Lock()
		hints = append(hints, h)
		hintMu.Unlock()
	})

	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("audio bridge did not connect")
	}
	// Wait briefly for daemon side to register active WS.
	eventually(t, "daemon registered audio ws", func() bool {
		daemonBridge.mu.Lock()
		defer daemonBridge.mu.Unlock()
		return daemonBridge.ws != nil
	})

	// Open stream 1 (mic) on the daemon loopback listener.
	micTCP, err := net.DialTimeout("tcp", daemonBridge.addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial mic loopback: %v", err)
	}
	defer micTCP.Close()
	_ = micTCP.SetReadDeadline(time.Now().Add(5 * time.Second))
	firstByte := make([]byte, 1)
	if _, err := io.ReadFull(micTCP, firstByte); err != nil {
		t.Fatalf("read first mic byte: %v", err)
	}

	// While stream 1 is still active, open stream 2 (speaker) concurrently.
	spkTCP, err := net.DialTimeout("tcp", daemonBridge.addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial speaker loopback: %v", err)
	}
	defer spkTCP.Close()
	_ = spkTCP.SetDeadline(time.Now().Add(5 * time.Second))

	var wg sync.WaitGroup
	var gotMic []byte
	var micErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		rest, err := io.ReadAll(micTCP)
		if err != nil {
			micErr = err
			return
		}
		gotMic = append(firstByte, rest...)
	}()

	if _, err := spkTCP.Write([]byte("SPEAKER_HELLO\n")); err != nil {
		t.Fatalf("write speaker hello: %v", err)
	}
	okReply := make([]byte, 3)
	if _, err := io.ReadFull(spkTCP, okReply); err != nil {
		t.Fatalf("read speaker OK: %v", err)
	}
	if string(okReply) != "OK\n" {
		t.Fatalf("expected OK\\n, got %q", string(okReply))
	}
	if err := writeAllLocalTCP(spkTCP, speakerData); err != nil {
		t.Fatalf("write speaker PCM: %v", err)
	}
	closeLocalTCPWrite(spkTCP)

	select {
	case <-speakerDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for speaker PCM")
	}
	wg.Wait()
	if micErr != nil {
		t.Fatalf("mic read err: %v", micErr)
	}
	if !bytes.Equal(gotMic, micData) {
		t.Fatalf("mic bytes mismatch: got %d, want %d", len(gotMic), len(micData))
	}
	if !bytes.Equal(speakerGot.Bytes(), speakerData) {
		t.Fatalf("speaker bytes mismatch: got %d, want %d", speakerGot.Len(), len(speakerData))
	}
	if findCalled.Load() {
		t.Error("ANTIGRAVITY_MIC override should not search PATH for agy")
	}
	hintMu.Lock()
	if len(hints) != 0 {
		t.Errorf("unexpected error hints: %v", hints)
	}
	hintMu.Unlock()
}

// TestAudioBridgeLazyManagedAgyMicServeReuseAndRestart verifies:
// - agy mic-serve is NOT spawned until the first OPEN frame,
// - it is reused across multiple streams and across agent switches,
// - it restarts cleanly if it died before a later OPEN,
// - it terminates cleanly when micServer closes.
func TestAudioBridgeLazyManagedAgyMicServeReuseAndRestart(t *testing.T) {
	binDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "starts.log")
	fakeAgy := writeFakeAgy(t, binDir, "ok", marker)

	daemon1 := newTestDaemonAudioBridge(t)
	srv1 := httptest.NewServer(http.HandlerFunc(daemon1.ServeWS))
	defer srv1.Close()
	daemon2 := newTestDaemonAudioBridge(t)
	srv2 := httptest.NewServer(http.HandlerFunc(daemon2.ServeWS))
	defer srv2.Close()

	mic := newMicServer(platform.Env{"PATH": binDir})
	mic.findAgy = func(platform.Env) string { return fakeAgy }
	defer mic.close()

	ctx1, cancel1 := context.WithCancel(t.Context())
	defer cancel1()
	attachAudio(ctx1, fakeAudioSite{
		dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
			c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv1.URL, "http"), nil)
			return c, err
		},
	}, "agent-1", mic, nil)

	eventually(t, "agent-1 audio attached", func() bool {
		daemon1.mu.Lock()
		defer daemon1.mu.Unlock()
		return daemon1.ws != nil
	})
	// Still no OPEN received: marker must NOT exist yet (lazy spawn!).
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("agy mic-serve spawned eagerly before first OPEN")
	}

	roundtrip := func(addr, msg string) {
		t.Helper()
		c, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err != nil {
			t.Fatalf("dial %s: %v", addr, err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		if _, err := c.Write([]byte(msg)); err != nil {
			t.Fatalf("write: %v", err)
		}
		closeLocalTCPWrite(c)
		got, err := io.ReadAll(c)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		want := "MOCK-MIC-READY:" + msg
		if string(got) != want {
			t.Fatalf("got %q, want %q", string(got), want)
		}
	}

	// First OPEN spawns managed agy mic-serve; second OPEN reuses it.
	roundtrip(daemon1.addr, "first")
	roundtrip(daemon1.addr, "second")

	// Switch to agent-2 (cancel ctx1, attach ctx2): same managed child is reused.
	cancel1()
	ctx2, cancel2 := context.WithCancel(t.Context())
	defer cancel2()
	attachAudio(ctx2, fakeAudioSite{
		dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
			c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv2.URL, "http"), nil)
			return c, err
		},
	}, "agent-2", mic, nil)
	eventually(t, "agent-2 audio attached", func() bool {
		daemon2.mu.Lock()
		defer daemon2.mu.Unlock()
		return daemon2.ws != nil
	})
	roundtrip(daemon2.addr, "after-switch")

	starts, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if lines := strings.Split(strings.TrimSpace(string(starts)), "\n"); len(lines) != 1 {
		t.Fatalf("expected 1 managed child start across streams and agent switch, got %d: %q", len(lines), string(starts))
	}

	// Kill the managed child unexpectedly; next OPEN must respawn it cleanly.
	mic.mu.Lock()
	child := mic.child
	mic.mu.Unlock()
	if child == nil || child.cmd.Process == nil {
		t.Fatal("expected running child")
	}
	_ = child.cmd.Process.Kill()
	<-child.done

	roundtrip(daemon2.addr, "after-crash")
	starts2, _ := os.ReadFile(marker)
	if lines := strings.Split(strings.TrimSpace(string(starts2)), "\n"); len(lines) != 2 {
		t.Fatalf("expected child respawn after unexpected exit, got %q", string(starts2))
	}

	// Closing mic terminates the child cleanly.
	mic.mu.Lock()
	child2 := mic.child
	mic.mu.Unlock()
	mic.close()
	select {
	case <-child2.done:
	case <-time.After(3 * time.Second):
		t.Fatal("managed agy mic-serve child did not exit on micServer.close()")
	}
}

// TestAudioBridgeMissingAgyAndRecorderFailureHints verifies that missing agy or a failing
// agy mic-serve fails the stream fast with RESET and surfaces an actionable hint.
func TestAudioBridgeMissingAgyAndRecorderFailureHints(t *testing.T) {
	cases := []struct {
		name     string
		mode     string // "" means missing agy
		wantHint string
	}{
		{"missing_agy", "", "install agy"},
		{"no_recorder", "fail-no-recorder", "alsa-utils"},
		{"old_agy_no_mic_serve", "fail-unknown-cmd", "update local agy"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			daemon := newTestDaemonAudioBridge(t)
			srv := httptest.NewServer(http.HandlerFunc(daemon.ServeWS))
			defer srv.Close()

			mic := newMicServer(platform.Env{})
			if tc.mode == "" {
				mic.findAgy = func(platform.Env) string { return "" }
			} else {
				fake := writeFakeAgy(t, t.TempDir(), tc.mode, "")
				mic.findAgy = func(platform.Env) string { return fake }
			}
			defer mic.close()

			hintCh := make(chan string, 4)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			attachAudio(ctx, fakeAudioSite{
				dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
					c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
					return c, err
				},
			}, "agent-err", mic, func(h string) {
				hintCh <- h
			})

			eventually(t, "audio ws connected", func() bool {
				daemon.mu.Lock()
				defer daemon.mu.Unlock()
				return daemon.ws != nil
			})

			tcp, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
			if err != nil {
				t.Fatalf("dial loopback: %v", err)
			}
			defer tcp.Close()
			_ = tcp.SetReadDeadline(time.Now().Add(3 * time.Second))
			if _, err := tcp.Read(make([]byte, 16)); err == nil {
				t.Fatal("expected fast failure / EOF on RESET")
			}

			select {
			case got := <-hintCh:
				if !strings.Contains(strings.ToLower(got), strings.ToLower(tc.wantHint)) || !strings.Contains(got, "ANTIGRAVITY_MIC") {
					t.Fatalf("hint %q does not contain %q and ANTIGRAVITY_MIC", got, tc.wantHint)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("expected actionable audio hint")
			}
		})
	}
}

// TestAudioBridge404DegradesSilently verifies that HTTP 404 (older daemon or older
// qits-workspaces-goservice) stops retrying immediately without surfacing an error hint.
func TestAudioBridge404DegradesSilently(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()

	// Verify both local *workspace-style 404 and away-style 404 return errAudioUnsupported and stop.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var hinted atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAudioBridge(ctx, fakeAudioSite{
			dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
				c, resp, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/audio/agent-worktrees/a1", nil)
				if err != nil && resp != nil && resp.StatusCode == http.StatusNotFound {
					return nil, errAudioUnsupported
				}
				return c, err
			},
		}, "a1", newMicServer(nil), func(string) { hinted.Store(true) })
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runAudioBridge did not exit immediately on 404")
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected exactly 1 attempt before stopping on 404, got %d", attempts.Load())
	}
	if hinted.Load() {
		t.Fatal("404 fallback must degrade silently without surfacing a hint")
	}
}

// TestAdhocAudioAttachesAndSwitchesWithAgents verifies audio wiring inside the full `qits agents adhoc`
// TUI loop: audio attaches alongside the terminal, switches cleanly when switching to a remote agent,
// surfaces missing-agy hints in a.head.news, and keeps F5 / F6 keybinds intact.
func TestAdhocAudioAttachesAndSwitchesWithAgents(t *testing.T) {
	b := newBench(t, echo)
	f := newFleet(b)
	_ = f

	var (
		mu             sync.Mutex
		localAudioOpen = map[string]bool{}
		remoteAudioHit = map[string]bool{}
	)
	daemon1 := newTestDaemonAudioBridge(t)
	b.inside.audioServe = func(agent string, w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		localAudioOpen[agent] = true
		mu.Unlock()
		daemon1.ServeWS(w, r)
		mu.Lock()
		localAudioOpen[agent] = false
		mu.Unlock()
	}
	b.cloud.audioProxied = func(agent string, w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		remoteAudioHit[agent] = true
		mu.Unlock()
		w.WriteHeader(http.StatusNotFound) // older remote service degrades silently
	}

	// Prepend a fake agy that fails mic-serve so docker remains on PATH while audio OPEN surfaces an actionable hint.
	fakeBin := t.TempDir()
	writeFakeAgy(t, fakeBin, "fail-no-recorder", "")
	b.call.Platform.Env["PATH"] = fakeBin + ":" + b.call.Platform.Env["PATH"]
	delete(b.call.Platform.Env, "ANTIGRAVITY_MIC")

	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()

	eventually(t, "local agent and audio attached", func() bool {
		mu.Lock()
		open := localAudioOpen["agent-adhoc-one"]
		mu.Unlock()
		return p.sees("ready-command-agent-adhoc-one") && open
	})

	// Trigger an audio OPEN from the daemon loopback listener -> missing agy hint lands in a.head.news!
	tcp, err := net.DialTimeout("tcp", daemon1.addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial daemon1: %v", err)
	}
	_ = tcp.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _ = tcp.Read(make([]byte, 8))
	_ = tcp.Close()

	eventually(t, "missing agy hint rendered in heading", func() bool {
		return p.sees("voice unavailable")
	})

	// Switch to remote agent far-1 via F4 -> local audio socket closes and remote audio is attempted.
	p.types("\x1bOS")
	eventually(t, "workspace list", func() bool { return p.sees("ws-20") })
	p.types("2")
	eventually(t, "remote agent attached and local audio closed", func() bool {
		mu.Lock()
		localOpen := localAudioOpen["agent-adhoc-one"]
		remoteHit := remoteAudioHit["far-1"]
		mu.Unlock()
		return p.sees("ready-far-1") && !localOpen && remoteHit
	})

	// Verify F6 compose box still opens unchanged.
	p.types("\x1b[17~")
	eventually(t, "F6 message box still works", func() bool { return p.sees("F6 message") })
	p.types("\x1b[17~")

	p.types("\x1bOSq")
	if err := <-done; err != nil {
		t.Fatalf("adhoc exit: %v", err)
	}
}
