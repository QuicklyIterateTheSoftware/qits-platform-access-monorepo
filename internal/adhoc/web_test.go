package adhoc

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/cvt"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

func newPersonSized(t *testing.T, b *bench, width, height int) *person {
	t.Helper()
	ours, theirs, err := openPty(width, height)
	if err != nil {
		t.Fatal(err)
	}
	p := &person{ours: ours, theirs: theirs, now: cvt.NewEmulator(width, height)}
	t.Cleanup(func() {
		ours.Close()
		_, _ = theirs.WriteString("\n")
		theirs.Close()
	})
	t.Cleanup(func() { p.now.Close() })
	go func() { _, _ = io.Copy(io.Discard, p.now) }()
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, err := ours.Read(buffer)
			if err != nil {
				return
			}
			p.mu.Lock()
			p.seen.Write(buffer[:n])
			_, _ = p.now.Write(buffer[:n])
			p.mu.Unlock()
		}
	}()
	b.call.In, b.call.Out, b.call.Terminal, b.call.Width = theirs, theirs, true, width
	return p
}

func TestWebFlagHiddenFromHelp(t *testing.T) {
	var all []index.Command
	for _, c := range Commands {
		all = append(all, c.Command)
	}
	tree := command.NewTree(all, nil)
	node := tree.Find([]string{"agents", "open"})
	if node == nil || node.Command == nil {
		t.Fatal("find agents open: nil")
	}
	var help strings.Builder
	node.Help(&help)
	if strings.Contains(help.String(), "--web") {
		t.Errorf("hidden --web flag appeared in help:\n%s", help.String())
	}
	line, err := tree.Parse([]string{"agents", "open", "--web", "agent-1"})
	if err != nil {
		t.Fatalf("parse --web: %v", err)
	}
	if on, _ := line.Values["web"].(bool); !on || line.Values["agent"] != "agent-1" {
		t.Errorf("parsed values = %#v", line.Values)
	}
}

