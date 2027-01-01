package adhoc

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

type popupRect struct {
	top, left, width, height int // 1-indexed top/left
}

func (r popupRect) contains(col, row int) bool {
	return r.width > 0 && r.height > 0 &&
		col >= r.left && col < r.left+r.width &&
		row >= r.top && row < r.top+r.height
}

type cachedImage struct {
	raw         []byte
	contentType string
	img         image.Image
	width       int
	height      int
}

type imageListResult struct {
	gen     int
	agentID string
	items   []agentImageMeta
	err     error
}

type imageDataResult struct {
	gen         int
	agentID     string
	imageID     string
	raw         []byte
	contentType string
	img         image.Image
	width       int
	height      int
	err         error
}

type popupRenderKey struct {
	width, height, headHeight int
	protocol                  imageProtocol
	pinned                    bool
	label                     string
	loading                   bool
	listErr                   string
	imgErr                    string
	count, index              int
	imageID                   string
	imgReady                  bool
	notice                    string
}

// imagePopup holds the CLI F7 image preview overlay state.
type imagePopup struct {
	open     bool
	agentID  string
	label    string
	pinned   bool
	site     site
	protocol imageProtocol

	gen      int
	loading  bool
	listErr  error
	items    []agentImageMeta
	index    int
	cache    map[string]cachedImage
	fetching string
	imgErr   error
	notice   string

	rect           popupRect
	lastKey        popupRenderKey
	nativeDrawn    bool
	nativeProtocol imageProtocol
	deleteKitty    bool
	needsClear     bool

	listed  chan imageListResult
	fetched chan imageDataResult
}

func (p *imagePopup) renderKey(width, height, headHeight int) popupRenderKey {
	k := popupRenderKey{
		width:      width,
		height:     height,
		headHeight: headHeight,
		protocol:   p.protocol,
		pinned:     p.pinned,
		label:      p.label,
		loading:    p.loading,
		count:      len(p.items),
		index:      p.index,
		notice:     p.notice,
	}
	if p.listErr != nil {
		k.listErr = p.listErr.Error()
	}
	if p.imgErr != nil {
		k.imgErr = p.imgErr.Error()
	}
	if len(p.items) > 0 && p.index >= 0 && p.index < len(p.items) {
		k.imageID = p.items[p.index].ID
		_, k.imgReady = p.cache[k.imageID]
	}
	return k
}

func computePopupRect(width, height, headHeight int) popupRect {
	availH := max(1, height-headHeight)
	availW := max(1, width)
	marginX := 2
	if availW < 20 {
		marginX = 0
	}
	marginY := 1
	if availH < 10 {
		marginY = 0
	}
	boxW := min(availW, max(16, availW-2*marginX))
	boxH := min(availH, max(6, availH-2*marginY))
	left := (availW-boxW)/2 + 1
	top := headHeight + (availH-boxH)/2 + 1
	return popupRect{top: top, left: left, width: boxW, height: boxH}
}

func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 10*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func (p *imagePopup) titleText() string {
	heading := "F7 image"
	if p.pinned && p.label != "" {
		heading = "F7 image (" + safetext.Line(p.label) + ")"
	}
	switch {
	case p.loading:
		return heading + " · loading…"
	case p.listErr != nil:
		return heading + " · error"
	case len(p.items) == 0:
		return heading + " · no images"
	}
	meta := p.items[p.index]
	parts := []string{heading, fmt.Sprintf("%d/%d", p.index+1, len(p.items))}
	w, h := meta.Width, meta.Height
	if cached, ok := p.cache[meta.ID]; ok && (w <= 0 || h <= 0) {
		w, h = cached.width, cached.height
	}
	if w > 0 && h > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", w, h))
	}
	if meta.Size > 0 {
		parts = append(parts, formatBytes(meta.Size))
	}
	if !meta.CreatedAt.IsZero() {
		parts = append(parts, meta.CreatedAt.Local().Format("15:04:05"))
	}
	return strings.Join(parts, " · ")
}

