package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const nativeForkReasonMoved = "source_moved"

func sealedMoveSource(move *store.SessionMove) bool {
	return move.Role == store.MoveRoleSource && (move.Phase == store.MoveCommitted || move.Phase == store.MoveMoved)
}

func (m *Manager) movedForkSource(
	ctx context.Context,
	spec deriveSpec,
	meta *store.SessionMeta,
) (*store.SessionMove, error) {
	if spec.relocation != nil || (spec.kind != store.LineageKindFork && !spec.preview) {
		return nil, nil
	}
	move, err := m.sessionMove(ctx, meta.ID)
	if err != nil || !sealedMoveSource(&move) {
		return nil, err
	}
	if !sameTranscriptOwner(meta, move.WorkspaceID, move.ProfileID) {
		return nil, ErrSessionNotFound
	}
	if !spec.preview && deriveChildProfileID(spec.childProfileID(), meta) != normalizeCreateProfileID(meta.ProfileID) {
		return nil, ErrSessionNotFound
	}
	if spec.messageID != "" {
		return nil, fmt.Errorf("%w: a moved session can only be forked through its last turn", ErrValidation)
	}
	return &move, nil
}

type moveForkWorktrees interface {
	PreviewMoveFork(context.Context, string, *worktree.MoveForkInput) (worktree.MoveForkPlan, error)
	ForkMove(
		context.Context,
		string,
		*worktree.MoveForkInput,
	) (worktree.Worktree, worktree.MoveForkPlan, func(context.Context) error, error)
}

func (m *Manager) movedForkWorktrees() (moveForkWorktrees, error) {
	m.mu.RLock()
	service := m.moveService
	m.mu.RUnlock()
	if service != nil {
		if git, ok := service.worktrees.(moveForkWorktrees); ok {
			return git, nil
		}
	}
	return nil, errors.New("session: moved fork worktrees are unavailable")
}

func (m *Manager) movedForkWorktreeInput(row *store.SessionMove) (worktree.MoveForkInput, error) {
	snapshot, _, err := decodeMoveSource(row)
	if err != nil {
		return worktree.MoveForkInput{}, err
	}
	input := worktree.MoveForkInput{
		Departure: snapshot.Capture,
		Create:    worktree.CreateOptions{ProfileID: normalizeCreateProfileID(row.ProfileID)},
	}
	if row.WorktreeDisposition == moveCheckoutRetained || row.WorktreeDisposition == store.MovePending {
		input.Retained = snapshot.Checkout
	}
	input.Departure.BundlePath = ""
	if row.BundlePath != "" && m.now().Before(row.RetainedUntil) {
		if row.Attempt < 1 || row.Attempt > int64(len(snapshot.Attempts)) {
			return worktree.MoveForkInput{}, ErrMoveConflict
		}
		manifest := snapshot.Attempts[row.Attempt-1].Manifest
		if len(manifest.Parts) == 0 || manifest.Parts[0].Name != moveBundlePartName {
			return worktree.MoveForkInput{}, ErrMoveConflict
		}
		part := manifest.Parts[0]
		input.Departure.BundlePath = row.BundlePath
		input.Departure.BundleBytes, input.Departure.BundleSHA256 = part.Bytes, part.SHA256
	}
	return input, nil
}

func (m *Manager) prepareMovedForkCheckout(
	ctx context.Context, row *store.SessionMove, prepared *preparedDerive,
) (func(context.Context) error, error) {
	git, err := m.movedForkWorktrees()
	if err != nil {
		return nil, err
	}
	input, err := m.movedForkWorktreeInput(row)
	if err != nil {
		return nil, err
	}
	checkout, plan, rollback, err := git.ForkMove(ctx, row.WorkspaceID, &input)
	if err != nil {
		return nil, err
	}
	prepared.createOpts.Worktree, prepared.createOpts.CWD = checkout.ID, checkout.Path
	prepared.createOpts.Derivation.ForkedFromMoved = true
	prepared.receipt.Outcome.ForkedFromMoved = true
	prepared.receipt.Outcome.Branch = plan.Branch
	prepared.receipt.Outcome.CodeSource = plan.CodeSource
	prepared.receipt.Outcome.UncommittedUnavailable = plan.CodeSource == worktree.ForkCodeBranchTip
	// prepareDerive hands back a value whose CreateOpts originally points at its local receipt.
	prepared.createOpts.deriveReceipt = &prepared.receipt
	return rollback, nil
}

func (m *Manager) previewMovedFork(ctx context.Context, row *store.SessionMove, preview *DerivePreview) error {
	git, err := m.movedForkWorktrees()
	if err != nil {
		return err
	}
	input, err := m.movedForkWorktreeInput(row)
	if err != nil {
		return err
	}
	plan, err := git.PreviewMoveFork(ctx, row.WorkspaceID, &input)
	if err != nil {
		return err
	}
	preview.Branch, preview.CodeSource = plan.Branch, plan.CodeSource
	preview.ForkedFromMoved = true
	preview.UncommittedUnavailable = plan.CodeSource == worktree.ForkCodeBranchTip
	preview.NativeForkRefusalReason = nativeForkReasonMoved
	if row.Phase == store.MoveCommitted {
		preview.MoveNote = fmt.Sprintf(
			"The move to %s has not finished.",
			cmp.Or(row.TargetComputerName, row.TargetComputerID),
		)
	}
	return nil
}
