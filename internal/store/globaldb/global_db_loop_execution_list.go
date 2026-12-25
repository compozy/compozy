package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// SummarizeLoopExecutions returns daily worker and Goal-segment outcome rollups (coordinators excluded).
func (g *LoopExecutionRepo) SummarizeLoopExecutions(
	ctx context.Context,
	query execution.SummaryQuery,
) (summary execution.Summary, err error) {
	if err := g.checkReady(ctx, "summarize loop executions"); err != nil {
		return execution.Summary{}, err
	}
	normalized, err := query.Normalize()
	if err != nil {
		return execution.Summary{}, err
	}
	loc, err := execution.ResolveSummaryTimeZone(normalized.TimeZone)
	if err != nil {
		return execution.Summary{}, err
	}
	where, args := buildExecutionScopeWhere(&normalized.Scope)
	where = append(where,
		"e.kind IN ('worker', 'goal_segment')",
		"e.ended_at IS NOT NULL",
		"e.status IN ('completed', 'failed', 'canceled', 'needs_attention')",
	)
	if !normalized.EndedSince.IsZero() {
		where = append(where, "e.ended_at >= ?")
		args = append(args, store.FormatTimestamp(normalized.EndedSince.UTC()))
	}
	// #nosec G202 -- predicates are fixed templates with bound placeholders only.
	sqlQuery := `SELECT
		CAST(e.ended_at AS TEXT),
		e.status,
		EXISTS (
			SELECT 1 FROM loop_executions AS succ WHERE succ.previous_execution_id = e.id
		) AS replaced
		FROM loop_executions AS e
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY e.ended_at ASC`
	rows, err := g.queryRead(ctx, sqlQuery, args...)
	if err != nil {
		return execution.Summary{}, fmt.Errorf("store: summarize loop executions: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "loop execution summary") }()
	buckets := make(map[string]*execution.Day)
	for rows.Next() {
		var endedAtRaw, status string
		var replaced bool
		if scanErr := rows.Scan(&endedAtRaw, &status, &replaced); scanErr != nil {
			return execution.Summary{}, fmt.Errorf("store: scan loop execution summary row: %w", scanErr)
		}
		endedAt, parseErr := parseSummaryTimestamp(endedAtRaw)
		if parseErr != nil {
			return execution.Summary{}, fmt.Errorf("store: parse loop execution ended_at: %w", parseErr)
		}
		dateKey := endedAt.In(loc).Format("2006-01-02")
		day, ok := buckets[dateKey]
		if !ok {
			day = &execution.Day{Date: dateKey}
			buckets[dateKey] = day
		}
		incrementExecutionSummaryDay(day, status, replaced)
	}
	if err := rows.Err(); err != nil {
		return execution.Summary{}, fmt.Errorf("store: iterate loop execution summary: %w", err)
	}
	return execution.Summary{Days: sortedExecutionSummaryDays(buckets)}, nil
}

func incrementExecutionSummaryDay(day *execution.Day, status string, replaced bool) {
	if replaced {
		day.Replaced++
		return
	}
	switch status {
	case string(execution.StatusCompleted):
		day.Finished++
	case string(execution.StatusFailed), string(execution.StatusNeedsAttention):
		day.Failed++
	case string(execution.StatusCanceled):
		day.Canceled++
	}
}

func sortedExecutionSummaryDays(buckets map[string]*execution.Day) []execution.Day {
	if len(buckets) == 0 {
		return []execution.Day{}
	}
	keys := make([]string, 0, len(buckets))
	for dateKey := range buckets {
		keys = append(keys, dateKey)
	}
	slices.Sort(keys)
	days := make([]execution.Day, 0, len(keys))
	for _, dateKey := range keys {
		days = append(days, *buckets[dateKey])
	}
	return days
}

func parseSummaryTimestamp(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if parsed, err := store.ParseTimestamp(trimmed); err == nil {
		return parsed, nil
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05.999999999 -0700 MST",
	} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported summary timestamp %q", raw)
}

// LoopExecutionClaimable reports whether the claim of a queued execution can succeed now. A paused
// scheduler, run, node or profile keeps the execution queued without a claim.
func (g *LoopExecutionRepo) LoopExecutionClaimable(
	ctx context.Context,
	executionID string,
	cellEpoch int64,
) (bool, error) {
	if err := g.checkReady(ctx, "read loop execution claim eligibility"); err != nil {
		return false, err
	}
	claimable, err := g.readQueries.CheckLoopExecutionClaimEligibility(
		ctx,
		sqlcgen.CheckLoopExecutionClaimEligibilityParams{
			ID:        strings.TrimSpace(executionID),
			CellEpoch: sql.NullInt64{Int64: cellEpoch, Valid: true},
		},
	)
	if err != nil {
		return false, fmt.Errorf("store: read claim eligibility for %q: %w", executionID, err)
	}
	return claimable, nil
}

// ListExecutionsByStatus returns executions matching any of the supplied statuses.
func (g *LoopExecutionRepo) ListExecutionsByStatus(
	ctx context.Context,
	statuses []execution.Status,
) (results []execution.Execution, err error) {
	if err := g.checkReady(ctx, "list loop executions by status"); err != nil {
		return nil, err
	}
	if len(statuses) == 0 {
		return []execution.Execution{}, nil
	}
	placeholders := make([]string, 0, len(statuses))
	args := make([]any, 0, len(statuses))
	for _, status := range statuses {
		normalized := status.Normalize()
		if !normalized.Valid() {
			return nil, fmt.Errorf("%w: invalid execution status %q", execution.ErrValidation, status)
		}
		placeholders = append(placeholders, "?")
		args = append(args, string(normalized))
	}
	// #nosec G202 -- placeholders are static '?' markers with bound arguments.
	query := `SELECT ` + loopExecutionSelectColumns + `
		FROM loop_executions AS e
		LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
		WHERE e.status IN (` + strings.Join(placeholders, ", ") + `)
		ORDER BY e.queued_at ASC, e.id ASC`
	rows, err := g.queryRead(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list loop executions by status: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "loop executions by status") }()
	results = make([]execution.Execution, 0)
	for rows.Next() {
		scanned, scanErr := scanLoopExecutionRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan loop execution by status: %w", scanErr)
		}
		parsed, mapErr := executionFromRow(&scanned)
		if mapErr != nil {
			return nil, mapErr
		}
		results = append(results, parsed)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate loop executions by status: %w", err)
	}
	return results, nil
}

