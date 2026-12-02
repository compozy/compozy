package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

// updateChildActivity records whether a settled delegation's child session is
// working, idle, or stopped. The delegation outcome stays terminal: status,
// settlement, result, and delivery never change here.
//
//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) updateChildActivity(ctx context.Context, row store.SessionSubagent) error {
	if row.Origin != store.SubagentOriginDelegated || row.ChildSessionID == nil {
		return nil
	}
	child, err := s.runtime.Snapshot(ctx, *row.ChildSessionID)
	if errors.Is(err, ErrSessionNotFound) {
		// The child session was deleted: the terminal outcome stays, and its
		// cached liveness can only be stopped.
		return s.recordChildActivity(ctx, row, store.SubagentChildActivityStopped)
	}
	if err != nil {
		return err
	}
	return s.recordChildActivity(ctx, row, subagentChildActivity(child))
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) recordChildActivity(
	ctx context.Context, row store.SessionSubagent, activity store.SubagentChildActivity,
) error {
	if activity == store.SubagentChildActivityUnknown || activity == row.ChildActivity {
		return nil
	}
	updated, changed, err := s.store.UpdateSubagentChildActivity(ctx, row.ID, activity, s.now().UTC())
	if err == nil && changed {
		// The parent's subagent_summary counts a working child as live.
		s.publish(ctx, updated)
		s.runtime.PublishParent(ctx, updated.ParentSessionID)
	}
	return err
}

// subagentChildActivity classifies a child snapshot. Transitional states and a
// daemon-shutdown stop report nothing: the next lifecycle edge, or boot
// reconciliation, records the settled activity.
func subagentChildActivity(child subagentSnapshot) store.SubagentChildActivity {
	switch {
	case child.Info == nil:
		return store.SubagentChildActivityUnknown
	case child.Info.State == StateStopped:
		if child.Info.StopReason == store.StopShutdown {
			return store.SubagentChildActivityUnknown
		}
		return store.SubagentChildActivityStopped
	case child.Active || child.Queued > 0:
		return store.SubagentChildActivityWorking
	case child.Info.State == StateStarting || child.Info.State == StateStopping:
		return store.SubagentChildActivityUnknown
	default:
		return store.SubagentChildActivityIdle
	}
}

// recoverChildActivity marks settled delegations whose child stopped while the
// daemon was down (or at shutdown) as stopped.
func (s *subagentService) recoverChildActivity(ctx context.Context) error {
	rows, err := s.store.ReconcileStoppedChildActivity(ctx)
	if err != nil {
		return err
	}
	for index := range rows {
		s.publish(ctx, rows[index])
		s.runtime.PublishParent(ctx, rows[index].ParentSessionID)
		s.recoveryResult(ctx, rows[index].ID, "child_activity_stopped", nil)
	}
	return nil
}
