// Command qits is the qits CLI in Go. It has the generated commands and those
// written in Go; the Java CLI inside this file has all others.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/java"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/mcpserver"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/update"
)

// handWritten are the commands written in Go. docs/commands.md says why each
// is not generated.
var handWritten = []handwritten.Command{
	update.Command,
}

// owned are the commands Go answers. All others go to the Java CLI until the
// task that moves them adds them here.
var owned = []string{"update"}

// publishAlias is a name for this file that means `qits artifacts publish`.
const publishAlias = "qits-publish"

// version is set by the release: -ldflags "-X main.version=...".
var version = "unknown"

func main() {
	shipped, err := index.Shipped()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	env := platform.ProcessEnv()
	handWritten := append(handWritten, mcpserver.Command(shipped, handWritten))
	services := &platform.Platform{Env: env, Err: os.Stderr}
	app := &cli.App{
		In: os.Stdin, Terminal: terminal(os.Stdin), Width: columns(os.Stdout), Out: os.Stdout, Err: os.Stderr,
		Platform: services, Version: version, Spawn: spawn, HandWritten: handWritten, Owned: owned,
		Store: &index.Store{Platform: services, Shipped: shipped, Dir: index.CacheDir(env)},
	}
	if java.Carried() {
		app.Java = func() error {
			installed, err := filepath.EvalSymlinks("/proc/self/exe")
			if err != nil { // replaced since the start
				installed = ""
			}
			cache := index.CacheDir(env)
			if cache != "" {
				cache = filepath.Dir(cache)
			}
			return java.Run(java.Folders(cache, env["HOME"], env.Mode() != platform.Workstation), os.Args, os.Environ(), installed)
		}
	}
	args := os.Args[1:]
	if filepath.Base(os.Args[0]) == publishAlias {
		args = append([]string{"artifacts", "publish"}, args...) // Java reads the name itself
	}
	os.Exit(app.Run(context.Background(), args))
}

// terminal says whether a person would have to type the input.
func terminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

// columns is the width of the terminal the file is, else 0.
func columns(file *os.File) int {
	var size struct{ rows, columns, x, y uint16 }
	_, _, failed := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	switch {
	case failed != 0:
		return 0
	case size.columns == 0: // a terminal that does not know
		return 80
	}
	return int(size.columns)
}

// spawn starts this program without waiting for it. It outlives this one and
// says nothing.
func spawn(args ...string) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	process := exec.Command(self, args...)
	process.Dir = "/"
	process.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if process.Start() == nil {
		_ = process.Process.Release()
	}
}
