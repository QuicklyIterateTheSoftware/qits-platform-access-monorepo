package adhoc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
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
	return nil, errors.New("no terminal socket")
}
func (f fakeAudioSite) dialAudio(ctx context.Context, agent string) (*websocket.Conn, error) {
	return f.dialFn(ctx, agent)
}
func (f fakeAudioSite) image(context.Context, string, []byte) (string, error) { return "", nil }
func (f fakeAudioSite) listImages(context.Context, string) ([]agentImageMeta, error) {
	return nil, nil
}
func (f fakeAudioSite) getImage(context.Context, string, string) ([]byte, string, error) {
	return nil, "", nil
}
func (f fakeAudioSite) getPitchImage(context.Context, string, string, int) ([]byte, string, error) {
	return nil, "", nil
}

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
		mode     string // "" means missing agy and no native audio tools
		wantHint string
	}{
		{"no_audio_backend", "", "no microphone backend found"},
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

// --- Native JETSKI-AUDIO/1 protocol & workstation backend tests ---

func encodeMicwireFrame(typ byte, payload []byte) []byte {
	out := make([]byte, 5+len(payload))
	out[0] = typ
	binary.LittleEndian.PutUint32(out[1:5], uint32(len(payload)))
	copy(out[5:], payload)
	return out
}

func decodePowerShellUTF16LE(t *testing.T, encoded string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode EncodedCommand: %v", err)
	}
	if len(raw)%2 != 0 {
		t.Fatalf("UTF-16LE byte length %d is odd", len(raw))
	}
	u16 := make([]uint16, len(raw)/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	return string(utf16.Decode(u16))
}

type mockSpeakerPlayer struct {
	mu          sync.Mutex
	rate        int
	events      []string
	pcm         bytes.Buffer
	clears      int
	closed      bool
	drained     bool
	writeErr    error
	closedCh    chan struct{}
	closeChOnce sync.Once
}

func newMockSpeakerPlayer(rate int) *mockSpeakerPlayer {
	return &mockSpeakerPlayer{
		rate:     rate,
		closedCh: make(chan struct{}),
	}
}

func (p *mockSpeakerPlayer) WritePCM(pcm []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.writeErr != nil {
		return p.writeErr
	}
	p.pcm.Write(pcm)
	p.events = append(p.events, "A")
	return nil
}

func (p *mockSpeakerPlayer) Clear() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clears++
	p.events = append(p.events, "C")
	return nil
}

func (p *mockSpeakerPlayer) Close(drain bool) error {
	p.mu.Lock()
	p.closed = true
	p.drained = drain
	p.mu.Unlock()
	p.closeChOnce.Do(func() { close(p.closedCh) })
	return nil
}

type mockMicCapture struct {
	pr          *io.PipeReader
	pw          *io.PipeWriter
	closed      atomic.Bool
	closedCh    chan struct{}
	closeChOnce sync.Once
}

func newMockMicCapture() *mockMicCapture {
	pr, pw := io.Pipe()
	return &mockMicCapture{
		pr:       pr,
		pw:       pw,
		closedCh: make(chan struct{}),
	}
}

func (m *mockMicCapture) Read(p []byte) (int, error) {
	return m.pr.Read(p)
}

func (m *mockMicCapture) Close() error {
	m.closed.Store(true)
	_ = m.pw.Close()
	_ = m.pr.Close()
	m.closeChOnce.Do(func() { close(m.closedCh) })
	return nil
}

func startNativeAudioTestBridge(t *testing.T, mic *micServer) (*testDaemonAudioBridge, chan string) {
	t.Helper()
	daemon := newTestDaemonAudioBridge(t)
	srv := httptest.NewServer(http.HandlerFunc(daemon.ServeWS))
	t.Cleanup(srv.Close)

	hintCh := make(chan string, 8)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	attachAudio(ctx, fakeAudioSite{
		dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
			c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
			return c, err
		},
	}, "agent-native", mic, func(h string) {
		hintCh <- h
	})

	eventually(t, "native audio ws attached", func() bool {
		daemon.mu.Lock()
		defer daemon.mu.Unlock()
		return daemon.ws != nil
	})
	return daemon, hintCh
}

// TestAudioNativeSpeakerHandshakeAndFraming verifies built-in JETSKI-AUDIO/1 speaker
// handshake, little-endian 5-byte 'A' frames (split and coalesced), 'C' barge-in clear,
// invalid rate/frame rejection, and backend error reporting without agy on PATH.
func TestAudioNativeSpeakerHandshakeAndFraming(t *testing.T) {
	var (
		playerMu sync.Mutex
		players  []*mockSpeakerPlayer
	)
	mic := newMicServer(platform.Env{})
	mic.findAgy = func(platform.Env) string { return "" }
	mic.classifyTimeout = 40 * time.Millisecond
	mic.openSpeakerFn = func(_ context.Context, rate int) (speakerPlayer, string, error) {
		if rate == 48000 {
			return nil, "voice unavailable: speaker device busy", errors.New("device busy")
		}
		p := newMockSpeakerPlayer(rate)
		playerMu.Lock()
		players = append(players, p)
		playerMu.Unlock()
		return p, "", nil
	}
	defer mic.close()

	daemon, hintCh := startNativeAudioTestBridge(t, mic)

	// 1. Valid speaker handshake (split across writes) + coalesced/split 'A' and 'C' frames + clean CLOSE.
	t.Run("valid_handshake_audio_and_barge_in", func(t *testing.T) {
		c, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))

		// Send hello in two chunks to verify line reassembly.
		if _, err := c.Write([]byte("JETSKI-AUDIO/1 ")); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte("speaker rate=24000\n")); err != nil {
			t.Fatal(err)
		}
		br := bufio.NewReader(c)
		reply, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read speaker reply: %v", err)
		}
		if reply != "JETSKI-AUDIO/1 OK\n" {
			t.Fatalf("got reply %q, want %q", reply, "JETSKI-AUDIO/1 OK\n")
		}

		pcm1 := bytes.Repeat([]byte{0x11, 0x22}, 300) // 600 bytes
		pcm2 := bytes.Repeat([]byte{0x33, 0x44}, 400) // 800 bytes
		wire := append(encodeMicwireFrame('A', pcm1), encodeMicwireFrame('C', nil)...)
		wire = append(wire, encodeMicwireFrame('A', pcm2)...)

		// Send split awkwardly across header/payload boundary to test frame reassembly.
		if _, err := c.Write(wire[:3]); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write(wire[3:70]); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write(wire[70:]); err != nil {
			t.Fatal(err)
		}
		closeLocalTCPWrite(c)

		// Wait for clean CLOSE echo (EOF).
		if _, err := io.ReadAll(br); err != nil {
			t.Fatalf("wait EOF: %v", err)
		}

		playerMu.Lock()
		p := players[len(players)-1]
		playerMu.Unlock()
		<-p.closedCh

		p.mu.Lock()
		defer p.mu.Unlock()
		if p.rate != 24000 {
			t.Fatalf("rate = %d, want 24000", p.rate)
		}
		if p.clears != 1 {
			t.Fatalf("clears = %d, want 1", p.clears)
		}
		if strings.Join(p.events, ",") != "A,C,A" {
			t.Fatalf("events = %v, want [A C A]", p.events)
		}
		wantPCM := append(append([]byte(nil), pcm1...), pcm2...)
		if !bytes.Equal(p.pcm.Bytes(), wantPCM) {
			t.Fatalf("pcm mismatch: got %d bytes, want %d bytes", p.pcm.Len(), len(wantPCM))
		}
		if !p.drained {
			t.Fatal("expected drain=true on clean CLOSE")
		}
	})

	// 2. Invalid speaker handshakes (rate out of bounds, malformed) -> JETSKI-AUDIO/1 ERR ...
	for _, tc := range []struct {
		name  string
		hello string
	}{
		{"rate_zero", "JETSKI-AUDIO/1 speaker rate=0\n"},
		{"rate_too_high", "JETSKI-AUDIO/1 speaker rate=384001\n"},
		{"rate_non_numeric", "JETSKI-AUDIO/1 speaker rate=fast\n"},
		{"bad_proto", "WRONG/1 speaker rate=24000\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			if _, err := c.Write([]byte(tc.hello)); err != nil {
				t.Fatal(err)
			}
			reply, err := bufio.NewReader(c).ReadString('\n')
			if err != nil {
				t.Fatalf("read ERR reply: %v", err)
			}
			if !strings.HasPrefix(reply, "JETSKI-AUDIO/1 ERR ") {
				t.Fatalf("got %q, want JETSKI-AUDIO/1 ERR ...", reply)
			}
		})
	}

	// 3. Unknown frame type & oversized payload mid-stream -> JETSKI-AUDIO/1 ERR ...
	t.Run("unknown_frame_type_rejected", func(t *testing.T) {
		c, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		_, _ = c.Write([]byte("JETSKI-AUDIO/1 speaker rate=24000\n"))
		br := bufio.NewReader(c)
		if reply, err := br.ReadString('\n'); err != nil || reply != "JETSKI-AUDIO/1 OK\n" {
			t.Fatalf("handshake failed: %q, %v", reply, err)
		}
		_, _ = c.Write(encodeMicwireFrame('X', []byte("nope")))
		errLine, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("expected ERR reply on unknown frame: %v", err)
		}
		if !strings.Contains(errLine, "JETSKI-AUDIO/1 ERR unknown frame type") {
			t.Fatalf("unexpected errLine: %q", errLine)
		}
	})

	// 4. Speaker backend start error -> JETSKI-AUDIO/1 ERR ... AND hint surfaced in onHint.
	t.Run("speaker_open_error_replies_err_and_hints", func(t *testing.T) {
		c, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		_, _ = c.Write([]byte("JETSKI-AUDIO/1 speaker rate=48000\n"))
		reply, err := bufio.NewReader(c).ReadString('\n')
		if err != nil {
			t.Fatalf("read ERR reply: %v", err)
		}
		if reply != "JETSKI-AUDIO/1 ERR device busy\n" {
			t.Fatalf("got %q, want %q", reply, "JETSKI-AUDIO/1 ERR device busy\n")
		}
		select {
		case h := <-hintCh:
			if !strings.Contains(h, "speaker device busy") {
				t.Fatalf("unexpected hint %q", h)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("expected actionable hint on speaker open failure")
		}
	})
}

// TestAudioNativeMicCaptureAndLateSpeakerHello verifies 0-byte mic classification,
// headerless 16 kHz PCM streaming until CLOSE, and jitter safety when a speaker hello
// arrives slightly after the classification window.
func TestAudioNativeMicCaptureAndLateSpeakerHello(t *testing.T) {
	var (
		micMu     sync.Mutex
		captures  []*mockMicCapture
		blockMic  atomic.Bool
		gotPlayer *mockSpeakerPlayer
	)
	mic := newMicServer(platform.Env{})
	mic.findAgy = func(platform.Env) string { return "" }
	mic.classifyTimeout = 35 * time.Millisecond
	mic.openMicFn = func(ctx context.Context) (micCapture, string, error) {
		c := newMockMicCapture()
		micMu.Lock()
		captures = append(captures, c)
		micMu.Unlock()
		if !blockMic.Load() {
			go func() {
				chunk := bytes.Repeat([]byte{0x5A, 0xA5}, 640) // 1280 B
				for i := 0; i < 4; i++ {
					if _, err := c.pw.Write(chunk); err != nil {
						return
					}
				}
			}()
		}
		return c, "", nil
	}
	mic.openSpeakerFn = func(_ context.Context, rate int) (speakerPlayer, string, error) {
		p := newMockSpeakerPlayer(rate)
		micMu.Lock()
		gotPlayer = p
		micMu.Unlock()
		return p, "", nil
	}
	defer mic.close()

	daemon, _ := startNativeAudioTestBridge(t, mic)

	// 1. Normal mic stream: 0 bytes sent by container -> receives raw PCM until CLOSE.
	t.Run("mic_stream_until_close", func(t *testing.T) {
		c, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))

		wantLen := 4 * 1280
		got := make([]byte, wantLen)
		if _, err := io.ReadFull(c, got); err != nil {
			t.Fatalf("read mic PCM: %v", err)
		}
		want := bytes.Repeat([]byte{0x5A, 0xA5}, wantLen/2)
		if !bytes.Equal(got, want) {
			t.Fatal("mic PCM bytes mismatch")
		}
		closeLocalTCPWrite(c)

		micMu.Lock()
		cap := captures[len(captures)-1]
		micMu.Unlock()
		select {
		case <-cap.closedCh:
		case <-time.After(3 * time.Second):
			t.Fatal("mic capture was not closed after container CLOSE")
		}
	})

	// 2. Late speaker hello arriving after the 35ms classification window switches cleanly to speaker mode.
	t.Run("late_speaker_hello_jitter_safety", func(t *testing.T) {
		blockMic.Store(true)
		c, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))

		// Wait until mic mode has actually started before sending the late speaker hello.
		eventually(t, "mic capture started on delayed stream", func() bool {
			micMu.Lock()
			defer micMu.Unlock()
			return len(captures) >= 2
		})
		lateCap := captures[len(captures)-1]

		if _, err := c.Write([]byte("JETSKI-AUDIO/1 speaker rate=24000\n")); err != nil {
			t.Fatal(err)
		}
		br := bufio.NewReader(c)
		reply, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read speaker OK after late hello: %v", err)
		}
		if reply != "JETSKI-AUDIO/1 OK\n" {
			t.Fatalf("got %q, want JETSKI-AUDIO/1 OK", reply)
		}
		select {
		case <-lateCap.closedCh:
		case <-time.After(2 * time.Second):
			t.Fatal("mic capture should close when stream transitions to speaker")
		}
		_, _ = c.Write(encodeMicwireFrame('A', []byte{1, 2, 3, 4}))
		closeLocalTCPWrite(c)
		_, _ = io.ReadAll(br)

		micMu.Lock()
		p := gotPlayer
		micMu.Unlock()
		<-p.closedCh
		p.mu.Lock()
		defer p.mu.Unlock()
		if !bytes.Equal(p.pcm.Bytes(), []byte{1, 2, 3, 4}) {
			t.Fatalf("late speaker PCM = %x, want 01020304", p.pcm.Bytes())
		}
	})
}

