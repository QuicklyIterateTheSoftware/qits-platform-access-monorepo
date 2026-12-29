package adhoc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-integrations-golib/workspacefill"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/network"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// An ad-hoc workspace is one container on this machine. Its mounts, port and
// network are written down here and nowhere else.

const (
	daemonPort      = "13338/tcp"
	workspaceFolder = "/workspace"
	labelWorkspace  = "eu.wohlben.qits.adhoc.workspace"
	labelLease      = "eu.wohlben.qits.adhoc.lease"
	labelPlatform   = "eu.wohlben.qits.adhoc.platform"
	// companionHost is the companion's name in the container.
	companionHost = "qits-companion"
	companionPort = "47813"
	leastMemory   = 512 << 20
)

// prefix begins the names of the containers and volumes. A test build has its own.
var prefix = network.AdHoc

var (
	waitReport    = time.Minute
	waitRetry     = 15 * time.Second
	waitLook      = 5 * time.Second
	waitRenew     = time.Minute // between two tries
	waitLock      = 50 * time.Millisecond
	lateLock      = 2 * time.Second // then the person hears of the wait
	graceOfLeases = 5 * time.Minute // a longer silence is a reason for the end
)

// workspace is an ad-hoc workspace of this machine.
type workspace struct {
	engine          *engine
	lease           lease
	env             platform.Env
	folder          string // of the files about all workspaces
	id              string // the platform's label, such as ws-7
	key             string // the local key: <id>-<platform hash>, or <id> for older workspaces
	platform        string // canonical workspaces base URL of the owning platform
	name            string // of the container
	legacyAmbiguous bool   // <id>.json exists without platform or matching registry filler

	uid, gid int
	daemon   daemon
	has      extras
	refill   bool // the person knows that the files are gone, and wants new ones

	// For the replacement of an outdated daemon; nil replaces nothing.
	call *handwritten.Call
	all  workspaces
}

// kept is what this machine keeps of a workspace. There is no secret in it.
type kept struct {
	Platform  string `json:"platform,omitempty"`  // canonical workspaces base URL of the owning platform
	Workspace string `json:"workspace,omitempty"` // the platform's label, such as ws-7
	Lease     string `json:"lease"`
	Login     string `json:"login,omitempty"`     // the mark of the Claude login that the container has
	AgyLogin  string `json:"agyLogin,omitempty"`  // the mark of the Antigravity login that the container has
	Companion string `json:"companion,omitempty"` // its address, when the container needs it
	Uid       int    `json:"uid"`
	Gid       int    `json:"gid"`
	extras
	Memory int64  `json:"memory,omitempty"` // the limit the person asked for; 0 is the platform's
	Ended  string `json:"ended,omitempty"`  // why there is no container

	// Filler is the image that can work on the workspace's directory; "" when
	// the files are in a volume of Docker's own.
	Filler string `json:"filler,omitempty"`
	// Filled says that the directory was complete once: if it is gone, so is work.
	Filled bool `json:"filled,omitempty"`

	// The platform was asked for the next lease. Whoever holds the workspace
	// when this one ends goes on with that: the terminal that asked may be closed.
	Replacing bool `json:"replacing,omitempty"`
}

var workspaceForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// platformID is the canonical workspaces service URL that identifies a platform
// on this machine.
func platformID(p *platform.Platform) (string, error) {
	if p == nil {
		return "", failure.Failedf("No platform is configured.")
	}
	base, err := p.Base("workspaces")
	if err != nil {
		return "", err
	}
	base = strings.TrimSpace(base)
	at, err := url.Parse(base)
	if err != nil || at.Scheme == "" || at.Host == "" {
		return strings.TrimRight(base, "/"), nil
	}
	return strings.ToLower(at.Scheme) + "://" + strings.ToLower(at.Host) + strings.TrimRight(at.Path, "/"), nil
}

// scopedKey is the local key of a workspace on that platform.
func scopedKey(id, plat string) string {
	sum := sha256.Sum256([]byte(plat))
	return fmt.Sprintf("%s-%x", id, sum[:6])
}

func registryHost(p *platform.Platform) string {
	if p == nil {
		return ""
	}
	registry, err := p.Base("registry")
	if err != nil {
		return ""
	}
	at, err := url.Parse(registry)
	if err != nil {
		return ""
	}
	return strings.ToLower(at.Host)
}

func imageHost(image string) string {
	host, rest, ok := strings.Cut(image, "/")
	if !ok || rest == "" {
		return ""
	}
	return strings.ToLower(host)
}

func fromRegistry(image, regHost string) bool {
	host := imageHost(image)
	return host != "" && regHost != "" && host == regHost
}

type legacyOwner int

const (
	legacyOther legacyOwner = iota
	legacyOurs
	legacyUnknown
)

// legacyOwnership classifies an existing <id>.json record that predates
// platform-scoped keys:
//   - legacyOurs: belongs to this platform (matching Platform, matching
//     registry Filler regardless of Lease/Ended, or matching active Lease).
//   - legacyOther: belongs to another platform (different Platform, or Filler
//     from a different registry).
//   - legacyUnknown: no Platform, Filler does not identify a registry (or this
//     platform has no registry URL), and Lease does not match leaseID.
func legacyOwnership(leg kept, plat, regHost, leaseID string) legacyOwner {
	if leg.Platform != "" {
		if leg.Platform == plat {
			return legacyOurs
		}
		return legacyOther
	}
	if host := imageHost(leg.Filler); host != "" && regHost != "" {
		if host == regHost {
			return legacyOurs
		}
		return legacyOther
	}
	if leaseID != "" && leg.Lease == leaseID {
		return legacyOurs
	}
	return legacyUnknown
}

