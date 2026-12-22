package private

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// Lock is an exclusive fcntl lock on a file, the kind Java's FileChannel.lock
// takes. flock(2) would not exclude the Java CLI.
//
// Two traps. fcntl locks do not work between goroutines, so a gate for each
// path comes first. And closing any descriptor of the file drops the lock of
// the whole process, so the file is opened only behind the gate and nothing
// else may open it.
type Lock struct {
	file *os.File
	gate chan struct{}
}

var gates sync.Map // path to chan struct{}

// Acquire waits until the lock is free and takes it. The file is made 0600.
func Acquire(path string) (*Lock, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	held, _ := gates.LoadOrStore(path, make(chan struct{}, 1))
	gate := held.(chan struct{})
	gate <- struct{}{}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		<-gate
		return nil, err
	}
	whole := syscall.Flock_t{Type: syscall.F_WRLCK}
	for {
		err = syscall.FcntlFlock(file.Fd(), syscall.F_SETLKW, &whole)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		file.Close()
		<-gate
		return nil, &os.PathError{Op: "lock", Path: path, Err: err}
	}
	return &Lock{file, gate}, nil
}

// Release gives the lock back: closing the file drops it.
func (l *Lock) Release() {
	l.file.Close()
	<-l.gate
}
