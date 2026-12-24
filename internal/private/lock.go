package private

import (
	"errors"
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
func Acquire(path string) (*Lock, error) { return acquire(path, syscall.F_SETLKW) }

// TryAcquire takes the lock when it is free now; nil when somebody holds it.
func TryAcquire(path string) (*Lock, error) {
	lock, err := acquire(path, syscall.F_SETLK)
	if errors.Is(err, errHeld) || errors.Is(err, syscall.EAGAIN) {
		return nil, nil
	}
	return lock, err
}

var errHeld = errors.New("this process holds the lock")

func acquire(path string, how int) (*Lock, error) {
	path, err := filepath.Abs(path)
	if err == nil {
		err = Allowed(path)
	}
	if err != nil {
		return nil, err
	}
	held, _ := gates.LoadOrStore(path, make(chan struct{}, 1))
	gate := held.(chan struct{})
	if how == syscall.F_SETLK {
		select {
		case gate <- struct{}{}:
		default:
			return nil, errHeld
		}
	} else {
		gate <- struct{}{}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		<-gate
		return nil, err
	}
	whole := syscall.Flock_t{Type: syscall.F_WRLCK}
	for {
		err = syscall.FcntlFlock(file.Fd(), how, &whole)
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

// Holder is the process that holds the lock: 0 when nobody does, or this one.
func Holder(path string) (pid int, err error) {
	lock, err := TryAcquire(path)
	if err != nil {
		return 0, err
	}
	if lock != nil {
		lock.Release()
		return 0, nil
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	held, _ := gates.Load(path)
	gate := held.(chan struct{})
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	default:
		return 0, nil // this process has it
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	whole := syscall.Flock_t{Type: syscall.F_WRLCK}
	if err := syscall.FcntlFlock(file.Fd(), syscall.F_GETLK, &whole); err != nil {
		return 0, &os.PathError{Op: "look at the lock", Path: path, Err: err}
	}
	if whole.Type == syscall.F_UNLCK {
		return 0, nil
	}
	return int(whole.Pid), nil
}
