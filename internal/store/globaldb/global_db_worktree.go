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

// WorktreeStore exposes the domain repository without widening the daemon registry aggregate.
func (g *GlobalDB) WorktreeStore() worktree.Store {
	if g == nil {
		return nil
	}
	return g.Worktrees
}

func (g *WorktreeRepo) Insert(ctx context.Context, item worktree.Worktree) error {
	if err := g.checkReady(ctx, "insert worktree"); err != nil {
		return err
	}
	return g.executeWriteQuery(
		ctx,
		"globaldb.InsertWorktree",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.InsertWorktree(ctx, sqlcgen.InsertWorktreeParams{
				ProfileID: strings.TrimSpace(item.ProfileID),
				ID:        strings.TrimSpace(item.ID), WorkspaceID: strings.TrimSpace(item.WorkspaceID),
				Name: strings.TrimSpace(item.Name), Branch: strings.TrimSpace(item.Branch),
				Path: strings.TrimSpace(item.Path), GitDir: strings.TrimSpace(item.GitDir),
				State: string(item.State), PendingPhase: string(item.PendingPhase), Origin: string(item.Origin),
				SetupState: string(item.SetupState), SetupError: item.SetupError, BaseRef: item.BaseRef,
				CreatedBranch: boolToInt64(item.CreatedBranch), RunNamespace: item.RunNamespace,
				CreatedHead: item.CreatedHead, RunID: item.RunID,
				ExtensionOwner: item.ExtensionOwner, ChildBaseMode: string(item.ChildBaseMode),
				CreatedAt: store.FormatTimestamp(item.CreatedAt), UpdatedAt: store.FormatTimestamp(item.UpdatedAt),
			})
		},
	)
}

