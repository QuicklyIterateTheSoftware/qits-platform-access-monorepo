package adhoc

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const wslgPulseSocket = "/mnt/wslg/PulseServer"

// micCapture reads raw 16 kHz mono signed 16-bit little-endian PCM from the local microphone.
type micCapture interface {
	Read(p []byte) (int, error)
	Close() error
}

// speakerPlayer writes raw mono signed 16-bit little-endian PCM at a negotiated rate to the
// local speaker, supporting immediate barge-in Clear().
type speakerPlayer interface {
	WritePCM(pcm []byte) error
	Clear() error
	Close(drain bool) error
}

type audioBackendCandidate struct {
	name  string
	path  string
	args  []string
	winmm bool
}

func detectWSLEnv(env platform.Env) bool {
	if env["WSL_DISTRO_NAME"] != "" || env["WSL_INTEROP"] != "" {
		return true
	}
	raw, err := os.ReadFile("/proc/version")
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(raw)), "microsoft")
}

func (m *micServer) prepareAudioEnv() (envMap map[string]string, hasPipeWire, hasPulse bool) {
	envMap = ownEnv(m.env)
	delete(envMap, "ANTIGRAVITY_MIC")

	if envMap["PULSE_SERVER"] == "" && m.exists(wslgPulseSocket) {
		envMap["PULSE_SERVER"] = "unix:" + wslgPulseSocket
	}

	if envMap["PIPEWIRE_REMOTE"] != "" {
		hasPipeWire = true
	} else {
		pwDir := envMap["PIPEWIRE_RUNTIME_DIR"]
		if pwDir == "" {
			pwDir = envMap["XDG_RUNTIME_DIR"]
		}
		if pwDir != "" && m.exists(filepath.Join(pwDir, "pipewire-0")) {
			hasPipeWire = true
		}
	}

	if envMap["PULSE_SERVER"] != "" {
		hasPulse = true
	} else if xdg := envMap["XDG_RUNTIME_DIR"]; xdg != "" && m.exists(filepath.Join(xdg, "pulse", "native")) {
		hasPulse = true
	}
	return envMap, hasPipeWire, hasPulse
}

func (m *micServer) hasAnyNativeBackend() bool {
	envMap, hasPW, hasPulse := m.prepareAudioEnv()
	return len(m.micCandidates(envMap, hasPW, hasPulse)) > 0 || len(m.speakerCandidates(24000, envMap, hasPW, hasPulse)) > 0
}

func (m *micServer) micCandidates(envMap map[string]string, hasPW, hasPulse bool) []audioBackendCandidate {
	var out []audioBackendCandidate
	addCmd := func(name string, args ...string) {
		if p := m.findBin(name); p != "" {
			out = append(out, audioBackendCandidate{name: name, path: p, args: args})
		}
	}
	addWinMM := func() {
		if p := m.findBin("powershell.exe"); p != "" {
			out = append(out, audioBackendCandidate{
				name:  "powershell.exe",
				path:  p,
				args:  winmmPowerShellArgs(winmmCaptureScript()),
				winmm: true,
			})
		}
	}

	if m.runningWSL() {
		if hasPW {
			addCmd("pw-record", "--rate", "16000", "--channels", "1", "--format", "s16", "--raw", "-")
		}
		if hasPulse {
			addCmd("parec", "--rate=16000", "--channels=1", "--format=s16le", "--raw", "--latency-msec=40")
		}
		// On WSL2 without PulseAudio/WSLg utils, prefer Windows WinMM over arecord (which typically lacks ALSA cards).
		addWinMM()
		addCmd("arecord", "-q", "-f", "S16_LE", "-r", "16000", "-c", "1", "-t", "raw", "-")
		addCmd("rec", "-q", "-t", "raw", "-b", "16", "-e", "signed-integer", "-r", "16000", "-c", "1", "-")
		return out
	}

	noXDG := envMap["XDG_RUNTIME_DIR"] == ""
	if hasPW || noXDG {
		addCmd("pw-record", "--rate", "16000", "--channels", "1", "--format", "s16", "--raw", "-")
	}
	if hasPulse || noXDG {
		addCmd("parec", "--rate=16000", "--channels=1", "--format=s16le", "--raw", "--latency-msec=40")
	}
	addCmd("arecord", "-q", "-f", "S16_LE", "-r", "16000", "-c", "1", "-t", "raw", "-")
	addCmd("rec", "-q", "-t", "raw", "-b", "16", "-e", "signed-integer", "-r", "16000", "-c", "1", "-")
	if m.hostOS() == "darwin" {
		addCmd("ffmpeg", "-f", "avfoundation", "-i", ":default", "-ar", "16000", "-ac", "1", "-f", "s16le", "-loglevel", "error", "pipe:1")
	}
	addWinMM()
	return out
}

func (m *micServer) hostOS() string {
	if m.goos != "" {
		return m.goos
	}
	return runtime.GOOS
}

