package adhoc

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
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

	// JETSKI-AUDIO/1 wire constants (matching /usr/local/bin/agy cli/audio/micwire).
	jetskiAudioProto       = "JETSKI-AUDIO/1"
	jetskiSpeakerMaxRate   = 384000
	jetskiMaxHelloLen      = 1024
	jetskiMaxErrReasonLen  = 235
	jetskiMaxFramePayload  = 1 << 20 // 1 MiB
	jetskiFrameHeaderLen   = 5
	jetskiFrameAudio       = byte('A') // 0x41
	jetskiFrameClear       = byte('C') // 0x43
	audioMicChunkSize      = 1280      // 40ms at 16 kHz mono s16le
	audioClassifyWindow    = 150 * time.Millisecond
	audioHelloReadTimeout  = 3 * time.Second
	audioMicProbeTimeout   = 250 * time.Millisecond
	audioPlayProbeTimeout  = 120 * time.Millisecond
	audioWinMMReadyTimeout = 10 * time.Second
)

const (
	// audioSupersededHint is shown in the header when another session claims audio for the active agent.
	audioSupersededHint = "audio moved to another session — select this agent in F3 to reclaim"
	// audioDisconnectedHint is shown when the audio bridge exhausts bounded reconnect attempts after a drop.
	audioDisconnectedHint = "voice audio disconnected"
)

// audioReconnectSchedule is the bounded retry schedule after an unexpected audio WebSocket drop:
// immediate 0ms re-dial followed by 500ms, 1s, 2s, 4s, 4s (11.5s total backoff across 6 attempts).
var audioReconnectSchedule = []time.Duration{
	0,
	500 * time.Millisecond,
	1 * time.Second,
	2 * time.Second,
	4 * time.Second,
	4 * time.Second,
}

// audioReconnectResetAfter is how long a session with no binary audio traffic must remain open
// before resetting the reconnect backoff counter.
var audioReconnectResetAfter = 2 * time.Second

// errAudioUnsupported indicates the daemon or proxy answered HTTP 404 (older version without audio bridge).
var errAudioUnsupported = errors.New("audio bridge not supported")

// audioBridgeEnd classifies why runAudioBridgeDetailed exited.
type audioBridgeEnd int

const (
	audioEndedCanceled audioBridgeEnd = iota
	audioEndedSuperseded
	audioEndedRemoved
	audioEndedUnsupported
	audioEndedFailed
	audioEndedDisconnected
)

const voiceControlTimeout = 5 * time.Second

// isPermanentAudioHTTPStatus reports whether an HTTP handshake status code from the audio
// bridge endpoint is permanent (non-retryable 4xx, excluding 408 Request Timeout and 429 Too Many Requests).
func isPermanentAudioHTTPStatus(status int) bool {
	return status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooManyRequests
}

// classifyAudioDialError classifies a dialAudio failure as permanent (non-retryable) or transient.
func classifyAudioDialError(err error) (audioBridgeEnd, bool) {
	if errors.Is(err, errAudioUnsupported) {
		return audioEndedUnsupported, true
	}
	var refused final
	if errors.Is(err, errGone) || errors.As(err, &refused) {
		return audioEndedFailed, true
	}
	var fail *failure.Error
	if errors.As(err, &fail) {
		if fail.Status == http.StatusNotFound {
			return audioEndedUnsupported, true
		}
		if isPermanentAudioHTTPStatus(fail.Status) {
			return audioEndedFailed, true
		}
	}
	if end, terminal := classifyTerminalAudioClose(err); terminal {
		return end, true
	}
	return 0, false
}

// classifyTerminalAudioClose reports whether err is a server-initiated terminal WebSocket close
// that must stop the audio bridge from reconnecting:
//   - 1000 "superseded": another client (e.g. browser Voice Live or another CLI) claimed audio.
//   - 1001 "agent removed": the agent was removed or the daemon audio bridge was closed.
//   - 1008 Policy Violation / 4401 / 4403 / 4404: permanent auth/policy/missing-agent close.
//
// All other close codes/reasons (including 1001 "server shutting down", 1001 "request ended",
// 1001 "write failed", 1001 "ping timeout", 1000 "", 1006 abnormal closure) and transport errors
// are transient and should reconnect.
func classifyTerminalAudioClose(err error) (audioBridgeEnd, bool) {
	var ce websocket.CloseError
	if !errors.As(err, &ce) {
		return 0, false
	}
	switch {
	case ce.Code == websocket.StatusNormalClosure && ce.Reason == "superseded":
		return audioEndedSuperseded, true
	case ce.Code == websocket.StatusGoingAway && ce.Reason == "agent removed":
		return audioEndedRemoved, true
	case ce.Code == websocket.StatusPolicyViolation:
		return audioEndedFailed, true
	case ce.Code == 4401 || ce.Code == 4403:
		return audioEndedFailed, true
	case ce.Code == 4404:
		return audioEndedUnsupported, true
	default:
		return 0, false
	}
}

