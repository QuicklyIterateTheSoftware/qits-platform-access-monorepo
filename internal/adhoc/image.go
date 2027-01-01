package adhoc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/image/bmp"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Claude Code reads an image from the clipboard of the machine that it runs
// on. In a workspace that is the container, which has none (qits-5041). So
// qits reads it here, puts it into the workspace, and pastes its path: Claude
// Code makes [Image #1] of that.

const (
	mostImage   = 20 << 20   // as the daemon takes it
	mostPoints  = 60_000_000 // of a bitmap: more than an 8K screen
	clipLimit   = 20 * time.Second
	imageLimit  = time.Minute
	imageFolder = "/tmp/qits-pasted" // for a daemon that takes no images yet
	pastingNote = "pasting the image … "
)

// noImage: the clipboard has a text, or nothing.
var errNoImage = errors.New("there is no image in the clipboard")

// errImagesUnsupported is returned when an older workspace daemon or proxy
// does not yet support listing or reading submitted agent images.
var errImagesUnsupported = errors.New("this workspace is too old to preview images; update via F12")

// agentImagePitchMeta describes one versioned pitch revision for a capture image.
type agentImagePitchMeta struct {
	Version   int       `json:"version"`
	Note      string    `json:"note,omitempty"`
	HasHTML   bool      `json:"hasHtml"`
	Width     int       `json:"width,omitempty"`
	Height    int       `json:"height,omitempty"`
	ImageSize int64     `json:"imageSize"`
	HTMLBytes int64     `json:"htmlBytes,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	ImagePath string    `json:"imagePath"`
	HTMLPath  string    `json:"htmlPath,omitempty"`
}

// agentImageMeta describes a submitted PNG/JPEG screenshot stored for an agent.
type agentImageMeta struct {
	ID                 string                `json:"id"`
	Filename           string                `json:"filename"`
	ContentType        string                `json:"contentType"`
	Size               int64                 `json:"size"`
	CreatedAt          time.Time             `json:"createdAt"`
	Width              int                   `json:"width,omitempty"`
	Height             int                   `json:"height,omitempty"`
	Path               string                `json:"path"`
	HasHTML            bool                  `json:"hasHtml,omitempty"`
	HTMLPath           string                `json:"htmlPath,omitempty"`
	CSSWidth           int                   `json:"cssWidth,omitempty"`
	CSSHeight          int                   `json:"cssHeight,omitempty"`
	BackdropColor      string                `json:"backdropColor,omitempty"`
	ColorScheme        string                `json:"colorScheme,omitempty"`
	Pitches            []agentImagePitchMeta `json:"pitches,omitempty"`
	LatestPitchVersion int                   `json:"latestPitchVersion,omitempty"`
	LatestPitchAt      time.Time             `json:"latestPitchAt,omitempty"`
}

// goodPath is a path that is safe to type: no byte of it is a key.
var goodPath = regexp.MustCompile(`^(?:/[A-Za-z0-9._-]+)+$`)

// wantsImage says that the key is one of Claude Code's for an image: Ctrl-V,
// or Alt-V where the terminal keeps Ctrl-V for itself.
func wantsImage(raw []byte) bool {
	switch string(raw) {
	case "\x16", "\x1bv", "\x1b[118;5u", "\x1b[118;3u":
		return true
	}
	return false
}

// fromWindows writes the clipboard's image as base64.
const fromWindows = `Add-Type -AssemblyName System.Windows.Forms,System.Drawing; $i=[Windows.Forms.Clipboard]::GetImage(); ` +
	`if($i){$m=New-Object IO.MemoryStream; $i.Save($m,[Drawing.Imaging.ImageFormat]::Png); [Console]::Out.Write([Convert]::ToBase64String($m.ToArray()))}`

// fromMac writes it as «data PNGf89504E47…».
const fromMac = `the clipboard as «class PNGf»`

// clipboardImage is the image in this machine's clipboard, as PNG or JPEG.
func clipboardImage(ctx context.Context, env platform.Env) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, clipLimit)
	defer cancel()
	run := func(args ...string) string {
		if program.Find(env, args[0]) == "" {
			return ""
		}
		said, err := program.Run(ctx, program.Command{Args: args, Env: env})
		if err != nil || !said.OK() {
			return ""
		}
		return said.Out
	}
	known := false
	for _, one := range []struct {
		program, needs string
		types          []string
		read           func(kind string) []string
	}{
		{"wl-paste", "WAYLAND_DISPLAY", []string{"wl-paste", "--list-types"}, func(kind string) []string { return []string{"wl-paste", "--no-newline", "--type", kind} }},
		{"xclip", "DISPLAY", []string{"xclip", "-selection", "clipboard", "-t", "TARGETS", "-o"}, func(kind string) []string { return []string{"xclip", "-selection", "clipboard", "-t", kind, "-o"} }},
	} {
		if env[one.needs] == "" || program.Find(env, one.program) == "" {
			continue
		}
		known = true
		types := strings.Fields(run(one.types...))
		for _, kind := range []string{"image/png", "image/jpeg", "image/bmp"} { // WSL has only the last
			for _, there := range types {
				if there == kind {
					if image, err := usable([]byte(run(one.read(kind)...))); err == nil {
						return image, nil
					}
				}
			}
		}
	}
	if program.Find(env, "powershell.exe") != "" {
		known = true
		if raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(run("powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", fromWindows))); err == nil && len(raw) > 0 {
			return usable(raw)
		}
	}
	if program.Find(env, "osascript") != "" {
		known = true
		if _, text, ok := strings.Cut(run("osascript", "-e", fromMac), "PNGf"); ok {
			raw := make([]byte, 0, len(text)/2)
			if _, err := fmt.Sscanf(strings.TrimRight(strings.TrimSpace(text), "»"), "%x", &raw); err == nil {
				return usable(raw)
			}
		}
	}
	if ctx.Err() != nil {
		return nil, errors.New("the clipboard does not answer")
	}
	if !known {
		return nil, errors.New("qits needs wl-paste or xclip to read an image from the clipboard")
	}
	return nil, errNoImage
}

// kindOf is the image's type, or "".
func kindOf(image []byte) string {
	switch {
	case bytes.HasPrefix(image, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(image, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	}
	return ""
}

// usable is the image as PNG or JPEG, if it is one and not too large.
func usable(raw []byte) ([]byte, error) {
	if bytes.HasPrefix(raw, []byte("BM")) {
		raw = plainBitmap(raw)
		size, err := bmp.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return nil, errors.New("qits cannot read the image in the clipboard")
		}
		if size.Width > mostPoints || size.Height > mostPoints || size.Width*size.Height > mostPoints { // before it takes the memory
			return nil, fmt.Errorf("the image in the clipboard is too large (%dx%d)", size.Width, size.Height)
		}
		picture, err := bmp.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, errors.New("qits cannot read the image in the clipboard")
		}
		var out bytes.Buffer
		if err := png.Encode(&out, picture); err != nil {
			return nil, errors.New("qits cannot read the image in the clipboard")
		}
		raw = out.Bytes()
	}
	switch {
	case kindOf(raw) == "":
		return nil, errNoImage
	case len(raw) > mostImage:
		return nil, fmt.Errorf("the image has %d MB, and an agent takes at most %d", len(raw)>>20, mostImage>>20)
	}
	return raw, nil
}

// plainBitmap leaves out the masks that WSL writes behind the header, when they
// say what holds without them too: the decoder knows no such file.
func plainBitmap(raw []byte) []byte {
	const header, masks = 14 + 40, "\x00\x00\xff\x00\x00\xff\x00\x00\xff\x00\x00\x00"
	if len(raw) < header+len(masks) || binary.LittleEndian.Uint32(raw[14:]) != 40 || binary.LittleEndian.Uint32(raw[30:]) != 3 ||
		binary.LittleEndian.Uint32(raw[10:]) != uint32(header+len(masks)) || string(raw[header:header+len(masks)]) != masks {
		return raw
	}
	out := append(bytes.Clone(raw[:header]), raw[header+len(masks):]...)
	binary.LittleEndian.PutUint32(out[2:], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[10:], header)
	binary.LittleEndian.PutUint32(out[30:], 0)
	return out
}

// image puts the image into the workspace, by its daemon. One from before
// qits-5041 does not know how: then this machine's Docker does it.
func (w *workspace) image(ctx context.Context, agent string, image []byte) (string, error) {
	address, err := w.address(ctx)
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address+w.daemon.base+"agent-worktrees/"+url.PathEscape(agent)+"/images", bytes.NewReader(image))
	if err != nil {
		return "", errors.New("the daemon has no usable address")
	}
	request.Header.Set("Authorization", "Bearer "+w.daemon.token)
	request.Header.Set("Content-Type", kindOf(image))
	response, err := loopback.Do(request)
	if err != nil {
		return "", errors.New("the daemon does not answer")
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, mostAnswer))
	switch said, bad := answer.Parse(raw); {
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed:
	case response.StatusCode/100 != 2 || bad != nil:
		return "", fmt.Errorf("the daemon answered HTTP %d", response.StatusCode)
	default:
		return said.Text("path"), nil
	}
	name := strings.ToLower(rand.Text()) + "." + strings.TrimPrefix(kindOf(image), "image/")
	if err := w.engine.put(ctx, w.name, imageFolder, w.uid, w.gid, file{name, image}); err != nil {
		return "", err
	}
	return imageFolder + "/" + name, nil
}

func (a away) image(ctx context.Context, agent string, image []byte) (string, error) {
	said, err := answer.Call(ctx, a.p, platform.Request{App: "workspaces", Method: http.MethodPost, Path: answer.Path("/workspaces/agent/{}/images", agent),
		Header: http.Header{"Content-Type": {kindOf(image)}}, Body: image, Timeout: imageLimit}, nil)
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == http.StatusNotFound && strings.Contains(refused.Message, "No such ") { // endpoint, or agent route
		return "", errors.New("the agent's workspace is too old to take an image; one that starts from now on can")
	}
	if err != nil {
		return "", err
	}
	return said.Text("path"), nil
}

func (w *workspace) listImages(ctx context.Context, agent string) ([]agentImageMeta, error) {
	address, err := w.address(ctx)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+w.daemon.base+"agent-worktrees/"+url.PathEscape(agent)+"/images", nil)
	if err != nil {
		return nil, errors.New("the daemon has no usable address")
	}
	request.Header.Set("Authorization", "Bearer "+w.daemon.token)
	response, err := loopback.Do(request)
	if err != nil {
		return nil, errors.New("the daemon does not answer")
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, mostAnswer))
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed {
		return nil, errImagesUnsupported
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the daemon answered HTTP %d", response.StatusCode)
	}
	var body struct {
		Images []agentImageMeta `json:"images"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, errors.New("the daemon returned an unreadable image list")
	}
	return body.Images, nil
}

