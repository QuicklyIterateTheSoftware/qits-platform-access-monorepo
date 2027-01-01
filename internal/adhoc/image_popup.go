package adhoc

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// pitchPollEvery is how often the background watcher polls listImages on
// crew.discussionTarget() for newly arrived pitches. Swapped in tests.
var pitchPollEvery = lookEvery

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

type pitchDataResult struct {
	gen         int
	agentID     string
	imageID     string
	version     int
	raw         []byte
	contentType string
	img         image.Image
	width       int
	height      int
	err         error
}

type pitchPollResult struct {
	agentID string
	items   []agentImageMeta
	err     error
}

type popupRenderKey struct {
	width, height, headHeight int
	protocol                  imageProtocol
	pinned                    bool
	label                     string
	loading                   bool
	listErr                   string
	imgErr                    string
	pitchErr                  string
	count, index              int
	imageID                   string
	imgReady                  bool
	pitchCount, pitchIdx      int
	pitchVersion              int
	pitchNote                 string
	pitchReady                bool
	notice                    string
}

// imagePopup holds the CLI F7 image and pitch preview overlay state.
type imagePopup struct {
	open     bool
	agentID  string
	label    string
	pinned   bool
	site     site
	protocol imageProtocol

	gen           int
	loading       bool
	listErr       error
	items         []agentImageMeta
	index         int
	cache         map[string]cachedImage
	fetching      string
	imgErr        error
	pitchIdx      int
	pitchCache    map[string]cachedImage
	pitchFetching string
	pitchErr      error
	notice        string

	rect           popupRect
	lastKey        popupRenderKey
	nativeDrawn    bool
	nativeProtocol imageProtocol
	deleteKitty    bool
	needsClear     bool

	listed       chan imageListResult
	fetched      chan imageDataResult
	pitchFetched chan pitchDataResult
}

func pitchCacheKey(imageID string, version int) string {
	return fmt.Sprintf("%s#%d", imageID, version)
}

func (p *imagePopup) activePitch() (agentImagePitchMeta, int, int, bool) {
	if len(p.items) == 0 || p.index < 0 || p.index >= len(p.items) {
		return agentImagePitchMeta{}, 0, 0, false
	}
	pitches := p.items[p.index].Pitches
	if len(pitches) == 0 {
		return agentImagePitchMeta{}, 0, 0, false
	}
	idx := max(0, min(len(pitches)-1, p.pitchIdx))
	return pitches[idx], idx, len(pitches), true
}

