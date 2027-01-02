package complete

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/choices"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// inner marks the process that makes a list. It never starts another one.
const inner = "QITS_COMPLETE_LIST"

const (
	// patience is how long TAB waits for the platform, all lists together.
	patience = 1400 * time.Millisecond
	// fresh is how long a list is used again.
	fresh = 30 * time.Second
	// pause is how long nothing is asked again after no answer.
	pause = 5 * time.Second
	// widest is what is kept of a row, in cells.
	widest = 200
	// listLimit ends a process that nobody waits for any more.
	listLimit = 20 * time.Second
)

// now is the clock. A test has its own.
var now = time.Now

// Lists are the values that commands of this program list. Another process
// runs each: it may take longer than TAB waits, and it is never stopped, since
// it may be refreshing the session. Its answer is there for the next TAB.
type Lists struct {
	Platform *platform.Platform
	Dir      string // of the cache; "" is none
	// Program is this qits; "" asks nothing. Only main knows it: in a test
	// /proc/self/exe is the test, which would start itself without end.
	Program string

	until time.Time
}

// stored is a file of the cache.
type stored struct {
	Failed  bool             `json:"failed,omitempty"`
	Choices []choices.Choice `json:"choices"`
}

// file is the cache of one list for one caller and one platform.
func (l *Lists) file(caller string, args []string, column, where string) string {
	key, _ := json.Marshal(append([]string{caller, column, where}, args...))
	return filepath.Join(l.Dir, fmt.Sprintf("%x.json", sha256.Sum256(key)))
}

func read(file string) (found stored, usable bool) {
	raw, info, err := private.Read(file)
	if err != nil || json.Unmarshal(raw, &found) != nil {
		return stored{}, false
	}
	lives := fresh
	if found.Failed {
		lives = pause
	}
	age := now().Sub(info.ModTime())
	return found, age >= 0 && age < lives
}

// Get is the list: a kept one, else the platform's when it comes in time.
func (l *Lists) Get(args []string, column, where string) []choices.Choice {
	caller := l.Platform.Caller()
	if caller == "" || l.Dir == "" || private.Own(l.Dir) != nil {
		return nil
	}
	file := l.file(caller, args, column, where)
	if found, usable := read(file); usable {
		return found.Choices
	}
	// A file of its own: the list may come at this very moment, and must stay.
	late := file + ".late"
	if _, usable := read(late); usable || l.Program == "" || l.Platform.Env[inner] != "" {
		return nil
	}
	if l.until.IsZero() {
		l.until = time.Now().Add(patience)
	}
	call := []string{Hidden, "list", column}
	if where != "" {
		call = []string{Hidden, "list-where", column, where}
	}
	process := exec.Command(l.Program, append(call, args...)...)
	process.Dir = "/"
	process.Env = append(os.Environ(), inner+"=1")
	process.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if process.Start() != nil {
		return nil
	}
	ended := make(chan struct{})
	go func() {
		_ = process.Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(time.Until(l.until)):
	}
	found, usable := read(file)
	if !usable {
		_ = keep(late, stored{Failed: true})
	}
	return found.Choices
}

// Fill is the other process: run prints the table of the command, which is kept.
func (l *Lists) Fill(ctx context.Context, args []string, column, where string, run func(context.Context, *bytes.Buffer) error) {
	caller := l.Platform.Caller()
	if caller == "" || l.Dir == "" || private.Own(l.Dir) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, listLimit)
	defer cancel()
	var table bytes.Buffer
	next := stored{Failed: run(ctx, &table) != nil}
	if !next.Failed {
		next.Choices = choices.FromTableWhere(table.String(), column, where)
		for i := range next.Choices {
			next.Choices[i].About = answer.Cut(next.Choices[i].About, widest)
		}
	}
	_ = keep(l.file(caller, args, column, where), next)
	l.sweep()
}

// keep does not wait for the disk: TAB would wait too, and a list would be old
// before anybody could read it (qits-5454).
func keep(file string, s stored) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return private.Cache(file, raw)
}

// sweep deletes the lists that nobody will use again.
func (l *Lists) sweep() {
	entries, _ := os.ReadDir(l.Dir)
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && strings.Contains(entry.Name(), ".json") && now().Sub(info.ModTime()) > 2*fresh {
			_ = os.Remove(filepath.Join(l.Dir, entry.Name()))
		}
	}
}