func workspaceOf(p *platform.Platform, e *engine, s store, id, leaseID string) (*workspace, error) {
	if !workspaceForm.MatchString(id) {
		return nil, failure.Failedf("qits-workspaces gave an unusable workspace id.")
	}
	plat, err := platformID(p)
	if err != nil {
		return nil, err
	}
	folder := filepath.Join(string(s), "workspaces")
	key := scopedKey(id, plat)
	ambiguous := false
	if _, err := os.Stat(filepath.Join(folder, key+".json")); err != nil {
		if raw, err := os.ReadFile(filepath.Join(folder, id+".json")); err == nil {
			var leg kept
			if json.Unmarshal(raw, &leg) == nil {
				switch legacyOwnership(leg, plat, registryHost(p), leaseID) {
				case legacyOurs:
					key = id
				case legacyUnknown:
					ambiguous = true
				}
			} else {
				ambiguous = true
			}
		}
	}
	w, err := newWorkspace(p, e, s, id, leaseID, key, plat)
	if err == nil {
		w.legacyAmbiguous = ambiguous
	}
	return w, err
}

// workspaceScoped always uses the platform-scoped local key, for a brand-new
// workspace that must never adopt a legacy record or volume.
func workspaceScoped(p *platform.Platform, e *engine, s store, id, leaseID string) (*workspace, error) {
	if !workspaceForm.MatchString(id) {
		return nil, failure.Failedf("qits-workspaces gave an unusable workspace id.")
	}
	plat, err := platformID(p)
	if err != nil {
		return nil, err
	}
	return newWorkspace(p, e, s, id, leaseID, scopedKey(id, plat), plat)
}

// workspaceWithKey opens the workspace at an exact local record key (either its
// scoped key or its legacy label).
func workspaceWithKey(p *platform.Platform, e *engine, s store, id, leaseID, key string) (*workspace, error) {
	if !workspaceForm.MatchString(id) {
		return nil, failure.Failedf("qits-workspaces gave an unusable workspace id.")
	}
	plat, err := platformID(p)
	if err != nil {
		return nil, err
	}
	if key != id && key != scopedKey(id, plat) {
		return nil, failure.Failedf("qits-workspaces gave an unusable workspace id.")
	}
	return newWorkspace(p, e, s, id, leaseID, key, plat)
}

func newWorkspace(p *platform.Platform, e *engine, s store, id, leaseID, key, plat string) (*workspace, error) {
	folder := filepath.Join(string(s), "workspaces")
	if err := private.Folder(folder); err != nil {
		return nil, failure.Failedf("Cannot use %s: %v", folder, err)
	}
	claimant, err := claimantOf(string(s))
	if err != nil {
		return nil, err
	}
	return &workspace{engine: e, lease: lease{p, leaseID, claimant, hostname()}, env: p.Env, folder: folder, id: id, key: key, platform: plat, name: prefix + key}, nil
}

func (w *workspace) file(kind string) string { return filepath.Join(w.folder, w.key+kind) }
func (w *workspace) dir() string             { return workspacefill.Directory(w.key) }

// startLock is for whoever starts or ends the container. The wait for another
// process ends with the context.
func (w *workspace) startLock(ctx context.Context) (*private.Lock, error) {
	return w.startLockSaying(ctx, func() {})
}

// startLockSaying calls late once when the wait is long.
func (w *workspace) startLockSaying(ctx context.Context, late func()) (*private.Lock, error) {
	since, said := time.Now(), false
	for {
		lock, err := private.TryAcquire(w.file(".start.lock"))
		if lock != nil || err != nil {
			return lock, err
		}
		if !said && time.Since(since) > lateLock {
			said = true
			late()
		}
		if pause(ctx, waitLock); ctx.Err() != nil {
			return nil, errors.New("another process has had it all the time")
		}
	}
}

func (w *workspace) about() (a kept) {
	raw, _ := os.ReadFile(w.file(".json"))
	_ = json.Unmarshal(raw, &a)
	return a
}

// readAbout reads and parses the workspace's local record. ok is false when the
// file is missing, unreadable, or damaged JSON.
func (w *workspace) readAbout() (a kept, exists, ok bool) {
	raw, err := os.ReadFile(w.file(".json"))
	if err != nil {
		return kept{}, !errors.Is(err, fs.ErrNotExist), false
	}
	if json.Unmarshal(raw, &a) != nil {
		return kept{}, true, false
	}
	return a, true, true
}

// recorded says whether this machine keeps a record of the workspace.
func (w *workspace) recorded() bool { _, exists, _ := w.readAbout(); return exists }

func (w *workspace) keep(a kept) error {
	if a.Platform == "" {
		a.Platform = w.platform
	}
	if a.Workspace == "" {
		a.Workspace = w.id
	}
	raw, err := json.Marshal(a)
	if err == nil {
		err = private.Write(w.file(".json"), raw)
	}
	return err
}

func (w *workspace) filesVolume() string { return w.name + "-files" }
func (w *workspace) homeVolume() string  { return w.name + "-home" }

