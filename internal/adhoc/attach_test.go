package adhoc

import (
	"bytes"
	"encoding/json"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"
	"golang.org/x/sys/unix"
)

func TestAttachPlatformAndDirectAgentsWithoutDocker(t *testing.T) {
	cases := []struct {
		name      string
		target    string
		agentJSON map[string]any
		wantHead  string
	}{
		{
			name:   "worker agent",
			target: "worker-1",
			agentJSON: map[string]any{
				"agentId":        "worker-1",
				"entityId":       "qits-9",
				"entityTitle":    "The ninth",
				"kind":           "WORKER",
				"projectSlug":    "qits",
				"harness":        "CLAUDE",
				"workspaceRowId": 20,
				"runState":       "RUNNING",
				"phase":          "READY",
				"activity":       "IDLE",
				"createdAt":      "2027-01-02T10:00:00Z",
			},
			wantHead: "qits-9",
		},
		{
			name:   "desk agent",
			target: "desk-1",
			agentJSON: map[string]any{
				"agentId":        "desk-1",
				"name":           "desk",
				"kind":           "PROJECT",
				"projectSlug":    "qits",
				"harness":        "CLAUDE",
				"workspaceRowId": 21,
				"runState":       "RUNNING",
				"phase":          "READY",
				"activity":       "IDLE",
				"createdAt":      "2027-01-02T10:00:00Z",
			},
			wantHead: "desk",
		},
		{
			name:   "refiner agent",
			target: "refiner-1",
			agentJSON: map[string]any{
				"agentId":        "refiner-1",
				"name":           "refiner",
				"kind":           "REFINER",
				"projectSlug":    "qits",
				"harness":        "AGY",
				"workspaceRowId": 22,
				"runState":       "RUNNING",
				"phase":          "READY",
				"activity":       "BUSY",
				"createdAt":      "2027-01-02T10:00:00Z",
			},
			wantHead: "refiner",
		},
		{
			name:   "STARTING phase agent",
			target: "starting-1",
			agentJSON: map[string]any{
				"agentId":        "starting-1",
				"name":           "worker-starting",
				"kind":           "WORKER",
				"projectSlug":    "qits",
				"harness":        "CLAUDE",
				"workspaceRowId": 23,
				"runState":       "RUNNING",
				"phase":          "STARTING",
				"activity":       "IDLE",
				"createdAt":      "2027-01-02T10:00:00Z",
			},
			wantHead: "worker-starting",
		},
		{
			name:   "node-hosted ad-hoc agent without local Docker",
			target: "adhoc-node-1",
			agentJSON: map[string]any{
				"agentId":        "adhoc-node-1",
				"name":           "adhoc-node-fox",
				"displayName":    "Node fox",
				"kind":           "ADHOC",
				"adhoc":          true,
				"projectSlug":    "qits",
				"harness":        "AGY",
				"workspaceRowId": 31,
				"host":           "node-worker-2",
				"runState":       "RUNNING",
				"phase":          "READY",
				"activity":       "IDLE",
				"createdAt":      "2027-01-02T10:00:00Z",
			},
			wantHead: "Node fox",
		},
		{
			name:   "foreign ad-hoc agent (admin attach)",
			target: "adhoc-foreign-1",
			agentJSON: map[string]any{
				"agentId":        "adhoc-foreign-1",
				"name":           "adhoc-other-user",
				"kind":           "ADHOC",
				"adhoc":          true,
				"projectSlug":    "qits",
				"harness":        "CLAUDE",
				"workspaceRowId": 32,
				"host":           "other-laptop",
				"runState":       "RUNNING",
				"phase":          "READY",
				"activity":       "IDLE",
				"createdAt":      "2027-01-02T10:00:00Z",
			},
			wantHead: "adhoc-other-user",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newBench(t, echo)
			f := newFleet(b)
			b.call.Platform.Env["DOCKER_HOST"] = "unix:///nonexistent/docker.sock"
			b.cloud.do(func() {
				b.cloud.commands[tc.target] = "runs"
			})
			b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path == agentsPath+"/"+tc.target {
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(tc.agentJSON)
					return true
				}
				return false
			}

			p := newPerson(t, b)
			b.line(map[string]any{"agent": tc.target})
			done := make(chan error, 1)
			go func() { done <- Attach(t.Context(), b.call, tc.target, false) }()

			eventually(t, "wrapped TUI ready for "+tc.target, func() bool {
				return f.dialled(tc.target) && p.sees("ready-"+tc.target) && p.sees(tc.wantHead)
			})
			p.types("ping-" + tc.target)
			eventually(t, "keystrokes delivered", func() bool {
				return strings.Contains(f.got(tc.target), "ping-"+tc.target)
			})

			// Open F3 and confirm the agent stays visible across background crew.look() refreshes.
			p.types("\x1bOR")
			eventually(t, "agent visible in F3", func() bool { return p.shows("◂") })
			p.types("\x1d")
			if err := result(t, done); err != nil {
				t.Fatalf("Attach returned %v", err)
			}
		})
	}
}

