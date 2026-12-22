package operation

import (
	"context"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func TestWindow(t *testing.T) {
	option := func(name string) index.Arg {
		return index.Arg{Key: name, Name: name, Options: []string{"--" + name}, Type: "string"}
	}
	search := handwritten.Command{Command: index.Command{Command: "search", Args: []index.Arg{option("since"), option("until"), option("limit")}},
		Run: func(_ context.Context, call *handwritten.Call) error {
			call.Platform.Now = func() time.Time { return time.Date(2026, 1, 2, 12, 0, 0, 1234, time.UTC) }
			w, err := WindowOf(call)
			if err == nil {
				w.Print(call, "found", []*answer.Value{answer.Of("one")}, true, (*answer.Value).String)
			}
			return err
		}}
	for line, want := range map[string]string{
		"--since 2h --until 30m": "window: 2026-01-02T10:00:00.000001Z .. 2026-01-02T11:30:00.000001Z\none\n… truncated: 1 shown, more in the window\n",
		"--since 2026-01-01T00:00:00+01:00 --until 2030-01-01T00:00:00Z -o json": `{"found":["one"],"truncated":true,"window":{"since":"2025-12-31T23:00:00Z","until":"2026-01-02T12:00:00.000001Z"}}` + "\n",
		"--since x":             "--since: 'x' is neither",
		"--since 1h --until x":  "--until: 'x' is neither",
		"--since 1m --until 1h": "--since (2026-01-02T11:59:00.000001Z) is after --until (2026-01-02T11:00:00.000001Z)",
	} {
		if got := commandtest.Run([]handwritten.Command{search}, nil, "", strings.Fields("search "+line)...); !strings.HasPrefix(got.Out+got.Err, want) {
			t.Errorf("%s: %+v", line, got)
		}
	}
}