// body is the container. All of the spec that gets into it is the image, the
// environment, the user and the limits.
func (w *workspace) body(s *spec, companion string) map[string]any {
	env := maps.Clone(s.env)
	env["CLAUDE_CONFIG_DIR"] = claudeFolder
	delete(env, "HOME") // the image's
	host := map[string]any{
		"Mounts": []any{
			map[string]any{"Type": "volume", "Source": w.filesVolume(), "Target": workspaceFolder},
			map[string]any{"Type": "volume", "Source": w.homeVolume(), "Target": claudeHome},
		},
		"PortBindings":  map[string]any{daemonPort: []any{map[string]string{"HostIp": "127.0.0.1", "HostPort": ""}}},
		"NetworkMode":   "bridge",
		"RestartPolicy": map[string]string{"Name": "no"},
		"Init":          true,
		"Privileged":    false,
		"Memory":        s.memory, "MemorySwap": s.swap, "NanoCpus": s.cpus, "OomScoreAdj": s.oomScore,
		// As the platform's workspaces have (qits-5442): the test databases of
		// pgtest live there. A bound, not a share: what is used counts towards
		// the memory limit.
		"ShmSize": 1 << 30,
	}
	if s.pids > 0 {
		host["PidsLimit"] = s.pids
	}
	if companion != "" {
		env["QITS_NETWORK_ACCESS_PROXY"] = companionHost + ":" + companionPort
		host["ExtraHosts"] = []string{companionHost + ":" + companion}
	} else {
		delete(env, "QITS_NETWORK_ACCESS_PROXY")
	}
	w.addExtras(host)
	list := make([]string, 0, len(env))
	for _, name := range slices.Sorted(maps.Keys(env)) {
		list = append(list, name+"="+env[name])
	}
	return map[string]any{
		"Image": s.image, "User": fmt.Sprintf("%d:%d", s.uid, s.gid), "Env": list,
		"Labels":       map[string]string{labelWorkspace: w.id, labelLease: w.lease.id, labelPlatform: w.platform},
		"ExposedPorts": map[string]any{daemonPort: map[string]any{}},
		"HostConfig":   host,
	}
}

// otherContainer says whether this container belongs to another platform.
func (w *workspace) otherContainer(found *inspected) bool {
	if found == nil {
		return false
	}
	if p := found.Config.Labels[labelPlatform]; p != "" {
		return p != w.platform
	}
	if reg := registryHost(w.lease.p); reg != "" && found.Config.Image != "" && !fromRegistry(found.Config.Image, reg) {
		return true
	}
	return false
}

// otherVolume says whether this volume belongs to another platform.
func (w *workspace) otherVolume(labels map[string]string) bool {
	p := labels[labelPlatform]
	return p != "" && p != w.platform
}

// here says whether this machine has the workspace's files, or tried to start
// it.
func (w *workspace) here(ctx context.Context) (bool, error) {
	if a := w.about(); a.Lease != "" && (a.Platform == "" || a.Platform == w.platform) {
		return true, nil
	}
	there, _, labels, err := w.engine.volume(ctx, w.filesVolume())
	if err != nil {
		return false, failure.Failedf("Cannot look for the files of workspace %s: %v", w.id, err)
	}
	if there && w.otherVolume(labels) {
		return false, nil
	}
	return there, nil
}

// resolveLegacy tries to determine whether an ambiguous older <id>.json record
// (one without Platform or a registry-identifying Filler) belongs to this
// platform or another. It checks any existing legacy container/volume labels
// and, if still unknown, asks this platform whether the record's old lease was
// its own. When proven to be this platform's, w adopts the legacy key so its
// existing files and plain Docker volumes are reused; when proven to be
// another platform's, legacyAmbiguous is cleared so w uses its scoped key.
// Otherwise legacyAmbiguous stays true and checkLegacyAmbiguous refuses.
func (w *workspace) resolveLegacy(ctx context.Context) {
	if !w.legacyAmbiguous {
		return
	}
	legacyState := filepath.Join(w.folder, w.id+".json")
	raw, err := os.ReadFile(legacyState)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			w.legacyAmbiguous = false
		}
		return
	}
	var leg kept
	if json.Unmarshal(raw, &leg) != nil {
		return
	}
	regHost := registryHost(w.lease.p)
	switch legacyOwnership(leg, w.platform, regHost, w.lease.id) {
	case legacyOurs:
		w.adoptLegacy()
		return
	case legacyOther:
		w.legacyAmbiguous = false
		return
	}
	if w.engine != nil {
		if found, err := w.engine.inspect(ctx, prefix+w.id); err == nil && found != nil {
			if p := found.Config.Labels[labelPlatform]; p != "" {
				if p == w.platform {
					w.adoptLegacy()
				} else {
					w.legacyAmbiguous = false
				}
				return
			}
			if regHost != "" && found.Config.Image != "" {
				if fromRegistry(found.Config.Image, regHost) {
					w.adoptLegacy()
				} else {
					w.legacyAmbiguous = false
				}
				return
			}
		}
		if there, _, labels, err := w.engine.volume(ctx, prefix+w.id+"-files"); err == nil && there {
			if p := labels[labelPlatform]; p != "" {
				if p == w.platform {
					w.adoptLegacy()
				} else {
					w.legacyAmbiguous = false
				}
				return
			}
		}
	}
	if leg.Lease != "" && w.lease.p != nil && w.lease.claimant != "" {
		if w.leaseBelongsToPlatform(ctx, leg.Lease) {
			w.adoptLegacy()
		}
	}
}

func (w *workspace) adoptLegacy() {
	w.key = w.id
	w.name = prefix + w.id
	w.legacyAmbiguous = false
}