// TestAudioNativeConcurrentMicAndSpeakerWithoutAgy verifies simultaneous bidirectional
// /voice live streams (mic capture + speaker playback with barge-in) handled 100% natively
// inside qits without `agy` installed on PATH.
func TestAudioNativeConcurrentMicAndSpeakerWithoutAgy(t *testing.T) {
	micWant := bytes.Repeat([]byte{0x12, 0x34, 0x56, 0x78}, 12*1024) // 48 KiB
	spkPart1 := bytes.Repeat([]byte{0x9A, 0xBC}, 10*1024)            // 20 KiB
	spkPart2 := bytes.Repeat([]byte{0xDE, 0xF0}, 10*1024)            // 20 KiB

	var (
		playerMu sync.Mutex
		player   *mockSpeakerPlayer
	)
	mic := newMicServer(platform.Env{})
	mic.findAgy = func(platform.Env) string { return "" }
	mic.classifyTimeout = 30 * time.Millisecond
	mic.openMicFn = func(context.Context) (micCapture, string, error) {
		c := newMockMicCapture()
		go func() {
			defer c.pw.Close()
			_, _ = c.pw.Write(micWant)
		}()
		return c, "", nil
	}
	mic.openSpeakerFn = func(_ context.Context, rate int) (speakerPlayer, string, error) {
		p := newMockSpeakerPlayer(rate)
		playerMu.Lock()
		player = p
		playerMu.Unlock()
		return p, "", nil
	}
	defer mic.close()

	daemon, hintCh := startNativeAudioTestBridge(t, mic)

	// Open mic stream (stream 1) and speaker stream (stream 2) simultaneously.
	micTCP, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer micTCP.Close()
	_ = micTCP.SetDeadline(time.Now().Add(5 * time.Second))

	spkTCP, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer spkTCP.Close()
	_ = spkTCP.SetDeadline(time.Now().Add(5 * time.Second))

	var wg sync.WaitGroup
	var gotMic []byte
	var micErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		gotMic, micErr = io.ReadAll(micTCP)
	}()

	// Drive speaker stream while mic stream is actively pumping 48 KiB.
	if _, err := spkTCP.Write([]byte("JETSKI-AUDIO/1 speaker rate=24000\n")); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(spkTCP)
	reply, err := br.ReadString('\n')
	if err != nil || reply != "JETSKI-AUDIO/1 OK\n" {
		t.Fatalf("speaker handshake failed: %q, %v", reply, err)
	}
	if err := writeAllLocalTCP(spkTCP, encodeMicwireFrame('A', spkPart1)); err != nil {
		t.Fatal(err)
	}
	if err := writeAllLocalTCP(spkTCP, encodeMicwireFrame('C', nil)); err != nil {
		t.Fatal(err)
	}
	if err := writeAllLocalTCP(spkTCP, encodeMicwireFrame('A', spkPart2)); err != nil {
		t.Fatal(err)
	}
	closeLocalTCPWrite(spkTCP)
	_, _ = io.ReadAll(br)

	wg.Wait()
	if micErr != nil {
		t.Fatalf("mic read err: %v", micErr)
	}
	if !bytes.Equal(gotMic, micWant) {
		t.Fatalf("mic PCM mismatch: got %d, want %d", len(gotMic), len(micWant))
	}

	playerMu.Lock()
	p := player
	playerMu.Unlock()
	if p == nil {
		t.Fatal("speaker player was never opened")
	}
	<-p.closedCh
	p.mu.Lock()
	defer p.mu.Unlock()
	wantSpk := append(append([]byte(nil), spkPart1...), spkPart2...)
	if !bytes.Equal(p.pcm.Bytes(), wantSpk) || p.clears != 1 {
		t.Fatalf("speaker mismatch: pcm=%d (want %d), clears=%d", p.pcm.Len(), len(wantSpk), p.clears)
	}
	select {
	case h := <-hintCh:
		t.Fatalf("unexpected hint: %q", h)
	default:
	}
}

// TestHelperFakeAudioBackend simulates CLI mic capture and Windows powershell.exe WinMM
// helpers in subprocess tests.
func TestHelperFakeAudioBackend(t *testing.T) {
	role := os.Getenv("QITS_TEST_AUDIO_ROLE")
	if role == "" {
		return
	}
	logFile := os.Getenv("QITS_TEST_AUDIO_LOG")
	logLine := func(line string) {
		if logFile == "" {
			return
		}
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = f.WriteString(line + "\n")
			_ = f.Close()
		}
	}

	switch role {
	case "cli-mic":
		logLine("cli-mic:" + os.Getenv("QITS_TEST_AUDIO_NAME") + ":PULSE=" + os.Getenv("PULSE_SERVER"))
		_, _ = os.Stdout.Write(bytes.Repeat([]byte{0x2A, 0x7F}, 640))
		// Keep open until killed/closed.
		time.Sleep(5 * time.Second)
		os.Exit(0)

	case "winmm-ps":
		// Find -EncodedCommand argument and decode UTF-16LE PowerShell script to distinguish capture vs playback.
		encoded := ""
		for i, a := range os.Args {
			if a == "-EncodedCommand" && i+1 < len(os.Args) {
				encoded = os.Args[i+1]
			}
		}
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(raw)%2 != 0 {
			_, _ = os.Stderr.WriteString("invalid EncodedCommand\n")
			os.Exit(2)
		}
		u16 := make([]uint16, len(raw)/2)
		for i := range u16 {
			u16[i] = binary.LittleEndian.Uint16(raw[i*2:])
		}
		script := string(utf16.Decode(u16))

		if strings.Contains(script, "RunCapture()") {
			logLine("winmm-capture")
			_, _ = os.Stdout.WriteString("READY\n")
			_, _ = os.Stdout.Write(bytes.Repeat([]byte{0x33, 0x55}, 640))
			// Wait for stdin EOF (simulating C# stdin watcher clean shutdown).
			_, _ = io.Copy(io.Discard, os.Stdin)
			logLine("winmm-capture-clean-exit")
			os.Exit(0)
		}
		if strings.Contains(script, "RunPlayback(") {
			logLine("winmm-playback")
			_, _ = os.Stdout.WriteString("READY\n")
			var fh [5]byte
			for {
				if _, err := io.ReadFull(os.Stdin, fh[:]); err != nil {
					break
				}
				typ := fh[0]
				n := binary.LittleEndian.Uint32(fh[1:5])
				payload := make([]byte, n)
				if n > 0 {
					if _, err := io.ReadFull(os.Stdin, payload); err != nil {
						break
					}
				}
				if typ == 'C' {
					logLine("winmm-clear")
				} else if typ == 'A' {
					logLine("winmm-audio")
					if outFile := os.Getenv("QITS_TEST_AUDIO_OUT"); outFile != "" {
						f, err := os.OpenFile(outFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
						if err == nil {
							_, _ = f.Write(payload)
							_ = f.Close()
						}
					}
				}
			}
			os.Exit(0)
		}
		_, _ = os.Stderr.WriteString("unknown powershell script\n")
		os.Exit(2)
	}
}