func (p *imagePopup) footerText() string {
	base := "← newer · → older · o open · r refresh · Esc/F7 close"
	if p.notice != "" {
		return safetext.Line(p.notice) + " · " + base
	}
	return base
}

func (a *agent) imageSite() site {
	if to, ok := a.term.(*remote); ok && to.at != nil {
		return to.at
	}
	if a.crew != nil && a.crew.term != nil && a.crew.term.at != nil {
		return a.crew.term.at
	}
	if a.crew != nil && a.crew.w != nil {
		return a.crew.w
	}
	return nil
}

// triggerImages handles F7 / ctrl-F7 or clicking the F7 image tile.
func (a *agent) triggerImages(ctx context.Context) {
	if a.crew == nil {
		return
	}
	_, agentID, _, pinned := a.crew.discussionTarget()
	if agentID == "" || (!pinned && a.head.pending) {
		return
	}
	a.cancelPendingQuestion()
	a.head.closeSub()
	a.head.open = noTile
	if a.web {
		a.emitOSC("images", agentID)
		return
	}
	if a.imageView.open {
		a.closeImagePopup()
		return
	}
	a.openImagePopup(ctx)
}

func (a *agent) openImagePopup(ctx context.Context) {
	where, agentID, label, pinned := a.crew.discussionTarget()
	if where == nil && !pinned {
		where = a.imageSite()
	}
	var env platform.Env
	if a.call != nil && a.call.Platform != nil {
		env = a.call.Platform.Env
	}
	if a.imageView.listed == nil {
		a.imageView.listed = make(chan imageListResult, 4)
	}
	if a.imageView.fetched == nil {
		a.imageView.fetched = make(chan imageDataResult, 4)
	}
	a.imageView.open = true
	a.imageView.agentID = agentID
	a.imageView.label = label
	a.imageView.pinned = pinned
	a.imageView.site = where
	a.imageView.protocol = detectImageProtocol(env)
	a.imageView.lastKey = popupRenderKey{}
	a.imageView.items = nil
	a.imageView.index = 0
	a.imageView.cache = map[string]cachedImage{}
	a.imageView.fetching = ""
	a.imageView.imgErr = nil
	a.imageView.notice = ""
	a.head.imageOpen = true
	if where == nil {
		a.imageView.loading = false
		a.imageView.listErr = errors.New("the agent is not ready yet")
		return
	}
	a.fetchImageList(ctx)
}

func (a *agent) closeImagePopup() {
	a.head.imageOpen = false
	if !a.imageView.open {
		return
	}
	a.imageView.open = false
	a.imageView.pinned = false
	a.imageView.label = ""
	a.imageView.gen++
	a.imageView.fetching = ""
	a.imageView.notice = ""
	a.imageView.lastKey = popupRenderKey{}
	if a.imageView.nativeDrawn {
		if a.imageView.nativeProtocol == protoKitty {
			a.imageView.deleteKitty = true
		}
		a.imageView.nativeDrawn = false
	}
	a.imageView.needsClear = true
}

func (a *agent) clearImageGraphics() {
	if a.out == nil {
		return
	}
	if (a.imageView.nativeDrawn && a.imageView.nativeProtocol == protoKitty) || a.imageView.deleteKitty {
		_, _ = io.WriteString(a.out, kittyDeleteSequence())
		a.imageView.nativeDrawn = false
		a.imageView.deleteKitty = false
	}
}

func (a *agent) cleanupImageTemps() {
	for _, path := range a.imageTempFiles {
		_ = os.Remove(path)
	}
	a.imageTempFiles = nil
}

