package telemetry_test

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/telemetry"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// Serial because the production recorders use the global meter.
func TestClientPerformanceExport(t *testing.T) {
	t.Run("Should keep both renderer samples and only static client labels", func(t *testing.T) {
		_, metrics, ctx, parent := installWriteProviders(t)
		defer parent.End()
		telemetry.RecordClientTiming(ctx, "interaction", "/session/$id", "keyboard", 250*time.Millisecond)
		telemetry.RecordClientTiming(ctx, "long_frame", "/", "layout", 500*time.Millisecond)
		telemetry.RecordDesktopProcess(ctx, "renderer", 1.5, 1024)
		telemetry.RecordDesktopProcess(ctx, "renderer", 2, 4096)
		_, exported := metrics.collect(t)
		for name, want := range map[string]float64{
			telemetry.MetricClientInteractionDuration: 0.25,
			telemetry.MetricClientLongFrameDuration:   0.5,
			telemetry.MetricDesktopProcessCPU:         3.5,
		} {
			data, ok := findMetric(t, exported, name).Data.(metricdata.Histogram[float64])
			if !ok || len(data.DataPoints) != 1 || data.DataPoints[0].Sum != want {
				t.Fatalf("%s = %+v, want sum %v", name, data, want)
			}
			point := data.DataPoints[0]
			if name == telemetry.MetricDesktopProcessCPU {
				got, _ := point.Attributes.Value(telemetry.AttrDesktopProcessType)
				if got.AsString() != "renderer" || point.Count != 2 {
					t.Fatalf("CPU point = %+v", point)
				}
			} else if point.Attributes.Len() != 2 {
				t.Fatalf("timing labels = %v", point.Attributes)
			}
		}
		memory, ok := findMetric(t, exported, telemetry.MetricDesktopProcessMemory).Data.(metricdata.Histogram[int64])
		if !ok || len(memory.DataPoints) != 1 || memory.DataPoints[0].Sum != 5120 || memory.DataPoints[0].Count != 2 {
			t.Fatalf("memory = %+v", memory)
		}
	})
	t.Run("Should strip unregistered client labels at the export boundary", func(t *testing.T) {
		t.Parallel()
		metrics := newMetricHarness(t, telemetry.Registries{})
		meter := metrics.provider.Meter(telemetry.ScopeHTTP)
		for _, name := range []string{telemetry.MetricClientInteractionDuration, telemetry.MetricDesktopProcessCPU} {
			h, err := meter.Float64Histogram(name)
			if err != nil {
				t.Fatal(err)
			}
			h.Record(
				t.Context(),
				1,
				metric.WithAttributes(
					telemetry.AttrClientRoute.String("/session/private"),
					telemetry.AttrClientSource.String("private"),
					telemetry.AttrDesktopProcessType.String("private"),
				),
			)
		}
		_, exported := metrics.collect(t)
		for _, name := range []string{telemetry.MetricClientInteractionDuration, telemetry.MetricDesktopProcessCPU} {
			data, ok := findMetric(t, exported, name).Data.(metricdata.Histogram[float64])
			if !ok || len(data.DataPoints) != 1 || data.DataPoints[0].Attributes.Len() != 0 {
				t.Fatalf("%s leaked labels: %+v", name, data)
			}
		}
	})
}
