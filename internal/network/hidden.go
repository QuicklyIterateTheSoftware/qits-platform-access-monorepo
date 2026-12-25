package network

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"

	"golang.org/x/sys/unix"
)

// askHidden asks for one line that the terminal does not show. The echo is off
// before the question is there: a line pasted as soon as it appears stays
// hidden too. A signal that ends the program gives the terminal back first.
func askHidden(in *os.File, out io.Writer, question string) string {
	fd := int(in.Fd())
	before, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return ""
	}
	var ends []os.Signal
	for _, one := range []os.Signal{unix.SIGINT, unix.SIGTERM, unix.SIGHUP, unix.SIGQUIT} {
		if !signal.Ignored(one) {
			ends = append(ends, one)
		}
	}
	came := make(chan os.Signal, 1)
	if len(ends) > 0 { // Notify would take all signals then
		signal.Notify(came, ends...)
		defer signal.Stop(came)
	}
	hidden := *before
	hidden.Lflag &^= unix.ECHO
	hidden.Lflag |= unix.ICANON | unix.ISIG
	hidden.Iflag |= unix.ICRNL
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &hidden); err != nil {
		return ""
	}
	giveBack := func() {
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, before)
		fmt.Fprintln(out)
	}

	fmt.Fprint(out, question)
	line := make(chan string, 1)
	go func() {
		typed := make([]byte, 4096) // one read is one line, and no longer than this
		n, _ := in.Read(typed)
		line <- string(typed[:max(n, 0)])
	}()
	select {
	case typed := <-line:
		giveBack()
		return typed
	case one := <-came:
		giveBack()
		signal.Stop(came)
		// To this thread, so that it arrives before anything else is done.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		_ = unix.Tgkill(os.Getpid(), unix.Gettid(), one.(unix.Signal))
		return ""
	}
}