func defaultAudioWait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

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

// parseSpeakerHello parses "JETSKI-AUDIO/1 speaker rate=<N>" (without trailing newline).
func parseSpeakerHello(line string) (int, error) {
	line = strings.TrimRight(line, "\r\n")
	fields := strings.Fields(line)
	if len(fields) != 3 || fields[0] != jetskiAudioProto || fields[1] != "speaker" || !strings.HasPrefix(fields[2], "rate=") {
		return 0, errors.New("invalid speaker hello")
	}
	rateStr := strings.TrimPrefix(fields[2], "rate=")
	rate, err := strconv.Atoi(rateStr)
	if err != nil || rate < 1 || rate > jetskiSpeakerMaxRate {
		return 0, errors.New("invalid speaker rate")
	}
	return rate, nil
}

func formatJetskiErr(reason string) []byte {
	clean := strings.TrimSpace(safetext.Line(reason))
	if clean == "" {
		clean = "audio unavailable"
	}
	clean = truncateUTF8Bytes(clean, jetskiMaxErrReasonLen)
	return []byte(jetskiAudioProto + " ERR " + clean + "\n")
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// attachAudio keeps the multiplexed local audio bridge attached for agent while ctx is live.
// It degrades silently on HTTP 404 (older daemon/service) and reconnects with backoff on transient drops.
func attachAudio(ctx context.Context, at site, agent string, mic *micServer, onHint func(string)) {
	if at == nil || agent == "" || mic == nil {
		return
	}
	go runAudioBridge(ctx, at, agent, mic, onHint)
}

func runAudioBridge(ctx context.Context, at site, agent string, mic *micServer, onHint func(string)) bool {
	end := runAudioBridgeDetailed(ctx, at, agent, mic, nil, onHint)
	switch end {
	case audioEndedSuperseded:
		if onHint != nil {
			onHint(audioSupersededHint)
		}
		return true
	case audioEndedDisconnected:
		if onHint != nil {
			onHint(audioDisconnectedHint)
		}
		return false
	default:
		return false
	}
}

func runAudioBridgeDetailed(ctx context.Context, at site, agent string, mic *micServer, onReady func(), onHint func(string)) audioBridgeEnd {
	retained := newRetainedAudio()
	defer retained.closeAll()

	schedule := mic.backoffSchedule()
	resetAfter := mic.resetAfter()

	notifiedReady := false
	haveConnected := false
	attempt := 0

	for ctx.Err() == nil {
		conn, err := at.dialAudio(ctx, agent)
		if ctx.Err() != nil {
			if conn != nil {
				_ = conn.CloseNow()
			}
			return audioEndedCanceled
		}
		if err != nil {
			if end, permanent := classifyAudioDialError(err); permanent {
				return end
			}
			// On an initial dial failure (before ever connecting), skip the 0ms immediate entry
			// because we just attempted to dial.
			if !haveConnected && attempt == 0 && len(schedule) > 1 && schedule[0] == 0 {
				attempt = 1
			}
			if attempt >= len(schedule) {
				if haveConnected {
					return audioEndedDisconnected
				}
				return audioEndedFailed
			}
			wait := schedule[attempt]
			attempt++
			if !mic.wait(ctx, wait) {
				return audioEndedCanceled
			}
			continue
		}

		haveConnected = true
		if !notifiedReady {
			notifiedReady = true
			if onReady != nil {
				onReady()
			}
		}

		startedAt := mic.now()
		conn.SetReadLimit(audioWSReadLimit)
		sess := newAudioClientSession(conn, mic, retained, onHint)
		err = sess.run(ctx)
		if ctx.Err() != nil {
			return audioEndedCanceled
		}
		if end, terminal := classifyTerminalAudioClose(err); terminal {
			return end
		}

		// Reset the reconnect backoff budget when the session exchanged audio frames or stayed
		// open stably, while letting rapid empty accept-then-drop flaps exhaust cleanly.
		if sess.hadTraffic() || mic.now().Sub(startedAt) >= resetAfter {
			attempt = 0
		}
		if attempt >= len(schedule) {
			return audioEndedDisconnected
		}
		wait := schedule[attempt]
		attempt++
		if !mic.wait(ctx, wait) {
			return audioEndedCanceled
		}
	}
	return audioEndedCanceled
}

// sendVoiceControl writes a voice slash command (e.g. "/voice live\r" or "/voice stop\r")
// to an agent's terminal over a short-lived control WebSocket without sending any resize
// frame so active viewers' PTY dimensions are never altered.
func sendVoiceControl(ctx context.Context, at site, agent, command, text string) error {
	if at == nil || agent == "" || text == "" {
		return nil
	}
	if w, ok := at.(*workspace); ok {
		liveCmd, running, err := w.harness(ctx, agent)
		if err == nil {
			if !running || liveCmd == "" {
				return nil
			}
			command = liveCmd
		}
		if command == "" {
			return nil
		}
	}
	socket, err := at.dial(ctx, agent, command)
	if err != nil {
		return err
	}
	defer socket.CloseNow()
	stopClose := context.AfterFunc(ctx, func() { _ = socket.CloseNow() })
	defer stopClose()
	raw, err := json.Marshal(map[string]any{"type": "data", "data": text})
	if err != nil {
		return err
	}
	if err := socket.Write(ctx, websocket.MessageText, raw); err != nil {
		return err
	}
	reason := "voice control"
	if strings.Contains(text, "stop") {
		reason = "voice stop"
	}
	_ = socket.Close(websocket.StatusNormalClosure, reason)
	return nil
}

// micSink receives PCM chunks and completion events from a persistentMic while a
// WebSocket mic stream is attached.
type micSink struct {
	ctx    context.Context
	onData func([]byte) bool
	onDone func(eof bool, err error)
}

// persistentMic owns one open local micCapture and its single reader goroutine across
// transient WebSocket reconnects. While no WebSocket stream is attached (sink == nil),
// captured PCM is drained cleanly so the capture pipeline never stalls or deadlocks.
type persistentMic struct {
	cap    micCapture
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	sink   *micSink
	closed bool
	ended  bool
	eof    bool
	err    error
}

func startPersistentMic(cap micCapture, initialSink *micSink) *persistentMic {
	ctx, cancel := context.WithCancel(context.Background())
	pm := &persistentMic{
		cap:    cap,
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		sink:   initialSink,
	}
	go pm.readLoop()
	return pm
}

func (pm *persistentMic) readLoop() {
	defer close(pm.done)
	defer func() { _ = pm.cap.Close() }()

	buf := make([]byte, audioMicChunkSize)
	for {
		n, rerr := pm.cap.Read(buf)
		if n > 0 {
			if pm.ctx.Err() != nil {
				return
			}
			pm.mu.Lock()
			sink := pm.sink
			pm.mu.Unlock()
			if sink != nil && sink.ctx.Err() == nil {
				_ = sink.onData(buf[:n])
			}
		}
		if rerr != nil {
			if pm.ctx.Err() != nil {
				return
			}
			eof := errors.Is(rerr, io.EOF)
			var outErr error
			if !eof {
				outErr = rerr
			}
			pm.mu.Lock()
			pm.ended = true
			pm.eof = eof
			pm.err = outErr
			sink := pm.sink
			pm.sink = nil
			pm.mu.Unlock()
			if sink != nil {
				sink.onDone(eof, outErr)
			}
			return
		}
	}
}

func (pm *persistentMic) attach(sink *micSink) bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.closed || pm.ended || pm.sink != nil {
		return false
	}
	pm.sink = sink
	return true
}

