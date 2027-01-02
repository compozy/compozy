package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/compozy/compozy/internal/diagnostics"
)

// RecoverCreations settles the rows and exit operations that a daemon stop interrupted. A row that it
// cannot settle is logged and keeps its state for the next daemon start, so one damaged worktree stops
// neither the others nor startup. It returns an error when it cannot read the inventory, or when a
// caller ends the work.
func (s *Service) RecoverCreations(ctx context.Context) error {
	return s.RecoverUnownedCreations(ctx, nil)
}

func (s *Service) RecoverUnownedCreations(ctx context.Context, owned map[string]bool) error {
	rows, err := s.store.ListRecoverable(ctx)
	if err != nil {
		return fmt.Errorf("worktree: list recoverable rows: %w", err)
	}
	_, capabilityErr := s.capability.Check(ctx)
	var recoverErr error
	for _, item := range rows {
		if owned[item.ID] {
			continue
		}
		workspace, workspaceErr := s.resolveWorkspace(ctx, item.WorkspaceID)
		if workspaceErr != nil {
			continue
		}
		workspaceInfo, statErr := os.Stat(workspace.Root)
		if statErr != nil || !workspaceInfo.IsDir() {
			continue
		}
		recoverErr = errors.Join(recoverErr, s.recoverRow(ctx, workspace, item, capabilityErr))
	}
	running, err := s.store.ListRunningExitOperations(ctx)
	if err != nil {
		recoverErr = errors.Join(recoverErr, fmt.Errorf("worktree: list interrupted exit operations: %w", err))
		return recoverErr
	}

	for _, operation := range running {
		if owned[operation.WorktreeID] || ExitAction(operation.Action) == ExitActionDeliver {
			continue
		}
		item, itemErr := s.store.Get(ctx, operation.WorkspaceID, operation.WorktreeID)
		if itemErr == nil && item == nil {
			itemErr = ErrNotFound
		}
		if itemErr != nil {
			recoverErr = errors.Join(recoverErr, s.deferRecovery(ctx, operation.WorktreeID, itemErr))
			continue
		}
		operation.ProfileID = item.ProfileID
		_, finishErr := s.finishExitOperation(
			ctx,
			operation,
			exitStepFailed,
			EventExitActionFailed,
			ExitEventPayload{
				OperationID: operation.ID,
				Action:      ExitAction(operation.Action),
				State:       exitStepFailed,
				Message:     "Exit action interrupted by daemon restart.",
			},
		)
		recoverErr = errors.Join(recoverErr, s.deferRecovery(ctx, operation.WorktreeID, finishErr))
	}

	return recoverErr
}

// deferRecovery logs why recovery could not settle one worktree. Only the end of ctx stops the recovery
// of the others.
func (s *Service) deferRecovery(ctx context.Context, worktreeID string, err error) error {
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return errors.Join(err, ctxErr)
	}
	s.logger.WarnContext(ctx, "worktree recovery waits for the next daemon start",
		logWorktreeIDKey, worktreeID, logErrorKey, diagnostics.RedactAndBound(err.Error(), 2048))
	return nil
}

// recoverRemoval finishes a removal interrupted by a daemon stop in the mode it
// was fenced with, so a keep-branch removal is not refused for the unpushed
// commits its branch keeps. Anything that keeps it from finishing, such as a
// checkout the interrupted Git command left orphaned or an unreadable leftover,
// returns the record to the user and is logged; one worktree must not fail
// daemon startup.
func (s *Service) recoverRemoval(ctx context.Context, item Worktree) error {
	releaseCheckout, err := s.enterCheckout(ctx, item.Path)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return errors.Join(err, ctxErr)
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		s.logger.ErrorContext(ctx, "cannot reserve the checkout for interrupted worktree removal",
			logWorktreeIDKey, item.ID, logErrorKey, diagnostics.RedactAndBound(err.Error(), 2048))
		return nil
	}
	defer releaseCheckout()
	refusalResult, err := s.removeFenced(ctx, item, removalMode{
		keepBranch: item.RemovalKeepsBranch, guarded: item.RemovalGuarded, landedIn: item.RemovalLandedIn,
	})
	if err == nil && refusalResult == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return errors.Join(err, ctxErr)
	}
	attrs := []any{logWorktreeIDKey, item.ID, "error", diagnostics.RedactAndBound(fmt.Sprint(err), 2048)}
	if refusalResult != nil || errors.Is(err, ErrCheckoutOrphaned) {
		s.logger.WarnContext(ctx, "interrupted worktree removal needs confirmation", attrs...)
		return nil
	}
	s.logger.ErrorContext(ctx, "interrupted worktree removal could not finish", attrs...)
	return nil
}

// recoverRow settles one recoverable row. Every row waits for Git: even a
// copy/setup checkout needs its Git identity checked before it is usable.
func (s *Service) recoverRow(ctx context.Context, workspace Workspace, item Worktree, capabilityErr error) error {
	if capabilityErr != nil {
		return nil
	}
	switch item.State {
	case StatePending:
		return s.deferRecovery(ctx, item.ID, s.recoverPending(ctx, workspace, item))
	case StateRemoving:
		return s.recoverRemoval(ctx, item)
	case StateMissing:
		return s.deferRecovery(ctx, item.ID, s.restoreMissing(ctx, workspace, item))
	case StateFailed:
		if err := s.retryFailedCreateRollback(ctx, workspace, item); err != nil {
			s.logger.WarnContext(ctx, "worktree creation rollback is still incomplete",
				logWorktreeIDKey, item.ID, logErrorKey, diagnostics.RedactAndBound(err.Error(), 2048))
		}
	}
	return nil
}

