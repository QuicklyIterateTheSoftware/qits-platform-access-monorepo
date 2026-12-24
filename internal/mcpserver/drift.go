package mcpserver

import (
	"context"
	"fmt"
	"math"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

const (
	// driftAge is the metric of the rule in .config/qits/observability.yml.
	driftAge      = "qits.cli.index.drift.age"
	driftCommands = "qits.cli.index.drift.commands"
)

// compare keeps how the served parts differ from the shipped index, and logs
// the differences when they are others than before. The caller holds refreshing.
func (s *server) compare() {
	var hand, added, gone, changed []string
	for _, c := range s.hand {
		hand = append(hand, c.Command.Command)
	}
	drifts := index.Drifts(s.shipped, s.offer.Load().parts, hand)
	s.drifts.Store(&drifts)
	for _, d := range drifts {
		added, gone, changed = append(added, d.New...), append(gone, d.Gone...), append(changed, d.Changed...)
	}
	now := ""
	if len(added)+len(gone)+len(changed) > 0 {
		now = fmt.Sprintf("%q %q %q", added, gone, changed)
	}
	if now == s.logged {
		return
	}
	s.logged = now
	if now == "" {
		s.log.Info("the shipped index has the live commands again")
		return
	}
	s.log.Info("the shipped index differs from the live commands", "new", added, "gone", gone, "changed", changed)
}

// measure registers the gauges. The age is computed at each export, so it
// grows between two refreshes.
func (s *server) measure(meter metric.Meter, now func() time.Time) error {
	age, err := meter.Float64ObservableGauge(driftAge, metric.WithUnit("d"),
		metric.WithDescription("Age of the oldest part of the shipped command index that differs from its live spec"))
	if err != nil {
		return err
	}
	commands, err := meter.Int64ObservableGauge(driftCommands, metric.WithUnit("{command}"),
		metric.WithDescription("Commands of the shipped index that are new, gone or changed in the live spec, per service"))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		drifts := s.drifts.Load()
		if drifts == nil {
			return nil
		}
		var oldest time.Duration
		for _, d := range *drifts {
			o.ObserveInt64(commands, int64(d.Count()), metric.WithAttributes(attribute.String("qits.service", d.Service)))
			if d.Count() > 0 {
				oldest = max(oldest, now().Sub(d.MadeAt))
			}
		}
		o.ObserveFloat64(age, math.Round(oldest.Hours()/24*10)/10)
		return nil
	}, age, commands)
	return err
}