// leaseBelongsToPlatform asks this platform whether oldLease was issued by it
// to this leader (and to this installation while still live). For an ended
// lease (such as after a reboot or stop), qits-workspaces answers 410
// LEASE_ENDED without mutating state; another platform answers 404
// NO_SUCH_LEASE.
func (w *workspace) leaseBelongsToPlatform(ctx context.Context, oldLease string) bool {
	probeCtx, end := context.WithTimeout(ctx, askLimit)
	defer end()
	probe := lease{p: w.lease.p, id: oldLease, claimant: w.lease.claimant, host: w.lease.host}
	s, err := probe.claim(probeCtx)
	switch codeOf(err) {
	case codeEnded, codeEnding, codeNotRunning:
		return true
	}
	return err == nil && s != nil && w.allowed(s) == nil
}

func (w *workspace) legacyAmbiguousError(legacyState, where string, isVolume bool) error {
	legacyVol := prefix + w.id + "-files"
	legacyHome := prefix + w.id + "-home"
	what := "files in " + where
	remove := fmt.Sprintf("remove %s, any Docker volumes (%s, %s), and %s", legacyState, legacyVol, legacyHome, where)
	if isVolume {
		what = "a Docker volume " + where
		remove = fmt.Sprintf("remove %s and run `docker volume rm %s %s`", legacyState, legacyVol, legacyHome)
	}
	return failure.Failedf("Workspace %s has an older record (%s) and %s, and qits cannot tell which platform they belong to. Nothing was started, so nothing is filled in its place. You can go on in these ways:\n"+
		"  - If they belong to another platform, restore workspace %s there first so qits records its platform.\n"+
		"  - If they belong to this platform, add `\"platform\": %q` to %s and try again.\n"+
		"  - If you no longer need them (inspect or back up the files first), %s.",
		w.id, legacyState, what, w.id, w.platform, legacyState, remove)
}

// checkLegacyAmbiguous refuses to silently proceed with a new scoped workspace
// when an older <id>.json record exists whose owning platform cannot be told
// and old files are still on this machine.
func (w *workspace) checkLegacyAmbiguous(ctx context.Context, image string) error {
	if !w.legacyAmbiguous {
		return nil
	}
	if found, err := w.engine.inspect(ctx, prefix+w.id); err == nil && w.otherContainer(found) {
		return nil
	}
	legacyState := filepath.Join(w.folder, w.id+".json")
	legacyVol := prefix + w.id + "-files"
	there, path, labels, err := w.engine.volume(ctx, legacyVol)
	if err != nil {
		return failure.Failedf("Cannot look for the files of workspace %s: %v", w.id, err)
	}
	if there && w.otherVolume(labels) {
		return nil
	}
	if there {
		if path != "" {
			return w.legacyAmbiguousError(legacyState, path, false)
		}
		return w.legacyAmbiguousError(legacyState, legacyVol, true)
	}
	var leg kept
	if raw, err := os.ReadFile(legacyState); err == nil {
		_ = json.Unmarshal(raw, &leg)
	}
	legacyDir := workspacefill.Directory(w.id)
	probeImage := image
	if probeImage == "" && leg.Filler != "" {
		if has, err := w.engine.hasImage(ctx, leg.Filler); err == nil && has {
			probeImage = leg.Filler
		}
	}
	if probeImage == "" {
		if mirror, err := w.engine.mirrorImage(ctx); err == nil && mirror != "" {
			probeImage = mirror
		}
	}
	if probeImage != "" {
		_, _, err := w.engine.asRoot(ctx, helperLimit, w.name+"-look", probeImage, []any{directory("", legacyDir, "/files", true)}, "true")
		switch {
		case err == nil:
			return w.legacyAmbiguousError(legacyState, legacyDir, false)
		case !errors.Is(err, errNoDirectory):
			return failure.Failedf("Cannot look for the files of workspace %s: %v", w.id, err)
		default:
			return nil
		}
	}
	if leg.Filled {
		return w.legacyAmbiguousError(legacyState, legacyDir, false)
	}
	return nil
}

// clearOwned removes all that this machine has of a workspace that this
// platform just deleted, when this machine's copy belongs to this platform.
// It says whether this machine had anything of it to clear.
func (w *workspace) clearOwned(ctx context.Context) (bool, error) {
	if w.key != w.id {
		cleared, err := w.clearScoped(ctx)
		if cleared || err != nil || !w.legacyAmbiguous {
			return cleared, err
		}
		leg := *w
		leg.key = w.id
		leg.name = prefix + w.id
		leg.legacyAmbiguous = false
		return leg.clearLegacy(ctx)
	}
	return w.clearLegacy(ctx)
}

func (w *workspace) clearScoped(ctx context.Context) (bool, error) {
	lock, err := w.startLock(ctx)
	if err != nil {
		return false, failure.Failedf("Cannot lock workspace %s: %v", w.id, err)
	}
	defer lock.Release()
	a, exists, ok := w.readAbout()
	if exists {
		if !ok {
			return false, nil
		}
		switch {
		case a.Platform != "":
			if a.Platform != w.platform || (a.Lease == "" && a.Filler == "") {
				return false, nil
			}
		default:
			if a.Lease == "" || w.lease.id == "" || a.Lease != w.lease.id {
				return false, nil
			}
		}
		return w.clearLocked(ctx)
	}
	there, _, labels, err := w.engine.volume(ctx, w.filesVolume())
	if err != nil {
		return false, failure.Failedf("Cannot look for the files of workspace %s: %v", w.id, err)
	}
	// Without a record, only delete a volume explicitly labeled for this platform.
	if !there || labels[labelPlatform] != w.platform {
		return false, nil
	}
	return w.clearLocked(ctx)
}

