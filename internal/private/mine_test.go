package private

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMine(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a/b")
	mode := func(path string) os.FileMode {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	if err := Mine(dir); err != nil || mode(dir) != 0o700 {
		t.Error(err)
	}
	if err := os.Chmod(dir, 0o775); err != nil {
		t.Fatal(err)
	}
	link := dir + "-link"
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if Mine(link) == nil || mode(dir) != 0o775 {
		t.Error("the link was followed")
	}
	if err := Mine(dir); err != nil || mode(dir) != 0o700 {
		t.Error(err)
	}
	if os.Geteuid() != 0 && Mine("/usr") == nil {
		t.Error("/usr is not ours")
	}
}
