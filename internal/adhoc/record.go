package adhoc

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// record is what this machine keeps of an ad-hoc agent.
type record struct {
	Name     string    `json:"name"`               // the agent's
	Project  string    `json:"project"`            // slug
	Seen     time.Time `json:"seen"`               // the newest event that was looked at
	Requests []string  `json:"requests,omitempty"` // release requests it took part in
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

// name is a letter first, then what a branch can hold too.
// goodName is what qits-workspaces takes too. No part is digits alone.
var goodName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[0-9]*[a-z][a-z0-9]*)*$`)

const longestName = 50

// session is an agent as the picker shows it.
type session struct {
	title, where string
	at           placed
}