func writeFakeAudioTool(t *testing.T, dir, name, role, errMsg, logFile, outFile string) string {
	t.Helper()
	quote := func(s string) string {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	scriptPath := filepath.Join(dir, name)
	var content string
	switch role {
	case "fail":
		var b strings.Builder
		b.WriteString("#!/bin/sh\n")
		if logFile != "" {
			b.WriteString("printf 'fail:%s:PULSE=%s\\n' " + quote(name) + " \"${PULSE_SERVER:-}\" >> " + quote(logFile) + "\n")
		}
		b.WriteString("printf '%s\\n' " + quote(errMsg) + " >&2\n")
		b.WriteString("exit 1\n")
		content = b.String()
	case "cli-play":
		catPath, err := exec.LookPath("cat")
		if err != nil {
			t.Fatalf("exec.LookPath(cat): %v", err)
		}
		var b strings.Builder
		b.WriteString("#!/bin/sh\n")
		if logFile != "" {
			b.WriteString("printf 'cli-play-start:%s:PULSE=%s\\n' " + quote(name) + " \"${PULSE_SERVER:-}\" >> " + quote(logFile) + "\n")
		}
		if outFile != "" {
			b.WriteString("exec " + quote(catPath) + " >> " + quote(outFile) + "\n")
		} else {
			b.WriteString("exec " + quote(catPath) + " >/dev/null\n")
		}
		content = b.String()
	default:
		exe, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable: %v", err)
		}
		content = "#!/bin/sh\n" +
			"export QITS_TEST_AUDIO_ROLE=" + quote(role) + "\n" +
			"export QITS_TEST_AUDIO_NAME=" + quote(name) + "\n" +
			"export QITS_TEST_AUDIO_ERR=" + quote(errMsg) + "\n" +
			"export QITS_TEST_AUDIO_LOG=" + quote(logFile) + "\n" +
			"export QITS_TEST_AUDIO_OUT=" + quote(outFile) + "\n" +
			"exec " + quote(exe) + " -test.run=^TestHelperFakeAudioBackend$ -- \"$@\"\n"
	}
	if err := os.WriteFile(scriptPath, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	return scriptPath
}

// TestAudioWorkstationBackendFallbacksAndWSL2 verifies:
// - WSL2 candidate ordering (WSLg PulseAudio auto-env, powershell.exe preferred over arecord/aplay on WSL2),
// - automatic fallthrough when a Linux CLI backend fails immediately at startup,
// - powershell.exe WinMM capture/playback script structure, EncodedCommand size, and barge-in Clear() without restart,
// - CLI speaker player Clear() kills and respawns cleanly on next WritePCM.
func TestAudioWorkstationBackendFallbacksAndWSL2(t *testing.T) {
	// Verify PowerShell WinMM scripts encode cleanly and stay well within Windows 32 KiB CreateProcess limit.
	for _, tc := range []struct {
		name   string
		script string
		want   []string
	}{
		{
			"capture",
			winmmCaptureScript(),
			[]string{"winmm.dll", "waveInOpen", "waveInPrepareHeader", "waveInAddBuffer", "waveInStart", "MakeFormat(16000)", "RunCapture()"},
		},
		{
			"playback",
			winmmPlaybackScript(24000),
			[]string{"winmm.dll", "waveOutOpen", "waveOutPrepareHeader", "waveOutWrite", "waveOutReset", "RunPlayback(24000)"},
		},
	} {
		args := winmmPowerShellArgs(tc.script)
		enc := args[len(args)-1]
		if len(enc) > 28000 {
			t.Fatalf("%s EncodedCommand length %d too close to Windows 32 KiB limit", tc.name, len(enc))
		}
		decoded := decodePowerShellUTF16LE(t, enc)
		for _, sub := range tc.want {
			if !strings.Contains(decoded, sub) {
				t.Errorf("%s decoded script missing %q", tc.name, sub)
			}
		}
	}

	// Candidate ordering checks.
	t.Run("wsl2_prefers_winmm_over_alsa_and_sets_wslg_pulse", func(t *testing.T) {
		have := map[string]bool{"arecord": true, "aplay": true, "powershell.exe": true}
		mic := newMicServer(platform.Env{"WSL_DISTRO_NAME": "Ubuntu"})
		mic.findProgram = func(_ platform.Env, name string) string {
			if have[name] {
				return "/bin/" + name
			}
			return ""
		}
		mic.pathExists = func(p string) bool { return p == wslgPulseSocket }
		mic.isWSL = func(platform.Env) bool { return true }

		envMap, hasPW, hasPulse := mic.prepareAudioEnv()
		if envMap["PULSE_SERVER"] != "unix:"+wslgPulseSocket || !hasPulse || hasPW {
			t.Fatalf("unexpected WSLg env: PULSE_SERVER=%q hasPW=%v hasPulse=%v", envMap["PULSE_SERVER"], hasPW, hasPulse)
		}
		mCands := mic.micCandidates(envMap, hasPW, hasPulse)
		if len(mCands) < 2 || mCands[0].name != "powershell.exe" || mCands[1].name != "arecord" {
			t.Fatalf("WSL2 mic order without parec = %+v, want powershell.exe before arecord", mCands)
		}
		sCands := mic.speakerCandidates(24000, envMap, hasPW, hasPulse)
		if len(sCands) < 2 || sCands[0].name != "powershell.exe" || sCands[1].name != "aplay" {
			t.Fatalf("WSL2 speaker order without paplay = %+v, want powershell.exe before aplay", sCands)
		}

		// When parec/paplay ARE present alongside WSLg PulseServer, prefer them first with powershell.exe fallback second.
		have["parec"] = true
		have["paplay"] = true
		mCands2 := mic.micCandidates(envMap, hasPW, hasPulse)
		if len(mCands2) < 2 || mCands2[0].name != "parec" || mCands2[1].name != "powershell.exe" {
			t.Fatalf("WSL2 mic order with parec = %+v, want parec then powershell.exe", mCands2)
		}
		sCands2 := mic.speakerCandidates(24000, envMap, hasPW, hasPulse)
		if len(sCands2) < 2 || sCands2[0].name != "paplay" || sCands2[1].name != "powershell.exe" {
			t.Fatalf("WSL2 speaker order with paplay = %+v, want paplay then powershell.exe", sCands2)
		}
	})

	// End-to-end WSL2 fallback: parec & paplay fail immediately at startup -> falls through cleanly to powershell.exe WinMM!
	t.Run("wsl2_falls_through_failing_pulse_to_winmm_capture_and_playback", func(t *testing.T) {
		binDir := t.TempDir()
		logFile := filepath.Join(t.TempDir(), "audio.log")
		outFile := filepath.Join(t.TempDir(), "speaker.pcm")

		writeFakeAudioTool(t, binDir, "parec", "fail", "Connection failure: Connection refused", logFile, "")
		writeFakeAudioTool(t, binDir, "paplay", "fail", "Connection failure: Connection refused", logFile, "")
		writeFakeAudioTool(t, binDir, "powershell.exe", "winmm-ps", "", logFile, outFile)

		mic := newMicServer(platform.Env{
			"PATH":            binDir,
			"WSL_DISTRO_NAME": "Ubuntu",
		})
		mic.findAgy = func(platform.Env) string { return "" }
		mic.pathExists = func(p string) bool { return p == wslgPulseSocket }
		mic.isWSL = func(platform.Env) bool { return true }
		mic.classifyTimeout = 35 * time.Millisecond
		mic.micProbeTimeout = 5 * time.Second
		mic.playProbeTimeout = 5 * time.Second
		defer mic.close()

		daemon, hintCh := startNativeAudioTestBridge(t, mic)

		// Mic stream: parec fails -> falls through to powershell.exe WinMM capture!
		micTCP, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_ = micTCP.SetDeadline(time.Now().Add(10 * time.Second))
		gotMic := make([]byte, 1280)
		if _, err := io.ReadFull(micTCP, gotMic); err != nil {
			t.Fatalf("read WinMM mic PCM: %v", err)
		}
		if !bytes.Equal(gotMic, bytes.Repeat([]byte{0x33, 0x55}, 640)) {
			t.Fatal("WinMM mic PCM mismatch")
		}
		_ = micTCP.Close()

		// Speaker stream: paplay fails -> falls through to powershell.exe WinMM playback with in-band 'C' barge-in!
		spkTCP, err := net.DialTimeout("tcp", daemon.addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer spkTCP.Close()
		_ = spkTCP.SetDeadline(time.Now().Add(10 * time.Second))
		_, _ = spkTCP.Write([]byte("JETSKI-AUDIO/1 speaker rate=24000\n"))
		br := bufio.NewReader(spkTCP)
		reply, err := br.ReadString('\n')
		if err != nil || reply != "JETSKI-AUDIO/1 OK\n" {
			t.Fatalf("WinMM speaker handshake failed: %q, %v", reply, err)
		}
		_, _ = spkTCP.Write(encodeMicwireFrame('A', []byte("hello-")))
		_, _ = spkTCP.Write(encodeMicwireFrame('C', nil))
		_, _ = spkTCP.Write(encodeMicwireFrame('A', []byte("world")))
		closeLocalTCPWrite(spkTCP)
		rest, err := io.ReadAll(br)
		if err != nil || len(rest) != 0 {
			t.Fatalf("WinMM speaker stream tail: rest=%q, err=%v", string(rest), err)
		}

		eventually(t, "winmm speaker output flushed", func() bool {
			raw, _ := os.ReadFile(outFile)
			return string(raw) == "hello-world"
		})
		eventually(t, "winmm capture clean exit logged", func() bool {
			raw, _ := os.ReadFile(logFile)
			return strings.Contains(string(raw), "winmm-capture-clean-exit")
		})

		logBytes, _ := os.ReadFile(logFile)
		logStr := string(logBytes)
		if !strings.Contains(logStr, "fail:parec:PULSE=unix:/mnt/wslg/PulseServer") {
			t.Errorf("expected parec attempt with WSLg PULSE_SERVER, got log:\n%s", logStr)
		}
		if !strings.Contains(logStr, "fail:paplay:PULSE=unix:/mnt/wslg/PulseServer") {
			t.Errorf("expected paplay attempt with WSLg PULSE_SERVER, got log:\n%s", logStr)
		}
		if strings.Count(logStr, "winmm-playback") != 1 {
			t.Errorf("expected single powershell.exe process across barge-in Clear(), got log:\n%s", logStr)
		}
		if !strings.Contains(logStr, "winmm-clear") {
			t.Errorf("expected in-band winmm-clear on 'C' frame, got log:\n%s", logStr)
		}
		select {
		case h := <-hintCh:
			t.Fatalf("unexpected hint after successful fallback: %q", h)
		default:
		}
	})

	// CLI speaker player Clear() kills active player and respawns cleanly on next WritePCM.
	t.Run("cli_speaker_clear_respawns_on_next_audio", func(t *testing.T) {
		binDir := t.TempDir()
		logFile := filepath.Join(t.TempDir(), "cli.log")
		outFile := filepath.Join(t.TempDir(), "cli.pcm")
		writeFakeAudioTool(t, binDir, "paplay", "cli-play", "", logFile, outFile)

		mic := newMicServer(platform.Env{"PATH": binDir})
		mic.isWSL = func(platform.Env) bool { return false }
		mic.pathExists = func(string) bool { return false }
		mic.playProbeTimeout = 40 * time.Millisecond
		defer mic.close()

		p, hint, err := mic.openSpeaker(t.Context(), 24000)
		if err != nil {
			t.Fatalf("openSpeaker failed: %v (hint=%q)", err, hint)
		}
		if err := p.WritePCM([]byte("before-barge-in")); err != nil {
			t.Fatalf("WritePCM 1: %v", err)
		}
		eventually(t, "initial paplay started before Clear", func() bool {
			raw, _ := os.ReadFile(logFile)
			return strings.Contains(string(raw), "cli-play-start:paplay")
		})
		if err := p.Clear(); err != nil {
			t.Fatalf("Clear: %v", err)
		}
		if err := p.WritePCM([]byte("after-barge-in")); err != nil {
			t.Fatalf("WritePCM 2: %v", err)
		}
		if err := p.Close(true); err != nil {
			t.Fatalf("Close: %v", err)
		}

		logBytes, _ := os.ReadFile(logFile)
		if strings.Count(string(logBytes), "cli-play-start:paplay") != 2 {
			t.Fatalf("expected 2 paplay spawns (initial + after Clear), got:\n%s", string(logBytes))
		}
		outBytes, _ := os.ReadFile(outFile)
		if !strings.Contains(string(outBytes), "after-barge-in") {
			t.Fatalf("expected post-Clear PCM to be played, got %q", string(outBytes))
		}
	})

	// macOS workstations without sox (rec) fall back to ffmpeg avfoundation for mic capture.
	t.Run("macos_ffmpeg_mic_fallback", func(t *testing.T) {
		binDir := t.TempDir()
		logFile := filepath.Join(t.TempDir(), "ffmpeg.log")
		writeFakeAudioTool(t, binDir, "ffmpeg", "cli-mic", "", logFile, "")

		mic := newMicServer(platform.Env{"PATH": binDir})
		mic.findAgy = func(platform.Env) string { return "" }
		mic.isWSL = func(platform.Env) bool { return false }
		mic.goos = "darwin"
		mic.pathExists = func(string) bool { return false }
		mic.micProbeTimeout = 100 * time.Millisecond
		defer mic.close()

		cap, hint, err := mic.openMic(t.Context())
		if err != nil {
			t.Fatalf("openMic on darwin with ffmpeg failed: %v (hint=%q)", err, hint)
		}
		defer cap.Close()
		buf := make([]byte, 1280)
		if _, err := io.ReadFull(cap, buf); err != nil {
			t.Fatalf("read ffmpeg PCM: %v", err)
		}
		if !bytes.Equal(buf, bytes.Repeat([]byte{0x2A, 0x7F}, 640)) {
			t.Fatal("ffmpeg mic PCM mismatch")
		}
		logBytes, _ := os.ReadFile(logFile)
		if !strings.Contains(string(logBytes), "cli-mic:ffmpeg:") {
			t.Fatalf("expected ffmpeg log line, got:\n%s", string(logBytes))
		}
	})
}

// TestAudioBridgeSupersededStopsAndAbortsActiveStream verifies AC 1 & AC 4:
// closing the audio WebSocket with 1000 "superseded" while a local stream is active
// aborts the active stream, emits the non-alarming reclaim hint, stops runAudioBridge
// immediately with superseded=true, and performs no reconnect dial.
func TestAudioBridgeSupersededStopsAndAbortsActiveStream(t *testing.T) {
	var dials atomic.Int32
	cap := newMockMicCapture()
	micOpened := make(chan struct{}, 1)
	streamActive := make(chan struct{}, 1)

	mic := newMicServer(platform.Env{})
	mic.findAgy = func(platform.Env) string { return "" }
	mic.classifyTimeout = 20 * time.Millisecond
	mic.openMicFn = func(context.Context) (micCapture, string, error) {
		select {
		case micOpened <- struct{}{}:
		default:
		}
		return cap, "", nil
	}
	defer mic.close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dials.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		// Open a stream so the CLI activates local mic capture.
		if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 1, nil)); err != nil {
			return
		}
		// Wait for at least one audio DATA frame proving the stream is active.
		if _, raw, err := conn.Read(r.Context()); err == nil {
			if kind, id, _, ok := decodeAudioFrame(raw); ok && kind == audioFrameData && id == 1 {
				select {
				case streamActive <- struct{}{}:
				default:
				}
			}
		}
		// Supersede the CLI audio bridge just as qits-workspace-godaemon does.
		_ = conn.Close(websocket.StatusNormalClosure, "superseded")
	}))
	defer srv.Close()

	// Feed a chunk of PCM once mic capture opens so the server observes an active stream.
	go func() {
		select {
		case <-micOpened:
			_, _ = cap.pw.Write(bytes.Repeat([]byte{0x42}, audioMicChunkSize))
		case <-t.Context().Done():
		}
	}()

	var (
		hintMu sync.Mutex
		hints  []string
	)
	resultCh := make(chan bool, 1)
	go func() {
		resultCh <- runAudioBridge(t.Context(), fakeAudioSite{
			dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
				c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
				return c, err
			},
		}, "agent-superseded", mic, func(h string) {
			hintMu.Lock()
			hints = append(hints, h)
			hintMu.Unlock()
		})
	}()

	select {
	case <-streamActive:
	case <-time.After(3 * time.Second):
		t.Fatal("active mic stream did not send audio data")
	}

	select {
	case superseded := <-resultCh:
		if !superseded {
			t.Fatal("runAudioBridge returned superseded=false on 1000 superseded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runAudioBridge did not exit immediately on 1000 superseded")
	}

	select {
	case <-cap.closedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("active local mic capture was not aborted on 1000 superseded")
	}

	if got := dials.Load(); got != 1 {
		t.Fatalf("expected exactly 1 dial with no reconnect on superseded, got %d", got)
	}
	hintMu.Lock()
	defer hintMu.Unlock()
	if len(hints) != 1 || hints[0] != audioSupersededHint {
		t.Fatalf("hints = %v, want [%q]", hints, audioSupersededHint)
	}
}

// TestAudioBridgeAgentRemovedStopsSilently verifies AC 2:
// closing the audio WebSocket with 1001 "agent removed" stops runAudioBridge immediately
// with superseded=false, emits no hint, and performs no reconnect dial.
func TestAudioBridgeAgentRemovedStopsSilently(t *testing.T) {
	var dials atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dials.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_ = conn.Close(websocket.StatusGoingAway, "agent removed")
	}))
	defer srv.Close()

	var hinted atomic.Bool
	resultCh := make(chan bool, 1)
	go func() {
		resultCh <- runAudioBridge(t.Context(), fakeAudioSite{
			dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
				c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
				return c, err
			},
		}, "agent-removed", newMicServer(nil), func(string) {
			hinted.Store(true)
		})
	}()

	select {
	case superseded := <-resultCh:
		if superseded {
			t.Fatal("runAudioBridge returned superseded=true on 1001 agent removed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runAudioBridge did not exit immediately on 1001 agent removed")
	}

	if got := dials.Load(); got != 1 {
		t.Fatalf("expected exactly 1 dial with no reconnect on agent removed, got %d", got)
	}
	if hinted.Load() {
		t.Fatal("1001 agent removed must stop silently without emitting a hint")
	}
}

// TestAudioBridgeTransientClosesReconnect verifies AC 3:
// transient WebSocket closes (1001 "request ended", 1001 "write failed", 1001 "ping timeout",
// 1000 "", and abrupt connection drop) continue reconnecting and establish a second session.
func TestAudioBridgeTransientClosesReconnect(t *testing.T) {
	origReconnects := reconnects
	reconnects = []time.Duration{5 * time.Millisecond}
	t.Cleanup(func() { reconnects = origReconnects })

	cases := []struct {
		name  string
		close func(conn *websocket.Conn)
	}{
		{"going_away_request_ended", func(c *websocket.Conn) { _ = c.Close(websocket.StatusGoingAway, "request ended") }},
		{"going_away_write_failed", func(c *websocket.Conn) { _ = c.Close(websocket.StatusGoingAway, "write failed") }},
		{"going_away_ping_timeout", func(c *websocket.Conn) { _ = c.Close(websocket.StatusGoingAway, "ping timeout") }},
		{"normal_closure_empty_reason", func(c *websocket.Conn) { _ = c.Close(websocket.StatusNormalClosure, "") }},
		{"abrupt_drop", func(c *websocket.Conn) { _ = c.CloseNow() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var dials atomic.Int32
			reconnected := make(chan struct{}, 1)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := dials.Add(1)
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()
				if n == 1 {
					tc.close(conn)
					return
				}
				select {
				case reconnected <- struct{}{}:
				default:
				}
				// Hold second session open until client detaches.
				for {
					if _, _, err := conn.Read(r.Context()); err != nil {
						return
					}
				}
			}))
			defer srv.Close()

			var hinted atomic.Bool
			done := make(chan bool, 1)
			go func() {
				done <- runAudioBridge(ctx, fakeAudioSite{
					dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
						c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
						return c, err
					},
				}, "agent-transient", newMicServer(nil), func(string) {
					hinted.Store(true)
				})
			}()

			select {
			case <-reconnected:
			case <-time.After(3 * time.Second):
				t.Fatalf("runAudioBridge did not reconnect after %s (dials=%d)", tc.name, dials.Load())
			}

			cancel()
			select {
			case superseded := <-done:
				if superseded {
					t.Fatal("expected superseded=false after context cancel")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("runAudioBridge did not exit after cancel")
			}
			if hinted.Load() {
				t.Fatal("transient reconnect must not emit a superseded hint")
			}
		})
	}
}

