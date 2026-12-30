package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ agentinstance.InstanceStore = (*InstanceRepo)(nil)

func (r *InstanceRepo) BindMain(ctx context.Context, id, sessionID string) (agentinstance.Instance, error) {
	if err := r.checkReady(ctx, "bind instance main"); err != nil {
		return agentinstance.Instance{}, err
	}
	if sessionID == "" {
		return agentinstance.Instance{}, errors.New("agentinstance: main session id required")
	}
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"bind instance main",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			stamped, err := q.StampInstanceMainSession(
				ctx,
				sqlcgen.StampInstanceMainSessionParams{
					InstanceID: sql.NullString{String: id, Valid: true},
					SessionID:  sessionID,
				},
			)
			if err != nil {
				return err
			}
			if stamped != 1 {
				return agentinstance.ErrScopeMismatch
			}
			count, err := q.BindAgentInstanceMain(
				ctx,
				sqlcgen.BindAgentInstanceMainParams{
					ID:        id,
					SessionID: sql.NullString{String: sessionID, Valid: true},
					UpdatedAt: store.FormatTimestamp(r.now()),
				},
			)
			if err != nil {
				return err
			}
			if count != 1 {
				return agentinstance.ErrStarting
			}
			return nil
		},
	)
	if err != nil {
		return agentinstance.Instance{}, err
	}
	return r.Get(ctx, id)
}

func (r *InstanceRepo) DeleteUnstarted(ctx context.Context, id string) error {
	if err := r.checkReady(ctx, "delete unstarted instance"); err != nil {
		return err
	}
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"delete unstarted instance",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			if err := q.DetachFailedInstanceAttempts(ctx, sql.NullString{String: id, Valid: true}); err != nil {
				return err
			}
			_, err := q.DeleteUnstartedAgentInstance(ctx, id)
			return err
		},
	)
}
func (r *InstanceRepo) Pause(ctx context.Context, id, reason string) (agentinstance.PauseResult, error) {
	if err := r.checkReady(ctx, "pause instance"); err != nil {
		return agentinstance.PauseResult{}, err
	}
	var result agentinstance.PauseResult
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"pause instance wake",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			if err := q.CancelInstanceAutoPicks(
				ctx,
				sqlcgen.CancelInstanceAutoPicksParams{
					CanceledAt: sql.NullString{String: store.FormatTimestamp(r.now()), Valid: true},
					UpdatedAt:  store.FormatTimestamp(r.now()),
					InstanceID: id,
				},
			); err != nil {
				return err
			}
			if err := q.CancelInstanceWake(ctx, id); err != nil {
				return err
			}
			changed, err := q.PauseAgentInstance(ctx, sqlcgen.PauseAgentInstanceParams{
				ID: id, PauseReason: reason, UpdatedAt: store.FormatTimestamp(r.now()),
			})
			if err != nil {
				return err
			}
			row, err := q.GetAgentInstance(ctx, id)
			if err != nil {
				return err
			}
			result.Instance, err = instanceFromRow(row)
			result.Changed = changed == 1
			return err
		},
	)
	return result, err
}

func (r *InstanceRepo) Resume(
	ctx context.Context,
	id string,
	limit int,
	operator bool,
) (agentinstance.Instance, error) {
	if err := r.checkReady(ctx, "resume instance"); err != nil {
		return agentinstance.Instance{}, err
	}
	var result agentinstance.Instance
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"resume instance",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			row, err := q.GetAgentInstance(ctx, id)
			if err != nil {
				return err
			}
			if row.ArchivedAt.Valid {
				return agentinstance.ErrNotFound
			}
			latched, err := instanceActivationAuthority(ctx, q, row, operator)
			if err != nil {
				return err
			}
			if row.State == globalDBSessionStateStarting {
				return agentinstance.ErrStarting
			}

			if row.State == goalStatusPaused {
				row, err = resumePausedInstance(ctx, q, row, limit, latched, r.now)
				if err != nil {
					return err
				}
			}
			result, err = instanceFromRow(row)
			return err
		},
	)
	return result, err
}