func (w *workspace) clearLegacy(ctx context.Context) (bool, error) {
	lock, err := w.startLock(ctx)
	if err != nil {
		return false, failure.Failedf("Cannot lock workspace %s: %v", w.id, err)
	}
	a, exists, ok := w.readAbout()
	if !exists || !ok || a.Lease == "" {
		lock.Release()
		return false, nil
	}
	switch {
	case a.Platform != "":
		if a.Platform != w.platform {
			lock.Release()
			return false, nil
		}
		cleared, err := w.clearLocked(ctx)
		lock.Release()
		return cleared, err
	case w.lease.id != "" && a.Lease == w.lease.id:
		cleared, err := w.clearLocked(ctx)
		lock.Release()
		return cleared, err
	}
	lease := a.Lease
	lock.Release()
	if removedOf(ctx, w.lease.p, w.lease.claimant, []string{lease})[lease] != w.id {
		return false, nil
	}
	return w.clearOf(ctx, lease, 0)
}

// clearOf removes all that this machine has of the workspace, but only while
// the workspace has that lease and belongs to this platform. It says whether
// there was something to clear: another process may have done it. It waits so
// long for a process that has the workspace; 0 is as long as ctx.
func (w *workspace) clearOf(ctx context.Context, lease string, patience time.Duration) (bool, error) {
	if lease == "" {
		return false, nil
	}
	locking := ctx
	if patience > 0 {
		var end func()
		locking, end = context.WithTimeout(ctx, patience)
		defer end()
	}
	lock, err := w.startLock(locking)
	if err != nil {
		return false, failure.Failedf("Cannot lock workspace %s: %v", w.id, err)
	}
	defer lock.Release()
	a, exists, ok := w.readAbout()
	if !exists || !ok || a.Lease != lease || a.Platform != "" && a.Platform != w.platform {
		return false, nil
	}
	return w.clearLocked(ctx)
}