func (pm *persistentMic) detach(sink *micSink) {
	pm.mu.Lock()
	if pm.sink == sink {
		pm.sink = nil
	}
	pm.mu.Unlock()
}

func (pm *persistentMic) close() {
	pm.mu.Lock()
	already := pm.closed
	pm.closed = true
	pm.sink = nil
	pm.mu.Unlock()
	if !already {
		pm.cancel()
		_ = pm.cap.Close()
	}
	<-pm.done
}

// retainedAudio keeps local native microphone capture and speaker playback streams open
// across transient WebSocket drops within a single runAudioBridgeDetailed lifecycle, and
// closes them cleanly on terminal exit or explicit stream termination.
type retainedAudio struct {
	mu          sync.Mutex
	closed      bool
	mic         *persistentMic
	speaker     speakerPlayer
	speakerRate int
}

func newRetainedAudio() *retainedAudio {
	return &retainedAudio{}
}

func (r *retainedAudio) acquireMic(ctx context.Context, m *micServer, sink *micSink) (pm *persistentMic, managed bool, fallbackAgy bool, hint string, err error) {
	var deadPM *persistentMic
	if r != nil {
		r.mu.Lock()
		if !r.closed && r.mic != nil {
			if r.mic.attach(sink) {
				existing := r.mic
				r.mu.Unlock()
				return existing, true, false, "", nil
			}
			r.mic.mu.Lock()
			dead := r.mic.ended || r.mic.closed
			r.mic.mu.Unlock()
			if dead {
				deadPM = r.mic
				r.mic = nil
			}
		}
		r.mu.Unlock()
	}
	if deadPM != nil {
		<-deadPM.done
	}

	cap, openHint, openErr := m.openMic(ctx)
	if openErr != nil {
		if ctx.Err() != nil {
			return nil, false, false, "", ctx.Err()
		}
		if m.findAgy(m.env) != "" && m.openMicFn == nil {
			return nil, false, true, "", nil
		}
		return nil, false, false, openHint, openErr
	}

	pm = startPersistentMic(cap, sink)
	if r == nil {
		return pm, false, false, "", nil
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		pm.close()
		return nil, false, false, "", context.Canceled
	}
	if r.mic == nil {
		r.mic = pm
		r.mu.Unlock()
		return pm, true, false, "", nil
	}
	r.mu.Unlock()
	return pm, false, false, "", nil
}