func instanceActivationAuthority(
	ctx context.Context, q *sqlcgen.Queries, row sqlcgen.AgentInstance, operator bool,
) (int64, error) {
	if !operator && row.State == goalStatusPaused && agentinstance.OperatorOnlyResume(row.PauseReason) {
		return 0, agentinstance.ErrForbidden
	}
	latched, err := q.CountLatchedAgentInstanceBudgetPauses(ctx, row.ID)
	if err != nil {
		return 0, err
	}
	budgetPaused := latched > 0 || row.PauseReason == dailyBudgetPauseReason ||
		row.PauseReason == dailyBudgetRecoveryPauseReason
	if budgetPaused && !agentinstance.HasDailyBudgetResumeAuthority(ctx, operator) {
		return 0, agentinstance.ErrForbidden
	}
	return latched, nil
}

func resumePausedInstance(
	ctx context.Context, q *sqlcgen.Queries, row sqlcgen.AgentInstance,
	limit int, latched int64, clock func() time.Time,
) (sqlcgen.AgentInstance, error) {
	if err := checkDailyBudgetResume(ctx, q, row, clock()); err != nil {
		return sqlcgen.AgentInstance{}, err
	}
	id := row.ID
	count, err := q.CountActiveAgentInstances(ctx, row.ProfileID)
	if err != nil {
		return sqlcgen.AgentInstance{}, err
	}
	if count >= int64(limit) {
		return sqlcgen.AgentInstance{}, agentinstance.ErrLimit
	}
	if _, err := q.ResumeAgentInstance(
		ctx,
		sqlcgen.ResumeAgentInstanceParams{ID: id, UpdatedAt: store.FormatTimestamp(clock())},
	); err != nil {
		return sqlcgen.AgentInstance{}, err
	}
	if latched > 0 {
		if err := q.ClearLatchedAgentInstanceBudgetPause(ctx, id); err != nil {
			return sqlcgen.AgentInstance{}, err
		}
	}
	if err := q.ResetInstanceUnattended(ctx, sqlcgen.ResetInstanceUnattendedParams{
		InstanceID: id, Now: store.FormatTimestamp(clock()),
	}); err != nil {
		return sqlcgen.AgentInstance{}, err
	}
	if err := q.ResetInstanceWakeStreaks(ctx, id); err != nil {
		return sqlcgen.AgentInstance{}, err
	}
	return q.GetAgentInstance(ctx, id)
}

func checkDailyBudgetResume(
	ctx context.Context, q *sqlcgen.Queries, row sqlcgen.AgentInstance, now time.Time,
) error {
	limits, configured, err := turnBudgetLimits(ctx, q, row.ID)
	if err != nil || !configured {
		return err
	}
	generation, err := dailyBudgetRecoveryGeneration(ctx, q, row.ID)
	if err != nil {
		return err
	}
	if generation != 0 || row.PauseReason == dailyBudgetRecoveryPauseReason {
		return fmt.Errorf("%w: instance daily budget ledger recovery is incomplete", agentinstance.ErrPaused)
	}
	uncertain, err := countUncertainBudgetDay(ctx, q, row.ID, now)
	if err == nil && !uncertain {
		uncertain, err = uncertainMonthlySpend(ctx, q, row.ProfileID, row.ID, now)
	}
	if err != nil {
		return err
	}
	if uncertain {
		return fmt.Errorf("%w: %w", agentinstance.ErrPaused, agentinstance.ErrBudgetHistoryUncertain)
	}
	if limits.Tokens == nil && limits.USD == nil {
		return nil
	}
	usage, err := readDailyBudgetUsage(ctx, q, row.ProfileID, row.ID, store.LocalDay(now))
	if err != nil {
		return err
	}
	assessment, err := agentinstance.EvaluateDailyBudget(limits, usage, false)
	if err != nil {
		return err
	}
	if assessment.Exhausted {
		return fmt.Errorf("%w: daily budget remains exhausted", agentinstance.ErrPaused)
	}
	return nil
}