func (w *workspace) clearLocked(ctx context.Context) (bool, error) {
	found, err := w.engine.inspect(ctx, w.name)
	if err != nil {
		return false, failure.Failedf("Cannot look for the container of workspace %s: %v", w.id, err)
	}
	if w.otherContainer(found) {
		return false, nil
	}
	filler := w.about().Filler
	_, path, filesLabels, err := w.engine.volume(ctx, w.filesVolume())
	if err != nil {
		return false, failure.Failedf("Cannot look for the files of workspace %s: %v", w.id, err)
	}
	if w.otherVolume(filesLabels) {
		return false, nil
	}
	_, _, homeLabels, err := w.engine.volume(ctx, w.homeVolume())
	if err != nil {
		return false, failure.Failedf("Cannot look for the files of workspace %s: %v", w.id, err)
	}
	if w.otherVolume(homeLabels) {
		return false, nil
	}
	w.away(ctx)
	// The volumes first: Docker keeps one that another container still uses.
	for _, volume := range []string{w.filesVolume(), w.homeVolume()} {
		if err := w.engine.call(ctx, http.MethodDelete, "/volumes/"+volume, nil, nil); err != nil && !missing(err) {
			return false, failure.Failedf("Cannot remove the volume %s: %v", volume, err)
		}
	}
	if filler != "" || path != "" {
		if err := w.erase(ctx, filler); err != nil {
			return false, err
		}
	}
	if err := os.Remove(w.file(".json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, failure.Failedf("Cannot remove what is kept of workspace %s: %v", w.id, err)
	}
	return true, nil
}

// errAgain: the lease is over or ends. qits-workspaces gives a new one.
var errAgain = errors.New("the lease is over")

// runs says whether this is the container of the lease and still in use, and
// takes what qits needs of it.
func (w *workspace) runs(found *inspected) bool {
	a := w.about()
	if found == nil || !found.State.Running || w.otherContainer(found) || found.Config.Labels[labelLease] != w.lease.id || a.Lease != w.lease.id || a.Ended != "" {
		return false
	}
	env := map[string]string{}
	for _, one := range found.Config.Env {
		name, value, _ := strings.Cut(one, "=")
		env[name] = value
	}
	w.uid, w.gid, w.daemon = a.Uid, a.Gid, daemonOf(env)
	return true
}

// up makes sure that the workspace's container runs for the lease. One that
// runs already is not claimed again: what qits needs of it is in Docker.
func (w *workspace) up(ctx context.Context, call *handwritten.Call, memory int64) error {
	w.resolveLegacy(ctx)
	lock, err := w.startLockSaying(ctx, func() {
		call.Warn("Another qits process starts or stops the container of workspace %s. Waiting for it. Ctrl-C ends the wait.", w.id)
	})
	if err != nil {
		return failure.Failedf("Cannot lock workspace %s: %v", w.id, err)
	}
	defer lock.Release()
	return w.upLocked(ctx, call, memory)
}

func (w *workspace) upLocked(ctx context.Context, call *handwritten.Call, memory int64) error {
	found, err := w.engine.inspect(ctx, w.name)
	if err != nil {
		return failure.Failedf("Cannot look for the container of workspace %s: %v", w.id, err)
	}
	if w.otherContainer(found) {
		return failure.Failedf("Container %s belongs to another platform, so qits does not touch it.", w.name)
	}
	if w.runs(found) {
		if !w.about().covers(w.has) {
			return w.lacks(w.has)
		}
		w.syncIfRunning(ctx)
		return w.resize(ctx, call, memory, &spec{memory: found.HostConfig.Memory, swap: found.HostConfig.MemorySwap})
	}
	if err := w.checkLegacyAmbiguous(ctx, ""); err != nil {
		return err
	}
	s, err := w.lease.claim(ctx)
	switch codeOf(err) {
	case codeEnding:
		w.away(ctx)
		_, _ = w.lease.report(ctx, stateExited, "", nil)
		return errAgain
	case codeEnded, codeNotRunning, codeNoLease:
		w.away(ctx)
		return errAgain
	case codeClaimed:
		return failure.Failedf("Workspace %s runs on another machine. Close it there first.\n%v", w.id, err)
	}
	if err != nil {
		return err
	}
	w.uid, w.gid = s.uid, s.gid
	for _, value := range s.env {
		w.engine.secrets = append(w.engine.secrets, value)
	}
	w.daemon = daemonOf(s.env)
	if err := w.allowed(s); err != nil {
		return w.failed(ctx, err)
	}
	if found != nil && found.State.Running { // one of an older lease
		call.Warn("Stopping the old container of workspace %s. This can take a minute.", w.id)
	}
	if aside := w.away(ctx); aside != "" {
		call.Warn("Docker cannot stop the old container: a process in it hangs in the kernel. It is now called %s, and a new container takes its place. qits removes the old one when it has ended, at the latest after a restart of this machine (on WSL: wsl --shutdown).", aside)
	}
	if ctx.Err() != nil { // Ctrl-C: nothing has started, so there is nothing to stop
		return w.failed(context.WithoutCancel(ctx), ctx.Err())
	}
	before := w.about()
	if memory == 0 {
		memory = before.Memory
	}
	s.limit(memory)
	w.has = w.has.and(before.extras)
	if err := w.keep(kept{Lease: w.lease.id, Uid: s.uid, Gid: s.gid, extras: w.has, Memory: memory, Filler: before.Filler, Filled: before.Filled}); err != nil {
		return failure.Failedf("Cannot keep workspace %s: %v", w.id, err)
	}
	if err := w.launch(ctx, call, s); err != nil {
		w.away(context.WithoutCancel(ctx))
		if w.legacyAmbiguous && before.Lease == "" && !w.about().Filled && w.about().Filler == "" {
			_ = os.Remove(w.file(".json"))
		}
		return w.failed(context.WithoutCancel(ctx), err)
	}
	return nil
}

// failed tells the platform that the container did not start.
func (w *workspace) failed(ctx context.Context, why error) error {
	_, _ = w.lease.report(ctx, stateFailed, "its machine could not start it", nil)
	return why
}

// allowed refuses an image of another registry than the platform's.
func (w *workspace) allowed(s *spec) error {
	registry, err := w.lease.p.Base("registry")
	if err != nil {
		return err
	}
	at, err := url.Parse(registry)
	if host, _, _ := strings.Cut(s.image, "/"); err != nil || host != at.Host {
		return failure.Failedf("The image %s is not from this platform's registry, so qits does not start it.", s.image)
	}
	return nil
}

func (w *workspace) launch(ctx context.Context, call *handwritten.Call, s *spec) error {
	there, err := w.engine.hasImage(ctx, s.image)
	if err != nil {
		return failure.Failedf("Cannot look for the image: %v", err)
	}
	if !there {
		call.Warn("Getting the workspace image %s. The first time this is about 2.6 GB.", s.image)
		if err := w.alive(ctx, func() error { return network.Obtain(ctx, call.Platform, call.Err, s.image) }); err != nil {
			return err
		}
	}
	call.Warn("Starting the container.")
	companion, err := w.way(ctx, s)
	if err != nil {
		return err
	}
	if companion != "" {
		call.Warn("The container reaches the platform through the network-access companion.")
	}
	if err := w.prepareFiles(ctx, call, s); err != nil {
		return err
	}
	refused := func(err error) error {
		return failure.Failedf("Cannot start the container of workspace %s: %v", w.id, err)
	}
	if err := w.engine.create(ctx, w.name, w.body(s, companion)); err != nil {
		return refused(err)
	}
	before := w.about()
	a := kept{Lease: w.lease.id, Companion: companion, Uid: s.uid, Gid: s.gid, extras: w.has, Memory: before.Memory, Filler: before.Filler, Filled: before.Filled}
	if known, err := w.engine.exists(ctx, w.name, claudeFolder+"/.claude.json"); err != nil {
		return refused(err)
	} else if !known {
		if err := w.engine.put(ctx, w.name, claudeFolder, s.uid, s.gid, firstRun()...); err != nil {
			return refused(err)
		}
	}
	if err := w.tellOfExtras(ctx); err != nil {
		return refused(err)
	}
	w.renewLogin(ctx)
	if err := w.giveLogin(ctx, &a.Login, false); err != nil {
		return refused(err)
	}
	w.renewAgyLogin(ctx)
	if err := w.giveAgyLogin(ctx, &a.AgyLogin, false); err != nil {
		return refused(err)
	}
	if err := w.giveAgySettings(ctx); err != nil { // the agent runs without it
		call.Warn("Antigravity may not let you select text in its terminal: %v", err)
	}
	if machineLogin(w.env) == nil && machineAgyLogin(w.env) == nil {
		call.Warn("There is no Claude login on this machine (%s). Run `claude` here and sign in with /login, then restore the agent.", loginFile(w.env))
	}
	if err := w.keep(a); err != nil {
		return failure.Failedf("Cannot keep workspace %s: %v", w.id, err)
	}
	if err := w.engine.start(ctx, w.name); err != nil {
		return refused(err)
	}
	w.checkExtras(ctx, call)
	return nil
}

// alive claims again while the work runs, for a lease ends without a sign of
// life. It does not say RUNNING: the daemon is not up.
func (w *workspace) alive(ctx context.Context, work func() error) error {
	ctx, cancel := context.WithCancel(ctx)
	ended := make(chan struct{})
	defer func() { cancel(); <-ended }()
	go func() {
		defer close(ended)
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(waitReport):
				_, _ = w.lease.claim(ctx)
			}
		}
	}()
	return work()
}

