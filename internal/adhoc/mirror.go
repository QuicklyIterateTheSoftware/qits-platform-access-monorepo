package adhoc

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-integrations-golib/workspacefill"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The files of a new workspace are a directory of this machine, filled with
// hard links from the git mirror of the platform's runner (qits-5400). The
// workspace mounts it by a volume of the usual name that only names the
// directory. A workspace of before has a volume of Docker's own, and keeps it.
//
// Every directory is mounted like that, never by its path: with Docker Desktop
// a path may mean the person's file system, and this is the one of Docker.

const (
	mirrorData  = "/var/lib/qits-mirror-node" // where the mirror mounts its git repositories, if it has any
	helperLimit = 5 * time.Minute
	fillLimit   = 8 * time.Minute // up to 4 of them it waits for another filling
	fillMemory  = 2 << 30

	lookLacks = 3 // the exit code of lookScript
	// lookScript says whether the mirror's directory is there and holds the wrappers.
	lookScript = `cd "$1" 2>/dev/null || exit 3
shift
for one; do [ -d "$one.git/objects" ] || exit 3; done`

	// eraseScript empties the one directory that is mounted at /gone, and then
	// takes its name away. rmdir removes only what is empty, so nothing else
	// beside it can go, whatever $1 is. A filling may clear away the same one at
	// this moment, so only what is left at the end counts.
	eraseScript = `find /gone -xdev -mindepth 1 -delete
rmdir "/beside/$1" || [ ! -e "/beside/$1" ]`
)

var (
	mirrorName = regexp.MustCompile(`^/qits-system-runner-mirror-[0-9a-f]+$`)

	errNoDirectory = errors.New("the directory is not there")

	errNoMirror = failure.Failedf("This machine has no git mirror yet, and a new workspace gets its repositories from it. So nothing was started.\n" +
		"The mirror comes with the platform's runner. An admin of the platform sets it up:\n" +
		"  1. `qits targets create --name <name of this machine>` prints a line. Run that line on this machine; it installs the runner.\n" +
		"  2. `qits targets update --target <name of this machine> --git-mirror on` starts the mirror. The first time it takes some minutes to fill.\n" +
		"If the runner is here already, the second step is enough. If it is being updated just now, try again in a few minutes.\n" +
		"Workspaces that are on this machine already need no mirror: `qits agents adhoc restore` opens their agents.\n" + elsewhere)
	errMirrorFills = failure.Failedf("The git mirror of this machine does not have all projects yet, and a new workspace gets its repositories from it. One that is new, or was reset, takes some minutes to fill: try again then. If it stays like this, the platform's runner on this machine may be too old: `qits targets list` shows its version.\n%s", elsewhere)
)

// mirrorImage is the image of this machine's git mirror, "" without a mirror.
func (e *engine) mirrorImage(ctx context.Context) (string, error) {
	var all []struct {
		Names  []string
		Image  string
		Mounts []struct{ Destination string }
	}
	if err := e.call(ctx, http.MethodGet, "/containers/json?all=true&filters="+url.QueryEscape(`{"name":["qits-system-runner-mirror-"]}`), nil, &all); err != nil {
		return "", failure.Failedf("Cannot look for the git mirror of this machine: %v", err)
	}
	for _, one := range all {
		// The same container may cache only images and packages.
		git := slices.ContainsFunc(one.Mounts, func(m struct{ Destination string }) bool { return m.Destination == mirrorData })
		if git && slices.ContainsFunc(one.Names, mirrorName.MatchString) {
			return one.Image, nil
		}
	}
	return "", nil
}

// mirrored are the projects to link from this machine's mirror. Without a
// mirror that has them all it is an error: no mirror, no workspace.
func (e *engine) mirrored(ctx context.Context, p *platform.Platform) ([]workspacefill.Project, error) {
	image, err := e.mirrorImage(ctx)
	if err != nil {
		return nil, err
	}
	if image == "" {
		return nil, errNoMirror
	}
	projects, err := wrappers(ctx, p)
	if err != nil {
		return nil, err
	}
	command := []string{"/bin/sh", "-c", lookScript, "look", workspacefill.Mirror}
	for _, one := range projects {
		command = append(command, one.ID+"/"+one.Wrapper)
	}
	exit, said, err := e.asRoot(ctx, helperLimit, prefix+"look-"+strings.ToLower(rand.Text()), image, []any{directory("", workspacefill.Root, workspacefill.Root, true)}, command...)
	switch {
	case errors.Is(err, errNoDirectory) || err == nil && exit == lookLacks:
		return nil, errMirrorFills
	case err != nil:
		return nil, failure.Failedf("Cannot look into the git mirror of this machine: %v", err)
	case exit != 0:
		return nil, failure.Failedf("Cannot look into the git mirror of this machine: %s", said)
	}
	return projects, nil
}

