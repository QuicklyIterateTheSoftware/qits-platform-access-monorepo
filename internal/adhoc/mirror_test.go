package adhoc

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"qits.wohlben.eu/qits-integrations-golib/workspacefill"
)

// moved gives the machine a mirror below workspacefill.Root that holds the wrapper of
// the project qits and its submodule a.
func (b *bench) moved(t *testing.T) {
	t.Helper()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "protocol.file.allow=always", "-c", "user.name=t", "-c", "user.email=t@example.org"}, args...)...)
		c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	b.docker.do(func() { b.docker.real = true })
	mirror, work := b.host(workspacefill.Mirror+"/p1"), t.TempDir()
	if err := os.MkdirAll(b.host(workspacefill.Workspaces), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "qits-qits"} {
		bare, at := mirror+"/"+name+".git", work+"/"+name
		run("init", "-q", "--bare", "-b", "main", bare)
		run("init", "-q", "-b", "main", at)
		if name != "a" {
			run("-C", at, "submodule", "add", "-q", "--name", "a", mirror+"/a.git", "components/a")
			run("-C", at, "config", "-f", ".gitmodules", "submodule.a.url", "../a.git")
			run("-C", at, "add", "-A")
		}
		run("-C", at, "commit", "-q", "--allow-empty", "-m", "one")
		run("-C", at, "push", "-q", bare, "main")
		run("-C", bare, "repack", "-qad")
	}
}

// host is a path of the machine that Docker runs on.
func (b *bench) host(path string) string { return b.docker.host + path }

func (b *bench) has(path string) bool {
	_, err := os.Lstat(b.host(path))
	return err == nil
}

func inode(t *testing.T, pattern string) uint64 {
	t.Helper()
	found, _ := filepath.Glob(pattern)
	if len(found) != 1 {
		t.Fatal(pattern, found)
	}
	info, err := os.Stat(found[0])
	if err != nil {
		t.Fatal(err)
	}
	return info.Sys().(*syscall.Stat_t).Ino
}

