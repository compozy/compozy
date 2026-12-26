package telemetry_test

import (
	"bytes"
	"testing"

	"github.com/compozy/compozy/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestRuntimeMetrics(t *testing.T) {
	t.Parallel()
	t.Run("Should send Go gauges, counters and histograms to OTLP", func(t *testing.T) {
		t.Parallel()
		started := startRuntime(t, exportConfig(nil), nil, &fakeNetwork{})
		started.exportMetrics(t.Context(), t)
		requests, _ := started.network.captured()
		if len(requests) != 1 {
			t.Fatalf("metric requests = %d", len(requests))
		}
		for _, name := range []string{"go.memory.used", "go.memory.type", "go.memory.allocated", "go.memory.allocations",
			"go.memory.gc.goal", "go.goroutine.count", "go.processor.limit", "go.config.gogc", "go.schedule.duration", "go.memory.gc.pause.duration"} {
			if !bytes.Contains(requests[0].body, []byte(name)) {
				t.Errorf("missing %s", name)
			}
		}
	})
	t.Run("Should keep only registered runtime dimensions", func(t *testing.T) {
		t.Parallel()
		h := newMetricHarness(t, testRegistries(nil))
		attrs := attribute.NewSet(attribute.String("go.memory.type", "stack"), attribute.String("prompt", "private"))
		bad := attribute.NewSet(attribute.String("go.memory.type", "private"))
		in := handBuiltMetrics(
			metricdata.Metrics{
				Name: "go.memory.used",
				Data: metricdata.Sum[int64]{
					DataPoints: []metricdata.DataPoint[int64]{{Attributes: attrs}, {Attributes: bad}},
				},
			},
			metricdata.Metrics{Name: telemetry.MetricSQLiteMemory, Data: pointOfType[int64](typeGauge, attrs)},
			metricdata.Metrics{Name: "go.unknown", Data: pointOfType[int64](typeGauge, attrs)},
		)
		if err := h.exporter.Export(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		out := h.recorded.lastExport()
		points := findMetric(t, out, "go.memory.used").Data.(metricdata.Sum[int64]).DataPoints
		if len(points) != 2 || points[0].Attributes.Len() != 1 || points[1].Attributes.Len() != 0 {
			t.Fatalf("memory points = %v", points)
		}
		sqlite := findMetric(t, out, telemetry.MetricSQLiteMemory)
		if len(out.ScopeMetrics[0].Metrics) != 2 || sqlite.Unit != "By" ||
			sqlite.Data.(metricdata.Gauge[int64]).DataPoints[0].Attributes.Len() != 0 {
			t.Fatal("unexpected SQLite metric or unknown instrument")
		}
	})
}
