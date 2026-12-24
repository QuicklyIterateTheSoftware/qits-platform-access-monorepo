package testkit

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCoverFolder(t *testing.T) {
	shared := t.TempDir()
	t.Setenv("GOCOVERDIR", shared)
	t.Run("two", func(t *testing.T) {
		one, two := CoverFolder(t), CoverFolder(t)
		if one == two {
			t.Fatal("one folder for both:", one)
		}
		for _, path := range []string{one + "/covmeta.x", one + "/covcounters.1", two + "/covmeta.x", two + "/covcounters.2"} {
			content := filepath.Base(path)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	})
	entries, err := os.ReadDir(shared)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			t.Error("a folder is left:", entry.Name())
		}
		names = append(names, entry.Name())
	}
	if want := []string{"covcounters.1", "covcounters.2", "covmeta.x"}; !slices.Equal(names, want) {
		t.Error(names)
	}
	t.Setenv("GOCOVERDIR", "")
	if folder := CoverFolder(t); folder != "" {
		t.Error("a folder without coverage:", folder)
	}
}
