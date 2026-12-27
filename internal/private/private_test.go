package private

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestMain: as a child process it takes the lock, says so, and holds it until
// stdin ends. fcntl locks can only be seen between processes.
func TestMain(m *testing.M) {
	if path := os.Getenv("HOLD_LOCK"); path != "" {
		lock, err := Acquire(path)
		if err != nil {
			os.Exit(1)
		}
		os.Stdout.WriteString("held\n")
		io.Copy(io.Discard, os.Stdin)
		lock.Release()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestLockWaitsForAnotherProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), "HOLD_LOCK="+path)
	in, _ := child.StdinPipe()
	out, _ := child.StdoutPipe()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("the child said %q", line)
	}
	taken := make(chan error)
	go func() {
		lock, err := Acquire(path)
		if err == nil {
			lock.Release()
		}
		taken <- err
	}()
	select {
	case <-taken:
		t.Fatal("two processes hold the lock")
	case <-time.After(200 * time.Millisecond):
	}
	in.Close()
	if err := <-taken; err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
}

func TestLockBetweenGoroutines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	inside, wait := 0, sync.WaitGroup{}
	for range 20 {
		wait.Go(func() {
			lock, err := Acquire(path)
			if err != nil {
				t.Error(err)
				return
			}
			defer lock.Release()
			inside++ // the race detector and the count both see a second holder
			if inside != 1 {
				t.Error("two hold the lock")
			}
			inside--
		})
	}
	wait.Wait()
}

func TestLockGivesTheGateBackAfterAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "x.lock")
	for range 2 {
		if _, err := Acquire(path); err == nil {
			t.Fatal("no error")
		}
	}
}

// synced writes down what waits for the disk.
func synced(t *testing.T) *[]string {
	t.Helper()
	var names []string
	before := Sync
	Sync = func(file *os.File) error {
		names = append(names, file.Name())
		return before(file)
	}
	t.Cleanup(func() { Sync = before })
	return &names
}

// A crash of the machine loses neither the content nor the name.
func TestWriteWaitsForTheDisk(t *testing.T) {
	dir, names := t.TempDir(), synced(t)
	if err := Write(filepath.Join(dir, "x"), nil); err != nil {
		t.Fatal(err)
	}
	if len(*names) != 2 || filepath.Dir((*names)[0]) != dir || (*names)[1] != dir {
		t.Error(*names)
	}
	*names = nil
	if err := Cache(filepath.Join(dir, "x"), []byte("new")); err != nil || len(*names) != 0 {
		t.Error(err, *names)
	}
	if raw, info, err := Read(filepath.Join(dir, "x")); err != nil || string(raw) != "new" || info.Mode().Perm() != 0o600 {
		t.Error(string(raw), info, err)
	}
}

func TestWriteAndRead(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	path := filepath.Join(dir, "f")
	os.MkdirAll(dir, 0o755)
	for _, content := range []string{"one", "two", ""} {
		if err := Write(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
		if got, _, err := Read(path); err != nil || string(got) != content {
			t.Fatalf("%q %v", got, err)
		}
	}
	folder, _ := os.Stat(dir)
	file, _ := os.Stat(path)
	if folder.Mode().Perm() != 0o700 || file.Mode().Perm() != 0o600 {
		t.Errorf("modes %v %v", folder.Mode(), file.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); left != nil {
		t.Errorf("left behind: %v", left)
	}
	os.Chmod(path, 0o666)
	if _, _, err := Read(path); err == nil {
		t.Error("read a file everybody can write")
	}
	os.Symlink(path, path+"2")
	if _, _, err := Read(path + "2"); err == nil {
		t.Error("followed a link")
	}
	if err := Write(filepath.Join(path, "below-a-file"), nil); err == nil {
		t.Error("wrote below a file")
	}
}