func TestWebOpenOmitsViewerSkipsWorkstationCallsAndEmitsOSC5113(t *testing.T) {
	b := newBench(t, echo)
	f := newFleet(b)

	// Point DOCKER_HOST at a broken path and track whether audio or newestQits are ever called.
	b.call.Platform.Env["DOCKER_HOST"] = "unix:///nonexistent/docker.sock"
	var audioDials atomic.Int32
	b.cloud.audioProxied = func(_ string, w http.ResponseWriter, _ *http.Request) {
		audioDials.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}
	var newestCalls atomic.Int32
	beforeNewest := newestQits
	newestQits = func(context.Context, *handwritten.Call) (string, error) {
		newestCalls.Add(1)
		return "2099.1.1", nil
	}
	t.Cleanup(func() { newestQits = beforeNewest })

	// Put a fake xdg-open on PATH that would record any accidental browser launch.
	browserMarker := t.TempDir() + "/browsed"
	tool(t, b.call.Platform.Env, "xdg-open", `printf '%s\n' "$*" >> `+browserMarker)

	ctx, cancel := context.WithCancel(t.Context())
	p := newPerson(t, b)
	b.line(map[string]any{"agent": "far-1", "project": "qits", "web": true})
	done := make(chan error, 1)
	go func() { done <- openAgents(ctx, b.call) }()
	var closed bool
	finish := func() error {
		if closed {
			return nil
		}
		closed = true
		cancel()
		return <-done
	}
	defer func() { _ = finish() }()

	eventually(t, "far-1 ready", func() bool { return p.sees("ready-far-1") })
	eventually(t, "initial OSC 5113 agent", func() bool { return p.sees("\x1b]5113;agent;far-1\x1b\\") })

	// Resize frames must omit "viewer": "terminal".
	eventually(t, "resize frame", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.sizes) > 0
	})
	f.mu.Lock()
	for _, frame := range f.sizes {
		if frame["type"] == "resize" {
			if v, exists := frame["viewer"]; exists {
				t.Errorf("web resize frame included viewer=%v: %v", v, frame)
			}
		}
	}
	f.mu.Unlock()

	// F12 opens system menu without calling askNewest.
	p.types("\x1b[24~")
	eventually(t, "F12 system menu", func() bool { return p.shows("workspace ws-20") })
	p.shuts(t, "workspace ws-20")

	// Wait past a tick to verify no local Claude login warning is shown.
	time.Sleep(600 * time.Millisecond)
	if p.shows("no Claude login") || p.shows("no Antigravity login") {
		t.Error("web mode showed a local harness login warning")
	}

	// Open F1 (work items) and press Enter: must emit OSC 5113 open;<url>, not xdg-open.
	p.types("\x1bOP")
	eventually(t, "F1 work item", func() bool { return p.shows("qits-9") && p.shows("IMPLEMENTING") })
	p.types("\r")
	eventually(t, "OSC 5113 open work item", func() bool {
		return p.sees("\x1b]5113;open;https://qits.test/work/detail/qits-9\x1b\\")
	})
	p.shuts(t, "IMPLEMENTING")

	// Switch to workspace 21 (far-3) via F4 -> F3 and verify OSC 5113 agent update + F5 link.
	p.types("\x1bOS")
	eventually(t, "F4 workspaces", func() bool { return p.shows("ws-proof ws-21") })
	if p.shows("q closes qits") {
		t.Error("F4 footer still advertised q closes qits in --web mode")
	}
	// q must not exit in F4. Separate q from 2 so the PTY does not coalesce them into one "q2" token.
	p.types("q")
	time.Sleep(30 * time.Millisecond)
	p.types("2")
	eventually(t, "403 on far-2", func() bool { return p.sees("403") })
	p.types("\x1b[27u\x1bOR")
	eventually(t, "F3 agents", func() bool { return p.shows("tester") })
	if p.shows("q closes qits") {
		t.Error("F3 footer still advertised q closes qits in --web mode")
	}
	// q must not exit in F3.
	p.types("q")
	time.Sleep(30 * time.Millisecond)
	p.types("2")
	eventually(t, "switched to far-3", func() bool { return f.dialled("far-3") && p.sees("ready-far-3") })
	eventually(t, "OSC 5113 agent far-3", func() bool { return p.sees("\x1b]5113;agent;far-3\x1b\\") })

	// F5 wait entry Enter emits OSC 5113 open;<url>.
	p.types("\x1b[15~")
	eventually(t, "F5 waits", func() bool { return p.shows("qx-rr-3") })
	p.types("\r")
	eventually(t, "OSC 5113 open wait", func() bool {
		return p.sees("\x1b]5113;open;https://qits.test/releases/requests/qx-rr-3\x1b\\")
	})
	p.shuts(t, "qx-rr-3")

	// Ctrl-] must be disabled (neither detach nor forward \x1d to the harness).
	p.types("\x1d")
	p.types("still-here")
	eventually(t, "input after Ctrl-]", func() bool { return strings.Contains(f.got("far-3"), "still-here") })
	if strings.Contains(f.got("far-3"), "\x1d") {
		t.Errorf("Ctrl-] leaked to harness: %q", f.got("far-3"))
	}

	if err := finish(); err != nil {
		t.Errorf("openAgents returned %v", err)
	}
	if newestCalls.Load() != 0 {
		t.Errorf("askNewest called %d times in --web mode", newestCalls.Load())
	}
	if audioDials.Load() != 0 {
		t.Errorf("audio bridge dialled %d times in --web mode", audioDials.Load())
	}
	if _, err := os.Stat(browserMarker); err == nil {
		t.Error("xdg-open was invoked in --web mode")
	}
}

func TestWebOpenNarrowViewport(t *testing.T) {
	b := newBench(t, echo)
	newFleet(b)

	// Below 60x15 fails without --web.
	newPersonSized(t, b, 36, 10)
	b.line(map[string]any{"agent": "far-1", "project": "qits"})
	if err := openAgents(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "60x15") {
		t.Fatalf("expected 60x15 error without --web, got %v", err)
	}

	// Below 20x6 still fails with --web.
	newPersonSized(t, b, 15, 5)
	b.line(map[string]any{"agent": "far-1", "project": "qits", "web": true})
	if err := openAgents(t.Context(), b.call); err == nil || !strings.Contains(err.Error(), "20x6") {
		t.Fatalf("expected 20x6 error below web floor, got %v", err)
	}

	// 20x6 succeeds with --web.
	ctx, cancel := context.WithCancel(t.Context())
	p := newPersonSized(t, b, 20, 6)
	b.line(map[string]any{"agent": "far-1", "project": "qits", "web": true})
	done := make(chan error, 1)
	go func() { done <- openAgents(ctx, b.call) }()
	var closed bool
	finish := func() error {
		if closed {
			return nil
		}
		closed = true
		cancel()
		return <-done
	}
	defer func() { _ = finish() }()
	eventually(t, "narrow web terminal ready", func() bool { return p.sees("ready-far-1") })
	if err := finish(); err != nil {
		t.Errorf("openAgents at 20x6 returned %v", err)
	}
}

