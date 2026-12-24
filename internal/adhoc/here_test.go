package adhoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// claude puts a stand-in for Claude Code on PATH. It writes down its place,
// shows what is typed, and ends with a line of its own.
func (b *bench) claude(t *testing.T, more string) (folder string) {
	t.Helper()
	folder = b.call.Platform.Env["PATH"]
	script := `#!/bin/sh
PATH=/usr/bin:/bin
echo "$QITS_ADHOC_SOCKET" > ` + folder + `/socket
echo "$*" > ` + folder + `/args
pwd > ` + folder + `/folder
printf 'stand-in ready\r\n'
while read -r line; do
  case "$line" in *quit*) exit 0;; *break*) exit 3;; esac
  echo "got $line"
done
` + more
	script = strings.ReplaceAll(script, "QITS_ADHOC_SOCKET", socketOf)
	if err := os.WriteFile(filepath.Join(folder, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return folder
}

func content(t *testing.T, file string) string {
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Error(err)
	}
	return strings.TrimSpace(string(raw))
}

// tells runs a hook as Claude does.
func (b *bench) tells(t *testing.T, socket, kind string, event any) (string, error) {
	raw, _ := json.Marshal(event)
	var out bytes.Buffer
	env := platform.Env{socketOf: socket}
	call := &handwritten.Call{In: bytes.NewReader(raw), Err: &out, Platform: &platform.Platform{Env: env}}
	hook := &bench{call: call}
	hook.line(map[string]any{"kind": kind})
	err := runHook(t.Context(), call)
	return out.String(), err
}

func TestARunOnThisMachine(t *testing.T) {
	b := newBench(t, nobody)
	bin := b.claude(t, "")
	work := t.TempDir()
	t.Chdir(work)
	at := time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	b.cloud.requests = []any{
		map[string]any{"qualifiedId": "qits-rr-7", "state": "FAILED", "repoName": "a-repo", "detail": "why", "sources": []any{map[string]any{"name": "external/qits-1-x"}}},
		map[string]any{"qualifiedId": "qits-rr-8", "state": "OPEN", "sources": []any{map[string]any{"name": "external/other"}}},
	}
	// One is in the log, one comes live; its payload may be a text.
	payload, _ := json.Marshal(map[string]any{"branch": "external/qits-1-x", "qualifiedId": "qits-rr-7", "step": "FAILED", "failure": "CI"})
	b.cloud.events = []any{map[string]any{"name": "BranchDeliveryChanged", "occurredAt": at, "payload": string(payload)}}
	live, _ := json.Marshal(map[string]any{"name": "EntityCommented", "occurredAt": time.Now().Add(2 * time.Minute).UTC().Format(time.RFC3339),
		"payload": map[string]any{"qualifiedId": "qits-1", "authorName": "somebody"}})
	b.cloud.live = ": hello\n\ndata: " + string(live) + "\n\n"

	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-here", "project": "qits", "noWorkspace": true, "claude": []any{"--model", "haiku"}})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the harness", func() bool { return p.sees("stand-in ready") })
	if args := content(t, bin+"/args"); !strings.Contains(args, "--name adhoc-here") || !strings.HasSuffix(args, "--model haiku") || !strings.Contains(args, "--session-id") {
		t.Error(args)
	}
	if here, _ := filepath.EvalSymlinks(work); content(t, bin+"/folder") != here {
		t.Error("another folder")
	}
	p.types("hi\r")
	eventually(t, "the answer", func() bool { return p.sees("got hi") })

	// The lists, by key and by mouse.
	p.types("\x1bOP")
	eventually(t, "the work items", func() bool { return p.sees("A title") })
	p.types("\x1bOQ")
	eventually(t, "the requests", func() bool { return p.sees("a-repo · why") })
	p.types("\x1b[B\x1b[A\x1b[6~\x1b[5~\x1b[F\x1b[H ")
	eventually(t, "the id in the prompt", func() bool { return p.sees("qits-rr-7 ") })
	p.types("\x1b[<0;30;1M\x1b[<0;30;1m\x1b[<65;5;2M\x1b[<0;5;20M\x1b[<32;5;1M\x1b[<0;5;20m")
	time.Sleep(50 * time.Millisecond)
	p.types("\x1b") // it closes the list that the click opened
	time.Sleep(100 * time.Millisecond)
	p.types("\r")
	eventually(t, "the id for the harness", func() bool { return p.sees("got qits-rr-7") })

	// The hooks: the session after /clear, a request it opened, and the news.
	socket := content(t, bin+"/socket")
	if text, err := b.tells(t, socket, started, map[string]string{"session_id": "after-clear"}); err != nil || text != "" {
		t.Error(text, err)
	}
	if _, err := b.tells(t, socket, used, map[string]any{"tool_name": "Bash", "tool_input": map[string]string{"command": "qits release-request create"}, "tool_response": "qits-rr-9"}); err != nil {
		t.Error(err)
	}
	text, err := b.tells(t, socket, await, map[string]string{})
	if err == nil || !strings.Contains(text, "[qits] News") || !strings.Contains(text, "failed its build in qits-rr-7") || !strings.Contains(text, "qits-1") {
		t.Error(text, err)
	}
	if strings.Contains(text, "why") {
		t.Error("a text of others:", text)
	}

	p.types("quit\r")
	if err := <-done; err != nil {
		t.Error(err)
	}
	if !strings.Contains(b.errs.String(), "Restore this agent with: qits agents adhoc restore adhoc-here") || len(b.docker.asked) != 0 {
		t.Error(b.errs, b.docker.asked)
	}
	s, _ := storeOf(b.call.Platform.Env)
	if all := s.all(); len(all) != 1 || all[0].Session != "after-clear" || !has(all[0].Requests, "qits-rr-9") {
		t.Errorf("%+v", all)
	}

	// The picker brings it back, and a failure of Claude is said.
	p = newPerson(t, b)
	b.line(map[string]any{"noWorkspace": true})
	if err := os.Remove(bin + "/args"); err != nil {
		t.Fatal(err)
	}
	go func() { done <- restore(t.Context(), b.call) }()
	eventually(t, "the picker", func() bool { return p.sees("Restore an ad-hoc agent") && p.sees("adhoc-here") })
	p.types("nothing")
	eventually(t, "no match", func() bool { return p.sees("Nothing matches") })
	p.types(strings.Repeat("\x7f", 7))
	p.types("\r")
	eventually(t, "the harness again", func() bool { _, err := os.Stat(bin + "/args"); return err == nil && p.sees("stand-in ready") })
	p.types("break\r")
	if err := <-done; err == nil || !strings.Contains(err.Error(), "exit code 3") {
		t.Error(err)
	}

	// Escape picks nothing.
	p = newPerson(t, b)
	go func() { done <- restore(t.Context(), b.call) }()
	eventually(t, "the picker again", func() bool { return p.sees("Restore an ad-hoc agent") })
	p.types("\x1b")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestARunThatCannotBegin(t *testing.T) {
	b := newBench(t, nobody)
	newPerson(t, b)
	here := map[string]any{"name": "adhoc-here", "project": "qits", "noWorkspace": true}
	b.line(here)
	if err := start(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "`claude` in PATH") {
		t.Error(err)
	}
	b.claude(t, "")
	b.cloud.do(func() { b.cloud.down = true })
	if err := start(t.Context(), b.call); err == nil {
		t.Error("the platform is down")
	}
	for name, want := range map[string]string{"nobody": "There is no ad-hoc agent"} {
		b.line(map[string]any{"agent": name})
		if err := restore(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(b.errs.String(), "are not known") {
			t.Error(err, b.errs)
		}
	}
	b.line(map[string]any{"noWorkspace": true})
	if err := restore(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "nothing to restore") {
		t.Error(err)
	}
	// Its folder is gone.
	s, _ := storeOf(b.call.Platform.Env)
	if err := s.write(&record{Name: "adhoc-gone", Session: "one", Folder: "/nowhere/at/all"}); err != nil {
		t.Fatal(err)
	}
	b.line(map[string]any{"agent": "adhoc-gone", "noWorkspace": true})
	if err := restore(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "folder of this session is gone") {
		t.Error(err)
	}
}

func TestThePickerDraws(t *testing.T) {
	var all []session
	for i := range 30 {
		all = append(all, session{id: fmt.Sprint(i), title: fmt.Sprintf("title %d", i), folder: "/home/p/x", used: time.Now().Add(-time.Duration(i) * 5 * time.Hour)})
	}
	all[0].record, all[1].title = &record{Name: "adhoc-one"}, ""
	p := &picker{all: all, home: "/home/p"}
	lines := p.render(80, 10)
	text := strings.Join(lines, "\n")
	if len(lines) != 10 || !strings.Contains(text, "adhoc-one") || !strings.Contains(text, "(no title)") || !strings.Contains(text, "~/x") || !strings.Contains(text, "5h ago") {
		t.Errorf("%d %q", len(lines), text)
	}
	for _, key := range []string{"page-down", "page-down", "down", "page-up"} {
		p.press(token{key: key, raw: []byte{0x1b}})
	}
	if text = strings.Join(p.render(80, 10), "\n"); !strings.Contains(text, "title 11") || strings.Contains(text, "adhoc-one") || !strings.Contains(text, "2d ago") {
		t.Errorf("%q", text)
	}
	p.press(token{raw: []byte("29\x01")})
	if len(p.shown()) != 1 {
		t.Error(p.filter)
	}
}

// A long pull does not cost the lease.
func TestALeaseStaysWhileAnImageIsPulled(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.alive(t.Context(), func() error {
		eventually(t, "claims", func() bool {
			b.cloud.mu.Lock()
			defer b.cloud.mu.Unlock()
			return b.cloud.claims > 1
		})
		return nil
	}); err != nil {
		t.Error(err)
	}
	if len(b.cloud.reports) != 0 {
		t.Error("it does not run yet:", b.cloud.reports)
	}
}