func (m *micServer) speakerCandidates(rate int, envMap map[string]string, hasPW, hasPulse bool) []audioBackendCandidate {
	rateStr := strconv.Itoa(rate)
	var out []audioBackendCandidate
	addCmd := func(name string, args ...string) {
		if p := m.findBin(name); p != "" {
			out = append(out, audioBackendCandidate{name: name, path: p, args: args})
		}
	}
	addWinMM := func() {
		if p := m.findBin("powershell.exe"); p != "" {
			out = append(out, audioBackendCandidate{
				name:  "powershell.exe",
				path:  p,
				args:  winmmPowerShellArgs(winmmPlaybackScript(rate)),
				winmm: true,
			})
		}
	}

	if m.runningWSL() {
		if hasPW {
			addCmd("pw-play", "--rate", rateStr, "--channels", "1", "--format", "s16", "--raw", "-")
		}
		if hasPulse {
			addCmd("paplay", "--raw", "--rate="+rateStr, "--channels=1", "--format=s16le")
		}
		// On WSL2 without PulseAudio/WSLg utils, prefer Windows WinMM over aplay.
		addWinMM()
		addCmd("aplay", "-q", "-f", "S16_LE", "-r", rateStr, "-c", "1", "-t", "raw", "-")
		addCmd("play", "-q", "-t", "raw", "-b", "16", "-e", "signed-integer", "-r", rateStr, "-c", "1", "-")
		return out
	}

	noXDG := envMap["XDG_RUNTIME_DIR"] == ""
	if hasPW || noXDG {
		addCmd("pw-play", "--rate", rateStr, "--channels", "1", "--format", "s16", "--raw", "-")
	}
	if hasPulse || noXDG {
		addCmd("paplay", "--raw", "--rate="+rateStr, "--channels=1", "--format=s16le")
	}
	addCmd("aplay", "-q", "-f", "S16_LE", "-r", rateStr, "-c", "1", "-t", "raw", "-")
	addCmd("play", "-q", "-t", "raw", "-b", "16", "-e", "signed-integer", "-r", rateStr, "-c", "1", "-")
	addWinMM()
	return out
}

func (m *micServer) openMic(ctx context.Context) (micCapture, string, error) {
	if m.openMicFn != nil {
		return m.openMicFn(ctx)
	}
	envMap, hasPW, hasPulse := m.prepareAudioEnv()
	candidates := m.micCandidates(envMap, hasPW, hasPulse)
	if len(candidates) == 0 {
		hint := m.missingBackendHint("microphone")
		return nil, hint, errors.New("no microphone capture tool found")
	}

	childEnv := envSlice(envMap)
	probeTimeout := m.micProbeTimeout
	if probeTimeout <= 0 {
		probeTimeout = audioMicProbeTimeout
	}
	readyTimeout := m.winmmReadyTimeout
	if readyTimeout <= 0 {
		readyTimeout = audioWinMMReadyTimeout
	}

	var failures []string
	for _, c := range candidates {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		var (
			cap micCapture
			err error
		)
		if c.winmm {
			cap, err = startWinMMMicCapture(ctx, c.path, c.args, childEnv, readyTimeout)
		} else {
			cap, err = startCmdMicCapture(ctx, c.name, c.path, c.args, childEnv, probeTimeout)
		}
		if err == nil {
			return cap, "", nil
		}
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		failures = append(failures, c.name+": "+safetext.Line(err.Error()))
	}
	summary := strings.Join(failures, "; ")
	hint := "voice unavailable: microphone failed (" + summary + ") — or set ANTIGRAVITY_MIC"
	return nil, hint, errors.New(summary)
}

func (m *micServer) openSpeaker(ctx context.Context, rate int) (speakerPlayer, string, error) {
	if m.openSpeakerFn != nil {
		return m.openSpeakerFn(ctx, rate)
	}
	envMap, hasPW, hasPulse := m.prepareAudioEnv()
	candidates := m.speakerCandidates(rate, envMap, hasPW, hasPulse)
	if len(candidates) == 0 {
		hint := m.missingBackendHint("speaker")
		return nil, hint, errors.New("no speaker playback tool found")
	}

	childEnv := envSlice(envMap)
	probeTimeout := m.playProbeTimeout
	if probeTimeout <= 0 {
		probeTimeout = audioPlayProbeTimeout
	}
	readyTimeout := m.winmmReadyTimeout
	if readyTimeout <= 0 {
		readyTimeout = audioWinMMReadyTimeout
	}

	var failures []string
	for _, c := range candidates {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		var (
			p   speakerPlayer
			err error
		)
		if c.winmm {
			p, err = startWinMMSpeakerPlayer(ctx, c.path, c.args, childEnv, readyTimeout)
		} else {
			p, err = startCmdSpeakerPlayer(ctx, c.name, c.path, c.args, childEnv, probeTimeout)
		}
		if err == nil {
			return p, "", nil
		}
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		failures = append(failures, c.name+": "+safetext.Line(err.Error()))
	}
	summary := strings.Join(failures, "; ")
	hint := "voice unavailable: speaker failed (" + summary + ") — or set ANTIGRAVITY_MIC"
	return nil, hint, errors.New(summary)
}

