package adhoc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func TestSiteGetPitchImageLocalAndAway(t *testing.T) {
	b := newBench(t, echo)
	origPNG := solidPNG(t, 12, 8, color.RGBA{R: 200, G: 40, B: 40, A: 255})
	pitchPNG := solidPNG(t, 14, 10, color.RGBA{R: 40, G: 200, B: 80, A: 255})
	ts := time.Date(2026, 12, 31, 19, 30, 0, 0, time.UTC)

	w := b.workspace(t, "ws-7", "lease-1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}

	// Default fake has no imagesServe -> 404 -> errImagesUnsupported.
	if _, _, err := w.getPitchImage(t.Context(), "agent-1", "img-1.png", 1); !errors.Is(err, errImagesUnsupported) {
		t.Fatalf("old daemon getPitchImage = %v, want errImagesUnsupported", err)
	}

	var localStatus int
	var localBody string
	b.inside.imagesServe = func(agent, rest string, rw http.ResponseWriter, r *http.Request) {
		if agent != "agent-1" || r.Method != http.MethodGet {
			t.Errorf("unexpected local request: %s %s %s", r.Method, agent, rest)
		}
		if localStatus != 0 {
			rw.WriteHeader(localStatus)
			_, _ = io.WriteString(rw, localBody)
			return
		}
		switch rest {
		case "":
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"images": []agentImageMeta{{
					ID:                 "019c-1.png",
					Filename:           "019c-1.png",
					ContentType:        "image/png",
					Size:               int64(len(origPNG)),
					CreatedAt:          ts,
					Width:              12,
					Height:             8,
					Path:               "/var/tmp/qits-agent-images/agent-1/019c-1.png",
					HasHTML:            true,
					HTMLPath:           "/var/tmp/qits-agent-images/agent-1/019c-1.html",
					LatestPitchVersion: 2,
					LatestPitchAt:      ts.Add(2 * time.Minute),
					Pitches: []agentImagePitchMeta{
						{Version: 1, Note: "Pass 1", HasHTML: true, Width: 14, Height: 10, ImageSize: int64(len(pitchPNG)), CreatedAt: ts.Add(time.Minute), ImagePath: "/var/tmp/qits-agent-images/agent-1/019c-1.pitches/v1.png"},
						{Version: 2, Note: "Pass 2", HasHTML: true, Width: 14, Height: 10, ImageSize: int64(len(pitchPNG)), CreatedAt: ts.Add(2 * time.Minute), ImagePath: "/var/tmp/qits-agent-images/agent-1/019c-1.pitches/v2.png"},
					},
				}},
			})
		case "019c-1.png/pitches/2/image":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(pitchPNG)
		default:
			rw.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(rw, `{"message":"No such pitch"}`)
		}
	}

	items, err := w.listImages(t.Context(), "agent-1")
	if err != nil || len(items) != 1 || !items[0].HasHTML || len(items[0].Pitches) != 2 || items[0].LatestPitchVersion != 2 {
		t.Fatalf("local listImages with pitches = %+v, %v", items, err)
	}
	raw, kind, err := w.getPitchImage(t.Context(), "agent-1", "019c-1.png", 2)
	if err != nil || kind != "image/png" || !bytes.Equal(raw, pitchPNG) {
		t.Fatalf("local getPitchImage = %d bytes, %q, %v", len(raw), kind, err)
	}
	if _, _, err := w.getPitchImage(t.Context(), "agent-1", "019c-1.png", 99); err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Errorf("local missing pitch err = %v", err)
	}
	localStatus, localBody = http.StatusMethodNotAllowed, `{"message":"Method not allowed"}`
	if _, _, err := w.getPitchImage(t.Context(), "agent-1", "019c-1.png", 2); !errors.Is(err, errImagesUnsupported) {
		t.Errorf("local 405 getPitchImage = %v", err)
	}

	// Remote (away) proxy calls.
	far := away{b.call.Platform}
	var awayStatus int
	var awayBody string
	b.cloud.proxied = func(sub string, rw http.ResponseWriter, _ *http.Request) {
		if awayStatus != 0 {
			rw.WriteHeader(awayStatus)
			_, _ = io.WriteString(rw, awayBody)
			return
		}
		if sub == "far-1/images/019c-1.png/pitches/2/image" {
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(pitchPNG)
			return
		}
		rw.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(rw, `{"message":"No such pitch"}`)
	}
	raw, kind, err = far.getPitchImage(t.Context(), "far-1", "019c-1.png", 2)
	if err != nil || kind != "image/png" || !bytes.Equal(raw, pitchPNG) {
		t.Fatalf("away getPitchImage = %d bytes, %q, %v", len(raw), kind, err)
	}
	if _, _, err := far.getPitchImage(t.Context(), "far-1", "019c-1.png", 99); err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Errorf("away missing pitch err = %v", err)
	}
	awayStatus, awayBody = http.StatusNotFound, `{"message":"No such agent route"}`
	if _, _, err := far.getPitchImage(t.Context(), "far-1", "019c-1.png", 2); !errors.Is(err, errImagesUnsupported) {
		t.Errorf("away old proxy getPitchImage = %v", err)
	}
}

