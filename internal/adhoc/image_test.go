package adhoc

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/bmp"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// picture is a small image, in the format of encode.
func picture(t *testing.T, encode func(w io.Writer, m image.Image) error) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range 6 {
		m.Set(i%3, i/3, color.RGBA{uint8(40 * i), 200, uint8(i), 255})
	}
	var out bytes.Buffer
	if err := encode(&out, m); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func jpegOf(w io.Writer, m image.Image) error { return jpeg.Encode(w, m, nil) }

// fromWSL is a bitmap as WSL writes it: top row last, with masks.
func fromWSL(t *testing.T) []byte {
	raw := picture(t, bmp.Encode)
	m, err := bmp.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 66)
	copy(head, "BM")
	for at, v := range map[int]uint32{2: 66 + 24, 10: 66, 14: 40, 18: 3, 22: 2, 30: 3, 34: 24, 54: 0xff0000, 58: 0xff00, 62: 0xff} {
		binary.LittleEndian.PutUint32(head[at:], v)
	}
	binary.LittleEndian.PutUint16(head[26:], 1)
	binary.LittleEndian.PutUint16(head[28:], 32)
	for y := 1; y >= 0; y-- {
		for x := range 3 {
			r, g, b, _ := m.At(x, y).RGBA()
			head = append(head, byte(b>>8), byte(g>>8), byte(r>>8), 255)
		}
	}
	return head
}

// tool writes a program that answers so.
func tool(t *testing.T, env platform.Env, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(env["PATH"], name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// clips puts it into the clipboard, as wl-paste gives it out.
func clips(t *testing.T, env platform.Env, kind string, content []byte) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "clip")
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if env["WAYLAND_DISPLAY"] == "" { // later the program may read it
		env["WAYLAND_DISPLAY"] = "wayland-0"
	}
	tool(t, env, "wl-paste", `case "$*" in --list-types) echo text/x; echo `+kind+`;; "--no-newline --type `+kind+`") exec /bin/cat `+file+`;; *) exit 1;; esac`)
}

func TestTheImageInTheClipboard(t *testing.T) {
	whole := picture(t, png.Encode)
	same := func(name string, env platform.Env, want []byte) {
		t.Helper()
		got, err := clipboardImage(t.Context(), env)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %d bytes, %v", name, len(got), err)
		}
	}
	env := func() platform.Env { return platform.Env{"PATH": t.TempDir(), "HOME": t.TempDir()} }

	e := env()
	clips(t, e, "image/png", whole)
	same("png", e, whole)
	photo := picture(t, jpegOf)
	clips(t, e, "image/jpeg", photo)
	same("jpeg", e, photo)

	clips(t, e, "image/bmp", fromWSL(t))
	got, err := clipboardImage(t.Context(), e)
	if err != nil {
		t.Fatal(err)
	}
	m, err := png.Decode(bytes.NewReader(got))
	want, _ := png.Decode(bytes.NewReader(whole))
	if err != nil || m.Bounds() != want.Bounds() {
		t.Fatal(err)
	}
	for i := range 6 {
		if a, b := color.RGBAModel.Convert(m.At(i%3, i/3)), color.RGBAModel.Convert(want.At(i%3, i/3)); a != b {
			t.Errorf("point %d: %v, want %v", i, a, b)
		}
	}

	clips(t, e, "text/plain", []byte("a text"))
	if _, err := clipboardImage(t.Context(), e); !errors.Is(err, errNoImage) {
		t.Error(err)
	}
	// Windows is asked when WSL knows of no image.
	tool(t, e, "powershell.exe", "echo "+base64.StdEncoding.EncodeToString(whole))
	same("windows", e, whole)
	tool(t, e, "powershell.exe", "exit 0")
	if _, err := clipboardImage(t.Context(), e); !errors.Is(err, errNoImage) {
		t.Error(err)
	}

	e = env()
	tool(t, e, "osascript", "echo '«data PNGf"+strings.ToUpper(hex.EncodeToString(whole))+"»'")
	same("mac", e, whole)
	e = env()
	e["DISPLAY"] = ":0"
	file := filepath.Join(t.TempDir(), "clip")
	_ = os.WriteFile(file, whole, 0o600)
	tool(t, e, "xclip", `case "$*" in *TARGETS*) echo image/png;; *) exec /bin/cat `+file+`;; esac`)
	same("x11", e, whole)
	if _, err := clipboardImage(t.Context(), env()); err == nil || !strings.Contains(err.Error(), "needs wl-paste or xclip") {
		t.Error(err)
	}
	if _, err := usable(append(bytes.Clone(whole), make([]byte, mostImage)...)); err == nil || !strings.Contains(err.Error(), "at most 20") {
		t.Error(err)
	}
	huge := fromWSL(t)
	binary.LittleEndian.PutUint32(huge[18:], 1<<20)
	binary.LittleEndian.PutUint32(huge[22:], 1<<20)
	if _, err := usable(huge); err == nil || !strings.Contains(err.Error(), "too large (1048576x1048576)") {
		t.Error(err)
	}
	if _, err := usable([]byte("BM no bitmap")); err == nil {
		t.Error("a broken bitmap is used")
	}
}

