package private

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Nowhere is the home of a user without one. Nothing can be made below it.
const Nowhere = "/dev/null/no-home"

// ErrNoHome is why nothing is written below Nowhere.
var ErrNoHome = errors.New("there is no home folder to write to: HOME is not set, and the system knows none for this user. Set HOME to an absolute path")

// Euid is the user. A test has its own.
var Euid = os.Geteuid

// Allowed refuses a path where a write would lock its owner out: root with the
// HOME of a person (`sudo -E`) would leave files that only root can read.
func Allowed(path string) error {
	if path == Nowhere || strings.HasPrefix(path, Nowhere+"/") {
		return ErrNoHome
	}
	if Euid() != 0 {
		return nil
	}
	for at := path; ; at = filepath.Dir(at) { // the first that exists
		if info, err := os.Stat(at); err == nil {
			return owned(at, info)
		}
		if at == filepath.Dir(at) {
			return nil
		}
	}
}

func owned(path string, info os.FileInfo) error {
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(owner.Uid) == Euid() {
		return nil
	}
	return fmt.Errorf("%s belongs to another user (uid %d), so nothing is written there. Run qits as that user, without sudo, or with a HOME of your own (`sudo -H`)", path, owner.Uid)
}
