package java

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func pack(t *testing.T, content string) (sum, packed string) {
	t.Helper()
	sum, err := Sum(strings.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	to := gzip.NewWriter(&out)
	to.Write([]byte(content))
	to.Close()
	return sum, out.String()
}

func content(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestUnpacked(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "new", "cli")
	program := strings.Repeat("program ", 400_000) // more than one block
	sum, packed := pack(t, program)
	start, err := unpacked(folder, sum, packed)
	if err != nil {
		t.Fatal(err)
	}
	file, err := filepath.EvalSymlinks(start)
	if err != nil {
		t.Fatal(err)
	}
	// Java updates a file named qits*, and takes java for a JVM.
	if filepath.Base(start) != "qits" || filepath.Base(file) != "cli" || content(t, file) != program {
		t.Error(start, file)
	}
	for path, mode := range map[string]os.FileMode{folder: 0o700, filepath.Dir(file): 0o700, file: 0o500} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
			t.Error(path, info.Mode(), err)
		}
	}
	first, _ := os.Stat(file)
	again := func() os.FileInfo {
		t.Helper()
		if _, err := unpacked(folder, sum, packed); err != nil {
			t.Fatal(err)
		}
		if content(t, start) != program {
			t.Error("another program")
		}
		info, _ := os.Stat(file)
		return info
	}
	if !os.SameFile(first, again()) {
		t.Error("unpacked twice")
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	os.WriteFile(elsewhere, []byte(program), 0o500)
	for what, damage := range map[string]func(){
		"one byte":        func() { os.Chmod(file, 0o700); os.WriteFile(file, []byte("P"+program[1:]), 0) },
		"cut":             func() { os.Chmod(file, 0o700); os.Truncate(file, 10) },
		"longer":          func() { os.Remove(file); os.WriteFile(file, []byte(program+"x"), 0o500) },
		"gone":            func() { os.Remove(file) },
		"a link":          func() { os.Remove(file); os.Symlink(elsewhere, file) },
		"others write":    func() { os.Chmod(file, 0o722) },
		"no start":        func() { os.Remove(start) },
		"starts another":  func() { os.Remove(start); os.Symlink(elsewhere, start) },
		"start is a file": func() { os.Remove(start); os.WriteFile(start, []byte("x"), 0o500) },
	} {
		before := again()
		damage()
		if os.SameFile(before, again()) {
			t.Error("not replaced:", what)
		}
	}
	if files, _ := os.ReadDir(filepath.Dir(file)); len(files) != 2 {
		t.Error(files)
	}
}

func TestManyUnpackAtOnce(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "cli")
	program := strings.Repeat("program ", 400_000)
	sum, packed := pack(t, program)
	var wait sync.WaitGroup
	for range 16 {
		wait.Go(func() {
			if start, err := unpacked(folder, sum, packed); err != nil || content(t, start) != program {
				t.Error(err)
			}
		})
	}
	wait.Wait()
}

func TestAFolderOfOthersIsRefused(t *testing.T) {
	sum, packed := pack(t, "program")
	refused := func(folder string) {
		t.Helper()
		if start, err := unpacked(folder, sum, packed); err == nil || !strings.Contains(err.Error(), "only you can write") {
			t.Error(start, err)
		}
	}
	open := filepath.Join(t.TempDir(), "cli")
	os.Mkdir(open, 0o700)
	os.Chmod(open, 0o770)
	refused(open)

	inside := filepath.Join(t.TempDir(), "cli")
	os.MkdirAll(filepath.Join(inside, sum[:32]), 0o700)
	os.Chmod(filepath.Join(inside, sum[:32]), 0o702)
	refused(inside)

	link := filepath.Join(t.TempDir(), "cli")
	os.Symlink(t.TempDir(), link)
	refused(link)

	if !ours(owned{os.Geteuid()}) || ours(owned{os.Geteuid() + 1}) {
		t.Error("the owner")
	}
}

type owned struct{ uid int }

func (owned) Name() string       { return "" }
func (owned) Size() int64        { return 0 }
func (owned) Mode() os.FileMode  { return 0o700 }
func (owned) ModTime() time.Time { return time.Time{} }
func (owned) IsDir() bool        { return true }
func (o owned) Sys() any         { return &syscall.Stat_t{Uid: uint32(o.uid)} }

func TestOldCopiesGo(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "cli")
	var starts []string
	add := func(program string) {
		sum, packed := pack(t, program)
		start, err := unpacked(folder, sum, packed)
		if err != nil {
			t.Fatal(err)
		}
		starts = append(starts, start)
	}
	add("used")
	add("unused")
	old := time.Now().Add(-2 * unused)
	for _, start := range starts {
		os.Chtimes(filepath.Join(filepath.Dir(start), name), old, old)
	}
	add("used") // a start says so
	add("new")
	for i, there := range []bool{true, false, true, true} {
		if _, err := os.Stat(starts[i]); (err == nil) != there {
			t.Error(i, err)
		}
	}
}

func TestFolders(t *testing.T) {
	home, open := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", "/t")
	os.Chmod(home, 0o755)
	os.Chmod(open, 0o777)
	temporary := Folders("", home, false)
	if len(temporary) != 1 || filepath.Dir(temporary[0]) != "/t" {
		t.Error(temporary)
	}
	for _, c := range []struct {
		home       string
		container  bool
		cacheFirst bool
	}{{home, false, true}, {"", false, true}, {home, true, false}, {open, false, false}} {
		want := []string{temporary[0], "/c/qits/cli"}
		if c.cacheFirst {
			slices.Reverse(want)
		}
		if got := Folders("/c/qits", c.home, c.container); !slices.Equal(got, want) {
			t.Error(c, got)
		}
	}
}

func TestWithout(t *testing.T) {
	if got := without([]string{"A=1", Variable + "=x", "B=", Variable + "=y"}, Variable); !slices.Equal(got, []string{"A=1", "B="}) {
		t.Error(got)
	}
}

func TestSum(t *testing.T) {
	seen := map[string]int{}
	for _, size := range []int{0, 1, block - 1, block, block + 1, 9 * block} {
		sum, err := Sum(bytes.NewReader(make([]byte, size)), int64(size))
		if err != nil {
			t.Fatal(err)
		}
		if other, found := seen[sum]; found || len(sum) != 64 {
			t.Error(size, other, sum)
		}
		seen[sum] = size
	}
	if _, err := Sum(strings.NewReader("short"), 3*block); err == nil {
		t.Error("a file that ends early")
	}
}
