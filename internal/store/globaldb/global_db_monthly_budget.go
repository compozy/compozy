package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func monthlyState(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, scope string,
	at time.Time,
) (sqlcgen.MonthlyBudgetState, error) {
	key := sqlcgen.ReadMonthlyBudgetStateParams{ProfileID: profile, Scope: scope, Month: agentinstance.BudgetMonth(at)}
	row, err := q.ReadMonthlyBudgetState(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return sqlcgen.MonthlyBudgetState{ProfileID: profile, Scope: scope, Month: key.Month}, nil
	}
	return row, err
}

func outstandingMonthlyPause(ctx context.Context, q *sqlcgen.Queries, profile, scope string) (sql.NullInt64, error) {
	stamp, err := q.ReadOutstandingMonthlyPause(
		ctx,
		sqlcgen.ReadOutstandingMonthlyPauseParams{ProfileID: profile, Scope: scope},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.NullInt64{}, nil
	}
	return stamp, err
}

func clearMonthlyResume(ctx context.Context, q *sqlcgen.Queries, profile, scope string, at time.Time) error {
	row, err := monthlyState(ctx, q, profile, scope, at)
	if err != nil || !row.ResumedAt.Valid {
		return err
	}
	// A local limit change must preserve the operator's exception to an active global pause.
	var global sql.NullInt64
	if scope != agentinstance.GlobalBudgetScope {
		global, err = outstandingMonthlyPause(ctx, q, profile, agentinstance.GlobalBudgetScope)
		if err != nil {
			return err
		}
	}
	if !global.Valid || row.ResumedAt.Int64 < global.Int64 {
		row.ResumedAt = sql.NullInt64{}
	}
	row.PausedAt = sql.NullInt64{}
	return q.WriteMonthlyBudgetState(ctx, sqlcgen.WriteMonthlyBudgetStateParams(row))
}

func monthlyScopeLimits(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, scope string,
) (agentinstance.MonthlyBudgetLimits, error) {
	if profile == "" || scope == "" {
		return agentinstance.MonthlyBudgetLimits{}, agentinstance.ErrScopeMismatch
	}
	if scope == agentinstance.GlobalBudgetScope {
		return globalMonthlyLimits(ctx, q)
	}
	owner, err := q.GetAgentInstance(ctx, scope)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (owner.ProfileID != profile || owner.ArchivedAt.Valid) {
		return agentinstance.MonthlyBudgetLimits{}, agentinstance.ErrNotFound
	}
	if err != nil {
		return agentinstance.MonthlyBudgetLimits{}, err
	}
	return instanceMonthlyLimits(owner)
}

func (r *InstanceRepo) MonthlyBudget(
	ctx context.Context,
	profile, scope string,
) (status agentinstance.MonthlyBudgetStatus, err error) {
	tx, err := r.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return status, err
	}
	defer func() {
		joinCleanupError(&err, rollbackTx(tx, "read monthly budget"))
	}()
	q := sqlcgen.New(tx)
	now := r.now()
	limits, err := monthlyScopeLimits(ctx, q, profile, scope)
	if err != nil {
		return status, err
	}
	row, err := monthlyState(ctx, q, profile, scope, now)
	if err != nil {
		return status, err
	}
	pause, err := outstandingMonthlyPause(ctx, q, profile, scope)
	if err != nil {
		return status, err
	}
	var used agentinstance.DailyBudgetUsage
	if limits.Enabled() {
		used, err = readMonthlyUsage(ctx, q, profile, scope, now)
		if err != nil {
			return status, err
		}
	}
	status = agentinstance.MonthlyBudgetStatus{
		Limits:           limits,
		Month:            row.Month,
		UsedTokens:       used.Tokens,
		HasUnpricedUsage: used.HasUnpricedUsage,
		Notified:         row.Notified80At.Valid,
		Paused:           pause.Valid,
		Resumed:          row.ResumedAt.Valid && !pause.Valid,
	}
	if used.USD != nil {
		status.UsedUSD, _ = used.USD.Float64()
	}
	if scope != agentinstance.GlobalBudgetScope && status.Resumed {
		global, err := outstandingMonthlyPause(ctx, q, profile, agentinstance.GlobalBudgetScope)
		if err != nil {
			return status, err
		}
		if global.Valid && global.Int64 > row.ResumedAt.Int64 {
			status.Resumed = false
		}
	}
	return status, nil
}

