package adhoc

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	audioFrameOpen  byte = 0x01
	audioFrameData  byte = 0x02
	audioFrameClose byte = 0x03
	audioFrameReset byte = 0x04

	audioFrameHeaderLen = 5
	audioMaxPayload     = 32 * 1024
	audioMaxStreams     = 16

	audioWSReadLimit      = 64 * 1024
	audioWriteQueueSize   = 256
	audioStreamQueueSize  = 64
	audioWSWriteTimeout   = 10 * time.Second
	audioPingInterval     = 25 * time.Second
	audioPingTimeout      = 10 * time.Second
	audioDialTimeout      = 2 * time.Second
	audioDialPollInterval = 25 * time.Millisecond
	audioMaxResetReason   = 256
	audioStderrCap        = 4 * 1024
)

// errAudioUnsupported indicates the daemon or proxy answered HTTP 404 (older version without audio bridge).
var errAudioUnsupported = errors.New("audio bridge not supported")

func encodeAudioFrame(kind byte, streamID uint32, payload []byte) []byte {
	frame := make([]byte, audioFrameHeaderLen+len(payload))
	frame[0] = kind
	binary.BigEndian.PutUint32(frame[1:audioFrameHeaderLen], streamID)
	copy(frame[audioFrameHeaderLen:], payload)
	return frame
}

func decodeAudioFrame(raw []byte) (kind byte, streamID uint32, payload []byte, ok bool) {
	if len(raw) < audioFrameHeaderLen {
		return 0, 0, nil, false
	}
	return raw[0], binary.BigEndian.Uint32(raw[1:audioFrameHeaderLen]), raw[audioFrameHeaderLen:], true
}

// attachAudio keeps the multiplexed local audio bridge attached for agent while ctx is live.
// It degrades silently on HTTP 404 (older daemon/service) and reconnects with backoff on transient drops.
func attachAudio(ctx context.Context, at site, agent string, mic *micServer, onHint func(string)) {
	if at == nil || agent == "" || mic == nil {
		return
	}
	go runAudioBridge(ctx, at, agent, mic, onHint)
}

func runAudioBridge(ctx context.Context, at site, agent string, mic *micServer, onHint func(string)) {
	for try := 0; ctx.Err() == nil; {
		conn, err := at.dialAudio(ctx, agent)
		if ctx.Err() != nil {
			if conn != nil {
				_ = conn.CloseNow()
			}
			return
		}
		if err != nil {
			var refused final
			if errors.Is(err, errAudioUnsupported) || errors.Is(err, errGone) || errors.As(err, &refused) {
				return
			}
			wait := reconnects[min(try, len(reconnects)-1)]
			try++
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
			continue
		}
		try = 0
		conn.SetReadLimit(audioWSReadLimit)
		sess := newAudioClientSession(conn, mic, onHint)
		sess.run(ctx)
		if ctx.Err() != nil {
			return
		}
		wait := reconnects[0]
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
}

type audioClientSession struct {
	conn   *websocket.Conn
	mic    *micServer
	onHint func(string)

	ctx     context.Context
	cancel  context.CancelFunc
	writeCh chan []byte

	mu      sync.Mutex
	closed  bool
	streams map[uint32]*audioClientStream
}

func newAudioClientSession(conn *websocket.Conn, mic *micServer, onHint func(string)) *audioClientSession {
	ctx, cancel := context.WithCancel(context.Background())
	return &audioClientSession{
		conn:    conn,
		mic:     mic,
		onHint:  onHint,
		ctx:     ctx,
		cancel:  cancel,
		writeCh: make(chan []byte, audioWriteQueueSize),
		streams: make(map[uint32]*audioClientStream),
	}
}

func (s *audioClientSession) run(parent context.Context) {
	go func() {
		select {
		case <-parent.Done():
			s.close(websocket.StatusNormalClosure, "detached")
		case <-s.ctx.Done():
		}
	}()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		s.writeLoop()
	}()
	go func() {
		defer wg.Done()
		s.pingLoop()
	}()

	s.readLoop()
	s.close(websocket.StatusNormalClosure, "")
	wg.Wait()
}

func (s *audioClientSession) writeLoop() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case frame := <-s.writeCh:
			wctx, cancel := context.WithTimeout(s.ctx, audioWSWriteTimeout)
			err := s.conn.Write(wctx, websocket.MessageBinary, frame)
			cancel()
			if err != nil {
				s.close(websocket.StatusGoingAway, "write failed")
				return
			}
		}
	}
}