func (w *workspace) getImage(ctx context.Context, agent, imageID string) ([]byte, string, error) {
	address, err := w.address(ctx)
	if err != nil {
		return nil, "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+w.daemon.base+"agent-worktrees/"+url.PathEscape(agent)+"/images/"+url.PathEscape(imageID), nil)
	if err != nil {
		return nil, "", errors.New("the daemon has no usable address")
	}
	request.Header.Set("Authorization", "Bearer "+w.daemon.token)
	response, err := loopback.Do(request)
	if err != nil {
		return nil, "", errors.New("the daemon does not answer")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusMethodNotAllowed {
		return nil, "", errImagesUnsupported
	}
	if response.StatusCode == http.StatusNotFound {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, mostAnswer))
		if said, err := answer.Parse(raw); err == nil && strings.Contains(said.Text("message"), "No such image") {
			return nil, "", errors.New("image is no longer available")
		}
		return nil, "", errImagesUnsupported
	}
	if response.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("the daemon answered HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, mostImage+1))
	if err != nil {
		return nil, "", errors.New("could not read image from daemon")
	}
	if len(raw) > mostImage {
		return nil, "", fmt.Errorf("the image exceeds %d MB", mostImage>>20)
	}
	kind := kindOf(raw)
	if kind == "" {
		return nil, "", errors.New("the daemon did not return a PNG or JPEG image")
	}
	return raw, kind, nil
}

func (w *workspace) getPitchImage(ctx context.Context, agent, imageID string, version int) ([]byte, string, error) {
	address, err := w.address(ctx)
	if err != nil {
		return nil, "", err
	}
	endpoint := fmt.Sprintf("http://%s%sagent-worktrees/%s/images/%s/pitches/%d/image",
		address, w.daemon.base, url.PathEscape(agent), url.PathEscape(imageID), version)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", errors.New("the daemon has no usable address")
	}
	request.Header.Set("Authorization", "Bearer "+w.daemon.token)
	response, err := loopback.Do(request)
	if err != nil {
		return nil, "", errors.New("the daemon does not answer")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusMethodNotAllowed {
		return nil, "", errImagesUnsupported
	}
	if response.StatusCode == http.StatusNotFound {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, mostAnswer))
		if said, err := answer.Parse(raw); err == nil {
			msg := said.Text("message")
			if strings.Contains(msg, "No such pitch") || strings.Contains(msg, "No such image") {
				return nil, "", errors.New("pitch image is no longer available")
			}
		}
		return nil, "", errImagesUnsupported
	}
	if response.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("the daemon answered HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, mostImage+1))
	if err != nil {
		return nil, "", errors.New("could not read pitch image from daemon")
	}
	if len(raw) > mostImage {
		return nil, "", fmt.Errorf("the pitch image exceeds %d MB", mostImage>>20)
	}
	kind := kindOf(raw)
	if kind == "" {
		return nil, "", errors.New("the daemon did not return a PNG or JPEG pitch image")
	}
	return raw, kind, nil
}