// TestAdhocAudioSupersededHintAndF3Reclaim verifies AC 4, AC 5 & AC 6 in the full TUI loop:
//   - Superseding the active agent's audio socket surfaces the header hint without disrupting the terminal
//     and does not reconnect on its own.
//   - Selecting the active agent in F3 while audio is active is a no-op (no reconnect or terminal restart).
//   - Selecting the active agent in F3 after supersession re-attaches audio without restarting the terminal.
//   - Switching away to another agent and back via F3 also re-attaches audio with a fresh context.
func TestAdhocAudioSupersededHintAndF3Reclaim(t *testing.T) {
	type audioConn struct {
		ws     *websocket.Conn
		done   chan struct{}
		cancel context.CancelFunc
	}
	var (
		mu       sync.Mutex
		dials    = map[string]int{}
		active   = map[string]*audioConn{}
		termRuns = func(b *bench, cmd string) int {
			b.inside.mu.Lock()
			defer b.inside.mu.Unlock()
			n := 0
			for _, d := range b.inside.dials {
				if d == cmd {
					n++
				}
			}
			return n
		}
	)

	b, p, done := two(t, func(b *bench) {
		b.inside.audioServe = func(agent string, w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			cctx, cancel := context.WithCancel(r.Context())
			ac := &audioConn{ws: conn, done: make(chan struct{}), cancel: cancel}
			mu.Lock()
			dials[agent]++
			active[agent] = ac
			mu.Unlock()
			defer func() {
				mu.Lock()
				if active[agent] == ac {
					delete(active, agent)
				}
				mu.Unlock()
				cancel()
				_ = conn.CloseNow()
				close(ac.done)
			}()
			for {
				if _, _, err := conn.Read(cctx); err != nil {
					return
				}
			}
		}
	})

	audioCount := func(agent string) int {
		mu.Lock()
		defer mu.Unlock()
		return dials[agent]
	}
	supersede := func(agent string) {
		t.Helper()
		mu.Lock()
		ac := active[agent]
		mu.Unlock()
		if ac == nil {
			t.Fatalf("no active audio socket for %s", agent)
		}
		_ = ac.ws.Close(websocket.StatusNormalClosure, "superseded")
		select {
		case <-ac.done:
		case <-time.After(3 * time.Second):
			t.Fatalf("superseded audio socket for %s did not close", agent)
		}
	}

	pickF3 := func(slot string) {
		t.Helper()
		p.types("\x1bOR")
		eventually(t, "F3 list opened", func() bool {
			return p.shows("new agent")
		})
		p.types(slot)
	}

	// Wait for agent-two's initial audio bridge.
	eventually(t, "agent-two initial audio attached", func() bool {
		return audioCount("agent-two") == 1
	})
	if got := termRuns(b, "command-agent-two"); got != 1 {
		t.Fatalf("initial terminal dials = %d, want 1", got)
	}

	// Selecting the already-active agent in F3 while audio is active must be a no-op.
	pickF3("2")
	eventually(t, "F3 list closed after selecting active agent", func() bool {
		return !p.shows("new agent")
	})
	if got := audioCount("agent-two"); got != 1 {
		t.Fatalf("selecting active agent while bridge is live triggered extra dial: got %d, want 1", got)
	}
	if got := termRuns(b, "command-agent-two"); got != 1 {
		t.Fatalf("selecting active agent restarted terminal: got %d, want 1", got)
	}

	// Supersede agent-two's audio bridge: hint appears, no reconnect, terminal stays live.
	supersede("agent-two")
	eventually(t, "superseded hint in header", func() bool {
		return p.shows("audio moved to another session")
	})
	// Typing into the terminal still flows through the existing terminal session (undisrupted).
	p.types("still-alive")
	eventually(t, "terminal stayed alive after supersession", func() bool {
		return strings.Contains(strings.Join(b.inside.data(), ""), "still-alive")
	})
	if got := audioCount("agent-two"); got != 1 {
		t.Fatalf("superseded audio bridge reconnected on its own: dials=%d, want 1", got)
	}
	if got := termRuns(b, "command-agent-two"); got != 1 {
		t.Fatalf("terminal restarted on supersession: dials=%d, want 1", got)
	}

	// Selecting the active agent (slot 2) in F3 reclaims audio without restarting the terminal.
	pickF3("2")
	eventually(t, "agent-two audio reclaimed via F3", func() bool {
		return !p.shows("new agent") && audioCount("agent-two") == 2
	})
	if got := termRuns(b, "command-agent-two"); got != 1 {
		t.Fatalf("F3 reclaim restarted terminal: dials=%d, want 1", got)
	}

	// Selecting slot 2 again while the reclaimed bridge is active must remain a no-op.
	pickF3("2")
	eventually(t, "F3 list closed after second select", func() bool {
		return !p.shows("new agent")
	})
	if got := audioCount("agent-two"); got != 2 {
		t.Fatalf("extra dial while reclaimed bridge is active: dials=%d, want 2", got)
	}

	// Supersede a second time, then switch away to agent-one and back to agent-two via F3.
	supersede("agent-two")
	eventually(t, "second superseded hint in header", func() bool {
		return p.shows("audio moved to another session")
	})
	pickF3("1")
	eventually(t, "switched to agent-one with audio", func() bool {
		return p.shows("ready-command-one") && audioCount("agent-one") == 1
	})
	pickF3("2")
	eventually(t, "switched back to agent-two with fresh audio bridge", func() bool {
		return p.shows("ready-command-agent-two") && audioCount("agent-two") == 3
	})

	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Fatalf("adhoc exit: %v", err)
	}
}

// TestPinnedVoiceHarnessEligibilityAndPlatformHarness verifies qits-6101 test plan #2:
//   - platformAgent populates Harness (case-normalized to uppercase).
//   - local.unsorted backfills Harness on existing ad-hoc agents when empty.
//   - F8 refuses CLAUDE and unknown harnesses cleanly with header hint and zero /voice live writes.
//   - AGY harness starts pinned voice cleanly.
func TestPinnedVoiceHarnessEligibilityAndPlatformHarness(t *testing.T) {
	// platformAgent populates Harness normalized to uppercase.
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{`{"agentId":"p-1","name":"desk","workspaceRowId":10,"runState":"RUNNING","phase":"READY","harness":"agy"}`, "AGY"},
		{`{"agentId":"p-2","name":"dev","workspaceRowId":10,"runState":"RUNNING","phase":"READY","harness":"claude"}`, "CLAUDE"},
		{`{"agentId":"p-3","name":"old","workspaceRowId":10,"runState":"RUNNING","phase":"READY"}`, ""},
	} {
		v, err := answer.Parse([]byte(tc.raw))
		if err != nil {
			t.Fatal(err)
		}
		at, ok := platformAgent(v)
		if !ok || at.Harness != tc.want {
			t.Fatalf("platformAgent(%s) = (ok=%v, harness=%q), want (true, %q)", tc.raw, ok, at.Harness, tc.want)
		}
	}

	// local.unsorted backfills Harness from /workspaces/api/agents?state=ACTIVE when empty.
	b := newBench(t, nobody)
	b.cloud.do(func() {
		b.cloud.agents["agent-adhoc-one"] = &placed{ID: "agent-adhoc-one", Name: "adhoc-one", Project: "qits", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now()}
		b.cloud.placed = []any{
			map[string]any{"agentId": "agent-adhoc-one", "kind": "ADHOC", "workspaceRowId": 7, "runState": "RUNNING", "phase": "READY", "harness": "agy"},
		}
	})
	l := b.local(t)
	l.wide = true
	all, err := l.everyone(t.Context(), &hosts{})
	if err != nil || len(all) != 1 || all[0].Harness != "AGY" {
		t.Fatalf("local.unsorted backfill: all=%+v err=%v", all, err)
	}

	// Non-AGY harnesses refuse F8 cleanly with hint and zero /voice live writes or dials.
	for _, harness := range []string{"CLAUDE", "", "UNKNOWN"} {
		var dials atomic.Int32
		c := newCrew(t.Context(), nil)
		c.at = placed{ID: "agent-x", Name: "adhoc-x", Harness: harness}
		c.turnSite = fakeAudioSite{dialFn: func(context.Context, string) (*websocket.Conn, error) {
			dials.Add(1)
			return nil, errAudioUnsupported
		}}
		c.turnAgentID = "agent-x"
		a := &agent{crew: c, head: head{name: "adhoc-x", number: 1}, input: make(chan []byte, 4)}
		a.press(t.Context(), []token{{raw: []byte("\x1b[19~"), key: "f8"}})
		if !strings.Contains(a.head.news, "pinned voice is only supported for Antigravity (AGY) agents") {
			t.Errorf("harness %q: news=%q", harness, a.head.news)
		}
		if c.isPinned() || dials.Load() != 0 || len(a.input) != 0 {
			t.Errorf("harness %q: pinned=%v dials=%d input=%d", harness, c.isPinned(), dials.Load(), len(a.input))
		}
	}
}

// TestPinnedVoicePromoteInPlaceAndUnsupportedDaemon verifies qits-6101 test plan #3:
//   - Promoting a live passive bridge in place keeps dials == 1 with zero self-supersession,
//     sends /voice live\r, and stopping on the same agent restores passive audio only after
//     the old bridge exits cleanly (dials == 2, zero self-supersession).
//   - HTTP 404 (errAudioUnsupported) clears pinned state with a hint and sends zero /voice live\r.
func TestPinnedVoicePromoteInPlaceAndUnsupportedDaemon(t *testing.T) {
	t.Run("promote_in_place_and_same_agent_stop", func(t *testing.T) {
		var (
			mu          sync.Mutex
			dials       = map[string]int{}
			openCount   = map[string]int{}
			maxOverlap  = map[string]int{}
			audioClosed = make(chan string, 8)
		)
		b := newBench(t, echo)
		b.inside.audioServe = func(agent string, w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			mu.Lock()
			dials[agent]++
			openCount[agent]++
			if openCount[agent] > maxOverlap[agent] {
				maxOverlap[agent] = openCount[agent]
			}
			mu.Unlock()
			defer func() {
				mu.Lock()
				openCount[agent]--
				mu.Unlock()
				_ = conn.CloseNow()
				audioClosed <- agent
			}()
			for {
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
			}
		}
		b.cloud.do(func() {
			b.cloud.agents["agent-agy"] = &placed{ID: "agent-agy", Name: "adhoc-agy", Project: "qits", Harness: "AGY", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now()}
			b.cloud.leases["lease-1"] = "QUEUED"
			b.cloud.commands["agent-agy"] = "command-agy"
			b.cloud.runs["agent-agy"] = 1
		})

		p := newPersonSized(t, b, 140, 30)
		b.line(map[string]any{"agent": "adhoc-agy"})
		done := make(chan error, 1)
		go func() { done <- restore(t.Context(), b.call) }()
		eventually(t, "AGY agent ready with passive audio", func() bool {
			mu.Lock()
			n := dials["agent-agy"]
			mu.Unlock()
			return p.sees("ready-command-agy") && n == 1
		})

		// Press F8 to promote passive bridge in place.
		p.types("\x1b[19~")
		eventually(t, "pinned F8 active and /voice live sent", func() bool {
			return p.shows("F8 voice: adhoc-agy") && strings.Contains(strings.Join(b.inside.data(), ""), "/voice live\r")
		})
		mu.Lock()
		if dials["agent-agy"] != 1 || maxOverlap["agent-agy"] != 1 {
			t.Fatalf("promote-in-place redialed or overlapped: dials=%d maxOverlap=%d", dials["agent-agy"], maxOverlap["agent-agy"])
		}
		mu.Unlock()

		// Press F8 again on the same agent: sends /voice stop\r, closes pinned bridge, restores passive cleanly.
		p.types("\x1b[19~")
		eventually(t, "/voice stop sent and F8 idle", func() bool {
			return strings.Contains(strings.Join(b.inside.data(), ""), "/voice stop\r") && !p.shows("F8 voice: adhoc-agy") && p.shows("F8 voice")
		})
		eventually(t, "passive audio restored after pinned close", func() bool {
			mu.Lock()
			n := dials["agent-agy"]
			mu.Unlock()
			return n == 2
		})
		mu.Lock()
		if maxOverlap["agent-agy"] != 1 {
			t.Errorf("same-agent stop overlapped old and new audio sockets: maxOverlap=%d", maxOverlap["agent-agy"])
		}
		mu.Unlock()

		p.types("\x1d")
		if err := result(t, done); err != nil {
			t.Fatalf("restore exit: %v", err)
		}
	})

	t.Run("unsupported_404_clears_pinned_without_voice_live", func(t *testing.T) {
		var dials atomic.Int32
		b := newBench(t, echo)
		b.inside.audioServe = func(_ string, w http.ResponseWriter, _ *http.Request) {
			dials.Add(1)
			w.WriteHeader(http.StatusNotFound)
		}
		b.cloud.do(func() {
			b.cloud.agents["agent-old"] = &placed{ID: "agent-old", Name: "adhoc-old", Project: "qits", Harness: "AGY", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now()}
			b.cloud.leases["lease-1"] = "QUEUED"
			b.cloud.commands["agent-old"] = "command-old"
			b.cloud.runs["agent-old"] = 1
		})

		p := newPersonSized(t, b, 140, 30)
		b.line(map[string]any{"agent": "adhoc-old"})
		done := make(chan error, 1)
		go func() { done <- restore(t.Context(), b.call) }()
		eventually(t, "agent ready after initial passive 404", func() bool {
			return p.sees("ready-command-old") && dials.Load() >= 1
		})

		p.types("\x1b[19~")
		eventually(t, "unsupported hint shown and F8 cleared", func() bool {
			return p.shows("workspace does not support audio bridge") && !p.shows("F8 voice: adhoc-old")
		})
		if strings.Contains(strings.Join(b.inside.data(), ""), "/voice live") {
			t.Fatalf("/voice live was sent despite 404 audio unsupported: %q", b.inside.data())
		}

		p.types("\x1d")
		if err := result(t, done); err != nil {
			t.Fatalf("restore exit: %v", err)
		}
	})
}

