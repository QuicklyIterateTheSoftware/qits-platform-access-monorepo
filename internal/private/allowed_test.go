package private

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// asRoot makes this process root to the eyes of the package, and the folder
// one of a person.
func asRoot(t *testing.T, folder string) {
	t.Helper()
	if os.Geteuid() == 0 { // in a container
		if err := os.Chown(folder, 1000, 1000); err != nil {
			t.Fatal(err)
		}
		return
	}
	Euid = func() int { return 0 }
	t.Cleanup(func() { Euid = os.Geteuid })
}

func TestRootLeavesNothingInTheHomeOfAPerson(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, "qits")
	if err := os.Mkdir(config, 0o750); err != nil {
		t.Fatal(err)
	}
	asRoot(t, home)
	asRoot(t, config)
	refused := func(name string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "belongs to another user") {
			t.Error(name, err)
		}
	}
	for _, dir := range []string{config, filepath.Join(home, "new", "deep")} {
		_, err := Acquire(filepath.Join(dir, "x.lock"))
		refused("lock", err)
		_, err = TryAcquire(filepath.Join(dir, "x.lock"))
		refused("try", err)
		refused("write", Write(filepath.Join(dir, "x"), nil))
		refused("replace", Replace(filepath.Join(dir, "x"), nil, 0o600))
		refused("folder", Folder(dir))
		refused("own", Own(dir))
		refused("mine", Mine(dir))
	}
	if left, _ := os.ReadDir(home); len(left) != 1 {
		t.Error(left)
	}
	if left, _ := os.ReadDir(config); len(left) != 0 {
		t.Error(left)
	}
	if info, _ := os.Stat(config); info.Mode().Perm() != 0o750 {
		t.Error(info.Mode())
	}
}

func TestAFolderOfAnotherUser(t *testing.T) {
	dir := t.TempDir()
	Euid = func() int { return 4711 }
	defer func() { Euid = os.Geteuid }()
	if err := Folder(dir); err == nil || !strings.Contains(err.Error(), "belongs to another user") {
		t.Error(err)
	}
	if err := Replace(filepath.Join(dir, "x"), nil, 0o600); err != nil { // as in /tmp
		t.Error(err)
	}
}

func TestNowhere(t *testing.T) {
	for _, path := range []string{Nowhere, Nowhere + "/.npmrc"} {
		if err := Replace(path, nil, 0o600); !errors.Is(err, ErrNoHome) {
			t.Error(path, err)
		}
	}
}