func (r *InstanceRepo) Archive(ctx context.Context, id string) (agentinstance.Instance, error) {
	if err := r.checkReady(ctx, "archive instance"); err != nil {
		return agentinstance.Instance{}, err
	}
	now := store.FormatTimestamp(r.now())
	err := r.withImmediateTransaction(
		ctx,
		"archive instance wake",
		func(tx globalSQLExecutor) error {
			q := sqlcgen.New(tx)
			at := sql.NullString{String: now, Valid: true}
			if err := q.CancelInstanceAutoPicks(
				ctx,
				sqlcgen.CancelInstanceAutoPicksParams{
					CanceledAt: at,
					UpdatedAt:  now,
					InstanceID: id,
				},
			); err != nil {
				return err
			}
			if err := cancelArchivedApprovals(ctx, q, id, r.now()); err != nil {
				return err
			}
			if err := q.CancelInstanceWake(ctx, id); err != nil {
				return err
			}
			if err := q.CancelArchivedActs(
				ctx,
				sqlcgen.CancelArchivedActsParams{InstanceID: id, EndedAt: at},
			); err != nil {
				return err
			}
			if err := q.CancelInstanceLineageInputs(
				ctx,
				sqlcgen.CancelInstanceLineageInputsParams{
					InstanceID: id,
					Now:        at,
				},
			); err != nil {
				return err
			}

			main, err := q.ArchiveAgentInstance(ctx, sqlcgen.ArchiveAgentInstanceParams{
				ID: id, ArchivedAt: at, UpdatedAt: now,
			})
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil || !main.Valid {
				return err
			}
			// Only the session manager can stop a live main. Refuse a live successor and roll back the archive.
			if err := captureSessionCredentials(ctx, tx, main.String); err != nil {
				return err
			}
			changed, err := q.ArchiveInstanceMain(ctx, sqlcgen.ArchiveInstanceMainParams{
				SessionID: main.String, Now: at,
			})
			if err != nil {
				return err
			}
			if changed == 0 {
				return &store.SessionArchiveLiveMemberError{SessionID: main.String}
			}
			return nil
		},
	)
	if err != nil {
		return agentinstance.Instance{}, err
	}
	return r.Get(ctx, id)
}

func (r *InstanceRepo) Unarchive(
	ctx context.Context,
	id string,
	limit int,
	operator bool,
) (agentinstance.Instance, error) {
	if err := r.checkReady(ctx, "unarchive instance"); err != nil {
		return agentinstance.Instance{}, err
	}
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"unarchive instance",
		func(ctx context.Context, q *sqlcgen.Queries) (agentinstance.Instance, error) {
			row, err := q.GetAgentInstance(ctx, id)
			if errors.Is(err, sql.ErrNoRows) {
				return agentinstance.Instance{}, agentinstance.ErrNotFound
			}
			if err != nil {
				return agentinstance.Instance{}, err
			}
			if !row.ArchivedAt.Valid {
				return instanceFromRow(row)
			}
			if err := checkInstanceRestore(ctx, q, row, limit, operator, r.now()); err != nil {
				return agentinstance.Instance{}, err
			}
			if err := q.UnarchiveInstanceMain(ctx, id); err != nil {
				return agentinstance.Instance{}, err
			}
			if err := q.UnarchiveAgentInstance(
				ctx,
				sqlcgen.UnarchiveAgentInstanceParams{ID: id, UpdatedAt: store.FormatTimestamp(r.now())},
			); err != nil {
				return agentinstance.Instance{}, err
			}
			if err := q.ClearLatchedAgentInstanceBudgetPause(ctx, id); err != nil {
				return agentinstance.Instance{}, err
			}
			row, err = q.GetAgentInstance(ctx, id)
			if err != nil {
				return agentinstance.Instance{}, err
			}
			return instanceFromRow(row)
		},
	)
}

