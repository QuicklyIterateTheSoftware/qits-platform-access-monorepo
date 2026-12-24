package testkit

import (
	"os"
	"path/filepath"
	"testing"
)

// CoverFolder is a GOCOVERDIR for one started process, or "" without coverage.
// Go names its temporary meta file by the time alone, so two processes started
// at once would take each other's in a shared folder. The files go up to the
// shared folder at the end: counter files have names of their own and the
// covmeta files of one binary are equal, so moving them is safe.
func CoverFolder(t *testing.T) string {
	t.Helper()
	shared := os.Getenv("GOCOVERDIR")
	if shared == "" {
		return ""
	}
	own, err := os.MkdirTemp(shared, "run-")
	if err != nil {
		t.Error(err)
		return ""
	}
	t.Cleanup(func() {
		files, err := os.ReadDir(own)
		if err != nil {
			t.Error(err)
		}
		for _, file := range files {
			if err := os.Rename(filepath.Join(own, file.Name()), filepath.Join(shared, file.Name())); err != nil {
				t.Error(err)
			}
		}
		if err := os.Remove(own); err != nil {
			t.Error(err)
		}
	})
	return own
}
