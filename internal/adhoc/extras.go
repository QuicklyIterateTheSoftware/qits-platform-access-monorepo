package adhoc

import (
	"context"
	"os"
	"strconv"
	"strings"
	"syscall"

	_ "embed"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// extras is what a workspace has of this machine, only because the person
// asked for it. It stays with the workspace.
type extras struct {
	// Docker is the socket of this machine's Docker. That is as good as root
	// on this machine.
	Docker bool `json:"docker,omitempty"`
	// Kvm is /dev/kvm, for an emulator.
	Kvm bool `json:"kvm,omitempty"`
}

const (
	dockerSocket = "/var/run/docker.sock"
	kvmDevice    = "/dev/kvm"
)

func (e extras) covers(asked extras) bool {
	return (e.Docker || !asked.Docker) && (e.Kvm || !asked.Kvm)
}

// fits says whether an agent may join without a word from the person: it gets
// what is asked for, and no Docker that is not.
func (e extras) fits(asked extras) bool { return e.covers(asked) && e.Docker == asked.Docker }

func (e extras) and(other extras) extras {
	return extras{Docker: e.Docker || other.Docker, Kvm: e.Kvm || other.Kvm}
}

func (e extras) options() string {
	var out []string
	if e.Docker {
		out = append(out, "--docker")
	}
	if e.Kvm {
		out = append(out, "--kvm")
	}
	return strings.Join(out, " ")
}

func (e extras) possible() error {
	if info, err := os.Stat(kvmDevice); e.Kvm && (err != nil || info.Mode()&os.ModeCharDevice == 0) {
		return failure.Failedf("This machine has no %s, so --kvm cannot work: its processor or its virtual machine offers no virtualisation.", kvmDevice)
	}
	return nil
}

// groupOf is the group that may use the file. In a virtual machine, as with
// Docker Desktop, it is root's.
func groupOf(file string) string {
	if info, err := os.Stat(file); err == nil {
		if of, ok := info.Sys().(*syscall.Stat_t); ok {
			return strconv.Itoa(int(of.Gid))
		}
	}
	return "0"
}

func (w *workspace) addExtras(host map[string]any) {
	var groups []string
	if w.has.Docker {
		host["Mounts"] = append(host["Mounts"].([]any), map[string]any{"Type": "bind", "Source": w.engine.socket, "Target": dockerSocket})
		groups = append(groups, groupOf(w.engine.socket))
	}
	if w.has.Kvm {
		host["Devices"] = []any{map[string]string{"PathOnHost": kvmDevice, "PathInContainer": kvmDevice, "CgroupPermissions": "rw"}}
		groups = append(groups, groupOf(kvmDevice))
	}
	if groups != nil {
		host["GroupAdd"] = groups
	}
}

func (w *workspace) lacks(asked extras) error {
	if w.agent != "" {
		return failure.Failedf("Workspace %s runs without %s, and only a new start can add it. Stop its agents (`qits agents adhoc stop %s`), then restore with `qits agents adhoc restore %s %s`.", w.id, asked.options(), w.agent, w.agent, asked.options())
	}
	return failure.Failedf("Workspace %s runs without %s, and only a new start can add it. Stop its agents (`qits agents adhoc stop <agent>`), then restore one with %s.", w.id, asked.options(), asked.options())
}

// noteMark begins the note, so that one that somebody else wrote stays.
const (
	noteMark = "<!-- qits agents adhoc wrote this and may write it again -->\n"
	noteName = "CLAUDE.md"

	dockerNote = `
# Docker

You may use Docker here. It is the Docker of the person's own machine:

- The other containers, images and volumes on it are theirs. Touch only what you made, and remove it when you are done. Never prune.
- Give each container this one's network: ` + "`docker run --network container:$HOSTNAME ...`" + `. Its ports are then at localhost here. Do not publish ports with ` + "`-p`" + `: that opens them on the person's machine.
- A path in ` + "`-v`" + ` is a path of that machine, so a folder from here is not found. Mount this workspace's volume at the same place instead: ` + "`-v FILES:/workspace -w \"$PWD\"`" + `. ` + "`docker build`" + ` works as usual.
- That volume holds hard links to the files of this machine's git mirror, below ` + "`.git/objects`" + `. A ` + "`chown -R`" + ` or ` + "`chmod -R`" + ` on it as root changes the mirror's own files too, and breaks it for every other workspace. Change only the folder that you made.
- What you start does not count towards the memory limit of this container. Give it one with ` + "`--memory`" + `.
`
	kvmNote = `
# Android emulator

You have /dev/kvm. ` + "`bash " + claudeFolder + "/" + emulatorName + "`" + ` starts a headless Android emulator and returns once it has booted. The first time it downloads about 1.3 GB, which takes 6 GB on the disk. Then use ` + "`adb`" + `: ` + "`adb install -r <apk>`" + `, ` + "`adb exec-out screencap -p > /tmp/screen.png`" + ` to look at the screen, ` + "`adb emu kill`" + ` when you are done. It takes about 6 GB of memory while it runs.
`
	emulatorName = "android-emulator.sh"
)

//go:embed android-emulator.sh
var emulatorScript []byte

// tellOfExtras writes down for the agents what they have, where Claude reads it.
func (w *workspace) tellOfExtras(ctx context.Context) error {
	if w.has == (extras{}) {
		return nil
	}
	before, err := w.engine.get(ctx, w.name, claudeFolder+"/"+noteName)
	if err != nil || before != nil && !strings.HasPrefix(string(before), noteMark) {
		return err
	}
	note := noteMark
	var files []file
	if w.has.Docker {
		note += strings.ReplaceAll(dockerNote, "FILES", w.filesVolume())
	}
	if w.has.Kvm {
		note += kvmNote
		files = append(files, file{emulatorName, emulatorScript})
	}
	return w.engine.put(ctx, w.name, claudeFolder, w.uid, w.gid, append(files, file{noteName, []byte(note)})...)
}

// checkExtras says what the agents can use, or that they cannot. They can work
// without.
func (w *workspace) checkExtras(ctx context.Context, call *handwritten.Call) {
	user := strconv.Itoa(w.uid) + ":" + strconv.Itoa(w.gid)
	if w.has.Docker {
		if err := w.engine.exec(ctx, w.name, user, "docker", "version", "--format", "ok"); err != nil {
			call.Warn("The agents in workspace %s cannot use Docker: %v", w.id, err)
		} else {
			call.Warn("The agents in workspace %s can use this machine's Docker, which is as good as root on it.", w.id)
		}
	}
	if w.has.Kvm {
		if err := w.engine.exec(ctx, w.name, user, "test", "-r", kvmDevice, "-a", "-w", kvmDevice); err != nil {
			call.Warn("The agents in workspace %s cannot use %s: %v", w.id, kvmDevice, err)
		} else {
			call.Warn("The agents in workspace %s can use %s.", w.id, kvmDevice)
		}
	}
}