func (a away) listImages(ctx context.Context, agent string) ([]agentImageMeta, error) {
	response, err := a.p.Do(ctx, platform.Request{
		App:     "workspaces",
		Method:  http.MethodGet,
		Path:    answer.Path("/workspaces/agent/{}/images", agent),
		Timeout: imageLimit,
	})
	if err != nil {
		var refused *failure.Error
		if errors.As(err, &refused) && (refused.Status == http.StatusMethodNotAllowed ||
			(refused.Status == http.StatusNotFound && strings.Contains(refused.Message, "No such "))) {
			return nil, errImagesUnsupported
		}
		return nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, mostAnswer))
	if err != nil {
		return nil, errors.New("could not read image list")
	}
	var body struct {
		Images []agentImageMeta `json:"images"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, errors.New("the workspace returned an unreadable image list")
	}
	return body.Images, nil
}

func (a away) getImage(ctx context.Context, agent, imageID string) ([]byte, string, error) {
	response, err := a.p.Do(ctx, platform.Request{
		App:     "workspaces",
		Method:  http.MethodGet,
		Path:    answer.Path("/workspaces/agent/{}/images/{}", agent, imageID),
		Header:  http.Header{"Accept": {"image/png, image/jpeg, */*"}},
		Timeout: imageLimit,
		Stream:  true,
	})
	if err != nil {
		var refused *failure.Error
		if errors.As(err, &refused) {
			switch {
			case refused.Status == http.StatusMethodNotAllowed:
				return nil, "", errImagesUnsupported
			case refused.Status == http.StatusNotFound && strings.Contains(refused.Message, "No such image"):
				return nil, "", errors.New("image is no longer available")
			case refused.Status == http.StatusNotFound && strings.Contains(refused.Message, "No such "):
				return nil, "", errImagesUnsupported
			}
		}
		return nil, "", err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, mostImage+1))
	if err != nil {
		return nil, "", errors.New("could not read image")
	}
	if len(raw) > mostImage {
		return nil, "", fmt.Errorf("the image exceeds %d MB", mostImage>>20)
	}
	kind := kindOf(raw)
	if kind == "" {
		return nil, "", errors.New("the workspace did not return a PNG or JPEG image")
	}
	return raw, kind, nil
}

func (a away) getPitchImage(ctx context.Context, agent, imageID string, version int) ([]byte, string, error) {
	response, err := a.p.Do(ctx, platform.Request{
		App:     "workspaces",
		Method:  http.MethodGet,
		Path:    answer.Path("/workspaces/agent/{}/images/{}/pitches/{}/image", agent, imageID, fmt.Sprintf("%d", version)),
		Header:  http.Header{"Accept": {"image/png, */*"}},
		Timeout: imageLimit,
		Stream:  true,
	})
	if err != nil {
		var refused *failure.Error
		if errors.As(err, &refused) {
			switch {
			case refused.Status == http.StatusMethodNotAllowed:
				return nil, "", errImagesUnsupported
			case refused.Status == http.StatusNotFound && (strings.Contains(refused.Message, "No such pitch") || strings.Contains(refused.Message, "No such image")):
				return nil, "", errors.New("pitch image is no longer available")
			case refused.Status == http.StatusNotFound && strings.Contains(refused.Message, "No such "):
				return nil, "", errImagesUnsupported
			}
		}
		return nil, "", err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, mostImage+1))
	if err != nil {
		return nil, "", errors.New("could not read pitch image")
	}
	if len(raw) > mostImage {
		return nil, "", fmt.Errorf("the pitch image exceeds %d MB", mostImage>>20)
	}
	kind := kindOf(raw)
	if kind == "" {
		return nil, "", errors.New("the workspace did not return a PNG or JPEG pitch image")
	}
	return raw, kind, nil
}

// pasted is an image on its way into a prompt.
type pasted struct {
	term terminal // whose prompt
	key  []byte   // what the person pressed
	path string
	err  error
}

// paste brings the clipboard's image into the prompt. What is typed meanwhile
// waits, so that it comes behind the image.
func (a *agent) paste(ctx context.Context, key []byte) {
	if a.web {
		return
	}
	if a.images == nil {
		a.images = make(chan pasted, 1)
	}
	a.pasting, a.head.news = true, pastingNote
	go func(out chan<- pasted, where site, agent string, one pasted) {
		ctx, cancel := context.WithTimeout(ctx, imageLimit)
		defer cancel()
		image, err := clipboardImage(ctx, a.call.Platform.Env)
		if err == nil {
			one.path, err = where.image(ctx, agent, image)
		}
		if err == nil && !goodPath.MatchString(one.path) {
			err = errors.New("the workspace answered no usable path")
		}
		one.err = err
		out <- one
	}(a.images, a.crew.term.at, a.crew.at.ID, pasted{term: a.term, key: key})
}

// pasted types the path as a paste, and then what waited for it.
func (a *agent) pasted(one pasted) {
	if one.term != a.term {
		a.head.news = "the image is not pasted: you went to another agent "
		return
	}
	waited := a.waited
	a.pasting, a.waited, a.head.news = false, nil, ""
	switch {
	case errors.Is(one.err, errNoImage):
		a.put(one.key) // the harness says so itself
	case one.err != nil:
		a.head.news = "the image is not pasted: " + safetext.Line(one.err.Error()) + " "
	default:
		for _, raw := range [][]byte{pasteStart, []byte(one.path), pasteEnd} {
			a.put(raw)
		}
	}
	for _, raw := range waited {
		a.put(raw)
	}
}

// put gives the harness what the person typed into the prompt.
func (a *agent) put(raw []byte) {
	if !automatic.Match(raw) {
		a.typedAt = time.Now()
	}
	a.draft(raw)
	a.send(raw)
	a.wrote(raw)
}

// keyed takes a token that is for the harness.
func (a *agent) keyed(ctx context.Context, raw []byte) {
	switch {
	case a.crew == nil || a.crew.term == nil || a.term != terminal(a.crew.term): // no agent of a workspace is shown
		a.put(raw)
	case a.pasting:
		a.waited = append(a.waited, raw)
	case a.web:
		a.put(raw)
	case bytes.Equal(raw, pasteStart): // a terminal may paste an image as an empty text
		a.began = true
	case a.began && bytes.Equal(raw, pasteEnd):
		a.began = false
		a.paste(ctx, append(bytes.Clone(pasteStart), pasteEnd...))
	default:
		if a.began {
			a.began = false
			a.put(pasteStart)
			a.put(raw)
		} else if wantsImage(raw) {
			a.paste(ctx, raw)
		} else {
			a.put(raw)
		}
	}
}
