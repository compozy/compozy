package task

import (
	"context"
	"log/slog"
	"time"
)

// AutonomyEventRecorder records a best-effort, durable autonomy fact after a
// task-domain transition has committed. Implementations must deduplicate ID.
type AutonomyEventRecorder interface {
	AppendAutonomyEvent(ctx context.Context, event AutonomyEvent) error
}

// AutonomyEvent is the task-domain boundary shape for one autonomy fact.
type AutonomyEvent struct {
	ID, WorkspaceID, ProfileID, TaskID, RunID, Kind string
	At                                              time.Time
}

func (m *Service) recordAutonomyEvent(ctx context.Context, event AutonomyEvent) {
	if m == nil || m.autonomyRecorder == nil {
		return
	}
	if err := m.autonomyRecorder.AppendAutonomyEvent(ctx, event); err != nil {
		slog.Error("task: record autonomy event", "event_id", event.ID, "kind", event.Kind, "error", err)
	}
}