func (r *retainedAudio) closeMic(pm *persistentMic) {
	if pm == nil {
		return
	}
	if r != nil {
		r.mu.Lock()
		if r.mic == pm {
			r.mic = nil
		}
		r.mu.Unlock()
	}
	pm.close()
}

func (r *retainedAudio) acquireSpeaker(ctx context.Context, m *micServer, rate int) (speakerPlayer, string, error) {
	var stale speakerPlayer
	if r != nil {
		r.mu.Lock()
		if !r.closed && r.speaker != nil {
			if r.speakerRate == rate {
				p := r.speaker
				r.speaker = nil
				r.speakerRate = 0
				r.mu.Unlock()
				return p, "", nil
			}
			stale = r.speaker
			r.speaker = nil
			r.speakerRate = 0
		}
		r.mu.Unlock()
	}
	if stale != nil {
		_ = stale.Close(false)
	}
	return m.openSpeaker(ctx, rate)
}

func (r *retainedAudio) parkSpeaker(rate int, p speakerPlayer) {
	if p == nil {
		return
	}
	if r == nil {
		_ = p.Close(false)
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		_ = p.Close(false)
		return
	}
	prev := r.speaker
	r.speaker = p
	r.speakerRate = rate
	r.mu.Unlock()
	if prev != nil && prev != p {
		_ = prev.Close(false)
	}
}

func (r *retainedAudio) closeAll() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.closed = true
	pm := r.mic
	r.mic = nil
	sp := r.speaker
	r.speaker = nil
	r.speakerRate = 0
	r.mu.Unlock()

	if pm != nil {
		pm.close()
	}
	if sp != nil {
		_ = sp.Close(false)
	}
}

type audioClientSession struct {
	conn     *websocket.Conn
	mic      *micServer
	retained *retainedAudio
	onHint   func(string)

	ctx      context.Context
	cancel   context.CancelFunc
	writeCh  chan []byte
	traffic  atomic.Bool
	streamWG sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	closeErr error
	streams  map[uint32]*audioClientStream
}

func newAudioClientSession(conn *websocket.Conn, mic *micServer, retained *retainedAudio, onHint func(string)) *audioClientSession {
	ctx, cancel := context.WithCancel(context.Background())
	return &audioClientSession{
		conn:     conn,
		mic:      mic,
		retained: retained,
		onHint:   onHint,
		ctx:      ctx,
		cancel:   cancel,
		writeCh:  make(chan []byte, audioWriteQueueSize),
		streams:  make(map[uint32]*audioClientStream),
	}
}

