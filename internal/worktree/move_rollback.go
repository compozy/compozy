package worktree

import (
	"context"
	"errors"
)

func (s *Service) RollbackMoveImport(ctx context.Context, ws Workspace, update MoveBranchUpdate) error {
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return err
	}
	if !moveOID(update.New) || (update.Old != "" && !moveOID(update.Old)) ||
		git.command(ctx, "check-ref-format", moveHeadsPrefix+update.Branch) != nil {
		return ErrRefInvalid
	}
	commonDir, err := s.commonDir(ctx, ws.Root)
	if err != nil {
		return err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.rollbackMoveCheckout(ctx, ws, update); err != nil {
		return err
	}
	return git.undoMoveBranchUpdate(ctx, update)
}

func (s *Service) rollbackMoveCheckout(ctx context.Context, ws Workspace, update MoveBranchUpdate) error {
	// A queued import can resume after the workspace has changed repositories.
	commonDir, err := s.commonDir(ctx, ws.Root)
	if err != nil {
		return err
	}
	if update.CommonDir != "" && commonDir != update.CommonDir {
		return errCheckoutReplaced
	}
	id := update.WorktreeID
	item, err := s.store.Get(ctx, ws.ID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && item == nil) {
		return nil
	}
	if err != nil {
		return err
	}
	if !update.ownsCheckout(item, ws.ID) || !creationInRepository(*item, commonDir) {
		return errCheckoutReplaced
	}
	switch item.State {
	case StateReady:
		return s.rollbackReadyMoveCheckout(ctx, ws, commonDir, *item)
	case StatePending:
		return s.rollbackPendingMoveCheckout(ctx, ws, commonDir, *item)
	case StateFailed:
		// Only a reservation that never started checkout has no files to remove.
		if item.PendingPhase != PhaseBranch || checkoutStarted(*item) || item.CreateRollbackError != "" {
			return ErrNotReady
		}
		return s.Dismiss(ctx, ws.ID, item.ID)
	case StateRemoved:
		return s.Dismiss(ctx, ws.ID, item.ID)
	case StateDismissed:
		return nil
	default:
		return ErrNotReady
	}
}

func (update MoveBranchUpdate) ownsCheckout(item *Worktree, workspaceID string) bool {
	return item.ID == update.WorktreeID && item.WorkspaceID == workspaceID &&
		item.Branch == update.Branch && item.CreatedHead == update.New && !item.CreatedBranch &&
		(update.CreatedAt.IsZero() || item.CreatedAt.Equal(update.CreatedAt))
}

func (s *Service) rollbackReadyMoveCheckout(ctx context.Context, ws Workspace, commonDir string, item Worktree) error {
	presence, _, err := s.validateRemovalIdentity(ctx, item, commonDir)
	if err != nil {
		return err
	}
	if presence == checkoutOrphaned {
		return ErrCheckoutOrphaned
	}
	if err := s.requireNoBoundSession(ctx, item); err != nil {
		return err
	}
	if err := s.rollbackCheckout(ctx, ws.Root, commonDir, item); err != nil {
		return err
	}
	if err := s.finishRemoval(ctx, ws, item, removalMode{keepBranch: true}); err != nil {
		return err
	}
	// A retried prepare binds the same branch and checkout name. Release that name
	// while retaining the abandoned attempt's worktree history.
	return s.Dismiss(ctx, ws.ID, item.ID)
}

func (s *Service) rollbackPendingMoveCheckout(
	ctx context.Context,
	ws Workspace,
	commonDir string,
	item Worktree,
) error {
	if s.locks.checkoutQueued(commonDir, item) {
		return ErrOperationInProgress
	}
	if err := s.rollbackCreate(ctx, ws, commonDir, item); err != nil {
		return err
	}
	if err := s.store.DeletePending(ctx, ws.ID, item.ID); err != nil {
		return err
	}
	s.invalidateDiscovery(ws.ID)
	s.publishCatalogEvent(CatalogEventDeleted, item)
	return nil
}
