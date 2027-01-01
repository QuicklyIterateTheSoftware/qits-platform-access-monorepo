package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/winsetup"
)

const (
	probeTimeout = 30 * time.Second
	// stale: a download this old was left by a killed process.
	stale = time.Hour
	// The Java CLI uses the same names, so each clears the other's.
	temporary = ".qits-update-*.tmp"
)

type updater struct {
	store     store
	running   string         // version
	installed string         // path, symlinks resolved
	before    os.FileInfo    // of installed, at the start; nil when there is none
	staging   string         // for a download when installed's folder is not writable
	configDir string         // $XDG_CONFIG_HOME/qits
	trayHost  *winsetup.Host // optional override for tests
}

// writable: a rename needs the folder, not the file.
func (u *updater) writable() bool {
	const write, search = 2, 1
	return syscall.Access(filepath.Dir(u.installed), write|search) == nil
}

// install replaces the installed file by the version, and says so. The new
// file is checked beside it and then renamed, so a command that starts at any
// moment runs the old file or the new one.
func (u *updater) install(ctx context.Context, version string) (string, error) {
	if !u.writable() {
		return "", u.stage(ctx, version)
	}
	file, err := u.fetch(ctx, version, filepath.Dir(u.installed), u.before)
	if err != nil {
		return "", err
	}
	defer os.Remove(file) // gone after the rename
	if now, err := os.Stat(u.installed); err != nil || !os.SameFile(now, u.before) {
		// Its version may be newer than ours: never go back.
		if theirs, err := versionOf(ctx, u.installed); err == nil && isRelease(theirs) && !newer(version, theirs) {
			return fmt.Sprintf("Another run has already updated qits to %s.", theirs), nil
		}
		return "", failure.Failedf("%s was changed during the update. Nothing was replaced. Run `qits update` again.", u.installed)
	}
	if err := os.Rename(file, u.installed); err != nil {
		return "", failure.Failedf("Cannot replace %s: %v. qits %s is still installed.", u.installed, reason(err), u.running)
	}
	return fmt.Sprintf("Updated qits from %s to %s.", u.running, version), nil
}

// stage leaves the checked download for the person to install. It is always
// an error: qits is not updated.
func (u *updater) stage(ctx context.Context, version string) error {
	if u.staging == "" {
		return failure.Failedf("%s is not writable, and there is no cache folder for the download: HOME is not set.", filepath.Dir(u.installed))
	}
	file, err := u.fetch(ctx, version, u.staging, nil)
	if err != nil {
		return err
	}
	defer os.Remove(file)
	kept := filepath.Join(u.staging, "qits-"+version)
	if err := os.Rename(file, kept); err != nil {
		return failure.Failedf("Cannot keep the download in %s: %v.", u.staging, reason(err))
	}
	return failure.Failedf("qits %s is released, but %s is not writable, so qits %s cannot replace itself.\n"+
		"The new version is downloaded and checked. Install it with:\n  sudo install -m 755 %s %s",
		version, filepath.Dir(u.installed), u.running, kept, u.installed)
}

// fetch downloads the version into the folder under a temporary name and
// checks it: length, digest, and what it answers to -V. It gets the mode and
// owner of like, else 755. A failure leaves nothing behind.
func (u *updater) fetch(ctx context.Context, version, dir string, like os.FileInfo) (path string, err error) {
	size, digest, err := u.store.describe(ctx, version)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return "", failure.Failedf("Cannot write in %s: %v.", dir, reason(err))
	}
	clearStale(dir)
	file, err := os.CreateTemp(dir, temporary)
	if err != nil {
		return "", failure.Failedf("Cannot write in %s: %v.", dir, reason(err))
	}
	defer func() {
		file.Close()
		if err != nil {
			os.Remove(file.Name())
		}
	}()
	sum := sha256.New()
	if err = u.store.download(ctx, version, io.MultiWriter(file, sum)); err != nil {
		return "", err
	}
	info, err := file.Stat()
	if err == nil {
		err = own(file, like)
	}
	if err == nil {
		err = file.Sync() // else a crash can leave an empty qits
	}
	if err == nil {
		err = file.Close() // a file open for writing does not run
	}
	if err != nil {
		return "", failure.Failedf("Cannot check the download of qits %s: %v. Nothing was replaced.", version, reason(err))
	}
	if info.Size() != size {
		return "", failure.Failedf("The download of qits %s is %d bytes, not the %d the store announced. Nothing was replaced.", version, info.Size(), size)
	}
	if fmt.Sprintf("sha256:%x", sum.Sum(nil)) != digest {
		return "", failure.Failedf("The download of qits %s does not have the sha256 digest the store announced. Nothing was replaced.", version)
	}
	answer, err := versionOf(ctx, file.Name())
	if err != nil {
		return "", failure.Failedf("The downloaded qits %s does not run (%v). Nothing was replaced.", version, reason(err))
	}
	if answer != version {
		return "", failure.Failedf("The downloaded qits %s says its version is '%.80s', not %s. Nothing was replaced.",
			version, strings.Join(strings.Fields(answer), " "), version)
	}
	return file.Name(), nil
}

// own gives the file the mode and, as far as this user may, the owner of like.
func own(file *os.File, like os.FileInfo) error {
	if like == nil {
		return file.Chmod(0o755)
	}
	if of, ok := like.Sys().(*syscall.Stat_t); ok && file.Chown(int(of.Uid), int(of.Gid)) != nil {
		_ = file.Chown(-1, int(of.Gid))
	}
	return file.Chmod(like.Mode().Perm())
}

// versionOf is what the program answers to -V.
func versionOf(ctx context.Context, program string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, program, "-V")
	command.WaitDelay = time.Second // a child of it may keep stdout open
	var out bytes.Buffer
	command.Stdout = &out
	err := command.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("-V did not answer within %s", probeTimeout)
	case errors.As(err, &exit):
		return "", fmt.Errorf("-V: %s", exit)
	}
	return strings.TrimSpace(out.String()), err
}

func clearStale(dir string) {
	files, _ := filepath.Glob(filepath.Join(dir, temporary))
	for _, file := range files {
		if info, err := os.Lstat(file); err == nil && time.Since(info.ModTime()) > stale {
			os.Remove(file)
		}
	}
}

// reason leaves out the paths, which the message around it has.
func reason(err error) error {
	var path *os.PathError
	var link *os.LinkError
	switch {
	case errors.As(err, &path):
		return path.Err
	case errors.As(err, &link):
		return link.Err
	}
	return err
}