// Get resolves IDs before live names. Dismissed rows remain addressable only by ID.
func (g *WorktreeRepo) Get(ctx context.Context, workspaceID, idOrName string) (*worktree.Worktree, error) {
	if err := g.checkReady(ctx, "get worktree"); err != nil {
		return nil, err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	idOrName = strings.TrimSpace(idOrName)
	row, err := g.readQueries.GetWorktreeByID(ctx, sqlcgen.GetWorktreeByIDParams{
		WorkspaceID: workspaceID, WorktreeID: idOrName,
	})
	if errors.Is(err, sql.ErrNoRows) {
		row, err = g.readQueries.GetWorktreeByName(ctx, sqlcgen.GetWorktreeByNameParams{
			WorkspaceID: workspaceID, Name: idOrName,
		})
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, worktree.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get worktree: %w", err)
	}
	return worktreeFromSQLC(row)
}

func (g *WorktreeRepo) GetByPath(ctx context.Context, workspaceID, path string) (*worktree.Worktree, error) {
	if err := g.checkReady(ctx, "get worktree by path"); err != nil {
		return nil, err
	}
	row, err := g.readQueries.GetLiveWorktreeByPath(ctx, sqlcgen.GetLiveWorktreeByPathParams{
		WorkspaceID: strings.TrimSpace(workspaceID), Path: strings.TrimSpace(path),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, worktree.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get worktree by path: %w", err)
	}
	return worktreeFromSQLC(row)
}

// PathOwnedByAnyWorkspace crosses workspaces on purpose: one repository can back
// several workspaces, and Git lists every linked worktree to each of them.
func (g *WorktreeRepo) PathOwnedByAnyWorkspace(ctx context.Context, path string) (bool, error) {
	if err := g.checkReady(ctx, "find worktree path owner"); err != nil {
		return false, err
	}
	// Exact match: Git paths that differ only by edge whitespace are distinct checkouts.
	count, err := g.readQueries.CountLiveWorktreesByPath(ctx, path)
	if err != nil {
		return false, fmt.Errorf("store: find worktree path owner: %w", err)
	}
	return count > 0, nil
}

func (g *WorktreeRepo) List(ctx context.Context, workspaceID string) ([]worktree.Worktree, error) {
	return g.list(ctx, workspaceID, true)
}

func (g *WorktreeRepo) ListUnremoved(ctx context.Context, workspaceID string) ([]worktree.Worktree, error) {
	return g.list(ctx, workspaceID, false)
}

func (g *WorktreeRepo) list(
	ctx context.Context,
	workspaceID string,
	includeRemoved bool,
) ([]worktree.Worktree, error) {
	if err := g.checkReady(ctx, "list worktrees"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListWorktrees(ctx, sqlcgen.ListWorktreesParams{
		WorkspaceID: strings.TrimSpace(workspaceID), IncludeRemoved: includeRemoved,
	})
	if err != nil {
		return nil, fmt.Errorf("store: list worktrees: %w", err)
	}
	return worktreesFromSQLC(rows)
}

func (g *WorktreeRepo) ListRecoverable(ctx context.Context) ([]worktree.Worktree, error) {
	if err := g.checkReady(ctx, "list recoverable worktrees"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListRecoverableWorktrees(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list recoverable worktrees: %w", err)
	}
	return worktreesFromSQLC(rows)
}

func (g *WorktreeRepo) DeletePending(ctx context.Context, workspaceID, id string) error {
	if err := g.checkReady(ctx, "delete pending worktree"); err != nil {
		return err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.DeletePendingWorktree",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.DeletePendingWorktree(ctx, sqlcgen.DeletePendingWorktreeParams{
				WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
			})
		},
	)
	if err != nil {
		return fmt.Errorf("store: delete pending worktree: %w", err)
	}
	return g.pendingMutationResult(ctx, workspaceID, id, count)
}

func (g *WorktreeRepo) DeleteRunMaterialization(
	ctx context.Context,
	workspaceID string,
	id string,
	runID string,
) error {
	if err := g.checkReady(ctx, "delete run worktree materialization"); err != nil {
		return err
	}
	return g.withImmediateTransaction(ctx, "rollback run worktree materialization", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		// Stopped sessions retain immutable binding history, just as with ordinary worktree removal.
		count, err := q.TombstoneBoundRunMaterialization(ctx, sqlcgen.TombstoneBoundRunMaterializationParams{
			WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
			RunID: strings.TrimSpace(runID), UpdatedAt: store.FormatTimestamp(g.now()),
		})
		if err != nil || count > 0 {
			return err
		}
		count, err = q.DeleteRunMaterialization(ctx, sqlcgen.DeleteRunMaterializationParams{
			WorkspaceID: strings.TrimSpace(
				workspaceID,
			),
			WorktreeID: strings.TrimSpace(id),
			RunID:      strings.TrimSpace(runID),
		})
		if err != nil {
			return fmt.Errorf("store: delete run worktree materialization: %w", err)
		}
		if count == 0 {
			return worktree.ErrNotFound
		}
		return nil
	})
}

func (g *WorktreeRepo) UpdatePending(
	ctx context.Context,
	workspaceID string,
	id string,
	update worktree.PendingUpdate,
) error {
	if err := g.checkReady(ctx, "update pending worktree"); err != nil {
		return err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.UpdatePendingWorktree",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.UpdatePendingWorktree(ctx, sqlcgen.UpdatePendingWorktreeParams{
				PendingPhase: string(update.Phase), Branch: update.Branch, GitDir: update.GitDir,
				BaseRef: update.BaseRef, CreatedBranch: boolToInt64(update.CreatedBranch),
				RunNamespace: update.RunNamespace, CreatedHead: update.CreatedHead,
				UpdatedAt:   store.FormatTimestamp(g.now().UTC()),
				WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
			})
		},
	)
	if err != nil {
		return fmt.Errorf("store: update pending worktree: %w", err)
	}
	return g.pendingMutationResult(ctx, workspaceID, id, count)
}