func (m *micServer) missingBackendHint(role string) string {
	if m.runningWSL() {
		return fmt.Sprintf("voice unavailable: no %s backend found — install pulseaudio-utils or ensure powershell.exe is on PATH (or set ANTIGRAVITY_MIC)", role)
	}
	return fmt.Sprintf("voice unavailable: no %s backend found — install pipewire, pulseaudio-utils, alsa-utils, or sox (or set ANTIGRAVITY_MIC)", role)
}

// --- CLI capture backend (pw-record, parec, arecord, rec) ---

type firstReadResult struct {
	data []byte
	err  error
}

type cmdMicCapture struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	stdout *os.File
	stderr *boundedBuffer
	done   chan struct{}

	initial      []byte
	initialErr   error
	pendingFirst <-chan firstReadResult

	closeOnce sync.Once
	mu        sync.Mutex
	exitErr   error
}

func startCmdMicCapture(parent context.Context, name, path string, args, env []string, probeTimeout time.Duration) (micCapture, error) {
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(cctx, path, args...)
	cmd.Env = env
	cmd.Stdout = outW
	stderr := newBoundedBuffer(audioStderrCap)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		_ = outR.Close()
		_ = outW.Close()
		return nil, err
	}
	_ = outW.Close()

	c := &cmdMicCapture{
		cmd:    cmd,
		cancel: cancel,
		stdout: outR,
		stderr: stderr,
		done:   make(chan struct{}),
	}
	go func() {
		werr := cmd.Wait()
		c.mu.Lock()
		c.exitErr = werr
		c.mu.Unlock()
		close(c.done)
	}()

	firstCh := make(chan firstReadResult, 1)
	go func() {
		buf := make([]byte, audioMicChunkSize)
		n, rerr := outR.Read(buf)
		firstCh <- firstReadResult{data: buf[:n], err: rerr}
	}()

	timer := time.NewTimer(probeTimeout)
	defer timer.Stop()

	select {
	case <-parent.Done():
		_ = c.Close()
		<-firstCh
		return nil, parent.Err()
	case r := <-firstCh:
		if len(r.data) > 0 {
			c.initial = r.data
			c.initialErr = r.err
			return c, nil
		}
		select {
		case <-c.done:
		case <-time.After(250 * time.Millisecond):
		}
		_ = c.Close()
		return nil, formatBackendExitErr(name, c.stderr.String(), r.err, c.waitErr())
	case <-c.done:
		r := <-firstCh
		if len(r.data) > 0 {
			c.initial = r.data
			c.initialErr = r.err
			return c, nil
		}
		_ = c.Close()
		return nil, formatBackendExitErr(name, c.stderr.String(), r.err, c.waitErr())
	case <-timer.C:
		c.pendingFirst = firstCh
		return c, nil
	}
}

func (c *cmdMicCapture) Read(p []byte) (int, error) {
	if c.pendingFirst != nil {
		r := <-c.pendingFirst
		c.pendingFirst = nil
		c.initial = r.data
		c.initialErr = r.err
	}
	if len(c.initial) > 0 {
		n := copy(p, c.initial)
		c.initial = c.initial[n:]
		if len(c.initial) == 0 && c.initialErr != nil {
			err := c.initialErr
			c.initialErr = nil
			return n, err
		}
		return n, nil
	}
	if c.initialErr != nil {
		err := c.initialErr
		c.initialErr = nil
		return 0, err
	}
	n, err := c.stdout.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		if msg := firstUsefulLine(c.stderr.String()); msg != "" {
			return n, errors.New(msg)
		}
	}
	return n, err
}

func (c *cmdMicCapture) Close() error {
	c.closeOnce.Do(func() {
		c.cancel()
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		<-c.done
		_ = c.stdout.Close()
	})
	return nil
}

func (c *cmdMicCapture) waitErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exitErr
}

// --- CLI playback backend (pw-play, paplay, aplay, play) ---

type speakerChild struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	stdin  *os.File
	stderr *boundedBuffer
	done   chan struct{}

	mu      sync.Mutex
	exitErr error
}

type cmdSpeakerPlayer struct {
	name   string
	path   string
	args   []string
	env    []string
	parent context.Context

	mu     sync.Mutex
	closed bool
	child  *speakerChild
}

func startCmdSpeakerPlayer(parent context.Context, name, path string, args, env []string, probeTimeout time.Duration) (speakerPlayer, error) {
	p := &cmdSpeakerPlayer{
		name:   name,
		path:   path,
		args:   args,
		env:    env,
		parent: parent,
	}
	ch, err := p.spawn()
	if err != nil {
		return nil, err
	}
	timer := time.NewTimer(probeTimeout)
	defer timer.Stop()
	select {
	case <-parent.Done():
		p.killChild(ch)
		return nil, parent.Err()
	case <-ch.done:
		_ = ch.stdin.Close()
		ch.cancel()
		return nil, formatBackendExitErr(name, ch.stderr.String(), nil, ch.err())
	case <-timer.C:
		p.child = ch
		return p, nil
	}
}