func checkInstanceRestore(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.AgentInstance,
	limit int,
	operator bool,
	now time.Time,
) error {
	_, err := q.FindLiveAgentInstance(ctx, sqlcgen.FindLiveAgentInstanceParams{
		ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID, AgentName: row.AgentName,
	})
	if err == nil {
		return agentinstance.ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if row.WorkspaceID != "" {
		workspace, err := q.GetWorkspace(ctx, row.WorkspaceID)
		if err != nil {
			return err
		}
		if workspace.ArchivedAt.Valid {
			return store.ErrWorkspaceArchived
		}
	}
	count, err := q.CountActiveAgentInstances(ctx, row.ProfileID)
	if err != nil {
		return err
	}
	if count >= int64(limit) {
		return agentinstance.ErrLimit
	}
	if _, err := instanceActivationAuthority(ctx, q, row, operator); err != nil {
		return err
	}
	return checkDailyBudgetResume(ctx, q, row, now)
}

func (r *InstanceRepo) List(ctx context.Context, query agentinstance.ListQuery) ([]agentinstance.Instance, error) {
	if err := r.checkReady(ctx, "list instances"); err != nil {
		return nil, err
	}
	oneProfile := query.ProfileID != ""
	if oneProfile == query.AllProfiles || query.Limit < 1 || query.Limit > 100 {
		return nil, errors.New("instance list requires one profile or all profiles and limit from 1 to 100")
	}
	all, allProfiles, includeArchived := 0, 0, 0
	if query.AllWorkspaces {
		all = 1
	}
	if query.AllProfiles {
		allProfiles = 1
	}
	if query.IncludeArchived {
		includeArchived = 1
	}
	rows, err := r.readQueries.ListAgentInstances(
		ctx,
		sqlcgen.ListAgentInstancesParams{
			AllProfiles:     allProfiles,
			ProfileID:       query.ProfileID,
			WorkspaceID:     query.WorkspaceID,
			AllWorkspaces:   all,
			AfterID:         query.AfterID,
			AgentName:       query.AgentName,
			State:           query.State,
			IncludeArchived: includeArchived,
			PageLimit:       int64(query.Limit),
		},
	)
	if err != nil {
		return nil, err
	}
	result := make([]agentinstance.Instance, 0, len(rows))
	for _, row := range rows {
		instance, err := instanceFromRow(row)
		if err != nil {
			return nil, err
		}
		result = append(result, instance)
	}
	return result, nil
}

func (r *InstanceRepo) CountActive(ctx context.Context, profileID string) (int64, error) {
	if err := r.checkReady(ctx, "count active instances"); err != nil {
		return 0, err
	}
	return r.readQueries.CountActiveAgentInstances(ctx, profileID)
}

func (r *InstanceRepo) HeldWakes(ctx context.Context, instanceID string) (int64, error) {
	if err := r.checkReady(ctx, "count held instance wakes"); err != nil {
		return 0, err
	}
	return r.readQueries.CountHeldInstanceInputs(ctx, sqlcgen.CountHeldInstanceInputsParams{InstanceID: instanceID})
}

func (r *InstanceRepo) NeedsAttention(ctx context.Context, instanceID string) (bool, error) {
	rows, err := r.InstanceCatalog(ctx, []string{instanceID}, false)
	return len(rows) != 0 && rows[0].Signal.Column == store.SessionBoardNeedsYou, err
}

// HasLiveInteractions prevents acknowledgement from hiding requests that still have a runtime.
func (r *InstanceRepo) HasLiveInteractions(ctx context.Context, instanceID string) (bool, error) {
	if err := r.checkReady(ctx, "read instance live interactions"); err != nil {
		return false, err
	}
	value, err := r.readQueries.InstanceHasLiveInteractions(ctx, instanceID)
	return value, err
}