func (a *agent) fetchImageList(ctx context.Context) {
	a.imageView.gen++
	gen, where, agentID := a.imageView.gen, a.imageView.site, a.imageView.agentID
	a.imageView.loading = true
	a.imageView.listErr = nil
	a.imageView.imgErr = nil
	a.imageView.fetching = ""
	a.imageView.notice = ""
	a.imageView.items = nil
	a.imageView.index = 0
	a.imageView.cache = map[string]cachedImage{}
	out := a.imageView.listed
	go func() {
		reqCtx, cancel := context.WithTimeout(ctx, imageLimit)
		defer cancel()
		items, err := where.listImages(reqCtx, agentID)
		select {
		case out <- imageListResult{gen: gen, agentID: agentID, items: items, err: err}:
		case <-ctx.Done():
		}
	}()
}

func (a *agent) onImagesListed(ctx context.Context, res imageListResult) {
	if !a.imageView.open || res.gen != a.imageView.gen || res.agentID != a.imageView.agentID {
		return
	}
	a.imageView.loading = false
	a.imageView.listErr = res.err
	a.imageView.items = res.items
	a.imageView.index = 0
	if res.err == nil && len(res.items) > 0 {
		a.ensureImageLoaded(ctx)
	}
}

func (a *agent) ensureImageLoaded(ctx context.Context) {
	if len(a.imageView.items) == 0 || a.imageView.index < 0 || a.imageView.index >= len(a.imageView.items) {
		return
	}
	meta := a.imageView.items[a.imageView.index]
	if _, ok := a.imageView.cache[meta.ID]; ok {
		a.imageView.fetching = ""
		a.imageView.imgErr = nil
		return
	}
	if a.imageView.fetching == meta.ID || a.imageView.site == nil {
		return
	}
	a.imageView.fetching = meta.ID
	a.imageView.imgErr = nil
	gen, where, agentID, imageID := a.imageView.gen, a.imageView.site, a.imageView.agentID, meta.ID
	out := a.imageView.fetched
	go func() {
		reqCtx, cancel := context.WithTimeout(ctx, imageLimit)
		defer cancel()
		raw, contentType, err := where.getImage(reqCtx, agentID, imageID)
		var img image.Image
		var cfg image.Config
		if err == nil {
			img, cfg, err = decodeImageBytes(raw)
		}
		res := imageDataResult{
			gen:         gen,
			agentID:     agentID,
			imageID:     imageID,
			raw:         raw,
			contentType: contentType,
			img:         img,
			width:       cfg.Width,
			height:      cfg.Height,
			err:         err,
		}
		select {
		case out <- res:
		case <-ctx.Done():
		}
	}()
}

func (a *agent) onImageFetched(res imageDataResult) {
	if !a.imageView.open || res.gen != a.imageView.gen || res.agentID != a.imageView.agentID {
		return
	}
	if a.imageView.fetching == res.imageID {
		a.imageView.fetching = ""
	}
	if res.err != nil {
		if len(a.imageView.items) > 0 && a.imageView.index < len(a.imageView.items) && a.imageView.items[a.imageView.index].ID == res.imageID {
			a.imageView.imgErr = res.err
		}
		return
	}
	if a.imageView.cache == nil {
		a.imageView.cache = map[string]cachedImage{}
	}
	a.imageView.cache[res.imageID] = cachedImage{
		raw:         res.raw,
		contentType: res.contentType,
		img:         res.img,
		width:       res.width,
		height:      res.height,
	}
	if len(a.imageView.items) > 0 && a.imageView.index < len(a.imageView.items) && a.imageView.items[a.imageView.index].ID == res.imageID {
		a.imageView.imgErr = nil
	}
}