// wrappers are all projects, each with the repository that has the others as
// its submodules.
func wrappers(ctx context.Context, p *platform.Platform) (out []workspacefill.Project, err error) {
	all, err := answer.Get(ctx, p, "projects", "/projects/api/projects")
	if err != nil {
		return nil, err
	}
	for _, entry := range all.Items("entries") {
		one := workspacefill.Project{ID: entry.Text("project.id"), Slug: entry.Text("project.slug")}
		repositories, err := answer.Get(ctx, p, "githost", answer.Path("/githost/api/projects/{}/repositories", one.Slug))
		if err != nil {
			return nil, err
		}
		if one.Wrapper = repositories.Text("wrapper.repositoryName"); one.Wrapper != "" {
			out = append(out, one)
		}
	}
	if len(out) == 0 {
		return nil, failure.Failedf("The platform names no project with a repository, so there is nothing to put into a workspace.")
	}
	return out, nil
}

// bound are the options of a volume that is a directory of the machine that
// Docker runs on. Docker makes no directory for it.
func bound(path string) map[string]string {
	return map[string]string{"type": "none", "o": "bind", "device": path}
}

// directory is a mount of one. Without a name the volume goes with its container.
func directory(volume, path, target string, readOnly bool) any {
	return map[string]any{"Type": "volume", "Source": volume, "Target": target, "ReadOnly": readOnly,
		"VolumeOptions": map[string]any{"NoCopy": true, "DriverConfig": map[string]any{"Name": "local", "Options": bound(path)}}}
}

// asRoot runs a command as root in a container of its own, without a network
// and with these mounts only.
func (e *engine) asRoot(ctx context.Context, limit time.Duration, name, image string, mounts []any, command ...string) (exit int, said string, err error) {
	return e.runHelper(ctx, limit, name, image, "0:0", mounts, command...)
}

