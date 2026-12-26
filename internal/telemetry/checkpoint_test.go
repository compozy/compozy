package telemetry_test

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/telemetry"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestCheckpointCaptureExport(t *testing.T) {
	// The provider helper installs the global meter for this test.
	t.Run("Should export elapsed stages in seconds after a timeout", func(t *testing.T) {
		_, metrics, ctx, parent := installWriteProviders(t)
		telemetry.RecordCheckpointCapture(ctx, telemetry.CheckpointTimeout, telemetry.CheckpointDurations{
			Prepare: 250 * time.Millisecond, Lock: 750 * time.Millisecond, Total: time.Second,
		})
		parent.End()
		_, exported := metrics.collect(t)
		got := findMetric(t, exported, telemetry.MetricCheckpointCaptureDuration)
		h, ok := got.Data.(metricdata.Histogram[float64])
		if !ok || got.Unit != "s" || len(h.DataPoints) != 3 {
			t.Fatalf("checkpoint durations = %+v", got)
		}
		want := map[string]float64{"prepare": 0.25, "lock": 0.75, "total": 1}
		for _, p := range h.DataPoints {
			stage, _ := p.Attributes.Value(telemetry.AttrCheckpointStage)
			outcome, _ := p.Attributes.Value(telemetry.AttrOutcome)
			if p.Attributes.Len() != 2 || p.Count != 1 || outcome.AsString() != "timeout" ||
				p.Sum != want[stage.AsString()] {
				t.Fatalf("checkpoint point = %+v", p)
			}
			delete(want, stage.AsString())
		}
	})
	t.Run("Should omit unregistered stages and unrelated outcomes", func(t *testing.T) {
		t.Parallel()
		metrics := newMetricHarness(t, testRegistries(nil))
		h, err := metrics.provider.Meter(telemetry.ScopeSession).
			Float64Histogram(telemetry.MetricCheckpointCaptureDuration)
		if err != nil {
			t.Fatal(err)
		}
		h.Record(t.Context(), 1, metric.WithAttributes(
			telemetry.AttrCheckpointStage.String(
				"private/path",
			),
			telemetry.AttrOutcome.String(telemetry.OutcomeApproved),
			telemetry.AttrSessionID.String("sess-0123456789abcdef"),
		))
		_, exported := metrics.collect(t)
		got := findMetric(t, exported, telemetry.MetricCheckpointCaptureDuration)
		data, ok := got.Data.(metricdata.Histogram[float64])
		if !ok || len(data.DataPoints) != 1 || data.DataPoints[0].Attributes.Len() != 0 {
			t.Fatalf("unexpected capture dimensions = %+v", got)
		}
	})
}
