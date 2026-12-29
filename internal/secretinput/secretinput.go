// Package secretinput reads one text value from piped stdin or an interactive
// terminal prompt, hiding keystrokes when requested.
package secretinput

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

type echoGuard struct {
	orig  unix.Termios
	count int
}

var (
	echoMu     sync.Mutex
	echoActive = map[int]*echoGuard{}
	sigCh      chan os.Signal
	sigDone    chan struct{}
)

// SuppressEcho turns terminal echo off on in before any work or prompt runs,
// and returns an idempotent restore function that gives the terminal its
// original mode back. Echo is also restored if SIGINT (Ctrl-C), SIGTERM or
// SIGHUP arrives, after which the signal is delivered again. Nested calls on
// the same descriptor share the original saved mode until the outermost
// restore runs. Non-terminal readers get a no-op restore and nil error.
func SuppressEcho(in io.Reader) (func(), error) {
	f, ok := in.(*os.File)
	if !ok {
		return func() {}, nil
	}
	fd := int(f.Fd())

	echoMu.Lock()
	if g, exists := echoActive[fd]; exists {
		g.count++
		echoMu.Unlock()
		return onceRestore(fd), nil
	}

	orig, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		echoMu.Unlock()
		if errors.Is(err, unix.ENOTTY) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENODEV) || errors.Is(err, unix.EOPNOTSUPP) {
			return func() {}, nil
		}
		return func() {}, err
	}

	noEcho := *orig
	noEcho.Lflag &^= unix.ECHO | unix.ECHONL
	noEcho.Lflag |= unix.ICANON | unix.ISIG
	noEcho.Iflag |= unix.ICRNL
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &noEcho); err != nil {
		echoMu.Unlock()
		return func() {}, err
	}

	echoActive[fd] = &echoGuard{orig: *orig, count: 1}
	if sigCh == nil {
		startSignalWatcherLocked()
	}
	echoMu.Unlock()
	return onceRestore(fd), nil
}

func startSignalWatcherLocked() {
	var catch []os.Signal
	for _, sig := range []os.Signal{unix.SIGINT, unix.SIGTERM, unix.SIGHUP} {
		if !signal.Ignored(sig) {
			catch = append(catch, sig)
		}
	}
	if len(catch) == 0 {
		return
	}
	ch := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(ch, catch...)
	sigCh, sigDone = ch, done
	go func() {
		select {
		case sig := <-ch:
			restoreAllAndReraise(ch, done, sig)
		case <-done:
		}
	}()
}

func restoreAllAndReraise(ch chan os.Signal, done chan struct{}, sig os.Signal) {
	echoMu.Lock()
	for fd, g := range echoActive {
		restoreTermios(fd, &g.orig)
		delete(echoActive, fd)
	}
	if sigCh == ch {
		signal.Stop(ch)
		close(done)
		sigCh, sigDone = nil, nil
	} else {
		signal.Stop(ch)
	}
	echoMu.Unlock()

	if s, ok := sig.(unix.Signal); ok {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		_ = unix.Tgkill(os.Getpid(), unix.Gettid(), s)
	}
}

func onceRestore(fd int) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			releaseEcho(fd)
		})
	}
}

func releaseEcho(fd int) {
	echoMu.Lock()
	defer echoMu.Unlock()
	g, ok := echoActive[fd]
	if !ok {
		return
	}
	g.count--
	if g.count > 0 {
		return
	}
	delete(echoActive, fd)
	restoreTermios(fd, &g.orig)
	if len(echoActive) == 0 && sigCh != nil {
		signal.Stop(sigCh)
		close(sigDone)
		sigCh, sigDone = nil, nil
	}
}

// restoreTermios discards unread terminal input before re-enabling ECHO.
// On Linux PTYs, master writes land in the slave TTY flip buffer and are
// echoed asynchronously by kworker's flush_to_ldisc -> n_tty_receive_buf2.
// Calling TCIFLUSH while ECHO is still disabled runs tty_buffer_flush() under
// tty->port->buf.lock, serializing against flush_to_ldisc and dropping both
// flip-buffer and line-discipline bytes before TCSETS re-enables ECHO.
// TCSETSF (TCSAFLUSH) is insufficient on Linux because set_termios() applies
// tty_set_termios() (re-enabling ECHO) before calling tty_ldisc_flush().
func restoreTermios(fd int, orig *unix.Termios) {
	_ = unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIFLUSH)
	_ = unix.IoctlSetTermios(fd, unix.TCSETS, orig)
}

// Read reads one value from in. When terminal is true, it disables echo before
// writing prompt to errOut (when hide is true and in is a terminal file), then
// reads a single line and restores the terminal mode on return. When terminal
// is false, it reads all of stdin and strips one trailing line break. Empty or
// non-UTF-8 input returns a usage error (exit 2). The read value is never
// included in any error message.
func Read(in io.Reader, errOut io.Writer, terminal, hide bool, prompt, commandName string) (string, error) {
	if !terminal {
		raw, err := io.ReadAll(in)
		if err != nil {
			return "", failure.Usagef("Cannot read the value from stdin: %v", err)
		}
		text := trimTrailingNewline(string(raw))
		if text == "" {
			return "", failure.Usagef("Nothing on stdin: pipe the value in, as in `printf %%s ... | %s`. Nothing was sent.", commandName)
		}
		if !utf8.ValidString(text) {
			return "", failure.Usagef("The value on stdin is not UTF-8 text. Nothing was sent.")
		}
		return text, nil
	}
	if hide {
		restore, err := SuppressEcho(in)
		if err != nil {
			return "", failure.Usagef("Cannot hide input on the terminal: %v", err)
		}
		defer restore()
	}
	if prompt != "" && errOut != nil {
		_, _ = fmt.Fprint(errOut, prompt)
	}
	line, err := readLine(in)
	if hide && errOut != nil {
		_, _ = fmt.Fprintln(errOut)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return "", failure.Usagef("Cannot read the value from the terminal: %v", err)
	}
	return validateTerminal(line)
}

func readLine(in io.Reader) (string, error) {
	var buf [1]byte
	var out []byte
	for {
		n, err := in.Read(buf[:])
		if n > 0 {
			switch buf[0] {
			case '\b':
				if len(out) > 0 {
					out = out[:len(out)-1]
				}
			case '\n':
				return string(out), nil
			case '\r':
				// ICRNL maps CR to LF on a TTY; CRLF in a non-TTY reader ends at LF.
			default:
				out = append(out, buf[0])
			}
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(out) > 0 {
				return string(out), nil
			}
			return string(out), err
		}
	}
}

func validateTerminal(raw string) (string, error) {
	text := trimTrailingNewline(raw)
	if text == "" {
		return "", failure.Usagef("Nothing was entered. Nothing was sent.")
	}
	if !utf8.ValidString(text) {
		return "", failure.Usagef("The value is not UTF-8 text. Nothing was sent.")
	}
	return text, nil
}

func trimTrailingNewline(s string) string {
	return strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")
}