func TestF7StackedBeforeAfterAllProtocols(t *testing.T) {
	origBytes := solidPNG(t, 16, 8, color.RGBA{R: 210, G: 40, B: 40, A: 255})
	origImg, origCfg, err := decodeImageBytes(origBytes)
	if err != nil {
		t.Fatal(err)
	}
	pitchBytes := solidPNG(t, 16, 8, color.RGBA{R: 40, G: 190, B: 70, A: 255})
	pitchImg, pitchCfg, err := decodeImageBytes(pitchBytes)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 12, 31, 19, 30, 0, 0, time.UTC)

	makePopup := func(proto imageProtocol, withPitch bool) *imagePopup {
		item := agentImageMeta{
			ID:          "019c-1.png",
			ContentType: "image/png",
			Size:        int64(len(origBytes)),
			CreatedAt:   ts,
			Width:       16,
			Height:      8,
		}
		if withPitch {
			item.LatestPitchVersion = 2
			item.Pitches = []agentImagePitchMeta{
				{Version: 1, Note: "First try", HasHTML: true, Width: 16, Height: 8, ImageSize: int64(len(pitchBytes)), CreatedAt: ts.Add(time.Minute)},
				{Version: 2, Note: "Tighter padding", HasHTML: true, Width: 16, Height: 8, ImageSize: int64(len(pitchBytes)), CreatedAt: ts.Add(2 * time.Minute)},
			}
		}
		p := &imagePopup{
			open:     true,
			protocol: proto,
			items:    []agentImageMeta{item},
			index:    0,
			pitchIdx: 1,
			cache: map[string]cachedImage{
				"019c-1.png": {raw: origBytes, contentType: "image/png", img: origImg, width: origCfg.Width, height: origCfg.Height},
			},
			pitchCache: map[string]cachedImage{
				pitchCacheKey("019c-1.png", 2): {raw: pitchBytes, contentType: "image/png", img: pitchImg, width: pitchCfg.Width, height: pitchCfg.Height},
			},
		}
		return p
	}

	rect := computePopupRect(120, 30, 2)

	// 1. Halfblock stacked rendering: Original header + red pixels on top, Proposed divider + green pixels below.
	frame, nativeSeq, _ := makePopup(protoHalfblock, true).renderFrame(rect)
	if nativeSeq != "" {
		t.Errorf("halfblock should emit no native sequence, got %d bytes", len(nativeSeq))
	}
	for _, want := range []string{
		"Original · 16×8",
		"Proposed · v2/2 · Tighter padding",
		"\x1b[38;2;210;40;40;48;2;210;40;40m▀",
		"\x1b[38;2;40;190;70;48;2;40;190;70m▀",
		"↑/↓ pitch · o orig · p pitch",
	} {
		if !strings.Contains(frame, want) {
			t.Errorf("halfblock stacked frame missing %q", want)
		}
	}
	if strings.Index(frame, "Original · 16×8") >= strings.Index(frame, "Proposed · v2/2") {
		t.Error("Original header must appear above Proposed divider")
	}
	if strings.Index(frame, "\x1b[38;2;210;40;40;") >= strings.Index(frame, "\x1b[38;2;40;190;70;") {
		t.Error("Original pixels must appear above Proposed pitch pixels")
	}

	// 2. Kitty dual image IDs: 6094 (Original) on top and 6095 (Proposed) below.
	frame, nativeSeq, proto := makePopup(protoKitty, true).renderFrame(rect)
	if proto != protoKitty {
		t.Fatalf("kitty proto = %s, want kitty", proto)
	}
	origMarker := fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,", kittyImageID)
	pitchMarker := fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,", kittyPitchImageID)
	if !strings.Contains(nativeSeq, origMarker) || !strings.Contains(nativeSeq, pitchMarker) {
		t.Fatalf("kitty dual IDs missing in %q", nativeSeq)
	}
	if strings.Index(nativeSeq, origMarker) >= strings.Index(nativeSeq, pitchMarker) {
		t.Error("kitty Original (6094) must be positioned before Proposed (6095)")
	}
	if !strings.Contains(frame, "Proposed · v2/2 · Tighter padding") {
		t.Error("kitty frame missing Proposed divider")
	}

	// 3. iTerm2: two OSC 1337 inline images (Original then Proposed).
	_, nativeSeq, proto = makePopup(protoITerm2, true).renderFrame(rect)
	if proto != protoITerm2 || strings.Count(nativeSeq, "\x1b]1337;File=inline=1;") != 2 {
		t.Errorf("iTerm2 expected 2 inline images (proto=%s), count=%d", proto, strings.Count(nativeSeq, "\x1b]1337;File=inline=1;"))
	}

	// 4. Sixel: two Sixel DCS sequences (Original then Proposed).
	_, nativeSeq, proto = makePopup(protoSixel, true).renderFrame(rect)
	if proto != protoSixel || strings.Count(nativeSeq, "\x1bPq\"1;1;") != 2 {
		t.Errorf("Sixel expected 2 DCS sequences (proto=%s), count=%d", proto, strings.Count(nativeSeq, "\x1bPq\"1;1;"))
	}

	// 5. No pitches -> single-image view preserved cleanly (no Proposed divider, no 6095).
	frame, nativeSeq, _ = makePopup(protoKitty, false).renderFrame(rect)
	if strings.Contains(frame, "Proposed") || strings.Contains(nativeSeq, pitchMarker) || !strings.Contains(nativeSeq, origMarker) {
		t.Errorf("no-pitch view should only render single original image")
	}
}

