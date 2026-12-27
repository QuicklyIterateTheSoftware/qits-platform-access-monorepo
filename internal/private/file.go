// Package private keeps files only their owner may read: folders 0700, files
// 0600, each file replaced whole.
package private

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Folder makes the folder, and closes an existing one to everybody else. One
// of another user is refused.
func Folder(dir string) error {
	if err := Allowed(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err == nil {
		err = owned(dir, info)
	}
	if err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// Own makes the folder. One that somebody else owns or can write is refused.
func Own(dir string) error {
	if err := Allowed(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || !Ours(info) {
		return fmt.Errorf("%s is no folder that only you can write", dir)
	}
	return nil
}

// Mine is Own, but first closes a folder of ours that others can write: an
// older qits made some with the umask. A link is never followed.
func Mine(dir string) error {
	if info, err := os.Lstat(dir); err == nil && info.IsDir() && ownedByUs(info) && !Ours(info) {
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
	}
	return Own(dir)
}

func ownedByUs(info os.FileInfo) bool {
	owner, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(owner.Uid) == Euid()
}

// Ours says whether only this user can write the file.
func Ours(info os.FileInfo) bool {
	return ownedByUs(info) && info.Mode().Perm()&0o022 == 0
}

// Sync waits until the disk has the file. A test that no crash can hurt has its
// own: on a busy disk each call takes seconds.
var Sync = (*os.File).Sync

// Write replaces the file in one step, so a reader never sees half of it and
// a crash loses neither the old content nor the new.
func Write(path string, content []byte) error {
	if err := Folder(filepath.Dir(path)); err != nil {
		return err
	}
	return Swap(path, content, 0o600)
}

// Cache is Write for what can be had again: it does not wait for the disk. A
// reader never sees half of the file, but after a crash of the machine it may
// be empty.
func Cache(path string, content []byte) error {
	if err := Folder(filepath.Dir(path)); err != nil {
		return err
	}
	return swap(path, content, 0o600, func(*os.File) error { return nil })
}

// Replace is Write for a file in a folder of the person's own: the folder
// keeps its mode, and a symbolic link stays one and gets the content behind it.
func Replace(path string, content []byte, mode os.FileMode) error {
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return err
		}
	}
	if err := Allowed(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return Swap(path, content, mode)
}

// Swap replaces what is at the path, a symbolic link too. The folder is there.
func Swap(path string, content []byte, mode os.FileMode) error {
	return swap(path, content, mode, Sync)
}

func swap(path string, content []byte, mode os.FileMode, sync func(*os.File) error) error {
	dir := filepath.Dir(path)
	temporary, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(content)
	if err == nil && mode != 0o600 {
		err = temporary.Chmod(mode)
	}
	if err == nil {
		err = sync(temporary)
	}
	if closed := temporary.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(temporary.Name(), path)
	}
	if err != nil {
		return err
	}
	if folder, err := os.Open(dir); err == nil {
		_ = sync(folder) // not every file system can; the rename is done
		folder.Close()
	}
	return nil
}

// Read reads a file that only this user can have written.
func Read(path string) ([]byte, os.FileInfo, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || !Ours(info) {
		return nil, nil, fmt.Errorf("%s may have been written by somebody else", path)
	}
	content := make([]byte, info.Size())
	n, err := file.ReadAt(content, 0)
	if n == len(content) {
		err = nil
	}
	return content[:n], info, err
}