// imageKey intercepts all keyboard and mouse tokens while the CLI popup is open
// so zero bytes ever reach the harness PTY or trip notifications blocked.
func (a *agent) imageKey(ctx context.Context, t token) {
	if t.mouse != nil {
		m := *t.mouse
		if m.press() && m.button&3 == 0 {
			if spot, ok := a.head.at(m); ok && spot.menu && spot.tile == imageTile {
				a.closeImagePopup()
				return
			}
			if spot, ok := a.head.at(m); ok && spot.menu && spot.tile == voiceTile {
				a.toggleVoice(ctx)
				return
			}
			if !a.imageView.rect.contains(m.column, m.row) {
				a.closeImagePopup()
			}
		}
		return
	}
	if t.key == "released" {
		return
	}
	a.imageView.notice = ""
	switch {
	case t.key == "f7" || t.key == "ctrl-f7" || t.key == "escape":
		a.closeImagePopup()
	case t.key == "f8" || t.key == "ctrl-f8":
		a.toggleVoice(ctx)
	case t.key == "left":
		if a.imageView.index > 0 {
			a.imageView.index--
			a.imageView.imgErr = nil
			a.ensureImageLoaded(ctx)
		}
	case t.key == "right":
		if a.imageView.index+1 < len(a.imageView.items) {
			a.imageView.index++
			a.imageView.imgErr = nil
			a.ensureImageLoaded(ctx)
		}
	case isKey(t.raw, 'r') || isKey(t.raw, 'R'):
		if a.crew != nil {
			where, agentID, label, pinned := a.crew.discussionTarget()
			if where == nil && !pinned {
				where = a.imageSite()
			}
			if where != nil && agentID != "" {
				a.imageView.site = where
				a.imageView.agentID = agentID
				a.imageView.pinned = pinned
				a.imageView.label = label
				a.fetchImageList(ctx)
			}
		} else if a.imageView.site != nil {
			a.fetchImageList(ctx)
		}
	case isKey(t.raw, 'o') || isKey(t.raw, 'O'):
		a.openCurrentImageExternal()
	}
}

// openExternalImage opens a local temporary image file on the workstation.
// Swapped in tests to avoid launching a desktop viewer.
var openExternalImage = openImageFile

func (a *agent) openCurrentImageExternal() {
	if len(a.imageView.items) == 0 || a.imageView.index < 0 || a.imageView.index >= len(a.imageView.items) {
		a.imageView.notice = "no image to open"
		return
	}
	meta := a.imageView.items[a.imageView.index]
	cached, ok := a.imageView.cache[meta.ID]
	if !ok || len(cached.raw) == 0 {
		a.imageView.notice = "image not loaded yet"
		return
	}
	ext := ".png"
	if cached.contentType == "image/jpeg" {
		ext = ".jpg"
	}
	f, err := os.CreateTemp("", "qits-image-*"+ext)
	if err != nil {
		a.imageView.notice = "cannot save temp image"
		return
	}
	path := f.Name()
	if err := os.Chmod(path, 0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		a.imageView.notice = "cannot secure temp image"
		return
	}
	if _, err := f.Write(cached.raw); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		a.imageView.notice = "cannot write temp image"
		return
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		a.imageView.notice = "cannot write temp image"
		return
	}
	a.imageTempFiles = append(a.imageTempFiles, path)
	var env platform.Env
	if a.call != nil && a.call.Platform != nil {
		env = a.call.Platform.Env
	}
	go openExternalImage(env, path)
	a.imageView.notice = "opened externally"
}

var imageOpenTimeout = 3 * time.Second

func isWSL(env platform.Env) bool {
	if strings.TrimSpace(env["WSL_DISTRO_NAME"]) != "" {
		return true
	}
	kernel, _ := os.ReadFile("/proc/version")
	return strings.Contains(strings.ToLower(string(kernel)), "microsoft")
}