func (s *audioClientSession) pingLoop() {
	ticker := time.NewTicker(audioPingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			pctx, cancel := context.WithTimeout(s.ctx, audioPingTimeout)
			err := s.conn.Ping(pctx)
			cancel()
			if err != nil {
				s.close(websocket.StatusGoingAway, "ping timeout")
				return
			}
		}
	}
}

func (s *audioClientSession) readLoop() {
	for {
		msgType, raw, err := s.conn.Read(s.ctx)
		if err != nil {
			return
		}
		if msgType != websocket.MessageBinary {
			continue
		}
		kind, streamID, payload, ok := decodeAudioFrame(raw)
		if !ok || streamID == 0 {
			continue
		}
		switch kind {
		case audioFrameOpen:
			s.handleOpen(streamID)
		case audioFrameData:
			if len(payload) == 0 {
				continue
			}
			s.mu.Lock()
			st := s.streams[streamID]
			s.mu.Unlock()
			if st == nil {
				continue
			}
			if len(payload) > audioMaxPayload {
				st.abortAndReset("frame exceeds maximum payload")
				continue
			}
			st.deliverData(payload)
		case audioFrameClose:
			s.mu.Lock()
			st := s.streams[streamID]
			s.mu.Unlock()
			if st != nil {
				st.deliverClose()
			}
		case audioFrameReset:
			s.mu.Lock()
			st := s.streams[streamID]
			s.mu.Unlock()
			if st != nil {
				st.abortLocal()
			}
		}
	}
}

func (s *audioClientSession) handleOpen(streamID uint32) {
	s.mu.Lock()
	if s.closed || len(s.streams) >= audioMaxStreams {
		s.mu.Unlock()
		s.trySendFrame(encodeAudioFrame(audioFrameReset, streamID, []byte("too many audio streams")))
		return
	}
	if prev := s.streams[streamID]; prev != nil {
		delete(s.streams, streamID)
		go prev.abortLocal()
	}
	st := newAudioClientStream(streamID, s)
	s.streams[streamID] = st
	s.mu.Unlock()

	go st.dialAndPump()
}

func (s *audioClientSession) sendFrame(ctx context.Context, frame []byte) bool {
	select {
	case s.writeCh <- frame:
		return true
	case <-s.ctx.Done():
		return false
	case <-ctx.Done():
		return false
	}
}

func (s *audioClientSession) trySendFrame(frame []byte) {
	select {
	case s.writeCh <- frame:
	case <-s.ctx.Done():
	default:
	}
}

func (s *audioClientSession) removeStream(id uint32, st *audioClientStream) {
	s.mu.Lock()
	if s.streams[id] == st {
		delete(s.streams, id)
	}
	s.mu.Unlock()
}

func (s *audioClientSession) close(code websocket.StatusCode, reason string) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	streams := make([]*audioClientStream, 0, len(s.streams))
	for id, st := range s.streams {
		streams = append(streams, st)
		delete(s.streams, id)
	}
	s.mu.Unlock()

	s.cancel()
	if code != 0 {
		_ = s.conn.Close(code, reason)
	} else {
		_ = s.conn.CloseNow()
	}
	for _, st := range streams {
		st.abortLocal()
	}
}

type audioClientStream struct {
	id   uint32
	sess *audioClientSession

	ctx    context.Context
	cancel context.CancelFunc

	// toTCP is written and closed exclusively by audioClientSession.readLoop.
	toTCP       chan []byte
	toTCPClosed bool

	mu           sync.Mutex
	tcp          net.Conn
	localClosed  bool
	remoteClosed bool
	aborted      bool
}

func newAudioClientStream(id uint32, sess *audioClientSession) *audioClientStream {
	ctx, cancel := context.WithCancel(sess.ctx)
	return &audioClientStream{
		id:     id,
		sess:   sess,
		ctx:    ctx,
		cancel: cancel,
		toTCP:  make(chan []byte, audioStreamQueueSize),
	}
}

func (st *audioClientStream) deliverData(payload []byte) {
	if st.toTCPClosed {
		return
	}
	buf := append([]byte(nil), payload...)
	select {
	case st.toTCP <- buf:
	case <-st.ctx.Done():
	}
}

func (st *audioClientStream) deliverClose() {
	if st.toTCPClosed {
		return
	}
	st.toTCPClosed = true
	close(st.toTCP)
}

