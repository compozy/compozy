package telemetry

import (
	"context"
	"fmt"
	"runtime/metrics"
	"time"

	otelruntime "go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/sdk/instrumentation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

const (
	runtimeScope                        = otelruntime.ScopeName
	goMemoryType          attribute.Key = "go.memory.type"
	gcPauseDuration                     = "go.memory.gc.pause.duration"
	MetricSQLiteMemory                  = "compozy.sqlite.memory.used"
	MetricProfileCaptures               = "compozy.profile.captures"
)

var goMemoryTypes = newValueSet("stack", "other")

func startRuntimeMetrics(provider metric.MeterProvider) error {
	if err := otelruntime.Start(otelruntime.WithMeterProvider(provider)); err != nil {
		return fmt.Errorf("telemetry: start runtime metrics: %w", err)
	}
	return nil
}

// RegisterSQLiteCache reads the sum of the last samples from open connections.
func RegisterSQLiteCache(bytes func() int64) error {
	_, err := Meter(ScopeStore).Int64ObservableGauge(MetricSQLiteMemory, metric.WithUnit("By"),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			o.Observe(bytes())
			return nil
		}))
	if err != nil {
		return fmt.Errorf("telemetry: register the SQLite cache gauge: %w", err)
	}
	return nil
}

// The runtime instrumentation at v0.72 provides the scheduler histogram only.
type runtimeProducer struct {
	schedule sdkmetric.Producer
	start    time.Time
}

func runtimeHistograms() sdkmetric.ReaderOption {
	return sdkmetric.WithProducer(runtimeProducer{schedule: otelruntime.NewProducer(), start: time.Now()})
}

func (p runtimeProducer) Produce(ctx context.Context) ([]metricdata.ScopeMetrics, error) {
	scopes, err := p.schedule.Produce(ctx)
	if err != nil {
		err = fmt.Errorf("telemetry: read the scheduler histogram: %w", err)
	}
	samples := []metrics.Sample{{Name: "/sched/pauses/total/gc:seconds"}}
	metrics.Read(samples)
	if samples[0].Value.Kind() != metrics.KindFloat64Histogram {
		return scopes, err
	}
	h := samples[0].Value.Float64Histogram()
	// Go includes both infinities. OTLP uses implicit end buckets.
	point := metricdata.HistogramDataPoint[float64]{
		StartTime: p.start, Time: time.Now(), Bounds: h.Buckets[1 : len(h.Buckets)-1], BucketCounts: h.Counts,
	}
	for i, count := range h.Counts {
		point.Count += count
		// Approximate the sum from lower bounds, as the scheduler producer does.
		if i > 0 && count > 0 {
			point.Sum += h.Buckets[i] * float64(count)
		}
	}
	pauses := metricdata.Metrics{Name: gcPauseDuration, Unit: "s", Data: metricdata.Histogram[float64]{
		Temporality: metricdata.CumulativeTemporality, DataPoints: []metricdata.HistogramDataPoint[float64]{point},
	}}
	if len(scopes) > 0 {
		scopes[0].Metrics = append(scopes[0].Metrics, pauses)
	} else {
		scopes = []metricdata.ScopeMetrics{
			{Scope: instrumentation.Scope{Name: runtimeScope}, Metrics: []metricdata.Metrics{pauses}},
		}
	}
	return scopes, err
}
