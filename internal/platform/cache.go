package platform

import (
	"fmt"
	"os"
	"path/filepath"
)

// CacheHome is $XDG_CACHE_HOME/qits, else ~/.cache/qits, else "".
func (e Env) CacheHome() string {
	if stated := e["XDG_CACHE_HOME"]; filepath.IsAbs(stated) {
		return filepath.Join(stated, "qits")
	}
	if home := e["HOME"]; filepath.IsAbs(home) {
		return filepath.Join(home, ".cache", "qits")
	}
	return ""
}

// CacheFolders are where the named cache may be, the best first: below
// CacheHome, and in the temporary folder for a home that is missing, read-only
// or not ours. A workspace uses its home for neither: its repository is cloned
// there, and git refuses a folder that is not empty.
func (e Env) CacheFolders(name string) []string {
	temporary := filepath.Join(os.TempDir(), fmt.Sprintf("qits-%d-%s", os.Geteuid(), name))
	cache := e.CacheHome()
	switch {
	case cache == "":
		return []string{temporary}
	case !e.workspace():
		return []string{filepath.Join(cache, name), temporary}
	case filepath.IsAbs(e["XDG_CACHE_HOME"]): // stated, so it is no clone
		return []string{temporary, filepath.Join(cache, name)}
	}
	return []string{temporary}
}

// workspace: the build of a workspace's image says it only by a home all can
// write.
func (e Env) workspace() bool {
	info, err := os.Stat(e["HOME"])
	return e.Mode() != Workstation || err == nil && info.Mode().Perm()&0o002 != 0
}
