package session

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

type moveRetainedCheckout struct {
	MoveID string
	Digest string
}

func (s *MoveService) findRetainedCheckout(
	ctx context.Context, ws worktree.Workspace, root MoveIdentity, branch string, held error,
) (store.SessionMove, moveSourceSnapshot, error) {
	refusal, ok := errors.AsType[*worktree.ErrMoveBranchHeld](held)
	if !ok || root.ComputerID == "" || root.SessionID == "" {
		return store.SessionMove{}, moveSourceSnapshot{}, held
	}
	rows, err := s.journal.ListRetainedMoveCheckouts(ctx, ws.ID, root.ComputerID, root.SessionID)
	if err != nil {
		return store.SessionMove{}, moveSourceSnapshot{}, err
	}
	for i := range rows {
		row := &rows[i]
		snapshot, _, err := decodeMoveSource(row)
		if err != nil {
			return *row, snapshot, err
		}
		if snapshot.Checkout.ID != "" && snapshot.Capture.Branch == branch &&
			filepath.Clean(snapshot.Checkout.Path) == filepath.Clean(refusal.Path) {
			err = validateReleaseSnapshot(&snapshot)
			return *row, snapshot, err
		}
	}
	return store.SessionMove{}, moveSourceSnapshot{}, held
}

func (s *MoveService) prepareRetainedCheckout(
	ctx context.Context,
	row *store.SessionMove,
	resources *moveTargetResources,
	ws worktree.Workspace,
	manifest *MoveManifest,
) error {
	if manifest.ReleaseRetained == nil {
		return nil
	}
	if manifest.Git.Branch != manifest.Git.TargetBranch {
		return ErrMoveConflict
	}
	_, held := s.worktrees.PlanMoveBranch(ctx, ws, manifest.Git.Branch, row.MoveID)
	if held == nil {
		return worktree.ErrMoveReleasePreviewStale
	}
	prior, snapshot, err := s.findRetainedCheckout(ctx, ws, manifest.ChainRoot, manifest.Git.Branch, held)
	if err != nil {
		return err
	}
	approval := manifest.ReleaseRetained
	if approval.WorktreeID != snapshot.Checkout.ID {
		return worktree.ErrMoveReleasePreviewStale
	}
	ctx, prior, unlock, err := s.sourceLock(ctx, prior.MoveID)
	if err != nil {
		return err
	}
	defer unlock()
	if prior.WorktreeDisposition != moveCheckoutRetained {
		return worktree.ErrMoveReleasePreviewStale
	}
	if err := s.requireUnreservedCheckout(ctx, &prior); err != nil {
		return err
	}
	resources.RetainedCheckout = &moveRetainedCheckout{MoveID: prior.MoveID, Digest: approval.PreviewDigest}
	if err := s.writeMoveTargetResources(ctx, row, resources); err != nil {
		return err
	}
	return s.worktrees.DetachRetainedIfPreviewMatches(
		ctx,
		snapshot.Checkout,
		s.checkoutExpectation(&prior, &snapshot),
		approval.PreviewDigest,
	)
}

func (s *MoveService) restoreRetainedCheckout(ctx context.Context, retained *moveRetainedCheckout) error {
	ctx, row, unlock, err := s.sourceLock(ctx, retained.MoveID)
	if err != nil {
		return err
	}
	defer unlock()
	snapshot, _, err := decodeMoveSource(&row)
	if err != nil {
		return err
	}
	return s.worktrees.ReattachRetained(ctx, snapshot.Checkout, snapshot.Capture.Branch)
}

func (s *MoveService) finishRetainedCheckout(
	ctx context.Context, target *store.SessionMove, resources *moveTargetResources,
) error {
	retained := resources.RetainedCheckout
	if retained == nil {
		return nil
	}
	ctx, prior, unlock, err := s.sourceLock(ctx, retained.MoveID)
	if err != nil {
		return err
	}
	defer unlock()
	snapshot, _, err := decodeMoveSource(&prior)
	if err != nil {
		return err
	}
	if prior.WorktreeDisposition == moveCheckoutRetained {
		_, releaseErr := s.worktrees.ReleaseMoveCheckout(
			ctx,
			snapshot.Checkout,
			s.checkoutExpectation(&prior, &snapshot),
			retained.Digest,
		)
		if releaseErr == nil {
			err = s.completeReleasedCheckout(ctx, &prior)
		} else {
			err = s.keepChangedReturnCheckout(ctx, &prior, releaseErr)
		}
		if err != nil {
			return err
		}
	}
	resources.RetainedCheckout = nil
	return s.writeMoveTargetResources(ctx, target, resources)
}

func (s *MoveService) keepChangedReturnCheckout(ctx context.Context, row *store.SessionMove, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	reason := "cleanup_failed"
	switch {
	case errors.Is(err, worktree.ErrMoveReleasePreviewStale):
		reason = "changed_after_release_preview"
	case errors.Is(err, worktree.ErrMoveCheckoutInUse):
		reason = "shared"
	default:
		s.manager.logger.Warn("retained worktree release failed", "move_id", row.MoveID, "error", err)
	}
	return s.recordMovedCheckout(ctx, row, moveCheckoutRetained, reason)
}