// openImageFile opens a local image file with the platform's external viewer.
func openImageFile(env platform.Env, path string) {
	type cmdSpec struct {
		name string
		args func(p string) []string
	}
	var candidates []cmdSpec
	switch {
	case isWSL(env):
		candidates = []cmdSpec{
			{"wslview", func(p string) []string { return []string{p} }},
			{"cmd.exe", func(p string) []string {
				winPath := p
				if wp := program.Find(env, "wslpath"); wp != "" {
					if out, err := exec.Command(wp, "-w", p).Output(); err == nil {
						if trimmed := strings.TrimSpace(string(out)); trimmed != "" {
							winPath = trimmed
						}
					}
				}
				return []string{"/c", "start", "", winPath}
			}},
			{"xdg-open", func(p string) []string { return []string{p} }},
		}
	case runtime.GOOS == "darwin":
		candidates = []cmdSpec{
			{"open", func(p string) []string { return []string{p} }},
		}
	default:
		candidates = []cmdSpec{
			{"xdg-open", func(p string) []string { return []string{p} }},
		}
	}
	for _, cand := range candidates {
		bin := program.Find(env, cand.name)
		if bin == "" {
			continue
		}
		proc := exec.Command(bin, cand.args(path)...)
		proc.Env = program.Environ(env)
		if proc.Start() != nil {
			continue
		}
		ended := make(chan error, 1)
		go func() { ended <- proc.Wait() }()
		select {
		case err := <-ended:
			if err == nil {
				return
			}
		case <-time.After(imageOpenTimeout):
			return
		}
	}
}

// paintImagePopup renders the top bar and the framed CLI image popup without
// repainting harness rows behind it, keeping native graphics intact.
func (a *agent) paintImagePopup(headLines []string, width, height int, resized bool) {
	key := a.imageView.renderKey(width, height, len(headLines))
	redrawPopup := resized || key != a.imageView.lastKey

	var out strings.Builder
	out.WriteString("\x1b[?2026h\x1b[?25l")

	if redrawPopup {
		if a.imageView.deleteKitty || (a.imageView.nativeDrawn && a.imageView.nativeProtocol == protoKitty) {
			out.WriteString(kittyDeleteSequence())
			a.imageView.deleteKitty = false
			a.imageView.nativeDrawn = false
		} else if a.imageView.nativeDrawn {
			out.WriteString("\x1b[2J")
			a.screen.lines = nil
			a.imageView.nativeDrawn = false
		}
	}

	if len(a.screen.lines) < len(headLines) {
		a.screen.lines = make([]string, len(headLines))
	}
	for i, line := range headLines {
		if a.screen.lines[i] != line {
			fmt.Fprintf(&out, "\x1b[%d;1H%s", i+1, line)
			a.screen.lines[i] = line
		}
	}

	if redrawPopup {
		rect := computePopupRect(width, height, len(headLines))
		a.imageView.rect = rect
		frameStr, nativeSeq, nativeProto := a.imageView.renderFrame(rect)
		out.WriteString(frameStr)
		if nativeSeq != "" {
			out.WriteString(nativeSeq)
			a.imageView.nativeDrawn = true
			a.imageView.nativeProtocol = nativeProto
		}
		a.imageView.lastKey = key
	}

	out.WriteString("\x1b[?25l\x1b[?2026l")
	_, _ = io.WriteString(a.out, out.String())
}

