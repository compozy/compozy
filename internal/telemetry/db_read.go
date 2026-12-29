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

	// Reuse both the attribute set and the variadic option slice on every read.
	options := make(map[string][]metric.RecordOption, len(databaseKinds))
	for kind := range databaseKinds {
		options[kind] = []metric.RecordOption{metric.WithAttributes(AttrDBKind.String(kind))}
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
		opts, ok := options[database]
		if !ok {
			opts = options[ValueOther]
		}
		duration.Record(context.Background(), elapsed.Seconds(), opts...)
	}, nil
}
