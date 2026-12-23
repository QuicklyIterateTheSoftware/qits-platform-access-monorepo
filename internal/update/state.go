package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// state is update.json beside t.json. The Java CLI uses the same file. Before
// changes it under a lock that Java does not take: a race with Java costs one
// check too many.
type state struct {
	checkedAt time.Time // when a check last started; zero is never
	failure   string    // of the last background run, for the next command to print
}

func stateFile(dir string) string { return filepath.Join(dir, "update.json") }

// readState: what cannot be read is no state.
func readState(dir string) state {
	raw, err := os.ReadFile(stateFile(dir))
	if err != nil {
		return state{}
	}
	var read struct{ CheckedAt, Failure any }
	_ = json.Unmarshal(raw, &read)
	at, _ := read.CheckedAt.(string)
	failure, _ := read.Failure.(string)
	checkedAt, _ := time.Parse(time.RFC3339, at)
	return state{checkedAt, strings.TrimSpace(failure)}
}

func (s state) write(dir string) error {
	fields := map[string]string{}
	if !s.checkedAt.IsZero() {
		fields["checkedAt"] = s.checkedAt.UTC().Format(time.RFC3339Nano)
	}
	if s.failure != "" {
		fields["failure"] = s.failure
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return private.Write(stateFile(dir), append(raw, '\n'))
}
