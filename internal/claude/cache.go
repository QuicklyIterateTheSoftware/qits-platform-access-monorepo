package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

const (
	slugsLive  = time.Hour
	statesLive = time.Minute
	// statesKept is how long a state stays that nobody asks for.
	statesKept = 24 * time.Hour
)

// folder is where the caches are, below the home or a temporary one. Nothing
// is read from or written to a folder that somebody else may have made.
func folder(env platform.Env) (string, error) {
	dir := env.CacheHome()
	if dir == "" {
		dir = env.CacheFolders("claude")[0]
	}
	return dir, private.Mine(dir)
}

// replace writes a file of the folder.
func replace(env platform.Env, name string, raw []byte) error {
	dir, err := folder(env)
	if err != nil {
		return err
	}
	return private.Write(filepath.Join(dir, name), raw)
}

// read reads a file of the folder that only this user can have written.
func read(env platform.Env, name string) ([]byte, os.FileInfo, error) {
	dir, err := folder(env)
	if err != nil {
		return nil, nil, err
	}
	return private.Read(filepath.Join(dir, name))
}

type slugFile struct {
	Slugs []string `json:"slugs"`
}

const (
	slugsFile  = "work-links.json"
	statesFile = "work-states.json"
)

// slugs are the projects whose ids are linked. A cache that is old is used as
// it is, and one background process makes it new.
func slugs(call *handwritten.Call) []string {
	env := call.Platform.Env
	if told := env["QITS_LINK_PROJECTS"]; strings.TrimSpace(told) != "" {
		return strings.Split(told, ",")
	}
	var known slugFile
	raw, info, err := read(env, slugsFile)
	if err != nil || time.Since(info.ModTime()) > slugsLive {
		if err != nil {
			raw = []byte("{}")
		}
		// The new time first, else each message would start a refresh.
		if replace(env, slugsFile, raw) == nil {
			spawn(call, "agents", "claude", "hook", "work-links", "--refresh")
		}
	}
	_ = json.Unmarshal(raw, &known)
	if len(known.Slugs) == 0 {
		return []string{"qits"} // until the first refresh
	}
	return known.Slugs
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
	env platform.Env
	all map[string]state
}

func readStates(env platform.Env) states {
	s := states{env: env}
	if raw, _, err := read(env, statesFile); err == nil {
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
	return replace(s.env, statesFile, raw)
}