// runHelper runs a command as user in a container of its own, without a network
// and with these mounts only.
func (e *engine) runHelper(ctx context.Context, limit time.Duration, name, image, user string, mounts []any, command ...string) (exit int, said string, err error) {
	gone := func() {
		// v=true removes the volumes without a name. The directories stay.
		_ = e.call(context.WithoutCancel(ctx), http.MethodDelete, "/containers/"+name+"?force=true&v=true", nil, nil)
	}
	gone()
	defer gone()
	err = e.create(ctx, name, map[string]any{"Image": image, "User": user, "Entrypoint": command, "WorkingDir": "/",
		"HostConfig": map[string]any{"Mounts": mounts, "NetworkMode": "none", "Memory": fillMemory}})
	if err == nil {
		err = e.start(ctx, name)
	}
	if err != nil {
		if text := err.Error(); strings.Contains(text, "failed to mount local volume") && strings.Contains(text, "no such file or directory") {
			err = errNoDirectory
		}
		return 0, "", err
	}
	var ended struct{ StatusCode int }
	if err := e.within(ctx, limit, http.MethodPost, "/containers/"+name+"/wait", nil, &ended); err != nil {
		return 0, "", err
	}
	response, err := e.send(ctx, http.MethodGet, "/containers/"+name+"/logs?stdout=true&stderr=true", "", nil)
	if err != nil {
		return ended.StatusCode, "", err
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	return ended.StatusCode, strings.TrimSpace(unframed(raw)), nil
}

// volume says whether it is there, the directory that it names, and its labels.
func (e *engine) volume(ctx context.Context, name string) (there bool, path string, labels map[string]string, err error) {
	var said struct {
		Options map[string]string
		Labels  map[string]string
	}
	err = e.call(ctx, http.MethodGet, "/volumes/"+name, nil, &said)
	if missing(err) {
		return false, "", nil, nil
	}
	return err == nil, said.Options["device"], said.Labels, err
}

// prepareFiles makes the files of a workspace that has none. One that has some
// starts without a mirror.
func (w *workspace) prepareFiles(ctx context.Context, call *handwritten.Call, s *spec) error {
	failed := func(what any) error {
		return failure.Failedf("Cannot prepare the files of workspace %s: %v", w.id, what)
	}
	if err := w.checkLegacyAmbiguous(ctx, s.image); err != nil {
		return err
	}
	refill := w.refill
	w.refill = false // a later start asks again
	there, path, labels, err := w.engine.volume(ctx, w.filesVolume())
	if err != nil {
		return failed(err)
	}
	if there && w.otherVolume(labels) {
		return failure.Failedf("Volume %s belongs to another platform, so qits does not touch it.", w.filesVolume())
	}
	if there && path == "" {
		return nil
	}
	a := w.about()
	known := there || a.Filled   // the volume may be gone, and the directory still there
	checkDir := w.dir()
	if there && path != "" {
		checkDir = path
	}
	if known || a.Filler == "" { // else a filling of before broke off: what it left is ours
		_, _, err := w.engine.asRoot(ctx, helperLimit, w.name+"-look", s.image, []any{directory("", checkDir, "/files", true)}, "true")
		switch {
		case err == nil && known:
			return w.filled(ctx, s.image, there)
		case err == nil: // Filler stays empty, so that clear does not delete it either
			return failure.Failedf("Workspace %s is new on this machine, but %s is there already. qits does not know what is in it, and does not touch it. Nothing was started.\nLook whether somebody still needs it. This deletes it: %s", w.id, checkDir, w.directoryByHandAt(s.image, checkDir))
		case !errors.Is(err, errNoDirectory):
			return failed(err)
		case known && !refill:
			agentArg := w.agent
			if agentArg == "" {
				agentArg = "<agent>"
			}
			return failure.Failedf("The files of workspace %s are no longer on this machine: %s is gone. Work in it that was not pushed is lost, for all agents of the workspace. Nothing was started. You can go on in two ways:\n"+
				"  - `qits agents adhoc restore %s --refill` starts the workspace with new checkouts.\n"+
				"  - `qits agents adhoc remove %s --force` removes the agent, and the workspace with its last one.", w.id, checkDir, agentArg, agentArg)
		}
		if known {
			call.Warn("The files of workspace %s are gone from this machine, so it gets new ones. Work that was not pushed is lost.", w.id)
		}
	}
	projects, err := w.engine.mirrored(ctx, w.lease.p)
	if err != nil {
		return err
	}
	if there { // it names the directory that is gone
		if err := w.engine.call(ctx, http.MethodDelete, "/volumes/"+w.filesVolume(), nil, nil); err != nil && !missing(err) {
			return failed(err)
		}
	}
	command, err := workspacefill.Command(w.key, s.env["QITS_WORKSPACE_DAEMON_GIT_BASE_URL"], projects)
	if err != nil {
		return failed(err)
	}
	if err := w.keepFiller(s.image, false); err != nil { // first, so that clear finds what a broken filling leaves
		return err
	}
	call.Warn("Linking the repositories from the git mirror of this machine.")
	fillUser := fmt.Sprintf("%d:%d", s.uid, s.gid)
	var exit int
	var said string
	for try := 1; ; try++ {
		if err := w.alive(ctx, func() (err error) {
			exit, said, err = w.engine.runHelper(ctx, fillLimit, w.fillBox(), s.image, fillUser, []any{directory("", workspacefill.Root, workspacefill.Root, false)}, command...)
			return err
		}); err != nil {
			return failed(err)
		}
		if exit != workspacefill.Busy || try == 2 {
			break
		}
		call.Warn("Another workspace is being filled on this machine. Waiting once more.")
	}
	switch exit {
	case 0:
	case workspacefill.NotInMirror:
		return errMirrorFills
	case workspacefill.Busy:
		return failure.Failedf("Workspace %s did not start: another workspace is being filled on this machine, and that takes long. Try again in a few minutes.", w.id)
	default:
		return failed(safetext.Line(said))
	}
	for line := range strings.Lines(said) {
		if strings.HasPrefix(line, "left out: ") {
			call.Warn("%s. The workspace gets it from the platform.", safetext.Line(strings.TrimSpace(line)))
		}
	}
	return w.filled(ctx, s.image, false)
}

// filled keeps that the directory is complete, and makes the volume that names
// it, unless it is there.
func (w *workspace) filled(ctx context.Context, image string, there bool) error {
	if err := w.keepFiller(image, true); err != nil || there {
		return err
	}
	if err := w.engine.call(ctx, http.MethodPost, "/volumes/create", map[string]any{"Name": w.filesVolume(), "Driver": "local", "DriverOpts": bound(w.dir()),
		"Labels": map[string]string{labelWorkspace: w.id, labelPlatform: w.platform}}, nil); err != nil {
		return failure.Failedf("Cannot prepare the files of workspace %s: %v", w.id, err)
	}
	return nil
}

func (w *workspace) keepFiller(image string, filled bool) error {
	a := w.about()
	a.Filler, a.Filled = image, filled
	if err := w.keep(a); err != nil {
		return failure.Failedf("Cannot keep workspace %s: %v", w.id, err)
	}
	return nil
}

// fillBox is the container that fills the directory.
func (w *workspace) fillBox() string { return w.name + "-fill" }

// directoryByHand is the command by which a person deletes the workspace's
// directory. It names the volume's options, for -v may mean another file system.
func (w *workspace) directoryByHand(image string) string {
	return w.directoryByHandAt(image, w.dir())
}

func (w *workspace) directoryByHandAt(image, target string) string {
	if !imageForm.MatchString(image) {
		image = "alpine"
	}
	parent := filepath.Dir(target)
	base := filepath.Base(target)
	return "docker run --rm --user 0 --network none --entrypoint rm --mount type=volume,dst=/w,volume-driver=local,volume-opt=type=none,volume-opt=o=bind,volume-opt=device=" +
		parent + " " + image + " -rf /w/" + base + " /w/." + base + ".part"
}

// byHand is directoryByHand for a workspace whose files are in a directory, and
// "" for one with a volume of Docker's own.
func (w *workspace) byHand(ctx context.Context) string {
	filler := w.about().Filler
	_, path, labels, err := w.engine.volume(ctx, w.filesVolume())
	if filler == "" {
		if err != nil || path == "" || w.otherVolume(labels) {
			return ""
		}
	}
	target := w.dir()
	if err == nil && path != "" && !w.otherVolume(labels) {
		target = path
	}
	return w.directoryByHandAt(filler, target)
}

// erase deletes the workspace's directory. The files are root's, and may be on
// another file system than the person's, so a container does it.
func (w *workspace) erase(ctx context.Context, image, volumePath string) error {
	target := w.dir()
	if volumePath != "" {
		target = volumePath
	}
	parent := filepath.Dir(target)
	base := filepath.Base(target)
	filler := image
	err := func() error {
		image, err := w.helperImage(ctx, image)
		if err != nil {
			return err
		}
		// One whose qits was killed goes on, and would bring the directory back.
		if err := w.engine.remove(ctx, w.fillBox()); err != nil {
			return err
		}
		// The other one is what a filling that broke off leaves.
		for _, name := range []string{base, "." + base + ".part"} {
			exit, said, err := w.engine.asRoot(ctx, helperLimit, w.name+"-erase", image, []any{
				directory("", parent+"/"+name, "/gone", false), directory("", parent, "/beside", false),
			}, "/bin/sh", "-c", eraseScript, "erase", name)
			if errors.Is(err, errNoDirectory) {
				continue
			}
			if err == nil && exit != 0 {
				err = errors.New(safetext.Line(said))
			}
			if err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		return failure.Failedf("Cannot delete %s, the files of workspace %s: %v\nThis deletes them: %s", target, w.id, err, w.directoryByHandAt(filler, target))
	}
	return nil
}

// helperImage is one on this machine, if possible: that of the workspace, or
// the mirror's.
func (w *workspace) helperImage(ctx context.Context, image string) (string, error) {
	if image != "" {
		if there, err := w.engine.hasImage(ctx, image); err != nil || there {
			return image, err
		}
	}
	if mirror, err := w.engine.mirrorImage(ctx); err != nil || mirror != "" {
		return mirror, err
	}
	if image == "" {
		return "", errors.New("there is no image to do it with")
	}
	return image, obtain(ctx, w.lease.p, io.Discard, image)
}
