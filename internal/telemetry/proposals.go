package telemetry

import (
	"context"
	"regexp"

	"go.opentelemetry.io/otel/metric"
)

// The heartbeat action and source declarations use the same slug format.
var proposalKindPattern = regexp.MustCompile(`^(source/)?[a-z][a-z0-9-]{0,39}$`)
var proposalResults = newValueSet("seen", "picked", "dismissed", "snoozed")

// RecordProposal counts a committed outcome without retaining report or instance identifiers.
func RecordProposal(ctx context.Context, kind, result string) {
	if !proposalResults.has(result) {
		return
	}
	if !proposalKindPattern.MatchString(kind) {
		kind = ValueOther
	}
	counter, err := Meter(ScopeObserve).Int64Counter(MetricProposals)
	if err == nil {
		counter.Add(ctx, 1, metric.WithAttributes(AttrProposalKind.String(kind), AttrProposalResult.String(result)))
	}
}
