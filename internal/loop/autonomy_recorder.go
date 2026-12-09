package loop

import (
	"context"
	"log/slog"
	"time"
)

// AutonomyEvent is one durable autonomy fact about a loop run.
type AutonomyEvent struct {
	ID, WorkspaceID, ProfileID, RunID, GateID, Kind string
	At                                              time.Time
}

// AutonomyEventRecorder records a best-effort, durable autonomy fact.
// Implementations must deduplicate by ID.
type AutonomyEventRecorder interface {
	AppendAutonomyEvent(ctx context.Context, event AutonomyEvent) error
}

// recordBlockedAutonomyEvent records that a gate outcome blocked the run.
//
// A rejected human gate never reaches the gate evaluator, so the evaluator
// cannot record it. Without this the blocked rate would leave every rejected
// gate out. The event ID is stable per run and gate, so a repeated rejection
// deduplicates.
func (s *service) recordBlockedAutonomyEvent(ctx context.Context, run Run, gateID NodeID) {
	if s == nil || s.autonomyRecorder == nil || run.ID == "" {
		return
	}
	event := AutonomyEvent{
		ID:          "autonomy:blocked:" + string(run.WorkspaceID) + ":" + string(run.ID) + ":" + string(gateID),
		WorkspaceID: string(run.WorkspaceID),
		ProfileID:   run.ProfileID,
		RunID:       string(run.ID),
		GateID:      string(gateID),
		Kind:        "blocked",
		At:          s.now().UTC(),
	}
	if err := s.autonomyRecorder.AppendAutonomyEvent(ctx, event); err != nil {
		slog.Error("loop: record blocked autonomy event", "event_id", event.ID, "error", err)
	}
}
