package daemon

import (
	"context"
	"errors"
	"fmt"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

var _ session.GoalSessionStopHandler = (*daemonLoopAPIService)(nil)

// StopSessionGoals pauses session-origin Goals before their runtime is stopped.
func (s *daemonLoopAPIService) StopSessionGoals(ctx context.Context, info *session.Info) error {
	return s.controlStoppedSessionGoals(ctx, info, false)
}

// RemoveSessionGoals cancels retained Goals before their origin session is deleted.
func (s *daemonLoopAPIService) RemoveSessionGoals(ctx context.Context, info *session.Info) error {
	if err := s.controlStoppedSessionGoals(ctx, info, true); err != nil {
		return err
	}
	provider, ok := s.creationStore.(instanceRepositoryProvider)
	if !ok || info.SpendInstanceID == "" {
		return nil
	}
	repo := provider.Instances()
	link, err := repo.GoalForSession(ctx, info.ID)
	if err != nil || link.ID == "" {
		return err
	}
	return s.finishInstanceGoal(
		ctx,
		link,
		globaldb.GoalResult{Status: looppkg.StatusFailed, Failure: "goal_session_removed"},
	)
}

func (s *daemonLoopAPIService) controlStoppedSessionGoals(ctx context.Context, info *session.Info, remove bool) error {
	reader, ok := s.persistence.(sessionLoopWorkReader)
	if !ok {
		return errors.New("daemon: session Goal lifecycle reader is unavailable")
	}
	rows, err := reader.ListSessionLoopWork(
		ctx,
		store.ReadScope{ProfileID: info.ProfileID},
		info.WorkspaceID,
		info.ID,
		"",
	)
	if err != nil {
		return err
	}
	actor, err := actorpkg.DeriveDaemonContext("session-goal-lifecycle", "session-goal-lifecycle")
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		if !row.OwnsGoal {
			continue
		}
		var controlErr error
		if remove {
			controlErr = s.aggregate.CancelRun(ctx, looppkg.WorkspaceID(info.WorkspaceID), row.RunID,
				"Goal session removed by the operator", actor)
		} else {
			controlErr = s.aggregate.Pause(ctx, looppkg.WorkspaceID(info.WorkspaceID), row.RunID, actor)
		}
		if controlErr != nil {
			errs = append(errs, fmt.Errorf("settle stopped session Goal: %w", controlErr))
		}
	}
	return errors.Join(errs...)
}
