// Command holder is another qits for a test: it takes the lock of the file in
// HOLDER_LOCK as `qits agents adhoc hold` does, says so, and waits. With the last
// word "deaf" it does not end when it is told to.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

func main() {
	lock, err := private.TryAcquire(os.Getenv("HOLDER_LOCK"))
	if err != nil || lock == nil {
		fmt.Println("no lock", err)
		os.Exit(1)
	}
	if os.Args[len(os.Args)-1] == "deaf" {
		signal.Ignore(syscall.SIGTERM)
	}
	fmt.Println("holds")
	time.Sleep(time.Minute)
	lock.Release()
}
