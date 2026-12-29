package network

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func TestWorkspacesListsScopedAndLegacyLabels(t *testing.T) {
	state := t.TempDir()
	dir := filepath.Join(state, "qits", "adhoc", "workspaces")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Scoped running workspace with Companion set -> displays Workspace label "ws-7".
	if err := os.WriteFile(filepath.Join(dir, "ws-7-a1b2c3d4e5f6.json"), []byte(`{"platform":"https://a.test","workspace":"ws-7","lease":"l1","companion":"172.17.0.4"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Legacy running workspace without Workspace field -> displays stem "ws-8".
	if err := os.WriteFile(filepath.Join(dir, "ws-8.json"), []byte(`{"lease":"l2","companion":"172.17.0.4"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Ended workspace -> skipped.
	if err := os.WriteFile(filepath.Join(dir, "ws-9-a1b2c3d4e5f6.json"), []byte(`{"workspace":"ws-9","lease":"l3","companion":"172.17.0.4","ended":"stopped"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Stopped container -> skipped.
	if err := os.WriteFile(filepath.Join(dir, "ws-10-a1b2c3d4e5f6.json"), []byte(`{"workspace":"ws-10","lease":"l4","companion":"172.17.0.4"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	d, log := fakeDocker(t, `case "$*" in
*qits-adhoc-ws-7-a1b2c3d4e5f6*) echo true;;
*qits-adhoc-ws-8*) echo true;;
*qits-adhoc-ws-10-a1b2c3d4e5f6*) echo false;;
*) echo "No such object" >&2; exit 1;;
esac
`)
	m := machine{Call: &handwritten.Call{Platform: &platform.Platform{Env: platform.Env{"XDG_STATE_HOME": state}}}}
	got := m.workspaces(context.Background(), d)
	slices.Sort(got)
	if !slices.Equal(got, []string{"ws-7", "ws-8"}) {
		t.Fatalf("got %v, want [ws-7 ws-8]", got)
	}
	if calls := log(); !strings.Contains(calls, "qits-adhoc-ws-7-a1b2c3d4e5f6") || !strings.Contains(calls, "qits-adhoc-ws-8") {
		t.Errorf("docker inspect did not use full container names: %s", calls)
	}
}
