package globaldb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const loopExecutionIDPrefix = "exec"

var (
	_ execution.Store = (*LoopExecutionRepo)(nil)
	_ execution.Store = (*GlobalDB)(nil)
)

const loopExecutionSelectColumns = `e.id, e.profile_id, e.workspace_id, e.loop_run_id, e.kind,
	e.generation, e.node_id, e.item_index, e.attempt, e.cell_epoch, e.goal_control_epoch,
	e.status, e.recovery_count, e.max_attempts, e.previous_execution_id, e.failure_kind,
	e.claimed_by_kind, e.claimed_by_ref, e.claim_token, e.claim_token_hash,
	e.lease_until, e.heartbeat_at, e.session_id, e.worktree_id,
	e.resolved_worktree_mode, e.resolved_worktree_ref, e.origin_kind, e.origin_ref,
	e.idempotency_key, e.priority, e.metadata_json, e.result_json, e.error,
	e.tokens_used, e.queued_at, e.claimed_at, e.started_at, e.ended_at, COALESCE(lr.loop_name, '')`

// GetExecution loads one internal execution record by ID.
func (g *LoopExecutionRepo) GetExecution(ctx context.Context, id string) (execution.Execution, error) {
	if err := g.checkReady(ctx, "get loop execution"); err != nil {
		return execution.Execution{}, err
	}
	return getLoopExecutionByIDWithExecutor(ctx, g.readDB, id)
}

func getLoopExecutionByIDWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	id string,
) (execution.Execution, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return execution.Execution{}, fmt.Errorf("%w: execution id is required", execution.ErrValidation)
	}
	row, err := sqlcgen.New(exec).GetLoopExecutionByID(ctx, trimmed)
	if errors.Is(err, sql.ErrNoRows) {
		return execution.Execution{}, execution.ErrNotFound
	}
	if err != nil {
		return execution.Execution{}, fmt.Errorf("store: get loop execution %q: %w", trimmed, err)
	}
	return executionFromGetByIDRow(&row)
}

// ReadExecutionLease loads one scoped execution lease snapshot.
func (g *LoopExecutionRepo) ReadExecutionLease(ctx context.Context, key execution.Key) (execution.Lease, error) {
	if err := g.checkReady(ctx, "read loop execution lease"); err != nil {
		return execution.Lease{}, err
	}
	return readLoopExecutionLeaseWithExecutor(ctx, g.readDB, key)
}

func readLoopExecutionLeaseWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	key execution.Key,
) (execution.Lease, error) {
	normalized, err := key.Normalize()
	if err != nil {
		return execution.Lease{}, err
	}
	row, err := sqlcgen.New(exec).GetScopedLoopExecution(ctx, sqlcgen.GetScopedLoopExecutionParams{
		ID:          normalized.ExecutionID,
		LoopRunID:   normalized.RunID,
		WorkspaceID: normalized.WorkspaceID,
		AllProfiles: normalized.ReadScope.AllProfiles,
		ProfileID:   normalized.ReadScope.ProfileID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return execution.Lease{}, execution.ErrNotFound
	}
	if err != nil {
		return execution.Lease{}, fmt.Errorf("store: read execution lease %q: %w", normalized.ExecutionID, err)
	}
	parsed, err := executionFromScopedRow(&row)
	if err != nil {
		return execution.Lease{}, err
	}
	return parsed.Lease(), nil
}

// GetLoopExecution returns one scoped Loop execution detail without raw claim tokens.
func (g *LoopExecutionRepo) GetLoopExecution(ctx context.Context, key execution.Key) (execution.Detail, error) {
	if err := g.checkReady(ctx, "get loop execution detail"); err != nil {
		return execution.Detail{}, err
	}
	normalized, err := key.Normalize()
	if err != nil {
		return execution.Detail{}, err
	}
	row, err := g.readQueries.GetScopedLoopExecution(ctx, sqlcgen.GetScopedLoopExecutionParams{
		ID:          normalized.ExecutionID,
		LoopRunID:   normalized.RunID,
		WorkspaceID: normalized.WorkspaceID,
		AllProfiles: normalized.ReadScope.AllProfiles,
		ProfileID:   normalized.ReadScope.ProfileID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return execution.Detail{}, execution.ErrNotFound
	}
	if err != nil {
		return execution.Detail{}, fmt.Errorf("store: get scoped loop execution %q: %w", normalized.ExecutionID, err)
	}
	parsed, err := executionFromScopedRow(&row)
	if err != nil {
		return execution.Detail{}, err
	}
	if !parsed.HasResult() {
		if blob, blobErr := g.readQueries.GetLoopExecutionOutputBlob(ctx, sqlcgen.GetLoopExecutionOutputBlobParams{
			LoopRunID:   parsed.LoopRunID,
			ExecutionID: sql.NullString{String: parsed.ID, Valid: true},
		}); blobErr == nil && len(bytes.TrimSpace([]byte(blob))) > 0 {
			parsed.SetResult(json.RawMessage(blob))
		}
	}
	return parsed.ToDetail(), nil
}

// ReadLoopExecutionResult returns one bounded exact-byte base64 page from an execution result.
func (g *LoopExecutionRepo) ReadLoopExecutionResult(
	ctx context.Context,
	key execution.Key,
	offset int64,
	limit int64,
) (execution.ResultPage, error) {
	if err := g.checkReady(ctx, "read loop execution result"); err != nil {
		return execution.ResultPage{}, err
	}
	normalized, err := key.Normalize()
	if err != nil {
		return execution.ResultPage{}, err
	}
	if offset < 0 || limit < 0 || limit > execution.MaxResultPageBytes {
		return execution.ResultPage{}, execution.ErrInvalidRange
	}
	row, err := g.readQueries.GetScopedLoopExecution(ctx, sqlcgen.GetScopedLoopExecutionParams{
		ID:          normalized.ExecutionID,
		LoopRunID:   normalized.RunID,
		WorkspaceID: normalized.WorkspaceID,
		AllProfiles: normalized.ReadScope.AllProfiles,
		ProfileID:   normalized.ReadScope.ProfileID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return execution.ResultPage{}, execution.ErrNotFound
	}
	if err != nil {
		return execution.ResultPage{}, fmt.Errorf(
			"store: read scoped execution %q result: %w", normalized.ExecutionID, err,
		)
	}
	payload, err := g.resolveExecutionResultPayload(ctx, &row)
	if err != nil {
		return execution.ResultPage{}, err
	}
	return execution.PageResult(payload, offset, limit)
}

func (g *LoopExecutionRepo) resolveExecutionResultPayload(
	ctx context.Context,
	row *sqlcgen.GetScopedLoopExecutionRow,
) ([]byte, error) {
	var raw []byte
	if row.ResultJson.Valid && len(bytes.TrimSpace([]byte(row.ResultJson.String))) > 0 {
		raw = []byte(row.ResultJson.String)
	} else {
		blob, err := g.readQueries.GetLoopExecutionOutputBlob(ctx, sqlcgen.GetLoopExecutionOutputBlobParams{
			LoopRunID:   row.LoopRunID,
			ExecutionID: sql.NullString{String: row.ID, Valid: true},
		})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, execution.ErrResultNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("store: read output blob for execution %q: %w", row.ID, err)
		}
		raw = []byte(blob)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, execution.ErrResultNotFound
	}
	if !json.Valid(raw) {
		return nil, execution.ErrResultCorrupt
	}
	return raw, nil
}

// ListLoopExecutions returns one scoped, keyset-paginated page of Loop executions.
func (g *LoopExecutionRepo) ListLoopExecutions(ctx context.Context, query execution.Query) (execution.List, error) {
	if err := g.checkReady(ctx, "list loop executions"); err != nil {
		return execution.List{}, err
	}
	normalized, position, err := query.Normalize()
	if err != nil {
		return execution.List{}, err
	}
	where, args := buildExecutionQueryWhere(&normalized)
	// #nosec G202 -- clauses are fixed templates with bound placeholders only.
	countSQL := store.AppendWhere(`SELECT COUNT(1) FROM loop_executions AS e`, where)
	var total int64
	if err := g.readDB.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return execution.List{}, fmt.Errorf("store: count loop executions: %w", err)
	}
	records, err := g.queryLoopExecutionPage(ctx, &normalized, position, where, args)
	if err != nil {
		return execution.List{}, err
	}
	return execution.NewList(normalized, records, total)
}

func (g *LoopExecutionRepo) queryLoopExecutionPage(
	ctx context.Context,
	normalized *execution.Query,
	position *execution.Position,
	baseWhere []string,
	baseArgs []any,
) (records []execution.Record, err error) {
	where := append([]string(nil), baseWhere...)
	args := append([]any(nil), baseArgs...)
	if position != nil {
		posTime := store.FormatTimestamp(position.QueuedAt.UTC())
		where = append(where, "(e.queued_at < ? OR (e.queued_at = ? AND e.id < ?))")
		args = append(args, posTime, posTime, position.ID)
	}
	baseSelect := `SELECT ` + loopExecutionSelectColumns + `
		FROM loop_executions AS e
		LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id`
	// #nosec G202 -- clauses are fixed templates with bound placeholders only.
	pageSQL := store.AppendWhere(baseSelect, where) + `
		ORDER BY e.queued_at DESC, e.id DESC
		LIMIT ?`
	args = append(args, normalized.Limit+1)
	rows, err := g.queryRead(ctx, pageSQL, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list loop executions: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "loop executions") }()
	records = make([]execution.Record, 0, normalized.Limit)
	for rows.Next() {
		scanned, scanErr := scanLoopExecutionRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan loop execution: %w", scanErr)
		}
		parsed, mapErr := executionFromRow(&scanned)
		if mapErr != nil {
			return nil, mapErr
		}
		records = append(records, parsed.ToRecord())
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate loop executions: %w", err)
	}
	return records, nil
}

