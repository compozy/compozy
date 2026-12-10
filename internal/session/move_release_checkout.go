package session

import (
	"context"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func (s *MoveService) retainedMove(ctx context.Context, id string) (store.SessionMove, error) {
	row, found, err := s.journal.LatestSessionMove(ctx, id)
	if err != nil {
		return row, err
	}
	if !found || row.Role != store.MoveRoleSource || row.Phase != store.MoveMoved ||
		row.WorktreeDisposition != moveCheckoutRetained {
		return row, ErrMoveNotFound
	}
	return row, nil
}

func (s *MoveService) PreviewReleaseCheckout(ctx context.Context, id string) (worktree.ReleasePreview, error) {
	row, err := s.retainedMove(ctx, id)
	if err != nil {
		return worktree.ReleasePreview{}, err
	}
	snapshot, err := decodeReleaseSnapshot(&row)
	if err != nil {
		return worktree.ReleasePreview{}, err
	}
	return s.worktrees.PreviewRelease(ctx, snapshot.Checkout, s.checkoutExpectation(&row, &snapshot))
}

func (s *MoveService) ReleaseCheckout(ctx context.Context, id, digest string) (worktree.ReleasePreview, error) {
	if digest == "" {
		return worktree.ReleasePreview{}, moveError("invalid_request")
	}
	row, err := s.retainedMove(ctx, id)
	if err != nil {
		return worktree.ReleasePreview{}, err
	}
	ctx, row, unlock, err := s.sourceLock(ctx, row.MoveID)
	if err != nil {
		return worktree.ReleasePreview{}, err
	}
	defer unlock()
	if row.WorktreeDisposition != moveCheckoutRetained {
		return worktree.ReleasePreview{}, ErrMoveNotFound
	}
	if err := s.requireUnreservedCheckout(ctx, &row); err != nil {
		return worktree.ReleasePreview{}, err
	}
	snapshot, err := decodeReleaseSnapshot(&row)
	if err != nil {
		return worktree.ReleasePreview{}, err
	}
	preview, err := s.worktrees.ReleaseMoveCheckout(
		ctx,
		snapshot.Checkout,
		s.checkoutExpectation(&row, &snapshot),
		digest,
	)
	if err != nil {
		return preview, err
	}
	if preview.Path == "" {
		preview.Path = snapshot.Checkout.Path
	}
	return preview, s.completeReleasedCheckout(ctx, &row)
}

func (s *MoveService) requireUnreservedCheckout(ctx context.Context, row *store.SessionMove) error {
	reserved, err := s.journal.HasPreparedRetainedCheckout(ctx, row.WorkspaceID, row.MoveID)
	if err == nil && reserved {
		err = worktree.ErrMoveCheckoutInUse
	}
	return err
}

func (s *MoveService) completeReleasedCheckout(ctx context.Context, row *store.SessionMove) error {
	completed, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if err := s.recordMovedCheckout(completed, row, "removed", ""); err != nil {
		return err
	}
	if err := s.dropRemovedCheckoutSnapshot(completed, row); err != nil {
		s.manager.logger.Warn("retained checkout snapshot ref cleanup deferred", "move_id", row.MoveID, "error", err)
	}
	return nil
}

func decodeReleaseSnapshot(row *store.SessionMove) (moveSourceSnapshot, error) {
	snapshot, _, err := decodeMoveSource(row)
	if err != nil {
		return snapshot, err
	}
	err = validateReleaseSnapshot(&snapshot)
	return snapshot, err
}

func validateReleaseSnapshot(snapshot *moveSourceSnapshot) error {
	if snapshot.Checkout.ID == "" || snapshot.Capture.Head == "" ||
		snapshot.Capture.IndexTree == "" || snapshot.Capture.WorktreeTree == "" {
		return worktree.ErrSafetyCheckFailed
	}
	return nil
}