func TestAnImageIsPastedIntoAWorkspace(t *testing.T) {
	b := newBench(t, echo)
	whole := picture(t, png.Encode)
	clips(t, b.call.Platform.Env, "image/png", whole)
	took := make(chan string, 9)
	reply := make(chan [2]string, 9)
	b.inside.image = func(agent, kind string, image []byte) (int, string) {
		if !bytes.Equal(image, whole) {
			t.Error("another image")
		}
		took <- agent + " " + kind
		if (<-reply)[0] == "bad" {
			return 500, "{}"
		}
		return 201, `{"path":"/x/a-1.png"}`
	}
	p := newPerson(t, b)
	b.line(map[string]any{"name": "adhoc-one", "project": "qits"})
	done := make(chan error, 1)
	go func() { done <- start(t.Context(), b.call) }()
	eventually(t, "the agent", func() bool { return p.sees("ready-command-agent-adhoc-one") && p.sees("F3 agent 1 ") })
	typed := func() string { return strings.Join(b.inside.data(), "") }

	// What is typed meanwhile comes behind the image.
	p.types("\x1bv")
	if got := <-took; got != "agent-adhoc-one image/png" {
		t.Error(got)
	}
	eventually(t, "the note", func() bool { return p.sees("pasting the image") })
	p.types("look")
	time.Sleep(50 * time.Millisecond)
	if strings.Contains(typed(), "look") {
		t.Error("the text came before the image")
	}
	reply <- [2]string{}
	eventually(t, "the path", func() bool { return strings.HasSuffix(typed(), "\x1b[200~/x/a-1.png\x1b[201~look") })
	if strings.Contains(typed(), "\x1bv") {
		t.Error("the key went to the agent too")
	}

	// A terminal can paste an image as an empty text; a text is only a text.
	p.types("\x1b[200~\x1b[201~")
	<-took
	reply <- [2]string{}
	eventually(t, "the second path", func() bool { return strings.Count(typed(), "/x/a-1.png") == 2 })
	p.types("\x1b[200~a text\x1b[201~")
	eventually(t, "the text", func() bool { return strings.HasSuffix(typed(), "\x1b[200~a text\x1b[201~") })

	// An error is told, and the text is not lost.
	p.types("\x16")
	<-took
	p.types("after")
	time.Sleep(50 * time.Millisecond)
	reply <- [2]string{"bad"}
	eventually(t, "the error", func() bool {
		return p.sees("not pasted: the daemon answered HTTP 500") && strings.HasSuffix(typed(), "after")
	})

	// Without an image the harness gets the key.
	clips(t, b.call.Platform.Env, "text/plain", []byte("a text"))
	p.types("\x16")
	eventually(t, "the key", func() bool { return strings.HasSuffix(typed(), "\x16") })

	// An older daemon: Docker does it.
	clips(t, b.call.Platform.Env, "image/png", whole)
	b.inside.image = nil
	p.types("\x16")
	eventually(t, "the path in the container", func() bool { return strings.Contains(typed(), "\x1b[200~"+imageFolder+"/") })
	b.docker.do(func() {
		if len(b.docker.loose) != 1 {
			t.Errorf("%d files", len(b.docker.loose))
		}
		for name, content := range b.docker.loose {
			if !goodPath.MatchString(name) || !strings.Contains(typed(), name) || !bytes.Equal(content, whole) {
				t.Error(name)
			}
		}
	})
	p.types("Q")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestAnImageForAnotherMachine(t *testing.T) {
	b := newBench(t, echo)
	whole := picture(t, png.Encode)
	status, body := 201, `{"path":"/x/b.png"}`
	b.cloud.proxied = func(agent string, w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if agent != "far/images" || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "image/png" || !bytes.Equal(raw, whole) {
			t.Error(agent, r.Method, r.Header.Get("Content-Type"), len(raw))
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
	far := away{b.call.Platform}
	if at, err := far.image(t.Context(), "far", whole); at != "/x/b.png" || err != nil {
		t.Error(at, err)
	}
	for _, body = range []string{`{"message":"No such endpoint"}`, `{"message":"No such agent route"}`} {
		status = 404
		if _, err := far.image(t.Context(), "far", whole); err == nil || !strings.Contains(err.Error(), "too old") {
			t.Error(err)
		}
	}
	body = `{"message":"No agent here."}`
	if _, err := far.image(t.Context(), "far", whole); err == nil || strings.Contains(err.Error(), "too old") {
		t.Error(err)
	}
	status = 403
	if _, err := far.image(t.Context(), "far", whole); err == nil || strings.Contains(err.Error(), "too old") {
		t.Error(err)
	}
	for path, good := range map[string]bool{"/a/b-1.png": true, "/a b": false, "a/b": false, "/a\r": false, "": false, "/a/": false, "/a\x1b[201~": false} {
		if goodPath.MatchString(path) != good {
			t.Errorf("%q", path)
		}
	}
}