// resize gives a running container another memory limit.
func (w *workspace) resize(ctx context.Context, call *handwritten.Call, memory int64, s *spec) error {
	if memory == 0 {
		return nil
	}
	s.limit(memory)
	if err := w.engine.call(ctx, "POST", "/containers/"+w.name+"/update", map[string]any{"Memory": s.memory, "MemorySwap": s.swap}, nil); err != nil {
		return failure.Failedf("Cannot change the memory limit of workspace %s: %v", w.id, err)
	}
	call.Warn("Workspace %s now has %d MB of memory.", w.id, memory>>20)
	a := w.about()
	a.Memory = memory
	if err := w.keep(a); err != nil {
		return failure.Failedf("Cannot keep the memory limit of workspace %s: %v", w.id, err)
	}
	return nil
}

// away stops and removes the container. The files stay. One that Docker cannot
// end is set aside: aside is its new name then, else "".
func (w *workspace) away(ctx context.Context) (aside string) {
	w.sweep(ctx)
	found, err := w.engine.inspect(ctx, w.name)
	if err != nil || found == nil || w.otherContainer(found) {
		return ""
	}
	if found.State.Running {
		_ = w.engine.stop(ctx, w.name)
	}
	if !killed(w.engine.remove(ctx, w.name)) {
		return ""
	}
	aside = w.stuckName(found.ID)
	if w.engine.rename(ctx, w.name, aside) != nil {
		return ""
	}
	return aside
}

// finish ends the workspace's run and tells the platform. It does nothing when
// another run has taken its place. With gone, the container was seen ended or
// removed: one that runs by now is another one.
func (w *workspace) finish(ctx context.Context, state, why string, exit *int, gone bool) error {
	lock, err := w.startLock(ctx)
	if err != nil {
		return failure.Failedf("Cannot lock workspace %s: %v", w.id, err)
	}
	defer lock.Release()
	a := w.about()
	if a.Lease != w.lease.id || a.Ended != "" {
		return nil
	}
	if gone {
		if found, err := w.engine.inspect(ctx, w.name); err != nil || found != nil && found.State.Running {
			return nil
		}
	}
	w.away(ctx)
	if ctx.Err() != nil { // the container may run on, and its background process has to watch it
		return failure.Failedf("there was no time to stop its container")
	}
	a = w.about()
	a.Ended = why
	if err := w.keep(a); err != nil {
		return failure.Failedf("Cannot keep workspace %s: %v", w.id, err)
	}
	if state != "" {
		_, _ = w.lease.report(ctx, state, why, exit) // else the lease ends by itself
	}
	return nil
}

// --- the way to the platform

// way finds out how a container reaches the platform: "" is by itself, else
// it is the companion's address.
func (w *workspace) way(ctx context.Context, s *spec) (string, error) {
	at, err := url.Parse(s.env["QITS_WORKSPACE_DAEMON_URL"])
	scheme := ""
	if err == nil {
		scheme = map[string]string{"wss": "https", "ws": "http"}[at.Scheme]
	}
	if scheme == "" || at.Host == "" {
		return "", failure.Failedf("The platform gave a container spec without the platform's address.")
	}
	page := scheme + "://" + at.Host + "/"
	if reached, err := w.reaches(ctx, s, page, ""); err != nil || reached {
		return "", err
	}
	companion := w.companion(ctx)
	if companion != "" {
		if reached, err := w.reaches(ctx, s, page, companion); err != nil || reached {
			return companion, err
		}
	}
	if node := access.Quietly(w.lease.p.Store().Dir).Node; node != "" {
		return "", failure.Failedf("A container on this machine does not reach the platform (%s). This machine is the node %s and has no companion, so its containers go by the node's routes: `qits nodes show --node %[2]s` says whether they are on, and the machine's resolver must give the platform's private addresses.", at.Host, safetext.Line(node))
	}
	return "", failure.Failedf("A container on this machine does not reach the platform (%s), neither by itself nor through the network-access companion. Run `qits network-access up`.", at.Host)
}

// companion is its address on Docker's own network, or "". The port that it
// has on 127.0.0.1 is no way for a container.
func (w *workspace) companion(ctx context.Context) string {
	found, err := w.engine.inspect(ctx, network.Companion)
	if err != nil || found == nil || !found.State.Running {
		return ""
	}
	if ip := net.ParseIP(found.NetworkSettings.Networks["bridge"].IPAddress); ip != nil {
		return ip.String()
	}
	return ""
}