func (p *cmdSpeakerPlayer) spawn() (*speakerChild, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithCancel(p.parent)
	cmd := exec.CommandContext(cctx, p.path, p.args...)
	cmd.Env = p.env
	cmd.Stdin = inR
	stderr := newBoundedBuffer(audioStderrCap)
	cmd.Stderr = stderr
	cmd.Stdout = io.Discard
	if err := cmd.Start(); err != nil {
		cancel()
		_ = inR.Close()
		_ = inW.Close()
		return nil, err
	}
	_ = inR.Close()

	ch := &speakerChild{
		cmd:    cmd,
		cancel: cancel,
		stdin:  inW,
		stderr: stderr,
		done:   make(chan struct{}),
	}
	go func() {
		werr := cmd.Wait()
		ch.mu.Lock()
		ch.exitErr = werr
		ch.mu.Unlock()
		close(ch.done)
	}()
	return ch, nil
}

func (p *cmdSpeakerPlayer) WritePCM(pcm []byte) error {
	if len(pcm) == 0 {
		return nil
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("speaker closed")
	}
	ch := p.child
	if ch == nil {
		var err error
		ch, err = p.spawn()
		if err != nil {
			p.mu.Unlock()
			return err
		}
		p.child = ch
	}
	p.mu.Unlock()

	if err := writeAllLocalTCP(ch.stdin, pcm); err != nil {
		select {
		case <-ch.done:
		case <-time.After(150 * time.Millisecond):
		}
		return formatBackendExitErr(p.name, ch.stderr.String(), err, ch.err())
	}
	return nil
}

func (p *cmdSpeakerPlayer) Clear() error {
	p.mu.Lock()
	ch := p.child
	p.child = nil
	p.mu.Unlock()
	if ch != nil {
		p.killChild(ch)
	}
	return nil
}

func (p *cmdSpeakerPlayer) Close(drain bool) error {
	p.mu.Lock()
	p.closed = true
	ch := p.child
	p.child = nil
	p.mu.Unlock()
	if ch == nil {
		return nil
	}
	_ = ch.stdin.Close()
	if drain {
		select {
		case <-ch.done:
			ch.cancel()
			return nil
		case <-p.parent.Done():
		case <-time.After(3 * time.Second):
		}
	}
	p.killChild(ch)
	return nil
}

func (p *cmdSpeakerPlayer) killChild(ch *speakerChild) {
	_ = ch.stdin.Close()
	ch.cancel()
	if ch.cmd.Process != nil {
		_ = ch.cmd.Process.Kill()
	}
	<-ch.done
}

func (c *speakerChild) err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exitErr
}

// --- Windows / WSL2 WinMM backends via powershell.exe ---

type winmmMicCapture struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	stdin  *os.File
	stdout *os.File
	br     *bufio.Reader
	stderr *boundedBuffer
	done   chan struct{}

	closeOnce sync.Once
	mu        sync.Mutex
	exitErr   error
}

func startWinMMMicCapture(parent context.Context, path string, args, env []string, readyTimeout time.Duration) (micCapture, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		return nil, err
	}
	cctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(cctx, path, args...)
	cmd.Env = env
	cmd.Stdin = inR
	cmd.Stdout = outW
	stderr := newBoundedBuffer(audioStderrCap)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		_ = inR.Close()
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
		return nil, err
	}
	_ = inR.Close()
	_ = outW.Close()

	c := &winmmMicCapture{
		cmd:    cmd,
		cancel: cancel,
		stdin:  inW,
		stdout: outR,
		br:     bufio.NewReaderSize(outR, 4096),
		stderr: stderr,
		done:   make(chan struct{}),
	}
	go func() {
		werr := cmd.Wait()
		c.mu.Lock()
		c.exitErr = werr
		c.mu.Unlock()
		close(c.done)
	}()

	readyDone := make(chan struct{})
	if err := waitWinMMReady(parent, c.br, c.done, c.stderr, c.waitErr, readyTimeout, readyDone); err != nil {
		_ = c.Close()
		<-readyDone
		return nil, err
	}
	<-readyDone
	return c, nil
}

func (c *winmmMicCapture) Read(p []byte) (int, error) {
	n, err := c.br.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		if msg := firstUsefulLine(c.stderr.String()); msg != "" {
			return n, errors.New(msg)
		}
	}
	return n, err
}

func (c *winmmMicCapture) Close() error {
	c.closeOnce.Do(func() {
		// Close stdin first so the C# stdin watcher stops waveIn cleanly and releases the mic.
		_ = c.stdin.Close()
		select {
		case <-c.done:
			c.cancel()
			_ = c.stdout.Close()
			return
		case <-time.After(500 * time.Millisecond):
		}
		c.cancel()
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		<-c.done
		_ = c.stdout.Close()
	})
	return nil
}

