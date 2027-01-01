package adhoc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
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

func solidPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gradientImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(1, w-1)),
				G: uint8((y * 255) / max(1, h-1)),
				B: uint8(((x + y) * 127) / max(1, w+h-2)),
				A: 255,
			})
		}
	}
	return img
}

func TestDetectImageProtocol(t *testing.T) {
	cases := []struct {
		name string
		env  platform.Env
		want imageProtocol
	}{
		{"plain fallback", platform.Env{"TERM": "xterm-256color"}, protoHalfblock},
		{"kitty window id", platform.Env{"KITTY_WINDOW_ID": "1"}, protoKitty},
		{"xterm-kitty term", platform.Env{"TERM": "xterm-kitty"}, protoKitty},
		{"ghostty", platform.Env{"TERM_PROGRAM": "ghostty"}, protoKitty},
		{"wezterm", platform.Env{"TERM_PROGRAM": "WezTerm"}, protoKitty},
		{"iterm2 term program", platform.Env{"TERM_PROGRAM": "iTerm.app"}, protoITerm2},
		{"iterm2 lc terminal", platform.Env{"LC_TERMINAL": "iTerm2"}, protoITerm2},
		{"windows terminal sixel", platform.Env{"WT_SESSION": "guid-123"}, protoSixel},
		{"mintty sixel", platform.Env{"TERM_PROGRAM": "mintty"}, protoSixel},
		{"foot sixel", platform.Env{"TERM": "foot"}, protoSixel},
		{"mlterm sixel", platform.Env{"TERM": "mlterm"}, protoSixel},
		{"sixel term", platform.Env{"TERM": "xterm-sixel"}, protoSixel},
		{"tmux defaults to halfblock", platform.Env{"TMUX": "/tmp/tmux-1000/default,1,0", "KITTY_WINDOW_ID": "1"}, protoHalfblock},
		{"override beats tmux", platform.Env{"TMUX": "/tmp/tmux", "QITS_IMAGE_PROTOCOL": "kitty"}, protoKitty},
		{"override iterm2", platform.Env{"KITTY_WINDOW_ID": "1", "QITS_IMAGE_PROTOCOL": "iterm2"}, protoITerm2},
		{"override sixel", platform.Env{"KITTY_WINDOW_ID": "1", "QITS_IMAGE_PROTOCOL": "sixel"}, protoSixel},
		{"override halfblock", platform.Env{"KITTY_WINDOW_ID": "1", "QITS_IMAGE_PROTOCOL": "halfblock"}, protoHalfblock},
		{"override auto", platform.Env{"KITTY_WINDOW_ID": "1", "QITS_IMAGE_PROTOCOL": "auto"}, protoKitty},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectImageProtocol(tc.env); got != tc.want {
				t.Errorf("detectImageProtocol(%v) = %s, want %s", tc.env, got, tc.want)
			}
		})
	}
}