func (s *Service) recoverPending(ctx context.Context, workspace Workspace, item Worktree) error {
	switch item.PendingPhase {
	case PhaseCopy, PhaseSetup:
		// A rollback may have run without its failure being recorded, so the
		// checkout must still be this creation's linked worktree to be usable.
		checkout, err := s.inspectInterruptedCheckout(ctx, workspace, item)
		if err != nil {
			return err
		}
		switch checkout {
		case interruptedCheckoutGone:
			return s.recoverInterruptedCreate(ctx, workspace, item, true)
		case interruptedCheckoutForeign:
			return s.recordCreateFailure(ctx, item, errCreationInterrupted, errCheckoutReplaced)
		}
		return s.completeInterruptedCheckout(ctx, item)
	default:
		return s.recoverInterruptedCreate(ctx, workspace, item, false)
	}
}

func (s *Service) completeInterruptedCheckout(ctx context.Context, item Worktree) error {
	message := "setup interrupted by daemon restart"
	if err := s.store.CompleteCreate(
		ctx,
		item.WorkspaceID,
		item.ID,
		SetupFailed,
		message,
		s.now().UTC(),
	); err != nil {
		return fmt.Errorf("worktree: recover usable checkout: %w", err)
	}
	item.State, item.SetupState, item.SetupError = StateReady, SetupFailed, message
	s.emit(ctx, EventSetupFailed, item)
	return nil
}

// recoverInterruptedCreate recovers a completed child or rolls back an interrupted creation.
// The record keeps an incomplete rollback, and the next boot retries it.
// When the checkout was found gone, that is rechecked under the lock so a
// checkout that appeared meanwhile is left for the next boot to classify.
func (s *Service) recoverInterruptedCreate(
	ctx context.Context,
	workspace Workspace,
	item Worktree,
	checkoutGone bool,
) error {
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return err
	}
	release, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return err
	}
	defer release()
	if s.locks.checkoutQueued(commonDir, item) {
		return nil
	}
	if checkoutGone {
		if _, statErr := os.Lstat(item.Path); statErr == nil {
			return nil
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("worktree: recheck interrupted checkout: %w", statErr)
		}
	}
	var rollbackErr error
	if item.ExtensionOwner != "" {
		current, err := s.store.Get(ctx, item.WorkspaceID, item.ID)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !samePendingCreation(current, item) {
			return nil
		}
		item = *current
		if completed, err := s.recoverCompletedChildCheckout(ctx, workspace, commonDir, item); err != nil || completed {
			return err
		}
		rollbackErr = s.retryCreationArtifacts(ctx, workspace, commonDir, item)
		// Keep the reservation if Git finds local work or cannot verify the checkout.
		// A retry can still register the original checkout after a repair.
		if errors.Is(rollbackErr, ErrDirtyRequiresForce) || errors.Is(rollbackErr, ErrStatusUnreadable) ||
			errors.Is(rollbackErr, ErrSafetyCheckFailed) {
			return rollbackErr
		}
	} else {
		rollbackErr = s.rollbackCreate(ctx, workspace, commonDir, item)
	}
	return s.recordCreateFailure(ctx, item, errCreationInterrupted, rollbackErr)
}

func samePendingCreation(current *Worktree, item Worktree) bool {
	return current != nil && current.ID == item.ID && current.ProfileID == item.ProfileID &&
		current.State == StatePending && current.PendingPhase == item.PendingPhase &&
		current.ExtensionOwner == item.ExtensionOwner && current.CreatedAt.Equal(item.CreatedAt)
}

func (s *Service) restoreMissing(ctx context.Context, workspace Workspace, item Worktree) error {
	if _, err := os.Stat(item.Path); err != nil {
		return nil
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return nil
	}
	release, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return err
	}
	defer release()
	current, err := s.store.Get(ctx, item.WorkspaceID, item.ID)
	if err != nil || current == nil || current.State != StateMissing {
		if err != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("worktree: reread missing row: %w", err)
		}
		return nil
	}
	identity, err := s.validateAdoptionIdentity(ctx, item.Path, commonDir)
	if err != nil || identity.adminGitDir != item.GitDir {
		return nil
	}
	swapped, err := s.store.CompareAndSwapState(
		ctx, item.WorkspaceID, item.ID, StateMissing, StateReady, s.now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("worktree: restore missing row: %w", err)
	}
	if swapped {
		s.invalidateDiscovery(item.WorkspaceID)
	}
	return nil
}

func (s *Service) reconcileRemovalOnAccess(ctx context.Context, item *Worktree) (*Worktree, error) {
	if item.State != StateRemoving {
		return item, nil
	}
	release, acquired := s.usage.tryAcquireExclusive(worktreeUsageKey(item.WorkspaceID, item.ID))
	if !acquired {
		return item, nil
	}
	defer release()
	current, err := s.Resolve(ctx, item.WorkspaceID, item.ID)
	if err != nil {
		return nil, err
	}
	if current.State != StateRemoving {
		return current, nil
	}
	if err := s.recoverRemoval(ctx, *current); err != nil {
		return nil, err
	}
	return s.Resolve(ctx, item.WorkspaceID, item.ID)
}