// renderFrame builds the popup border, title, footer, and inner image/status
// content positioned at rect. For native graphics protocols it also returns the
// positioned native escape sequence to emit after the frame.
func (p *imagePopup) renderFrame(rect popupRect) (frame string, nativeSeq string, nativeProto imageProtocol) {
	innerCols := max(1, rect.width-2)
	innerRows := max(1, rect.height-2)
	borderStyle := imageBackdropBG + "\x1b[38;5;244m"
	titleStyle := imageBackdropBG + "\x1b[1;38;5;255m"
	footerStyle := imageBackdropBG + "\x1b[22;38;5;244m"

	var sb strings.Builder
	// Top border with title.
	title := clipped(p.titleText(), max(1, innerCols-4))
	titleFill := max(0, innerCols-3-cells(title))
	fmt.Fprintf(&sb, "\x1b[%d;%dH%s┌─ %s%s%s %s┐%s",
		rect.top, rect.left,
		borderStyle, titleStyle, title, borderStyle,
		strings.Repeat("─", titleFill), reset)

	// Prepare inner rows.
	blankInner := strings.Repeat(" ", innerCols)
	innerLines := make([]string, innerRows)
	for i := range innerLines {
		innerLines[i] = imageBackdropBG + blankInner
	}

	setMessage := func(tone string, lines ...string) {
		var wrappedLines []string
		maxW := max(8, innerCols-4)
		for _, l := range lines {
			if l == "" {
				continue
			}
			wrappedLines = append(wrappedLines, wrapped(l, maxW)...)
		}
		if len(wrappedLines) > innerRows {
			wrappedLines = wrappedLines[:innerRows]
		}
		startRow := max(0, (innerRows-len(wrappedLines))/2)
		for i, text := range wrappedLines {
			text = clipped(text, innerCols)
			padLeft := max(0, (innerCols-cells(text))/2)
			padRight := max(0, innerCols-padLeft-cells(text))
			innerLines[startRow+i] = imageBackdropBG + strings.Repeat(" ", padLeft) + tone + text + imageBackdropBG + strings.Repeat(" ", padRight)
		}
	}

	switch {
	case p.loading:
		setMessage(faint, "Loading submitted images…")
	case p.listErr != nil:
		setMessage(red, safetext.Line(p.listErr.Error()))
	case len(p.items) == 0:
		setMessage(faint, "No submitted images for this agent yet.", "Send a screenshot or paste an image (Ctrl-V), then press r to refresh.")
	default:
		meta := p.items[p.index]
		cached, ok := p.cache[meta.ID]
		switch {
		case p.imgErr != nil:
			setMessage(red, safetext.Line(p.imgErr.Error()))
		case !ok || cached.img == nil:
			setMessage(faint, "Loading image…")
		default:
			proto := p.protocol
			if proto != protoHalfblock {
				cols, rows := fitCells(cached.width, cached.height, innerCols, innerRows)
				imgRow := rect.top + 1 + max(0, (innerRows-rows)/2)
				imgCol := rect.left + 1 + max(0, (innerCols-cols)/2)
				var seq string
				switch proto {
				case protoKitty:
					if encoded, err := encodeKitty(cached.raw, cached.contentType, cached.img, cols, rows); err == nil {
						seq = fmt.Sprintf("\x1b[%d;%dH%s", imgRow, imgCol, encoded)
					} else {
						proto = protoHalfblock
					}
				case protoITerm2:
					seq = fmt.Sprintf("\x1b[%d;%dH%s", imgRow, imgCol, encodeITerm2(cached.raw, cols, rows))
				case protoSixel:
					if encoded := encodeSixel(cached.img, innerCols, innerRows); encoded != "" {
						seq = fmt.Sprintf("\x1b[%d;%dH%s", imgRow, imgCol, encoded)
					} else {
						proto = protoHalfblock
					}
				}
				if seq != "" {
					nativeSeq = seq
					nativeProto = proto
				}
			}
			if proto == protoHalfblock {
				hbLines, usedCols, usedRows := renderHalfblock(cached.img, innerCols, innerRows)
				startRow := max(0, (innerRows-usedRows)/2)
				padLeft := max(0, (innerCols-usedCols)/2)
				padRight := max(0, innerCols-padLeft-usedCols)
				leftPad := strings.Repeat(" ", padLeft)
				rightPad := strings.Repeat(" ", padRight)
				for i, l := range hbLines {
					if startRow+i >= innerRows {
						break
					}
					innerLines[startRow+i] = imageBackdropBG + leftPad + l + imageBackdropBG + rightPad
				}
			}
		}
	}

	for i, content := range innerLines {
		fmt.Fprintf(&sb, "\x1b[%d;%dH%s│%s%s│%s",
			rect.top+1+i, rect.left,
			borderStyle, content, borderStyle, reset)
	}

	// Bottom border with footer.
	footer := clipped(p.footerText(), max(1, innerCols-4))
	footerFill := max(0, innerCols-3-cells(footer))
	fmt.Fprintf(&sb, "\x1b[%d;%dH%s└─ %s%s%s %s┘%s",
		rect.top+rect.height-1, rect.left,
		borderStyle, footerStyle, footer, borderStyle,
		strings.Repeat("─", footerFill), reset)

	return sb.String(), nativeSeq, nativeProto
}