// TestPinnedVoicePersistsAcrossF3AndF4AndStopsWithoutResize verifies qits-6101 test plan #4 & #5:
//   - Pinned audio bridge stays continuously connected across F3 local switches and F4 local<->remote switches.
//   - Clicking or pressing F8 from another agent/workspace sends /voice stop\r via control WS with ZERO
//     resize frames (verified for both local *workspace and remote away), aborts pinned audio, and restores
//     passive audio on the currently viewed agent.
func TestPinnedVoicePersistsAcrossF3AndF4AndStopsWithoutResize(t *testing.T) {
	type wsRecord struct {
		agent   string
		resizes int
		data    []string
	}
	var (
		mu             sync.Mutex
		audioDials     = map[string]int{}
		audioActive    = map[string]bool{}
		localConns     []*wsRecord
		remoteConns    []*wsRecord
		remoteTypedAll = map[string]string{}
	)

	b := newBench(t, func(b *bench, command string, s *websocket.Conn) {
		rec := &wsRecord{agent: command}
		mu.Lock()
		localConns = append(localConns, rec)
		mu.Unlock()
		tell(s, "ready-"+command)
		for {
			_, raw, err := s.Read(context.Background())
			if err != nil {
				return
			}
			var frame map[string]any
			_ = json.Unmarshal(raw, &frame)
			mu.Lock()
			if frame["type"] == "resize" {
				rec.resizes++
			}
			if text, ok := frame["data"].(string); ok {
				rec.data = append(rec.data, text)
				tell(s, text)
			}
			mu.Unlock()
		}
	})

	serveAudio := func(agent string, w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		mu.Lock()
		audioDials[agent]++
		audioActive[agent] = true
		mu.Unlock()
		defer func() {
			mu.Lock()
			audioActive[agent] = false
			mu.Unlock()
			_ = conn.CloseNow()
		}()
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}
	b.inside.audioServe = serveAudio
	b.cloud.audioProxied = serveAudio

	b.cloud.do(func() {
		b.cloud.agents["agent-one"] = &placed{ID: "agent-one", Name: "adhoc-one", Project: "qits", Harness: "CLAUDE", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now().Add(-time.Hour)}
		b.cloud.agents["agent-two"] = &placed{ID: "agent-two", Name: "adhoc-two", Project: "qits", Harness: "AGY", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now()}
		b.cloud.leases["lease-1"] = "QUEUED"
		b.cloud.commands["agent-one"], b.cloud.commands["agent-two"] = "command-one", "command-two"
		b.cloud.runs["agent-one"], b.cloud.runs["agent-two"] = 1, 1
		b.cloud.commands["far-agy"] = "runs"
		b.cloud.placed = []any{
			map[string]any{
				"agentId": "far-agy", "entityId": "qits-9", "entityTitle": "Remote AGY",
				"workspaceRowId": 20, "runState": "RUNNING", "phase": "READY", "activity": "IDLE",
				"harness": "AGY", "createdAt": "2026-12-30T10:00:00Z",
			},
		}
	})
	b.cloud.proxied = func(agent string, w http.ResponseWriter, r *http.Request) {
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		rec := &wsRecord{agent: agent}
		mu.Lock()
		remoteConns = append(remoteConns, rec)
		mu.Unlock()
		tell(socket, "ready-"+agent)
		for {
			frame, err := frameOf(r, socket)
			if err != nil {
				return
			}
			mu.Lock()
			if frame["type"] == "resize" {
				rec.resizes++
			}
			if text, ok := frame["data"].(string); ok {
				rec.data = append(rec.data, text)
				remoteTypedAll[agent] += text
				tell(socket, text)
			}
			mu.Unlock()
		}
	}

	dialsOf := func(agent string) int {
		mu.Lock()
		defer mu.Unlock()
		return audioDials[agent]
	}
	isActive := func(agent string) bool {
		mu.Lock()
		defer mu.Unlock()
		return audioActive[agent]
	}
	hasData := func(conns *[]*wsRecord, agent, want string) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range *conns {
			if r.agent == agent && strings.Contains(strings.Join(r.data, ""), want) {
				return true
			}
		}
		return false
	}

	p := newPersonSized(t, b, 140, 30)
	b.line(map[string]any{"agent": "adhoc-two"})
	done := make(chan error, 1)
	go func() { done <- restore(t.Context(), b.call) }()
	eventually(t, "local AGY agent-two ready", func() bool {
		return p.sees("ready-command-two") && dialsOf("agent-two") == 1 && isActive("agent-two")
	})

	// Pin F8 on local agent-two (promotes existing passive bridge: dials == 1).
	p.types("\x1b[19~")
	eventually(t, "F8 pinned on adhoc-two", func() bool {
		return p.shows("F8 voice: adhoc-two") && hasData(&localConns, "command-two", "/voice live\r")
	})
	if dialsOf("agent-two") != 1 {
		t.Fatalf("expected 1 audio dial for promoted agent-two, got %d", dialsOf("agent-two"))
	}

	// Switch via F3 to local agent-one: audio stays on agent-two, zero passive dial for agent-one.
	p.types("\x1bOR")
	eventually(t, "F3 list open", func() bool { return p.shows("new agent") })
	p.types("1")
	eventually(t, "switched to local agent-one with F8 still pinned", func() bool {
		return p.sees("ready-command-one") && p.shows("F8 voice: adhoc-two")
	})
	p.types("hello-one")
	eventually(t, "typing routed to agent-one", func() bool { return hasData(&localConns, "command-one", "hello-one") })
	if dialsOf("agent-two") != 1 || !isActive("agent-two") || dialsOf("agent-one") != 0 {
		t.Fatalf("F3 switch disrupted audio: two=(%d,%v) one=%d", dialsOf("agent-two"), isActive("agent-two"), dialsOf("agent-one"))
	}

	// Switch via F4 to remote ws-20 (far-agy): audio STILL stays on local agent-two, zero dial for far-agy.
	p.types("\x1bOS")
	eventually(t, "F4 list open", func() bool { return p.shows("ws-proof ws-20") })
	p.types("2")
	eventually(t, "switched to remote far-agy with F8 still pinned", func() bool {
		return p.sees("ready-far-agy") && p.shows("F8 voice: adhoc-two")
	})
	p.types("hello-far")
	eventually(t, "typing routed to far-agy", func() bool { return hasData(&remoteConns, "far-agy", "hello-far") })
	if dialsOf("agent-two") != 1 || !isActive("agent-two") || dialsOf("far-agy") != 0 {
		t.Fatalf("F4 switch disrupted audio: two=(%d,%v) far=%d", dialsOf("agent-two"), isActive("agent-two"), dialsOf("far-agy"))
	}

	// Click the "F8 voice: adhoc-two" tile on row 2 while viewing remote far-agy!
	f8Col := 0
	p.mu.Lock()
	row2 := p.now.CellAt
	for x := 0; x < 140-8; x++ {
		var sb strings.Builder
		for i := range 8 {
			sb.WriteString(row2(x+i, 1).Content)
		}
		if sb.String() == "F8 voice" {
			f8Col = x + 1
			break
		}
	}
	p.mu.Unlock()
	if f8Col == 0 {
		t.Fatal("could not locate F8 voice tile on row 2")
	}
	p.types(fmt.Sprintf("\x1b[<0;%d;2M\x1b[<0;%d;2m", f8Col, f8Col))

	// Verify /voice stop\r sent to local agent-two via control WS with ZERO resize frames,
	// agent-two audio aborted, and passive audio restored on remote far-agy.
	eventually(t, "cross-workspace click stopped local agent-two and restored far-agy audio", func() bool {
		return hasData(&localConns, "command-two", "/voice stop\r") && !isActive("agent-two") && dialsOf("far-agy") == 1 && isActive("far-agy") && !p.shows("F8 voice: adhoc-two")
	})
	mu.Lock()
	foundZeroResizeLocal := false
	for _, r := range localConns {
		if r.agent == "command-two" && strings.Contains(strings.Join(r.data, ""), "/voice stop\r") {
			if r.resizes != 0 {
				t.Errorf("local control WS for /voice stop sent %d resize frames, want 0", r.resizes)
			}
			foundZeroResizeLocal = true
		}
	}
	mu.Unlock()
	if !foundZeroResizeLocal {
		t.Fatal("did not find local control WS receiving /voice stop")
	}

	// Reverse direction: pin remote AGY far-agy (promotes passive audio: dials == 1),
	// switch via F4 back to local ws-7, press F8 to stop remote away far-agy without resize!
	p.types("\x1b[19~")
	eventually(t, "F8 pinned on remote qits-9", func() bool {
		return p.shows("F8 voice: qits-9") && hasData(&remoteConns, "far-agy", "/voice live\r")
	})
	if dialsOf("far-agy") != 1 {
		t.Fatalf("expected 1 audio dial for promoted remote far-agy, got %d", dialsOf("far-agy"))
	}

	p.types("\x1bOS")
	eventually(t, "F4 list open to return local", func() bool { return p.shows("ws-7") })
	p.types("1")
	eventually(t, "back on local agent-one with remote F8 still pinned", func() bool {
		return p.shows("F8 voice: qits-9") && p.shows("adhoc-one")
	})
	if dialsOf("far-agy") != 1 || !isActive("far-agy") || dialsOf("agent-one") != 0 {
		t.Fatalf("F4 return to local disrupted remote pinned audio: far=(%d,%v) one=%d", dialsOf("far-agy"), isActive("far-agy"), dialsOf("agent-one"))
	}

	// Press F8 from local agent-one to stop remote far-agy.
	p.types("\x1b[19~")
	eventually(t, "remote away control WS received /voice stop and local passive audio restored", func() bool {
		return hasData(&remoteConns, "far-agy", "/voice stop\r") && !isActive("far-agy") && dialsOf("agent-one") == 1 && !p.shows("F8 voice: qits-9")
	})
	mu.Lock()
	foundZeroResizeRemote := false
	for _, r := range remoteConns {
		if r.agent == "far-agy" && strings.Contains(strings.Join(r.data, ""), "/voice stop\r") {
			if r.resizes != 0 {
				t.Errorf("remote away control WS for /voice stop sent %d resize frames, want 0", r.resizes)
			}
			foundZeroResizeRemote = true
		}
	}
	mu.Unlock()
	if !foundZeroResizeRemote {
		t.Fatal("did not find remote away control WS receiving /voice stop")
	}

	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Fatalf("restore exit: %v", err)
	}
}

// TestPinnedVoiceF7DiscussionTargetAcrossF3AndF4 verifies qits-6101 test plan #6:
//   - While F8 is pinned on agent A and viewing agent B (local or remote workspace),
//     F7 fetches images from agent A's (site, agentID) and indicates pinned agent A in the popup header.
//   - Pressing 'r' refreshes agent A's images.
//   - Stopping F8 closes an open F7 popup showing agent A while viewing agent B,
//     and subsequent F7 targets the currently viewed agent B.
func TestPinnedVoiceF7DiscussionTargetAcrossF3AndF4(t *testing.T) {
	imgPinned := solidPNG(t, 16, 8, color.RGBA{R: 220, G: 60, B: 40, A: 255})
	imgPinned2 := solidPNG(t, 18, 10, color.RGBA{R: 40, G: 200, B: 80, A: 255})
	imgFar := solidPNG(t, 20, 10, color.RGBA{R: 60, G: 110, B: 230, A: 255})
	ts := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)

	var (
		mu         sync.Mutex
		localLists = map[string]int{}
		farLists   = map[string]int{}
		pinnedImgs = []agentImageMeta{
			{ID: "pin-1.png", Filename: "pin-1.png", ContentType: "image/png", Size: int64(len(imgPinned)), CreatedAt: ts, Width: 16, Height: 8},
		}
	)

	b := newBench(t, echo)
	b.call.Platform.Env["QITS_IMAGE_PROTOCOL"] = "halfblock"
	serveAudio := func(_ string, w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}
	b.inside.audioServe = serveAudio
	b.cloud.audioProxied = serveAudio
	b.inside.imagesServe = func(agent, imageID string, rw http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if imageID == "" {
			localLists[agent]++
			if agent == "agent-two" {
				_ = json.NewEncoder(rw).Encode(map[string]any{"images": pinnedImgs})
				return
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{"images": []agentImageMeta{}})
			return
		}
		switch imageID {
		case "pin-1.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(imgPinned)
		case "pin-2.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(imgPinned2)
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}

	b.cloud.do(func() {
		b.cloud.agents["agent-one"] = &placed{ID: "agent-one", Name: "adhoc-one", Project: "qits", Harness: "CLAUDE", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now().Add(-time.Hour)}
		b.cloud.agents["agent-two"] = &placed{ID: "agent-two", Name: "adhoc-two", Project: "qits", Harness: "AGY", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now()}
		b.cloud.leases["lease-1"] = "QUEUED"
		b.cloud.commands["agent-one"], b.cloud.commands["agent-two"] = "command-one", "command-two"
		b.cloud.runs["agent-one"], b.cloud.runs["agent-two"] = 1, 1
		b.cloud.commands["far-1"] = "runs"
		b.cloud.placed = []any{
			map[string]any{
				"agentId": "far-1", "entityId": "qits-9", "entityTitle": "Remote",
				"workspaceRowId": 20, "runState": "RUNNING", "phase": "READY", "activity": "IDLE",
				"harness": "CLAUDE", "createdAt": "2026-12-30T10:00:00Z",
			},
		}
	})
	b.cloud.proxied = func(sub string, rw http.ResponseWriter, r *http.Request) {
		if sub == "far-1/images" {
			mu.Lock()
			farLists["far-1"]++
			mu.Unlock()
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"images": []agentImageMeta{{ID: "far-1.png", ContentType: "image/png", Size: int64(len(imgFar)), CreatedAt: ts, Width: 20, Height: 10}},
			})
			return
		}
		if sub == "far-1/images/far-1.png" {
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(imgFar)
			return
		}
		socket, err := websocket.Accept(rw, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		tell(socket, "ready-"+sub)
		for {
			if _, err := frameOf(r, socket); err != nil {
				return
			}
		}
	}

	p := newPersonSized(t, b, 140, 30)
	b.line(map[string]any{"agent": "adhoc-two"})
	done := make(chan error, 1)
	go func() { done <- restore(t.Context(), b.call) }()
	eventually(t, "agent-two ready", func() bool { return p.sees("ready-command-two") })

	// Pin F8 on local agent-two.
	p.types("\x1b[19~")
	eventually(t, "F8 pinned on adhoc-two", func() bool { return p.shows("F8 voice: adhoc-two") })

	// Switch via F3 to local agent-one and press F7: fetches agent-two's images with pinned label.
	p.types("\x1bOR")
	eventually(t, "F3 open", func() bool { return p.shows("new agent") })
	p.types("1")
	eventually(t, "on agent-one", func() bool { return p.sees("ready-command-one") })
	p.types("\x1b[18~")
	eventually(t, "F7 shows pinned agent-two image", func() bool {
		return p.shows("F7 image (adhoc-two) · 1/1 · 16×8")
	})
	mu.Lock()
	if localLists["agent-one"] != 0 || localLists["agent-two"] != 1 {
		t.Fatalf("F7 queried wrong local agent: lists=%v", localLists)
	}
	pinnedImgs = append([]agentImageMeta{{ID: "pin-2.png", Filename: "pin-2.png", ContentType: "image/png", Size: int64(len(imgPinned2)), CreatedAt: ts.Add(time.Minute), Width: 18, Height: 10}}, pinnedImgs...)
	mu.Unlock()

	// Press 'r' to refresh: still targets pinned agent-two.
	p.types("r")
	eventually(t, "F7 refreshed pinned agent-two to 1/2", func() bool {
		return p.shows("F7 image (adhoc-two) · 1/2 · 18×10")
	})
	p.types("\x1b[18~")
	eventually(t, "F7 closed", func() bool { return !p.shows("Esc/F7 close") })

	// Switch via F4 to remote far-1 and press F7: STILL targets local pinned agent-two!
	p.types("\x1bOS")
	eventually(t, "F4 open", func() bool { return p.shows("ws-proof ws-20") })
	p.types("2")
	eventually(t, "on remote far-1", func() bool { return p.sees("ready-far-1") })
	p.types("\x1b[18~")
	eventually(t, "F7 from remote workspace still shows pinned local agent-two", func() bool {
		return p.shows("F7 image (adhoc-two) · 1/2 · 18×10")
	})
	mu.Lock()
	if farLists["far-1"] != 0 {
		t.Fatalf("F7 should not have queried far-1 while pinned to agent-two: farLists=%v", farLists)
	}
	mu.Unlock()

	// Press F8 while F7 popup is open on remote far-1: stops pinned voice AND closes the stale F7 popup.
	p.types("\x1b[19~")
	eventually(t, "F8 stopped and stale pinned F7 popup closed", func() bool {
		return !p.shows("F8 voice: adhoc-two") && !p.shows("Esc/F7 close")
	})

	// Press F7 again on remote far-1: now fetches far-1's images with normal header.
	p.types("\x1b[18~")
	eventually(t, "F7 returns to currently viewed far-1", func() bool {
		return p.shows("F7 image · 1/1 · 20×10")
	})
	p.types("\x1b[18~")

	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Fatalf("restore exit: %v", err)
	}
}

