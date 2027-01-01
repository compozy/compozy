package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/diagnostics"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

// A canceled reservation has no run. Its terminal link fences a concurrent activation.
func (s *daemonLoopAPIService) cancelGoalReservation(ctx context.Context, instance agentinstance.Instance,
	link globaldb.InstanceGoal, cmd session.GoalCommand, actor actorpkg.Context,
) (session.GoalDispatchDecision, error) {
	clearGoal := cmd.Verb == session.GoalCommandVerbClear
	if !clearGoal && cmd.Verb != session.GoalCommandVerbStop {
		return goalCommandErrorDecision(session.GoalReasonNotActive, nil), nil
	}
	repo, err := s.instanceGoals()
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if link.State == goalReserved {
		result := globaldb.GoalResult{Status: looppkg.StatusCanceled, Clear: clearGoal}
		if err := s.finishInstanceGoal(ctx, link, result); err != nil {
			return session.GoalDispatchDecision{}, err
		}
		current, err := repo.GoalForSession(ctx, link.SessionID)
		if err != nil {
			return session.GoalDispatchDecision{}, err
		}
		if current.RunID != "" {
			// Activation won. Control that run instead of canceling the session under it.
			return s.controlInstanceGoal(ctx, instance, current, cmd, nil, actor)
		}
		link = current
	}
	if value, ok := s.goalStarts.Load(link.ID); ok {
		if cancel, ok := value.(context.CancelFunc); ok {
			cancel()
		}
	}
	if err := s.stopGoalSession(ctx, link); err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if clearGoal {
		if !link.Cleared {
			if err := repo.ClearGoalReservation(ctx, link.ID); err != nil {
				return session.GoalDispatchDecision{}, err
			}
		}
		return goalCommandSuccessDecision(session.GoalOutcomeCleared, nil, nil), nil
	}
	if link.Cleared || link.State != goalSettled {
		return goalCommandErrorDecision(session.GoalReasonNotActive, nil), nil
	}
	return s.replayInstanceGoal(ctx, instance.WorkspaceID, link, link.ObjectiveDigest)
}

const maxGoalStartAttempts = 3

func permanentGoalStartError(err error) bool {
	_, refused := errors.AsType[*worktree.RefusalError](err)
	return refused || errors.Is(err, workspacepkg.ErrWorkspaceNotFound) ||
		errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) || errors.Is(err, agentinstance.ErrScopeMismatch) ||
		errors.Is(err, agentinstance.ErrForbidden) || errors.Is(err, session.ErrSessionNotFound) ||
		errors.Is(err, store.ErrSessionNotFound) || errors.Is(err, session.ErrSessionNotActive) ||
		errors.Is(err, worktree.ErrDeniedByHook) || errors.Is(err, worktree.ErrMissing) ||
		errors.Is(err, worktree.ErrNotFound) || errors.Is(err, looppkg.ErrValidation)
}

func (s *daemonLoopAPIService) recordGoalStartError(ctx context.Context, link globaldb.InstanceGoal,
	decision session.GoalDispatchDecision, cause error,
) (session.GoalDispatchDecision, error) {
	if decision.Result != nil && decision.Result.ReasonCode != nil && *decision.Result.ReasonCode != "" {
		return decision, errors.Join(cause, s.failGoalStart(ctx, link, string(*decision.Result.ReasonCode)))
	}
	reason := "goal_start_failed"
	if cause != nil {
		reason = diagnostics.RedactAndBound(cause.Error(), 512)
	}
	if cause != nil && !permanentGoalStartError(cause) && link.StartAttempts+1 < maxGoalStartAttempts {
		repo, err := s.instanceGoals()
		if err != nil {
			return decision, errors.Join(cause, err)
		}
		err = repo.RecordGoalStartRetry(ctx, link.ID)
		return decision, errors.Join(cause, err)
	}
	return decision, errors.Join(cause, s.failGoalStart(ctx, link, reason))
}

func (s *daemonLoopAPIService) finishInstanceGoal(ctx context.Context, link globaldb.InstanceGoal,
	result globaldb.GoalResult,
) error {
	repo, err := s.instanceGoals()
	if err != nil {
		return err
	}
	if link.RunID == "" {
		var data instanceGoalStart
		if link.StartJSON != "" {
			if err := json.Unmarshal([]byte(link.StartJSON), &data); err == nil {
				result.Objective = data.Objective
			}
		}
	} else {
		instance, err := repo.Get(ctx, link.InstanceID)
		if err != nil {
			return err
		}
		snapshot, err := s.linkedSnapshot(ctx, instance.WorkspaceID, link, true)
		if err != nil && !errors.Is(err, looppkg.ErrRunNotFound) {
			return err
		}
		if snapshot != nil {
			addGoalReportSummary(&result, snapshot)
		}
	}
	return repo.FinishGoal(ctx, link, result)
}

func addGoalReportSummary(result *globaldb.GoalResult, snapshot *session.GoalSnapshot) {
	result.Objective = snapshot.Objective
	if snapshot.LastVerdict == nil {
		return
	}
	result.Outcome = snapshot.LastVerdict.Outcome
	var issues []string
	for _, issue := range snapshot.LastVerdict.BlockingIssues {
		if len(issues) >= 5 {
			break
		}
		issues = append(issues, diagnostics.RedactAndBound(issue.ID+" "+issue.Note, 256))
	}
	result.BlockingIssues = strings.Join(issues, "\n")
}