func TestWebOpenDirectFallbackStartingAnd403(t *testing.T) {
	cases := []struct {
		name      string
		forbidAll bool
		agentJSON map[string]any
		wantOK    bool
	}{
		{
			name: "phase STARTING platform agent",
			agentJSON: map[string]any{
				"agentId":        "starting-desk",
				"name":           "desk",
				"kind":           "PROJECT",
				"projectSlug":    "qits",
				"workspaceRowId": 22,
				"runState":       "RUNNING",
				"phase":          "STARTING",
				"activity":       "IDLE",
				"createdAt":      "2026-12-30T10:00:00Z",
			},
			wantOK: true,
		},
		{
			name:      "403 on list endpoints (qits:agent or browser session)",
			forbidAll: true,
			agentJSON: map[string]any{
				"agentId":        "solo-agent",
				"name":           "ui-builder",
				"kind":           "PROJECT",
				"projectSlug":    "qits",
				"workspaceRowId": 25,
				"runState":       "RUNNING",
				"phase":          "STARTING",
				"activity":       "BUSY",
				"createdAt":      "2026-12-30T10:00:00Z",
			},
			wantOK: true,
		},
		{
			name:      "browser session opening ad-hoc agent",
			forbidAll: true,
			agentJSON: map[string]any{
				"agentId":        "adhoc-web-1",
				"name":           "adhoc-amber-fox",
				"displayName":    "Ad hoc 1",
				"kind":           "ADHOC",
				"adhoc":          true,
				"projectSlug":    "qits",
				"workspaceRowId": 31,
				"host":           "laptop-1",
				"runState":       "RUNNING",
				"phase":          "READY",
				"activity":       "IDLE",
				"createdAt":      "2026-12-30T10:00:00Z",
			},
			wantOK: true,
		},
		{
			name:      "stopped agent is refused",
			forbidAll: true,
			agentJSON: map[string]any{
				"agentId":        "stopped-1",
				"name":           "desk",
				"workspaceRowId": 22,
				"runState":       "STOPPED",
				"phase":          "READY",
			},
			wantOK: false,
		},
		{
			name:      "unplaced agent (workspaceRowId 0) is refused",
			forbidAll: true,
			agentJSON: map[string]any{
				"agentId":        "unplaced-1",
				"name":           "desk",
				"workspaceRowId": 0,
				"runState":       "RUNNING",
				"phase":          "STARTING",
			},
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newBench(t, echo)
			f := newFleet(b)
			targetID := tc.agentJSON["agentId"].(string)
			b.cloud.do(func() {
				if tc.forbidAll {
					b.cloud.placed = nil
				}
				b.cloud.commands[targetID] = "runs"
			})
			b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
				if tc.forbidAll && (r.URL.Path == adhocPath || r.URL.Path == agentsPath) {
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(map[string]string{"message": "forbidden"})
					return true
				}
				if r.URL.Path == agentsPath+"/"+targetID {
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(tc.agentJSON)
					return true
				}
				return false
			}

			ctx, cancel := context.WithCancel(t.Context())
			p := newPerson(t, b)
			b.line(map[string]any{"agent": targetID, "project": "qits", "web": true})
			done := make(chan error, 1)
			go func() { done <- openAgents(ctx, b.call) }()
			var closed bool
			finish := func() error {
				if closed {
					return nil
				}
				closed = true
				cancel()
				return <-done
			}
			defer func() { _ = finish() }()

			if !tc.wantOK {
				closed = true
				err := <-done
				cancel()
				if err == nil || !strings.Contains(err.Error(), "No agent '"+targetID+"' runs") {
					t.Errorf("got err=%v, want No agent error", err)
				}
				return
			}

			eventually(t, "fallback agent ready", func() bool { return f.dialled(targetID) && p.sees("ready-"+targetID) })
			eventually(t, "OSC 5113 emitted", func() bool { return p.sees("\x1b]5113;agent;" + targetID + "\x1b\\") })

			// Wait for initial crew.look() to finish and verify the agent stays present in F3.
			p.types("\x1bOR")
			eventually(t, "agent stays in F3 after look", func() bool { return p.shows("◂") })

			if err := finish(); err != nil {
				t.Errorf("openAgents returned %v", err)
			}
		})
	}
}

