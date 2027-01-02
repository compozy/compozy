package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/diagnostics"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	instanceGoalSettled        = "settled"
	instanceGoalFailed         = "failed"
	goalBranchKey              = "branch"
	goalFailureKey             = "failure"
	instanceReportKindActivity = "activity"
)

type InstanceGoal struct {
	StartAttempts                             int64
	Cleared                                   bool
	ID, InstanceID, SessionID, RunID          string
	RequestKey, ObjectiveDigest, StartJSON    string
	WorktreeID, Branch, State, ResultReportID string
}

func instanceGoal(g sqlcgen.AgentInstanceGoal) InstanceGoal {
	return InstanceGoal{
		StartAttempts: g.StartAttempts, Cleared: g.Cleared != 0,
		ID: g.ID, InstanceID: g.InstanceID, SessionID: g.SessionID, RunID: g.RunID,
		RequestKey: g.RequestKey, ObjectiveDigest: g.ObjectiveDigest, StartJSON: g.StartJson,
		WorktreeID: g.WorktreeID, Branch: g.Branch, State: g.State, ResultReportID: g.ResultReportID,
	}
}

func (r *InstanceRepo) ReserveGoal(ctx context.Context, mainID string, g InstanceGoal) error {
	return r.executeWriteQuery(
		ctx,
		"globaldb.ReserveInstanceGoal",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			n, err := q.ReserveInstanceGoal(ctx, sqlcgen.ReserveInstanceGoalParams{
				ID: g.ID, InstanceID: g.InstanceID, SessionID: g.SessionID, MainSessionID: mainID,
				RequestKey: g.RequestKey, ObjectiveDigest: g.ObjectiveDigest, StartJson: g.StartJSON,
				CreatedAt: store.FormatTimestamp(r.now()),
			})
			if err == nil && n != 1 {
				return agentinstance.ErrConflict
			}
			return err
		},
	)
}

func (r *InstanceRepo) GoalForSession(ctx context.Context, sessionID string) (InstanceGoal, error) {
	row, err := r.readQueries.GetInstanceGoalForSession(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return InstanceGoal{}, nil
	}
	return instanceGoal(row), err
}

func (r *InstanceRepo) GoalForRequest(ctx context.Context, instanceID, key string) (InstanceGoal, error) {
	row, err := r.readQueries.GetInstanceGoalRequest(ctx, sqlcgen.GetInstanceGoalRequestParams{
		InstanceID: instanceID, RequestKey: key,
	})
	if !errors.Is(err, sql.ErrNoRows) {
		return instanceGoal(row), err
	}
	past, err := r.readQueries.GetPastInstanceGoalRequest(ctx, sqlcgen.GetPastInstanceGoalRequestParams{
		InstanceID: instanceID, RequestKey: key,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return InstanceGoal{}, nil
	}
	if err != nil {
		return InstanceGoal{}, err
	}
	link, err := r.GoalForSession(ctx, past.SessionID)
	link.RunID, link.ObjectiveDigest = past.ID, past.GoalObjectiveDigest
	link.RequestKey, link.State = key, instanceGoalSettled
	return link, err
}

// CurrentGoal prefers the open link even after a clock correction. A failed reservation
// must not hide a live Goal that belonged to the main session before adoption.
func (r *InstanceRepo) CurrentGoal(ctx context.Context, id string) (InstanceGoal, error) {
	row, err := r.readQueries.GetCurrentInstanceGoal(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return InstanceGoal{}, nil
	}
	return instanceGoal(row), err
}

func (r *InstanceRepo) Goals(ctx context.Context, id string, limit, offset int) ([]InstanceGoal, error) {
	rows, err := r.readQueries.ListInstanceGoals(ctx, sqlcgen.ListInstanceGoalsParams{
		InstanceID: id, PageLimit: int64(limit), PageOffset: int64(offset),
	})
	if err != nil {
		return nil, err
	}
	result := make([]InstanceGoal, 0, len(rows))
	for _, row := range rows {
		result = append(result, instanceGoal(row))
	}
	return result, nil
}

func (r *InstanceRepo) PendingGoals(ctx context.Context) ([]InstanceGoal, error) {
	rows, err := r.readQueries.PendingInstanceGoals(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]InstanceGoal, 0, len(rows))
	for _, row := range rows {
		result = append(result, instanceGoal(row))
	}
	return result, nil
}

func (r *InstanceRepo) SetGoalWorktree(ctx context.Context, g InstanceGoal) error {
	return r.executeWriteQuery(
		ctx,
		"globaldb.SetInstanceGoalWorktree",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			n, err := q.SetInstanceGoalWorktree(ctx, sqlcgen.SetInstanceGoalWorktreeParams{
				ID: g.ID, WorktreeID: g.WorktreeID, Branch: g.Branch,
			})
			if err == nil && n != 1 {
				return agentinstance.ErrConflict
			}
			return err
		},
	)
}

func attachInstanceGoal(ctx context.Context, exec globalSQLExecutor, run *looppkg.Run, previous looppkg.RunID) error {
	origin := run.Origin
	if origin.GoalLinkID == "" {
		return nil
	}
	return activateInstanceGoal(ctx, sqlcgen.New(exec), sqlcgen.ActivateInstanceGoalParams{
		ID: origin.GoalLinkID, SessionID: origin.SessionID, RequestKey: origin.GoalRequestKey,
		ObjectiveDigest: origin.GoalObjectiveDigest, RunID: string(run.ID), PreviousRun: string(previous),
	})
}