// TestPinnedVoiceRemoteCloseAndExitCleanup verifies qits-6101 test plan #7:
//   - 1000 "superseded" on same agent clears pinned state without ping-pong re-dial and allows F8 reclaim.
//   - 1000 "superseded" on different agent clears pinned state, shows reclaim hint, restores passive audio on viewed agent.
//   - 1001 "agent removed" clears pinned state with zero reconnects, shows removed hint, restores passive audio.
//   - Ctrl-] and F4 -> q cancel the pinned bridge and close its audio WebSocket cleanly.
func TestPinnedVoiceRemoteCloseAndExitCleanup(t *testing.T) {
	type audioConn struct {
		ws   *websocket.Conn
		done chan struct{}
	}
	setup := func(t *testing.T) (*bench, *person, chan error, func(string) int, func(string) *audioConn, func(string) bool) {
		t.Helper()
		var (
			mu     sync.Mutex
			dials  = map[string]int{}
			active = map[string]*audioConn{}
		)
		b := newBench(t, echo)
		b.inside.audioServe = func(agent string, w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			ac := &audioConn{ws: conn, done: make(chan struct{})}
			mu.Lock()
			dials[agent]++
			active[agent] = ac
			mu.Unlock()
			defer func() {
				mu.Lock()
				if active[agent] == ac {
					delete(active, agent)
				}
				mu.Unlock()
				_ = conn.CloseNow()
				close(ac.done)
			}()
			for {
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
			}
		}
		b.cloud.do(func() {
			b.cloud.agents["agent-one"] = &placed{ID: "agent-one", Name: "adhoc-one", Project: "qits", Harness: "CLAUDE", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now().Add(-time.Hour)}
			b.cloud.agents["agent-two"] = &placed{ID: "agent-two", Name: "adhoc-two", Project: "qits", Harness: "AGY", Workspace: "ws-7", Lease: "lease-1", Running: true, Created: time.Now()}
			b.cloud.leases["lease-1"] = "QUEUED"
			b.cloud.commands["agent-one"], b.cloud.commands["agent-two"] = "command-one", "command-two"
			b.cloud.runs["agent-one"], b.cloud.runs["agent-two"] = 1, 1
		})
		p := newPersonSized(t, b, 140, 30)
		b.line(map[string]any{"agent": "adhoc-two"})
		done := make(chan error, 1)
		go func() { done <- restore(t.Context(), b.call) }()
		eventually(t, "agent-two ready with passive audio", func() bool {
			mu.Lock()
			n := dials["agent-two"]
			mu.Unlock()
			return p.sees("ready-command-two") && n == 1
		})
		return b, p, done,
			func(agent string) int {
				mu.Lock()
				defer mu.Unlock()
				return dials[agent]
			},
			func(agent string) *audioConn {
				mu.Lock()
				defer mu.Unlock()
				return active[agent]
			},
			func(agent string) bool {
				mu.Lock()
				defer mu.Unlock()
				return active[agent] != nil
			}
	}

	t.Run("superseded_same_agent_no_pingpong", func(t *testing.T) {
		_, p, done, dialsOf, connOf, _ := setup(t)
		p.types("\x1b[19~")
		eventually(t, "pinned on adhoc-two", func() bool { return p.shows("F8 voice: adhoc-two") })
		ac := connOf("agent-two")
		_ = ac.ws.Close(websocket.StatusNormalClosure, "superseded")
		<-ac.done

		eventually(t, "same-agent superseded hint and F8 cleared", func() bool {
			return p.shows("press F8 or select in F3 to reclaim") && !p.shows("F8 voice: adhoc-two")
		})
		time.Sleep(50 * time.Millisecond)
		if got := dialsOf("agent-two"); got != 1 {
			t.Fatalf("ping-pong re-dial occurred after same-agent superseded: dials=%d", got)
		}
		// Pressing F8 reclaims audio cleanly.
		p.types("\x1b[19~")
		eventually(t, "reclaimed pinned audio via F8", func() bool {
			return p.shows("F8 voice: adhoc-two") && dialsOf("agent-two") == 2
		})
		p.types("\x1d")
		if err := result(t, done); err != nil {
			t.Fatalf("exit: %v", err)
		}
	})

	t.Run("superseded_other_agent_restores_passive", func(t *testing.T) {
		_, p, done, dialsOf, connOf, _ := setup(t)
		p.types("\x1b[19~")
		eventually(t, "pinned on adhoc-two", func() bool { return p.shows("F8 voice: adhoc-two") })
		p.types("\x1bOR")
		eventually(t, "F3 open", func() bool { return p.shows("new agent") })
		p.types("1")
		eventually(t, "viewing adhoc-one", func() bool { return p.sees("ready-command-one") })

		ac := connOf("agent-two")
		_ = ac.ws.Close(websocket.StatusNormalClosure, "superseded")
		<-ac.done

		eventually(t, "other-agent superseded hint and passive audio restored", func() bool {
			return p.shows("press F8 on adhoc-two to reclaim") && !p.shows("F8 voice: adhoc-two") && dialsOf("agent-one") == 1
		})
		if got := dialsOf("agent-two"); got != 1 {
			t.Fatalf("unexpected reconnect to superseded agent-two: dials=%d", got)
		}
		p.types("\x1d")
		if err := result(t, done); err != nil {
			t.Fatalf("exit: %v", err)
		}
	})

	t.Run("agent_removed_clears_pinned_no_reconnect", func(t *testing.T) {
		_, p, done, dialsOf, connOf, _ := setup(t)
		p.types("\x1b[19~")
		eventually(t, "pinned on adhoc-two", func() bool { return p.shows("F8 voice: adhoc-two") })
		p.types("\x1bOR")
		eventually(t, "F3 open", func() bool { return p.shows("new agent") })
		p.types("1")
		eventually(t, "viewing adhoc-one", func() bool { return p.sees("ready-command-one") })

		ac := connOf("agent-two")
		_ = ac.ws.Close(websocket.StatusGoingAway, "agent removed")
		<-ac.done

		eventually(t, "agent removed hint and passive audio restored", func() bool {
			return p.shows("adhoc-two was removed") && !p.shows("F8 voice: adhoc-two") && dialsOf("agent-one") == 1
		})
		time.Sleep(50 * time.Millisecond)
		if got := dialsOf("agent-two"); got != 1 {
			t.Fatalf("unexpected reconnect after 1001 agent removed: dials=%d", got)
		}
		p.types("\x1d")
		if err := result(t, done); err != nil {
			t.Fatalf("exit: %v", err)
		}
	})

	t.Run("exit_ctrl_bracket_and_f4_q_close_pinned_bridge", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			exit func(p *person)
		}{
			{"ctrl_bracket", func(p *person) { p.types("\x1d") }},
			{"f4_q", func(p *person) {
				p.types("\x1bOS")
				eventually(t, "F4 open", func() bool { return p.shows("q closes qits") })
				p.types("q")
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, p, done, _, connOf, isActive := setup(t)
				p.types("\x1b[19~")
				eventually(t, "pinned on adhoc-two", func() bool { return p.shows("F8 voice: adhoc-two") })
				ac := connOf("agent-two")
				if ac == nil {
					t.Fatal("missing pinned audio connection")
				}
				tc.exit(p)
				if err := result(t, done); err != nil {
					t.Fatalf("exit: %v", err)
				}
				select {
				case <-ac.done:
				case <-time.After(3 * time.Second):
					t.Fatal("pinned audio bridge was not closed on qits exit")
				}
				if isActive("agent-two") {
					t.Fatal("pinned audio bridge still active after exit")
				}
			})
		}
	})
}