func TestAttachByWorkAndAdhocNameFallback(t *testing.T) {
	t.Run("--work resolves authoritative agentId", func(t *testing.T) {
		b := newBench(t, echo)
		f := newFleet(b)
		b.call.Platform.Env["DOCKER_HOST"] = "unix:///nonexistent/docker.sock"
		b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == agentsPath+"/qits-9" {
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"agentId":        "far-1",
					"entityId":       "qits-9",
					"entityTitle":    "The ninth",
					"kind":           "WORKER",
					"projectSlug":    "qits",
					"harness":        "CLAUDE",
					"workspaceRowId": 20,
					"runState":       "RUNNING",
					"phase":          "READY",
					"activity":       "IDLE",
					"createdAt":      "2027-01-02T10:00:00Z",
				})
				return true
			}
			return false
		}

		p := newPerson(t, b)
		b.line(map[string]any{"work": "qits-9"})
		done := make(chan error, 1)
		go func() { done <- Attach(t.Context(), b.call, "qits-9", true) }()

		eventually(t, "far-1 opened via --work qits-9", func() bool {
			return f.dialled("far-1") && p.sees("ready-far-1")
		})
		// F1 shows the resolved work item.
		p.types("\x1bOP")
		eventually(t, "F1 shows work item", func() bool { return p.shows("qits-9") && p.shows("IMPLEMENTING") })
		p.types("\x1d")
		if err := result(t, done); err != nil {
			t.Fatalf("Attach --work returned %v", err)
		}
	})

	t.Run("prefers richer adhoc entry from all and fills missing Harness/Host", func(t *testing.T) {
		b := newBench(t, nobody)
		l := b.local(t)
		l.wide, l.directOK = true, true
		b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == agentsPath+"/a-local" {
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"agentId":        "a-local",
					"name":           "adhoc-amber-fox",
					"kind":           "ADHOC",
					"adhoc":          true,
					"projectSlug":    "qits",
					"harness":        "AGY",
					"host":           "my-laptop",
					"workspaceRowId": 7,
					"runState":       "RUNNING",
					"phase":          "READY",
				})
				return true
			}
			return false
		}
		rich := placed{
			ID:        "a-local",
			Name:      "adhoc-amber-fox",
			Workspace: "ws-7",
			Lease:     "lease-9",
			Daemon:    "2026.1.1",
			Image:     "2026.1.2",
			Outdated:  true,
			Work:      []string{"Fix login"},
			Asked:     true,
			Kept:      "typed",
			Running:   true,
			Command:   "cmd-1",
		}
		got, all, err := l.resolveAttach(t.Context(), &hosts{}, []placed{rich}, "a-local", false)
		if err != nil {
			t.Fatalf("resolveAttach: %v", err)
		}
		if len(all) != 1 || got.Lease != "lease-9" || got.Daemon != "2026.1.1" || got.Image != "2026.1.2" || !got.Outdated ||
			len(got.Work) != 1 || got.Work[0] != "Fix login" || !got.Asked || got.Kept != "typed" ||
			got.Harness != "AGY" || got.Host != "my-laptop" {
			t.Errorf("unexpected merged entry: %+v", got)
		}
	})

	t.Run("404 falls back to running ad-hoc Name only when !byWork", func(t *testing.T) {
		b := newBench(t, echo)
		f := newFleet(b)
		b.call.Platform.Env["DOCKER_HOST"] = "unix:///nonexistent/docker.sock"
		b.cloud.do(func() {
			b.cloud.agents["agent-adhoc-amber-fox"] = &placed{
				ID:        "agent-adhoc-amber-fox",
				Name:      "adhoc-amber-fox",
				Project:   "qits",
				Workspace: "ws-7",
				Host:      "remote-box",
				Running:   true,
				Harness:   "CLAUDE",
			}
			b.cloud.commands["agent-adhoc-amber-fox"] = "runs"
		})
		b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == agentsPath+"/adhoc-amber-fox" {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]string{"message": "No active agent works on adhoc-amber-fox."})
				return true
			}
			return false
		}

		// With byWork=true, must NOT match ad-hoc Name; returns 404.
		newPerson(t, b)
		b.line(map[string]any{"work": "adhoc-amber-fox"})
		if err := Attach(t.Context(), b.call, "adhoc-amber-fox", true); err == nil || !strings.Contains(err.Error(), "No active agent") {
			t.Fatalf("byWork=true should return 404, got %v", err)
		}

		// With byWork=false, matches running ad-hoc Name and attaches.
		p := newPerson(t, b)
		b.line(map[string]any{"agent": "adhoc-amber-fox"})
		done := make(chan error, 1)
		go func() { done <- Attach(t.Context(), b.call, "adhoc-amber-fox", false) }()
		eventually(t, "matched by ad-hoc name", func() bool {
			return f.dialled("agent-adhoc-amber-fox") && p.sees("ready-agent-adhoc-amber-fox")
		})
		p.types("\x1d")
		if err := result(t, done); err != nil {
			t.Fatalf("Attach by name returned %v", err)
		}
	})
}