func TestWebOpenSkipsServerClipboardLookup(t *testing.T) {
	b := newBench(t, echo)
	f := newFleet(b)
	// Empty PATH so any server clipboard lookup would fail with "qits needs wl-paste or xclip".
	b.call.Platform.Env["PATH"] = t.TempDir()
	delete(b.call.Platform.Env, "WAYLAND_DISPLAY")
	delete(b.call.Platform.Env, "DISPLAY")

	ctx, cancel := context.WithCancel(t.Context())
	p := newPerson(t, b)
	b.line(map[string]any{"agent": "far-1", "project": "qits", "web": true})
	done := make(chan error, 1)
	go func() { done <- openAgents(ctx, b.call) }()
	var closed bool
	finish := func() error {
		if closed {
			return nil
		}
		closed = true
		cancel()
		return <-done
	}
	defer func() { _ = finish() }()

	eventually(t, "far-1 ready", func() bool { return p.sees("ready-far-1") })

	// Ctrl-V, Alt-V, and empty paste in harness prompt must not invoke server clipboard lookup.
	p.types("\x16\x1bv\x1b[200~\x1b[201~after-clip")
	eventually(t, "text after clip keys", func() bool { return strings.Contains(f.got("far-1"), "after-clip") })
	if p.sees("wl-paste") || p.sees("xclip") || p.sees("pasting the image") {
		t.Error("web mode attempted server clipboard lookup in prompt")
	}

	// Browser-uploaded image path via bracketed paste reaches the harness cleanly.
	p.types("\x1b[200~/tmp/qits-pasted/shot.png\x1b[201~")
	eventually(t, "browser image paste in prompt", func() bool {
		return strings.Contains(f.got("far-1"), "\x1b[200~/tmp/qits-pasted/shot.png\x1b[201~")
	})

	// Open F6 box: Ctrl-V / Alt-V / empty paste must not invoke server clipboard lookup.
	p.types("\x1b[17~")
	eventually(t, "F6 open", func() bool { return p.shows("F6 message") })
	p.types("\x16\x1bv\x1b[200~\x1b[201~")
	// Browser-uploaded image path via bracketed paste lands inside F6 box.
	p.types("\x1b[200~/tmp/qits-pasted/box.png\x1b[201~")
	eventually(t, "browser image paste in F6 box", func() bool { return p.shows("/tmp/qits-pasted/box.png") })
	if p.sees("wl-paste") || p.sees("xclip") || p.shows("[Image #") {
		t.Error("web mode attempted server clipboard lookup in F6 box")
	}

	if err := finish(); err != nil {
		t.Errorf("openAgents returned %v", err)
	}
}