// ResumeMonthlyBudget never clears an independent daily or lifecycle pause.
// An instance resume during a global pause permits only that instance this month.
func (r *InstanceRepo) ResumeMonthlyBudget(ctx context.Context, profile, scope string) error {
	return r.executeWriteQuery(ctx, "resume monthly budget", func(ctx context.Context, q *sqlcgen.Queries) error {
		limits, err := monthlyScopeLimits(ctx, q, profile, scope)
		if err != nil {
			return err
		}
		now := r.now()
		row, err := monthlyState(ctx, q, profile, scope, now)
		if err != nil {
			return err
		}
		pause, err := outstandingMonthlyPause(ctx, q, profile, scope)
		if err != nil {
			return err
		}
		global, err := outstandingMonthlyPause(ctx, q, profile, agentinstance.GlobalBudgetScope)
		if err != nil {
			return err
		}
		if !pause.Valid && !global.Valid {
			return nil
		}
		// Resume overrides an exhausted limit. If the operator raised the limit
		// before resuming, the next crossing must pause work again.
		if row.PausedAt.Valid && limits.Enabled() {
			decision, err := monthlyDecision(ctx, q, profile, scope, now, limits)
			if err != nil {
				return err
			}
			if !decision.Exhausted {
				row.PausedAt = sql.NullInt64{}
			}
		}
		stamp := sql.NullInt64{Valid: true, Int64: now.UnixMicro()}
		if err := q.ResumeMonthlyPauses(
			ctx,
			sqlcgen.ResumeMonthlyPausesParams{ProfileID: profile, Scope: scope, Now: stamp},
		); err != nil {
			return err
		}
		row.ResumedAt = stamp
		return q.WriteMonthlyBudgetState(ctx, sqlcgen.WriteMonthlyBudgetStateParams(row))
	})
}

func monthlyDecision(
	ctx context.Context, q *sqlcgen.Queries, profile, scope string, at time.Time,
	limits agentinstance.MonthlyBudgetLimits,
) (agentinstance.MonthlyBudgetAssessment, error) {
	used, err := readMonthlyUsage(ctx, q, profile, scope, at)
	if err != nil {
		return agentinstance.MonthlyBudgetAssessment{}, err
	}
	return agentinstance.EvaluateMonthlyBudget(limits, used)
}

// assessMonthlyBudgets runs inside the same write transaction as receipts, limits and admission.
func assessMonthlyBudgets(
	ctx context.Context,
	q *sqlcgen.Queries,
	instance sqlcgen.AgentInstance,
	at time.Time,
) (bool, error) {
	local, err := instanceMonthlyLimits(instance)
	if err != nil {
		return false, err
	}
	global, err := globalMonthlyLimits(ctx, q)
	if err != nil {
		return false, err
	}
	profile := instance.ProfileID
	var notified bool
	for _, entry := range []struct {
		scope  string
		limits agentinstance.MonthlyBudgetLimits
	}{{instance.ID, local}, {agentinstance.GlobalBudgetScope, global}} {
		if !entry.limits.Enabled() {
			continue
		}
		decision, err := monthlyDecision(ctx, q, profile, entry.scope, at, entry.limits)
		if err != nil {
			return false, err
		}
		if !decision.Warn && !decision.Exhausted {
			continue
		}
		row, err := monthlyState(ctx, q, profile, entry.scope, at)
		if err != nil {
			return false, err
		}
		before := row
		stamp := sql.NullInt64{Valid: true, Int64: at.UnixMicro()}
		if decision.Exhausted && !row.PausedAt.Valid {
			row.PausedAt, row.ResumedAt = stamp, sql.NullInt64{}
		}
		if decision.Warn && !row.Notified80At.Valid {
			if !notified {
				notified, err = monthlyBudgetNotice(ctx, q, instance, entry.scope, at)
				if err != nil {
					return false, err
				}
			}
			if notified {
				row.Notified80At = stamp
			}
		}
		if row != before {
			if err := q.WriteMonthlyBudgetState(ctx, sqlcgen.WriteMonthlyBudgetStateParams(row)); err != nil {
				return false, err
			}
		}
	}
	return monthlyAdmission(ctx, q, profile, instance.ID, at)
}

