// Package java hands a command line over to the Java CLI, which this file
// carries compressed. It unpacks it once and replaces this process by it.
package java

import (
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

const (
	// Variable tells the Java CLI "<its process id>:<the installed file>",
	// which its own /proc/self/exe no longer does. Java believes only a value
	// with its own process id, so one from outside counts for nothing.
	Variable = "QITS_CLI_INSTALLED"
	// name of the unpacked file. The Java CLI would update a file named qits*,
	// and takes one named java for a JVM.
	name = "cli"
	// link to it is what runs, so that `ps` and `pgrep -x qits` find qits.
	link = "qits"
	// unused: a copy nobody started for this long goes when a new one comes.
	unused = 24 * time.Hour
)

// Carried says whether this build has the Java CLI: a plain `go build` has not.
func Carried() bool { return sum != "" }

// Folders are where the copy may be, the best first: the cache, and the
// temporary folder for a home that is missing, read-only or not ours. In a
// container the temporary folder is first: a workspace's home is where its
// repository is cloned, and git refuses a folder that is not empty.
func Folders(cache, home string, container bool) []string {
	temporary := filepath.Join(os.TempDir(), fmt.Sprintf("qits-%d", os.Geteuid()))
	if cache == "" {
		return []string{temporary}
	}
	cache = filepath.Join(cache, "cli")
	// The build of a workspace's image says it only by a home all can write.
	if info, err := os.Stat(home); container || err == nil && info.Mode().Perm()&0o002 != 0 {
		return []string{temporary, cache}
	}
	return []string{cache, temporary}
}

// Run replaces this process by the Java CLI, with the same arguments,
// environment, files and terminal. It returns only when it cannot.
func Run(folders, args, env []string, installed string) error {
	env = append(without(env, Variable), fmt.Sprintf("%s=%d:%s", Variable, os.Getpid(), installed))
	var reasons []string
	for _, folder := range folders {
		file, err := unpacked(folder, sum, packed)
		if err == nil {
			err = &os.PathError{Op: "start", Path: file, Err: syscall.Exec(file, args, env)}
		}
		reasons = append(reasons, err.Error())
	}
	return failure.Failedf("qits cannot start a part of itself:\n  %s\nSet XDG_CACHE_HOME or TMPDIR to a folder of yours that programs can run from.",
		strings.Join(reasons, "\n  "))
}

func without(env []string, variable string) []string {
	var kept []string
	for _, entry := range env {
		if !strings.HasPrefix(entry, variable+"=") {
			kept = append(kept, entry)
		}
	}
	return kept
}

// unpacked is the copy in the folder, made when it is missing or damaged. Its
// content is checked on every start.
func unpacked(folder, sum, packed string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(folder), 0o700); err != nil {
		return "", err
	}
	dir := filepath.Join(folder, sum[:32])
	for _, own := range []string{folder, dir} {
		if err := ownFolder(own); err != nil {
			return "", err
		}
	}
	start := filepath.Join(dir, link)
	if check(dir, sum) == nil {
		return start, nil
	}
	if err := unpack(dir, packed); err != nil {
		return "", err
	}
	if err := check(dir, sum); err != nil {
		return "", err
	}
	clear(folder, dir)
	return start, nil
}

// ownFolder makes the folder. One that somebody else owns or can write is
// refused, as they could change what runs.
func ownFolder(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || !ours(info) {
		return fmt.Errorf("%s is no folder that only you can write", path)
	}
	return nil
}

func ours(info os.FileInfo) bool {
	owner, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(owner.Uid) == os.Geteuid() && info.Mode().Perm()&0o022 == 0
}

func check(dir, sum string) error {
	path := filepath.Join(dir, name)
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !ours(info) {
		return fmt.Errorf("%s is no file that only you can write", path)
	}
	if to, err := os.Readlink(filepath.Join(dir, link)); err != nil || to != name {
		return fmt.Errorf("%s has no link to %s", dir, name)
	}
	got, err := Sum(file, info.Size())
	if err != nil {
		return err
	}
	if got != sum {
		return fmt.Errorf("%s does not have the content this qits carries", path)
	}
	if time.Since(info.ModTime()) > unused/24 {
		_ = os.Chtimes(path, time.Time{}, time.Now()) // still used
	}
	return nil
}

// unpack puts the copy in place in one step. Two processes at once each make
// their own, and the last one stays.
func unpack(dir, packed string) error {
	from, err := gzip.NewReader(strings.NewReader(packed))
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // gone after the rename
	_, err = io.Copy(file, from)
	if err == nil {
		err = file.Chmod(0o500)
	}
	if closed := file.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	linked := file.Name() + "-link"
	if err := os.Symlink(name, linked); err != nil {
		return err
	}
	defer os.Remove(linked)
	if err := os.Rename(linked, filepath.Join(dir, link)); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, name))
}

// clear removes the copies of other versions that nobody uses.
func clear(folder, keep string) {
	dirs, _ := filepath.Glob(filepath.Join(folder, "*"))
	for _, dir := range dirs {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			info, err = os.Lstat(dir)
		}
		if err == nil && dir != keep && time.Since(info.ModTime()) > unused {
			_ = os.RemoveAll(dir)
		}
	}
}

// block is what one goroutine hashes at a time.
const block = 1 << 20

// Sum is the SHA-256 of the SHA-256 of each block, in hexadecimal. It is as
// strong as the plain digest, and uses all cores: every start waits for it.
func Sum(file io.ReaderAt, size int64) (string, error) {
	sums := make([][sha256.Size]byte, (size+block-1)/block)
	var next atomic.Int64
	var failed atomic.Pointer[error]
	var wait sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(sums), 8) {
		wait.Go(func() {
			buffer := make([]byte, block)
			for {
				i := next.Add(1) - 1
				if i >= int64(len(sums)) {
					return
				}
				part := buffer[:min(block, size-i*block)]
				if n, err := file.ReadAt(part, i*block); n < len(part) {
					failed.Store(&err)
					return
				}
				sums[i] = sha256.Sum256(part)
			}
		})
	}
	wait.Wait()
	if err := failed.Load(); err != nil {
		return "", *err
	}
	whole := sha256.New()
	for _, sum := range sums {
		whole.Write(sum[:])
	}
	return fmt.Sprintf("%x", whole.Sum(nil)), nil
}