func TestImageEncodersAndFallback(t *testing.T) {
	pngBytes := solidPNG(t, 12, 8, color.RGBA{R: 220, G: 40, B: 60, A: 255})
	jpgBytes := picture(t, jpegOf)

	img, cfg, err := decodeImageBytes(pngBytes)
	if err != nil || cfg.Width != 12 || cfg.Height != 8 {
		t.Fatalf("decodeImageBytes png = %v, %+v", err, cfg)
	}
	jpgImg, jpgCfg, err := decodeImageBytes(jpgBytes)
	if err != nil || jpgCfg.Width != 3 || jpgCfg.Height != 2 {
		t.Fatalf("decodeImageBytes jpg = %v, %+v", err, jpgCfg)
	}

	// Half-block 24-bit truecolor rendering with ▀.
	lines, usedCols, usedRows := renderHalfblock(img, 40, 20)
	if usedCols != 12 || usedRows != 4 || len(lines) != 4 {
		t.Fatalf("renderHalfblock dims = %dx%d (%d lines)", usedCols, usedRows, len(lines))
	}
	if !strings.Contains(lines[0], "\x1b[38;2;220;40;60;48;2;220;40;60m▀") {
		t.Errorf("unexpected halfblock output: %q", lines[0])
	}

	// Alpha compositing over #1c1c1c backdrop.
	transparentPNG := solidPNG(t, 2, 2, color.RGBA{R: 0, G: 0, B: 0, A: 0})
	tImg, _, err := decodeImageBytes(transparentPNG)
	if err != nil {
		t.Fatal(err)
	}
	tLines, _, _ := renderHalfblock(tImg, 10, 10)
	if !strings.Contains(tLines[0], "\x1b[38;2;28;28;28;48;2;28;28;28m▀") {
		t.Errorf("transparent pixel not composited over #1c1c1c: %q", tLines[0])
	}

	// Kitty graphics protocol (PNG passthrough + JPEG re-encode + chunking).
	kittySeq, err := encodeKitty(pngBytes, "image/png", img, 12, 4)
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix := fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,c=12,r=4,q=2,m=0;%s\x1b\\", kittyImageID, base64.StdEncoding.EncodeToString(pngBytes))
	if kittySeq != wantPrefix {
		t.Errorf("kitty single-chunk mismatch:\ngot:  %q\nwant: %q", kittySeq, wantPrefix)
	}
	kittyFromJPG, err := encodeKitty(jpgBytes, "image/jpeg", jpgImg, 6, 2)
	if err != nil || !strings.HasPrefix(kittyFromJPG, fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,c=6,r=2,q=2,", kittyImageID)) {
		t.Errorf("kitty from jpeg: %v, %q", err, kittyFromJPG)
	}
	// Multi-chunk Kitty payload (>4096 base64 bytes).
	noisyImg := image.NewRGBA(image.Rect(0, 0, 180, 120))
	seed := uint32(1)
	for y := range 120 {
		for x := range 180 {
			seed = seed*1664525 + 1013904223
			noisyImg.SetRGBA(x, y, color.RGBA{R: uint8(seed >> 24), G: uint8(seed >> 16), B: uint8(seed >> 8), A: 255})
		}
	}
	var bigBuf bytes.Buffer
	if err := png.Encode(&bigBuf, noisyImg); err != nil {
		t.Fatal(err)
	}
	multiKitty, err := encodeKitty(bigBuf.Bytes(), "image/png", noisyImg, 40, 15)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(multiKitty, ",m=1;") || !strings.Contains(multiKitty, "\x1b_Gm=0,q=2;") {
		t.Errorf("expected multi-chunk kitty APC: len=%d", len(multiKitty))
	}
	if del := kittyDeleteSequence(); del != fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", kittyImageID, kittyPitchImageID) {
		t.Errorf("kittyDeleteSequence = %q", del)
	}
	kittyPitch, err := encodeKittyWithID(kittyPitchImageID, pngBytes, "image/png", img, 12, 4)
	if err != nil || !strings.HasPrefix(kittyPitch, fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,c=12,r=4,q=2,m=0;", kittyPitchImageID)) {
		t.Errorf("encodeKittyWithID pitch mismatch: %v %q", err, kittyPitch)
	}

	// iTerm2 OSC 1337.
	iterm := encodeITerm2(pngBytes, 12, 4)
	wantITerm := fmt.Sprintf("\x1b]1337;File=inline=1;width=%d;height=%d;preserveAspectRatio=1:%s\x07", 12, 4, base64.StdEncoding.EncodeToString(pngBytes))
	if iterm != wantITerm {
		t.Errorf("encodeITerm2 mismatch: %q", iterm)
	}

	// Sixel exact palette (<=256 colors) and quantized (>256 colors) + RLE.
	sixelExact := encodeSixel(img, 20, 10)
	if !strings.HasPrefix(sixelExact, "\x1bPq\"1;1;12;8") || !strings.HasSuffix(sixelExact, "\x1b\\") || !strings.Contains(sixelExact, "!12") {
		t.Errorf("unexpected exact sixel: %q", sixelExact)
	}
	bigImg := gradientImage(180, 120)
	sixelQuant := encodeSixel(bigImg, 40, 20)
	if !strings.HasPrefix(sixelQuant, "\x1bPq\"1;1;180;120") || !strings.HasSuffix(sixelQuant, "\x1b\\") || !strings.Contains(sixelQuant, "#0;2;") {
		t.Errorf("unexpected quantized sixel prefix/suffix: len=%d", len(sixelQuant))
	}

	// Decompression bomb guard (valid IHDR declaring 100000x100000 PNG).
	bomb := bytes.Clone(pngBytes)
	// PNG IHDR: bytes 12..15="IHDR", 16..19=width, 20..23=height, 29..32=CRC32(12..28).
	binary.BigEndian.PutUint32(bomb[16:20], 100000)
	binary.BigEndian.PutUint32(bomb[20:24], 100000)
	binary.BigEndian.PutUint32(bomb[29:33], crc32.ChecksumIEEE(bomb[12:29]))
	if _, _, err := decodeImageBytes(bomb); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("expected decompression bomb rejection, got %v", err)
	}
}