func (s *audioClientSession) hadTraffic() bool {
	return s.traffic.Load()
}

func (s *audioClientSession) recordCloseErr(err error) {
	if err == nil {
		return
	}
	var ce websocket.CloseError
	if !errors.As(err, &ce) {
		return
	}
	s.mu.Lock()
	if s.closeErr == nil {
		s.closeErr = err
	}
	s.mu.Unlock()
}

func (s *audioClientSession) run(parent context.Context) error {
	stopParent := context.AfterFunc(parent, func() {
		s.close(websocket.StatusNormalClosure, "detached")
	})
	defer stopParent()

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

	err := s.readLoop()
	s.close(websocket.StatusNormalClosure, "")
	wg.Wait()
	s.streamWG.Wait()

	var ce websocket.CloseError
	if !errors.As(err, &ce) {
		s.mu.Lock()
		recorded := s.closeErr
		s.mu.Unlock()
		if recorded != nil {
			return recorded
		}
	}
	return err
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
				s.recordCloseErr(err)
				s.close(websocket.StatusGoingAway, "write failed")
				return
			}
			s.traffic.Store(true)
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
				s.recordCloseErr(err)
				s.close(websocket.StatusGoingAway, "ping timeout")
				return
			}
		}
	}
}

func (s *audioClientSession) readLoop() error {
	for {
		msgType, raw, err := s.conn.Read(s.ctx)
		if err != nil {
			s.recordCloseErr(err)
			return err
		}
		if msgType != websocket.MessageBinary {
			continue
		}
		kind, streamID, payload, ok := decodeAudioFrame(raw)
		if !ok || streamID == 0 {
			continue
		}
		s.traffic.Store(true)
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
				st.abortByReset()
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
	s.streamWG.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.streamWG.Done()
		st.serve()
	}()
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

	resetByRemote atomic.Bool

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

func (st *audioClientStream) reportHint(hint string) {
	if hint != "" && st.sess.onHint != nil {
		st.sess.onHint(hint)
	}
}

// serve dispatches one incoming OPEN stream:
//  1. Explicit ANTIGRAVITY_MIC env var -> dial raw TCP directly.
//  2. Built-in JETSKI-AUDIO/1 native handler (Linux/WSLg/Windows/macOS), with optional
//     fallback to local `agy mic-serve` if no native backend is available or all fail.
func (st *audioClientStream) serve() {
	mic := st.sess.mic
	if configured := strings.TrimSpace(mic.env["ANTIGRAVITY_MIC"]); configured != "" {
		st.dialAndPumpExternal(configured)
		return
	}
	// If no native audio backend is available on PATH (and no test seam is set) but `agy` IS
	// present, fall back directly to managed `agy mic-serve` as raw TCP.
	if !mic.shouldHandleNatively() && mic.findAgy(mic.env) != "" {
		st.dialAndPumpManagedAgy(nil)
		return
	}
	st.serveNative()
}

func (st *audioClientStream) serveNative() {
	classify := st.sess.mic.classifyTimeout
	if classify <= 0 {
		classify = audioClassifyWindow
	}
	timer := time.NewTimer(classify)
	defer timer.Stop()

	select {
	case <-st.ctx.Done():
		st.abortLocal()
		return
	case chunk, ok := <-st.toTCP:
		if !ok {
			st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameClose, st.id, nil))
			st.abortLocal()
			return
		}
		st.serveSpeaker(chunk)
	case <-timer.C:
		st.serveMic()
	}
}