func TestAttach403ListFallbackMissingAdhocAndUnplaced(t *testing.T) {
	t.Run("403 and missing list fallback persists across crew.look", func(t *testing.T) {
		for _, adhocStatus := range []int{http.StatusForbidden, http.StatusNotFound} {
			b := newBench(t, echo)
			f := newFleet(b)
			b.call.Platform.Env["DOCKER_HOST"] = "unix:///nonexistent/docker.sock"
			b.cloud.do(func() {
				b.cloud.placed = nil
				b.cloud.commands["solo-1"] = "runs"
			})
			var directHits atomic.Int32
			b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case adhocPath:
					w.WriteHeader(adhocStatus)
					_ = json.NewEncoder(w).Encode(map[string]string{"message": "unavailable"})
					return true
				case agentsPath:
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(map[string]string{"message": "forbidden"})
					return true
				case agentsPath + "/solo-1":
					directHits.Add(1)
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"agentId":        "solo-1",
						"name":           "worker-solo",
						"kind":           "WORKER",
						"projectSlug":    "qits",
						"workspaceRowId": 25,
						"runState":       "RUNNING",
						"phase":          "STARTING",
						"activity":       "BUSY",
					})
					return true
				}
				return false
			}

			p := newPerson(t, b)
			b.line(map[string]any{"agent": "solo-1"})
			done := make(chan error, 1)
			go func() { done <- Attach(t.Context(), b.call, "solo-1", false) }()

			eventually(t, "solo-1 connected", func() bool { return f.dialled("solo-1") && p.sees("ready-solo-1") })
			// Opening F3 triggers a fresh crew.look() which calls l.direct() again because directOK is true.
			p.types("\x1bOR")
			eventually(t, "solo-1 stays in F3 after crew.look", func() bool {
				return directHits.Load() >= 2 && p.shows("worker-solo ◂")
			})
			p.types("\x1d")
			if err := result(t, done); err != nil {
				t.Fatalf("status %d: Attach returned %v", adhocStatus, err)
			}
		}
	})

	t.Run("crew.look skips direct re-add when agent is in c.gone", func(t *testing.T) {
		b := newBench(t, nobody)
		l := b.local(t)
		l.wide, l.directOK = true, true
		var directCalled atomic.Int32
		b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == agentsPath {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]string{"message": "forbidden"})
				return true
			}
			if r.URL.Path == agentsPath+"/gone-1" {
				directCalled.Add(1)
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"agentId": "gone-1", "workspaceRowId": 7, "runState": "RUNNING",
				})
				return true
			}
			return false
		}
		c := newCrew(t.Context(), l)
		c.at = placed{ID: "gone-1", Name: "adhoc-gone", Workspace: "ws-7", Running: true}
		c.gone["gone-1"] = true
		c.look(t.Context())
		res := <-c.looks
		if directCalled.Load() != 0 || len(res.all) != 0 {
			t.Errorf("expected gone agent not re-fetched; directCalled=%d all=%+v", directCalled.Load(), res.all)
		}
	})

	t.Run("unplaced agent skips projects resolve and release-requests query", func(t *testing.T) {
		b := newBench(t, echo)
		f := newFleet(b)
		b.call.Platform.Env["DOCKER_HOST"] = "unix:///nonexistent/docker.sock"
		var badCalls atomic.Int32
		b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasPrefix(r.URL.Path, "/projects/api/projects") || strings.HasPrefix(r.URL.Path, "/release/") {
				badCalls.Add(1)
				w.WriteHeader(http.StatusInternalServerError)
				return true
			}
			if r.URL.Path == agentsPath+"/unplaced-agent" {
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"agentId":        "unplaced-agent",
					"name":           "orphan",
					"kind":           "WORKER",
					"workspaceRowId": 26,
					"runState":       "RUNNING",
					"phase":          "READY",
				})
				return true
			}
			return false
		}
		b.cloud.do(func() { b.cloud.commands["unplaced-agent"] = "runs" })

		// Direct source.read check: empty slug skips release-requests cleanly.
		s := initialSource(b.call.Platform, placed{ID: "unplaced-agent", Name: "orphan"})
		if !s.unplaced || s.slug != "" {
			t.Fatalf("initialSource = %+v, want unplaced with empty slug", s)
		}
		gotLists := s.read(t.Context(), nil, nil)
		if gotLists.err != nil || len(gotLists.work) == 0 || len(gotLists.requests) != 0 {
			t.Fatalf("source.read with empty slug = %+v", gotLists)
		}

		p := newPerson(t, b)
		b.line(map[string]any{"agent": "unplaced-agent"})
		done := make(chan error, 1)
		go func() { done <- Attach(t.Context(), b.call, "unplaced-agent", false) }()
		eventually(t, "unplaced agent ready", func() bool {
			return f.dialled("unplaced-agent") && p.sees("ready-unplaced-agent")
		})
		// Open F1 to ensure background keeper read completed without touching /release/ or /projects/api/projects.
		p.types("\x1bOP")
		eventually(t, "F1 loaded", func() bool { return p.shows("qits-1") })
		p.types("\x1d")
		if err := result(t, done); err != nil {
			t.Fatalf("Attach unplaced returned %v", err)
		}
		if badCalls.Load() != 0 {
			t.Errorf("unplaced attach called /projects/api/projects or /release/ %d times", badCalls.Load())
		}
	})
}

