package operation

import (
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

func TestDuration(t *testing.T) {
	for text, want := range map[string]time.Duration{"90s": 90 * time.Second, "1h30m": 90 * time.Minute, "1d 2H": 26 * time.Hour,
		"PT2H": 2 * time.Hour, "p1dt1m": 24*time.Hour + time.Minute, "PT0.5S": time.Second / 2, "P1D": 24 * time.Hour} {
		if got, ok := Duration(text); !ok || got != want {
			t.Error(text, got, ok)
		}
	}
	for _, text := range []string{"", "x", "5", "1w", "P", "PT", "-1h", "9999999999999h", "P999999999D", "99999999999999999999s", "P99999999999999999999D"} {
		if got, ok := Duration(text); ok {
			t.Error(text, got)
		}
	}
	if _, ok := ISO("6h"); ok {
		t.Error("6h is not ISO-8601")
	}
}

func TestInstant(t *testing.T) {
	for nanos, want := range map[int]string{0: "2026-01-02T03:04:05Z", 120e6: "2026-01-02T03:04:05.120Z", 1000: "2026-01-02T03:04:05.000001Z",
		1: "2026-01-02T03:04:05.000000001Z"} {
		if got := Instant(time.Date(2026, 1, 2, 4, 4, 5, nanos, time.FixedZone("", 3600))); got != want {
			t.Error(got, want)
		}
	}
}

func TestBytesAndCells(t *testing.T) {
	for n, want := range map[int64]string{5: "5 B", 3 << 20: "3.0 MiB", 3 << 29: "1.5 GiB"} {
		if got := Bytes(n); got != want {
			t.Error(got, want)
		}
	}
	for raw, want := range map[string]string{`true`: "yes", `false`: "no", `null`: "-", `"true"`: "true", `["a",1,true]`: "a, 1, yes", `[]`: "-", `{"a":1}`: `{"a":1}`} {
		v, err := answer.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if got := Cell(v); got != want {
			t.Error(raw, got)
		}
	}
	if Cell(nil) != "-" {
		t.Error("nothing is a dash")
	}
}
