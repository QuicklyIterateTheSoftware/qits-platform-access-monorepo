package adhoc

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// record is what this machine keeps of an ad-hoc agent.
type record struct {
	Name     string    `json:"name"`    // also the assignee of its work items
	Session  string    `json:"session"` // of Claude Code
	Project  string    `json:"project"` // slug
	Folder   string    `json:"folder"`  // Claude finds a session only from its folder
	Created  time.Time `json:"created"`
	Used     time.Time `json:"used"`
	Seen     time.Time `json:"seen"`               // the newest event that was looked at
	Requests []string  `json:"requests,omitempty"` // release requests it took part in
	Pending  []string  `json:"pending,omitempty"`  // notices it has not had yet
}

// store is the folder with a file for each record.
type store string

func storeOf(env platform.Env) (store, error) {
	state := env["XDG_STATE_HOME"]
	if !filepath.IsAbs(state) {
		if !filepath.IsAbs(env["HOME"]) {
			return "", failure.Failedf("Ad-hoc agents need a home folder: HOME is not set.")
		}
		state = filepath.Join(env["HOME"], ".local", "state")
	}
	dir := filepath.Join(state, "qits", "adhoc")
	if err := private.Folder(dir); err != nil {
		return "", failure.Failedf("Cannot use %s: %v", dir, err)
	}
	return store(dir), nil
}

func (s store) file(name, kind string) string { return filepath.Join(string(s), name+kind) }

func (s store) write(r *record) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err == nil {
		err = private.Write(s.file(r.Name, ".json"), raw)
	}
	return err
}

// all are the records, the last used first.
func (s store) all() []*record {
	files, _ := filepath.Glob(s.file("*", ".json"))
	var out []*record
	for _, file := range files {
		var r record
		if raw, _, err := private.Read(file); err == nil && json.Unmarshal(raw, &r) == nil && r.Name != "" && r.Session != "" {
			out = append(out, &r)
		}
	}
	slices.SortFunc(out, func(a, b *record) int { return b.Used.Compare(a.Used) })
	return out
}

// name is a letter first, then what a branch can hold too.
// goodName is what qits-workspaces takes too. No part is digits alone.
var goodName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[0-9]*[a-z][a-z0-9]*)*$`)

const longestName = 50

var (
	colours = strings.Fields("amber azure coral crimson golden indigo ivory jade olive onyx pearl ruby sable scarlet silver teal umber violet")
	animals = strings.Fields("badger crane falcon ferret finch fox gecko heron ibex jackal lynx marten otter owl panda raven seal stoat swift tapir viper wolf wren yak")
)

func pick(words []string) string {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(words))))
	if err != nil {
		return words[0]
	}
	return words[n.Int64()]
}

// free is a new name.
func (s store) free() string {
	for range 100 {
		name := "adhoc-" + pick(colours) + "-" + pick(animals)
		if _, err := os.Stat(s.file(name, ".json")); err != nil {
			return name
		}
	}
	return fmt.Sprintf("adhoc-x%x", time.Now().Unix())
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// transcripts is Claude's folder with a folder for each project.
func transcripts(env platform.Env) string {
	return filepath.Join(cmp.Or(env["CLAUDE_CONFIG_DIR"], filepath.Join(env["HOME"], ".claude")), "projects")
}

// transcript is the file of a session, "" when Claude has written none.
func transcript(env platform.Env, session string) string {
	found, _ := filepath.Glob(filepath.Join(transcripts(env), "*", session+".jsonl"))
	if len(found) == 0 {
		return ""
	}
	return found[0]
}

// session is one that can be restored: an ad-hoc agent's, or any other of
// Claude's, which becomes one.
type session struct {
	id, title, folder string
	used              time.Time
	record            *record // nil for another session of Claude's
	placed            *placed // an agent in a workspace
}

// name is that of the agent, or "".
func (s session) name() string {
	switch {
	case s.placed != nil:
		return s.placed.Name
	case s.record != nil:
		return s.record.Name
	}
	return ""
}

// mostOther bounds how many sessions are read that no ad-hoc agent had.
const mostOther = 60

func sessions(env platform.Env, s store) (out []session) {
	known := map[string]bool{}
	for _, r := range s.all() {
		known[r.Session] = true
		one := session{id: r.Session, folder: r.Folder, used: r.Used, record: r}
		if file := transcript(env, r.Session); file != "" {
			_, one.title = about(file, r.Name)
		}
		out = append(out, one)
	}
	files, _ := filepath.Glob(filepath.Join(transcripts(env), "*", "*.jsonl"))
	var other []session
	for _, file := range files {
		id := strings.TrimSuffix(filepath.Base(file), ".jsonl")
		if info, err := os.Stat(file); err == nil && !known[id] {
			other = append(other, session{id: id, folder: file, used: info.ModTime()})
		}
	}
	slices.SortFunc(other, func(a, b session) int { return b.used.Compare(a.used) })
	for _, one := range other[:min(len(other), mostOther)] {
		if one.folder, one.title = about(one.folder, ""); one.folder != "" {
			out = append(out, one)
		}
	}
	return out
}

// part is how much of a transcript's start and end is read.
const part = 128 << 10

// about reads the folder a session ran in, and its title. name is that of its
// agent, which says nothing new as a title.
func about(file, name string) (folder, title string) {
	f, err := os.Open(file)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", ""
	}
	prompt, given := "", false
	read := func(from int64) {
		raw := make([]byte, min(part, info.Size()-from))
		n, _ := f.ReadAt(raw, from)
		lines := bufio.NewScanner(bytes.NewReader(raw[:n]))
		lines.Buffer(nil, part+1)
		for lines.Scan() {
			var line struct{ Type, Cwd, AITitle, CustomTitle, LastPrompt string }
			if json.Unmarshal(lines.Bytes(), &line) != nil {
				continue // cut off
			}
			if folder == "" {
				folder = line.Cwd
			}
			switch {
			case line.CustomTitle != "" && line.CustomTitle != name:
				title, given = line.CustomTitle, true
			case line.AITitle != "" && !given:
				title = line.AITitle
			case line.LastPrompt != "":
				prompt = line.LastPrompt
			}
		}
	}
	read(0)
	if info.Size() > part {
		read(info.Size() - part)
	}
	return folder, cmp.Or(title, prompt)
}
