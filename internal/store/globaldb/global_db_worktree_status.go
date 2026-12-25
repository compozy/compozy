package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

func (g *WorktreeRepo) SaveStatus(
	ctx context.Context,
	workspaceID string,
	id string,
	status worktree.Status,
) error {
	if err := g.checkReady(ctx, "save worktree status"); err != nil {
		return err
	}
	persistedAhead := status.Ahead
	if persistedAhead == nil {
		persistedAhead = status.AheadOfBase
	}
	var count int64
	err := g.writeBackground(ctx, "refresh worktree status", func(ctx context.Context, tx *store.WriteTx) error {
		var err error
		count, err = sqlcgen.New(tx).UpsertWorktreeStatus(ctx, sqlcgen.UpsertWorktreeStatusParams{
			Branch: nullableString(status.Branch), Detached: nullableBool(status.Detached),
			HeadSha: nullableString(status.HeadSHA), DirtyFiles: nullableInt(status.DirtyFiles),
			Insertions: nullableInt(status.Insertions), Deletions: nullableInt(status.Deletions),
			HasUpstream: nullableBool(status.HasUpstream), Ahead: nullableInt(persistedAhead),
			Behind: nullableInt(status.Behind), ReadError: status.ReadError,
			RefreshedAt: nullableTime(status.RefreshedAt), WorkspaceID: strings.TrimSpace(workspaceID),
			WorktreeID: strings.TrimSpace(id),
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("store: save worktree status: %w", err)
	}
	if count == 0 {
		return worktree.ErrNotFound
	}
	return nil
}

func (g *WorktreeRepo) GetStatus(
	ctx context.Context,
	workspaceID string,
	id string,
) (*worktree.Status, error) {
	if err := g.checkReady(ctx, "get worktree status"); err != nil {
		return nil, err
	}
	row, err := g.readQueries.GetWorktreeStatus(ctx, sqlcgen.GetWorktreeStatusParams{
		WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get worktree status: %w", err)
	}
	return worktreeStatusFromSQLC(row)
}

// ListStatuses reads the cached statuses of the worktrees that List or ListUnremoved returns.
func (g *WorktreeRepo) ListStatuses(
	ctx context.Context,
	workspaceID string,
	includeRemoved bool,
) (map[string]worktree.Status, error) {
	if err := g.checkReady(ctx, "list worktree statuses"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListWorktreeStatuses(ctx, sqlcgen.ListWorktreeStatusesParams{
		WorkspaceID: strings.TrimSpace(workspaceID), IncludeRemoved: includeRemoved,
	})
	if err != nil {
		return nil, fmt.Errorf("store: list worktree statuses: %w", err)
	}
	return worktreeStatusesFromSQLC(rows)
}

// ListAggregateStatuses reads the cached statuses of the worktrees that ListAggregate returns.
func (g *WorktreeRepo) ListAggregateStatuses(
	ctx context.Context,
	includeRemoved bool,
) (map[string]worktree.Status, error) {
	if err := g.checkReady(ctx, "list aggregate worktree statuses"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListWorktreeStatusesAggregate(ctx, includeRemoved)
	if err != nil {
		return nil, fmt.Errorf("store: aggregate worktree statuses: %w", err)
	}
	return worktreeStatusesFromSQLC(rows)
}

func worktreeStatusesFromSQLC(rows []sqlcgen.WorktreeStatus) (map[string]worktree.Status, error) {
	statuses := make(map[string]worktree.Status, len(rows))
	for _, row := range rows {
		status, err := worktreeStatusFromSQLC(row)
		if err != nil {
			return nil, err
		}
		statuses[row.WorktreeID] = *status
	}
	return statuses, nil
}

func worktreeStatusFromSQLC(row sqlcgen.WorktreeStatus) (*worktree.Status, error) {
	refreshedAt, err := pointerTime(row.RefreshedAt)
	if err != nil {
		return nil, err
	}
	status := &worktree.Status{
		WorktreeID: row.WorktreeID, Branch: pointerString(row.Branch), Detached: pointerBool(row.Detached),
		HeadSHA: pointerString(row.HeadSha), DirtyFiles: pointerInt(row.DirtyFiles),
		Insertions: pointerInt(row.Insertions), Deletions: pointerInt(row.Deletions),
		HasUpstream: pointerBool(row.HasUpstream), Behind: pointerInt(row.Behind),
		ReadError: row.ReadError, RefreshedAt: refreshedAt,
	}
	if status.HasUpstream != nil && *status.HasUpstream {
		status.Ahead = pointerInt(row.Ahead)
	} else {
		status.AheadOfBase = pointerInt(row.Ahead)
	}
	return status, nil
}

func (g *WorktreeRepo) InsertExitOperation(ctx context.Context, operation worktree.ExitOperation) error {
	if err := g.checkReady(ctx, "insert worktree exit operation"); err != nil {
		return err
	}
	err := g.withImmediateTransaction(ctx, "insert worktree exit operation", func(exec globalSQLExecutor) error {
		queries := sqlcgen.New(exec)
		item, getErr := queries.GetWorktreeByID(ctx, sqlcgen.GetWorktreeByIDParams{
			WorkspaceID: strings.TrimSpace(operation.WorkspaceID),
			WorktreeID:  strings.TrimSpace(operation.WorktreeID),
		})
		if errors.Is(getErr, sql.ErrNoRows) {
			return worktree.ErrNotFound
		}
		if getErr != nil {
			return fmt.Errorf("read exit target: %w", getErr)
		}
		if item.State != string(worktree.StateReady) {
			return worktree.ErrNotReady
		}
		return queries.InsertWorktreeExitOperation(ctx, sqlcgen.InsertWorktreeExitOperationParams{
			OpID: operation.ID, WorkspaceID: operation.WorkspaceID, WorktreeID: operation.WorktreeID,
			Action: operation.Action, State: operation.State,
			StartedAt: store.FormatTimestamp(operation.StartedAt), FinishedAt: nullableTime(operation.FinishedAt),
		})
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return worktree.ErrOperationInProgress
		}
		return fmt.Errorf("store: insert worktree exit operation: %w", err)
	}
	return nil
}

func (g *WorktreeRepo) ListRunningExitOperations(ctx context.Context) ([]worktree.ExitOperation, error) {
	if err := g.checkReady(ctx, "list running worktree exit operations"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListRunningWorktreeExitOperations(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list running worktree exit operations: %w", err)
	}
	operations := make([]worktree.ExitOperation, 0, len(rows))
	for _, row := range rows {
		startedAt, parseErr := store.ParseTimestamp(row.StartedAt)
		if parseErr != nil {
			return nil, fmt.Errorf("store: parse worktree exit start: %w", parseErr)
		}
		finishedAt, parseErr := pointerTime(row.FinishedAt)
		if parseErr != nil {
			return nil, parseErr
		}
		operations = append(operations, worktree.ExitOperation{
			ID: row.OpID, WorkspaceID: row.WorkspaceID, WorktreeID: row.WorktreeID,
			Action: row.Action, State: row.State, StartedAt: startedAt, FinishedAt: finishedAt,
		})
	}
	return operations, nil
}

func (g *WorktreeRepo) FinishExitOperation(
	ctx context.Context,
	workspaceID string,
	worktreeID string,
	opID string,
	state string,
	finishedAt time.Time,
) (bool, error) {
	if err := g.checkReady(ctx, "finish worktree exit operation"); err != nil {
		return false, err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.FinishWorktreeExitOperation",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.FinishWorktreeExitOperation(ctx, sqlcgen.FinishWorktreeExitOperationParams{
				State: state, FinishedAt: nullableTime(&finishedAt), WorkspaceID: workspaceID,
				WorktreeID: worktreeID, OpID: opID,
			})
		},
	)
	if err != nil {
		return false, fmt.Errorf("store: finish worktree exit operation: %w", err)
	}
	return count == 1, nil
}

func (g *WorktreeRepo) FailRunningExitOperations(ctx context.Context, finishedAt time.Time) error {
	if err := g.checkReady(ctx, "fail running worktree exit operations"); err != nil {
		return err
	}
	if err := g.executeWriteQuery(
		ctx,
		"globaldb.FailRunningWorktreeExitOperations",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.FailRunningWorktreeExitOperations(ctx, nullableTime(&finishedAt))
		},
	); err != nil {
		return fmt.Errorf("store: fail running worktree exit operations: %w", err)
	}
	return nil
}
