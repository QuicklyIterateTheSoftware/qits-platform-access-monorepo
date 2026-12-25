package update

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func (w *world) call() *handwritten.Call {
	return &handwritten.Call{Version: w.version, Out: io.Discard, Err: io.Discard, Platform: &platform.Platform{Env: w.env, Err: io.Discard}}
}

func TestNewest(t *testing.T) {
	w := newWorld(t)
	for version, want := range map[string]string{running: latest, latest: "", "unknown": ""} {
		w.version = version
		if got, err := Newest(context.Background(), w.call()); got != want || err != nil {
			t.Errorf("%s: %q %v", version, got, err)
		}
	}
	w.version, w.env["QITS_MCP_SERVICE"] = running, "true"
	if got, err := Newest(context.Background(), w.call()); got != "" || err != nil {
		t.Error("in the MCP service:", got, err)
	}
	if _, err := renew(context.Background(), w.call(), w.installed); err == nil {
		t.Error("it replaces the image's qits")
	}
}

func TestRenew(t *testing.T) {
	w := newWorld(t)
	for range 2 { // the second time it is there already
		if got, err := renew(context.Background(), w.call(), w.installed); got != w.installed || err != nil {
			t.Fatal(got, err)
		}
		w.is(latest)
	}
	// The background update may have replaced the file: nothing is downloaded.
	w.registry.Close()
	var failed *failure.Error
	if _, err := renew(context.Background(), w.call(), w.installed); !errors.As(err, &failed) {
		t.Error("the registry is gone:", err)
	}
	w.is(latest)
	if _, err := renew(context.Background(), w.call(), filepath.Join(w.bin, "gone")); err == nil {
		t.Error("no such file")
	}
	if _, err := Renew(context.Background(), w.call()); err == nil {
		t.Error("a test is no installed qits")
	}
}