func (c *winmmMicCapture) waitErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exitErr
}

type winmmSpeakerPlayer struct {
	cmd       *exec.Cmd
	parent    context.Context
	cancel    context.CancelFunc
	stdin     *os.File
	stdout    *os.File
	stderr    *boundedBuffer
	done      chan struct{}
	drainDone chan struct{}

	mu      sync.Mutex
	closed  bool
	exitErr error
}

func startWinMMSpeakerPlayer(parent context.Context, path string, args, env []string, readyTimeout time.Duration) (speakerPlayer, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		return nil, err
	}
	cctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(cctx, path, args...)
	cmd.Env = env
	cmd.Stdin = inR
	cmd.Stdout = outW
	stderr := newBoundedBuffer(audioStderrCap)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		_ = inR.Close()
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
		return nil, err
	}
	_ = inR.Close()
	_ = outW.Close()

	p := &winmmSpeakerPlayer{
		cmd:       cmd,
		parent:    parent,
		cancel:    cancel,
		stdin:     inW,
		stdout:    outR,
		stderr:    stderr,
		done:      make(chan struct{}),
		drainDone: make(chan struct{}),
	}
	go func() {
		werr := cmd.Wait()
		p.mu.Lock()
		p.exitErr = werr
		p.mu.Unlock()
		close(p.done)
	}()

	br := bufio.NewReaderSize(outR, 256)
	readyDone := make(chan struct{})
	if err := waitWinMMReady(parent, br, p.done, p.stderr, p.waitErr, readyTimeout, readyDone); err != nil {
		close(p.drainDone)
		_ = p.Close(false)
		<-readyDone
		return nil, err
	}
	<-readyDone
	go func() {
		defer close(p.drainDone)
		_, _ = io.Copy(io.Discard, br)
	}()
	return p, nil
}

func (p *winmmSpeakerPlayer) WritePCM(pcm []byte) error {
	if len(pcm) == 0 {
		return nil
	}
	var hdr [jetskiFrameHeaderLen]byte
	hdr[0] = jetskiFrameAudio
	binary.LittleEndian.PutUint32(hdr[1:], uint32(len(pcm)))
	if err := writeAllLocalTCP(p.stdin, hdr[:]); err != nil {
		return p.writeErr(err)
	}
	if err := writeAllLocalTCP(p.stdin, pcm); err != nil {
		return p.writeErr(err)
	}
	return nil
}

func (p *winmmSpeakerPlayer) Clear() error {
	hdr := [jetskiFrameHeaderLen]byte{jetskiFrameClear, 0, 0, 0, 0}
	if err := writeAllLocalTCP(p.stdin, hdr[:]); err != nil {
		return p.writeErr(err)
	}
	return nil
}

func (p *winmmSpeakerPlayer) writeErr(err error) error {
	select {
	case <-p.done:
	case <-time.After(150 * time.Millisecond):
	}
	return formatBackendExitErr("powershell.exe", p.stderr.String(), err, p.waitErr())
}

func (p *winmmSpeakerPlayer) Close(drain bool) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()

	if !drain {
		hdr := [jetskiFrameHeaderLen]byte{jetskiFrameClear, 0, 0, 0, 0}
		_, _ = p.stdin.Write(hdr[:])
	}
	_ = p.stdin.Close()
	if drain {
		select {
		case <-p.done:
			p.cancel()
			<-p.drainDone
			_ = p.stdout.Close()
			return nil
		case <-p.parent.Done():
		case <-time.After(5 * time.Second):
		}
	} else {
		select {
		case <-p.done:
			p.cancel()
			<-p.drainDone
			_ = p.stdout.Close()
			return nil
		case <-time.After(300 * time.Millisecond):
		}
	}
	p.cancel()
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	<-p.done
	<-p.drainDone
	_ = p.stdout.Close()
	return nil
}

func (p *winmmSpeakerPlayer) waitErr() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitErr
}

func waitWinMMReady(ctx context.Context, br *bufio.Reader, done <-chan struct{}, stderr *boundedBuffer, waitErr func() error, timeout time.Duration, readerDone chan<- struct{}) error {
	type lineRes struct {
		line string
		err  error
	}
	ch := make(chan lineRes, 1)
	go func() {
		defer close(readerDone)
		line, err := br.ReadString('\n')
		ch <- lineRes{line: line, err: err}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		if msg := firstUsefulLine(stderr.String()); msg != "" {
			return errors.New(msg)
		}
		return errors.New("timed out waiting for Windows audio")
	case r := <-ch:
		if r.err == nil && strings.TrimSpace(r.line) == "READY" {
			return nil
		}
		select {
		case <-done:
		case <-time.After(250 * time.Millisecond):
		}
		if msg := firstUsefulLine(stderr.String()); msg != "" {
			return errors.New(msg)
		}
		if trimmed := firstUsefulLine(r.line); trimmed != "" {
			return errors.New(trimmed)
		}
		return formatBackendExitErr("powershell.exe", stderr.String(), r.err, waitErr())
	}
}