func (st *audioClientStream) dialAndPump() {
	conn, hint, err := st.sess.mic.dial(st.ctx)
	if err != nil {
		if hint != "" && st.sess.onHint != nil {
			st.sess.onHint(hint)
		}
		st.abortAndReset(err.Error())
		return
	}
	st.mu.Lock()
	if st.aborted {
		st.mu.Unlock()
		_ = conn.Close()
		return
	}
	st.tcp = conn
	st.mu.Unlock()

	go st.readLoop(conn)
	st.writeLoop(conn)
}

func (st *audioClientStream) readLoop(conn net.Conn) {
	buf := make([]byte, audioMaxPayload)
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			if !st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameData, st.id, buf[:n])) {
				st.abortLocal()
				return
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameClose, st.id, nil))
				st.markLocalClosed()
				return
			}
			if !st.isAborted() {
				st.abortAndReset("local mic-serve read failed")
			}
			return
		}
	}
}

func (st *audioClientStream) writeLoop(conn net.Conn) {
	for {
		select {
		case <-st.ctx.Done():
			return
		case chunk, ok := <-st.toTCP:
			if !ok {
				closeLocalTCPWrite(conn)
				st.markRemoteClosed()
				return
			}
			if err := writeAllLocalTCP(conn, chunk); err != nil {
				if !st.isAborted() {
					st.abortAndReset("local mic-serve write failed")
				}
				return
			}
		}
	}
}

func (st *audioClientStream) isAborted() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.aborted
}

func (st *audioClientStream) markLocalClosed() {
	st.mu.Lock()
	st.localClosed = true
	done := st.remoteClosed && !st.aborted
	if done {
		st.aborted = true
	}
	conn := st.tcp
	st.mu.Unlock()
	if done {
		st.cleanup(conn)
	}
}

func (st *audioClientStream) markRemoteClosed() {
	st.mu.Lock()
	st.remoteClosed = true
	done := st.localClosed && !st.aborted
	if done {
		st.aborted = true
	}
	conn := st.tcp
	st.mu.Unlock()
	if done {
		st.cleanup(conn)
	}
}

func (st *audioClientStream) abortLocal() {
	st.mu.Lock()
	already := st.aborted
	st.aborted = true
	conn := st.tcp
	st.mu.Unlock()
	if already {
		return
	}
	st.cleanup(conn)
}

func (st *audioClientStream) abortAndReset(reason string) {
	st.mu.Lock()
	already := st.aborted
	st.aborted = true
	conn := st.tcp
	st.mu.Unlock()
	if already {
		return
	}
	if len(reason) > audioMaxResetReason {
		reason = reason[:audioMaxResetReason]
	}
	st.sess.trySendFrame(encodeAudioFrame(audioFrameReset, st.id, []byte(reason)))
	st.cleanup(conn)
}

func (st *audioClientStream) cleanup(conn net.Conn) {
	st.cancel()
	if conn != nil {
		_ = conn.Close()
	}
	st.sess.removeStream(st.id, st)
}

type localCloseWriter interface {
	CloseWrite() error
}

func closeLocalTCPWrite(c net.Conn) {
	if cw, ok := c.(localCloseWriter); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = c.Close()
}