// TestAudioBridgeReconnectKeepsLocalStreamsOpen verifies qits-6189 AC 4 & AC 5:
// unexpected WebSocket drops (rolling deploy 1001 "server shutting down", 1001 "request ended",
// abrupt EOF) immediately re-dial with bounded backoff while keeping active local microphone
// capture and speaker playback streams open, draining mic audio safely while disconnected,
// and reusing both handles seamlessly once the replacement WebSocket connects.
func TestAudioBridgeReconnectKeepsLocalStreamsOpen(t *testing.T) {
	cases := []struct {
		name string
		drop func(conn *websocket.Conn)
	}{
		{"server_shutting_down_1001", func(c *websocket.Conn) { _ = c.Close(websocket.StatusGoingAway, "server shutting down") }},
		{"request_ended_1001", func(c *websocket.Conn) { _ = c.Close(websocket.StatusGoingAway, "request ended") }},
		{"abrupt_eof", func(c *websocket.Conn) { _ = c.CloseNow() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				dials        atomic.Int32
				micOpens     atomic.Int32
				speakerOpens atomic.Int32
				waitMu       sync.Mutex
				waits        []time.Duration
			)
			cap := newMockMicCapture()
			player := newMockSpeakerPlayer(24000)

			micOpened := make(chan struct{}, 1)
			inBackoff := make(chan struct{}, 1)
			releaseBackoff := make(chan struct{})
			reconnectedMic := make(chan []byte, 4)
			firstMicGot := make(chan []byte, 4)
			reconnectedReady := make(chan struct{}, 1)
			reconnectedSpkOK := make(chan struct{}, 1)

			mic := newMicServer(platform.Env{})
			mic.findAgy = func(platform.Env) string { return "" }
			mic.classifyTimeout = 20 * time.Millisecond
			mic.openMicFn = func(context.Context) (micCapture, string, error) {
				micOpens.Add(1)
				select {
				case micOpened <- struct{}{}:
				default:
				}
				return cap, "", nil
			}
			mic.openSpeakerFn = func(_ context.Context, rate int) (speakerPlayer, string, error) {
				speakerOpens.Add(1)
				if rate != 24000 {
					return nil, "", fmt.Errorf("unexpected rate %d", rate)
				}
				return player, "", nil
			}
			mic.waitFn = func(ctx context.Context, d time.Duration) bool {
				waitMu.Lock()
				waits = append(waits, d)
				n := len(waits)
				waitMu.Unlock()
				// Pause on the third backoff wait (1s) so the test can verify both streams
				// are still open and draining captured PCM while disconnected.
				if n == 3 {
					select {
					case inBackoff <- struct{}{}:
					default:
					}
					select {
					case <-releaseBackoff:
					case <-ctx.Done():
						return false
					}
				}
				return ctx.Err() == nil
			}
			defer mic.close()

			pcmBefore := bytes.Repeat([]byte{0x11, 0x22}, 640) // 1280 B
			pcmDuring := bytes.Repeat([]byte{0x55, 0x66}, 640) // 1280 B drained during disconnect
			pcmAfter := bytes.Repeat([]byte{0x33, 0x44}, 640)  // 1280 B
			spkBefore := bytes.Repeat([]byte{0xAA, 0xBB}, 200)
			spkAfter := bytes.Repeat([]byte{0xCC, 0xDD}, 200)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := dials.Add(1)
				switch n {
				case 2:
					http.Error(w, "workspace daemon not connected", http.StatusServiceUnavailable)
					return
				case 3:
					http.Error(w, "bad gateway", http.StatusBadGateway)
					return
				}

				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()

				if n == 1 {
					// Open stream 1 (mic) and stream 2 (speaker).
					if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 1, nil)); err != nil {
						return
					}
					if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 2, nil)); err != nil {
						return
					}
					if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameData, 2, []byte("JETSKI-AUDIO/1 speaker rate=24000\n"))); err != nil {
						return
					}
					gotMic := false
					gotOK := false
					for !gotMic || !gotOK {
						_, raw, err := conn.Read(r.Context())
						if err != nil {
							return
						}
						kind, id, payload, ok := decodeAudioFrame(raw)
						if !ok || kind != audioFrameData {
							continue
						}
						if id == 1 {
							gotMic = true
							firstMicGot <- append([]byte(nil), payload...)
						} else if id == 2 && string(payload) == "JETSKI-AUDIO/1 OK\n" {
							gotOK = true
							if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameData, 2, encodeMicwireFrame('A', spkBefore))); err != nil {
								return
							}
						}
					}
					// Wait until speaker wrote spkBefore, then drop unexpectedly.
					eventually(t, "speaker received pre-drop PCM", func() bool {
						player.mu.Lock()
						defer player.mu.Unlock()
						return player.pcm.Len() >= len(spkBefore)
					})
					tc.drop(conn)
					return
				}

				// Dial #4: reconnected replacement socket! Open new stream IDs 10 (mic) and 11 (speaker).
				if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 10, nil)); err != nil {
					return
				}
				if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 11, nil)); err != nil {
					return
				}
				if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameData, 11, []byte("JETSKI-AUDIO/1 speaker rate=24000\n"))); err != nil {
					return
				}
				select {
				case reconnectedReady <- struct{}{}:
				default:
				}
				for {
					_, raw, err := conn.Read(r.Context())
					if err != nil {
						return
					}
					kind, id, payload, ok := decodeAudioFrame(raw)
					if !ok || kind != audioFrameData {
						continue
					}
					if id == 10 {
						reconnectedMic <- append([]byte(nil), payload...)
					} else if id == 11 && string(payload) == "JETSKI-AUDIO/1 OK\n" {
						select {
						case reconnectedSpkOK <- struct{}{}:
						default:
						}
						wire := append(encodeMicwireFrame('C', nil), encodeMicwireFrame('A', spkAfter)...)
						if err := conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameData, 11, wire)); err != nil {
							return
						}
					}
				}
			}))
			defer srv.Close()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			resultCh := make(chan audioBridgeEnd, 1)
			go func() {
				resultCh <- runAudioBridgeDetailed(ctx, fakeAudioSite{
					dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
						c, resp, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
						if err != nil && resp != nil {
							return nil, &failure.Error{Exit: failure.Failed, Status: resp.StatusCode, Message: resp.Status}
						}
						return c, err
					},
				}, "agent-recover", mic, nil, nil)
			}()

			// Feed pre-drop mic chunk once capture opens.
			select {
			case <-micOpened:
			case <-time.After(3 * time.Second):
				t.Fatal("mic capture did not open")
			}
			if _, err := cap.pw.Write(pcmBefore); err != nil {
				t.Fatalf("write pre-drop mic chunk: %v", err)
			}
			select {
			case got := <-firstMicGot:
				if !bytes.Equal(got, pcmBefore) {
					t.Fatal("pre-drop mic PCM mismatch")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("server did not receive pre-drop mic chunk")
			}

			// Wait until we are paused inside the reconnect backoff after 503 + 502.
			select {
			case <-inBackoff:
			case <-time.After(3 * time.Second):
				t.Fatal("bridge did not enter reconnect backoff after drop")
			}

			// Verify both local streams are STILL OPEN during reconnect backoff.
			if cap.closed.Load() {
				t.Fatal("mic capture was closed during transient reconnect")
			}
			player.mu.Lock()
			spkClosed := player.closed
			player.mu.Unlock()
			if spkClosed {
				t.Fatal("speaker player was closed during transient reconnect")
			}

			// Write captured audio while disconnected: persistentMic must drain without deadlocking.
			drainDone := make(chan error, 1)
			go func() {
				_, err := cap.pw.Write(pcmDuring)
				drainDone <- err
			}()
			select {
			case err := <-drainDone:
				if err != nil {
					t.Fatalf("writing mic PCM while disconnected failed: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("mic capture deadlocked while disconnected")
			}

			// Release backoff so Dial #4 connects.
			close(releaseBackoff)

			select {
			case <-reconnectedReady:
			case <-time.After(3 * time.Second):
				t.Fatal("bridge did not reconnect on dial #4")
			}
			select {
			case <-reconnectedSpkOK:
			case <-time.After(3 * time.Second):
				t.Fatal("reconnected speaker stream did not answer OK")
			}

			// Wait for the new mic stream (stream 10) to finish its 20ms classification window and attach.
			var gotAfter []byte
			eventually(t, "post-reconnect mic PCM flows over replacement socket", func() bool {
				_, _ = cap.pw.Write(pcmAfter)
				select {
				case gotAfter = <-reconnectedMic:
					return true
				case <-time.After(25 * time.Millisecond):
					return false
				}
			})
			if !bytes.Equal(gotAfter, pcmAfter) {
				t.Fatal("post-reconnect mic PCM mismatch")
			}

			// Verify post-reconnect speaker Clear + PCM flowed into the SAME speaker player.
			eventually(t, "post-reconnect speaker PCM played on existing player", func() bool {
				player.mu.Lock()
				defer player.mu.Unlock()
				return player.clears == 1 && bytes.Equal(player.pcm.Bytes(), append(append([]byte(nil), spkBefore...), spkAfter...))
			})

			// Verify exact backoff sequence [0, 500ms, 1s] and single open of mic & speaker.
			waitMu.Lock()
			gotWaits := append([]time.Duration(nil), waits...)
			waitMu.Unlock()
			wantWaits := []time.Duration{0, 500 * time.Millisecond, 1 * time.Second}
			if !slices.Equal(gotWaits, wantWaits) {
				t.Fatalf("backoff waits = %v, want %v", gotWaits, wantWaits)
			}
			if got := micOpens.Load(); got != 1 {
				t.Fatalf("openMicFn calls = %d, want 1 (stream must stay open across reconnect)", got)
			}
			if got := speakerOpens.Load(); got != 1 {
				t.Fatalf("openSpeakerFn calls = %d, want 1 (stream must stay open across reconnect)", got)
			}

			// Deliberate stop closes both kept-open streams cleanly with zero extra dials.
			cancel()
			select {
			case end := <-resultCh:
				if end != audioEndedCanceled {
					t.Fatalf("end = %v, want audioEndedCanceled", end)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("runAudioBridgeDetailed did not exit on cancel")
			}
			select {
			case <-cap.closedCh:
			case <-time.After(2 * time.Second):
				t.Fatal("mic capture was not closed on deliberate stop")
			}
			select {
			case <-player.closedCh:
			case <-time.After(2 * time.Second):
				t.Fatal("speaker player was not closed on deliberate stop")
			}
			if got := dials.Load(); got != 4 {
				t.Fatalf("dials = %d, want 4", got)
			}
		})
	}
}

// TestAudioBridgeReconnectExhaustionReportsDisconnectAndClosesStreams verifies qits-6189 AC 4 & AC 5:
// bounded backoff exhausts cleanly after 6 reconnect attempts (0ms -> 500ms -> 1s -> 2s -> 4s -> 4s = 11.5s),
// closes any kept-open local mic/speaker streams, reports disconnect, and handles rapid empty flapping
// as well as pinned F8 voice teardown.
func TestAudioBridgeReconnectExhaustionReportsDisconnectAndClosesStreams(t *testing.T) {
	wantSchedule := []time.Duration{
		0,
		500 * time.Millisecond,
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		4 * time.Second,
	}

	t.Run("dial_failures_exhaust_and_close_streams", func(t *testing.T) {
		var (
			dials  atomic.Int32
			waitMu sync.Mutex
			waits  []time.Duration
			hintMu sync.Mutex
			hints  []string
		)
		cap := newMockMicCapture()
		player := newMockSpeakerPlayer(24000)
		micOpened := make(chan struct{}, 1)

		mic := newMicServer(platform.Env{})
		mic.findAgy = func(platform.Env) string { return "" }
		mic.classifyTimeout = 15 * time.Millisecond
		mic.openMicFn = func(context.Context) (micCapture, string, error) {
			select {
			case micOpened <- struct{}{}:
			default:
			}
			return cap, "", nil
		}
		mic.openSpeakerFn = func(_ context.Context, _ int) (speakerPlayer, string, error) {
			return player, "", nil
		}
		mic.waitFn = func(ctx context.Context, d time.Duration) bool {
			waitMu.Lock()
			waits = append(waits, d)
			waitMu.Unlock()
			return ctx.Err() == nil
		}
		defer mic.close()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := dials.Add(1)
			if n > 1 {
				http.Error(w, "workspace daemon not connected", http.StatusServiceUnavailable)
				return
			}
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 1, nil))
			_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 2, nil))
			_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameData, 2, []byte("JETSKI-AUDIO/1 speaker rate=24000\n")))
			gotMic, gotOK := false, false
			for !gotMic || !gotOK {
				_, raw, err := conn.Read(r.Context())
				if err != nil {
					return
				}
				kind, id, payload, ok := decodeAudioFrame(raw)
				if !ok || kind != audioFrameData {
					continue
				}
				if id == 1 {
					gotMic = true
				} else if id == 2 && string(payload) == "JETSKI-AUDIO/1 OK\n" {
					gotOK = true
				}
			}
			_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
		}))
		defer srv.Close()

		go func() {
			select {
			case <-micOpened:
				_, _ = cap.pw.Write(bytes.Repeat([]byte{0x77}, audioMicChunkSize))
			case <-t.Context().Done():
			}
		}()

		done := make(chan bool, 1)
		go func() {
			done <- runAudioBridge(t.Context(), fakeAudioSite{
				dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
					c, resp, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
					if err != nil && resp != nil {
						return nil, &failure.Error{Exit: failure.Failed, Status: resp.StatusCode, Message: resp.Status}
					}
					return c, err
				},
			}, "agent-exhaust", mic, func(h string) {
				hintMu.Lock()
				hints = append(hints, h)
				hintMu.Unlock()
			})
		}()

		select {
		case superseded := <-done:
			if superseded {
				t.Fatal("exhaustion must return superseded=false")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("runAudioBridge did not exhaust and return")
		}

		// Both held streams must be closed upon giving up.
		select {
		case <-cap.closedCh:
		case <-time.After(2 * time.Second):
			t.Fatal("mic capture was not closed on retry exhaustion")
		}
		select {
		case <-player.closedCh:
		case <-time.After(2 * time.Second):
			t.Fatal("speaker player was not closed on retry exhaustion")
		}

		waitMu.Lock()
		gotWaits := append([]time.Duration(nil), waits...)
		waitMu.Unlock()
		if !slices.Equal(gotWaits, wantSchedule) {
			t.Fatalf("exhaustion backoff waits = %v, want %v", gotWaits, wantSchedule)
		}
		if got := dials.Load(); got != int32(1+len(wantSchedule)) {
			t.Fatalf("dials = %d, want %d (1 initial + %d retries)", got, 1+len(wantSchedule), len(wantSchedule))
		}
		hintMu.Lock()
		defer hintMu.Unlock()
		if len(hints) != 1 || hints[0] != audioDisconnectedHint {
			t.Fatalf("hints = %v, want [%q]", hints, audioDisconnectedHint)
		}
	})

	t.Run("rapid_empty_flaps_exhaust_without_spinning", func(t *testing.T) {
		var (
			dials  atomic.Int32
			waitMu sync.Mutex
			waits  []time.Duration
		)
		fixedNow := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
		mic := newMicServer(platform.Env{})
		mic.nowFn = func() time.Time { return fixedNow }
		mic.waitFn = func(ctx context.Context, d time.Duration) bool {
			waitMu.Lock()
			waits = append(waits, d)
			waitMu.Unlock()
			return ctx.Err() == nil
		}
		defer mic.close()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			dials.Add(1)
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			_ = conn.CloseNow()
		}))
		defer srv.Close()

		end := runAudioBridgeDetailed(t.Context(), fakeAudioSite{
			dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
				c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
				return c, err
			},
		}, "agent-flap", mic, nil, nil)

		if end != audioEndedDisconnected {
			t.Fatalf("end = %v, want audioEndedDisconnected", end)
		}
		waitMu.Lock()
		gotWaits := append([]time.Duration(nil), waits...)
		waitMu.Unlock()
		if !slices.Equal(gotWaits, wantSchedule) {
			t.Fatalf("flap backoff waits = %v, want %v", gotWaits, wantSchedule)
		}
		if got := dials.Load(); got != int32(1+len(wantSchedule)) {
			t.Fatalf("dials = %d, want %d", got, 1+len(wantSchedule))
		}
	})

	t.Run("pinned_voice_reports_disconnect_on_exhaustion", func(t *testing.T) {
		var dials atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if dials.Add(1) == 1 {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
				return
			}
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		c := newCrew(t.Context(), nil)
		c.audio.waitFn = func(ctx context.Context, _ time.Duration) bool { return ctx.Err() == nil }
		c.at = placed{ID: "agent-pin", Name: "adhoc-pin", Harness: "AGY"}
		c.turnAgentID = "agent-pin"
		c.turnSite = fakeAudioSite{
			dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
				conn, resp, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
				if err != nil && resp != nil {
					return nil, &failure.Error{Exit: failure.Failed, Status: resp.StatusCode, Message: resp.Status}
				}
				return conn, err
			},
		}
		a := &agent{crew: c, head: head{name: "adhoc-pin", number: 1}, input: make(chan []byte, 4)}
		a.startVoice(t.Context())

		select {
		case ev := <-c.voiceEndedChan():
			if ev.reason != audioEndedDisconnected {
				t.Fatalf("voiceEndEvent.reason = %v, want audioEndedDisconnected", ev.reason)
			}
			a.onVoiceEnded(ev)
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for pinned voice disconnect event")
		}
		if c.isPinned() || a.head.voiceAgent != "" {
			t.Fatalf("pinned state not cleared: pinned=%v voiceAgent=%q", c.isPinned(), a.head.voiceAgent)
		}
		if !strings.Contains(a.head.news, "pinned voice disconnected: adhoc-pin") {
			t.Fatalf("head.news = %q, want pinned voice disconnected message", a.head.news)
		}
	})
}