func formatBackendExitErr(name, stderr string, ioErr, exitErr error) error {
	if msg := firstUsefulLine(stderr); msg != "" {
		return errors.New(msg)
	}
	if exitErr != nil {
		return exitErr
	}
	if ioErr != nil {
		return ioErr
	}
	return fmt.Errorf("%s exited unexpectedly", name)
}

// --- PowerShell + C# WinMM script generation ---

// Shared C# 5 declarations (works on Windows PowerShell 5.1 .NET Framework 4.x and PowerShell 7+).
// Capture and playback are compiled into separate small scripts so each -EncodedCommand stays
// well below Windows's 32,767-character CreateProcess command-line limit (~13-15 KB each).
const winmmCommonCSharp = `using System;
using System.Collections.Generic;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
public static class %s {
const uint WAVE_MAPPER = 0xFFFFFFFF;
const ushort WAVE_FORMAT_PCM = 1;
const uint CALLBACK_EVENT = 0x00050000;
const uint WHDR_DONE = 0x00000001;
[StructLayout(LayoutKind.Sequential, Pack = 1)]
struct WAVEFORMATEX {
public ushort wFormatTag;
public ushort nChannels;
public uint nSamplesPerSec;
public uint nAvgBytesPerSec;
public ushort nBlockAlign;
public ushort wBitsPerSample;
public ushort cbSize;
}
[StructLayout(LayoutKind.Sequential)]
struct WAVEHDR {
public IntPtr lpData;
public uint dwBufferLength;
public uint dwBytesRecorded;
public IntPtr dwUser;
public uint dwFlags;
public uint dwLoops;
public IntPtr lpNext;
public IntPtr reserved;
}
static string ErrDesc(uint rc) {
switch (rc) {
case 2: return "no audio device found";
case 4: return "audio device already in use";
case 6: return "no audio driver installed";
case 32: return "unsupported audio format";
default: return "winmm error " + rc;
}
}
static WAVEFORMATEX MakeFormat(uint rate) {
WAVEFORMATEX f = new WAVEFORMATEX();
f.wFormatTag = WAVE_FORMAT_PCM;
f.nChannels = 1;
f.nSamplesPerSec = rate;
f.wBitsPerSample = 16;
f.nBlockAlign = 2;
f.nAvgBytesPerSec = rate * 2;
return f;
}
%s
}`

const winmmCaptureBodyCSharp = `[DllImport("winmm.dll")] static extern uint waveInOpen(out IntPtr h, uint d, ref WAVEFORMATEX f, IntPtr cb, IntPtr inst, uint fl);
[DllImport("winmm.dll")] static extern uint waveInPrepareHeader(IntPtr h, IntPtr hdr, uint sz);
[DllImport("winmm.dll")] static extern uint waveInUnprepareHeader(IntPtr h, IntPtr hdr, uint sz);
[DllImport("winmm.dll")] static extern uint waveInAddBuffer(IntPtr h, IntPtr hdr, uint sz);
[DllImport("winmm.dll")] static extern uint waveInStart(IntPtr h);
[DllImport("winmm.dll")] static extern uint waveInStop(IntPtr h);
[DllImport("winmm.dll")] static extern uint waveInReset(IntPtr h);
[DllImport("winmm.dll")] static extern uint waveInClose(IntPtr h);
public static int RunCapture() {
const int numBufs = 8, bufBytes = 1280;
uint hdrSize = (uint)Marshal.SizeOf(typeof(WAVEHDR));
WAVEFORMATEX fmt = MakeFormat(16000);
AutoResetEvent ev = new AutoResetEvent(false);
IntPtr hIn = IntPtr.Zero;
IntPtr[] hdrs = new IntPtr[numBufs], datas = new IntPtr[numBufs];
bool[] prepared = new bool[numBufs];
int stop = 0;
try {
uint rc = waveInOpen(out hIn, WAVE_MAPPER, ref fmt, ev.SafeWaitHandle.DangerousGetHandle(), IntPtr.Zero, CALLBACK_EVENT);
if (rc != 0) { Console.Error.WriteLine("waveInOpen failed: " + ErrDesc(rc)); return 1; }
for (int i = 0; i < numBufs; i++) {
datas[i] = Marshal.AllocHGlobal(bufBytes);
hdrs[i] = Marshal.AllocHGlobal((int)hdrSize);
WAVEHDR h = new WAVEHDR();
h.lpData = datas[i];
h.dwBufferLength = (uint)bufBytes;
Marshal.StructureToPtr(h, hdrs[i], false);
rc = waveInPrepareHeader(hIn, hdrs[i], hdrSize);
if (rc != 0) { Console.Error.WriteLine("waveInPrepareHeader failed: " + ErrDesc(rc)); return 1; }
prepared[i] = true;
rc = waveInAddBuffer(hIn, hdrs[i], hdrSize);
if (rc != 0) { Console.Error.WriteLine("waveInAddBuffer failed: " + ErrDesc(rc)); return 1; }
}
rc = waveInStart(hIn);
if (rc != 0) { Console.Error.WriteLine("waveInStart failed: " + ErrDesc(rc)); return 1; }
Thread watch = new Thread(delegate() {
try { Stream sin = Console.OpenStandardInput(); byte[] tmp = new byte[16]; while (sin.Read(tmp, 0, tmp.Length) > 0) {} } catch {}
Interlocked.Exchange(ref stop, 1);
try { ev.Set(); } catch {}
});
watch.IsBackground = true;
watch.Start();
Stream sout = Console.OpenStandardOutput();
byte[] ready = Encoding.ASCII.GetBytes("READY\n");
sout.Write(ready, 0, ready.Length);
sout.Flush();
byte[] copyBuf = new byte[bufBytes];
int next = 0;
while (Interlocked.CompareExchange(ref stop, 0, 0) == 0) {
ev.WaitOne(100);
for (int k = 0; k < numBufs && Interlocked.CompareExchange(ref stop, 0, 0) == 0; k++) {
WAVEHDR h = (WAVEHDR)Marshal.PtrToStructure(hdrs[next], typeof(WAVEHDR));
if ((h.dwFlags & WHDR_DONE) == 0) break;
int rec = (int)h.dwBytesRecorded;
if (rec > 0) {
if (rec > bufBytes) rec = bufBytes;
Marshal.Copy(datas[next], copyBuf, 0, rec);
try { sout.Write(copyBuf, 0, rec); sout.Flush(); } catch { Interlocked.Exchange(ref stop, 1); break; }
}
h.dwFlags &= ~WHDR_DONE;
h.dwBytesRecorded = 0;
Marshal.StructureToPtr(h, hdrs[next], false);
if (waveInAddBuffer(hIn, hdrs[next], hdrSize) != 0) { Interlocked.Exchange(ref stop, 1); break; }
next = (next + 1) % numBufs;
}
}
return 0;
} finally {
if (hIn != IntPtr.Zero) {
waveInStop(hIn);
waveInReset(hIn);
for (int i = 0; i < numBufs; i++) if (prepared[i] && hdrs[i] != IntPtr.Zero) waveInUnprepareHeader(hIn, hdrs[i], hdrSize);
waveInClose(hIn);
}
for (int i = 0; i < numBufs; i++) {
if (hdrs[i] != IntPtr.Zero) Marshal.FreeHGlobal(hdrs[i]);
if (datas[i] != IntPtr.Zero) Marshal.FreeHGlobal(datas[i]);
}
GC.KeepAlive(ev);
ev.Close();
}
}`