// ListExecutionsBySession returns all executions bound to one session ID.
func (g *LoopExecutionRepo) ListExecutionsBySession(
	ctx context.Context,
	sessionID string,
) ([]execution.Execution, error) {
	if err := g.checkReady(ctx, "list loop executions by session"); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(sessionID)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: session_id is required", execution.ErrValidation)
	}
	rows, err := g.readQueries.ListLoopExecutionsBySession(ctx, sql.NullString{String: trimmed, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("store: list loop executions for session %q: %w", trimmed, err)
	}
	out := make([]execution.Execution, 0, len(rows))
	for i := range rows {
		parsed, mapErr := executionFromSessionRow(&rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, parsed)
	}
	return out, nil
}

// ListOpenExecutions returns all non-terminal executions across all profiles and workspaces.
func (g *LoopExecutionRepo) ListOpenExecutions(ctx context.Context) ([]execution.Execution, error) {
	if err := g.checkReady(ctx, "list open loop executions"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListOpenLoopExecutions(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list open loop executions: %w", err)
	}
	out := make([]execution.Execution, 0, len(rows))
	for i := range rows {
		parsed, mapErr := executionFromOpenRow(&rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, parsed)
	}
	return out, nil
}

// ListLoopRunExecutions returns all executions belonging to one Loop run ordered chronologically.
func (g *LoopExecutionRepo) ListLoopRunExecutions(
	ctx context.Context,
	loopRunID string,
) ([]execution.Execution, error) {
	if err := g.checkReady(ctx, "list loop run executions"); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(loopRunID)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: loop_run_id is required", execution.ErrValidation)
	}
	rows, err := g.readQueries.ListLoopRunExecutions(ctx, trimmed)
	if err != nil {
		return nil, fmt.Errorf("store: list loop run %q executions: %w", trimmed, err)
	}
	out := make([]execution.Execution, 0, len(rows))
	for i := range rows {
		parsed, mapErr := executionFromRunRow(&rows[i])
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, parsed)
	}
	return out, nil
}

