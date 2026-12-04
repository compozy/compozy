package gate

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// AutonomyEventRecorder records a best-effort, durable autonomy fact after a
// gate evaluation. Implementations must deduplicate ID.
type AutonomyEventRecorder interface {
	AppendAutonomyEvent(ctx context.Context, event AutonomyEvent) error
}

// AutonomyEvent is the gate boundary shape for one autonomy fact.
type AutonomyEvent struct {
	ID, WorkspaceID, ProfileID, RunID, SourceID, Kind string
	At                                                time.Time
}

func (e *Evaluator) recordBlockedAutonomy(ctx context.Context, gate Gate, in GateInput, verdict Verdict) {
	if e == nil || e.autonomyRecorder == nil || verdict.Outcome != VerdictOutcomeBlocked {
		return
	}
	event := AutonomyEvent{
		ID: "autonomy:blocked:" + in.ToolScope.WorkspaceID + ":" + in.LoopRunID + ":" +
			gate.ID + ":" + fmt.Sprint(in.Revision),
		WorkspaceID: in.ToolScope.WorkspaceID,
		ProfileID:   in.ToolScope.ProfileID,
		RunID:       in.LoopRunID,
		SourceID:    gate.ID + ":" + fmt.Sprint(in.Revision),
		Kind:        "blocked",
		At:          e.now().UTC(),
	}
	if err := e.autonomyRecorder.AppendAutonomyEvent(ctx, event); err != nil {
		slog.Error("loop gate: record autonomy event", "event_id", event.ID, "error", err)
	}
}