const winmmPlaybackBodyCSharp = `struct OutBuf { public IntPtr Hdr; public IntPtr Data; }
[DllImport("winmm.dll")] static extern uint waveOutOpen(out IntPtr h, uint d, ref WAVEFORMATEX f, IntPtr cb, IntPtr inst, uint fl);
[DllImport("winmm.dll")] static extern uint waveOutPrepareHeader(IntPtr h, IntPtr hdr, uint sz);
[DllImport("winmm.dll")] static extern uint waveOutUnprepareHeader(IntPtr h, IntPtr hdr, uint sz);
[DllImport("winmm.dll")] static extern uint waveOutWrite(IntPtr h, IntPtr hdr, uint sz);
[DllImport("winmm.dll")] static extern uint waveOutReset(IntPtr h);
[DllImport("winmm.dll")] static extern uint waveOutClose(IntPtr h);
static bool ReadFull(Stream s, byte[] buf, int count) {
int off = 0;
while (off < count) { int n = s.Read(buf, off, count - off); if (n <= 0) return false; off += n; }
return true;
}
static void ReclaimOut(IntPtr hOut, uint hdrSize, Queue<OutBuf> q) {
while (q.Count > 0) {
OutBuf b = q.Peek();
WAVEHDR h = (WAVEHDR)Marshal.PtrToStructure(b.Hdr, typeof(WAVEHDR));
if ((h.dwFlags & WHDR_DONE) == 0) break;
q.Dequeue();
waveOutUnprepareHeader(hOut, b.Hdr, hdrSize);
Marshal.FreeHGlobal(b.Data);
Marshal.FreeHGlobal(b.Hdr);
}
}
public static int RunPlayback(int rate) {
if (rate < 1 || rate > 384000) { Console.Error.WriteLine("invalid sample rate: " + rate); return 1; }
uint hdrSize = (uint)Marshal.SizeOf(typeof(WAVEHDR));
WAVEFORMATEX fmt = MakeFormat((uint)rate);
AutoResetEvent ev = new AutoResetEvent(false);
IntPtr hOut = IntPtr.Zero;
Queue<OutBuf> q = new Queue<OutBuf>();
try {
uint rc = waveOutOpen(out hOut, WAVE_MAPPER, ref fmt, ev.SafeWaitHandle.DangerousGetHandle(), IntPtr.Zero, CALLBACK_EVENT);
if (rc != 0) { Console.Error.WriteLine("waveOutOpen failed: " + ErrDesc(rc)); return 1; }
Stream sout = Console.OpenStandardOutput();
byte[] ready = Encoding.ASCII.GetBytes("READY\n");
sout.Write(ready, 0, ready.Length);
sout.Flush();
Stream sin = Console.OpenStandardInput();
byte[] fh = new byte[5];
while (ReadFull(sin, fh, 5)) {
byte typ = fh[0];
uint len = (uint)fh[1] | ((uint)fh[2] << 8) | ((uint)fh[3] << 16) | ((uint)fh[4] << 24);
if (len > 1048576) { Console.Error.WriteLine("frame payload too large: " + len); return 1; }
byte[] payload = null;
if (len > 0) { payload = new byte[len]; if (!ReadFull(sin, payload, (int)len)) break; }
ReclaimOut(hOut, hdrSize, q);
if (typ == (byte)'C') {
waveOutReset(hOut);
ReclaimOut(hOut, hdrSize, q);
} else if (typ == (byte)'A' && len > 0) {
while (q.Count >= 64) { ev.WaitOne(50); ReclaimOut(hOut, hdrSize, q); }
IntPtr dataPtr = Marshal.AllocHGlobal((int)len);
IntPtr hdrPtr = Marshal.AllocHGlobal((int)hdrSize);
Marshal.Copy(payload, 0, dataPtr, (int)len);
WAVEHDR h = new WAVEHDR();
h.lpData = dataPtr;
h.dwBufferLength = len;
Marshal.StructureToPtr(h, hdrPtr, false);
rc = waveOutPrepareHeader(hOut, hdrPtr, hdrSize);
if (rc != 0) { Marshal.FreeHGlobal(dataPtr); Marshal.FreeHGlobal(hdrPtr); Console.Error.WriteLine("waveOutPrepareHeader failed: " + ErrDesc(rc)); return 1; }
rc = waveOutWrite(hOut, hdrPtr, hdrSize);
if (rc != 0) { waveOutUnprepareHeader(hOut, hdrPtr, hdrSize); Marshal.FreeHGlobal(dataPtr); Marshal.FreeHGlobal(hdrPtr); Console.Error.WriteLine("waveOutWrite failed: " + ErrDesc(rc)); return 1; }
OutBuf ob = new OutBuf(); ob.Hdr = hdrPtr; ob.Data = dataPtr; q.Enqueue(ob);
}
}
for (int w = 0; q.Count > 0 && w < 5000; w += 50) { ev.WaitOne(50); ReclaimOut(hOut, hdrSize, q); }
return 0;
} finally {
if (hOut != IntPtr.Zero) {
if (q.Count > 0) { waveOutReset(hOut); ReclaimOut(hOut, hdrSize, q); }
while (q.Count > 0) { OutBuf b = q.Dequeue(); waveOutUnprepareHeader(hOut, b.Hdr, hdrSize); Marshal.FreeHGlobal(b.Data); Marshal.FreeHGlobal(b.Hdr); }
waveOutClose(hOut);
}
GC.KeepAlive(ev);
ev.Close();
}
}`

