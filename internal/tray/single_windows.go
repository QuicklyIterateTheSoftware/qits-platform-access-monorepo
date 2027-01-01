//go:build windows

package tray

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

const (
	// SingleInstanceMutexName prevents multiple tray icons from running at once.
	SingleInstanceMutexName = `Local\QitsWindowsTray`
	// StopEventName is signaled by `qits-tray.exe --quit` to stop a running instance cleanly.
	StopEventName = `Local\QitsWindowsTrayStop`
)

// ErrAlreadyRunning is returned when another qits-tray instance already holds the mutex.
var ErrAlreadyRunning = errors.New("qits-tray is already running")

// InstanceGuard holds the single-instance mutex and stop event handles.
type InstanceGuard struct {
	mutex     windows.Handle
	stopEvent windows.Handle
}

// AcquireInstance acquires the named mutex and creates/resets the stop event.
func AcquireInstance() (*InstanceGuard, error) {
	mutexName, err := windows.UTF16PtrFromString(SingleInstanceMutexName)
	if err != nil {
		return nil, err
	}
	mutex, err := windows.CreateMutex(nil, true, mutexName)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			if mutex != 0 {
				_ = windows.CloseHandle(mutex)
			}
			return nil, ErrAlreadyRunning
		}
		return nil, err
	}

	eventName, err := windows.UTF16PtrFromString(StopEventName)
	if err != nil {
		_ = windows.ReleaseMutex(mutex)
		_ = windows.CloseHandle(mutex)
		return nil, err
	}
	ev, err := windows.CreateEvent(nil, 1, 0, eventName)
	if err != nil {
		_ = windows.ReleaseMutex(mutex)
		_ = windows.CloseHandle(mutex)
		return nil, err
	}
	_ = windows.ResetEvent(ev)
	return &InstanceGuard{mutex: mutex, stopEvent: ev}, nil
}

// WatchStop blocks until another process signals StopEventName, then calls onStop.
func (g *InstanceGuard) WatchStop(onStop func()) {
	if g == nil || g.stopEvent == 0 {
		return
	}
	go func() {
		_, _ = windows.WaitForSingleObject(g.stopEvent, windows.INFINITE)
		if onStop != nil {
			onStop()
		}
	}()
}

// Close releases the mutex and closes both kernel handles.
func (g *InstanceGuard) Close() {
	if g == nil {
		return
	}
	if g.stopEvent != 0 {
		_ = windows.SetEvent(g.stopEvent)
		_ = windows.CloseHandle(g.stopEvent)
		g.stopEvent = 0
	}
	if g.mutex != 0 {
		_ = windows.ReleaseMutex(g.mutex)
		_ = windows.CloseHandle(g.mutex)
		g.mutex = 0
	}
}

// SignalQuit signals any running qits-tray instance to exit cleanly and waits
// briefly for the instance mutex to become free so upgrades can replace the binary.
func SignalQuit(wait time.Duration) bool {
	eventName, err := windows.UTF16PtrFromString(StopEventName)
	if err != nil {
		return false
	}
	ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, eventName)
	if err != nil {
		return false
	}
	_ = windows.SetEvent(ev)
	_ = windows.CloseHandle(ev)

	if wait <= 0 {
		return true
	}
	mutexName, err := windows.UTF16PtrFromString(SingleInstanceMutexName)
	if err != nil {
		return true
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		m, merr := windows.CreateMutex(nil, true, mutexName)
		if merr == nil {
			_ = windows.ReleaseMutex(m)
			_ = windows.CloseHandle(m)
			return true
		}
		if m != 0 {
			_ = windows.CloseHandle(m)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true
}
