package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func (s *MoveService) checkoutExpectation(
	row *store.SessionMove,
	snapshot *moveSourceSnapshot,
) worktree.SnapshotExpectation {
	return worktree.SnapshotExpectation{
		Head: snapshot.Capture.Head, IndexTree: snapshot.Capture.IndexTree, WorktreeTree: snapshot.Capture.WorktreeTree,
		IgnoredRegenerable: s.options.IgnoredRegenerable,
		OtherSessionsBound: func(ctx context.Context, wt worktree.Worktree) (bool, error) {
			return s.journal.HasOtherMoveCheckoutBinding(ctx, wt.WorkspaceID, wt.ID, row.SessionID)
		},
	}
}

func (s *MoveService) settleMovedCheckout(ctx context.Context, row *store.SessionMove, expireNow bool) error {
	if row.Phase != store.MoveMoved {
		return nil
	}
	var result error
	if row.WorktreeDisposition == store.MovePending {
		result = s.cleanupMovedCheckout(ctx, row)
	}
	if row.BundlePath != "" && (expireNow || row.RetainedUntil.Before(s.manager.now())) {
		result = errors.Join(result, s.expireMovedBundle(ctx, row))
	}
	return errors.Join(result, s.dropRemovedCheckoutSnapshot(ctx, row))
}

// moveWorktreeNone records that the moved session had no checkout to remove.
const moveWorktreeNone = "none"

func (s *MoveService) cleanupMovedCheckout(ctx context.Context, row *store.SessionMove) error {
	snapshot, _, err := decodeMoveSource(row)
	if err != nil {
		return err
	}
	if snapshot.Checkout.ID == "" {
		row.WorktreeDisposition, row.WorktreeReason = moveWorktreeNone, ""
		return s.update(ctx, row, false)
	}
	outcome, err := s.worktrees.RemoveIfMatchesSnapshot(ctx, snapshot.Checkout, s.checkoutExpectation(row, &snapshot))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	disposition, reason := moveCheckoutRetained, outcome.Reason
	switch {
	case err != nil:
		reason = "cleanup_failed"
		s.manager.logger.Warn("moved worktree cleanup failed", "move_id", row.MoveID, "error", err)
	case outcome.Removed:
		disposition, reason = "removed", ""
	case reason == "checkout_in_use":
		reason = "shared"
	}
	return s.recordMovedCheckout(ctx, row, disposition, reason)
}

func (s *MoveService) recordMovedCheckout(
	ctx context.Context, row *store.SessionMove, disposition, reason string,
) error {
	next := *row
	next.WorktreeDisposition, next.WorktreeReason = disposition, reason
	if err := s.update(ctx, &next, false); err != nil {
		return err
	}
	*row = next
	return nil
}

func (s *MoveService) dropRemovedCheckoutSnapshot(ctx context.Context, row *store.SessionMove) error {
	if row.WorktreeDisposition != "removed" {
		return nil
	}
	snapshot, _, err := decodeMoveSource(row)
	if err != nil || snapshot.SnapshotRefsDropped || snapshot.Capture.MoveID == "" {
		return err
	}
	if err := s.worktrees.DropManagedMoveSnapshot(ctx, snapshot.Checkout, snapshot.Capture); err != nil {
		return err
	}
	snapshot.SnapshotRefsDropped = true
	next := *row
	next.SnapshotJSON, err = moveJSONText(snapshot)
	if err != nil {
		return err
	}
	if err := s.update(ctx, &next, false); err != nil {
		return err
	}
	*row = next
	return nil
}

func (s *MoveService) expireMovedBundle(ctx context.Context, row *store.SessionMove) error {
	// Read the expected private file from our move ID and attempt, never a path supplied by a peer.
	if err := removeMoveFile(s.bundlePath(row, row.Attempt)); err != nil {
		return err
	}
	next := *row
	next.BundlePath = ""
	if err := s.update(ctx, &next, false); err != nil {
		return err
	}
	*row = next
	return nil
}

func (s *MoveService) sweepMovedCheckouts(ctx context.Context) error {
	rows, err := s.journal.ListMovedCheckoutMaintenance(ctx, s.manager.now())
	if err != nil {
		return err
	}
	var result error
	for i := range rows {
		locked, row, unlock, err := s.sourceLock(ctx, rows[i].MoveID)
		if err == nil {
			err = s.settleMovedCheckout(locked, &row, false)
			unlock()
		}
		result = errors.Join(result, err)
	}
	return result
}
