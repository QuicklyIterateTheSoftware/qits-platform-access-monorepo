package mcpserver

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"gopkg.in/yaml.v3"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// exported are the values of the drift gauges: "age=1.5 parts=2 system=0".
func exported(t *testing.T, reader sdk.Reader) string {
	t.Helper()
	var all metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &all); err != nil {
		t.Error(err)
	}
	values := map[string][]string{}
	for _, scope := range all.ScopeMetrics {
		for _, m := range scope.Metrics {
			switch data := m.Data.(type) {
			case metricdata.Gauge[float64]:
				for _, point := range data.DataPoints {
					values[m.Name] = append(values[m.Name], fmt.Sprintf("age=%v", point.Value))
				}
			case metricdata.Gauge[int64]:
				for _, service := range []string{"parts", "system"} {
					for _, point := range data.DataPoints {
						if name, _ := point.Attributes.Value("qits.service"); name.AsString() == service {
							values[m.Name] = append(values[m.Name], fmt.Sprintf("%s=%d", service, point.Value))
						}
					}
				}
			}
		}
	}
	return strings.Join(append(values[driftAge], values[driftCommands]...), " ")
}

func TestDrift(t *testing.T) {
	system := func(command string) string {
		return `{"openapi":"3.1.0","info":{"version":"1"},"paths":{"/a":{"get":{"x-qits-action":[{"command":"` + command + `","summary":"s"},` +
			`{"command":"hand","summary":"s"}]}}}}`
	}
	raw, err := os.ReadFile("../index/testdata/parts.yml")
	if err != nil {
		t.Fatal(err)
	}
	var shipped []index.Part
	for service, spec := range map[string]string{"parts": string(raw), "system": system("system x")} {
		part, _, err := index.FromSpec(service, []byte(spec))
		if err != nil {
			t.Fatal(err)
		}
		shipped = append(shipped, part)
	}
	w := newWorldOf(t, shipped, handwritten.Command{Command: index.Command{Command: "hand", Summary: "x"}})
	live := func(parts, other string) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.spec = parts
		w.answer = func(rw http.ResponseWriter, _ *http.Request) { fmt.Fprint(rw, other) }
	}
	live(string(raw), system("system x"))

	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	days := func(n float64) time.Time { return now.Add(-time.Duration(n * 24 * float64(time.Hour))) }
	w.server.shipped = index.Index{MadeAt: days(8.04), Services: shipped}
	for i := range shipped {
		if shipped[i].Service == "parts" {
			shipped[i].MadeAt = days(2)
		} // system has the date of the index
	}
	var log bytes.Buffer
	w.server.log = slog.New(slog.NewTextHandler(&log, nil))
	reader := sdk.NewManualReader()
	if err := w.server.measure(sdk.NewMeterProvider(sdk.WithReader(reader)).Meter("test"), func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	expect := func(when, want string) {
		t.Helper()
		if got := exported(t, reader); got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	// logs are the lines about the index since the last time.
	logs := func() string {
		var lines []string
		for line := range strings.Lines(log.String()) {
			if _, said, ok := strings.Cut(line, `msg="the shipped index `); ok {
				lines = append(lines, strings.TrimSpace(said))
			}
		}
		log.Reset()
		return strings.Join(lines, "\n")
	}

	expect("before a refresh", "")
	own := w.server.own
	w.server.own = nil
	w.server.refreshAll(ctx)
	expect("without a token", "")
	w.server.own = own
	if _, err := w.server.refreshOne(ctx, "parts"); err != nil {
		t.Error(err)
	}
	expect("after one service only", "")
	clear(w.server.checked)

	w.server.refreshAll(ctx)
	expect("equal", "age=0 parts=0 system=0")
	if got := logs(); got != "" {
		t.Error(got)
	}

	renamed := strings.Replace(string(raw), "command: shelves list", "command: shelves all", 1)
	live(renamed, system("system x"))
	if _, err := w.server.refreshOne(ctx, "parts"); err != nil {
		t.Error(err)
	}
	expect("one part, after a 404", "age=2 parts=2 system=0")
	if got := logs(); got != `differs from the live commands" new="[shelves all]" gone="[shelves list]" changed=[]` {
		t.Error(got)
	}
	now = now.Add(12 * time.Hour)
	expect("without a refresh in between", "age=2.5 parts=2 system=0")

	live(renamed, system("system y"))
	w.server.refreshAll(ctx)
	w.server.refreshAll(ctx)
	expect("the oldest of two", "age=8.5 parts=2 system=2")
	if got := logs(); got != `differs from the live commands" new="[shelves all system y]" gone="[shelves list system x]" changed=[]` {
		t.Error(got)
	}

	live(string(raw), "no spec") // system does not answer, and keeps its part
	w.server.refreshAll(ctx)
	expect("no answer", "age=8.5 parts=0 system=2")
	live(string(raw), system("system x"))
	w.server.refreshAll(ctx)
	expect("equal again", "age=0 parts=0 system=0")
	if got := logs(); !strings.HasSuffix(got, "\n"+`has the live commands again"`) || strings.Count(got, "\n") != 1 {
		t.Error(got)
	}

	// The exporter reads while the index is refreshed; -race sees a mistake.
	var wait sync.WaitGroup
	wait.Go(func() {
		for range 20 {
			exported(t, reader)
		}
	})
	for range 5 {
		w.server.refreshAll(ctx)
	}
	wait.Wait()
}

func TestTheRuleReadsTheGauge(t *testing.T) {
	raw, err := os.ReadFile("../../.config/qits/observability.yml")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Rules []struct{ ID, Description, Metric string }
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Rules) != 1 || file.Rules[0].Metric != driftAge || len(file.Rules[0].Description) > 57 {
		t.Errorf("%+v", file.Rules)
	}
}