func (st *audioClientStream) serveMic() {
	mic := st.sess.mic
	openCtx, cancelOpen := context.WithCancel(st.ctx)
	defer cancelOpen()

	sinkCtx, cancelSink := context.WithCancel(st.ctx)
	defer cancelSink()

	type micOutcome struct {
		eof  bool
		hint string
		err  error
	}
	micDone := make(chan micOutcome, 1)
	sink := &micSink{
		ctx: sinkCtx,
		onData: func(pcm []byte) bool {
			return st.sess.sendFrame(sinkCtx, encodeAudioFrame(audioFrameData, st.id, pcm))
		},
		onDone: func(eof bool, err error) {
			var out micOutcome
			if eof {
				out = micOutcome{eof: true}
			} else if err != nil {
				out = micOutcome{
					hint: "voice unavailable: microphone capture failed (" + safetext.Line(err.Error()) + ")",
					err:  err,
				}
			}
			select {
			case micDone <- out:
			default:
			}
		},
	}

	type acquireResult struct {
		pm          *persistentMic
		managed     bool
		fallbackAgy bool
		hint        string
		err         error
	}
	acquiredCh := make(chan acquireResult, 1)
	go func() {
		pm, managed, fallbackAgy, hint, err := st.sess.retained.acquireMic(openCtx, mic, sink)
		acquiredCh <- acquireResult{
			pm:          pm,
			managed:     managed,
			fallbackAgy: fallbackAgy,
			hint:        hint,
			err:         err,
		}
	}()

	var res acquireResult
	select {
	case res = <-acquiredCh:
	case <-st.ctx.Done():
		cancelOpen()
		cancelSink()
		res = <-acquiredCh
		if res.pm != nil {
			res.pm.detach(sink)
			if st.resetByRemote.Load() || !res.managed {
				st.sess.retained.closeMic(res.pm)
			}
		}
		st.abortLocal()
		return
	case chunk, ok := <-st.toTCP:
		cancelOpen()
		cancelSink()
		res = <-acquiredCh
		if res.pm != nil {
			st.sess.retained.closeMic(res.pm)
		}
		if !ok {
			st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameClose, st.id, nil))
			st.abortLocal()
			return
		}
		st.serveSpeaker(chunk)
		return
	}

	if res.fallbackAgy {
		cancelSink()
		st.dialAndPumpManagedAgy(nil)
		return
	}
	if res.err != nil {
		cancelSink()
		if st.ctx.Err() == nil {
			st.reportHint(res.hint)
			st.abortAndReset(res.err.Error())
		} else {
			st.abortLocal()
		}
		return
	}

	for {
		select {
		case <-st.ctx.Done():
			cancelSink()
			res.pm.detach(sink)
			if st.resetByRemote.Load() || !res.managed {
				st.sess.retained.closeMic(res.pm)
			}
			st.abortLocal()
			return
		case out := <-micDone:
			cancelSink()
			st.sess.retained.closeMic(res.pm)
			if out.err != nil {
				st.reportHint(out.hint)
				st.abortAndReset(out.err.Error())
				return
			}
			if out.eof {
				st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameClose, st.id, nil))
			}
			st.abortLocal()
			return
		case chunk, ok := <-st.toTCP:
			cancelSink()
			st.sess.retained.closeMic(res.pm)
			if !ok {
				st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameClose, st.id, nil))
				st.abortLocal()
				return
			}
			// Jitter safety: a speaker hello arrived after the 150ms classification window.
			st.serveSpeaker(chunk)
			return
		}
	}
}