func writeAllLocalTCP(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

// micServer owns a lazily spawned local `agy mic-serve` child for one qits session,
// or dials workstation ANTIGRAVITY_MIC directly when set.
type micServer struct {
	env     platform.Env
	findAgy func(platform.Env) string // test seam; defaults to program.Find(env, "agy")

	mu     sync.Mutex
	closed bool
	child  *managedMicChild
}

type managedMicChild struct {
	cmd    *exec.Cmd
	addr   string
	stderr *boundedBuffer
	done   chan struct{}

	mu      sync.Mutex
	exitErr error
}

func newMicServer(env platform.Env) *micServer {
	return &micServer{
		env: env,
		findAgy: func(e platform.Env) string {
			return program.Find(e, "agy")
		},
	}
}

func (m *micServer) dial(ctx context.Context) (net.Conn, string, error) {
	if configured := strings.TrimSpace(m.env["ANTIGRAVITY_MIC"]); configured != "" {
		dialer := &net.Dialer{Timeout: audioDialTimeout}
		conn, err := dialer.DialContext(ctx, "tcp", configured)
		if err != nil {
			hint := fmt.Sprintf("voice unavailable: cannot reach ANTIGRAVITY_MIC (%s)", safetext.Line(configured))
			return nil, hint, err
		}
		return conn, "", nil
	}

	child, hint, err := m.ensureChild()
	if err != nil {
		return nil, hint, err
	}

	// Poll-dial briefly while the lazily spawned agy mic-serve binds its listener,
	// failing immediately if the child exits early (e.g. missing arecord/pw-record).
	deadline := time.Now().Add(audioDialTimeout)
	dialer := &net.Dialer{Timeout: 250 * time.Millisecond}
	for {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		select {
		case <-child.done:
			hint := formatMicChildHint(child.stderr.String(), child.err())
			return nil, hint, errors.New(hint)
		default:
		}
		conn, err := dialer.DialContext(ctx, "tcp", child.addr)
		if err == nil {
			return conn, "", nil
		}
		if time.Now().After(deadline) {
			hint := formatMicChildHint(child.stderr.String(), err)
			return nil, hint, err
		}
		select {
		case <-child.done:
			hint := formatMicChildHint(child.stderr.String(), child.err())
			return nil, hint, errors.New(hint)
		case <-time.After(audioDialPollInterval):
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
}

func (m *micServer) ensureChild() (*managedMicChild, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, "", errors.New("audio bridge closed")
	}
	if m.child != nil {
		select {
		case <-m.child.done:
			// Previous child died; spawn a fresh one for this OPEN.
			m.child = nil
		default:
			return m.child, "", nil
		}
	}
	agy := m.findAgy(m.env)
	if agy == "" {
		const hint = "voice unavailable: agy not found on PATH — install agy or run agy mic-serve and set ANTIGRAVITY_MIC"
		return nil, hint, errors.New(hint)
	}
	addr, err := reserveLoopbackAddr()
	if err != nil {
		return nil, "voice unavailable: could not allocate local audio port", err
	}
	cmd := exec.Command(agy, "mic-serve", "--addr", addr)
	envMap := ownEnv(m.env)
	delete(envMap, "ANTIGRAVITY_MIC")
	envMap["AGY_CLI_DISABLE_AUTO_UPDATE"] = "true"
	cmd.Env = envSlice(envMap)
	buf := newBoundedBuffer(audioStderrCap)
	cmd.Stdout = buf
	cmd.Stderr = buf
	if err := cmd.Start(); err != nil {
		hint := fmt.Sprintf("voice unavailable: could not start agy mic-serve (%s) — or set ANTIGRAVITY_MIC", safetext.Line(err.Error()))
		return nil, hint, err
	}
	child := &managedMicChild{
		cmd:    cmd,
		addr:   addr,
		stderr: buf,
		done:   make(chan struct{}),
	}
	go func() {
		werr := cmd.Wait()
		child.mu.Lock()
		child.exitErr = werr
		child.mu.Unlock()
		close(child.done)
	}()
	m.child = child
	return child, "", nil
}

func (m *micServer) close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	child := m.child
	m.child = nil
	m.mu.Unlock()

	if child == nil {
		return
	}
	select {
	case <-child.done:
		return
	default:
	}
	if child.cmd.Process != nil {
		_ = child.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-child.done:
			return
		case <-time.After(time.Second):
			_ = child.cmd.Process.Kill()
			<-child.done
		}
	}
}

func (c *managedMicChild) err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exitErr
}

func formatMicChildHint(stderr string, err error) string {
	line := firstUsefulLine(stderr)
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "unknown command") || strings.Contains(lower, "unknown flag") || strings.Contains(lower, "not a valid"):
		return "voice unavailable: update local agy for mic-serve, or run agy mic-serve on host and set ANTIGRAVITY_MIC"
	case line != "":
		return "voice unavailable: " + safetext.Line(line) + " (or set ANTIGRAVITY_MIC)"
	case err != nil:
		return "voice unavailable: agy mic-serve failed (" + safetext.Line(err.Error()) + ") — or set ANTIGRAVITY_MIC"
	default:
		return "voice unavailable: agy mic-serve exited — install alsa-utils/pw-record or set ANTIGRAVITY_MIC"
	}
}

func firstUsefulLine(text string) string {
	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "Error:")
		trimmed = strings.TrimSpace(trimmed)
		if len(trimmed) > 160 {
			trimmed = trimmed[:160]
		}
		return trimmed
	}
	return ""
}

func reserveLoopbackAddr() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr, nil
}

func envSlice(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	return out
}

type boundedBuffer struct {
	mu  sync.Mutex
	max int
	buf bytes.Buffer
}

func newBoundedBuffer(max int) *boundedBuffer {
	return &boundedBuffer{max: max}
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.max - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			b.buf.Write(p[:rem])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