func TestSiteListAndGetImagesLocalAndAway(t *testing.T) {
	b := newBench(t, echo)
	pngBytes := solidPNG(t, 10, 6, color.RGBA{R: 10, G: 200, B: 100, A: 255})
	jpgBytes := picture(t, jpegOf)
	ts := time.Date(2026, 12, 31, 19, 15, 0, 0, time.UTC)

	// Start a local workspace container so *workspace.address() resolves.
	w := b.workspace(t, "ws-7", "lease-1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}

	// Default inside fake has no imagesServe -> returns 404 -> errImagesUnsupported.
	if _, err := w.listImages(t.Context(), "agent-1"); !errors.Is(err, errImagesUnsupported) {
		t.Fatalf("old daemon listImages = %v, want errImagesUnsupported", err)
	}
	if _, _, err := w.getImage(t.Context(), "agent-1", "a.png"); !errors.Is(err, errImagesUnsupported) {
		t.Fatalf("old daemon getImage = %v, want errImagesUnsupported", err)
	}

	// Serve real list + images from local daemon.
	var localStatus int
	var localBody string
	b.inside.imagesServe = func(agent, imageID string, rw http.ResponseWriter, r *http.Request) {
		if agent != "agent-1" || r.Method != http.MethodGet {
			t.Errorf("unexpected local request: %s %s %s", r.Method, agent, imageID)
		}
		if localStatus != 0 {
			rw.WriteHeader(localStatus)
			_, _ = io.WriteString(rw, localBody)
			return
		}
		if imageID == "" {
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"images": []agentImageMeta{
					{ID: "019c-new.png", Filename: "019c-new.png", ContentType: "image/png", Size: int64(len(pngBytes)), CreatedAt: ts, Width: 10, Height: 6, Path: "/var/tmp/qits-agent-images/agent-1/019c-new.png"},
					{ID: "019c-old.jpg", Filename: "019c-old.jpg", ContentType: "image/jpeg", Size: int64(len(jpgBytes)), CreatedAt: ts.Add(-time.Minute), Width: 3, Height: 2, Path: "/var/tmp/qits-agent-images/agent-1/019c-old.jpg"},
				},
			})
			return
		}
		switch imageID {
		case "019c-new.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(pngBytes)
		case "019c-old.jpg":
			rw.Header().Set("Content-Type", "image/jpeg")
			_, _ = rw.Write(jpgBytes)
		default:
			rw.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(rw, `{"message":"No such image"}`)
		}
	}

	items, err := w.listImages(t.Context(), "agent-1")
	if err != nil || len(items) != 2 || items[0].ID != "019c-new.png" || items[0].Width != 10 {
		t.Fatalf("local listImages = %+v, %v", items, err)
	}
	raw, kind, err := w.getImage(t.Context(), "agent-1", "019c-new.png")
	if err != nil || kind != "image/png" || !bytes.Equal(raw, pngBytes) {
		t.Fatalf("local getImage png = %d bytes, %q, %v", len(raw), kind, err)
	}
	raw, kind, err = w.getImage(t.Context(), "agent-1", "019c-old.jpg")
	if err != nil || kind != "image/jpeg" || !bytes.Equal(raw, jpgBytes) {
		t.Fatalf("local getImage jpg = %d bytes, %q, %v", len(raw), kind, err)
	}
	if _, _, err := w.getImage(t.Context(), "agent-1", "gone.png"); err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Errorf("local evicted image err = %v", err)
	}
	localStatus, localBody = http.StatusMethodNotAllowed, `{"message":"Method not allowed"}`
	if _, err := w.listImages(t.Context(), "agent-1"); !errors.Is(err, errImagesUnsupported) {
		t.Errorf("local 405 listImages = %v", err)
	}

	// Remote (away) proxy calls + fallback on 404/405.
	far := away{b.call.Platform}
	var awayStatus int
	var awayBody string
	b.cloud.proxied = func(sub string, rw http.ResponseWriter, r *http.Request) {
		if awayStatus != 0 {
			rw.WriteHeader(awayStatus)
			_, _ = io.WriteString(rw, awayBody)
			return
		}
		switch sub {
		case "far-1/images":
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"images": []agentImageMeta{{ID: "img-1.png", ContentType: "image/png", Size: int64(len(pngBytes)), Width: 10, Height: 6}},
			})
		case "far-1/images/img-1.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(pngBytes)
		default:
			rw.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(rw, `{"message":"No such image"}`)
		}
	}

	items, err = far.listImages(t.Context(), "far-1")
	if err != nil || len(items) != 1 || items[0].ID != "img-1.png" {
		t.Fatalf("away listImages = %+v, %v", items, err)
	}
	raw, kind, err = far.getImage(t.Context(), "far-1", "img-1.png")
	if err != nil || kind != "image/png" || !bytes.Equal(raw, pngBytes) {
		t.Fatalf("away getImage = %d, %q, %v", len(raw), kind, err)
	}
	if _, _, err := far.getImage(t.Context(), "far-1", "evicted.png"); err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Errorf("away evicted image err = %v", err)
	}
	for _, tc := range []struct {
		status int
		body   string
	}{
		{http.StatusMethodNotAllowed, `{"message":"Method not allowed"}`},
		{http.StatusNotFound, `{"message":"No such endpoint"}`},
		{http.StatusNotFound, `{"message":"No such agent route"}`},
	} {
		awayStatus, awayBody = tc.status, tc.body
		if _, err := far.listImages(t.Context(), "far-1"); !errors.Is(err, errImagesUnsupported) {
			t.Errorf("away %d %s listImages = %v, want errImagesUnsupported", tc.status, tc.body, err)
		}
		if _, _, err := far.getImage(t.Context(), "far-1", "img-1.png"); !errors.Is(err, errImagesUnsupported) {
			t.Errorf("away %d %s getImage = %v, want errImagesUnsupported", tc.status, tc.body, err)
		}
	}
}