func (st *audioClientStream) serveSpeaker(initial []byte) {
	// Buffer incoming bytes until the '\n'-terminated JETSKI-AUDIO/1 speaker hello line.
	buf := append([]byte(nil), initial...)
	deadline := time.NewTimer(audioHelloReadTimeout)
	defer deadline.Stop()

	var helloLine string
	var leftover []byte
	for {
		if idx := bytes.IndexByte(buf, '\n'); idx >= 0 {
			helloLine = string(buf[:idx])
			leftover = append([]byte(nil), buf[idx+1:]...)
			break
		}
		if len(buf) > jetskiMaxHelloLen {
			st.sendSpeakerErrAndClose("speaker hello too long", "")
			return
		}
		select {
		case <-st.ctx.Done():
			st.abortLocal()
			return
		case <-deadline.C:
			st.sendSpeakerErrAndClose("speaker hello timeout", "")
			return
		case chunk, ok := <-st.toTCP:
			if !ok {
				st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameClose, st.id, nil))
				st.abortLocal()
				return
			}
			buf = append(buf, chunk...)
		}
	}

	rate, err := parseSpeakerHello(helloLine)
	if err != nil {
		st.sendSpeakerErrAndClose(err.Error(), "")
		return
	}

	mic := st.sess.mic
	player, hint, err := st.sess.retained.acquireSpeaker(st.ctx, mic, rate)
	if err != nil {
		if st.ctx.Err() != nil {
			st.abortLocal()
			return
		}
		// Optional fallback to managed `agy mic-serve` if present on PATH.
		if mic.findAgy(mic.env) != "" && mic.openSpeakerFn == nil {
			replay := make([]byte, 0, len(helloLine)+1+len(leftover))
			replay = append(replay, helloLine...)
			replay = append(replay, '\n')
			replay = append(replay, leftover...)
			st.dialAndPumpManagedAgy(replay)
			return
		}
		st.sendSpeakerErrAndClose(err.Error(), hint)
		return
	}

	drainOnClose := false
	closePlayer := false
	defer func() {
		if drainOnClose {
			_ = player.Close(true)
		} else if closePlayer || st.resetByRemote.Load() {
			_ = player.Close(false)
		} else {
			st.sess.retained.parkSpeaker(rate, player)
		}
		st.abortLocal()
	}()

	if !st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameData, st.id, []byte(jetskiAudioProto+" OK\n"))) {
		return
	}

	// Parse and dispatch 5-byte LITTLE-ENDIAN micwire frames from leftover + st.toTCP.
	frameBuf := leftover
	processFrames := func() bool {
		off := 0
		for len(frameBuf)-off >= jetskiFrameHeaderLen {
			ft := frameBuf[off]
			fl := binary.LittleEndian.Uint32(frameBuf[off+1 : off+jetskiFrameHeaderLen])
			if fl > jetskiMaxFramePayload {
				closePlayer = true
				st.sendSpeakerErrAndClose("frame payload exceeds 1 MiB", "")
				return false
			}
			if ft != jetskiFrameAudio && ft != jetskiFrameClear {
				closePlayer = true
				st.sendSpeakerErrAndClose(fmt.Sprintf("unknown frame type 0x%02x", ft), "")
				return false
			}
			if ft == jetskiFrameClear && fl != 0 {
				closePlayer = true
				st.sendSpeakerErrAndClose("invalid clear frame length", "")
				return false
			}
			total := jetskiFrameHeaderLen + int(fl)
			if len(frameBuf)-off < total {
				break
			}
			payload := frameBuf[off+jetskiFrameHeaderLen : off+total]
			off += total

			switch ft {
			case jetskiFrameAudio:
				if err := player.WritePCM(payload); err != nil {
					closePlayer = true
					if st.ctx.Err() == nil {
						hint := "voice unavailable: speaker playback failed (" + safetext.Line(err.Error()) + ")"
						st.sendSpeakerErrAndClose(err.Error(), hint)
					}
					return false
				}
			case jetskiFrameClear:
				if err := player.Clear(); err != nil {
					closePlayer = true
					if st.ctx.Err() == nil {
						hint := "voice unavailable: speaker clear failed (" + safetext.Line(err.Error()) + ")"
						st.sendSpeakerErrAndClose(err.Error(), hint)
					}
					return false
				}
			}
		}
		if off > 0 {
			if off == len(frameBuf) {
				frameBuf = frameBuf[:0]
			} else {
				copy(frameBuf, frameBuf[off:])
				frameBuf = frameBuf[:len(frameBuf)-off]
			}
		}
		return true
	}

	if !processFrames() {
		return
	}
	for {
		if st.ctx.Err() != nil {
			return
		}
		select {
		case <-st.ctx.Done():
			return
		case chunk, ok := <-st.toTCP:
			if !ok {
				drainOnClose = true
				st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameClose, st.id, nil))
				return
			}
			frameBuf = append(frameBuf, chunk...)
			if !processFrames() {
				return
			}
		}
	}
}

func (st *audioClientStream) sendSpeakerErrAndClose(reason, hint string) {
	st.reportHint(hint)
	st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameData, st.id, formatJetskiErr(reason)))
	st.sess.sendFrame(st.ctx, encodeAudioFrame(audioFrameClose, st.id, nil))
	st.abortLocal()
}

func (st *audioClientStream) dialAndPumpExternal(addr string) {
	dialer := &net.Dialer{Timeout: audioDialTimeout}
	conn, err := dialer.DialContext(st.ctx, "tcp", addr)
	if err != nil {
		st.reportHint(fmt.Sprintf("voice unavailable: cannot reach ANTIGRAVITY_MIC (%s)", safetext.Line(addr)))
		st.abortAndReset(err.Error())
		return
	}
	st.pumpRawTCP(conn, nil)
}

