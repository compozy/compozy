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
	t.Run("Should export one unlabeled gauge per memory measurement in the report", func(t *testing.T) {
		t.Parallel()
		h := newMetricHarness(t, testRegistries(nil))
		values := map[string]int64{
			"non_go_memory_bytes": 9, "sqlite_cache_bytes": 8, "tool_catalogs": 7, "tool_catalog_bytes": 6,
			"session_rows": 5, "session_rows_bytes": 4, "history_cache_bytes": 3,
			"hosted_sessions_http": 2, "hosted_sessions_stdio": 0,
		}
		err := telemetry.RegisterMemoryOwners(h.provider.Meter(telemetry.ScopeObserve), func() map[string]int64 {
			return values
		})
		if err != nil {
			t.Fatal(err)
		}
		_, exported := h.collect(t)
		for name, want := range values {
			gauge, ok := findMetric(t, exported, name).Data.(metricdata.Gauge[int64])
			if !ok || len(gauge.DataPoints) != 1 || gauge.DataPoints[0].Value != want ||
				gauge.DataPoints[0].Attributes.Len() != 0 {
				t.Fatalf("%s = %+v, want %d without attributes", name, gauge, want)
			}
		}
		delete(values, "non_go_memory_bytes")
		_, exported = h.collect(t)
		for _, scope := range exported.ScopeMetrics {
			for _, item := range scope.Metrics {
				if item.Name == "non_go_memory_bytes" {
					t.Fatal("exported the previous estimate without a current footprint")
				}
			}
		}
	})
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