func buildExecutionScopeWhere(scope *execution.Scope) ([]string, []any) {
	where := make([]string, 0, 4)
	args := make([]any, 0, 4)
	if !scope.ReadScope.AllProfiles {
		where = append(where, "e.profile_id = ?")
		args = append(args, scope.ReadScope.ProfileID)
	}
	if !scope.AllWorkspaces {
		where = append(where, "e.workspace_id = ?")
		args = append(args, scope.WorkspaceID)
	} else if len(scope.WorkspaceIDs) > 0 {
		placeholders := make([]string, len(scope.WorkspaceIDs))
		for i, id := range scope.WorkspaceIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		where = append(where, "e.workspace_id IN ("+strings.Join(placeholders, ", ")+")")
	}
	return where, args
}

func buildExecutionQueryWhere(query *execution.Query) ([]string, []any) {
	where, args := buildExecutionScopeWhere(&query.Scope)
	if query.RunID != "" {
		where = append(where, "e.loop_run_id = ?")
		args = append(args, query.RunID)
	}
	if query.NodeID != "" {
		where = append(where, "e.node_id = ?")
		args = append(args, query.NodeID)
	}
	if len(query.Kinds) > 0 {
		placeholders := make([]string, len(query.Kinds))
		for i, kind := range query.Kinds {
			placeholders[i] = "?"
			args = append(args, string(kind))
		}
		where = append(where, "e.kind IN ("+strings.Join(placeholders, ", ")+")")
	}
	if query.Status != "" {
		where = append(where, "e.status = ?")
		args = append(args, string(query.Status))
	}
	if !query.EndedSince.IsZero() {
		where = append(where, "e.ended_at IS NOT NULL AND e.ended_at >= ?")
		args = append(args, store.FormatTimestamp(query.EndedSince.UTC()))
	}
	return where, args
}
