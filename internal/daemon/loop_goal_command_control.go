package daemon

import (
	"context"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
)

const goalControlStale = session.GoalReasonCode(looppkg.ReasonCodeGoalControlStale)

func staleGoalControl(expected string, current *session.GoalSnapshot) session.GoalDispatchDecision {
	if expected == "" {
		// Unconditional controls have always returned a conflict without a snapshot.
		current = nil
	}
	return goalCommandErrorDecision(goalControlStale, current)
}

func (s *daemonLoopAPIService) goalControlFailure(ctx context.Context, ws, id, expected string,
	cause error,
) (session.GoalDispatchDecision, error) {
	decision, err := s.commandErrorDecision(ctx, ws, id, cause)
	if expected != "" && err == nil && decision.Result != nil && decision.Result.ReasonCode != nil &&
		*decision.Result.ReasonCode == goalControlStale {
		return s.instanceGoalConflict(ctx, ws, id, goalControlStale)
	}
	return decision, err
}

func (s *daemonLoopAPIService) statusSessionGoal(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (session.GoalDispatchDecision, error) {
	snapshot, err := s.GetSessionGoal(ctx, workspaceID, sessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if snapshot == nil {
		return goalCommandErrorDecision(session.GoalReasonNotActive, nil), nil
	}
	return goalCommandSuccessDecision(session.GoalOutcomeStatus, snapshot, nil), nil
}

func (s *daemonLoopAPIService) pauseSessionGoal(
	ctx context.Context,
	workspaceID string,
	sessionID, expectedRunID string,
	actor actorpkg.Context,
) (session.GoalDispatchDecision, error) {
	snapshot, run, decision, err := s.activeSessionGoal(ctx, workspaceID, sessionID, expectedRunID)
	if err != nil || decision.Result != nil {
		return decision, err
	}
	if err := s.aggregate.Pause(ctx, run.WorkspaceID, run.ID, actor); err != nil {
		return s.goalControlFailure(ctx, workspaceID, sessionID, expectedRunID, err)
	}
	post, err := s.GetSessionGoal(ctx, workspaceID, sessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if post == nil {
		return goalCommandSuccessDecision(session.GoalOutcomeCleared, nil, nil), nil
	}
	if post.RunID != snapshot.RunID {
		return staleGoalControl(expectedRunID, post), nil
	}
	return goalCommandSuccessDecision(session.GoalOutcomePaused, post, nil), nil
}

func (s *daemonLoopAPIService) resumeSessionGoal(
	ctx context.Context,
	workspaceID string,
	sessionID, expectedRunID string,
	actor actorpkg.Context,
) (session.GoalDispatchDecision, error) {
	if _, reason, err := s.sessionGoalOrigin(ctx, workspaceID, sessionID); err != nil || reason != "" {
		return goalCommandErrorDecision(reason, nil), err
	}
	_, run, decision, err := s.activeSessionGoal(ctx, workspaceID, sessionID, expectedRunID)
	if err != nil || decision.Result != nil {
		return decision, err
	}
	switch run.Status {
	case looppkg.StatusPaused:
		err = s.aggregate.Resume(ctx, run.WorkspaceID, run.ID, actor)
	case looppkg.StatusRunning:
		err = s.aggregate.Resume(ctx, run.WorkspaceID, run.ID, actor)
	case looppkg.StatusNeedsApproval:
		if strings.TrimSpace(string(run.ActiveGateID)) == "" {
			return session.GoalDispatchDecision{}, fmt.Errorf(
				"%w: active Goal approval has no gate identity",
				looppkg.ErrTransitionConflict,
			)
		}
		err = s.aggregate.Approve(
			ctx,
			run.WorkspaceID,
			run.ID,
			run.ActiveGateID,
			looppkg.GateDecisionApprove,
			actor,
		)
	default:
		return goalCommandErrorDecision(session.GoalReasonNotActive, nil), nil
	}
	if err != nil {
		return s.goalControlFailure(ctx, workspaceID, sessionID, expectedRunID, err)
	}
	post, err := s.GetSessionGoal(ctx, workspaceID, sessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if post == nil {
		return goalCommandSuccessDecision(session.GoalOutcomeCleared, nil, nil), nil
	}
	if post.RunID != string(run.ID) {
		return staleGoalControl(expectedRunID, post), nil
	}
	return goalCommandSuccessDecision(session.GoalOutcomeResumed, post, nil), nil
}

func (s *daemonLoopAPIService) clearSessionGoal(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	actor actorpkg.Context,
) (session.GoalDispatchDecision, error) {
	err := s.aggregate.ClearInlineGoal(
		ctx,
		looppkg.WorkspaceID(strings.TrimSpace(workspaceID)),
		strings.TrimSpace(sessionID),
		actor,
	)
	if err != nil {
		return s.commandErrorDecision(ctx, workspaceID, sessionID, err)
	}
	return goalCommandSuccessDecision(session.GoalOutcomeCleared, nil, nil), nil
}

func (s *daemonLoopAPIService) stopSessionGoal(
	ctx context.Context,
	workspaceID string,
	sessionID, expectedRunID string,
	actor actorpkg.Context,
) (session.GoalDispatchDecision, error) {
	snapshot, err := s.GetSessionGoal(ctx, workspaceID, sessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if snapshot == nil {
		return goalCommandErrorDecision(session.GoalReasonNotActive, nil), nil
	}
	if expectedRunID != "" && snapshot.RunID != expectedRunID {
		return goalCommandErrorDecision(goalControlStale, snapshot), nil
	}
	if snapshot.Live {
		cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultShutdownTimeout)
		defer cancel()
		if err := s.aggregate.CancelRun(cancelCtx, looppkg.WorkspaceID(workspaceID), looppkg.RunID(snapshot.RunID),
			"Goal stopped by the operator", actor); err != nil {
			return s.goalControlFailure(ctx, workspaceID, sessionID, expectedRunID, err)
		}
	}
	post, err := s.GetSessionGoal(ctx, workspaceID, sessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if post == nil {
		// A concurrent Clear owns visibility after cancellation has committed.
		return goalCommandSuccessDecision(session.GoalOutcomeCleared, nil, nil), nil
	}
	if post.RunID != snapshot.RunID {
		return staleGoalControl(expectedRunID, post), nil
	}
	return goalCommandSuccessDecision(session.GoalOutcomeStopped, post, nil), nil
}

func (s *daemonLoopAPIService) activeSessionGoal(
	ctx context.Context,
	workspaceID string,
	sessionID, expectedRunID string,
) (
	*session.GoalSnapshot,
	*looppkg.Run,
	session.GoalDispatchDecision,
	error,
) {
	snapshot, err := s.GetSessionGoal(ctx, workspaceID, sessionID)
	if err != nil {
		return nil, nil, session.GoalDispatchDecision{}, err
	}
	if snapshot != nil && expectedRunID != "" && snapshot.RunID != expectedRunID {
		return nil, nil, goalCommandErrorDecision(goalControlStale, snapshot), nil
	}
	if snapshot == nil || !snapshot.Live {
		return nil, nil, goalCommandErrorDecision(session.GoalReasonNotActive, nil), nil
	}
	run, err := s.aggregate.Get(
		ctx,
		looppkg.WorkspaceID(strings.TrimSpace(workspaceID)),
		looppkg.RunID(strings.TrimSpace(snapshot.RunID)),
	)
	if err != nil {
		return nil, nil, session.GoalDispatchDecision{}, err
	}
	return snapshot, run, session.GoalDispatchDecision{}, nil
}