func (st *audioClientStream) dialAndPumpManagedAgy(initialWrite []byte) {
	conn, hint, err := st.sess.mic.dialManagedAgy(st.ctx)
	if err != nil {
		st.reportHint(hint)
		st.abortAndReset(err.Error())
		return
	}
	st.pumpRawTCP(conn, initialWrite)
}

func (st *audioClientStream) pumpRawTCP(conn net.Conn, initialWrite []byte) {
	st.mu.Lock()
	if st.aborted {
		st.mu.Unlock()
		_ = conn.Close()
		return
	}
	st.tcp = conn
	st.mu.Unlock()

	if len(initialWrite) > 0 {
		if err := writeAllLocalTCP(conn, initialWrite); err != nil {
			if !st.isAborted() {
				st.abortAndReset("local mic-serve write failed")
			}
			return
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		st.readLoop(conn)
	}()
	st.writeLoop(conn)
	<-done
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

func (st *audioClientStream) abortByReset() {
	st.resetByRemote.Store(true)
	st.abortLocal()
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

// micServer owns workstation audio handling for one qits session:
// - dials workstation ANTIGRAVITY_MIC directly when explicitly set,
// - otherwise serves JETSKI-AUDIO/1 natively using workstation audio backends (Linux/WSLg/Windows/macOS),
// - optionally falls back to a lazily spawned `agy mic-serve` if no native backend works and `agy` is on PATH.
type micServer struct {
	env platform.Env

	// Test seams and tunable timeouts (zero values use production defaults).
	classifyTimeout     time.Duration
	micProbeTimeout     time.Duration
	playProbeTimeout    time.Duration
	winmmReadyTimeout   time.Duration
	reconnectSchedule   []time.Duration
	reconnectResetAfter time.Duration
	waitFn              func(context.Context, time.Duration) bool
	nowFn               func() time.Time
	findAgy             func(platform.Env) string
	findProgram         func(platform.Env, string) string
	pathExists          func(string) bool
	isWSL               func(platform.Env) bool
	goos                string
	openMicFn           func(context.Context) (micCapture, string, error)
	openSpeakerFn       func(context.Context, int) (speakerPlayer, string, error)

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
		findProgram: func(e platform.Env, name string) string {
			return program.Find(e, name)
		},
		pathExists: func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		},
		isWSL: detectWSLEnv,
	}
}

func (m *micServer) backoffSchedule() []time.Duration {
	if m != nil && len(m.reconnectSchedule) > 0 {
		return m.reconnectSchedule
	}
	return audioReconnectSchedule
}

func (m *micServer) resetAfter() time.Duration {
	if m != nil && m.reconnectResetAfter > 0 {
		return m.reconnectResetAfter
	}
	return audioReconnectResetAfter
}

func (m *micServer) wait(ctx context.Context, d time.Duration) bool {
	if m != nil && m.waitFn != nil {
		return m.waitFn(ctx, d)
	}
	return defaultAudioWait(ctx, d)
}

func (m *micServer) now() time.Time {
	if m != nil && m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

func (m *micServer) findBin(name string) string {
	if m.findProgram != nil {
		return m.findProgram(m.env, name)
	}
	return program.Find(m.env, name)
}

func (m *micServer) exists(p string) bool {
	if m.pathExists != nil {
		return m.pathExists(p)
	}
	_, err := os.Stat(p)
	return err == nil
}

func (m *micServer) runningWSL() bool {
	if m.isWSL != nil {
		return m.isWSL(m.env)
	}
	return detectWSLEnv(m.env)
}

func (m *micServer) shouldHandleNatively() bool {
	if m.openMicFn != nil || m.openSpeakerFn != nil {
		return true
	}
	return m.hasAnyNativeBackend()
}

func (m *micServer) dialManagedAgy(ctx context.Context) (net.Conn, string, error) {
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
		const hint = "voice unavailable: no local audio backend found — install pipewire/pulseaudio-utils/alsa-utils/sox or set ANTIGRAVITY_MIC"
		return nil, hint, errors.New(hint)
	}
	addr, err := reserveLoopbackAddr()
	if err != nil {
		return nil, "voice unavailable: could not allocate local audio port", err
	}
	cmd := exec.Command(agy, "mic-serve", "--addr", addr)
	envMap, _, _ := m.prepareAudioEnv()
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