func (g *WorktreeRepo) CompleteCreate(
	ctx context.Context,
	workspaceID string,
	id string,
	setupState worktree.SetupState,
	setupError string,
	updatedAt time.Time,
) error {
	if err := g.checkReady(ctx, "complete worktree create"); err != nil {
		return err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.CompleteWorktreeCreate",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.CompleteWorktreeCreate(ctx, sqlcgen.CompleteWorktreeCreateParams{
				SetupState: string(setupState), SetupError: setupError,
				UpdatedAt: store.FormatTimestamp(updatedAt), WorkspaceID: strings.TrimSpace(workspaceID),
				WorktreeID: strings.TrimSpace(id),
			})
		},
	)
	if err != nil {
		return fmt.Errorf("store: complete worktree create: %w", err)
	}
	return g.pendingMutationResult(ctx, workspaceID, id, count)
}

func (g *WorktreeRepo) FailCreate(
	ctx context.Context,
	workspaceID string,
	id string,
	createError string,
	rollbackError string,
	updatedAt time.Time,
) error {
	if err := g.checkReady(ctx, "fail worktree create"); err != nil {
		return err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.FailWorktreeCreate",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.FailWorktreeCreate(ctx, sqlcgen.FailWorktreeCreateParams{
				CreateError:         createError,
				CreateRollbackError: rollbackError,
				UpdatedAt:           store.FormatTimestamp(updatedAt),
				WorkspaceID:         strings.TrimSpace(workspaceID),
				WorktreeID:          strings.TrimSpace(id),
			})
		},
	)
	if err != nil {
		return fmt.Errorf("store: fail worktree create: %w", err)
	}
	return g.pendingMutationResult(ctx, workspaceID, id, count)
}

func (g *WorktreeRepo) RestartChildCreation(
	ctx context.Context, previous worktree.Worktree, restartedAt time.Time,
) error {
	if err := g.checkReady(ctx, "restart child worktree creation"); err != nil {
		return err
	}
	count, err := executeWriteQueryResult(
		ctx, g.repoBase, "globaldb.RestartChildWorktree",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.RestartChildWorktree(ctx, sqlcgen.RestartChildWorktreeParams{
				WorkspaceID: previous.WorkspaceID, WorktreeID: previous.ID, ProfileID: previous.ProfileID,
				ExtensionOwner: previous.ExtensionOwner, Name: previous.Name, Branch: previous.Branch,
				Path: previous.Path, BaseRef: previous.BaseRef, CreatedHead: previous.CreatedHead,
				ChildBaseMode: string(previous.ChildBaseMode),
				ExpectedState: string(previous.State), CreatedAt: store.FormatTimestamp(previous.CreatedAt),
				RestartedAt: store.FormatTimestamp(restartedAt),
			})
		})
	if err != nil {
		return fmt.Errorf("store: restart child worktree creation: %w", err)
	}
	if count != 1 {
		return worktree.ErrNotReady
	}
	return nil
}

func (g *WorktreeRepo) CompleteFailedCreateRollback(
	ctx context.Context,
	workspaceID string,
	id string,
	updatedAt time.Time,
) error {
	if err := g.checkReady(ctx, "complete failed worktree create rollback"); err != nil {
		return err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.CompleteFailedWorktreeCreateRollback",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.CompleteFailedWorktreeCreateRollback(
				ctx,
				sqlcgen.CompleteFailedWorktreeCreateRollbackParams{
					UpdatedAt:   store.FormatTimestamp(updatedAt),
					WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
				},
			)
		},
	)
	if err != nil {
		return fmt.Errorf("store: complete failed worktree create rollback: %w", err)
	}
	if count == 0 {
		return worktree.ErrNotFound
	}
	return nil
}

func (g *WorktreeRepo) CompareAndSwapState(
	ctx context.Context,
	workspaceID string,
	id string,
	expected worktree.State,
	next worktree.State,
	updatedAt time.Time,
) (bool, error) {
	if err := g.checkReady(ctx, "compare and swap worktree state"); err != nil {
		return false, err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.CompareAndSwapWorktreeState",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.CompareAndSwapWorktreeState(ctx, sqlcgen.CompareAndSwapWorktreeStateParams{
				NextState: string(next), UpdatedAt: store.FormatTimestamp(updatedAt),
				WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
				ExpectedState: string(expected),
			})
		},
	)
	if err != nil {
		return false, fmt.Errorf("store: compare and swap worktree state: %w", err)
	}
	return count == 1, nil
}

