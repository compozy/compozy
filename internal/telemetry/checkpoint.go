package telemetry

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	MetricCheckpointCaptureDuration               = "compozy.checkpoint.capture.duration"
	AttrCheckpointStage             attribute.Key = "compozy.checkpoint.stage"
	CheckpointTimeout                             = "timeout"
	CheckpointSkipped                             = "skipped"
)

var (
	checkpointStages = newValueSet(
		"prepare",
		"lock",
		"discovery",
		"seed",
		"inventory",
		"tree",
		"pin",
		"finalize",
		"total",
	)
	checkpointOutcomes = newValueSet(OutcomeOK, OutcomeError, CheckpointTimeout, CheckpointSkipped)
)

type CheckpointDurations struct {
	Prepare, Lock, Discovery, Seed, Inventory, Tree, Pin, Finalize, Total time.Duration
}

// The total counts attempts once. Omit stages that the capture did not reach.
func RecordCheckpointCapture(ctx context.Context, outcome string, d CheckpointDurations) {
	h, enabled := DurationHistogram(ctx, ScopeSession, MetricCheckpointCaptureDuration)
	if !enabled || !checkpointOutcomes.has(outcome) {
		return
	}
	record := func(stage string, duration time.Duration) {
		if duration > 0 {
			h.Record(
				ctx,
				duration.Seconds(),
				metric.WithAttributes(AttrCheckpointStage.String(stage), AttrOutcome.String(outcome)),
			)
		}
	}
	record("prepare", d.Prepare)
	record("lock", d.Lock)
	record("discovery", d.Discovery)
	record("seed", d.Seed)
	record("inventory", d.Inventory)
	record("tree", d.Tree)
	record("pin", d.Pin)
	record("finalize", d.Finalize)
	record("total", d.Total)
}
