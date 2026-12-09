package daemon

import (
	"context"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/gate"
	"github.com/compozy/compozy/internal/store/workspacedb"
	taskpkg "github.com/compozy/compozy/internal/task"
)

// workspaceAutonomyRecorder adapts daemon-owned workspace database handles to
// producer-local recorder boundaries. It never owns a database lifecycle.
type workspaceAutonomyRecorder struct {
	databases *workspacedb.Pool
}

func (r workspaceAutonomyRecorder) AppendTaskAutonomyEvent(ctx context.Context, event taskpkg.AutonomyEvent) error {
	return r.append(
		ctx,
		event.ID,
		event.WorkspaceID,
		event.ProfileID,
		event.TaskID,
		event.RunID,
		"",
		event.Kind,
		event.At,
	)
}

func (r workspaceAutonomyRecorder) AppendGateAutonomyEvent(ctx context.Context, event gate.AutonomyEvent) error {
	return r.append(
		ctx,
		event.ID,
		event.WorkspaceID,
		event.ProfileID,
		"",
		event.RunID,
		event.SourceID,
		event.Kind,
		event.At,
	)
}

// loopAutonomyRecorder records the loop-level autonomy facts the gate
// evaluator never sees, such as a rejected human gate.
type loopAutonomyRecorder struct {
	workspaceAutonomyRecorder
}

func (r loopAutonomyRecorder) AppendAutonomyEvent(ctx context.Context, event looppkg.AutonomyEvent) error {
	return r.append(
		ctx,
		event.ID,
		event.WorkspaceID,
		event.ProfileID,
		"",
		event.RunID,
		event.GateID,
		event.Kind,
		event.At,
	)
}

func (r workspaceAutonomyRecorder) append(
	ctx context.Context,
	id, workspaceID, profileID, taskID, runID, sourceID, kind string,
	at time.Time,
) error {
	if r.databases == nil {
		return fmt.Errorf("daemon: workspace autonomy recorder database pool is required")
	}
	db, err := r.databases.Open(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("daemon: open autonomy workspace database: %w", err)
	}
	event := workspacedb.AutonomyEvent{
		ID:          id,
		WorkspaceID: workspaceID,
		Kind:        workspacedb.AutonomyEventKind(kind),
		At:          at,
	}
	if value := strings.TrimSpace(profileID); value != "" {
		event.ProfileID = &value
	}
	if value := strings.TrimSpace(taskID); value != "" {
		event.TaskID = &value
	}
	if value := strings.TrimSpace(runID); value != "" {
		event.RunID = &value
	}
	if value := strings.TrimSpace(sourceID); value != "" {
		event.SourceID = &value
	}
	return db.AppendAutonomyEvent(ctx, event)
}

type taskAutonomyRecorder struct{ workspaceAutonomyRecorder }

func (r taskAutonomyRecorder) AppendAutonomyEvent(ctx context.Context, event taskpkg.AutonomyEvent) error {
	return r.AppendTaskAutonomyEvent(ctx, event)
}

type gateAutonomyRecorder struct{ workspaceAutonomyRecorder }

func (r gateAutonomyRecorder) AppendAutonomyEvent(ctx context.Context, event gate.AutonomyEvent) error {
	return r.AppendGateAutonomyEvent(ctx, event)
}