func winmmLoaderScript(className, body, dllPrefix, invokeExpr string) string {
	src := fmt.Sprintf(winmmCommonCSharp, className, body)
	sum := sha256.Sum256([]byte(src))
	tag := hex.EncodeToString(sum[:4])
	return "$ErrorActionPreference='Stop'\n" +
		"$src=@'\n" + src + "\n'@\n" +
		"$dll=Join-Path $env:TEMP '" + dllPrefix + "-" + tag + ".dll'\n" +
		"if(-not('" + className + "' -as [type])){try{if(-not(Test-Path -LiteralPath $dll)){$tmp=\"$dll.$PID.dll\";Add-Type -TypeDefinition $src -OutputAssembly $tmp -OutputType Library;try{[IO.File]::Move($tmp,$dll)}catch{Remove-Item -LiteralPath $tmp -Force -EA SilentlyContinue}};if(-not('" + className + "' -as [type]) -and (Test-Path -LiteralPath $dll)){Add-Type -Path $dll}}catch{}}\n" +
		"if(-not('" + className + "' -as [type])){Add-Type -TypeDefinition $src}\n" +
		"[Environment]::Exit(" + invokeExpr + ")\n"
}

func winmmCaptureScript() string {
	return winmmLoaderScript("QitsWinMMIn", winmmCaptureBodyCSharp, "qits-winmm-in", "[QitsWinMMIn]::RunCapture()")
}

func winmmPlaybackScript(rate int) string {
	return winmmLoaderScript("QitsWinMMOut", winmmPlaybackBodyCSharp, "qits-winmm-out", "[QitsWinMMOut]::RunPlayback("+strconv.Itoa(rate)+")")
}

func encodePowerShellUTF16LE(script string) string {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(raw[i*2:], u)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func winmmPowerShellArgs(script string) []string {
	return []string{
		"-NoLogo",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-EncodedCommand", encodePowerShellUTF16LE(script),
	}
}