func TestAttachRefusalsBeforeRawMode(t *testing.T) {
	modeOf := func(t *testing.T, p *person) unix.Termios {
		t.Helper()
		m, err := unix.IoctlGetTermios(int(p.theirs.Fd()), unix.TCGETS)
		if err != nil {
			t.Fatal(err)
		}
		return *m
	}

	cases := []struct {
		name     string
		status   int
		body     map[string]any
		wantText string
	}{
		{
			name:     "stopped agent",
			status:   http.StatusOK,
			body:     map[string]any{"agentId": "a-stopped", "runState": "STOPPED", "workspaceRowId": 20},
			wantText: "Agent a-stopped is not running (STOPPED): it has no terminal.",
		},
		{
			name:     "no workspace slot yet",
			status:   http.StatusOK,
			body:     map[string]any{"agentId": "a-queued", "runState": "RUNNING", "workspaceRowId": 0},
			wantText: "Agent a-queued has no workspace slot yet: it has no terminal.",
		},
		{
			name:     "HTTP 404",
			status:   http.StatusNotFound,
			body:     map[string]any{"message": "No active agent works on qits-404."},
			wantText: "No active agent works on qits-404.",
		},
		{
			name:     "HTTP 403",
			status:   http.StatusForbidden,
			body:     map[string]any{"message": "Forbidden agent access"},
			wantText: "Forbidden agent access",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newBench(t, echo)
			b.call.Platform.Env["DOCKER_HOST"] = "unix:///nonexistent/docker.sock"
			var startCalled atomic.Int32
			b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
				if strings.HasSuffix(r.URL.Path, "/start") {
					startCalled.Add(1)
				}
				if r.URL.Path == agentsPath+"/target-id" {
					w.WriteHeader(tc.status)
					_ = json.NewEncoder(w).Encode(tc.body)
					return true
				}
				return false
			}
			p := newPerson(t, b)
			before := modeOf(t, p)
			b.line(map[string]any{"agent": "target-id"})
			err := Attach(t.Context(), b.call, "target-id", false)
			if err == nil || !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("Attach() err = %v, want substring %q", err, tc.wantText)
			}
			if startCalled.Load() != 0 {
				t.Error("Attach attempted to start a stopped/refused agent")
			}
			if after := modeOf(t, p); after != before {
				t.Error("terminal mode changed on refusal")
			}
		})
	}

	t.Run("terminal smaller than 60x15", func(t *testing.T) {
		b := newBench(t, echo)
		newPersonSized(t, b, 40, 10)
		b.line(map[string]any{"agent": "a1"})
		if err := Attach(t.Context(), b.call, "a1", false); err == nil || !strings.Contains(err.Error(), "60x15") {
			t.Fatalf("expected 60x15 error, got %v", err)
		}
	})
}

