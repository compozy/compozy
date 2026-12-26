package telemetry

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"go.opentelemetry.io/otel/metric"
)

// RegisterDBReadMetrics binds the read observer and cumulative pool counters to this provider's lifetime.
func RegisterDBReadMetrics(
	meter metric.Meter,
	waits func() map[string]sql.DBStats,
) (func(string, time.Duration), error) {
	duration, readErr := meter.Float64Histogram(MetricDBReadDuration,
		metric.WithUnit("s"), metric.WithExplicitBucketBoundaries(dbWriteBuckets...))
	count, countErr := meter.Int64ObservableCounter(MetricDBPoolWaitCount, metric.WithUnit("{wait}"))
	wait, waitErr := meter.Float64ObservableCounter(MetricDBPoolWaitDuration, metric.WithUnit("s"))
	if err := errors.Join(readErr, countErr, waitErr); err != nil {
		return nil, err
	}

	_, err := meter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		for database, stats := range waits() {
			attrs := metric.WithAttributes(AttrDBKind.String(database))
			observer.ObserveInt64(count, stats.WaitCount, attrs)
			observer.ObserveFloat64(wait, stats.WaitDuration.Seconds(), attrs)
		}
		return nil
	}, count, wait)
	if err != nil {
		return nil, err
	}

	return func(database string, elapsed time.Duration) {
		duration.Record(context.Background(), elapsed.Seconds(), metric.WithAttributes(AttrDBKind.String(database)))
	}, nil
}