func (g *WorktreeRepo) FenceRemoval(
	ctx context.Context,
	workspaceID string,
	id string,
	keepBranch bool,
	updatedAt time.Time,
) (bool, error) {
	mode := ""
	if keepBranch {
		mode = worktreeRemovalKeepBranch
	}
	return g.fenceWorktreeRemoval(ctx, workspaceID, id, mode, updatedAt)
}

func (g *WorktreeRepo) FenceSubmoduleRemoval(
	ctx context.Context, workspaceID, id string, updatedAt time.Time,
) (bool, error) {
	return g.fenceWorktreeRemoval(ctx, workspaceID, id, worktreeRemovalSubmodules, updatedAt)
}

func (g *WorktreeRepo) FenceGuardedRemoval(
	ctx context.Context, workspaceID, id, landedIn string, updatedAt time.Time,
) (bool, error) {
	return g.fenceWorktreeRemoval(ctx, workspaceID, id, worktreeRemovalGuardedPrefix+landedIn, updatedAt)
}

func (g *WorktreeRepo) fenceWorktreeRemoval(
	ctx context.Context, workspaceID, id, mode string, updatedAt time.Time,
) (bool, error) {
	if err := g.checkReady(ctx, "fence worktree removal"); err != nil {
		return false, err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.FenceWorktreeRemoval",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.FenceWorktreeRemoval(ctx, sqlcgen.FenceWorktreeRemovalParams{
				RemovalMode: mode, UpdatedAt: store.FormatTimestamp(updatedAt),
				WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
			})
		},
	)
	if err != nil {
		return false, fmt.Errorf("store: fence worktree removal: %w", err)
	}
	return count == 1, nil
}

func (g *WorktreeRepo) SetState(
	ctx context.Context,
	workspaceID string,
	id string,
	state worktree.State,
	updatedAt time.Time,
) error {
	if err := g.checkReady(ctx, "set worktree state"); err != nil {
		return err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.SetWorktreeState",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.SetWorktreeState(ctx, sqlcgen.SetWorktreeStateParams{
				State: string(state), UpdatedAt: store.FormatTimestamp(updatedAt),
				WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
			})
		},
	)
	if err != nil {
		return fmt.Errorf("store: set worktree state: %w", err)
	}
	if count == 0 {
		return worktree.ErrNotFound
	}
	return nil
}

func (g *WorktreeRepo) pendingMutationResult(
	ctx context.Context,
	workspaceID string,
	id string,
	count int64,
) error {
	if count == 1 {
		return nil
	}
	item, err := g.Get(ctx, workspaceID, id)
	if errors.Is(err, worktree.ErrNotFound) || item == nil {
		return worktree.ErrNotFound
	}
	if err != nil {
		return err
	}
	return worktree.ErrNotPending
}

func (g *WorktreeRepo) ListAggregate(ctx context.Context, includeRemoved bool) ([]worktree.Worktree, error) {
	if err := g.checkReady(ctx, "list aggregate worktrees"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListWorktreesAggregate(ctx, includeRemoved)
	if err != nil {
		return nil, fmt.Errorf("store: aggregate worktrees: %w", err)
	}
	return worktreesFromSQLC(rows)
}

// ReadPurgeWorktreePaths includes every profile and workspace. A purge removes the entire home.
// Read only the stable path column so uninstall never has to upgrade a user's database.
func ReadPurgeWorktreePaths(ctx context.Context, path string) ([]string, error) {
	db, err := store.OpenSQLiteReadPool(ctx, path)
	if err != nil {
		return nil, err
	}
	// Homes from before migration 62 have no registry. The caller still scans both placement roots.
	exists, err := userScopeMigrationTableExists(ctx, db, "worktrees")
	if err != nil || !exists {
		return nil, errors.Join(err, db.Close())
	}
	paths, readErr := sqlcgen.New(db).ListPurgeWorktreePaths(ctx)
	return paths, errors.Join(readErr, db.Close())
}