func activateInstanceGoal(ctx context.Context, q *sqlcgen.Queries, params sqlcgen.ActivateInstanceGoalParams) error {
	n, err := q.ActivateInstanceGoal(ctx, params)
	if err != nil {
		return fmt.Errorf("store: activate linked Goal: %w", err)
	}
	if n != 1 {
		return agentinstance.ErrConflict
	}
	return nil
}

// RecoverGoalRun also finds a terminal run if the daemon stopped before it activated the link.
func (r *InstanceRepo) RecoverGoalRun(ctx context.Context, g *InstanceGoal) (looppkg.Status, error) {
	run, err := r.readQueries.FindInstanceGoalRun(ctx, sqlcgen.FindInstanceGoalRunParams{
		GoalLinkID: g.ID, GoalRequestKey: g.RequestKey,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if g.State == "reserved" {
		err = r.executeWriteQuery(
			ctx,
			"globaldb.ActivateInstanceGoal",
			func(ctx context.Context, q *sqlcgen.Queries) error {
				return activateInstanceGoal(ctx, q, sqlcgen.ActivateInstanceGoalParams{
					ID:              g.ID,
					SessionID:       g.SessionID,
					RequestKey:      g.RequestKey,
					ObjectiveDigest: g.ObjectiveDigest,
					RunID:           run.ID,
				})
			},
		)
		if err != nil {
			return "", err
		}
		g.State, g.RunID, g.StartJSON = "active", run.ID, ""
	}
	return looppkg.Status(run.Status), nil
}

func (r *InstanceRepo) RecordGoalStartRetry(ctx context.Context, id string) error {
	return r.executeWriteQuery(
		ctx,
		"globaldb.RecordGoalStartRetry",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.RecordGoalStartRetry(ctx, id)
		},
	)
}

func (r *InstanceRepo) ClearGoalReservation(ctx context.Context, id string) error {
	return r.executeWriteQuery(
		ctx,
		"globaldb.ClearGoalReservation",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.ClearGoalReservation(ctx, id)
		},
	)
}

// The normal projection omits the verdict after Clear. The instance report still needs it.
func (r *InstanceRepo) GoalVerdict(
	ctx context.Context,
	ws looppkg.WorkspaceID,
	runID looppkg.RunID,
) (*goal.Turn, error) {
	row, err := r.readQueries.ReadLatestGoalSessionVerdict(ctx, string(runID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	turn, err := goalTurnFromGenerated(row, ws, runID)
	return &turn, err
}

type GoalResult struct {
	Status                                      looppkg.Status
	Failure, Objective, Outcome, BlockingIssues string
	Clear                                       bool
}

func (result GoalResult) payload(g InstanceGoal) ([]byte, error) {
	fields := map[string]string{
		"goal_session_id": g.SessionID, "session_id": g.SessionID, "run_id": g.RunID,
		goalBranchKey: g.Branch, "worktree_id": g.WorktreeID, "reason": "goal_result",
		"status":          string(result.Status),
		goalFailureKey:    diagnostics.RedactAndBound(result.Failure, 512),
		"objective":       diagnostics.RedactAndBound(result.Objective, 1024),
		"outcome":         diagnostics.RedactAndBound(result.Outcome, 128),
		"blocking_issues": diagnostics.RedactAndBound(result.BlockingIssues, 1024),
	}
	parts := []string{fields["status"]}
	for _, key := range []string{"objective", "outcome", "blocking_issues", goalFailureKey, goalBranchKey} {
		if fields[key] != "" {
			parts = append(parts, fields[key])
		}
	}
	fields[eventDetailKey] = strings.Join(parts, "\n")
	return json.Marshal(fields)
}

// The compare-and-set and the report share a transaction. A replaced run cannot publish a late result.
func (r *InstanceRepo) FinishGoal(ctx context.Context, g InstanceGoal, result GoalResult) error {
	reportID, err := store.NewID("arpt")
	if err != nil {
		return err
	}
	payload, err := result.payload(g)
	if err != nil {
		return err
	}
	source := "goal:" + g.RunID
	if g.RunID == "" {
		source = "goal-start:" + g.ID
	}
	state, kind := instanceGoalSettled, instanceReportKindActivity
	if result.Status == looppkg.StatusFailed {
		state, kind = instanceGoalFailed, instanceReportKindFailure
	}
	input := agentinstance.ReportInput{SourceKey: source, Kind: kind, Payload: payload}
	if err := input.Validate(); err != nil {
		return err
	}
	return r.withImmediateTransaction(ctx, "settle linked Goal", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		now := store.FormatTimestamp(r.now())
		n, err := q.FinishInstanceGoal(ctx, sqlcgen.FinishInstanceGoalParams{
			ID:             g.ID,
			RunID:          g.RunID,
			State:          state,
			ResultReportID: reportID,
			SettledAt:      now,
			Cleared:        int64(boolToInt(result.Clear)),
		})
		if err != nil || n == 0 {
			return err
		}
		return insertReportWithNotice(ctx, q, sqlcgen.InsertAgentInstanceReportParams{
			ID:         reportID,
			InstanceID: g.InstanceID,
			Kind:       kind,
			SourceKey:  source,
			Payload:    string(payload),
			CreatedAt:  now,
		}, &noticeRequest{})
	})
}