func monthlyAdmission(ctx context.Context, q *sqlcgen.Queries, profile, id string, at time.Time) (bool, error) {
	pause, err := outstandingMonthlyPause(ctx, q, profile, id)
	if err != nil || pause.Valid {
		return false, err
	}
	global, err := outstandingMonthlyPause(ctx, q, profile, agentinstance.GlobalBudgetScope)
	if err != nil || !global.Valid {
		return err == nil, err
	}
	row, err := monthlyState(ctx, q, profile, id, at)
	if err != nil {
		return false, err
	}
	return row.ResumedAt.Valid && row.ResumedAt.Int64 >= global.Int64, nil
}

func monthlyBudgetNotice(
	ctx context.Context,
	q *sqlcgen.Queries,
	i sqlcgen.AgentInstance,
	scope string,
	at time.Time,
) (bool, error) {
	if !i.MainSessionID.Valid || i.MainSessionID.String == "" || i.ArchivedAt.Valid {
		return false, nil
	}
	if i.WorkspaceID != "" {
		muted, err := q.IsAttentionWorkspaceMuted(
			ctx,
			sqlcgen.IsAttentionWorkspaceMutedParams{ProfileID: i.ProfileID, WorkspaceID: i.WorkspaceID},
		)
		if err != nil || muted {
			return false, err
		}
	}
	id, err := store.NewID("onot") //nolint:misspell // Preserve the existing opaque notice ID prefix.
	if err != nil {
		return false, err
	}
	resource, body := "agent_instance", "This agent has used at least 80% of its monthly budget."
	if scope == agentinstance.GlobalBudgetScope {
		resource, body = globalDBResourceProfile, "Agents have used at least 80% of the shared monthly budget."
	}
	err = q.InsertOperatorNotice(ctx, sqlcgen.InsertOperatorNoticeParams{
		ID:          id,
		ProfileID:   i.ProfileID,
		WorkspaceID: sql.NullString{String: i.WorkspaceID, Valid: i.WorkspaceID != ""},
		SessionID:   i.MainSessionID.String,
		Kind:        globalDBNoticeWarning,
		Action:      "review_monthly_budget",
		Resource:    resource,
		Title:       "Monthly budget warning",
		Body:        body,
		CreatedAt:   store.FormatTimestamp(at),
	})
	return err == nil, err
}

// A rejected notification cannot roll back a provider receipt. The admission
// fence retries assessment before any later autonomous turn.
func monthlyReceipt(
	ctx context.Context,
	tx *store.WriteTx,
	receipt *sqlcgen.InsertTokenUsageReceiptParams,
	at time.Time,
) error {
	q := sqlcgen.New(tx)
	enabled, err := q.HasInstanceMonthlyLimits(ctx, receipt.InstanceID)
	if err != nil || enabled == 0 {
		return err
	}
	row, err := q.GetAgentInstance(ctx, receipt.InstanceID)
	if err != nil {
		return err
	}
	if row.ProfileID != receipt.ProfileID {
		return agentinstance.ErrScopeMismatch
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT monthly_budget_receipt"); err != nil {
		return err
	}
	if _, err := assessMonthlyBudgets(ctx, q, row, at); err != nil {
		if store.IsSQLiteBusy(err) {
			return err
		}
		if _, rollbackErr := tx.ExecContext(ctx, "ROLLBACK TO monthly_budget_receipt"); rollbackErr != nil {
			return errors.Join(err, rollbackErr)
		}
		slog.WarnContext(ctx, "Monthly budget assessment failed", "instance_id", row.ID, "error", err)
	}
	_, err = tx.ExecContext(ctx, "RELEASE monthly_budget_receipt")
	return err
}