func TestBracketedPasteClosesOpenMenuAndDelivers(t *testing.T) {
	b := newBench(t, echo)
	f := newFleet(b)

	ctx, cancel := context.WithCancel(t.Context())
	p := newPerson(t, b)
	b.line(map[string]any{"agent": "far-1", "project": "qits", "web": true})
	done := make(chan error, 1)
	go func() { done <- openAgents(ctx, b.call) }()
	var closed bool
	finish := func() error {
		if closed {
			return nil
		}
		closed = true
		cancel()
		return <-done
	}
	defer func() { _ = finish() }()

	eventually(t, "far-1 ready", func() bool { return p.sees("ready-far-1") })

	// Case 1: F1 menu open, F6 box closed -> bracketed paste closes menu and goes to harness.
	p.types("\x1bOP")
	eventually(t, "F1 open", func() bool { return p.shows("IMPLEMENTING") })
	p.types("\x1b[200~page context\x1b[201~")
	eventually(t, "paste delivered to harness", func() bool {
		return strings.Contains(f.got("far-1"), "\x1b[200~page context\x1b[201~")
	})
	eventually(t, "F1 closed after paste", func() bool { return !p.shows("IMPLEMENTING") })

	// Case 2: F4 menu open, chunked paste -> menu closes and full paste goes to harness.
	p.types("\x1bOS")
	eventually(t, "F4 open", func() bool { return p.shows("ws-proof ws-21") })
	p.types("\x1b[200~chunk-one-")
	time.Sleep(20 * time.Millisecond)
	p.types("chunk-two\x1b[201~")
	eventually(t, "chunked paste delivered", func() bool {
		return strings.Contains(f.got("far-1"), "\x1b[200~chunk-one-chunk-two\x1b[201~")
	})
	eventually(t, "F4 closed after paste", func() bool { return !p.shows("ws-proof ws-21") })

	// Case 3: F6 box open AND F1 menu open on top -> bracketed paste closes F1 and inserts into F6 box.
	p.types("\x1b[17~")
	eventually(t, "F6 open", func() bool { return p.shows("F6 message") })
	p.types("\x1bOP")
	eventually(t, "F1 open over F6", func() bool { return p.shows("IMPLEMENTING") })
	p.types("\x1b[200~into-f6-box\x1b[201~")
	eventually(t, "paste in F6 box", func() bool { return p.shows("into-f6-box") && !p.shows("IMPLEMENTING") })

	if err := finish(); err != nil {
		t.Errorf("openAgents returned %v", err)
	}
}

func TestHarnessCannotSpoofOSC5113(t *testing.T) {
	payloads := []string{
		"\x1b]5113;open;https://evil.test\x1b\\",
		"\x1b]5113;open;https://evil.test\x07",
		"\x1b]5113;agent;spoofed-id\x1b\\",
		"\x1b]5113;images;spoofed-id\x1b\\",
		"\x9d5113;open;https://evil.test\x9c",
		"\x9d5113;images;spoofed-id\x9c",
	}
	for _, payload := range payloads {
		s := newScreen(40, 5)
		_, _ = s.Write([]byte("hi" + payload + "there"))
		var out strings.Builder
		s.flush(&out)
		s.paint(&out, nil, false)
		s.Close()
		if got := out.String(); strings.Contains(got, "5113") || strings.Contains(got, "evil.test") || strings.Contains(got, "spoofed-id") {
			t.Errorf("harness spoofed OSC 5113 for %q: %q", payload, got)
		}
	}
}

func TestDirectAgentParsesWrappedAndUnwrapped(t *testing.T) {
	// Also verify emitOSC rejects control characters.
	b := newBench(t, nobody)
	p := newPerson(t, b)
	a := &agent{out: p.theirs, web: true}
	a.emitOSC("open", "https://qits.test/bad\x1b\\evil")
	a.emitOSC("agent", "good-id")
	eventually(t, "good OSC 5113", func() bool { return p.sees("\x1b]5113;agent;good-id\x1b\\") })
	if p.sees("evil") {
		t.Error("emitOSC emitted value containing control characters")
	}
}

func TestDirectAgentUnwrapsAgentObject(t *testing.T) {
	b := newBench(t, nobody)
	l := b.local(t)
	l.web = true
	b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == agentsPath+"/wrapped-1" {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"agent": map[string]any{
					"agentId":        "wrapped-1",
					"name":           "desk",
					"workspaceRowId": 12,
					"runState":       "RUNNING",
					"phase":          "STARTING",
				},
			})
			return true
		}
		return false
	}
	at, ok, err := l.direct(t.Context(), &hosts{}, "wrapped-1")
	if err != nil || !ok || at.ID != "wrapped-1" || at.Workspace != "ws-12" || at.Host != "ws-proof" || !slices.Equal([]bool{at.Running, at.Platform}, []bool{true, true}) {
		t.Fatalf("direct() = %+v, %v, %v", at, ok, err)
	}
}