func TestAttachWrappedTUIFeaturesWithoutDocker(t *testing.T) {
	b := newBench(t, echo)
	b.call.Platform.Env["DOCKER_HOST"] = "unix:///nonexistent/docker.sock"

	// Put a fake `agy` mic-serve and fake `wl-paste` on PATH so audio + clipboard both work.
	marker := t.TempDir() + "/mic.log"
	writeFakeAgy(t, b.call.Platform.Env["PATH"], "ok", marker)
	clipPNG := picture(t, png.Encode)
	clips(t, b.call.Platform.Env, "image/png", clipPNG)

	// Submitted image + pitch PNGs served via away (/workspaces/agent/agy-worker/images...).
	origPNG := solidPNG(t, 12, 8, color.RGBA{R: 20, G: 120, B: 220, A: 255})
	pitchPNG := solidPNG(t, 12, 8, color.RGBA{R: 40, G: 200, B: 80, A: 255})

	var (
		mu             sync.Mutex
		typed          string
		frames         []map[string]any
		uploadedImage  []byte
		audioDials     atomic.Int32
		transition     *agentTransition
		transitionReqs []string
	)

	// Serve terminal, images, and audio for `agy-worker` over the platform proxy (`away`).
	b.cloud.proxied = func(rest string, w http.ResponseWriter, r *http.Request) {
		switch {
		case rest == "agy-worker/images" && r.Method == http.MethodPost:
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			uploadedImage = raw
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]string{"path": "/tmp/qits-pasted/shot.png"})
			return
		case rest == "agy-worker/images" && r.Method == http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"images": []map[string]any{{
					"id":                 "img-1.png",
					"filename":           "img-1.png",
					"contentType":        "image/png",
					"size":               len(origPNG),
					"width":              12,
					"height":             8,
					"createdAt":          "2027-01-02T10:00:00Z",
					"latestPitchVersion": 1,
					"pitches": []map[string]any{{
						"version":   1,
						"note":      "Crisper header",
						"hasHtml":   true,
						"width":     12,
						"height":    8,
						"imageSize": len(pitchPNG),
						"createdAt": "2027-01-02T10:05:00Z",
					}},
				}},
			})
			return
		case rest == "agy-worker/images/img-1.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(origPNG)
			return
		case rest == "agy-worker/images/img-1.png/pitches/1/image":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pitchPNG)
			return
		case rest == "agy-worker":
			socket, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer socket.CloseNow()
			tell(socket, "ready-agy-worker\r\n❯ ")
			sendPrompt := func(held bool) {
				raw, _ := json.Marshal(map[string]any{"type": "prompt", "blocked": "", "dialog": false, "notificationsBlocked": held})
				_ = socket.Write(r.Context(), websocket.MessageBinary, raw)
			}
			sendPrompt(false)
			for {
				frame, err := frameOf(r, socket)
				if err != nil {
					return
				}
				mu.Lock()
				frames = append(frames, frame)
				if text, ok := frame["data"].(string); ok {
					typed += text
					tell(socket, text)
				}
				mu.Unlock()
				if frame["type"] == "blockNotifications" {
					sendPrompt(frame["block"] == true)
				}
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
	b.cloud.audioProxied = func(id string, w http.ResponseWriter, r *http.Request) {
		if id != "agy-worker" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		audioDials.Add(1)
		<-r.Context().Done()
	}

	agentView := func() map[string]any {
		mu.Lock()
		tr := transition
		mu.Unlock()
		out := map[string]any{
			"agentId":        "agy-worker",
			"entityId":       "qits-9",
			"entityTitle":    "The ninth",
			"kind":           "WORKER",
			"projectSlug":    "qits",
			"harness":        "AGY",
			"workspaceRowId": 20,
			"runState":       "RUNNING",
			"phase":          "READY",
			"activity":       "IDLE",
			"createdAt":      "2027-01-02T10:00:00Z",
		}
		if tr != nil {
			out["transition"] = map[string]any{
				"status":        tr.Status,
				"targetId":      tr.TargetID,
				"targetLabel":   tr.TargetLabel,
				"targetHarness": tr.TargetHarness,
				"targetKind":    tr.TargetKind,
			}
		}
		return out
	}

	b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == agentsPath && r.Method == http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"agents": []any{agentView()}})
			return true
		case r.URL.Path == agentsPath+"/agy-worker" && r.Method == http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(agentView())
			return true
		case r.URL.Path == agentsPath+"/agy-worker/transition/targets" && r.Method == http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"targets": []map[string]any{{
					"id":          "harness:CLAUDE",
					"label":       "Claude Code",
					"kind":        "HARNESS",
					"description": "Switch coding-agent harness to Claude Code",
				}},
			})
			return true
		case r.URL.Path == agentsPath+"/agy-worker/transition" && r.Method == http.MethodPost:
			var body struct {
				Target string `json:"target"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			transitionReqs = append(transitionReqs, "POST "+body.Target)
			transition = &agentTransition{
				Status:        "HANDOVER",
				TargetID:      body.Target,
				TargetLabel:   "Claude Code",
				TargetHarness: "CLAUDE",
				TargetKind:    "HARNESS",
			}
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(agentView())
			return true
		case r.URL.Path == agentsPath+"/agy-worker/transition" && r.Method == http.MethodDelete:
			mu.Lock()
			transitionReqs = append(transitionReqs, "DELETE")
			transition = &agentTransition{Status: "CANCELLED"}
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(agentView())
			return true
		}
		return false
	}

	p := newPerson(t, b)
	mark := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.seen.Len()
	}
	seesSince := func(at int, text string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		all := p.seen.String()
		if at > len(all) {
			return false
		}
		return strings.Contains(all[at:], text)
	}
	b.line(map[string]any{"agent": "agy-worker"})
	done := make(chan error, 1)
	go func() { done <- Attach(t.Context(), b.call, "agy-worker", false) }()

	// 1. Header bar & passive audio bridge dialled via away.
	eventually(t, "wrapped TUI header and harness ready", func() bool {
		return p.sees("ready-agy-worker") && p.sees("F3 agent") && p.sees("qits-9")
	})
	eventually(t, "passive audio bridge dialled", func() bool { return audioDials.Load() >= 1 })

	// 2. F3 platform agent actions: offers Transition ›, omits Delete ›, transitions & cancels.
	p.types("\x1bOR")
	eventually(t, "F3 list open", func() bool { return p.shows("1 qits-9 ◂") })
	at := mark()
	p.types("\x1b[C") // right arrow -> actions submenu
	eventually(t, "platform action submenu offers Transition and omits Delete", func() bool {
		return seesSince(at, "▸ Transition ›") && seesSince(at, "choose action")
	})
	if seesSince(at, "Delete ›") {
		t.Fatal("platform agent F3 actions submenu exposed Delete ›")
	}
	at = mark()
	p.types("\x1b[C") // right arrow -> load backend transition targets
	eventually(t, "platform transition targets loaded", func() bool {
		return seesSince(at, "▸ Claude Code")
	})
	at = mark()
	p.types("\r") // start transition
	eventually(t, "platform transition started", func() bool {
		return seesSince(at, "qits-9 transitions to Claude Code (handover)")
	})
	// Reopen F3 -> right arrow -> Cancel transition (and still no Delete ›).
	at = mark()
	p.types("\x1bOR")
	eventually(t, "F3 reflects handover state", func() bool {
		return seesSince(at, "transitioning to Claude Code (handover)")
	})
	at = mark()
	p.types("\x1b[C")
	eventually(t, "Cancel transition offered", func() bool {
		return seesSince(at, "▸ Cancel transition")
	})
	if seesSince(at, "Delete ›") {
		t.Fatal("platform agent in HANDOVER exposed Delete ›")
	}
	at = mark()
	p.types("\r") // cancel transition
	eventually(t, "platform transition cancelled", func() bool {
		return seesSince(at, "transition cancelled for qits-9")
	})
	p.types("\x1b") // close F3

	// 3. F7 image & pitch preview popup.
	p.types("\x1b[18~") // F7
	eventually(t, "F7 image popup shows capture and pitch note", func() bool {
		return p.shows("Crisper header") || p.sees("Crisper header")
	})
	p.types("\x1b") // close F7 popup
	eventually(t, "F7 popup closed", func() bool { return !p.shows("Crisper header") })

	// 4. F8 Voice Live toggle on AGY agent.
	p.types("\x1b[19~") // F8
	eventually(t, "F8 sends /voice live", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(typed, "/voice live\r")
	})
	p.types("\x1b[19~") // F8 again stops voice
	eventually(t, "F8 sends /voice stop", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(typed, "/voice stop\r")
	})

	// 5. Clipboard image paste via Ctrl-V -> POST /workspaces/agent/agy-worker/images.
	p.types("\x16")
	eventually(t, "clipboard image pasted", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return bytes.Equal(uploadedImage, clipPNG) && strings.Contains(typed, "\x1b[200~/tmp/qits-pasted/shot.png\x1b[201~")
	})

	// 6. F12 notification-block toggle.
	p.types("\x1b[24~") // F12
	eventually(t, "F12 opens with Block notifications", func() bool { return p.shows("Block notifications") })
	p.types("\x1b[B\r") // down to Block notifications, Enter
	eventually(t, "notifications blocked in header and sent to daemon", func() bool {
		mu.Lock()
		sent := slices.ContainsFunc(frames, func(f map[string]any) bool {
			return f["type"] == "blockNotifications" && f["block"] == true
		})
		mu.Unlock()
		return sent && p.sees("notifications blocked")
	})

	// 7. Clean detach on Ctrl-].
	p.types("\x1d")
	if err := result(t, done); err != nil {
		t.Fatalf("Attach returned %v", err)
	}
	mu.Lock()
	gotReqs := slices.Clone(transitionReqs)
	mu.Unlock()
	if !slices.Equal(gotReqs, []string{"POST harness:CLAUDE", "DELETE"}) {
		t.Errorf("transition requests = %v, want [POST harness:CLAUDE DELETE]", gotReqs)
	}
}