func TestANewWorkspaceIsLinkedFromTheMirror(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	other := b.host(workspacefill.Directory("ws-70"))
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	files := w.dir()
	if inode(t, b.host(files+"/base/qits/.git/objects/pack/*.pack")) != inode(t, b.host(workspacefill.Mirror+"/p1/qits-qits.git/objects/pack/*.pack")) {
		t.Error("the pack is a copy")
	}
	if !b.has(files + "/base/qits/components/a/.git") {
		t.Error("the submodule is not there")
	}
	if !b.has(workspacefill.Workspaces + "/CACHEDIR.TAG") {
		t.Error("CACHEDIR.TAG was not written")
	}
	if got := b.docker.helpUser[w.fillBox()]; got != "1000:0" {
		t.Errorf("fill container ran as %q, want non-root workspace user 1000:0", got)
	}
	if got := b.docker.helpMount[w.fillBox()]; !slices.Equal(got, []string{workspacefill.Root}) {
		t.Errorf("fill container mounted %v, want [%s]", got, workspacefill.Root)
	}
	// It has its own directory of the machine, and nothing beside it.
	raw, _ := json.Marshal(b.docker.box(w.name).body["HostConfig"].(map[string]any)["Mounts"])
	if string(raw) != `[{"Source":"`+w.filesVolume()+`","Target":"/workspace","Type":"volume"},{"Source":"`+w.homeVolume()+`","Target":"/claude-home","Type":"volume"}]` || b.docker.named[w.filesVolume()] != files {
		t.Error(string(raw), b.docker.named)
	}
	if b.docker.volLabels[w.filesVolume()][labelPlatform] != w.platform || b.docker.volLabels[w.filesVolume()][labelWorkspace] != "ws-7" {
		t.Error("volume labels:", b.docker.volLabels[w.filesVolume()])
	}

	// A new start needs no mirror, and keeps the work.
	if err := os.WriteFile(b.host(files+"/base/qits/work"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.away(t.Context())
	b.docker.do(func() { delete(b.docker.boxes, mirrorBox) })
	helped := len(b.docker.helped)
	again := b.workspace(t, "ws-7", "l2")
	if err := again.up(t.Context(), b.call, 0); err != nil || has(b.docker.helped[helped:], "-fill") || !b.has(files+"/base/qits/work") {
		t.Error(err, b.docker.helped)
	}
	if here, err := again.here(t.Context()); !here || err != nil {
		t.Error(here, err)
	}

	// What is kept about it may be lost: Docker knows the directory too.
	b.docker.do(b.docker.mirror)
	if err := os.Remove(again.file(".json")); err != nil {
		t.Fatal(err)
	}
	if here, err := again.here(t.Context()); !here || err != nil {
		t.Error(here, err)
	}
	if cleared, err := again.clearOwned(t.Context()); !cleared || err != nil {
		t.Fatal(cleared, err)
	}
	if b.has(files) || len(b.docker.volumes) != 0 || !b.has(workspacefill.Directory("ws-70")) || !b.has(workspacefill.Mirror+"/p1/a.git/HEAD") {
		t.Error("only the files of the workspace go, and all of them")
	}
}

func TestOnlyTheDirectoryOfTheWorkspaceGoes(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	files := w.dir()
	if err := os.Symlink(b.host(workspacefill.Root+"/mirror"), b.host(files+"/base/way-out")); err != nil {
		t.Fatal(err)
	}
	b.docker.do(func() { b.docker.refuse["DELETE /volumes/"] = "volume is in use" })
	if _, err := w.clearOwned(t.Context()); err == nil || !b.has(files+"/base") {
		t.Error("another container still uses the files", err)
	}
	b.docker.do(func() { clear(b.docker.refuse) })
	b.docker.do(func() { b.docker.refuse["POST /containers/"+w.name+"-erase/wait"] = "no" })
	if _, err := w.clearOwned(t.Context()); err == nil || !strings.Contains(err.Error(), "Cannot delete "+files+",") || w.about().Filler == "" {
		t.Error(err)
	}
	b.docker.do(func() { clear(b.docker.refuse) })
	if _, err := w.clearOwned(t.Context()); err != nil {
		t.Error("a second try after half of it:", err)
	}
	if !b.has(workspacefill.Mirror+"/p1/qits-qits.git/HEAD") || b.has(files) {
		t.Error("a link led out of the workspace")
	}
	// Whatever name it gets, it only takes away the one that is empty.
	for _, name := range []string{"", ".", "..", "../mirror", "ws-8"} {
		if err := os.MkdirAll(b.host(workspacefill.Directory("ws-8")+"/base"), 0o700); err != nil {
			t.Fatal(err)
		}
		script := strings.NewReplacer("/gone", t.TempDir(), "/beside", b.host(workspacefill.Workspaces)).Replace(eraseScript)
		if err := exec.Command("/bin/sh", "-c", script, "erase", name).Run(); err == nil || !b.has(workspacefill.Directory("ws-8")+"/base") || !b.has(workspacefill.Mirror+"/p1") {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestRemovingAsksForAWorkspaceInADirectoryToo(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	b.cloud.do(func() {
		b.cloud.agents["id-one"] = &placed{ID: "id-one", Name: "one", Project: "qits", Workspace: "ws-7", Lease: "l1", Running: true}
		b.cloud.leftover = true
	})
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	b.line(map[string]any{"agent": "one"})
	if err := removeAgent(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "2 commits are not pushed") || !b.has(w.dir()+"/base") {
		t.Fatal(err)
	}
	// Neither the image nor the mirror is on the machine any more.
	w.away(t.Context())
	b.docker.do(func() { delete(b.docker.boxes, mirrorBox); clear(b.docker.images) })
	b.line(map[string]any{"agent": "one", "force": true})
	if err := removeAgent(t.Context(), b.call); err != nil || b.has(w.dir()) || len(b.docker.pulls) != 1 {
		t.Error(err, b.docker.pulls)
	}
}

func TestNoMirrorNoWorkspace(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(b *bench)
		want string
	}{
		"none": {func(b *bench) { delete(b.docker.boxes, mirrorBox) }, "has no git mirror yet"},
		"only images": {func(b *bench) {
			b.docker.boxes[mirrorBox].body["HostConfig"] = map[string]any{}
		}, "--git-mirror on"},
		"no node-work": {func(b *bench) { _ = os.RemoveAll(b.host(workspacefill.Root)) }, "does not have all projects yet"},
		"it is reset":  {func(b *bench) { _ = os.RemoveAll(b.host(workspacefill.Mirror)) }, "does not have all projects yet"},
		"it fills":     {func(b *bench) { _ = os.RemoveAll(b.host(workspacefill.Mirror + "/p1/qits-qits.git")) }, "does not have all projects yet"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			newPerson(t, b)
			b.moved(t)
			b.docker.do(func() { c.do(b) })
			b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
			if err := start(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "`qits agents open`") {
				t.Error(err)
			}
			if has(b.cloud.calls, "POST") || len(b.docker.volumes) != 0 || b.has(workspacefill.Directory(b.wsKey("ws-7"))) {
				t.Error("something was made:", b.cloud.calls, b.docker.volumes)
			}
			// The same for a workspace that the platform has and that never ran.
			w := b.workspace(t, "ws-7", "l1")
			if err := w.up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), c.want) || b.docker.box(w.name) != nil {
				t.Error(err)
			}
		})
	}
}

// A workspace of before keeps its volume of Docker's own, also with the mirror
// off, and nothing below workspacefill.Root is touched for it.
func TestAWorkspaceOfBeforeKeepsItsVolume(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	w := b.workspace(t, "ws-7", "l1")
	b.docker.do(func() {
		b.docker.volumes[w.filesVolume()] = map[string][]byte{"/workspace/work": []byte("mine")}
		delete(b.docker.boxes, mirrorBox)
	})
	for _, lease := range []string{"l1", "l2"} { // it is restored, stopped, and restored
		again := b.workspace(t, "ws-7", lease)
		if err := again.up(t.Context(), b.call, 0); err != nil || b.docker.file(w.filesVolume(), "/workspace/work") != "mine" || again.about().Filler != "" {
			t.Fatal(err, b.docker.volumes)
		}
		if err := again.finish(t.Context(), stateExited, "stopped", nil, false); err != nil || b.docker.volumes[w.filesVolume()] == nil {
			t.Fatal(err)
		}
	}
	if _, err := w.clearOwned(t.Context()); err != nil || len(b.docker.volumes) != 0 || len(b.docker.helped) != 0 || b.has(w.dir()) {
		t.Error(err, b.docker.volumes, b.docker.helped)
	}
}

// qits was killed while it filled a workspace: the container goes on, and must
// not bring back what is deleted. Nor does what is half done stay.
func TestAFillingWhoseQitsWasKilled(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.keepFiller(testImage, false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{w.key, "." + w.key + ".part", ".ws-8.part"} {
		if err := os.MkdirAll(b.host(workspacefill.Directory(name)+"/base"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	b.docker.do(func() { b.docker.boxes[w.name+"-fill"] = &box{running: true, body: map[string]any{}} })
	if _, err := w.clearOwned(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b.docker.box(w.name+"-fill") != nil {
		t.Error("the filling goes on")
	}
	if b.has(w.dir()) || b.has(workspacefill.Directory("."+w.key+".part")) || !b.has(workspacefill.Directory(".ws-8.part")) {
		t.Error("its own files go, and no other")
	}
}

// A directory that is there for a new workspace is nobody's that qits knows. It
// is not taken over, and not deleted with the workspace that did not start.
func TestADirectoryThatQitsDoesNotKnow(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	w := b.workspace(t, "ws-7", "l1")
	work := w.dir() + "/base/qits/work"
	if err := os.MkdirAll(b.host(work), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, lease := range []string{"l1", "l2"} {
		err := b.workspace(t, "ws-7", lease).up(t.Context(), b.call, 0)
		if err == nil || !strings.Contains(err.Error(), w.dir()+" is there already") || !strings.Contains(err.Error(), testImage+" -rf /w/"+w.key+" ") {
			t.Error(err)
		}
	}
	if _, err := w.clearOwned(t.Context()); err != nil || !b.has(work) || b.docker.box(w.name) != nil || len(b.docker.volumes) != 0 {
		t.Error("it is not qits' to delete", err)
	}
}

// The next start after that begins the filling anew.
func TestAnInterruptedFillingIsDoneAgain(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.keepFiller(testImage, false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(b.host(workspacefill.Directory("."+w.key+".part")+"/base/qits"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.up(t.Context(), b.call, 0); err != nil || !b.has(w.dir()+"/base/qits/.git") || b.has(workspacefill.Directory("."+w.key+".part")) {
		t.Error(err)
	}
}

// Two at once on one machine: the lock of the filling has one wait for the other.
func TestTwoWorkspacesAtOnce(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	done := make(chan error, 2)
	for _, id := range []string{"ws-7", "ws-8"} {
		w, call := b.workspace(t, id, "l-"+id), *b.call
		call.Err = io.Discard
		go func() { done <- w.up(t.Context(), &call, 0) }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	for _, id := range []string{"ws-7", "ws-8"} {
		key := b.wsKey(id)
		if !b.has(workspacefill.Directory(key)+"/base/qits/components/a/.git") || b.docker.named["qits-adhoc-"+key+"-files"] != workspacefill.Directory(key) {
			t.Error(id, "is not whole")
		}
	}
}

// Its last agent was deleted elsewhere: the volume only names the files, so the
// person needs a command for the directory too.
func TestADirectoryLeftBehind(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	l := &local{call: b.call, engine: w.engine, all: service{b.call.Platform}}
	err := l.leftBehind(t.Context(), w, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "docker volume rm "+w.filesVolume()+" "+w.homeVolume()+" && docker run --rm --user 0 ") ||
		!strings.Contains(err.Error(), "volume-opt=device="+workspacefill.Workspaces+" "+testImage+" -rf /w/"+w.key+" /w/."+w.key+".part") {
		t.Error(err)
	}
}

// A filling that fails leaves nothing, and says what git said.
func TestAFillingThatFails(t *testing.T) {
	b := newBench(t, nobody)
	newPerson(t, b)
	b.moved(t)
	// The mirror has the commit, but not its files.
	damage := `cd "$1" && mv objects/pack/*.pack p && rm -f objects/pack/* && git unpack-objects -q < p && rm p &&
tree=$(git rev-parse 'HEAD^{tree}') && rm -f "objects/$(echo "$tree" | cut -c1-2)/$(echo "$tree" | cut -c3-)"`
	if out, err := exec.Command("/bin/sh", "-c", damage, "break", b.host(workspacefill.Mirror+"/p1/qits-qits.git")).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	if err := start(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "attempt 5 of 5") {
		t.Error(err)
	}
	left, _ := filepath.Glob(b.host(workspacefill.Workspaces + "/*ws-*"))
	hidden, _ := filepath.Glob(b.host(workspacefill.Workspaces + "/.*.part"))
	if left = append(left, hidden...); len(b.cloud.agents) != 0 || len(b.docker.volumes) != 0 || len(left) != 0 {
		t.Error("something of it stays:", b.docker.volumes, left)
	}
}

func TestASubmoduleThatTheMirrorLacks(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	if err := os.RemoveAll(b.host(workspacefill.Mirror + "/p1/a.git")); err != nil {
		t.Fatal(err)
	}
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil || !strings.Contains(b.errs.String(), "does not hold p1/a") {
		t.Error(err, b.errs)
	}
}

// The directory went, for example with the virtual machine of Docker Desktop.
func TestFilesThatAreGone(t *testing.T) {
	for name, volumeToo := range map[string]bool{"the directory": false, "its volume too": true} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			b.moved(t)
			w := b.workspace(t, "ws-7", "l1")
			files := w.dir()
			if err := w.up(t.Context(), b.call, 0); err != nil {
				t.Fatal(err)
			}
			w.away(t.Context())
			if err := os.RemoveAll(b.host(files)); err != nil {
				t.Fatal(err)
			}
			if volumeToo {
				b.docker.do(func() { delete(b.docker.volumes, w.filesVolume()); delete(b.docker.named, w.filesVolume()) })
			}
			for _, lease := range []string{"l2", "l3"} { // it does not forget
				err := b.workspace(t, "ws-7", lease).up(t.Context(), b.call, 0)
				if err == nil || !strings.Contains(err.Error(), "not pushed is lost") || !strings.Contains(err.Error(), "--refill") || !strings.Contains(err.Error(), "remove <agent> --force") || b.has(files) {
					t.Fatal(err)
				}
			}
			// Without a mirror a wish for new files changes nothing.
			b.docker.do(func() { delete(b.docker.boxes, mirrorBox) })
			again := b.workspace(t, "ws-7", "l4")
			again.refill = true
			if err := again.up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), "no git mirror") {
				t.Error(err)
			}
			b.docker.do(b.docker.mirror)
			if err := b.workspace(t, "ws-7", "l5").up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), "--refill") {
				t.Error("it is filled anew without a word", err)
			}
			last := b.workspace(t, "ws-7", "l6")
			last.refill = true
			if err := last.up(t.Context(), b.call, 0); err != nil || !b.has(files+"/base/qits/.git") || b.docker.named[w.filesVolume()] != files || !strings.Contains(b.errs.String(), "are gone from this machine") {
				t.Error(err, b.errs)
			}
			if last.refill {
				t.Error("the next loss would not be said")
			}
			if err := os.RemoveAll(b.host(files)); err != nil {
				t.Fatal(err)
			}
			if _, err := last.clearOwned(t.Context()); err != nil || len(b.docker.volumes) != 0 {
				t.Error("it cannot be removed", err)
			}
		})
	}
}

// A volume that was pruned is made again, also without a mirror.
func TestOnlyTheVolumeIsGone(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	w.away(t.Context())
	b.docker.do(func() {
		delete(b.docker.volumes, w.filesVolume())
		delete(b.docker.named, w.filesVolume())
		delete(b.docker.boxes, mirrorBox)
	})
	if err := b.workspace(t, "ws-7", "l2").up(t.Context(), b.call, 0); err != nil || b.docker.named[w.filesVolume()] != w.dir() {
		t.Error(err, b.docker.named)
	}
}

func TestRestoreWithNewFiles(t *testing.T) {
	b := newBench(t, nobody)
	newPerson(t, b)
	b.line(map[string]any{"refill": true})
	l, err := localOf(t.Context(), b.call, "")
	if err != nil || !l.refill {
		t.Fatal(err)
	}
	b.moved(t)
	if l.store, err = storeOf(b.call.Platform.Env); err != nil {
		t.Fatal(err)
	}
	w := b.workspace(t, "ws-7", "l1")
	if err := w.keep(kept{Filled: true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.place(t.Context(), placed{ID: "a", Workspace: "ws-7", Lease: "l1"}, false); err != nil || !b.has(w.dir()+"/base") {
		t.Error(err)
	}
}

func TestAnotherFillingTakesLong(t *testing.T) {
	for _, exits := range [][]int{{4}, {4, 4}} {
		b := newBench(t, nobody)
		b.moved(t)
		b.docker.exits = exits
		w := b.workspace(t, "ws-7", "l1")
		err := w.up(t.Context(), b.call, 0)
		if !strings.Contains(b.errs.String(), "Waiting once more") {
			t.Error(b.errs)
		}
		if one := len(exits) == 1; one && err != nil || !one && (err == nil || !strings.Contains(err.Error(), "another workspace is being filled")) {
			t.Error(exits, err)
		}
	}
}

// A filling clears what an earlier one left, and may do so while it is deleted.
func TestADirectoryThatGoesMeanwhile(t *testing.T) {
	mounted, beside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(mounted+"/file", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	erase := func(before string) error {
		script := before + strings.NewReplacer("/gone", mounted, "/beside", beside).Replace(eraseScript)
		return exec.Command("/bin/sh", "-c", script, "erase", ".ws-7.part").Run()
	}
	if err := erase("find() { command find \"$@\"; return 1; }\n"); err != nil { // as it says of a file that vanished
		t.Error("it is gone, so all is well:", err)
	}
	if err := os.MkdirAll(beside+"/.ws-7.part/base", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := erase(""); err == nil {
		t.Error("something is left, and nobody says so")
	}
}

// A workspace whose files volume still points to a pre-qits-5999 directory
// (such as /srv/qits/workspaces/<key>) restores without losing its files and
// cleans up that directory when removed.
func TestLegacyBoundDirectoryRestoresAndErases(t *testing.T) {
	b := newBench(t, nobody)
	b.moved(t)
	w := b.workspace(t, "ws-7", "l1")
	legacyDir := "/srv/qits/workspaces/" + w.key
	if err := os.MkdirAll(b.host(legacyDir+"/base/qits"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.host(legacyDir+"/base/qits/dirty.txt"), []byte("unpushed"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.docker.do(func() {
		b.docker.volumes[w.filesVolume()] = map[string][]byte{}
		b.docker.named[w.filesVolume()] = legacyDir
		// Ensure no mirror is needed to restore an existing workspace.
		delete(b.docker.boxes, mirrorBox)
	})
	if err := w.keep(kept{Lease: "l0", Filled: true}); err != nil {
		t.Fatal(err)
	}
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatalf("restore of legacy bound workspace failed: %v", err)
	}
	if b.docker.named[w.filesVolume()] != legacyDir {
		t.Fatalf("expected volume to stay bound to %s, got %s", legacyDir, b.docker.named[w.filesVolume()])
	}
	if !b.has(legacyDir + "/base/qits/dirty.txt") {
		t.Fatal("legacy workspace files were lost")
	}
	if _, err := w.clearOwned(t.Context()); err != nil {
		t.Fatalf("clearOwned failed: %v", err)
	}
	if b.has(legacyDir) {
		t.Fatalf("expected legacy directory %s to be erased", legacyDir)
	}
}

// When a workspace's files are gone during restore of a named agent, the
// suggested recovery commands include that agent's name so they can be
// copy-pasted directly.
func TestFilesGoneSuggestsCopyPasteableCommands(t *testing.T) {
	b := newBench(t, nobody)
	newPerson(t, b)
	b.line(map[string]any{})
	l, err := localOf(t.Context(), b.call, "")
	if err != nil {
		t.Fatal(err)
	}
	if l.store, err = storeOf(b.call.Platform.Env); err != nil {
		t.Fatal(err)
	}
	w := b.workspace(t, "ws-7", "l1")
	if err := w.keep(kept{Filled: true}); err != nil {
		t.Fatal(err)
	}
	_, _, err = l.place(t.Context(), placed{ID: "a", Name: "adhoc-amber-fox", Workspace: "ws-7", Lease: "l1"}, false)
	if err == nil {
		t.Fatal("expected missing-files error")
	}
	msg := err.Error()
	for _, want := range []string{
		"qits agents adhoc restore adhoc-amber-fox --refill",
		"qits agents adhoc remove adhoc-amber-fox --force",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing copy-pasteable command %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "<agent>") {
		t.Errorf("error still contains <agent> placeholder:\n%s", msg)
	}
}