// TestAudioBridgeNonRetryableClosesAndPermanent4xx verifies qits-6189 AC 4 & AC 5:
// deliberate stop (context cancel during live session or during backoff), terminal WS close codes
// (1000 "superseded", 1001 "agent removed", 1008 Policy Violation, 4401/4403/4404), and permanent
// HTTP 4xx handshake errors (401/403/404 on both initial dial and post-drop reconnect, across both
// local *workspace and remote away sites) stop immediately without retrying and close open streams.
func TestAudioBridgeNonRetryableClosesAndPermanent4xx(t *testing.T) {
	t.Run("deliberate_stop_during_backoff_cancels_and_closes_streams", func(t *testing.T) {
		var dials atomic.Int32
		cap := newMockMicCapture()
		player := newMockSpeakerPlayer(24000)
		micOpened := make(chan struct{}, 1)
		inWait := make(chan struct{}, 1)

		mic := newMicServer(platform.Env{})
		mic.findAgy = func(platform.Env) string { return "" }
		mic.classifyTimeout = 15 * time.Millisecond
		mic.openMicFn = func(context.Context) (micCapture, string, error) {
			select {
			case micOpened <- struct{}{}:
			default:
			}
			return cap, "", nil
		}
		mic.openSpeakerFn = func(_ context.Context, _ int) (speakerPlayer, string, error) {
			return player, "", nil
		}
		mic.waitFn = func(ctx context.Context, d time.Duration) bool {
			if d > 0 {
				select {
				case inWait <- struct{}{}:
				default:
				}
				<-ctx.Done()
				return false
			}
			return ctx.Err() == nil
		}
		defer mic.close()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if dials.Add(1) > 1 {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 1, nil))
			_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 2, nil))
			_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameData, 2, []byte("JETSKI-AUDIO/1 speaker rate=24000\n")))
			gotMic, gotOK := false, false
			for !gotMic || !gotOK {
				_, raw, err := conn.Read(r.Context())
				if err != nil {
					return
				}
				kind, id, payload, ok := decodeAudioFrame(raw)
				if !ok || kind != audioFrameData {
					continue
				}
				if id == 1 {
					gotMic = true
				} else if id == 2 && string(payload) == "JETSKI-AUDIO/1 OK\n" {
					gotOK = true
				}
			}
			_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
		}))
		defer srv.Close()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go func() {
			select {
			case <-micOpened:
				_, _ = cap.pw.Write(bytes.Repeat([]byte{0x21}, audioMicChunkSize))
			case <-ctx.Done():
			}
		}()

		resultCh := make(chan audioBridgeEnd, 1)
		go func() {
			resultCh <- runAudioBridgeDetailed(ctx, fakeAudioSite{
				dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
					c, resp, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
					if err != nil && resp != nil {
						return nil, &failure.Error{Exit: failure.Failed, Status: resp.StatusCode, Message: resp.Status}
					}
					return c, err
				},
			}, "agent-cancel", mic, nil, nil)
		}()

		select {
		case <-inWait:
		case <-time.After(3 * time.Second):
			t.Fatal("did not reach backoff wait")
		}
		cancel()

		select {
		case end := <-resultCh:
			if end != audioEndedCanceled {
				t.Fatalf("end = %v, want audioEndedCanceled", end)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("bridge did not exit on cancel during backoff")
		}
		select {
		case <-cap.closedCh:
		case <-time.After(2 * time.Second):
			t.Fatal("mic capture was not closed on cancel during backoff")
		}
		select {
		case <-player.closedCh:
		case <-time.After(2 * time.Second):
			t.Fatal("speaker player was not closed on cancel during backoff")
		}
		if got := dials.Load(); got != 2 {
			t.Fatalf("dials = %d, want 2 (1 initial + 1 immediate retry before blocked 500ms wait)", got)
		}
	})

	t.Run("terminal_ws_close_codes_stop_immediately", func(t *testing.T) {
		cases := []struct {
			name    string
			code    websocket.StatusCode
			reason  string
			wantEnd audioBridgeEnd
		}{
			{"superseded_1000", websocket.StatusNormalClosure, "superseded", audioEndedSuperseded},
			{"agent_removed_1001", websocket.StatusGoingAway, "agent removed", audioEndedRemoved},
			{"policy_violation_1008", websocket.StatusPolicyViolation, "Authentication expired", audioEndedFailed},
			{"app_unauthorized_4401", 4401, "unauthorized", audioEndedFailed},
			{"app_forbidden_4403", 4403, "forbidden", audioEndedFailed},
			{"app_not_found_4404", 4404, "not found", audioEndedUnsupported},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var dials atomic.Int32
				var waits atomic.Int32
				cap := newMockMicCapture()
				player := newMockSpeakerPlayer(24000)
				micOpened := make(chan struct{}, 1)

				mic := newMicServer(platform.Env{})
				mic.findAgy = func(platform.Env) string { return "" }
				mic.classifyTimeout = 15 * time.Millisecond
				mic.openMicFn = func(context.Context) (micCapture, string, error) {
					select {
					case micOpened <- struct{}{}:
					default:
					}
					return cap, "", nil
				}
				mic.openSpeakerFn = func(_ context.Context, _ int) (speakerPlayer, string, error) {
					return player, "", nil
				}
				mic.waitFn = func(ctx context.Context, _ time.Duration) bool {
					waits.Add(1)
					return ctx.Err() == nil
				}
				defer mic.close()

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					dials.Add(1)
					conn, err := websocket.Accept(w, r, nil)
					if err != nil {
						return
					}
					defer conn.CloseNow()
					_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 1, nil))
					_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 2, nil))
					_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameData, 2, []byte("JETSKI-AUDIO/1 speaker rate=24000\n")))
					gotMic, gotOK := false, false
					for !gotMic || !gotOK {
						_, raw, err := conn.Read(r.Context())
						if err != nil {
							return
						}
						kind, id, payload, ok := decodeAudioFrame(raw)
						if !ok || kind != audioFrameData {
							continue
						}
						if id == 1 {
							gotMic = true
						} else if id == 2 && string(payload) == "JETSKI-AUDIO/1 OK\n" {
							gotOK = true
						}
					}
					_ = conn.Close(tc.code, tc.reason)
				}))
				defer srv.Close()

				go func() {
					select {
					case <-micOpened:
						_, _ = cap.pw.Write(bytes.Repeat([]byte{0x44}, audioMicChunkSize))
					case <-t.Context().Done():
					}
				}()

				end := runAudioBridgeDetailed(t.Context(), fakeAudioSite{
					dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
						c, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
						return c, err
					},
				}, "agent-term", mic, nil, nil)

				if end != tc.wantEnd {
					t.Fatalf("end = %v, want %v", end, tc.wantEnd)
				}
				if got := dials.Load(); got != 1 {
					t.Fatalf("dials = %d, want 1 (no reconnect)", got)
				}
				if got := waits.Load(); got != 0 {
					t.Fatalf("waits = %d, want 0", got)
				}
				select {
				case <-cap.closedCh:
				case <-time.After(2 * time.Second):
					t.Fatal("mic capture was not closed on terminal close")
				}
				select {
				case <-player.closedCh:
				case <-time.After(2 * time.Second):
					t.Fatal("speaker player was not closed on terminal close")
				}
			})
		}
	})

	t.Run("permanent_4xx_handshake_stops_immediately_initial_and_reconnect", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			status  int
			wantEnd audioBridgeEnd
		}{
			{"401_unauthorized", http.StatusUnauthorized, audioEndedFailed},
			{"403_forbidden", http.StatusForbidden, audioEndedFailed},
			{"404_not_found", http.StatusNotFound, audioEndedUnsupported},
		} {
			t.Run("initial_"+tc.name, func(t *testing.T) {
				var dials, waits atomic.Int32
				mic := newMicServer(platform.Env{})
				mic.waitFn = func(ctx context.Context, _ time.Duration) bool {
					waits.Add(1)
					return ctx.Err() == nil
				}
				defer mic.close()

				end := runAudioBridgeDetailed(t.Context(), fakeAudioSite{
					dialFn: func(context.Context, string) (*websocket.Conn, error) {
						dials.Add(1)
						return nil, &failure.Error{Exit: failure.Failed, Status: tc.status, Message: http.StatusText(tc.status)}
					},
				}, "agent-4xx", mic, nil, nil)

				if end != tc.wantEnd {
					t.Fatalf("end = %v, want %v", end, tc.wantEnd)
				}
				if dials.Load() != 1 || waits.Load() != 0 {
					t.Fatalf("dials=%d waits=%d, want 1 and 0", dials.Load(), waits.Load())
				}
			})

			t.Run("reconnect_"+tc.name, func(t *testing.T) {
				var dials atomic.Int32
				var waitMu sync.Mutex
				var waits []time.Duration
				cap := newMockMicCapture()
				player := newMockSpeakerPlayer(24000)
				micOpened := make(chan struct{}, 1)

				mic := newMicServer(platform.Env{})
				mic.findAgy = func(platform.Env) string { return "" }
				mic.classifyTimeout = 15 * time.Millisecond
				mic.openMicFn = func(context.Context) (micCapture, string, error) {
					select {
					case micOpened <- struct{}{}:
					default:
					}
					return cap, "", nil
				}
				mic.openSpeakerFn = func(_ context.Context, _ int) (speakerPlayer, string, error) {
					return player, "", nil
				}
				mic.waitFn = func(ctx context.Context, d time.Duration) bool {
					waitMu.Lock()
					waits = append(waits, d)
					waitMu.Unlock()
					return ctx.Err() == nil
				}
				defer mic.close()

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if dials.Add(1) > 1 {
						http.Error(w, http.StatusText(tc.status), tc.status)
						return
					}
					conn, err := websocket.Accept(w, r, nil)
					if err != nil {
						return
					}
					defer conn.CloseNow()
					_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 1, nil))
					_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameOpen, 2, nil))
					_ = conn.Write(r.Context(), websocket.MessageBinary, encodeAudioFrame(audioFrameData, 2, []byte("JETSKI-AUDIO/1 speaker rate=24000\n")))
					gotMic, gotOK := false, false
					for !gotMic || !gotOK {
						_, raw, err := conn.Read(r.Context())
						if err != nil {
							return
						}
						kind, id, payload, ok := decodeAudioFrame(raw)
						if !ok || kind != audioFrameData {
							continue
						}
						if id == 1 {
							gotMic = true
						} else if id == 2 && string(payload) == "JETSKI-AUDIO/1 OK\n" {
							gotOK = true
						}
					}
					_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
				}))
				defer srv.Close()

				go func() {
					select {
					case <-micOpened:
						_, _ = cap.pw.Write(bytes.Repeat([]byte{0x99}, audioMicChunkSize))
					case <-t.Context().Done():
					}
				}()

				end := runAudioBridgeDetailed(t.Context(), fakeAudioSite{
					dialFn: func(dctx context.Context, _ string) (*websocket.Conn, error) {
						c, resp, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
						if err != nil && resp != nil {
							return nil, &failure.Error{Exit: failure.Failed, Status: resp.StatusCode, Message: resp.Status}
						}
						return c, err
					},
				}, "agent-4xx-reconnect", mic, nil, nil)

				if end != tc.wantEnd {
					t.Fatalf("end = %v, want %v", end, tc.wantEnd)
				}
				if got := dials.Load(); got != 2 {
					t.Fatalf("dials = %d, want 2 (1 initial + 1 immediate retry hitting %d)", got, tc.status)
				}
				waitMu.Lock()
				gotWaits := append([]time.Duration(nil), waits...)
				waitMu.Unlock()
				if !slices.Equal(gotWaits, []time.Duration{0}) {
					t.Fatalf("waits = %v, want [0s]", gotWaits)
				}
				select {
				case <-cap.closedCh:
				case <-time.After(2 * time.Second):
					t.Fatal("mic capture was not closed after permanent 4xx during reconnect")
				}
				select {
				case <-player.closedCh:
				case <-time.After(2 * time.Second):
					t.Fatal("speaker player was not closed after permanent 4xx during reconnect")
				}
			})
		}
	})

	t.Run("site_dialAudio_http_classification", func(t *testing.T) {
		var status atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "status", int(status.Load()))
		}))
		defer srv.Close()

		// Test away.dialAudio (platform proxy) against real HTTP status responses.
		p := &platform.Platform{
			Env: platform.Env{
				"QITS_WORKSPACES_URL": srv.URL,
				"QITS_TOKEN":          "made-up",
			},
		}
		remoteSite := away{p: p}

		// Test workspace.dialAudio (local daemon) against the same server.
		b := newBench(t, echo)
		b.inside.audioServe = func(_ string, w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "status", int(status.Load()))
		}
		localWS := b.workspace(t, "ws-7", "lease-1")
		localWS.daemon = daemon{base: "/workspaces/container/7/", token: "local-token"}
		b.docker.do(func() {
			b.docker.boxes[localWS.name] = &box{
				running: true,
				body:    map[string]any{"Labels": map[string]any{labelLease: "lease-1"}},
			}
		})

		for _, siteCase := range []struct {
			name string
			at   site
		}{
			{"away", remoteSite},
			{"workspace", localWS},
		} {
			for _, tc := range []struct {
				code          int
				wantPermanent bool
				wantEnd       audioBridgeEnd
			}{
				{http.StatusUnauthorized, true, audioEndedFailed},
				{http.StatusForbidden, true, audioEndedFailed},
				{http.StatusNotFound, true, audioEndedUnsupported},
				{http.StatusBadGateway, false, 0},
				{http.StatusServiceUnavailable, false, 0},
			} {
				status.Store(int32(tc.code))
				_, err := siteCase.at.dialAudio(t.Context(), "agent-cls")
				if err == nil {
					t.Fatalf("%s HTTP %d: expected error, got nil", siteCase.name, tc.code)
				}
				gotEnd, permanent := classifyAudioDialError(err)
				if permanent != tc.wantPermanent || (permanent && gotEnd != tc.wantEnd) {
					t.Fatalf("%s HTTP %d: classifyAudioDialError(%v) = (%v, %v), want (%v, %v)",
						siteCase.name, tc.code, err, gotEnd, permanent, tc.wantEnd, tc.wantPermanent)
				}
			}
		}
	})
}
