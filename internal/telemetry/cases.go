package telemetry

import (
	"context"
	"slices"
	"time"

	"go.opentelemetry.io/otel/metric"
)

// caseTransitionNames mirrors the ledger writes of internal/store/globaldb, which imports this package.
var caseTransitionNames = []string{
	"sighting",
	"absence",
	"proposal",
	"pick",
	"refused",
	"delegation",
	"child_link",
	"subagent_status",
	"turn_start",
	"turn_end",
	"message",
	"attention",
	"stall",
	"pull_request",
	"check",
	"journal_cleared",
	"session_deleted",
}

// CaseTransitions lists the values of AttrCaseTransition. Any other value exports as ValueOther.
func CaseTransitions() []string { return slices.Clone(caseTransitionNames) }

func RecordCaseWriteFailure(ctx context.Context, transition string) {
	counter, err := Meter(ScopeObserve).Int64Counter(MetricCaseWriteFailures)
	if err == nil {
		counter.Add(ctx, 1, metric.WithAttributes(AttrCaseTransition.String(transition)))
	}
}

func RecordCaseAssembly(ctx context.Context, elapsed time.Duration) {
	if histogram, ok := DurationHistogram(ctx, ScopeObserve, MetricCaseAssemblyDuration); ok {
		histogram.Record(ctx, elapsed.Seconds())
	}
}

func RecordCaseRetention(ctx context.Context, count int) {
	counter, err := Meter(ScopeObserve).Int64Counter(MetricCaseRetentionRemoved)
	if err == nil && count > 0 {
		counter.Add(ctx, int64(count))
	}
}

func RecordCaseSummaryBacklog(ctx context.Context, count int64, age time.Duration) {
	meter := Meter(ScopeObserve)
	if gauge, err := meter.Int64Gauge(MetricCaseSummaryPending); err == nil {
		gauge.Record(ctx, count)
	}
	if gauge, err := meter.Float64Gauge(MetricCaseSummaryAge); err == nil {
		gauge.Record(ctx, max(0, age.Seconds()))
	}
}