// CountActiveWorkspaceExecutionLeases counts the actions that work in one project workspace across
// profiles. Coordinators and Goals in a verified wait hold a lease but do not use a place.
// User scope ("") is exempt from workspace caps and always returns 0.
func (g *LoopExecutionRepo) CountActiveWorkspaceExecutionLeases(
	ctx context.Context,
	workspaceID string,
	now time.Time,
) (int, error) {
	if err := g.checkReady(ctx, "count active workspace execution leases"); err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(workspaceID)
	if trimmed == "" {
		return 0, nil
	}
	if now.IsZero() {
		now = g.now().UTC()
	}
	count, err := g.readQueries.CountActiveWorkspaceExecutionLeases(
		ctx,
		sqlcgen.CountActiveWorkspaceExecutionLeasesParams{
			WorkspaceID: trimmed,
			Now:         nullableExecTime(now),
		},
	)
	if err != nil {
		return 0, fmt.Errorf("store: count active workspace %q execution leases: %w", trimmed, err)
	}
	return int(count), nil
}

// ListQueuedLoopCoordinatorWorkspaces lists distinct workspaces with claimable queued coordinators.
func (g *LoopExecutionRepo) ListQueuedLoopCoordinatorWorkspaces(
	ctx context.Context,
	scope actor.ReadScope,
) ([]string, error) {
	if err := g.checkReady(ctx, "list queued loop coordinator workspaces"); err != nil {
		return nil, err
	}
	scope.ProfileID = strings.TrimSpace(scope.ProfileID)
	if err := scope.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", execution.ErrValidation, err)
	}
	workspaces, err := g.readQueries.ListQueuedLoopCoordinatorWorkspaces(
		ctx,
		sqlcgen.ListQueuedLoopCoordinatorWorkspacesParams{
			AllProfiles: scope.AllProfiles,
			ProfileID:   scope.ProfileID,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("store: list queued loop coordinator workspaces: %w", err)
	}
	return workspaces, nil
}

// NextQueuedLoopCoordinator returns the next claimable queued coordinator execution in scope,
// including coordinators for watching Loops so durable wakes can be consumed.
func (g *LoopExecutionRepo) NextQueuedLoopCoordinator(
	ctx context.Context,
	scope execution.Scope,
) (execution.QueuedCoordinator, error) {
	if err := g.checkReady(ctx, "next queued loop coordinator"); err != nil {
		return execution.QueuedCoordinator{}, err
	}
	normalized, err := scope.Normalize()
	if err != nil {
		return execution.QueuedCoordinator{}, err
	}
	where, args := buildExecutionScopeWhere(&normalized)
	where = append(where,
		"e.kind = 'coordinator'",
		"e.status = 'queued'",
		"lr.historical = 0",
		"lr.status IN ('running', 'watching')",
		"p.state = 'active'",
		`NOT EXISTS (
			SELECT 1 FROM profile_lifecycle_ops AS plo
			WHERE plo.profile_id = p.id AND plo.status <> 'done'
		)`,
		`NOT EXISTS (
			SELECT 1 FROM scheduler_pause AS sp WHERE sp.id = 1 AND sp.paused = 1
		)`,
	)
	// #nosec G202 -- predicates are fixed templates with bound placeholders only.
	query := `SELECT e.profile_id, e.workspace_id, e.loop_run_id, e.id,
		COALESCE(e.cell_epoch, 0), COALESCE(e.idempotency_key, '')
		FROM loop_executions AS e
		JOIN loop_runs AS lr ON lr.id = e.loop_run_id
		JOIN profiles AS p ON p.id = e.profile_id
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY CASE e.priority
			WHEN 'urgent' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 ELSE 1
		END DESC, e.queued_at ASC, e.id ASC
		LIMIT 1`
	var result execution.QueuedCoordinator
	var profileID string
	err = g.readDB.QueryRowContext(ctx, query, args...).Scan(
		&profileID,
		&result.WorkspaceID,
		&result.RunID,
		&result.ExecutionID,
		&result.CellEpoch,
		&result.IdempotencyKey,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return execution.QueuedCoordinator{}, execution.ErrNoClaimableExecution
	}
	if err != nil {
		return execution.QueuedCoordinator{}, fmt.Errorf("store: next queued loop coordinator: %w", err)
	}
	result.ReadScope = actor.ReadScope{ProfileID: strings.TrimSpace(profileID)}
	return result, nil
}
