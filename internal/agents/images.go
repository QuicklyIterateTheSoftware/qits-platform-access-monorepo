package agents

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
)

const (
	maxPitchHTMLBytes = 4 << 20
	maxPitchPNGBytes  = 20 << 20
	pitchTimeout      = time.Minute
)

var (
	agentImageIDPattern = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\.(png|jpg)$`)
	pngSignature        = []byte("\x89PNG\r\n\x1a\n")
	imageReadRoles      = []string{"qits:admin", "qits:admin-agent", "qits:system", "qits:agent", "qits:desk", "qits:desk-admin"}
	imageWriteRoles     = []string{"qits:admin", "qits:admin-agent", "qits:system", "qits:agent"}
)

// imageAgent resolves the target agent for `agents images` commands: positional
// `<agent>` or `--agent`, `--work <item>`, else `QITS_AGENT_ID` (outside MCP)
// or the caller's token `agent` claim (on the MCP server, where Handed is set).
func imageAgent(call *handwritten.Call) (string, error) {
	ag, wk := call.Text("agent"), call.Text("work")
	switch {
	case ag != "" && wk != "":
		return "", failure.Usagef("Name the agent or --work, not both.")
	case ag != "":
		return ag, nil
	case wk != "":
		return wk, nil
	}
	if call.Platform != nil {
		if call.Platform.Handed == "" {
			if id := strings.TrimSpace(call.Platform.Env["QITS_AGENT_ID"]); id != "" {
				return id, nil
			}
		} else {
			if text, _ := call.Platform.Claims()["agent"].(string); resolve.IsUUID(text) {
				return strings.TrimSpace(text), nil
			}
		}
	}
	return "", failure.Usagef("Name the agent: its id (positional or --agent), --work <qits-123>, or set QITS_AGENT_ID.")
}

// normalizeImageID accepts either `<uuidv7>.(png|jpg)` or a full container
// path such as `/var/tmp/qits-agent-images/<agentId>/<uuidv7>.png`.
func normalizeImageID(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasSuffix(raw, "/") || strings.Contains(raw, "\\") {
		return "", failure.Usagef("--image must be a capture filename (<uuidv7>.png or <uuidv7>.jpg) or its container path.")
	}
	id := raw
	if strings.Contains(raw, "/") {
		id = path.Base(raw)
	}
	if !agentImageIDPattern.MatchString(id) {
		return "", failure.Usagef("--image %q is not a valid capture id (<uuidv7>.png or <uuidv7>.jpg).", raw)
	}
	return id, nil
}

func listImages(ctx context.Context, call *handwritten.Call) error {
	id, err := imageAgent(call)
	if err != nil {
		return err
	}
	req := platform.Request{
		App:    "workspaces",
		Method: http.MethodGet,
		Path:   answer.Path("/workspaces/agent/{}/images", id),
		Roles:  imageReadRoles,
	}
	v, err := answer.Call(ctx, call.Platform, req, nil)
	if err != nil {
		return err
	}
	if v == nil {
		v = &answer.Value{}
	}
	return call.Print(v, func() { showImages(call, v) })
}

func showImages(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, img := range v.Items("images") {
		dims := ""
		if w, h := img.Int("width"), img.Int("height"); w > 0 && h > 0 {
			dims = fmt.Sprintf("%dx%d", w, h)
		}
		pitches := img.Items("pitches")
		latestVer := img.Int("latestPitchVersion")
		latestNote := ""
		if len(pitches) > 0 {
			last := pitches[len(pitches)-1]
			if latestVer == 0 {
				latestVer = last.Int("version")
			}
			latestNote = last.Text("note")
		}
		pitchCol := "0"
		switch {
		case len(pitches) > 0:
			pitchCol = fmt.Sprintf("%d (v%d)", len(pitches), latestVer)
		case latestVer > 0:
			pitchCol = fmt.Sprintf("v%d", latestVer)
		}
		rows = append(rows, []string{
			img.Text("id"),
			dims,
			rest.Yes(img.True("hasHtml")),
			pitchCol,
			latestNote,
			img.Text("createdAt"),
			img.Text("path"),
		})
	}
	rest.Table(call, []string{"ID", "DIMENSIONS", "HTML", "PITCHES", "?LATEST NOTE", "CREATED", "PATH"}, rows)
}

type pitchPayload struct {
	HTML          string `json:"html,omitempty"`
	ImageBase64   string `json:"imageBase64,omitempty"`
	Note          string `json:"note,omitempty"`
	Width         int    `json:"width,omitempty"`
	Height        int    `json:"height,omitempty"`
	BackdropColor string `json:"backdropColor,omitempty"`
	ColorScheme   string `json:"colorScheme,omitempty"`
}

func pitchImage(ctx context.Context, call *handwritten.Call) error {
	id, err := imageAgent(call)
	if err != nil {
		return err
	}
	imageID, err := normalizeImageID(call.Text("image"))
	if err != nil {
		return err
	}

	handed := call.Platform != nil && call.Platform.Handed != ""
	htmlFile := call.Text("html")
	_, htmlContentGiven := call.Line.Values["html-content"]
	htmlContent := ""
	if htmlContentGiven {
		htmlContent, _ = call.Line.Values["html-content"].(string)
	}
	htmlStdin := call.On("html-stdin")
	pngFile := call.Text("png")
	pngBase64 := call.Text("image-base64")

	// Never read local container files or process stdin on the central MCP server.
	if handed {
		switch {
		case htmlFile != "":
			return failure.Usagef("--html reads a local file and is not available on the MCP server; pass inline HTML with --html-content instead.")
		case htmlStdin:
			return failure.Usagef("--html-stdin is not available on the MCP server; pass inline HTML with --html-content instead.")
		case pngFile != "":
			return failure.Usagef("--png reads a local file and is not available on the MCP server; pass inline base64 PNG data with --image-base64 instead.")
		}
	}

	htmlSources := 0
	if htmlFile != "" {
		htmlSources++
	}
	if htmlContentGiven {
		htmlSources++
	}
	if htmlStdin {
		htmlSources++
	}
	if htmlSources > 1 {
		return failure.Usagef("Give at most one of --html, --html-content, or --html-stdin.")
	}

	pngSources := 0
	if pngFile != "" {
		pngSources++
	}
	if pngBase64 != "" {
		pngSources++
	}
	if pngSources > 1 {
		return failure.Usagef("Give at most one of --png or --image-base64.")
	}

	if htmlSources == 0 && pngSources == 0 {
		return failure.Usagef("Give HTML (--html, --html-content, or --html-stdin) or a PNG (--png or --image-base64).")
	}

	var payload pitchPayload
	switch {
	case htmlFile != "":
		raw, err := readLimitedFile(htmlFile, maxPitchHTMLBytes, "HTML")
		if err != nil {
			return err
		}
		if err := validatePitchHTMLInput(raw); err != nil {
			return err
		}
		payload.HTML = string(raw)
	case htmlStdin:
		if call.Terminal || call.In == nil {
			return failure.Usagef("--html-stdin needs HTML piped on standard input.")
		}
		raw, err := readLimitedReader(call.In, maxPitchHTMLBytes, "standard input", "HTML")
		if err != nil {
			return err
		}
		if err := validatePitchHTMLInput(raw); err != nil {
			return err
		}
		payload.HTML = string(raw)
	case htmlContentGiven:
		raw := []byte(htmlContent)
		if len(raw) > maxPitchHTMLBytes {
			return failure.Failedf("HTML is larger than 4 MiB (%d bytes). Nothing was sent.", maxPitchHTMLBytes)
		}
		if err := validatePitchHTMLInput(raw); err != nil {
			return err
		}
		payload.HTML = htmlContent
	}

	switch {
	case pngFile != "":
		raw, err := readLimitedFile(pngFile, maxPitchPNGBytes, "PNG")
		if err != nil {
			return err
		}
		if !bytes.HasPrefix(raw, pngSignature) {
			return failure.Usagef("%s is not a PNG image.", pngFile)
		}
		payload.ImageBase64 = base64.StdEncoding.EncodeToString(raw)
	case pngBase64 != "":
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pngBase64))
		if err != nil {
			return failure.Usagef("--image-base64 is not valid base64: %v", err)
		}
		if len(decoded) == 0 {
			return failure.Usagef("--image-base64 is empty.")
		}
		if len(decoded) > maxPitchPNGBytes {
			return failure.Failedf("PNG is larger than 20 MiB (%d bytes). Nothing was sent.", maxPitchPNGBytes)
		}
		if !bytes.HasPrefix(decoded, pngSignature) {
			return failure.Usagef("--image-base64 does not contain a PNG image.")
		}
		payload.ImageBase64 = base64.StdEncoding.EncodeToString(decoded)
	}

	if note := call.Text("note"); note != "" {
		payload.Note = note
	}
	if _, given := call.Line.Values["width"]; given {
		w := call.Int("width")
		if w < 16 || w > 2048 {
			return failure.Usagef("--width must be between 16 and 2048, not %d.", w)
		}
		payload.Width = int(w)
	}
	if _, given := call.Line.Values["height"]; given {
		h := call.Int("height")
		if h < 16 || h > 2048 {
			return failure.Usagef("--height must be between 16 and 2048, not %d.", h)
		}
		payload.Height = int(h)
	}
	if backdrop := call.Text("backdrop"); backdrop != "" {
		payload.BackdropColor = backdrop
	}
	if scheme := call.Text("color-scheme"); scheme != "" {
		payload.ColorScheme = strings.ToLower(scheme)
	}

	req := platform.Request{
		App:     "workspaces",
		Method:  http.MethodPost,
		Path:    answer.Path("/workspaces/agent/{}/images/{}/pitches", id, imageID),
		Roles:   imageWriteRoles,
		Timeout: pitchTimeout,
	}
	v, err := answer.Call(ctx, call.Platform, req, payload)
	if err != nil {
		return err
	}
	if v == nil {
		v = &answer.Value{}
	}
	return call.Print(v, func() { showPitch(call, v) })
}

func showPitch(call *handwritten.Call, v *answer.Value) {
	dims := ""
	if w, h := v.Int("width"), v.Int("height"); w > 0 && h > 0 {
		dims = fmt.Sprintf("%dx%d", w, h)
	}
	hasHTML := "no"
	if v.True("hasHtml") {
		hasHTML = "yes"
	}
	htmlBytes := ""
	if b := v.Int("htmlBytes"); b > 0 {
		htmlBytes = fmt.Sprintf("%d", b)
	}
	rest.Fields(call,
		"version", "v"+v.Cell("version"),
		"?dimensions", dims,
		"imageSize", v.Cell("imageSize"),
		"hasHtml", hasHTML,
		"?htmlBytes", htmlBytes,
		"imagePath", v.Text("imagePath"),
		"?htmlPath", v.Text("htmlPath"),
		"?note", v.Text("note"),
		"createdAt", v.Cell("createdAt"),
	)
}

func validatePitchHTMLInput(raw []byte) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return failure.Usagef("HTML pitch input is empty.")
	}
	if !utf8.Valid(raw) {
		return failure.Usagef("HTML pitch input must be valid UTF-8.")
	}
	return nil
}

func readLimitedFile(name string, limit int64, kind string) ([]byte, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrapPathError(err))
	}
	defer file.Close()
	info, err := file.Stat()
	switch {
	case err != nil:
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrapPathError(err))
	case info.IsDir():
		return nil, failure.Usagef("%s is a directory: name a %s file.", name, kind)
	case info.Mode().IsRegular() && info.Size() == 0:
		return nil, failure.Failedf("%s is empty (0 bytes). Nothing was sent.", name)
	case info.Mode().IsRegular() && info.Size() > limit:
		return nil, failure.Failedf("%s is larger than %d bytes (%d bytes). Nothing was sent.", name, limit, info.Size())
	}
	return readLimitedReader(file, limit, name, kind)
}

func readLimitedReader(r io.Reader, limit int64, name, kind string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrapPathError(err))
	}
	if len(data) == 0 {
		return nil, failure.Failedf("%s is empty (0 bytes). Nothing was sent.", name)
	}
	if int64(len(data)) > limit {
		return nil, failure.Failedf("%s: %s exceeds %d bytes. Nothing was sent.", name, kind, limit)
	}
	return data, nil
}

func unwrapPathError(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