func TestF7TileClickHitTestingAndOutsideClose(t *testing.T) {
	a := &agent{
		crew:  &crew{at: placed{ID: "agent-1"}},
		head:  head{name: "adhoc-a", number: 1, loaded: true, heard: true},
		input: make(chan []byte, 8),
	}
	lines := a.head.render(120, 30)
	findImageTile := func() spot {
		t.Helper()
		for _, s := range a.head.spots {
			if s.menu && s.tile == imageTile {
				return s
			}
		}
		t.Fatalf("F7 image spot not found in %+v", a.head.spots)
		return spot{}
	}
	f7 := findImageTile()

	// Clicking F7 image opens the popup and highlights F7 image in blue.
	a.mouse(t.Context(), mouse{button: 0, column: f7.from, row: f7.row})
	if !a.imageView.open || !a.head.imageOpen {
		t.Fatalf("click on F7 tile did not open popup: open=%v head=%v", a.imageView.open, a.head.imageOpen)
	}
	rendered := a.head.render(120, 30)
	if !strings.Contains(rendered[1], "\x1b[48;5;111;38;5;234m F7 image ") {
		t.Errorf("F7 image tile not highlighted when open: %q", rendered[1])
	}

	// Set popup rect and verify clicking inside keeps it open, clicking outside closes it.
	a.imageView.rect = computePopupRect(120, 30, len(lines))
	a.press(t.Context(), []token{{mouse: &mouse{button: 0, column: a.imageView.rect.left + 2, row: a.imageView.rect.top + 2}}})
	if !a.imageView.open {
		t.Error("click inside popup closed it")
	}
	a.press(t.Context(), []token{{mouse: &mouse{button: 0, column: 1, row: a.imageView.rect.top}}})
	if a.imageView.open || a.head.imageOpen {
		t.Error("click outside popup did not close it")
	}

	// Re-open via click, then close via clicking F7 tile again.
	a.mouse(t.Context(), mouse{button: 0, column: f7.from, row: f7.row})
	if !a.imageView.open {
		t.Fatal("failed to re-open popup")
	}
	a.press(t.Context(), []token{{mouse: &mouse{button: 0, column: f7.from, row: f7.row}}})
	if a.imageView.open {
		t.Error("clicking F7 image tile while open did not close popup")
	}

	// Without a crew, clicking imageTile is a no-op and does not toggle head.open.
	noCrew := &agent{head: head{name: "adhoc-a", number: 1, loaded: true, heard: true}, input: make(chan []byte, 4)}
	noCrew.head.render(120, 30)
	for _, s := range noCrew.head.spots {
		if s.menu && s.tile == imageTile {
			noCrew.mouse(t.Context(), mouse{button: 0, column: s.from, row: s.row})
		}
	}
	if noCrew.head.open != noTile || noCrew.imageView.open {
		t.Errorf("click without crew should be no-op: open=%d image=%v", noCrew.head.open, noCrew.imageView.open)
	}
	if len(a.input) != 0 {
		t.Errorf("mouse clicks leaked %d bytes to harness", len(a.input))
	}
}