// reaches tries the page in a container, for the machine itself may have
// another way. Any answer will do.
func (w *workspace) reaches(ctx context.Context, s *spec, page, companion string) (bool, error) {
	name := w.name + "-probe"
	host := map[string]any{"NetworkMode": "bridge", "Memory": 256 << 20}
	command := []string{"-ksS", "-o", "/dev/null", "--connect-timeout", "8", "-m", "15"}
	if companion != "" {
		command = append(command, "-x", "http://"+companion+":"+companionPort)
	}
	failed := func(err error) (bool, error) {
		return false, failure.Failedf("Cannot try the way to the platform from a container: %v", err)
	}
	_ = w.engine.remove(ctx, name)
	defer w.engine.remove(context.WithoutCancel(ctx), name)
	if err := w.engine.create(ctx, name, map[string]any{"Image": s.image, "User": fmt.Sprintf("%d:%d", s.uid, s.gid),
		"Entrypoint": []string{"curl"}, "Cmd": append(command, page), "HostConfig": host}); err != nil {
		return failed(err)
	}
	if err := w.engine.start(ctx, name); err != nil {
		return failed(err)
	}
	exit, err := w.engine.ended(ctx, name)
	if err != nil {
		return failed(err)
	}
	return exit == 0, nil
}

// follow gives the container the companion's new address after a restart. All
// programs look it up in /etc/hosts at each connection.
func (w *workspace) follow(ctx context.Context, a *kept) error {
	if a.Companion == "" {
		return nil
	}
	now := w.companion(ctx)
	if now == "" || now == a.Companion {
		return nil
	}
	// The file is a mount: it can be written, not replaced.
	const script = `kept=$(grep -v "[[:space:]]$2\$" /etc/hosts); printf '%s\n%s\t%s\n' "$kept" "$1" "$2" > /etc/hosts`
	if err := w.engine.exec(ctx, w.name, "0", "sh", "-c", script, "sh", now, companionHost); err != nil {
		return err
	}
	a.Companion = now
	return w.keep(*a)
}

// --- keeping it

// hold keeps the lease as long as the container runs. Of all processes that
// hold a workspace, one does the work: it has the lock. It returns when the
// container of this lease is gone, or the context ends.
func (w *workspace) hold(ctx context.Context) {
	for ctx.Err() == nil {
		lock, err := private.TryAcquire(w.file(".hold.lock"))
		if err == nil && lock != nil {
			w.watch(ctx)
			lock.Release()
			return
		}
		if a := w.about(); a.Lease != w.lease.id || a.Ended != "" {
			return
		}
		pause(ctx, waitLook)
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// wall is the time of the day: unlike Go's own clock it goes on while the
// machine sleeps.
func wall() time.Time { return time.Now().Round(0) }

func (w *workspace) watch(ctx context.Context) {
	var next, renewed time.Time
	var automatic replacing
	told := wall()
	for ; ctx.Err() == nil; pause(ctx, waitLook) {
		a := w.about()
		if a.Lease != w.lease.id || a.Ended != "" {
			return
		}
		w.uid, w.gid = a.Uid, a.Gid
		found, err := w.engine.inspect(ctx, w.name)
		if err != nil {
			continue // Docker restarts, or the machine shuts down
		}
		replaced := w.all != nil && (a.Replacing || w.updating())
		if replaced && (found == nil || !found.State.Running) {
			if w.resume(ctx) {
				return
			}
			continue
		}
		if found == nil {
			_ = w.finish(ctx, stateExited, "its container was removed", nil, true)
			continue
		}
		if !found.State.Running {
			why := fmt.Sprintf("its container ended with exit code %d", found.State.ExitCode)
			if found.State.OOMKilled {
				why = "its container used more memory than its limit; --memory sets another"
			}
			_ = w.finish(ctx, stateExited, why, &found.State.ExitCode, true)
			continue
		}
		_ = w.follow(ctx, &a)
		if now := wall(); !now.Before(renewed.Add(waitRenew)) || now.Before(renewed) {
			renewed = now
			w.renewLogin(ctx)
			w.renewAgyLogin(ctx)
		}
		saved := false
		if before := a.Login; w.giveLogin(ctx, &a.Login, true) == nil && a.Login != before {
			saved = true
		}
		if before := a.AgyLogin; w.giveAgyLogin(ctx, &a.AgyLogin, true) == nil && a.AgyLogin != before {
			saved = true
		}
		if saved {
			_ = w.keep(a)
		}
		now := wall()
		if now.Before(next) && next.Sub(now) <= waitReport {
			continue
		}
		state, err := w.lease.report(ctx, stateRunning, "", nil)
		if codeOf(err) == codeNotClaimed {
			_, err = w.lease.claim(ctx)
			state = stateRunning
		}
		if ctx.Err() != nil {
			return
		}
		switch code := codeOf(err); {
		case replaced && (code == codeEnded || code == codeNoLease || err == nil && state == stateEnding):
			if w.resume(ctx) {
				return
			}
			continue
		case code == codeEnded || code == codeNoLease:
			why := "the platform ended its lease"
			if silent := now.Sub(told); silent > graceOfLeases {
				why = fmt.Sprintf("the platform ended its lease, for this machine was asleep or offline for %d minutes", int(silent.Minutes()))
			}
			_ = w.finish(ctx, "", why, nil, false)
			continue
		case code == codeClaimed:
			_ = w.finish(ctx, "", "another machine has its lease now", nil, false)
			continue
		case err != nil: // no network, or a service is down
			next = now.Add(waitRetry)
			continue
		case state == stateEnding:
			_ = w.finish(ctx, stateExited, "the platform stopped it", nil, false)
			continue
		case state != stateRunning && state != "":
			_ = w.finish(ctx, "", "its lease is "+safetext.Line(state), nil, false)
			continue
		}
		told, next = now, now.Add(waitReport)
		if a.Replacing { // it did not happen
			w.setReplacing(false)
		}
		w.notUpdated()
		if w.mayReplace(ctx, &automatic, found.Config.Image) {
			return // the next lease is held as this one was
		}
	}
}