func TestF7BeforeAfterSteppingAndExternalOpenCLI(t *testing.T) {
	b := newBench(t, func(b *bench, command string, s *websocket.Conn) {
		tell(s, "ready-"+command)
		_ = s.Write(context.Background(), websocket.MessageBinary, []byte(`{"type":"prompt","blocked":"","dialog":false,"notificationsBlocked":false}`))
		for b.inside.read(s, "") {
		}
	})
	b.call.Platform.Env["QITS_IMAGE_PROTOCOL"] = "halfblock"

	orig1 := solidPNG(t, 16, 8, color.RGBA{R: 200, G: 50, B: 40, A: 255})
	pitch1v1 := solidPNG(t, 12, 6, color.RGBA{R: 220, G: 180, B: 30, A: 255})
	pitch1v2 := solidPNG(t, 20, 8, color.RGBA{R: 40, G: 190, B: 90, A: 255})
	orig2 := solidPNG(t, 14, 6, color.RGBA{R: 70, G: 110, B: 230, A: 255})
	ts := time.Date(2026, 12, 31, 19, 30, 0, 0, time.UTC)

	list := []agentImageMeta{
		{
			ID:                 "019c-1.png",
			Filename:           "019c-1.png",
			ContentType:        "image/png",
			Size:               int64(len(orig1)),
			CreatedAt:          ts,
			Width:              16,
			Height:             8,
			HasHTML:            true,
			LatestPitchVersion: 2,
			LatestPitchAt:      ts.Add(2 * time.Minute),
			Pitches: []agentImagePitchMeta{
				{Version: 1, Note: "Warm yellow", HasHTML: true, Width: 12, Height: 6, ImageSize: int64(len(pitch1v1)), CreatedAt: ts.Add(time.Minute)},
				{Version: 2, Note: "Calm green", HasHTML: true, Width: 20, Height: 8, ImageSize: int64(len(pitch1v2)), CreatedAt: ts.Add(2 * time.Minute)},
			},
		},
		{
			ID:          "019c-2.png",
			Filename:    "019c-2.png",
			ContentType: "image/png",
			Size:        int64(len(orig2)),
			CreatedAt:   ts.Add(-time.Minute),
			Width:       14,
			Height:      6,
		},
	}

	b.inside.imagesServe = func(_ string, rest string, rw http.ResponseWriter, _ *http.Request) {
		switch rest {
		case "":
			_ = json.NewEncoder(rw).Encode(map[string]any{"images": list})
		case "019c-1.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(orig1)
		case "019c-1.png/pitches/1/image":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(pitch1v1)
		case "019c-1.png/pitches/2/image":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(pitch1v2)
		case "019c-2.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(orig2)
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}

	openedPaths := make(chan string, 4)
	prevOpener := openExternalImage
	openExternalImage = func(_ platform.Env, path string) { openedPaths <- path }
	t.Cleanup(func() { openExternalImage = prevOpener })

	p := newPersonSized(t, b, 120, 30)
	b.line(map[string]any{"name": "adhoc-pitch", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "agent ready", func() bool { return p.sees("ready-command-agent-adhoc-pitch") && p.shows("F7 image") })

	// Open F7 -> element 1 defaults to latest pitch v2/2 ("Calm green").
	p.types("\x1b[18~")
	eventually(t, "shows original above latest pitch v2/2", func() bool {
		return p.shows("Original · 16×8") && p.shows("Proposed · v2/2 · Calm green") &&
			p.shows(strings.Repeat("▀", 20)) && p.shows("↑/↓ pitch")
	})

	// Step Up -> v1/2 ("Warm yellow").
	p.types("\x1b[A")
	eventually(t, "stepped up to v1/2", func() bool {
		return p.shows("Proposed · v1/2 · Warm yellow") && !p.shows("Calm green")
	})

	// Step ']' -> v2/2 ("Calm green").
	p.types("]")
	eventually(t, "stepped ] to v2/2", func() bool {
		return p.shows("Proposed · v2/2 · Calm green")
	})

	// Step '[' -> v1/2, then Down -> v2/2.
	p.types("[")
	eventually(t, "stepped [ to v1/2", func() bool { return p.shows("Proposed · v1/2 · Warm yellow") })
	p.types("\x1b[B")
	eventually(t, "stepped down to v2/2", func() bool { return p.shows("Proposed · v2/2 · Calm green") })

	// Press 'p' to open active pitch PNG externally -> 0600 file matching pitch1v2.
	p.types("p")
	var pitchTemp string
	select {
	case pitchTemp = <-openedPaths:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for external pitch open")
	}
	info, err := os.Stat(pitchTemp)
	if err != nil || info.Mode().Perm() != 0o600 || filepath.Ext(pitchTemp) != ".png" {
		t.Fatalf("unexpected pitch temp file: %s err=%v", pitchTemp, err)
	}
	if disk, err := os.ReadFile(pitchTemp); err != nil || !bytes.Equal(disk, pitch1v2) {
		t.Errorf("pitch temp contents mismatch: err=%v len=%d", err, len(disk))
	}

	// Press Right -> element 2 (no pitches -> single-image view).
	p.types("\x1b[C")
	eventually(t, "element 2 single image", func() bool {
		return p.shows("F7 image · 2/2 · 14×6") && !p.shows("Proposed")
	})

	// Press Left -> back to element 1, resets to latest v2/2.
	p.types("\x1b[D")
	eventually(t, "element 1 restored at latest v2/2", func() bool {
		return p.shows("Proposed · v2/2 · Calm green")
	})

	// Close with Esc and verify zero PTY leakage and no notifications blocked.
	p.types("\x1b")
	eventually(t, "popup closed", func() bool { return !p.shows("Proposed") && !p.shows("Esc/F7 close") })
	if data := strings.Join(b.inside.data(), ""); data != "" {
		t.Errorf("bytes leaked to harness during pitch popup: %q", data)
	}
	if p.shows("notifications blocked") {
		t.Error("popup keys tripped notifications blocked")
	}

	p.types("\x1d")
	if err := <-done; err != nil {
		t.Errorf("start returned %v", err)
	}
	if _, err := os.Stat(pitchTemp); !os.IsNotExist(err) {
		t.Errorf("pitch temp file %s was not cleaned up on exit", pitchTemp)
	}
}

func TestF7KittyDualIDCleanupOnCycleAndClose(t *testing.T) {
	b := newBench(t, echo)
	b.call.Platform.Env["QITS_IMAGE_PROTOCOL"] = "kitty"
	orig := solidPNG(t, 16, 8, color.RGBA{R: 100, G: 150, B: 200, A: 255})
	v1 := solidPNG(t, 16, 8, color.RGBA{R: 200, G: 100, B: 100, A: 255})
	v2 := solidPNG(t, 16, 8, color.RGBA{R: 100, G: 200, B: 100, A: 255})
	ts := time.Date(2026, 12, 31, 19, 30, 0, 0, time.UTC)

	b.inside.imagesServe = func(_ string, rest string, rw http.ResponseWriter, _ *http.Request) {
		switch rest {
		case "":
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"images": []agentImageMeta{{
					ID: "k-1.png", ContentType: "image/png", Size: int64(len(orig)), Width: 16, Height: 8, CreatedAt: ts,
					LatestPitchVersion: 2,
					Pitches: []agentImagePitchMeta{
						{Version: 1, Note: "v1", HasHTML: true, Width: 16, Height: 8, ImageSize: int64(len(v1)), CreatedAt: ts.Add(time.Minute)},
						{Version: 2, Note: "v2", HasHTML: true, Width: 16, Height: 8, ImageSize: int64(len(v2)), CreatedAt: ts.Add(2 * time.Minute)},
					},
				}},
			})
		case "k-1.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(orig)
		case "k-1.png/pitches/1/image":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(v1)
		case "k-1.png/pitches/2/image":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(v2)
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}

	p := newPersonSized(t, b, 120, 30)
	b.line(map[string]any{"name": "adhoc-kitty-pitch", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "agent ready", func() bool { return p.sees("ready-command-agent-adhoc-kitty-pitch") })

	p.types("\x1b[18~")
	eventually(t, "both kitty IDs 6094 and 6095 transmitted", func() bool {
		return p.sees(fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,", kittyImageID)) &&
			p.sees(fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,", kittyPitchImageID))
	})

	// Step pitch version Up -> must delete both 6094 and 6095 before redrawing v1.
	p.forget()
	p.types("\x1b[A")
	eventually(t, "cycle deletes both kitty IDs and redraws", func() bool {
		return p.sees(kittyDeleteSequence()) &&
			p.sees(fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,", kittyPitchImageID)) &&
			p.shows("Proposed · v1/2 · v1")
	})

	// Close with F7 -> explicit delete for both 6094 and 6095 emitted.
	p.forget()
	p.types("\x1b[18~")
	eventually(t, "close deletes both kitty IDs", func() bool {
		return p.sees(kittyDeleteSequence()) && !p.shows("Proposed")
	})

	p.types("\x1d")
	if err := <-done; err != nil {
		t.Errorf("start returned %v", err)
	}
}

type stubPitchSite struct {
	mu      sync.Mutex
	lists   map[string]int
	items   map[string][]agentImageMeta
	listErr map[string]error
	pitches map[string][]byte
	origs   map[string][]byte
}

func (s *stubPitchSite) harness(context.Context, string) (string, bool, error) { return "", false, nil }
func (s *stubPitchSite) dial(context.Context, string, string) (*websocket.Conn, error) {
	return nil, nil
}
func (s *stubPitchSite) dialAudio(context.Context, string) (*websocket.Conn, error) { return nil, nil }
func (s *stubPitchSite) image(context.Context, string, []byte) (string, error)      { return "", nil }
func (s *stubPitchSite) listImages(_ context.Context, agent string) ([]agentImageMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lists == nil {
		s.lists = map[string]int{}
	}
	s.lists[agent]++
	if err := s.listErr[agent]; err != nil {
		return nil, err
	}
	return append([]agentImageMeta(nil), s.items[agent]...), nil
}
func (s *stubPitchSite) getImage(_ context.Context, agent, imageID string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if raw := s.origs[agent+"/"+imageID]; len(raw) > 0 {
		return raw, "image/png", nil
	}
	return nil, "", errors.New("not found")
}
func (s *stubPitchSite) getPitchImage(_ context.Context, agent, imageID string, version int) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if raw := s.pitches[fmt.Sprintf("%s/%s#%d", agent, imageID, version)]; len(raw) > 0 {
		return raw, "image/png", nil
	}
	return nil, "", errors.New("not found")
}

func TestF7SubtleTopBarPitchNotificationAndF8Pinning(t *testing.T) {
	origPNG := solidPNG(t, 12, 6, color.RGBA{R: 200, G: 50, B: 50, A: 255})
	v1PNG := solidPNG(t, 12, 6, color.RGBA{R: 200, G: 200, B: 50, A: 255})
	v2PNG := solidPNG(t, 12, 6, color.RGBA{R: 50, G: 200, B: 80, A: 255})
	v3PNG := solidPNG(t, 12, 6, color.RGBA{R: 80, G: 120, B: 240, A: 255})

	// 1. Fixed-width zero-layout-shift verification in CLI and --web top bars.
	for _, webMode := range []bool{false, true} {
		hOff := head{name: "adhoc-a", number: 1, loaded: true, heard: true, web: webMode, pitchNew: false}
		linesOff := hOff.render(120, 30)
		var spotOff spot
		for _, s := range hOff.spots {
			if s.menu && s.tile == imageTile {
				spotOff = s
			}
		}

		hOn := head{name: "adhoc-a", number: 1, loaded: true, heard: true, web: webMode, pitchNew: true}
		linesOn := hOn.render(120, 30)
		var spotOn spot
		for _, s := range hOn.spots {
			if s.menu && s.tile == imageTile {
				spotOn = s
			}
		}
		if spotOff != spotOn || spotOff.from == 0 {
			t.Fatalf("web=%v F7 tile shifted horizontally: off=%+v on=%+v", webMode, spotOff, spotOn)
		}
		if !strings.Contains(linesOn[1], "\x1b[48;5;28;38;5;231m F7 image ") {
			t.Errorf("web=%v F7 tile missing calm green highlight: %q", webMode, linesOn[1])
		}
		if strings.Contains(linesOff[1], "\x1b[48;5;28;38;5;231m F7 image ") {
			t.Errorf("web=%v F7 tile highlighted when pitchNew=false: %q", webMode, linesOff[1])
		}
	}

	// 2. Background pitch watcher: silent baseline -> new pitch highlights -> open clears -> live refresh while open -> unsupported stops.
	prevEvery := pitchPollEvery
	pitchPollEvery = 0
	t.Cleanup(func() { pitchPollEvery = prevEvery })

	siteA := &stubPitchSite{
		items: map[string][]agentImageMeta{
			"agent-a": {{
				ID: "019c-1.png", Width: 12, Height: 6, LatestPitchVersion: 1,
				Pitches: []agentImagePitchMeta{{Version: 1, Note: "Old pitch", HasHTML: true}},
			}},
		},
		origs: map[string][]byte{"agent-a/019c-1.png": origPNG},
		pitches: map[string][]byte{
			"agent-a/019c-1.png#1": v1PNG,
			"agent-a/019c-1.png#2": v2PNG,
			"agent-a/019c-1.png#3": v3PNG,
		},
	}
	siteB := &stubPitchSite{
		items: map[string][]agentImageMeta{
			"agent-b": {{ID: "019c-b.png", Width: 12, Height: 6}},
		},
	}

	a := &agent{
		crew:  &crew{at: placed{ID: "agent-a"}, turnSite: siteA, turnAgentID: "agent-a"},
		head:  head{name: "agent-a", number: 1, loaded: true, heard: true},
		input: make(chan []byte, 8),
	}

	runPoll := func() {
		t.Helper()
		a.maybePollPitches(t.Context())
		select {
		case res := <-a.pitchCheck:
			a.onPitchesPolled(t.Context(), res)
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for pitch poll")
		}
	}

	// First poll baselines existing v1 silently (no false highlight).
	runPoll()
	if a.hasUnreadPitch() {
		t.Fatal("old pre-existing pitch falsely triggered green notification on initial baseline")
	}

	// Agent A submits v2 -> next poll lights up F7 notification.
	siteA.mu.Lock()
	siteA.items["agent-a"][0].LatestPitchVersion = 2
	siteA.items["agent-a"][0].Pitches = append(siteA.items["agent-a"][0].Pitches, agentImagePitchMeta{Version: 2, Note: "New v2", HasHTML: true})
	siteA.mu.Unlock()
	runPoll()
	if !a.hasUnreadPitch() {
		t.Fatal("new pitch v2 did not trigger unread pitch notification")
	}

	// Pin F8 voice to agent-a, then switch F3 view to agent-b:
	// discussionTarget() MUST remain agent-a, unread highlight stays active, and polling stays on agent-a!
	a.crew.mu.Lock()
	a.crew.pinned = &pinnedVoice{site: siteA, agentID: "agent-a", label: "agent-a"}
	a.crew.at = placed{ID: "agent-b"}
	a.crew.turnSite = siteB
	a.crew.turnAgentID = "agent-b"
	a.crew.mu.Unlock()

	if !a.hasUnreadPitch() {
		t.Fatal("unread pitch for F8-pinned agent-a disappeared after switching F3 to agent-b")
	}
	runPoll()
	siteB.mu.Lock()
	bPolls := siteB.lists["agent-b"]
	siteB.mu.Unlock()
	if bPolls != 0 {
		t.Fatalf("background pitch poll queried agent-b (%d times) while F8 was pinned to agent-a", bPolls)
	}

	// Pressing F7 while viewing agent-b opens agent-a's popup and clears unread highlight immediately.
	a.triggerImages(t.Context())
	if !a.imageView.open || a.imageView.agentID != "agent-a" || !a.imageView.pinned {
		t.Fatalf("F7 did not follow F8 pinned agent-a: open=%v agent=%q pinned=%v", a.imageView.open, a.imageView.agentID, a.imageView.pinned)
	}
	if a.hasUnreadPitch() {
		t.Fatal("opening F7 did not clear unread pitch highlight")
	}
	// Drain initial list + fetches for open popup.
	select {
	case res := <-a.imageView.listed:
		a.onImagesListed(t.Context(), res)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for F7 list")
	}
	select {
	case res := <-a.imageView.fetched:
		a.onImageFetched(res)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for original fetch")
	}
	select {
	case res := <-a.imageView.pitchFetched:
		a.onPitchImageFetched(res)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for pitch v2 fetch")
	}

	// While F7 is already open on agent-a, v3 arrives -> background poll live-refreshes F7 to v3 and keeps pitchNew false.
	siteA.mu.Lock()
	siteA.items["agent-a"][0].LatestPitchVersion = 3
	siteA.items["agent-a"][0].Pitches = append(siteA.items["agent-a"][0].Pitches, agentImagePitchMeta{Version: 3, Note: "Live v3", HasHTML: true})
	siteA.mu.Unlock()
	runPoll()
	if a.hasUnreadPitch() {
		t.Fatal("live pitch while F7 open should not mark unread")
	}
	pitch, idx, total, ok := a.imageView.activePitch()
	if !ok || pitch.Version != 3 || idx != 2 || total != 3 {
		t.Fatalf("open F7 did not live-refresh to v3: ok=%v pitch=%+v idx=%d total=%d", ok, pitch, idx, total)
	}
	select {
	case res := <-a.imageView.pitchFetched:
		a.onPitchImageFetched(res)
		if res.version != 3 {
			t.Errorf("expected live pitch fetch v3, got v%d", res.version)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for live v3 fetch")
	}

	// Unpin F8 -> discussionTarget returns to agent-b; polling now targets agent-b.
	a.closeImagePopup()
	a.crew.mu.Lock()
	a.crew.pinned = nil
	a.crew.mu.Unlock()
	runPoll()
	siteB.mu.Lock()
	bPolls = siteB.lists["agent-b"]
	siteB.mu.Unlock()
	if bPolls != 1 {
		t.Fatalf("after unpinning F8, expected 1 poll of agent-b, got %d", bPolls)
	}

	// ErrImagesUnsupported disables further background polling for that agent.
	siteB.mu.Lock()
	siteB.listErr = map[string]error{"agent-b": errImagesUnsupported}
	siteB.mu.Unlock()
	runPoll()
	a.maybePollPitches(t.Context())
	if a.pitchPollInFlight {
		t.Fatal("expected unsupported agent to skip further polling")
	}

	// --web mode: opening F7 emits OSC and clears unread pitch highlight.
	var oscBuf bytes.Buffer
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&oscBuf, pr)
	}()
	webAgent := &agent{
		web:         true,
		out:         pw,
		crew:        &crew{at: placed{ID: "web-1"}, turnAgentID: "web-1"},
		head:        head{name: "web-1", number: 1, loaded: true, heard: true, web: true},
		pitchUnread: map[string]bool{"web-1": true},
		pitchLatest: map[string]map[string]int{"web-1": {"img-1.png": 2}},
	}
	if !webAgent.hasUnreadPitch() {
		t.Fatal("expected webAgent unread pitch true before F7")
	}
	webAgent.triggerImages(t.Context())
	_ = pw.Close()
	wg.Wait()
	_ = pr.Close()
	if webAgent.hasUnreadPitch() || webAgent.head.pitchNew {
		t.Fatal("opening F7 in --web mode did not clear unread pitch highlight")
	}
	if !strings.Contains(oscBuf.String(), "\x1b]5113;images;web-1\x1b\\") {
		t.Errorf("web mode F7 did not emit OSC 5113: %q", oscBuf.String())
	}
}

func TestF7PitchNotificationEndToEndCLI(t *testing.T) {
	prevEvery := pitchPollEvery
	pitchPollEvery = 50 * time.Millisecond
	t.Cleanup(func() { pitchPollEvery = prevEvery })

	b := newBench(t, echo)
	b.call.Platform.Env["QITS_IMAGE_PROTOCOL"] = "halfblock"
	orig := solidPNG(t, 12, 6, color.RGBA{R: 180, G: 60, B: 60, A: 255})
	v1 := solidPNG(t, 12, 6, color.RGBA{R: 60, G: 180, B: 60, A: 255})
	ts := time.Date(2026, 12, 31, 19, 30, 0, 0, time.UTC)

	var (
		mu         sync.Mutex
		pollCount  atomic.Int32
		hasPitchV1 bool
	)
	b.inside.imagesServe = func(_ string, rest string, rw http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch rest {
		case "":
			pollCount.Add(1)
			entry := agentImageMeta{
				ID: "019c-1.png", ContentType: "image/png", Size: int64(len(orig)), Width: 12, Height: 6, CreatedAt: ts,
			}
			if hasPitchV1 {
				entry.LatestPitchVersion = 1
				entry.Pitches = []agentImagePitchMeta{{Version: 1, Note: "Fresh pitch", HasHTML: true, Width: 12, Height: 6, ImageSize: int64(len(v1)), CreatedAt: ts.Add(time.Minute)}}
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{"images": []agentImageMeta{entry}})
		case "019c-1.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(orig)
		case "019c-1.png/pitches/1/image":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(v1)
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}

	p := newPersonSized(t, b, 120, 30)
	b.line(map[string]any{"name": "adhoc-notify", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "initial baseline poll completes", func() bool {
		return p.sees("ready-command-agent-adhoc-notify") && pollCount.Load() >= 1
	})

	// No green highlight before a new pitch arrives.
	if p.sees("\x1b[48;5;28;38;5;231m F7 image ") {
		t.Fatal("F7 image highlighted green before any pitch arrived")
	}

	// Now a new pitch lands -> background tick lights up F7 image in green!
	p.forget()
	mu.Lock()
	hasPitchV1 = true
	mu.Unlock()
	eventually(t, "F7 image turns green on new pitch", func() bool {
		return p.sees("\x1b[48;5;28;38;5;231m F7 image ")
	})

	// Opening F7 renders Original above Proposed and clears the green highlight.
	p.types("\x1b[18~")
	eventually(t, "F7 opens with Original above Fresh pitch", func() bool {
		return p.shows("Original · 12×6") && p.shows("Proposed · v1/1 · Fresh pitch")
	})
	p.forget()
	p.types("\x1b")
	eventually(t, "F7 closes without green highlight", func() bool {
		return !p.shows("Proposed") && p.sees("\x1b[48;5;239;38;5;252m F7 image ")
	})

	p.types("\x1d")
	if err := <-done; err != nil {
		t.Errorf("start returned %v", err)
	}
}
