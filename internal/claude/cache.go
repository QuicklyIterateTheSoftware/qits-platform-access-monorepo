package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

const (
	slugsLive  = time.Hour
	statesLive = time.Minute
	// statesKept is how long a state stays that nobody asks for.
	statesKept = 24 * time.Hour
)

// replace writes the file by a rename: a reader never sees half of it.
func replace(file string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	partial, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = partial.Write(raw)
	if closed := partial.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(partial.Name(), file)
	}
	if err != nil {
		_ = os.Remove(partial.Name())
	}
	return err
}

// folder is where the caches are. Without a home it is a temporary one.
func folder(env platform.Env) string {
	if home := env.CacheHome(); home != "" {
		return home
	}
	return env.CacheFolders("claude")[0]
}

type slugFile struct {
	Slugs []string `json:"slugs"`
}

func slugsAt(env platform.Env) string { return filepath.Join(folder(env), "work-links.json") }

// slugs are the projects whose ids are linked. A cache that is old is used as
// it is, and one background process makes it new.
func slugs(call *handwritten.Call) []string {
	env := call.Platform.Env
	if told := env["QITS_LINK_PROJECTS"]; strings.TrimSpace(told) != "" {
		return strings.Split(told, ",")
	}
	file := slugsAt(env)
	var known slugFile
	raw, err := os.ReadFile(file)
	if err == nil {
		_ = json.Unmarshal(raw, &known)
	}
	info, err := os.Stat(file)
	if err != nil || time.Since(info.ModTime()) > slugsLive {
		if touch(file) { // else each message would start one
			spawn(call, "agents", "claude", "hook", "work-links", "--refresh")
		}
	}
	if len(known.Slugs) == 0 {
		return []string{"qits"} // until the first refresh
	}
	return known.Slugs
}

func touch(file string) bool {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return false
	}
	if _, err := os.Stat(file); err != nil && os.WriteFile(file, []byte("{}"), 0o644) != nil {
		return false
	}
	return os.Chtimes(file, time.Now(), time.Now()) == nil
}

func spawn(call *handwritten.Call, args ...string) {
	if call.Spawn != nil {
		call.Spawn(args...)
	}
}

// state is what is known of a work item. Checked is in milliseconds; a
// background process that was started counts as a check.
type state struct {
	Status      *string `json:"status,omitempty"`
	Blocked     bool    `json:"blocked"`
	BlockSource *string `json:"blockSource"`
	Checked     int64   `json:"checked"`
}

type states struct {
	file string
	all  map[string]state
}

func readStates(env platform.Env) states {
	s := states{filepath.Join(folder(env), "work-states.json"), nil}
	if raw, err := os.ReadFile(s.file); err == nil {
		_ = json.Unmarshal(raw, &s.all)
	}
	if s.all == nil {
		s.all = map[string]state{}
	}
	return s
}

// claim marks the ids that were not checked lately as checked, and returns
// them. Without the mark in the file the next run would start a refresh too,
// so then there are none.
func (s states) claim(ids []string) (old []string) {
	now := time.Now()
	for _, id := range ids {
		known := s.all[id]
		if known.Checked+statesLive.Milliseconds() <= now.UnixMilli() {
			known.Checked = now.UnixMilli()
			s.all[id] = known
			old = append(old, id)
		}
	}
	if len(old) > 0 && s.write() != nil {
		return nil
	}
	return old
}

func (s states) write() error {
	oldest := time.Now().Add(-statesKept).UnixMilli()
	for id, known := range s.all {
		if known.Checked < oldest {
			delete(s.all, id)
		}
	}
	raw, err := json.Marshal(s.all)
	if err != nil {
		return err
	}
	return replace(s.file, raw)
}