func TestF7ImagePopupEndToEndCLI(t *testing.T) {
	b := newBench(t, func(b *bench, command string, s *websocket.Conn) {
		tell(s, "ready-"+command)
		_ = s.Write(context.Background(), websocket.MessageBinary, []byte(`{"type":"prompt","blocked":"","dialog":false,"notificationsBlocked":false}`))
		for b.inside.read(s, "") {
		}
	})
	// Force halfblock so the PTY emulator sees full frame + ▀ pixels deterministically.
	b.call.Platform.Env["QITS_IMAGE_PROTOCOL"] = "halfblock"

	img1 := solidPNG(t, 16, 8, color.RGBA{R: 200, G: 50, B: 40, A: 255})
	img2 := solidPNG(t, 20, 10, color.RGBA{R: 40, G: 180, B: 90, A: 255})
	img3 := solidPNG(t, 24, 12, color.RGBA{R: 60, G: 100, B: 230, A: 255})
	ts := time.Date(2026, 12, 31, 19, 30, 45, 0, time.UTC)

	var (
		mu        sync.Mutex
		listCalls int
		getCalls  = map[string]int{}
		list      = []agentImageMeta{
			{ID: "019c-1.png", Filename: "019c-1.png", ContentType: "image/png", Size: int64(len(img1)), CreatedAt: ts, Width: 16, Height: 8},
			{ID: "019c-2.png", Filename: "019c-2.png", ContentType: "image/png", Size: int64(len(img2)), CreatedAt: ts.Add(-time.Minute), Width: 20, Height: 10},
		}
	)
	b.inside.imagesServe = func(agent, imageID string, rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if imageID == "" {
			listCalls++
			_ = json.NewEncoder(rw).Encode(map[string]any{"images": list})
			return
		}
		getCalls[imageID]++
		switch imageID {
		case "019c-1.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(img1)
		case "019c-2.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(img2)
		case "019c-3.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(img3)
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}

	// Stub external image opener to capture the temp file path.
	openedPaths := make(chan string, 4)
	prevOpener := openExternalImage
	openExternalImage = func(_ platform.Env, path string) { openedPaths <- path }
	t.Cleanup(func() { openExternalImage = prevOpener })

	p := newPersonSized(t, b, 120, 30)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "agent ready with F7 tile", func() bool {
		return p.sees("ready-command-agent-adhoc-one") && p.shows("F7 image")
	})

	// Open F6 box first to confirm F7 does not disturb it.
	p.types("\x1b[17~")
	eventually(t, "F6 box open", func() bool { return p.shows("F6 message") && p.shows("Enter sends") })
	p.types("keep-me")
	eventually(t, "draft text in F6", func() bool { return p.shows("keep-me") })

	// Press F7 to open image popup.
	p.types("\x1b[18~")
	eventually(t, "popup renders newest image", func() bool {
		return p.shows("F7 image · 1/2 · 16×8") && p.shows("Esc/F7 close") && p.shows(strings.Repeat("▀", 16))
	})

	// Type stray keys while popup is open: zero bytes may reach harness PTY, no notifications blocked.
	p.types("xyz-abc\r\x03")
	time.Sleep(40 * time.Millisecond)
	if data := strings.Join(b.inside.data(), ""); data != "" {
		t.Fatalf("stray keys leaked to harness while popup open: %q", data)
	}
	if p.shows("notifications blocked") {
		t.Fatal("popup keys tripped notifications blocked")
	}

	// Cycle Right (older -> 2/2), then Left (newer -> 1/2, served from cache).
	p.types("\x1b[C")
	eventually(t, "cycled to 2/2", func() bool {
		return p.shows("F7 image · 2/2 · 20×10") && p.shows(strings.Repeat("▀", 20))
	})
	p.types("\x1b[D")
	eventually(t, "cycled back to 1/2", func() bool {
		return p.shows("F7 image · 1/2 · 16×8") && p.shows(strings.Repeat("▀", 16)) && !p.shows(strings.Repeat("▀", 20))
	})
	mu.Lock()
	if getCalls["019c-1.png"] != 1 {
		t.Errorf("expected cached 019c-1.png (1 fetch), got %d", getCalls["019c-1.png"])
	}
	// Add a newer image and press 'r' to refresh.
	list = append([]agentImageMeta{{ID: "019c-3.png", Filename: "019c-3.png", ContentType: "image/png", Size: int64(len(img3)), CreatedAt: ts.Add(time.Minute), Width: 24, Height: 12}}, list...)
	mu.Unlock()

	p.types("r")
	eventually(t, "refreshed to 1/3", func() bool {
		return p.shows("F7 image · 1/3 · 24×12") && p.shows(strings.Repeat("▀", 24))
	})

	// Press 'o' to open externally: creates 0600 temp file with exact PNG bytes.
	p.types("o")
	var tempPath string
	select {
	case tempPath = <-openedPaths:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for external image open")
	}
	info, err := os.Stat(tempPath)
	if err != nil {
		t.Fatalf("temp file missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("temp file mode = %o, want 0600", perm)
	}
	if filepath.Ext(tempPath) != ".png" {
		t.Errorf("temp file ext = %q, want .png", filepath.Ext(tempPath))
	}
	diskBytes, err := os.ReadFile(tempPath)
	if err != nil || !bytes.Equal(diskBytes, img3) {
		t.Errorf("temp file contents mismatch: %d bytes, err=%v", len(diskBytes), err)
	}

	// Send background harness output while popup is open.
	b.inside.mu.Lock()
	if len(b.inside.open) > 0 {
		tell(b.inside.open[0], "\r\nbackground-line-while-popup-open\r\n")
	}
	b.inside.mu.Unlock()
	time.Sleep(40 * time.Millisecond)

	// Press Esc to close popup: live harness output and untouched F6 compose box immediately reappear.
	p.types("\x1b")
	eventually(t, "popup closed and live harness + F6 restored", func() bool {
		return !p.shows("Esc/F7 close") && p.shows("background-line-while-popup-open") && p.shows("keep-me")
	})

	// Zero bytes leaked to harness during the entire popup session.
	if data := strings.Join(b.inside.data(), ""); data != "" {
		t.Errorf("harness received bytes during popup session: %q", data)
	}

	// Detach cleanly and verify temp file is cleaned up on exit.
	p.types("\x1d")
	if err := <-done; err != nil {
		t.Errorf("start returned %v", err)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Errorf("temp file %s was not cleaned up on exit (err=%v)", tempPath, err)
	}
}

func TestF7ImagePopupKittyGraphicsAndCleanup(t *testing.T) {
	b := newBench(t, echo)
	b.call.Platform.Env["QITS_IMAGE_PROTOCOL"] = "kitty"
	img1 := solidPNG(t, 16, 8, color.RGBA{R: 100, G: 150, B: 200, A: 255})
	b.inside.imagesServe = func(_ string, imageID string, rw http.ResponseWriter, _ *http.Request) {
		if imageID == "" {
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"images": []agentImageMeta{{ID: "k-1.png", ContentType: "image/png", Size: int64(len(img1)), Width: 16, Height: 8}},
			})
			return
		}
		rw.Header().Set("Content-Type", "image/png")
		_, _ = rw.Write(img1)
	}

	p := newPersonSized(t, b, 120, 30)
	b.line(map[string]any{"name": "adhoc-kitty", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "agent ready", func() bool { return p.sees("ready-command-agent-adhoc-kitty") })

	p.types("\x1b[18~")
	eventually(t, "kitty APC transmitted", func() bool {
		return p.sees(fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,", kittyImageID))
	})

	// Close with F7: explicit Kitty delete sequence must be emitted.
	p.types("\x1b[18~")
	eventually(t, "kitty delete emitted", func() bool {
		return p.sees(kittyDeleteSequence()) && !p.shows("Esc/F7 close")
	})

	p.types("\x1d")
	if err := <-done; err != nil {
		t.Errorf("start returned %v", err)
	}
}

func TestF7ImagePopupOldDaemonFallback(t *testing.T) {
	b := newBench(t, echo)
	// b.inside.imagesServe is nil -> simulates old daemon returning 404.
	p := newPersonSized(t, b, 120, 30)
	b.line(map[string]any{"name": "adhoc-old", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "agent ready", func() bool { return p.sees("ready-command-agent-adhoc-old") })

	p.types("\x1b[18~")
	eventually(t, "old daemon message shown", func() bool {
		return p.shows("too old to preview images") && p.shows("update via F12")
	})
	p.types("\x1b[18~")
	eventually(t, "popup closed", func() bool { return !p.shows("too old to preview images") })

	p.types("\x1d")
	if err := <-done; err != nil {
		t.Errorf("start returned %v", err)
	}
}

func TestWebModeF7EmitsOSC5113Images(t *testing.T) {
	b := newBench(t, echo)
	f := newFleet(b)

	var imageHTTP atomic.Int32
	prevProxied := b.cloud.proxied
	b.cloud.proxied = func(sub string, rw http.ResponseWriter, r *http.Request) {
		if strings.Contains(sub, "/images") {
			imageHTTP.Add(1)
			rw.WriteHeader(http.StatusInternalServerError)
			return
		}
		prevProxied(sub, rw, r)
	}

	ctx, cancel := context.WithCancel(t.Context())
	p := newPersonSized(t, b, 120, 30)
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

	eventually(t, "far-1 ready with F7 tile", func() bool { return p.sees("ready-far-1") && p.shows("F7 image") })

	// Open F1 dropdown, then press F7: closes dropdown, emits OSC 5113;images;far-1, does not open CLI popup.
	p.types("\x1bOP")
	eventually(t, "F1 open", func() bool { return p.shows("IMPLEMENTING") })
	p.types("\x1b[18~")
	eventually(t, "OSC 5113 images emitted", func() bool {
		return p.sees("\x1b]5113;images;far-1\x1b\\") && !p.shows("IMPLEMENTING")
	})
	if p.shows("Esc/F7 close") {
		t.Error("CLI popup opened in --web mode")
	}

	// Clicking the F7 image tile in --web mode also emits OSC 5113;images;far-1.
	p.forget()
	p.mu.Lock()
	var tileCol int
	for x := range 120 {
		var sb strings.Builder
		for k := x; k < min(120, x+8); k++ {
			if c := p.now.CellAt(k, 1); c != nil {
				sb.WriteString(c.Content)
			}
		}
		if sb.String() == "F7 image" {
			tileCol = x + 1 // 1-indexed
			break
		}
	}
	p.mu.Unlock()
	if tileCol == 0 {
		t.Fatal("could not locate F7 image tile on row 2")
	}
	p.types(fmt.Sprintf("\x1b[<0;%d;2M\x1b[<0;%d;2m", tileCol, tileCol))
	eventually(t, "OSC 5113 images emitted on click", func() bool {
		return p.sees("\x1b]5113;images;far-1\x1b\\")
	})

	if imageHTTP.Load() != 0 {
		t.Errorf("--web mode made %d direct image HTTP calls", imageHTTP.Load())
	}
	if strings.Contains(f.got("far-1"), "\x1b[18~") {
		t.Errorf("F7 leaked to harness in --web mode: %q", f.got("far-1"))
	}
	if err := finish(); err != nil {
		t.Errorf("openAgents returned %v", err)
	}
}
