package session

import (
	"os"
	"os/signal"
	"runtime"

	"golang.org/x/sys/unix"
)

// finish runs what must not be cut short: after a refresh the idp has spent the
// old token, and only the answer has the new one. A signal to end this process
// waits for it, and is then sent again. do has a time limit of its own.
func finish(do func()) {
	var ends []os.Signal
	for _, one := range []os.Signal{os.Interrupt, unix.SIGTERM, unix.SIGHUP} {
		if !signal.Ignored(one) {
			ends = append(ends, one)
		}
	}
	if len(ends) == 0 { // Notify would take all signals then
		do()
		return
	}
	came := make(chan os.Signal, 1)
	signal.Notify(came, ends...)
	do()
	signal.Stop(came)
	select {
	case one := <-came:
		// To this thread, so that it arrives before anything else is done.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		_ = unix.Tgkill(os.Getpid(), unix.Gettid(), one.(unix.Signal))
	default:
	}
}
