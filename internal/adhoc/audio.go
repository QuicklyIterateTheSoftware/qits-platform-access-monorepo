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
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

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
)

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
)

const voiceControlTimeout = 5 * time.Second

// isTerminalAudioClose reports whether err is a server-initiated terminal WebSocket close
// that should stop the audio bridge from reconnecting.
//   - 1000 "superseded": another client (e.g. browser Voice Live or another CLI) claimed audio.
//   - 1001 "agent removed": the agent was removed or the daemon is shutting down.
//
// All other close codes/reasons and transport errors are transient and should reconnect.
func isTerminalAudioClose(err error) (superseded, terminal bool) {
	var ce websocket.CloseError
	if !errors.As(err, &ce) {
		return false, false
	}
	switch {
	case ce.Code == websocket.StatusNormalClosure && ce.Reason == "superseded":
		return true, true
	case ce.Code == websocket.StatusGoingAway && ce.Reason == "agent removed":
		return false, true
	default:
		return false, false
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
	if end == audioEndedSuperseded {
		if onHint != nil {
			onHint(audioSupersededHint)
		}
		return true
	}
	return false
}

func runAudioBridgeDetailed(ctx context.Context, at site, agent string, mic *micServer, onReady func(), onHint func(string)) audioBridgeEnd {
	notifiedReady := false
	for try := 0; ctx.Err() == nil; {
		conn, err := at.dialAudio(ctx, agent)
		if ctx.Err() != nil {
			if conn != nil {
				_ = conn.CloseNow()
			}
			return audioEndedCanceled
		}
		if err != nil {
			if errors.Is(err, errAudioUnsupported) {
				return audioEndedUnsupported
			}
			var refused final
			if errors.Is(err, errGone) || errors.As(err, &refused) {
				return audioEndedFailed
			}
			wait := reconnects[min(try, len(reconnects)-1)]
			try++
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return audioEndedCanceled
			}
			continue
		}
		try = 0
		if !notifiedReady {
			notifiedReady = true
			if onReady != nil {
				onReady()
			}
		}
		conn.SetReadLimit(audioWSReadLimit)
		sess := newAudioClientSession(conn, mic, onHint)
		err = sess.run(ctx)
		if ctx.Err() != nil {
			return audioEndedCanceled
		}
		if superseded, terminal := isTerminalAudioClose(err); terminal {
			if superseded {
				return audioEndedSuperseded
			}
			return audioEndedRemoved
		}
		wait := reconnects[0]
		select {
		case <-time.After(wait):
		case <-ctx.Done():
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

type audioClientSession struct {
	conn   *websocket.Conn
	mic    *micServer
	onHint func(string)

	ctx     context.Context
	cancel  context.CancelFunc
	writeCh chan []byte

	mu       sync.Mutex
	closed   bool
	closeErr error
	streams  map[uint32]*audioClientStream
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

	err := s.readLoop()
	s.close(websocket.StatusNormalClosure, "")
	wg.Wait()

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

	go st.serve()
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
	micCtx, cancelMic := context.WithCancel(st.ctx)
	defer cancelMic()

	type micOutcome struct {
		fallbackAgy bool
		eof         bool
		hint        string
		err         error
	}
	done := make(chan micOutcome, 1)

	go func() {
		cap, hint, err := mic.openMic(micCtx)
		if err != nil {
			if micCtx.Err() != nil {
				done <- micOutcome{}
				return
			}
			// Optional fallback to managed `agy mic-serve` if present on PATH.
			if mic.findAgy(mic.env) != "" && mic.openMicFn == nil {
				done <- micOutcome{fallbackAgy: true}
				return
			}
			done <- micOutcome{hint: hint, err: err}
			return
		}
		defer cap.Close()

		// Ensure capture closes immediately when micCtx is cancelled (e.g. CLOSE or late speaker hello).
		stopClose := context.AfterFunc(micCtx, func() {
			_ = cap.Close()
		})
		defer stopClose()

		buf := make([]byte, audioMicChunkSize)
		for {
			n, rerr := cap.Read(buf)
			if n > 0 {
				if micCtx.Err() != nil {
					done <- micOutcome{}
					return
				}
				if !st.sess.sendFrame(micCtx, encodeAudioFrame(audioFrameData, st.id, buf[:n])) {
					done <- micOutcome{}
					return
				}
			}
			if rerr != nil {
				if micCtx.Err() != nil {
					done <- micOutcome{}
					return
				}
				if errors.Is(rerr, io.EOF) {
					done <- micOutcome{eof: true}
					return
				}
				done <- micOutcome{
					hint: "voice unavailable: microphone capture failed (" + safetext.Line(rerr.Error()) + ")",
					err:  rerr,
				}
				return
			}
		}
	}()

	for {
		select {
		case <-st.ctx.Done():
			cancelMic()
			<-done
			st.abortLocal()
			return
		case out := <-done:
			if out.fallbackAgy {
				cancelMic()
				st.dialAndPumpManagedAgy(nil)
				return
			}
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
			cancelMic()
			<-done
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
	player, hint, err := mic.openSpeaker(st.ctx, rate)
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
	defer func() {
		_ = player.Close(drainOnClose)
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
				st.sendSpeakerErrAndClose("frame payload exceeds 1 MiB", "")
				return false
			}
			if ft != jetskiFrameAudio && ft != jetskiFrameClear {
				st.sendSpeakerErrAndClose(fmt.Sprintf("unknown frame type 0x%02x", ft), "")
				return false
			}
			if ft == jetskiFrameClear && fl != 0 {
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
					if st.ctx.Err() == nil {
						hint := "voice unavailable: speaker playback failed (" + safetext.Line(err.Error()) + ")"
						st.sendSpeakerErrAndClose(err.Error(), hint)
					}
					return false
				}
			case jetskiFrameClear:
				if err := player.Clear(); err != nil {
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

// micServer owns workstation audio handling for one qits session:
// - dials workstation ANTIGRAVITY_MIC directly when explicitly set,
// - otherwise serves JETSKI-AUDIO/1 natively using workstation audio backends (Linux/WSLg/Windows/macOS),
// - optionally falls back to a lazily spawned `agy mic-serve` if no native backend works and `agy` is on PATH.
type micServer struct {
	env platform.Env

	// Test seams and tunable timeouts (zero values use production defaults).
	classifyTimeout   time.Duration
	micProbeTimeout   time.Duration
	playProbeTimeout  time.Duration
	winmmReadyTimeout time.Duration
	findAgy           func(platform.Env) string
	findProgram       func(platform.Env, string) string
	pathExists        func(string) bool
	isWSL             func(platform.Env) bool
	goos              string
	openMicFn         func(context.Context) (micCapture, string, error)
	openSpeakerFn     func(context.Context, int) (speakerPlayer, string, error)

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