func (p *imagePopup) resetPitchToLatest() {
	p.pitchErr = nil
	if len(p.items) == 0 || p.index < 0 || p.index >= len(p.items) {
		p.pitchIdx = 0
		return
	}
	n := len(p.items[p.index].Pitches)
	if n == 0 {
		p.pitchIdx = 0
		return
	}
	p.pitchIdx = n - 1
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
	if p.pitchErr != nil {
		k.pitchErr = p.pitchErr.Error()
	}
	if len(p.items) > 0 && p.index >= 0 && p.index < len(p.items) {
		k.imageID = p.items[p.index].ID
		_, k.imgReady = p.cache[k.imageID]
		if pitch, idx, total, ok := p.activePitch(); ok {
			k.pitchCount = total
			k.pitchIdx = idx
			k.pitchVersion = pitch.Version
			k.pitchNote = pitch.Note
			_, k.pitchReady = p.pitchCache[pitchCacheKey(k.imageID, pitch.Version)]
		}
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
	if _, _, _, hasPitch := p.activePitch(); hasPitch {
		base = "←/→ image · ↑/↓ pitch · o orig · p pitch · r refresh · Esc/F7 close"
	}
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

// pitchVersionsOf summarizes the highest pitch version per capture image.
func pitchVersionsOf(items []agentImageMeta) map[string]int {
	out := map[string]int{}
	for _, it := range items {
		latest := it.LatestPitchVersion
		for _, p := range it.Pitches {
			if p.Version > latest {
				latest = p.Version
			}
		}
		if latest > 0 {
			out[it.ID] = latest
		}
	}
	return out
}

func (a *agent) markPitchesSeen(agentID string, versions map[string]int) {
	if agentID == "" {
		return
	}
	if a.pitchBaselined == nil {
		a.pitchBaselined = map[string]bool{}
	}
	if a.pitchSeen == nil {
		a.pitchSeen = map[string]map[string]int{}
	}
	if a.pitchLatest == nil {
		a.pitchLatest = map[string]map[string]int{}
	}
	if a.pitchUnread == nil {
		a.pitchUnread = map[string]bool{}
	}
	copied := maps.Clone(versions)
	if copied == nil {
		copied = map[string]int{}
	}
	a.pitchBaselined[agentID] = true
	a.pitchSeen[agentID] = copied
	a.pitchLatest[agentID] = maps.Clone(copied)
	a.pitchUnread[agentID] = false
}

func (a *agent) clearPitchUnreadFor(agentID string) {
	if agentID == "" {
		return
	}
	if a.pitchUnread != nil {
		a.pitchUnread[agentID] = false
	}
	if latest, ok := a.pitchLatest[agentID]; ok {
		a.markPitchesSeen(agentID, latest)
	}
}

// hasUnreadPitch reports whether the current discussionTarget() has an unseen
// pitch waiting to be viewed in F7.
func (a *agent) hasUnreadPitch() bool {
	if a.crew == nil || len(a.pitchUnread) == 0 {
		return false
	}
	_, agentID, _, pinned := a.crew.discussionTarget()
	if agentID == "" || (!pinned && a.head.pending) {
		return false
	}
	return a.pitchUnread[agentID]
}

// maybePollPitches periodically checks listImages on crew.discussionTarget()
// to light up the fixed-width F7 tile in green when a newer pitch arrives, or
// live-refresh F7 if already open on that agent.
func (a *agent) maybePollPitches(ctx context.Context) {
	if a.crew == nil || a.pitchPollInFlight {
		return
	}
	if !a.pitchPolledAt.IsZero() && time.Since(a.pitchPolledAt) < pitchPollEvery {
		return
	}
	where, agentID, _, pinned := a.crew.discussionTarget()
	if where == nil && !pinned {
		where = a.imageSite()
	}
	if where == nil || agentID == "" || (!pinned && a.head.pending) {
		return
	}
	if a.pitchUnsupported[agentID] {
		return
	}
	if a.pitchCheck == nil {
		a.pitchCheck = make(chan pitchPollResult, 4)
	}
	a.pitchPollInFlight = true
	a.pitchPolledAt = time.Now()
	out := a.pitchCheck
	go func() {
		reqCtx, cancel := context.WithTimeout(ctx, imageLimit)
		defer cancel()
		items, err := where.listImages(reqCtx, agentID)
		select {
		case out <- pitchPollResult{agentID: agentID, items: items, err: err}:
		case <-ctx.Done():
		default:
		}
	}()
}

func (a *agent) onPitchesPolled(ctx context.Context, res pitchPollResult) {
	a.pitchPollInFlight = false
	if res.agentID == "" {
		return
	}
	if errors.Is(res.err, errImagesUnsupported) {
		if a.pitchUnsupported == nil {
			a.pitchUnsupported = map[string]bool{}
		}
		a.pitchUnsupported[res.agentID] = true
		return
	}
	if res.err != nil {
		return
	}
	versions := pitchVersionsOf(res.items)
	if a.pitchLatest == nil {
		a.pitchLatest = map[string]map[string]int{}
	}
	a.pitchLatest[res.agentID] = maps.Clone(versions)

	if a.imageView.open && a.imageView.agentID == res.agentID {
		a.markPitchesSeen(res.agentID, versions)
		a.refreshOpenPopupFromPoll(ctx, res.items)
		return
	}

	if !a.pitchBaselined[res.agentID] {
		a.markPitchesSeen(res.agentID, versions)
		return
	}

	seen := a.pitchSeen[res.agentID]
	for imgID, ver := range versions {
		if ver > seen[imgID] {
			if a.pitchUnread == nil {
				a.pitchUnread = map[string]bool{}
			}
			a.pitchUnread[res.agentID] = true
			break
		}
	}
}

// refreshOpenPopupFromPoll updates an already-open F7 popup cleanly when a
// background poll observes new captures or pitch versions without dropping
// cached PNGs.
func (a *agent) refreshOpenPopupFromPoll(ctx context.Context, items []agentImageMeta) {
	if !a.imageView.open || a.imageView.loading {
		return
	}
	var curID string
	var curPitchVer int
	wasAtLatestPitch := true
	if len(a.imageView.items) > 0 && a.imageView.index >= 0 && a.imageView.index < len(a.imageView.items) {
		cur := a.imageView.items[a.imageView.index]
		curID = cur.ID
		if p, idx, total, ok := a.imageView.activePitch(); ok {
			curPitchVer = p.Version
			wasAtLatestPitch = idx == total-1
		}
	}
	a.imageView.listErr = nil
	a.imageView.items = items
	if len(items) == 0 {
		a.imageView.index = 0
		a.imageView.pitchIdx = 0
		return
	}
	idx := 0
	if curID != "" {
		if found := slices.IndexFunc(items, func(it agentImageMeta) bool { return it.ID == curID }); found >= 0 {
			idx = found
		}
	}
	a.imageView.index = idx
	pitches := items[idx].Pitches
	switch {
	case len(pitches) == 0:
		a.imageView.pitchIdx = 0
	case wasAtLatestPitch || curPitchVer == 0:
		a.imageView.pitchIdx = len(pitches) - 1
	default:
		if pIdx := slices.IndexFunc(pitches, func(p agentImagePitchMeta) bool { return p.Version == curPitchVer }); pIdx >= 0 {
			a.imageView.pitchIdx = pIdx
		} else {
			a.imageView.pitchIdx = len(pitches) - 1
		}
	}
	a.ensureImageLoaded(ctx)
	a.ensurePitchLoaded(ctx)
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
		a.clearPitchUnreadFor(agentID)
		a.head.pitchNew = a.hasUnreadPitch()
		a.emitOSC("images", agentID)
		return
	}
	if a.imageView.open {
		a.closeImagePopup()
		return
	}
	a.clearPitchUnreadFor(agentID)
	a.head.pitchNew = a.hasUnreadPitch()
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
	if a.imageView.pitchFetched == nil {
		a.imageView.pitchFetched = make(chan pitchDataResult, 4)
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
	a.imageView.pitchIdx = 0
	a.imageView.pitchCache = map[string]cachedImage{}
	a.imageView.pitchFetching = ""
	a.imageView.pitchErr = nil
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
	a.imageView.pitchFetching = ""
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
	a.imageView.pitchErr = nil
	a.imageView.pitchFetching = ""
	a.imageView.notice = ""
	a.imageView.items = nil
	a.imageView.index = 0
	a.imageView.pitchIdx = 0
	a.imageView.cache = map[string]cachedImage{}
	a.imageView.pitchCache = map[string]cachedImage{}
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
	a.imageView.resetPitchToLatest()
	if res.err == nil {
		a.markPitchesSeen(res.agentID, pitchVersionsOf(res.items))
		a.head.pitchNew = a.hasUnreadPitch()
		if len(res.items) > 0 {
			a.ensureImageLoaded(ctx)
			a.ensurePitchLoaded(ctx)
		}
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

func (a *agent) ensurePitchLoaded(ctx context.Context) {
	pitch, _, _, ok := a.imageView.activePitch()
	if !ok {
		a.imageView.pitchFetching = ""
		a.imageView.pitchErr = nil
		return
	}
	meta := a.imageView.items[a.imageView.index]
	key := pitchCacheKey(meta.ID, pitch.Version)
	if _, cached := a.imageView.pitchCache[key]; cached {
		a.imageView.pitchFetching = ""
		a.imageView.pitchErr = nil
		return
	}
	if a.imageView.pitchFetching == key || a.imageView.site == nil {
		return
	}
	if a.imageView.pitchFetched == nil {
		a.imageView.pitchFetched = make(chan pitchDataResult, 4)
	}
	a.imageView.pitchFetching = key
	a.imageView.pitchErr = nil
	gen, where, agentID, imageID, version := a.imageView.gen, a.imageView.site, a.imageView.agentID, meta.ID, pitch.Version
	out := a.imageView.pitchFetched
	go func() {
		reqCtx, cancel := context.WithTimeout(ctx, imageLimit)
		defer cancel()
		raw, contentType, err := where.getPitchImage(reqCtx, agentID, imageID, version)
		var img image.Image
		var cfg image.Config
		if err == nil {
			img, cfg, err = decodeImageBytes(raw)
		}
		res := pitchDataResult{
			gen:         gen,
			agentID:     agentID,
			imageID:     imageID,
			version:     version,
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

func (a *agent) onPitchImageFetched(res pitchDataResult) {
	if !a.imageView.open || res.gen != a.imageView.gen || res.agentID != a.imageView.agentID {
		return
	}
	key := pitchCacheKey(res.imageID, res.version)
	if a.imageView.pitchFetching == key {
		a.imageView.pitchFetching = ""
	}
	isCurrent := func() bool {
		if len(a.imageView.items) == 0 || a.imageView.index < 0 || a.imageView.index >= len(a.imageView.items) {
			return false
		}
		if a.imageView.items[a.imageView.index].ID != res.imageID {
			return false
		}
		p, _, _, ok := a.imageView.activePitch()
		return ok && p.Version == res.version
	}
	if res.err != nil {
		if isCurrent() {
			a.imageView.pitchErr = res.err
		}
		return
	}
	if a.imageView.pitchCache == nil {
		a.imageView.pitchCache = map[string]cachedImage{}
	}
	a.imageView.pitchCache[key] = cachedImage{
		raw:         res.raw,
		contentType: res.contentType,
		img:         res.img,
		width:       res.width,
		height:      res.height,
	}
	if isCurrent() {
		a.imageView.pitchErr = nil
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
			a.imageView.resetPitchToLatest()
			a.ensureImageLoaded(ctx)
			a.ensurePitchLoaded(ctx)
		}
	case t.key == "right":
		if a.imageView.index+1 < len(a.imageView.items) {
			a.imageView.index++
			a.imageView.imgErr = nil
			a.imageView.resetPitchToLatest()
			a.ensureImageLoaded(ctx)
			a.ensurePitchLoaded(ctx)
		}
	case t.key == "up" || isKey(t.raw, '['):
		if _, idx, _, ok := a.imageView.activePitch(); ok && idx > 0 {
			a.imageView.pitchIdx = idx - 1
			a.imageView.pitchErr = nil
			a.ensurePitchLoaded(ctx)
		}
	case t.key == "down" || isKey(t.raw, ']'):
		if _, idx, total, ok := a.imageView.activePitch(); ok && idx+1 < total {
			a.imageView.pitchIdx = idx + 1
			a.imageView.pitchErr = nil
			a.ensurePitchLoaded(ctx)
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
	case isKey(t.raw, 'p') || isKey(t.raw, 'P'):
		a.openCurrentPitchExternal()
	}
}

// openExternalImage opens a local temporary image file on the workstation.
// Swapped in tests to avoid launching a desktop viewer.
var openExternalImage = openImageFile

func (a *agent) openImageBytesExternal(prefix string, cached cachedImage, successNotice string) {
	ext := ".png"
	if cached.contentType == "image/jpeg" {
		ext = ".jpg"
	}
	f, err := os.CreateTemp("", prefix+"*"+ext)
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
	a.imageView.notice = successNotice
}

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
	a.openImageBytesExternal("qits-image-", cached, "opened externally")
}

func (a *agent) openCurrentPitchExternal() {
	pitch, _, _, ok := a.imageView.activePitch()
	if !ok {
		a.imageView.notice = "no pitch to open"
		return
	}
	meta := a.imageView.items[a.imageView.index]
	cached, ok := a.imageView.pitchCache[pitchCacheKey(meta.ID, pitch.Version)]
	if !ok || len(cached.raw) == 0 {
		a.imageView.notice = "pitch not loaded yet"
		return
	}
	a.openImageBytesExternal(fmt.Sprintf("qits-pitch-v%d-", pitch.Version), cached, fmt.Sprintf("opened pitch v%d", pitch.Version))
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
// content positioned at rect. When the active capture has pitches, it stacks
// Original on top and Proposed directly below it.
func (p *imagePopup) renderFrame(rect popupRect) (frame string, nativeSeq string, nativeProto imageProtocol) {
	innerCols := max(1, rect.width-2)
	innerRows := max(1, rect.height-2)
	borderStyle := imageBackdropBG + "\x1b[38;5;244m"
	titleStyle := imageBackdropBG + "\x1b[1;38;5;255m"
	footerStyle := imageBackdropBG + "\x1b[22;38;5;244m"
	paneHeaderStyle := imageBackdropBG + "\x1b[1;38;5;252m"
	dividerRuleStyle := imageBackdropBG + "\x1b[38;5;240m"
	proposedStyle := imageBackdropBG + "\x1b[1;38;5;114m"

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

	setMessageIn := func(fromRow, paneRows int, tone string, lines ...string) {
		if paneRows <= 0 || fromRow < 0 || fromRow >= innerRows {
			return
		}
		paneRows = min(paneRows, innerRows-fromRow)
		var wrappedLines []string
		maxW := max(8, innerCols-4)
		for _, l := range lines {
			if l == "" {
				continue
			}
			wrappedLines = append(wrappedLines, wrapped(l, maxW)...)
		}
		if len(wrappedLines) > paneRows {
			wrappedLines = wrappedLines[:paneRows]
		}
		startRow := fromRow + max(0, (paneRows-len(wrappedLines))/2)
		for i, text := range wrappedLines {
			text = clipped(text, innerCols)
			padLeft := max(0, (innerCols-cells(text))/2)
			padRight := max(0, innerCols-padLeft-cells(text))
			innerLines[startRow+i] = imageBackdropBG + strings.Repeat(" ", padLeft) + tone + text + imageBackdropBG + strings.Repeat(" ", padRight)
		}
	}

	var nativeParts strings.Builder
	renderImageIn := func(kittyID int, cached cachedImage, fromRow, paneRows int) {
		if paneRows <= 0 || fromRow < 0 || fromRow >= innerRows || cached.img == nil {
			return
		}
		paneRows = min(paneRows, innerRows-fromRow)
		proto := p.protocol
		if proto != protoHalfblock {
			cols, rows := fitCells(cached.width, cached.height, innerCols, paneRows)
			imgRow := rect.top + 1 + fromRow + max(0, (paneRows-rows)/2)
			imgCol := rect.left + 1 + max(0, (innerCols-cols)/2)
			var seq string
			switch proto {
			case protoKitty:
				if encoded, err := encodeKittyWithID(kittyID, cached.raw, cached.contentType, cached.img, cols, rows); err == nil {
					seq = fmt.Sprintf("\x1b[%d;%dH%s", imgRow, imgCol, encoded)
				} else {
					proto = protoHalfblock
				}
			case protoITerm2:
				seq = fmt.Sprintf("\x1b[%d;%dH%s", imgRow, imgCol, encodeITerm2(cached.raw, cols, rows))
			case protoSixel:
				if encoded := encodeSixel(cached.img, innerCols, paneRows); encoded != "" {
					seq = fmt.Sprintf("\x1b[%d;%dH%s", imgRow, imgCol, encoded)
				} else {
					proto = protoHalfblock
				}
			}
			if seq != "" {
				nativeParts.WriteString(seq)
				nativeProto = proto
			}
		}
		if proto == protoHalfblock {
			hbLines, usedCols, usedRows := renderHalfblock(cached.img, innerCols, paneRows)
			startRow := fromRow + max(0, (paneRows-usedRows)/2)
			padLeft := max(0, (innerCols-usedCols)/2)
			padRight := max(0, innerCols-padLeft-usedCols)
			leftPad := strings.Repeat(" ", padLeft)
			rightPad := strings.Repeat(" ", padRight)
			for i, l := range hbLines {
				if startRow+i >= fromRow+paneRows {
					break
				}
				innerLines[startRow+i] = imageBackdropBG + leftPad + l + imageBackdropBG + rightPad
			}
		}
	}

	switch {
	case p.loading:
		setMessageIn(0, innerRows, faint, "Loading submitted images…")
	case p.listErr != nil:
		setMessageIn(0, innerRows, red, safetext.Line(p.listErr.Error()))
	case len(p.items) == 0:
		setMessageIn(0, innerRows, faint, "No submitted images for this agent yet.", "Send a screenshot or paste an image (Ctrl-V), then press r to refresh.")
	default:
		meta := p.items[p.index]
		cached, origOK := p.cache[meta.ID]
		pitch, pitchIdx, pitchTotal, hasPitch := p.activePitch()

		if !hasPitch || innerRows < 4 {
			switch {
			case p.imgErr != nil:
				setMessageIn(0, innerRows, red, safetext.Line(p.imgErr.Error()))
			case !origOK || cached.img == nil:
				setMessageIn(0, innerRows, faint, "Loading image…")
			default:
				renderImageIn(kittyImageID, cached, 0, innerRows)
			}
		} else {
			availImgRows := innerRows - 2
			topRows := availImgRows / 2
			botRows := availImgRows - topRows

			// Row 0: Original header.
			origLabel := "Original"
			w, h := meta.Width, meta.Height
			if origOK && (w <= 0 || h <= 0) {
				w, h = cached.width, cached.height
			}
			if w > 0 && h > 0 {
				origLabel = fmt.Sprintf("Original · %d×%d", w, h)
			}
			origText := clipped(" "+origLabel, innerCols)
			origPad := max(0, innerCols-cells(origText))
			innerLines[0] = paneHeaderStyle + origText + imageBackdropBG + strings.Repeat(" ", origPad)

			// Top pane: Original image.
			switch {
			case p.imgErr != nil:
				setMessageIn(1, topRows, red, safetext.Line(p.imgErr.Error()))
			case !origOK || cached.img == nil:
				setMessageIn(1, topRows, faint, "Loading image…")
			default:
				renderImageIn(kittyImageID, cached, 1, topRows)
			}

			// Middle bar: ── Proposed · vK/N · note · time ──
			propParts := []string{fmt.Sprintf("Proposed · v%d/%d", pitchIdx+1, pitchTotal)}
			if pitch.Version > 0 && pitch.Version != pitchIdx+1 {
				propParts[0] = fmt.Sprintf("Proposed · v%d (%d/%d)", pitch.Version, pitchIdx+1, pitchTotal)
			}
			if note := strings.TrimSpace(safetext.Line(pitch.Note)); note != "" {
				propParts = append(propParts, note)
			}
			if !pitch.CreatedAt.IsZero() {
				propParts = append(propParts, pitch.CreatedAt.Local().Format("15:04:05"))
			}
			propLabel := clipped(strings.Join(propParts, " · "), max(1, innerCols-6))
			fill := max(0, innerCols-4-cells(propLabel))
			innerLines[1+topRows] = dividerRuleStyle + "── " + proposedStyle + propLabel + dividerRuleStyle + " " + strings.Repeat("─", fill)

			// Bottom pane: Proposed pitch PNG.
			botStart := 2 + topRows
			pCached, pitchOK := p.pitchCache[pitchCacheKey(meta.ID, pitch.Version)]
			switch {
			case p.pitchErr != nil:
				setMessageIn(botStart, botRows, red, safetext.Line(p.pitchErr.Error()))
			case !pitchOK || pCached.img == nil:
				setMessageIn(botStart, botRows, faint, fmt.Sprintf("Loading pitch v%d…", pitch.Version))
			default:
				renderImageIn(kittyPitchImageID, pCached, botStart, botRows)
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

	return sb.String(), nativeParts.String(), nativeProto
}
